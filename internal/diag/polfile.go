package diag

import (
	"encoding/binary"
	"errors"
	"fmt"
	"unicode/utf16"
)

// PolEntry is one setting of a Group Policy Registry.pol file.
type PolEntry struct {
	Key   string
	Value string
	Type  uint32
	Data  []byte
}

// ParsePol decodes a Registry.pol file: a "PReg" header followed by UTF-16LE [key;value;type;size;data] records.
func ParsePol(b []byte) ([]PolEntry, error) {
	if len(b) < 8 || string(b[:4]) != "PReg" || binary.LittleEndian.Uint32(b[4:8]) != 1 {
		return nil, errors.New("not a version 1 Registry.pol file")
	}
	p := polReader{b: b[8:]}
	var entries []PolEntry
	for len(p.b) > 0 {
		var e PolEntry
		p.char('[')
		e.Key = p.string()
		p.char(';')
		e.Value = p.string()
		p.char(';')
		e.Type = p.uint32()
		p.char(';')
		size := p.uint32()
		p.char(';')
		e.Data = p.bytes(int(size))
		p.char(']')
		if p.err != nil {
			return nil, fmt.Errorf("Registry.pol entry %d: %w", len(entries)+1, p.err)
		}
		entries = append(entries, e)
	}
	return entries, nil
}

type polReader struct {
	b   []byte
	err error
}

func (p *polReader) bytes(n int) []byte {
	if p.err != nil {
		return nil
	}
	if n < 0 || n > len(p.b) {
		p.err = errors.New("truncated")
		return nil
	}
	out := p.b[:n]
	p.b = p.b[n:]
	return out
}

func (p *polReader) char(c uint16) {
	if b := p.bytes(2); p.err == nil && binary.LittleEndian.Uint16(b) != c {
		p.err = fmt.Errorf("expected %q", rune(c))
	}
}

func (p *polReader) uint32() uint32 {
	if b := p.bytes(4); p.err == nil {
		return binary.LittleEndian.Uint32(b)
	}
	return 0
}

// string reads a NUL-terminated UTF-16LE string.
func (p *polReader) string() string {
	var units []uint16
	for p.err == nil {
		b := p.bytes(2)
		if p.err != nil {
			break
		}
		u := binary.LittleEndian.Uint16(b)
		if u == 0 {
			break
		}
		units = append(units, u)
	}
	return string(utf16.Decode(units))
}
