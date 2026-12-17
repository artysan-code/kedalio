package main

import (
	"strings"
	"testing"
)

// The address printed for the owner to copy is the address the browser is sent to: its & are &, never &amp;.
func TestSignInNoticePrintsTheAddressAsIs(t *testing.T) {
	addr := "https://app.example.com/oauth/authorize?client_id=c1&code_challenge=x_y-z&code_challenge_method=S256&redirect_uri=http%3A%2F%2F127.0.0.1%3A4000%2Foauth%2Fcallback&resource=https%3A%2F%2Fapp.example.com%2Fmcp&response_type=code&scope=kedalio&state=s1"
	out := signInNotice("7K3F", addr)
	if strings.Contains(out, "&amp;") || strings.Contains(out, "&#") {
		t.Errorf("the terminal text is HTML-escaped: %q", out)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 2 || lines[1] != "  "+addr {
		t.Errorf("the address must be alone on its line, as it is: %q", lines)
	}
	if !strings.Contains(lines[0], "Kedalio page 7K3F") {
		t.Errorf("the code is not in the first line: %q", lines[0])
	}
}
