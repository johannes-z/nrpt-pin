package diag

import (
	"context"
	"net"
	"testing"
	"time"
)

// serveDNS answers every UDP query on a loopback port with the given RCODE and no records.
func serveDNS(t *testing.T, rcode byte) string {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			resp := append([]byte(nil), buf[:n]...)
			resp[2] |= 0x80                       // QR: this is a response
			resp[3] = resp[3]&0x70 | 0x80 | rcode // RA set, RCODE replaced
			for i := 6; i < 12; i++ {             // no answer, authority or additional records
				resp[i] = 0
			}
			conn.WriteTo(resp, from)
		}
	}()
	return conn.LocalAddr().String()
}

func TestLookupViaNXDOMAINIsAnswered(t *testing.T) {
	addr := serveDNS(t, 3)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := LookupVia(ctx, addr, "missing.ts-dns-proxy-test.invalid")
	if err == nil {
		t.Fatal("expected NXDOMAIN error")
	}
	if !Answered(err) {
		t.Fatalf("NXDOMAIN must count as answered, got %v", err)
	}
}

func TestLookupViaServfailIsNotAnswered(t *testing.T) {
	addr := serveDNS(t, 2)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := LookupVia(ctx, addr, "broken.ts-dns-proxy-test.invalid")
	if err == nil || Answered(err) {
		t.Fatalf("SERVFAIL must not count as answered, got %v", err)
	}
}

func TestLookupViaUnreachable(t *testing.T) {
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := conn.LocalAddr().String()
	conn.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err = LookupVia(ctx, addr, "host.ts-dns-proxy-test.invalid")
	if err == nil || Answered(err) {
		t.Fatalf("closed port must not count as answered, got %v", err)
	}
}
