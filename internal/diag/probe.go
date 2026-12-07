// Package diag provides read-only probes and the diagnostic report.
package diag

import (
	"context"
	"errors"
	"net"
	"strings"
)

// LookupVia resolves host using only the DNS server at addr (host:port), bypassing the system
// resolver and NRPT. Go's resolver falls back to TCP on truncated UDP answers.
func LookupVia(ctx context.Context, addr, host string) ([]string, error) {
	r := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, addr)
		},
	}
	// A rooted name stops the resolver from appending the machine's search suffixes.
	if !strings.HasSuffix(host, ".") {
		host += "."
	}
	return r.LookupHost(ctx, host)
}

// Answered reports whether a lookup result proves the server responded; NXDOMAIN counts as an answer.
func Answered(err error) bool {
	if err == nil {
		return true
	}
	var dnsErr *net.DNSError
	return errors.As(err, &dnsErr) && dnsErr.IsNotFound
}
