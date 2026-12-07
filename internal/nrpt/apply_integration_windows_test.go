package nrpt_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/johannes-z/ts-dns-proxy/internal/diag"
	"github.com/johannes-z/ts-dns-proxy/internal/nrpt"
)

func noBackup() error { return nil }

// TestApplyIntegration changes Local Group Policy for real, so it only runs on explicit request.
func TestApplyIntegration(t *testing.T) {
	if os.Getenv("TSDNSPROXY_INTEGRATION") != "1" {
		t.Skip("set TSDNSPROXY_INTEGRATION=1 to modify Local Group Policy")
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("requires an elevated prompt")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	applied, err := nrpt.AppliedRules()
	if err != nil {
		t.Fatal(err)
	}
	var original []nrpt.Rule
	for _, r := range applied {
		if r.Managed() {
			original = append(original, r)
		}
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if _, err := nrpt.Apply(ctx, original, noBackup); err != nil {
			t.Errorf("restore original rules: %v", err)
		}
	})
	test := nrpt.ForRoute("ts-dns-proxy-test.invalid", []string{"127.0.0.1"})
	otherPolicyBefore := localPolicyExcept(t, test.ID)

	desired := append(slices.Clone(original), test)
	changed, err := nrpt.Apply(ctx, desired, noBackup)
	if err != nil || !changed {
		t.Fatalf("install: changed=%v err=%v", changed, err)
	}
	if applied, err = nrpt.AppliedRules(); err != nil || !nrpt.SameManaged(applied, desired) {
		t.Fatalf("rule not applied: %v %v", applied, err)
	}

	if changed, err = nrpt.Apply(ctx, desired, noBackup); err != nil || changed {
		t.Fatalf("reinstall must be a no-op: changed=%v err=%v", changed, err)
	}

	if changed, err = nrpt.Apply(ctx, original, noBackup); err != nil || !changed {
		t.Fatalf("uninstall: changed=%v err=%v", changed, err)
	}
	if applied, err = nrpt.AppliedRules(); err != nil || !nrpt.SameManaged(applied, original) {
		t.Fatalf("rule still applied after removal: %v %v", applied, err)
	}

	if after := localPolicyExcept(t, test.ID); !slices.EqualFunc(otherPolicyBefore, after, equalEntry) {
		t.Fatalf("unrelated Local Group Policy entries changed:\nbefore %v\nafter  %v", otherPolicyBefore, after)
	}
}

// localPolicyExcept returns the Local GPO machine entries that do not belong to rule id.
func localPolicyExcept(t *testing.T, id string) []diag.PolEntry {
	t.Helper()
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(sys, "GroupPolicy", "Machine", "Registry.pol"))
	if err != nil {
		t.Fatal(err)
	}
	entries, err := diag.ParsePol(data)
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(entries, func(e diag.PolEntry) bool {
		return strings.Contains(strings.ToLower(e.Key), strings.ToLower(id))
	})
}

func equalEntry(a, b diag.PolEntry) bool {
	return strings.EqualFold(a.Key, b.Key) && strings.EqualFold(a.Value, b.Value) && a.Type == b.Type && slices.Equal(a.Data, b.Data)
}
