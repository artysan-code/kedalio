package docs

import (
	"net/netip"
	"strings"
	"testing"
)

func TestAnAddressIsJudgedWithoutItsZone(t *testing.T) {
	if !IsPrivateIP(netip.MustParseAddr("64:ff9b::7f00:1%x")) {
		t.Error("a zone hides the range")
	}
	if _, err := CleanURL("http://[64:ff9b::7f00:1%25x]/"); err == nil || !strings.Contains(err.Error(), "private address") {
		t.Errorf("got %v", err)
	}
}

func TestARefusedConnectionDoesNotTellTheResolvedAddress(t *testing.T) {
	// a client of its own skips the check on the address's words, so the one on the connection is what answers
	_, err := (&Fetcher{Client: guarded()}).Get(ctx, "http://localhost:1/x", 10)
	if err == nil || !strings.Contains(err.Error(), "private address") {
		t.Fatalf("got %v", err)
	}
	for _, ip := range []string{"127.0.0.1", "::1"} {
		if strings.Contains(err.Error(), ip) {
			t.Errorf("the error tells %s: %v", ip, err)
		}
	}
}
