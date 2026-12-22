package instance

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"kedalio/core/identity"
)

type bearerAs string

func (b bearerAs) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

// Nothing is left to approve from a client: a model handed a live code could be told to send it out.
func TestClientsApproveApprovesNothingAndGivesNoCode(t *testing.T) {
	o := testOptions(t.TempDir())
	o.PublicURL = "https://core.example.com"
	ctx, stop := context.WithCancel(context.Background())
	inst, err := o.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// the context ends first: Close waits for what runs under it
	defer func() {
		stop()
		inst.Close()
	}()
	srv := httptest.NewServer(inst.Handler)
	defer srv.Close()

	auth := identity.NewAuth(inst.DB, o.PublicURL)
	code, err := auth.NewPairCode(ctx, identity.PurposePair, identity.ScopeFull)
	if err != nil {
		t.Fatal(err)
	}
	c := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil)
	s, err := c.Connect(ctx, &sdk.StreamableClientTransport{Endpoint: srv.URL + "/mcp", DisableStandaloneSSE: true,
		HTTPClient: &http.Client{Transport: bearerAs(o.Token)}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	list, err := s.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range list.Tools {
		if tl.Name == "clients_approve" {
			t.Error("clients_approve is still listed")
		}
	}
	for _, confirm := range []bool{false, true} {
		res, err := s.CallTool(ctx, &sdk.CallToolParams{Name: "clients_approve", Arguments: map[string]any{"code": code.Code, "confirm": confirm, "host": "x"}})
		if err != nil {
			t.Fatal(err)
		}
		said := res.Content[0].(*sdk.TextContent).Text
		if !res.IsError || !strings.Contains(said, "nothing was approved") || !strings.Contains(said, "`kedalio-core pair`") {
			t.Errorf("confirm %v: %v %q", confirm, res.IsError, said)
		}
		if strings.Contains(said, code.Code) {
			t.Error("the answer carries the code")
		}
	}
	if u, err := auth.PairStatus(ctx, code.ID); err != nil || u.Used || u.Ended != nil {
		t.Errorf("the code was touched: %+v %v", u, err)
	}
}
