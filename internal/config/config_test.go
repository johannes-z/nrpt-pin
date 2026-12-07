package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestParseNormalizes(t *testing.T) {
	c, err := Parse([]byte(`{"routes":[
		{"suffix":"Example.COM.","servers":["100.100.100.100"]},
		{"suffix":".lab.Example.org","servers":["fd7a:115c:a1e0:0000::53"," 10.0.0.1 "]}
	]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := []Route{
		{Suffix: "example.com", Servers: []string{"100.100.100.100"}},
		{Suffix: "lab.example.org", Servers: []string{"fd7a:115c:a1e0::53", "10.0.0.1"}},
	}
	if len(c.Routes) != len(want) {
		t.Fatalf("got %d routes, want %d", len(c.Routes), len(want))
	}
	for i, r := range c.Routes {
		if r.Suffix != want[i].Suffix || !slices.Equal(r.Servers, want[i].Servers) {
			t.Errorf("route %d = %+v, want %+v", i, r, want[i])
		}
	}
}

func TestParseAllowsNestedSuffixes(t *testing.T) {
	_, err := Parse([]byte(`{"routes":[
		{"suffix":"example.com","servers":["100.100.100.100"]},
		{"suffix":"lab.example.com","servers":["10.0.0.1"]}
	]}`))
	if err != nil {
		t.Fatalf("nested suffixes must be accepted (NRPT picks the longest match): %v", err)
	}
}

func TestParseRejects(t *testing.T) {
	tests := map[string]struct {
		json string
		want string
	}{
		"no routes":        {`{"routes":[]}`, "at least one route"},
		"root suffix":      {`{"routes":[{"suffix":".","servers":["1.1.1.1"]}]}`, "root"},
		"empty suffix":     {`{"routes":[{"suffix":"","servers":["1.1.1.1"]}]}`, "root"},
		"bad label":        {`{"routes":[{"suffix":"under_score.example.com","servers":["1.1.1.1"]}]}`, "invalid label"},
		"hyphen edge":      {`{"routes":[{"suffix":"-example.com","servers":["1.1.1.1"]}]}`, "invalid label"},
		"empty label":      {`{"routes":[{"suffix":"example..com","servers":["1.1.1.1"]}]}`, "invalid label"},
		"long label":       {`{"routes":[{"suffix":"` + strings.Repeat("a", 64) + `.cc","servers":["1.1.1.1"]}]}`, "invalid label"},
		"duplicate":        {`{"routes":[{"suffix":"example.com","servers":["1.1.1.1"]},{"suffix":"EXAMPLE.com.","servers":["1.1.1.1"]}]}`, "duplicate"},
		"no servers":       {`{"routes":[{"suffix":"example.com","servers":[]}]}`, "at least one server"},
		"server with port": {`{"routes":[{"suffix":"example.com","servers":["100.100.100.100:53"]}]}`, "without port"},
		"hostname server":  {`{"routes":[{"suffix":"example.com","servers":["dns.example"]}]}`, "without port"},
		"unspecified":      {`{"routes":[{"suffix":"example.com","servers":["0.0.0.0"]}]}`, "routable"},
		"zoned":            {`{"routes":[{"suffix":"example.com","servers":["fe80::1%eth0"]}]}`, "routable"},
		"unknown field":    {`{"routes":[{"suffix":"example.com","servers":["1.1.1.1"],"port":53}]}`, "unknown field"},
		"malformed":        {`{"routes":`, "parse config"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(tc.json))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Parse() error = %v, want containing %q", err, tc.want)
			}
		})
	}
}

func TestLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ts-dns-proxy.json")
	if err := os.WriteFile(path, []byte(`{"routes":[{"suffix":"example.com","servers":["100.100.100.100"]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.Routes[0].Suffix != "example.com" {
		t.Fatalf("unexpected config %+v", c)
	}
	if _, err := Load(filepath.Join(t.TempDir(), "missing.json")); !os.IsNotExist(err) {
		t.Fatalf("Load(missing) error = %v, want not-exist", err)
	}
}
