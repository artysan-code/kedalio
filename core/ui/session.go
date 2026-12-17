package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// clientName is what the page calls itself to a core; a server lists it among the clients that signed in.
const clientName = "Kedalio page"

// callTimeout bounds one call: a core that does not answer shows as a slow state, not a page that never loads.
const callTimeout = 30 * time.Second

// session is a Caller over a connected MCP client session.
type session struct {
	cs *sdk.ClientSession
}

func newClient(version string) *sdk.Client {
	return sdk.NewClient(&sdk.Implementation{Name: clientName, Version: version}, nil)
}

func (s *session) Tools(ctx context.Context) ([]*sdk.Tool, error) {
	res, err := s.cs.ListTools(ctx, nil)
	if err != nil {
		return nil, wrapErr(err)
	}
	return res.Tools, nil
}

func (s *session) Call(ctx context.Context, tool string, args any) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	res, err := s.cs.CallTool(ctx, &sdk.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return nil, wrapErr(err)
	}
	var text strings.Builder
	for _, c := range res.Content {
		if t, ok := c.(*sdk.TextContent); ok {
			text.WriteString(t.Text)
		}
	}
	if res.IsError {
		return nil, refusalOf(text.String())
	}
	return json.RawMessage(text.String()), nil
}

func (s *session) Close() error { return s.cs.Close() }

func (s *session) Language() string {
	if r := s.cs.InitializeResult(); r != nil {
		return languageOf(r.Instructions)
	}
	return "en"
}

// Refusal is a core that answered "no" to a call, in its own words.
type Refusal struct{ Message string }

func (r *Refusal) Error() string { return r.Message }

// refusalOf turns an error answer ({errors: [{field, problem, fix}]} or plain text) into an error. The core's words
// are shown as text, never as markup (page.go escapes them).
func refusalOf(text string) error {
	var e struct {
		Errors []struct {
			Field   string `json:"field"`
			Problem string `json:"problem"`
			Fix     string `json:"fix"`
		} `json:"errors"`
	}
	if json.Unmarshal([]byte(text), &e) == nil && len(e.Errors) > 0 {
		x := e.Errors[0]
		msg := strings.TrimSpace(x.Field + ": " + x.Problem)
		switch {
		case x.Field == "what" && strings.Contains(x.Problem, "owner's reading"):
			return fmt.Errorf("%w: %s", ErrNeedsFull, msg)
		case x.Field == "what" || x.Field == "authors":
			return fmt.Errorf("%w: %s", ErrTooOld, msg)
		}
		return &Refusal{Message: msg}
	}
	return &Refusal{Message: strings.TrimSpace(text)}
}

var unauthorized = regexp.MustCompile(`(?i)\b401\b|\bunauthori[sz]ed\b`)

// wrapErr names a failed sign-in as such, so the page can offer to sign in again.
func wrapErr(err error) error {
	if err == nil {
		return nil
	}
	if unauthorized.MatchString(err.Error()) {
		return fmt.Errorf("%w: %v", ErrSignIn, err)
	}
	return err
}

// ConnectLocal starts `exe stdio -data dir` as a child and speaks MCP over its pipes. Whoever runs the page is the
// owner, as with any local client (docs/local.md). The child's stderr is the page's own, so a locked or missing
// database says so in the terminal.
func ConnectLocal(ctx context.Context, exe, data, version string) (Caller, error) {
	args := []string{"stdio"}
	if data != "" {
		args = append(args, "-data="+data)
	}
	cmd := exec.Command(exe, args...)
	cmd.Env = childEnv(os.Environ())
	cmd.Stderr = os.Stderr
	cs, err := newClient(version).Connect(ctx, &sdk.CommandTransport{Command: cmd}, nil)
	if err != nil {
		return nil, fmt.Errorf("start the local core: %w", err)
	}
	return &session{cs}, nil
}

// ServerURL checks the address of a server and returns its /mcp endpoint. https only, or http on a loopback address; no
// user name, password, query or fragment.
func ServerURL(raw string) (endpoint string, err error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", errors.New("the server address is not a web address (https://host)")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("the server address has no name, password, query or fragment in it")
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !isLoopback(u.Hostname()) {
			return "", errors.New("a server that is not on this computer must be https: a token would travel in the clear")
		}
	default:
		return "", errors.New("the server address starts with https://")
	}
	path := strings.TrimRight(u.Path, "/")
	if path == "" || path == "/mcp" {
		path = "/mcp"
	}
	u.Path = path
	return u.String(), nil
}

func isLoopback(h string) bool { return h == "localhost" || h == "127.0.0.1" || h == "::1" }

// sameHostOnly refuses a redirect to another host or from https to http: the sign-in and the token stay with the
// server the owner named.
func sameHostOnly(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("too many redirects")
	}
	first := via[0].URL
	if req.URL.Host != first.Host || (first.Scheme == "https" && req.URL.Scheme != "https") {
		return errors.New("the server redirected to another address: refused")
	}
	return nil
}

// childEnv is the environment of the local core the page starts: what a program needs to find its folders and the
// owner's own Kedalio settings, and nothing else, so no other secret of the shell the page was started from follows
// it. The server's token and the nightly job's are never among them.
func childEnv(env []string) []string {
	exact := map[string]bool{"PATH": true, "HOME": true, "USER": true, "LOGNAME": true, "TMPDIR": true, "TMP": true, "TEMP": true, "TZ": true,
		"LANG": true, "LANGUAGE": true, "SYSTEMROOT": true, "USERPROFILE": true, "APPDATA": true, "LOCALAPPDATA": true, "KEDALIO_EMBED_API_KEY": true}
	never := map[string]bool{"KEDALIO_CORE_TOKEN": true, "KEDALIO_UPKEEP_TOKEN": true, "KEDALIO_RECOVERY_CODE": true,
		"KEDALIO_AI_KEY": true, "KEDALIO_AI_PROVIDER": true, "KEDALIO_AI_BASE_URL": true}
	var out []string
	for _, e := range env {
		k, _, _ := strings.Cut(e, "=")
		if never[k] {
			continue
		}
		if exact[k] || strings.HasPrefix(k, "LC_") || strings.HasPrefix(k, "XDG_") || strings.HasPrefix(k, "KEDALIO_CORE_") {
			out = append(out, e)
		}
	}
	return out
}
