package tailscale

import "testing"

func TestParseStatus(t *testing.T) {
	tests := []struct {
		name      string
		json      string
		connected bool
	}{
		{"running", `{"Version":"1.104.7-t","BackendState":"Running","Self":{"Online":true}}`, true},
		{"stopped", `{"Version":"1.104.7-t","BackendState":"Stopped"}`, false},
		{"needs login", `{"Version":"1.104.7-t","BackendState":"NeedsLogin"}`, false},
	}
	for _, tc := range tests {
		s, err := parseStatus([]byte(tc.json))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if s.Version != "1.104.7-t" || s.Connected() != tc.connected {
			t.Errorf("%s: got %+v connected=%v", tc.name, s, s.Connected())
		}
	}
}

func TestParseStatusInvalid(t *testing.T) {
	for _, in := range []string{`not json`, `{}`} {
		if _, err := parseStatus([]byte(in)); err == nil {
			t.Errorf("parseStatus(%q) succeeded, want error", in)
		}
	}
}
