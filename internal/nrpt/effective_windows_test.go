package nrpt

import (
	"slices"
	"testing"
)

func TestParseEffective(t *testing.T) {
	got, err := parseEffective([]byte(`[
		{"Namespace":".example.com","NameServers":"100.100.100.100;fd7a:115c:a1e0::53"},
		{"Namespace":".single.example","NameServers":"10.0.0.1"},
		{"Namespace":".directaccess.example","NameServers":""}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	want := []EffectiveRule{
		{".example.com", []string{"100.100.100.100", "fd7a:115c:a1e0::53"}},
		{".single.example", []string{"10.0.0.1"}},
		{".directaccess.example", nil},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d rules, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Namespace != want[i].Namespace || !slices.Equal(got[i].NameServers, want[i].NameServers) {
			t.Errorf("rule %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestParseEffectiveEmpty(t *testing.T) {
	got, err := parseEffective([]byte("[]\r\n"))
	if err != nil || len(got) != 0 {
		t.Fatalf("parseEffective([]) = %v, %v", got, err)
	}
}

func TestParseEffectiveInvalid(t *testing.T) {
	if _, err := parseEffective([]byte(`[{"Namespace":".x","NameServers":["a"]}]`)); err == nil {
		t.Fatal("expected error for unexpected server shape")
	}
}
