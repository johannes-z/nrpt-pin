package tailscale

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

// ErrNotInstalled is returned when no tailscale.exe can be found.
var ErrNotInstalled = errors.New("tailscale CLI not found")

// Path locates tailscale.exe: the MSI records its install directory, other installs rely on PATH.
func Path() (string, error) {
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Tailscale IPN`, registry.QUERY_VALUE); err == nil {
		dir, _, err := k.GetStringValue("")
		k.Close()
		if err == nil && dir != "" {
			p := filepath.Join(dir, "tailscale.exe")
			if _, err := os.Stat(p); err == nil {
				return p, nil
			}
		}
	}
	p, err := exec.LookPath("tailscale.exe")
	if err != nil {
		return "", ErrNotInstalled
	}
	return p, nil
}

// Run executes a read-only tailscale CLI command and returns its standard output.
func Run(ctx context.Context, args ...string) ([]byte, error) {
	p, err := Path()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, p, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return out, fmt.Errorf("tailscale %v: %w: %s", args, err, bytes.TrimSpace(stderr.Bytes()))
	}
	return out, nil
}

// Query returns the client's version and backend state.
func Query(ctx context.Context) (Status, error) {
	out, err := Run(ctx, "status", "--json", "--peers=false")
	if err != nil {
		return Status{}, err
	}
	return parseStatus(out)
}
