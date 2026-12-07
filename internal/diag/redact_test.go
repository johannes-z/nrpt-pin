package diag

import "testing"

func TestRedact(t *testing.T) {
	r := NewRedactor(`C:\Users\jane.doe`, "jane.doe", "LAPTOP42")
	in := `profile C:\Users\Jane.Doe\AppData; mail jane.doe@example.com; tailscale jane.doe@ on laptop42; user JANE.DOE; sid S-1-5-21-1111111111-2222222222-3333333333-1001; system S-1-5-18`
	want := `profile <profile>\AppData; mail <email>; tailscale <user>@ on <computer>; user <user>; sid <sid>; system S-1-5-18`
	if got := r.Redact(in); got != want {
		t.Errorf("Redact() =\n%s\nwant\n%s", got, want)
	}
}

func TestRedactEmptySecretsKeepText(t *testing.T) {
	r := NewRedactor("", " ", "")
	if got := r.Redact("nothing personal here"); got != "nothing personal here" {
		t.Errorf("Redact() = %q", got)
	}
}
