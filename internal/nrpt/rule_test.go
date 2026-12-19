package nrpt

import (
	"regexp"
	"slices"
	"testing"
)

func TestForRoute(t *testing.T) {
	r := ForRoute("example.com", []string{"100.100.100.100"})
	if !slices.Equal(r.Namespaces, []string{".example.com", "example.com"}) {
		t.Errorf("namespaces = %v", r.Namespaces)
	}
	if !r.Managed() {
		t.Error("rule built by ForRoute must be managed")
	}
	if !regexp.MustCompile(`^\{[0-9a-f]{8}-[0-9a-f]{4}-5[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}\}$`).MatchString(r.ID) {
		t.Errorf("ID %q is not a braced version-5 GUID", r.ID)
	}
}

func TestRuleIDStableAndDistinct(t *testing.T) {
	if ruleID("example.com") != ruleID("example.com") {
		t.Error("ID must be deterministic")
	}
	if ruleID("example.com") == ruleID("notexample.com") {
		t.Error("different suffixes must get different IDs")
	}
}

func TestForRouteCopiesServers(t *testing.T) {
	servers := []string{"100.100.100.100"}
	r := ForRoute("example.com", servers)
	servers[0] = "1.1.1.1"
	if r.Servers[0] != "100.100.100.100" {
		t.Error("rule must not alias the caller's slice")
	}
}

func TestSameManaged(t *testing.T) {
	a := ForRoute("example.com", []string{"100.100.100.100"})
	b := ForRoute("lab.example", []string{"10.0.0.1"})
	foreign := Rule{ID: "{tailscale}", Namespaces: []string{".example.com"}, Servers: []string{"100.100.100.100"}}
	changed := ForRoute("example.com", []string{"10.0.0.53"})

	tests := []struct {
		name      string
		got, want []Rule
		same      bool
	}{
		{"both empty", nil, nil, true},
		{"foreign rules ignored", []Rule{foreign}, nil, true},
		{"exact match any order", []Rule{b, foreign, a}, []Rule{a, b}, true},
		{"missing rule", []Rule{a}, []Rule{a, b}, false},
		{"extra managed rule", []Rule{a, b}, []Rule{a}, false},
		{"changed servers", []Rule{changed}, []Rule{a}, false},
	}
	for _, tc := range tests {
		if got := SameManaged(tc.got, tc.want); got != tc.same {
			t.Errorf("%s: SameManaged = %v, want %v", tc.name, got, tc.same)
		}
	}
}

func TestInSuffix(t *testing.T) {
	cases := []struct {
		namespace string
		want      bool
	}{
		{".example.com", true},
		{"example.com", true},
		{".Corp.Example.com", true},
		{"host.example.com", true},
		{".notexample.com", false},
		{".com", false},
		{".", false},
		{"", false},
	}
	for _, c := range cases {
		if got := InSuffix(c.namespace, "example.com"); got != c.want {
			t.Errorf("InSuffix(%q) = %v, want %v", c.namespace, got, c.want)
		}
	}
}
