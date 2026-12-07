// Package tailscale reads the local Tailscale client's state through its CLI.
package tailscale

import (
	"encoding/json"
	"fmt"
)

type Status struct {
	Version      string
	BackendState string
}

// Connected reports whether tailscaled is logged in and connected to the tailnet.
func (s Status) Connected() bool { return s.BackendState == "Running" }

func parseStatus(b []byte) (Status, error) {
	var s Status
	if err := json.Unmarshal(b, &s); err != nil {
		return Status{}, fmt.Errorf("parse tailscale status: %w", err)
	}
	if s.BackendState == "" {
		return Status{}, fmt.Errorf("parse tailscale status: no BackendState")
	}
	return s, nil
}
