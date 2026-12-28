package host

import (
	"bytes"
	"testing"
)

func TestDPAPIRoundTrip(t *testing.T) {
	plain := []byte("cookie=测试会话\x00private")
	sealed, err := Protect(plain)
	if err != nil {
		t.Fatal(err)
	}
	if len(sealed) == 0 || bytes.Contains(sealed, plain) {
		t.Fatal("missing or unprotected DPAPI output")
	}
	data, err := Unprotect(sealed)
	if err != nil || !bytes.Equal(plain, data) {
		t.Fatalf("opening session: %v", err)
	}
	sealed[len(sealed)-1] ^= 1
	for _, invalid := range [][]byte{nil, plain, sealed} {
		if data, err := Unprotect(invalid); err == nil || data != nil {
			t.Fatal("accepted an invalid session")
		}
	}
	if _, err := Protect(nil); err == nil {
		t.Fatal("accepted empty input")
	}
}
