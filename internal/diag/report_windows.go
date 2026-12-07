package diag

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/johannes-z/ts-dns-proxy/internal/config"
	"github.com/johannes-z/ts-dns-proxy/internal/nrpt"
	"github.com/johannes-z/ts-dns-proxy/internal/tailscale"
)

const probeTimeout = 3 * time.Second

// Input is what the report covers; Config is nil when the configuration could not be loaded.
type Input struct {
	ConfigPath string
	Config     *config.Config
	ConfigErr  error
	Hosts      []string
}

// Write collects read-only diagnostics into a redacted, timestamped file in dir and returns its absolute path.
func Write(ctx context.Context, dir string, in Input) (string, error) {
	var b strings.Builder
	now := time.Now()
	fmt.Fprintf(&b, "ts-dns-proxy diagnostics, %s\n", now.Format(time.RFC3339))

	section(&b, "Configuration", func() (string, error) { return describeConfig(in), nil })
	section(&b, "Windows", windowsVersion)
	section(&b, "Tailscale", func() (string, error) { return tailscaleInfo(ctx), nil })
	section(&b, "Interface DNS servers", interfaceDNS)
	section(&b, "DNS client policy registry", dnsPolicyRegistry)
	section(&b, "Group Policy files with DNSClient settings", gpoDNSEntries)
	section(&b, "NRPT: Group Policy store (used whenever it exists)", func() (string, error) {
		exists, err := nrpt.PolicyStoreExists()
		if err != nil || !exists {
			return "key absent: Windows uses the local store", err
		}
		return listRules(nrpt.AppliedRules())
	})
	section(&b, "NRPT: local store (ignored while the Group Policy store exists)", func() (string, error) {
		return listRules(nrpt.LocalRules())
	})
	section(&b, "NRPT: effective", func() (string, error) { return effectiveRules(ctx) })
	if in.Config != nil {
		section(&b, "Hosts file entries under configured suffixes", func() (string, error) { return hostsEntries(in.Config) })
		section(&b, "Upstream DNS probes", func() (string, error) { return upstreamProbes(ctx, in), nil })
	}
	if len(in.Hosts) > 0 {
		section(&b, "System resolver lookups", func() (string, error) { return systemLookups(ctx, in.Hosts), nil })
		section(&b, "HTTPS checks (certificate validated against the host name)", func() (string, error) { return httpsChecks(ctx, in.Hosts), nil })
	}
	section(&b, "Recent Group Policy and DNS Client warnings and errors (System log)", func() (string, error) { return recentEvents(ctx) })

	// Without the identifiers to redact, the report must not be written at all.
	profile, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("determine profile for redaction: %w", err)
	}
	computer, err := os.Hostname()
	if err != nil {
		return "", fmt.Errorf("determine computer name for redaction: %w", err)
	}
	text := NewRedactor(profile, os.Getenv("USERNAME"), computer).Redact(b.String())

	path, err := filepath.Abs(filepath.Join(dir, "ts-dns-proxy-diagnose-"+now.Format("20060102-150405")+".txt"))
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		return "", fmt.Errorf("write diagnostics: %w", err)
	}
	return path, nil
}

func section(b *strings.Builder, title string, collect func() (string, error)) {
	fmt.Fprintf(b, "\n== %s\n", title)
	out, err := collect()
	if out = strings.TrimRight(out, "\r\n"); out != "" {
		b.WriteString(out + "\n")
	}
	if err != nil {
		fmt.Fprintf(b, "error: %v\n", err)
	}
}

func describeConfig(in Input) string {
	if in.Config == nil {
		return fmt.Sprintf("%s: %v", in.ConfigPath, in.ConfigErr)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s: valid\n", in.ConfigPath)
	for _, r := range in.Config.Routes {
		fmt.Fprintf(&b, "  %s -> %s\n", r.Suffix, strings.Join(r.Servers, ", "))
	}
	return b.String()
}

func windowsVersion() (string, error) {
	v := windows.RtlGetVersion()
	out := fmt.Sprintf("version %d.%d build %d", v.MajorVersion, v.MinorVersion, v.BuildNumber)
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, registry.QUERY_VALUE)
	if err != nil {
		return out, err
	}
	defer k.Close()
	for _, name := range []string{"ProductName", "DisplayVersion", "UBR"} {
		out += fmt.Sprintf(", %s=%s", name, registryValue(k, name))
	}
	return out, nil
}

func tailscaleInfo(ctx context.Context) string {
	var b strings.Builder
	for _, args := range [][]string{{"version"}, {"status", "--peers=false"}, {"dns", "status"}} {
		fmt.Fprintf(&b, "$ tailscale %s\n", strings.Join(args, " "))
		out, err := tailscale.Run(ctx, args...)
		b.Write(out)
		if err != nil {
			fmt.Fprintf(&b, "error: %v\n", err)
		}
	}
	return b.String()
}

