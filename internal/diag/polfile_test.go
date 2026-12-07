package diag

import (
	"bytes"
	"encoding/binary"
	"testing"
	"unicode/utf16"
)

func utf16z(s string) []byte {
	var b bytes.Buffer
	for _, u := range append(utf16.Encode([]rune(s)), 0) {
		binary.Write(&b, binary.LittleEndian, u)
	}
	return b.Bytes()
}

func polRecord(key, value string, typ uint32, data []byte) []byte {
	var b bytes.Buffer
	sep := func(c rune) { binary.Write(&b, binary.LittleEndian, uint16(c)) }
	sep('[')
	b.Write(utf16z(key))
	sep(';')
	b.Write(utf16z(value))
	sep(';')
	binary.Write(&b, binary.LittleEndian, typ)
	sep(';')
	binary.Write(&b, binary.LittleEndian, uint32(len(data)))
	sep(';')
	b.Write(data)
	sep(']')
	return b.Bytes()
}

func polFile(records ...[]byte) []byte {
	b := []byte("PReg\x01\x00\x00\x00")
	for _, r := range records {
		b = append(b, r...)
	}
	return b
}

func TestParsePol(t *testing.T) {
	dword := []byte{1, 0, 0, 0}
	file := polFile(
		polRecord(`Software\Policies\Microsoft\Windows NT\DNSClient`, "RegistrationEnabled", 4, dword),
		polRecord(`Software\Policies\Microsoft\Windows NT\DNSClient\DnsPolicyConfig`, "", 0, nil),
	)
	entries, err := ParsePol(file)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d entries, want 2", len(entries))
	}
	if e := entries[0]; e.Key != `Software\Policies\Microsoft\Windows NT\DNSClient` || e.Value != "RegistrationEnabled" || e.Type != 4 || !bytes.Equal(e.Data, dword) {
		t.Errorf("entry 0 = %+v", e)
	}
	if e := entries[1]; e.Key != `Software\Policies\Microsoft\Windows NT\DNSClient\DnsPolicyConfig` || e.Value != "" || len(e.Data) != 0 {
		t.Errorf("entry 1 = %+v", e)
	}
}

func TestParsePolEmpty(t *testing.T) {
	entries, err := ParsePol(polFile())
	if err != nil || len(entries) != 0 {
		t.Fatalf("ParsePol(header only) = %v, %v", entries, err)
	}
}

func TestParsePolRejectsCorruptInput(t *testing.T) {
	good := polRecord(`Software\Key`, "Value", 1, utf16z("x"))
	tests := map[string][]byte{
		"bad magic": append([]byte("XReg\x01\x00\x00\x00"), good...),
		"truncated": polFile(good[:len(good)-3]),
		"bad size":  polFile(bytes.Replace(good, []byte{4, 0, 0, 0}, []byte{0xff, 0, 0, 0}, 1)),
	}
	for name, in := range tests {
		if _, err := ParsePol(in); err == nil {
			t.Errorf("%s: ParsePol succeeded, want error", name)
		}
	}
}
