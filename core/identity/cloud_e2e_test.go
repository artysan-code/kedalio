package identity

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// connectAs registers a client with one redirect, takes it through the owner's consent and the code exchange, and
// answers its access token: what claude.ai or Claude Code does to add the connector.
func (r *rig) connectAs(t *testing.T, name, redirect string) string {
	t.Helper()
	anon := &http.Client{CheckRedirect: r.owner.CheckRedirect}
	res, client := r.postJSON(t, anon, "/oauth/register", map[string]any{"redirect_uris": []string{redirect}, "client_name": name}, "Sec-Fetch-Site", "cross-site")
	id, _ := client["client_id"].(string)
	if res.StatusCode != 201 || id == "" {
		t.Fatalf("register %s: %d %v", name, res.StatusCode, client)
	}
	verifier := randomToken(32)
	agree := url.Values{"client_id": {id}, "redirect_uri": {redirect}, "response_type": {"code"}, "state": {"s"},
		"code_challenge": {pkce(t, verifier)}, "code_challenge_method": {"S256"}, "resource": {r.srv.URL + "/mcp"}, "decision": {"allow"}}
	nonce, a := r.stepUpFor(t, agree)
	res = r.postForm(t, r.owner, "/oauth/authorize", withStepUp(t, agree, nonce, a))
	back, _ := url.Parse(res.Header.Get("Location"))
	if res.StatusCode != 302 || back.Scheme+"://"+back.Host+back.Path != redirect {
		t.Fatalf("consent for %s: %d %v", name, res.StatusCode, back)
	}
	res = r.postForm(t, anon, "/oauth/token", url.Values{"grant_type": {"authorization_code"}, "code": {back.Query().Get("code")},
		"client_id": {id}, "redirect_uri": {redirect}, "code_verifier": {verifier}}, "Sec-Fetch-Site", "cross-site")
	tok := readJSONBody(t, res)
	access, _ := tok["access_token"].(string)
	if res.StatusCode != 200 || access == "" {
		t.Fatalf("token for %s: %d %v", name, res.StatusCode, tok)
	}
	return access
}

func toolsOf(t *testing.T, s *sdk.ClientSession) []string {
	t.Helper()
	res, err := s.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range res.Tools {
		names = append(names, tl.Name)
	}
	return names
}

// The connector added on claude.ai (its callback is the client's only redirect) at full is the owner over real requests:
// the same tools/list as Claude Code on a loopback redirect, its pages written for real and signed as from the web.
func TestAClientRegisteredWithClaudeAisCallbackIsTheOwnerSignedAsCloud(t *testing.T) {
	r := newRig(t)
	r.setupPasskey(t)
	cloud := r.connectAs(t, "Claude", "https://claude.ai/api/mcp/auth_callback")
	local := r.connectAs(t, "Claude Code", "http://127.0.0.1:43210/callback")

	cs, err := r.mcpClient(t, cloud)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	ls, err := r.mcpClient(t, local)
	if err != nil {
		t.Fatal(err)
	}
	defer ls.Close()

	if cloudTools, localTools := toolsOf(t, cs), toolsOf(t, ls); !slices.Equal(cloudTools, localTools) {
		t.Errorf("the cloud lists %v, the local client %v", cloudTools, localTools)
	}

	for s, c := range map[*sdk.ClientSession]struct{ path, by string }{
		cs: {"notes/kettle.md", "oauth:Claude [cloud]"},
		ls: {"notes/bicycle.md", "oauth:Claude Code"},
	} {
		res, err := s.CallTool(ctx, &sdk.CallToolParams{Name: "memory_write", Arguments: map[string]any{
			"op": "write", "path": c.path, "body": "# " + c.path + "\n\nWritten in a chat.\n", "distinct": true}})
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %v", c.path, res, err)
		}
		if text := res.Content[0].(*sdk.TextContent).Text; strings.Contains(text, `"refused":true`) {
			t.Fatalf("%s refused: %s", c.path, text)
		}
		if h, _ := r.store.History(ctx, c.path); len(h) != 1 || h[0].By != c.by {
			t.Errorf("%s recorded by: %v", c.path, h)
		}
	}
}