func interfaceDNS() (string, error) {
	size := uint32(16 << 10)
	for {
		buf := make([]byte, size)
		first := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0]))
		err := windows.GetAdaptersAddresses(windows.AF_UNSPEC, windows.GAA_FLAG_SKIP_ANYCAST|windows.GAA_FLAG_SKIP_MULTICAST, 0, first, &size)
		if errors.Is(err, windows.ERROR_BUFFER_OVERFLOW) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("GetAdaptersAddresses: %w", err)
		}
		var b strings.Builder
		for a := first; a != nil; a = a.Next {
			var servers []string
			for d := a.FirstDnsServerAddress; d != nil; d = d.Next {
				servers = append(servers, d.Address.IP().String())
			}
			if len(servers) == 0 {
				continue
			}
			state := "down"
			if a.OperStatus == windows.IfOperStatusUp {
				state = "up"
			}
			fmt.Fprintf(&b, "%s [%s] suffix=%q: %s\n", windows.UTF16PtrToString(a.FriendlyName), state,
				windows.UTF16PtrToString(a.DnsSuffix), strings.Join(servers, ", "))
		}
		return b.String(), nil
	}
}

func dnsPolicyRegistry() (string, error) {
	var b strings.Builder
	for _, kv := range []struct{ path, value string }{
		{`SOFTWARE\Policies\Microsoft\Windows NT\DNSClient`, ""},
		{`SOFTWARE\Policies\Microsoft\Windows\System`, "DisableLGPOProcessing"},
	} {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, kv.path, registry.QUERY_VALUE)
		if errors.Is(err, registry.ErrNotExist) {
			fmt.Fprintf(&b, "HKLM\\%s: absent\n", kv.path)
			continue
		}
		if err != nil {
			return b.String(), err
		}
		names := []string{kv.value}
		if kv.value == "" {
			if names, err = k.ReadValueNames(0); err != nil {
				k.Close()
				return b.String(), err
			}
		}
		for _, name := range names {
			fmt.Fprintf(&b, "HKLM\\%s\\%s = %s\n", kv.path, name, registryValue(k, name))
		}
		k.Close()
	}
	return b.String(), nil
}

func registryValue(k registry.Key, name string) string {
	if n, _, err := k.GetIntegerValue(name); err == nil {
		return fmt.Sprint(n)
	}
	if s, _, err := k.GetStringValue(name); err == nil {
		return fmt.Sprintf("%q", s)
	}
	if ss, _, err := k.GetStringsValue(name); err == nil {
		return fmt.Sprintf("%q", ss)
	}
	return "(absent or unsupported type)"
}

// gpoDNSEntries lists DNSClient settings from the local GPO and the cached copies of domain GPOs.
func gpoDNSEntries() (string, error) {
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	err = filepath.WalkDir(filepath.Join(sys, "GroupPolicy"), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			fmt.Fprintf(&b, "%s: %v\n", path, err)
			return nil
		}
		if d.IsDir() || !strings.EqualFold(d.Name(), "Registry.pol") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintf(&b, "%s: %v\n", path, err)
			return nil
		}
		entries, err := ParsePol(data)
		if err != nil {
			fmt.Fprintf(&b, "%s: %v\n", path, err)
			return nil
		}
		for _, e := range entries {
			if strings.Contains(strings.ToLower(e.Key), `\dnsclient`) {
				fmt.Fprintf(&b, "%s: [%s] value=%q type=%d size=%d\n", path, e.Key, e.Value, e.Type, len(e.Data))
			}
		}
		return nil
	})
	return b.String(), err
}

func listRules(rules []nrpt.Rule, err error) (string, error) {
	if err != nil {
		return "", err
	}
	if len(rules) == 0 {
		return "no rules", nil
	}
	var b strings.Builder
	for _, r := range rules {
		owner := ""
		if r.Managed() {
			owner = " (ts-dns-proxy)"
		}
		fmt.Fprintf(&b, "%s%s: %s -> %s\n", r.ID, owner, strings.Join(r.Namespaces, ", "), strings.Join(r.Servers, ", "))
	}
	return b.String(), nil
}

func effectiveRules(ctx context.Context) (string, error) {
	rules, err := nrpt.Effective(ctx)
	if err != nil {
		return "", err
	}
	if len(rules) == 0 {
		return "no effective rules", nil
	}
	var b strings.Builder
	for _, r := range rules {
		fmt.Fprintf(&b, "%s -> %s\n", r.Namespace, strings.Join(r.NameServers, ", "))
	}
	return b.String(), nil
}

