// Package nrpt manages the Name Resolution Policy Table rules owned by nrpt-pin.
package nrpt

import (
	"crypto/sha1"
	"fmt"
	"slices"
	"strings"
)

const (
	// Marker is stored in the rule's Comment value; nrpt-pin only ever modifies rules carrying it.
	Marker = "managed by nrpt-pin"

	// PolicyPath is the Group Policy NRPT store. When it exists, Windows ignores LocalPath entirely.
	PolicyPath = `SOFTWARE\Policies\Microsoft\Windows NT\DNSClient\DnsPolicyConfig`
	LocalPath  = `SYSTEM\CurrentControlSet\Services\Dnscache\Parameters\DnsPolicyConfig`

	ruleVersion = 2
	// configGenericServers tells the DNS client to send matching queries to GenericDNSServers.
	configGenericServers = 0x8
)

type Rule struct {
	ID         string // registry subkey name, a braced GUID
	Namespaces []string
	Servers    []string
	Comment    string
}

// ForRoute builds the managed rule for a normalized suffix. ".suffix" matches subdomains on label
// boundaries (never "notsuffix"), and the bare suffix matches the apex name itself.
func ForRoute(suffix string, servers []string) Rule {
	return Rule{
		ID:         ruleID(suffix),
		Namespaces: []string{"." + suffix, suffix},
		Servers:    slices.Clone(servers),
		Comment:    Marker,
	}
}

// InSuffix reports whether an NRPT namespace (".name" for subdomains, "name" for the name itself)
// lies at or below suffix, so it would take those names away from a route for suffix.
func InSuffix(namespace, suffix string) bool {
	n := strings.ToLower(strings.TrimPrefix(namespace, "."))
	return n == suffix || strings.HasSuffix(n, "."+suffix)
}

func (r Rule) Managed() bool { return r.Comment == Marker }

func (r Rule) Equal(o Rule) bool {
	return r.ID == o.ID && r.Comment == o.Comment &&
		slices.Equal(r.Namespaces, o.Namespaces) && slices.Equal(r.Servers, o.Servers)
}

// ruleID derives a stable name-based GUID so reinstalling rewrites the same key instead of adding one.
func ruleID(suffix string) string {
	h := sha1.Sum([]byte("nrpt-pin:" + suffix))
	h[6] = h[6]&0x0f | 0x50
	h[8] = h[8]&0x3f | 0x80
	return fmt.Sprintf("{%x-%x-%x-%x-%x}", h[0:4], h[4:6], h[6:8], h[8:10], h[10:16])
}

// SameManaged reports whether the managed rules among got are exactly want.
func SameManaged(got, want []Rule) bool {
	managed := make(map[string]Rule)
	for _, r := range got {
		if r.Managed() {
			managed[r.ID] = r
		}
	}
	if len(managed) != len(want) {
		return false
	}
	for _, w := range want {
		if g, ok := managed[w.ID]; !ok || !g.Equal(w) {
			return false
		}
	}
	return true
}
