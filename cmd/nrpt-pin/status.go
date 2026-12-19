//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/johannes-z/nrpt-pin/internal/config"
	"github.com/johannes-z/nrpt-pin/internal/diag"
	"github.com/johannes-z/nrpt-pin/internal/nrpt"
	"github.com/johannes-z/nrpt-pin/internal/tailscale"
)

// errCheckFailed signals a failed check whose details were already printed.
var errCheckFailed = errors.New("check failed")

func status(ctx context.Context, configPath string) error {
	cfg, cfgErr := config.Load(configPath)
	if cfgErr != nil {
		fmt.Printf("config:    %s: %v\n", configPath, cfgErr)
	} else {
		fmt.Printf("config:    %s (%d routes)\n", configPath, len(cfg.Routes))
	}
	fmt.Printf("tailscale: %s\n", describeTailscale(ctx))

	applied, err := nrpt.AppliedRules()
	if err != nil {
		return err
	}
	effective, effErr := nrpt.Effective(ctx)
	if effErr != nil {
		fmt.Printf("effective NRPT unavailable: %v\n", effErr)
	}

	known := map[string]bool{}
	if cfgErr == nil {
		for _, route := range cfg.Routes {
			want := nrpt.ForRoute(route.Suffix, route.Servers)
			known[want.ID] = true
			fmt.Printf("\n%s -> %s\n", route.Suffix, strings.Join(route.Servers, ", "))
			fmt.Printf("  applied:   %s\n", appliedState(applied, want))
			if effErr == nil {
				fmt.Printf("  effective: %s\n", effectiveState(effective, route.Suffix))
			}
			for _, server := range route.Servers {
				summary, _ := diag.Probe(ctx, server, route.Suffix)
				fmt.Printf("  upstream %s: %s\n", server, summary)
			}
		}
	}
	for _, r := range applied {
		if r.Managed() && !known[r.ID] {
			fmt.Printf("\napplied but not in config: %s -> %s (run install or uninstall)\n",
				strings.Join(r.Namespaces, ", "), strings.Join(r.Servers, ", "))
		}
	}
	return nil
}

func describeTailscale(ctx context.Context) string {
	s, err := tailscale.Query(ctx)
	if err != nil {
		return err.Error()
	}
	state := "not connected, private names will not resolve"
	if s.Connected() {
		state = "connected"
	}
	return fmt.Sprintf("%s, %s (%s)", s.Version, s.BackendState, state)
}

func appliedState(applied []nrpt.Rule, want nrpt.Rule) string {
	for _, r := range applied {
		if r.ID != want.ID {
			continue
		}
		if r.Equal(want) {
			return "yes"
		}
		return "differs from config (run install)"
	}
	return "no (run install)"
}

func effectiveState(effective []nrpt.EffectiveRule, suffix string) string {
	for _, r := range effective {
		if strings.EqualFold(r.Namespace, "."+suffix) {
			return "yes, via " + strings.Join(r.NameServers, ", ")
		}
	}
	return "no"
}

type checkResult struct {
	level, name, detail string
}

func check(ctx context.Context, configPath string) error {
	var results []checkResult
	add := func(level, name, detail string) { results = append(results, checkResult{level, name, detail}) }

	cfg, cfgErr := config.Load(configPath)
	if cfgErr != nil {
		add("FAIL", "config", fmt.Sprintf("%s: %v", configPath, cfgErr))
	} else {
		add("OK", "config", fmt.Sprintf("%s: %d routes", configPath, len(cfg.Routes)))
	}

	if v := windows.RtlGetVersion(); v.MajorVersion < 10 {
		add("FAIL", "windows", fmt.Sprintf("version %d.%d is older than Windows 10", v.MajorVersion, v.MinorVersion))
	} else {
		add("OK", "windows", fmt.Sprintf("build %d", v.BuildNumber))
	}

	if windows.GetCurrentProcessToken().IsElevated() {
		add("OK", "elevation", "elevated")
	} else {
		add("WARN", "elevation", "install and uninstall need an elevated prompt")
	}

	switch disabled, err := localPolicyDisabled(); {
	case err != nil:
		add("FAIL", "local group policy", err.Error())
	case disabled:
		add("FAIL", "local group policy", "DisableLGPOProcessing is set by domain policy; Windows ignores Local Group Policy, so nrpt-pin cannot work")
	default:
		add("OK", "local group policy", "processed")
	}

	switch s, err := tailscale.Query(ctx); {
	case err != nil:
		add("WARN", "tailscale", err.Error())
	case !s.Connected():
		add("WARN", "tailscale", fmt.Sprintf("%s: private names fail until Tailscale connects", s.BackendState))
	default:
		add("OK", "tailscale", s.Version+", connected")
	}

	if cfgErr == nil {
		checkUpstreams(ctx, cfg, add)
		checkConflicts(cfg, add)
	}

	failed := false
	for _, r := range results {
		fmt.Printf("%-4s  %-18s  %s\n", r.level, r.name, r.detail)
		failed = failed || r.level == "FAIL"
	}
	if failed {
		return errCheckFailed
	}
	return nil
}

func localPolicyDisabled() (bool, error) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Policies\Microsoft\Windows\System`, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("DisableLGPOProcessing")
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	return v == 1, err
}

func checkUpstreams(ctx context.Context, cfg config.Config, add func(level, name, detail string)) {
	for _, route := range cfg.Routes {
		for _, server := range route.Servers {
			summary, answered := diag.Probe(ctx, server, route.Suffix)
			level := "OK"
			if !answered {
				level = "WARN"
			}
			add(level, "upstream "+server, route.Suffix+": "+summary)
		}
	}
}

// checkConflicts warns about rules from other policies that use different servers for a route's
// namespace or a more specific one inside it, which Windows prefers over the route.
func checkConflicts(cfg config.Config, add func(level, name, detail string)) {
	applied, err := nrpt.AppliedRules()
	if err != nil {
		add("FAIL", "nrpt", err.Error())
		return
	}
	for _, route := range cfg.Routes {
		for _, r := range applied {
			if r.Managed() || containsAll(r.Servers, route.Servers) {
				continue
			}
			i := slices.IndexFunc(r.Namespaces, func(ns string) bool { return nrpt.InSuffix(ns, route.Suffix) })
			if i < 0 {
				continue
			}
			servers := strings.Join(r.Servers, ", ")
			if ns := r.Namespaces[i]; strings.EqualFold(strings.TrimPrefix(ns, "."), route.Suffix) {
				add("WARN", "nrpt conflict", fmt.Sprintf("rule %s also claims %s with servers %s; Windows may use either rule",
					r.ID, ns, servers))
			} else {
				add("WARN", "nrpt conflict", fmt.Sprintf("rule %s sends %s to servers %s; it is more specific than %s, so Windows uses it for those names",
					r.ID, ns, servers, route.Suffix))
			}
		}
	}
}

func containsAll(have, want []string) bool {
	for _, w := range want {
		if !slices.Contains(have, w) {
			return false
		}
	}
	return true
}

func diagnose(ctx context.Context, configPath string, hosts []string) error {
	in := diag.Input{ConfigPath: configPath, Hosts: hosts}
	if cfg, err := config.Load(configPath); err != nil {
		in.ConfigErr = err
	} else {
		in.Config = &cfg
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	path, err := diag.Write(ctx, dir, in)
	if err != nil {
		return err
	}
	fmt.Println(path)
	return nil
}