func hostsEntries(cfg *config.Config) (string, error) {
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return "", err
	}
	f, err := os.Open(filepath.Join(sys, "drivers", "etc", "hosts"))
	if err != nil {
		return "", err
	}
	defer f.Close()
	var b strings.Builder
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		for _, r := range cfg.Routes {
			if strings.Contains(strings.ToLower(line), r.Suffix) {
				b.WriteString(line + "\n")
				break
			}
		}
	}
	if b.Len() == 0 {
		return "none", sc.Err()
	}
	return b.String(), sc.Err()
}

// upstreamProbes queries each route's servers directly for the route apex and the matching user-supplied hosts.
func upstreamProbes(ctx context.Context, in Input) string {
	var b strings.Builder
	for _, r := range in.Config.Routes {
		names := []string{r.Suffix}
		for _, h := range in.Hosts {
			if h = strings.ToLower(strings.TrimSuffix(h, ".")); h == r.Suffix || strings.HasSuffix(h, "."+r.Suffix) {
				names = append(names, h)
			}
		}
		for _, server := range r.Servers {
			for _, name := range names {
				summary, _ := Probe(ctx, server, name)
				fmt.Fprintf(&b, "%s @%s: %s\n", name, server, summary)
			}
		}
	}
	return b.String()
}

// Probe resolves name through server only and reports whether the server answered.
func Probe(ctx context.Context, server, name string) (summary string, answered bool) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	start := time.Now()
	addrs, err := LookupVia(ctx, net.JoinHostPort(server, "53"), name)
	elapsed := time.Since(start).Round(time.Millisecond)
	switch {
	case err == nil:
		return fmt.Sprintf("%s (%s)", strings.Join(addrs, ", "), elapsed), true
	case Answered(err):
		return fmt.Sprintf("answered, no address records (%s)", elapsed), true
	default:
		return fmt.Sprintf("no answer: %v", err), false
	}
}

func systemLookups(ctx context.Context, hosts []string) string {
	var b strings.Builder
	for _, h := range hosts {
		lctx, cancel := context.WithTimeout(ctx, probeTimeout)
		addrs, err := net.DefaultResolver.LookupHost(lctx, h)
		cancel()
		if err != nil {
			fmt.Fprintf(&b, "%s: %v\n", h, err)
			continue
		}
		fmt.Fprintf(&b, "%s: %s\n", h, strings.Join(addrs, ", "))
	}
	return b.String()
}

func httpsChecks(ctx context.Context, hosts []string) string {
	client := &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	var b strings.Builder
	for _, h := range hosts {
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, "https://"+h+"/", nil)
		if err != nil {
			fmt.Fprintf(&b, "%s: %v\n", h, err)
			continue
		}
		resp, err := client.Do(req)
		if err != nil {
			fmt.Fprintf(&b, "%s: %v\n", h, err)
			continue
		}
		resp.Body.Close()
		fmt.Fprintf(&b, "%s: HTTP %d, %s\n", h, resp.StatusCode, describeTLS(resp.TLS))
	}
	return b.String()
}

func describeTLS(cs *tls.ConnectionState) string {
	if cs == nil || len(cs.PeerCertificates) == 0 {
		return "no TLS state"
	}
	c := cs.PeerCertificates[0]
	return fmt.Sprintf("%s, certificate valid for host, issuer %q, expires %s",
		tls.VersionName(cs.Version), c.Issuer.CommonName, c.NotAfter.Format(time.DateOnly))
}

func recentEvents(ctx context.Context) (string, error) {
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return "", err
	}
	query := `*[System[(Provider[@Name='Microsoft-Windows-GroupPolicy'] or Provider[@Name='Microsoft-Windows-DNS-Client']) and (Level=1 or Level=2 or Level=3)]]`
	raw, err := exec.CommandContext(ctx, filepath.Join(sys, "wevtutil.exe"), "qe", "System", "/q:"+query, "/c:20", "/rd:true", "/f:text").Output()
	if err != nil {
		return "", fmt.Errorf("wevtutil: %w", err)
	}
	// wevtutil pads some localized fields with NUL characters.
	out, err := fromANSI(bytes.ReplaceAll(raw, []byte{0}, nil))
	if err != nil {
		return "", fmt.Errorf("decode wevtutil output: %w", err)
	}
	if strings.TrimSpace(out) == "" {
		return "none", nil
	}
	return out, nil
}

// fromANSI decodes text in the system ANSI code page, which wevtutil uses for redirected output.
func fromANSI(b []byte) (string, error) {
	if len(b) == 0 {
		return "", nil
	}
	cp := windows.GetACP()
	n, err := windows.MultiByteToWideChar(cp, 0, &b[0], int32(len(b)), nil, 0)
	if err != nil {
		return "", err
	}
	u := make([]uint16, n)
	if _, err := windows.MultiByteToWideChar(cp, 0, &b[0], int32(len(b)), &u[0], n); err != nil {
		return "", err
	}
	return windows.UTF16ToString(u), nil
}
