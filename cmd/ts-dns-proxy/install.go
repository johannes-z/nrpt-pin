//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"

	"github.com/johannes-z/ts-dns-proxy/internal/config"
	"github.com/johannes-z/ts-dns-proxy/internal/nrpt"
)

// applyTimeout bounds the wait for Group Policy to apply the change.
const applyTimeout = 90 * time.Second

func install(ctx context.Context, configPath string) error {
	if err := requireElevation(); err != nil {
		return err
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		return fmt.Errorf("load config %s: %w", configPath, err)
	}
	rules := make([]nrpt.Rule, 0, len(cfg.Routes))
	for _, r := range cfg.Routes {
		rules = append(rules, nrpt.ForRoute(r.Suffix, r.Servers))
	}
	if err := apply(ctx, rules); err != nil {
		return err
	}
	for _, r := range rules {
		fmt.Printf("installed: %s -> %s\n", strings.Join(r.Namespaces, ", "), strings.Join(r.Servers, ", "))
	}
	return nil
}

func uninstall(ctx context.Context) error {
	if err := requireElevation(); err != nil {
		return err
	}
	if err := apply(ctx, nil); err != nil {
		return err
	}
	fmt.Println("uninstalled: no ts-dns-proxy rules remain in Local Group Policy")
	return nil
}

func apply(ctx context.Context, rules []nrpt.Rule) error {
	ctx, cancel := context.WithTimeout(ctx, applyTimeout)
	defer cancel()
	changed, err := nrpt.Apply(ctx, rules, backupLocalPolicy)
	if err != nil {
		return err
	}
	if changed {
		slog.Info("local group policy updated and applied")
	} else {
		slog.Info("local group policy already up to date")
	}
	return nil
}

func requireElevation() error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("this command changes Local Group Policy and must run from an elevated (administrator) prompt")
	}
	return nil
}

// backupLocalPolicy copies the Local GPO files before they change, for manual recovery.
func backupLocalPolicy() error {
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	programData, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	if err != nil {
		return fmt.Errorf("locate ProgramData: %w", err)
	}
	dir := filepath.Join(programData, "ts-dns-proxy", "backup", time.Now().Format("20060102-150405"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create backup directory: %w", err)
	}
	for _, rel := range []string{filepath.Join("Machine", "Registry.pol"), "GPT.INI"} {
		err := copyFile(filepath.Join(sys, "GroupPolicy", rel), filepath.Join(dir, filepath.Base(rel)))
		// A machine without any local policy yet has nothing to back up.
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("back up %s: %w", rel, err)
		}
	}
	slog.Info("backed up local group policy", "dir", dir)
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
