package nrpt

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// EffectiveRule is one namespace of the NRPT as the DNS client currently enforces it.
type EffectiveRule struct {
	Namespace   string
	NameServers []string
}

// Effective returns the DNS client's effective NRPT. Windows exposes it only through the DnsClient
// CIM provider, so this runs Get-DnsClientNrptPolicy read-only.
func Effective(ctx context.Context) ([]EffectiveRule, error) {
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	ps := filepath.Join(sys, "WindowsPowerShell", "v1.0", "powershell.exe")
	// Windows PowerShell 5.1 serializes CIM string arrays as {"value":[...]} objects, so join them instead.
	cmd := exec.CommandContext(ctx, ps, "-NoProfile", "-NonInteractive", "-Command",
		`ConvertTo-Json -Compress -InputObject @(Get-DnsClientNrptPolicy -Effective | Select-Object Namespace, @{n='NameServers';e={$_.NameServers -join ';'}})`)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("Get-DnsClientNrptPolicy: %w: %s", err, bytes.TrimSpace(stderr.Bytes()))
	}
	return parseEffective(out)
}

func parseEffective(b []byte) ([]EffectiveRule, error) {
	var raw []struct {
		Namespace   string
		NameServers string
	}
	if err := json.Unmarshal(bytes.TrimSpace(b), &raw); err != nil {
		return nil, fmt.Errorf("parse effective NRPT: %w", err)
	}
	rules := make([]EffectiveRule, 0, len(raw))
	for _, r := range raw {
		rules = append(rules, EffectiveRule{Namespace: r.Namespace, NameServers: splitServers(r.NameServers)})
	}
	return rules, nil
}
