//go:build windows

// Command ts-dns-proxy sends DNS queries for configured private suffixes to dedicated resolvers, such as
// Tailscale's 100.100.100.100, through a Name Resolution Policy rule in Local Group Policy.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
)

// version is set by release builds through -ldflags "-X main.version=<tag>".
var version = "dev"

const usage = `Usage: ts-dns-proxy <command> [flags] [host ...]

Commands:
  install    Add or update the configured rules in Local Group Policy (administrator)
  uninstall  Remove every rule added by ts-dns-proxy (administrator)
  status     Show applied and effective rules, Tailscale state and upstream reachability
  check      Validate the configuration and prerequisites
  diagnose   Write a redacted diagnostic report; given hosts are also tested end to end
  version    Print the version

Flags:
`

type options struct {
	config  string
	verbose bool
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	var opts options
	fs := flag.NewFlagSet("ts-dns-proxy", flag.ContinueOnError)
	fs.StringVar(&opts.config, "config", defaultConfigPath(), "path to the JSON configuration")
	fs.BoolVar(&opts.verbose, "v", false, "enable debug logging")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), usage)
		fs.PrintDefaults()
	}
	if len(args) == 0 {
		fs.Usage()
		return 2
	}
	cmd := args[0]
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if cmd != "diagnose" && fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "%s takes no arguments\n", cmd)
		return 2
	}

	level := slog.LevelInfo
	if opts.verbose {
		level = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	var err error
	switch cmd {
	case "install":
		err = install(ctx, opts.config)
	case "uninstall":
		err = uninstall(ctx)
	case "status":
		err = status(ctx, opts.config)
	case "check":
		err = check(ctx, opts.config)
	case "diagnose":
		err = diagnose(ctx, opts.config, fs.Args())
	case "version":
		fmt.Println(buildVersion())
	case "help", "-h", "--help":
		fs.Usage()
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", cmd)
		fs.Usage()
		return 2
	}
	if err != nil {
		if !errors.Is(err, errCheckFailed) {
			slog.Error(cmd+" failed", "err", err)
		}
		return 1
	}
	return 0
}

// buildVersion falls back to the module version that `go install module@vX.Y.Z` records.
func buildVersion() string {
	if version != "dev" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return version
}

// defaultConfigPath keeps the configuration next to the executable, independent of the working directory.
func defaultConfigPath() string {
	exe, err := os.Executable()
	if err != nil {
		return "ts-dns-proxy.json"
	}
	return filepath.Join(filepath.Dir(exe), "ts-dns-proxy.json")
}
