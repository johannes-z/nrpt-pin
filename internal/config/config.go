// Package config loads and validates the ts-dns-proxy routing configuration.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strings"
)

// Route sends every name at or below Suffix to Servers.
type Route struct {
	Suffix  string   `json:"suffix"`
	Servers []string `json:"servers"`
}

type Config struct {
	Routes []Route `json:"routes"`
}

func Load(path string) (Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	return Parse(b)
}

// Parse decodes and validates a configuration, normalizing suffixes to lowercase
// without leading or trailing dots and servers to canonical IP literals.
func Parse(b []byte) (Config, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var c Config
	if err := dec.Decode(&c); err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}
	if len(c.Routes) == 0 {
		return Config{}, errors.New("config: at least one route is required")
	}
	seen := make(map[string]bool, len(c.Routes))
	for i := range c.Routes {
		r := &c.Routes[i]
		suffix, err := normalizeSuffix(r.Suffix)
		if err != nil {
			return Config{}, fmt.Errorf("config: route %d: %w", i+1, err)
		}
		if seen[suffix] {
			return Config{}, fmt.Errorf("config: route %d: duplicate suffix %q", i+1, suffix)
		}
		seen[suffix] = true
		r.Suffix = suffix

		if len(r.Servers) == 0 {
			return Config{}, fmt.Errorf("config: route %q: at least one server is required", suffix)
		}
		for j, s := range r.Servers {
			addr, err := parseServer(s)
			if err != nil {
				return Config{}, fmt.Errorf("config: route %q: %w", suffix, err)
			}
			r.Servers[j] = addr.String()
		}
	}
	return c, nil
}

func normalizeSuffix(s string) (string, error) {
	n := strings.ToLower(strings.TrimSpace(s))
	n = strings.TrimSuffix(n, ".")
	n = strings.TrimPrefix(n, ".")
	if n == "" {
		// A root route would capture all DNS traffic, including corporate names.
		return "", fmt.Errorf("suffix %q: the DNS root is not allowed", s)
	}
	if len(n) > 253 {
		return "", fmt.Errorf("suffix %q: longer than 253 characters", s)
	}
	for _, label := range strings.Split(n, ".") {
		if !validLabel(label) {
			return "", fmt.Errorf("suffix %q: invalid label %q", s, label)
		}
	}
	return n, nil
}

func validLabel(l string) bool {
	if l == "" || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
		return false
	}
	for _, c := range l {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

// parseServer accepts plain IP literals only, because NRPT always queries port 53.
func parseServer(s string) (netip.Addr, error) {
	addr, err := netip.ParseAddr(strings.TrimSpace(s))
	if err != nil {
		return netip.Addr{}, fmt.Errorf("server %q: must be an IP address without port", s)
	}
	if addr.Zone() != "" || addr.IsUnspecified() {
		return netip.Addr{}, fmt.Errorf("server %q: must be a routable unicast address", s)
	}
	return addr, nil
}
