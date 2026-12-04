package mcp

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

func TestOAuthPolicyFallbacksAreLoggedWithoutTheToken(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	const token = "tok-secret-value"
	unreadable := &Server{cfg: Config{Client: func(context.Context, string) (string, bool) { return "", false }}}
	unreadable.oauthPolicy(context.Background(), token)
	if got := logs.String(); !strings.Contains(got, "level=WARN") || !strings.Contains(got, "unreadable") {
		t.Errorf("no warning for an unreadable client: %q", got)
	}

	logs.Reset()
	badScope := &Server{cfg: Config{
		Client: func(context.Context, string) (string, bool) { return "oauth-c1", true },
		Scope:  func(context.Context, string) (string, error) { return "", errors.New("database is locked") },
	}}
	badScope.oauthPolicy(context.Background(), token)
	if got := logs.String(); !strings.Contains(got, "level=WARN") || !strings.Contains(got, "oauth-c1") || !strings.Contains(got, "database is locked") {
		t.Errorf("no warning with the client and the error for an unreadable scope: %q", got)
	}
	if strings.Contains(logs.String(), token) {
		t.Errorf("the token is in the log: %q", logs.String())
	}
}
