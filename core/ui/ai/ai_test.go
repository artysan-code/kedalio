package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"
)

const messagesStream = `event: message_start
data: {"type":"message_start","message":{"id":"m1"}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"See [[pro"}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"jects/garden]] now"}}

event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"thinking_delta","thinking":"hmm"}}

event: message_stop
data: {"type":"message_stop"}

`

const chatStream = `: OPENROUTER PROCESSING

data: {"choices":[{"delta":{"role":"assistant","content":""}}]}

data: {"choices":[{"delta":{"content":"See [["}}]}

data: {"choices":[{"delta":{"content":"projects/garden]] now"}}]}

data: {"choices":[]}

data: [DONE]

`

func collect(t *testing.T, r io.Reader, f Format) (string, error) {
	t.Helper()
	var sb strings.Builder
	err := ReadStream(r, f, func(s string) { sb.WriteString(s) })
	return sb.String(), err
}

func TestStreamsOfBothFormats(t *testing.T) {
	for _, c := range []struct {
		name string
		f    Format
		in   string
	}{{"messages", Messages, messagesStream}, {"chat", Chat, chatStream}} {
		// whole, and one byte per read: a line and a "[[" cut across reads must not change the text
		for how, r := range map[string]io.Reader{"whole": strings.NewReader(c.in), "bytes": iotest.OneByteReader(strings.NewReader(c.in))} {
			got, err := collect(t, r, c.f)
			if err != nil || got != "See [[projects/garden]] now" {
				t.Errorf("%s/%s: %q %v", c.name, how, got, err)
			}
		}
	}
}

func TestACutStreamIsUnreachable(t *testing.T) {
	cut := strings.TrimSuffix(chatStream, "data: [DONE]\n\n")
	// a connection that breaks is a cut stream; one that closes cleanly after text is how some servers end (no [DONE])
	broken := io.MultiReader(strings.NewReader(cut), iotest.ErrReader(io.ErrUnexpectedEOF))
	if _, err := collect(t, broken, Chat); CodeOf(err) != CodeUnreachable {
		t.Errorf("chat: %v", err)
	}
	if got, err := collect(t, strings.NewReader(cut), Chat); err != nil || got != "See [[projects/garden]] now" {
		t.Errorf("chat clean end: %q %v", got, err)
	}
	if _, err := collect(t, strings.NewReader(": ping\n\n"), Chat); CodeOf(err) != CodeUnreachable {
		t.Errorf("chat clean end without text: %v", err)
	}
	cut = messagesStream[:strings.Index(messagesStream, "event: message_stop")]
	if _, err := collect(t, strings.NewReader(cut), Messages); CodeOf(err) != CodeUnreachable {
		t.Errorf("messages: %v", err)
	}
}

func TestAnswerCutAtTheOutputLimitIsSaidAfterItsText(t *testing.T) {
	for name, c := range map[string]struct {
		f  Format
		in string
	}{
		"chat": {Chat, "data: {\"choices\":[{\"delta\":{\"content\":\"half\"}}]}\n\ndata: {\"choices\":[{\"delta\":{},\"finish_reason\":\"length\"}]}\n\ndata: [DONE]\n\n"},
		"messages": {Messages, "data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"half\"}}\n\n" +
			"data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"max_tokens\"}}\n\ndata: {\"type\":\"message_stop\"}\n\n"},
	} {
		got, err := collect(t, strings.NewReader(c.in), c.f)
		if got != "half" || CodeOf(err) != CodeCut {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
	// a normal stop is not a cut
	if _, err := collect(t, strings.NewReader("data: {\"choices\":[{\"delta\":{\"content\":\"x\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"), Chat); err != nil {
		t.Error(err)
	}
}

func TestErrorsInAStreamAreFixedCodes(t *testing.T) {
	for in, want := range map[string]string{
		`data: {"type":"error","error":{"type":"overloaded_error","message":"fk-secret"}}`:     CodeRate,
		`data: {"type":"error","error":{"type":"authentication_error","message":"fk-secret"}}`: CodeKey,
		`data: {"type":"error","error":{"type":"api_error","message":"fk-secret"}}`:            CodeFailed,
		`data: {"type":"error","error":{"type":"not_found_error","message":"model: x"}}`:       CodeModel,
	} {
		_, err := collect(t, strings.NewReader(in+"\n\n"), Messages)
		if CodeOf(err) != want || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: %v", in, err)
		}
	}
	_, err := collect(t, strings.NewReader(`data: {"error":{"type":"insufficient_quota","code":"insufficient_quota","message":"fk-secret"}}`+"\n\n"), Chat)
	if CodeOf(err) != CodeCredit || strings.Contains(err.Error(), "secret") {
		t.Errorf("chat: %v", err)
	}
}

// fake is a provider: it records the last request and answers as the test says.
type fake struct {
	*httptest.Server
	path string
	hdr  http.Header
	body map[string]any
}

func newFake(t *testing.T, h func(w http.ResponseWriter, r *http.Request)) *fake {
	f := &fake{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.path, f.hdr = r.URL.Path, r.Header.Clone()
		f.body = nil
		json.NewDecoder(r.Body).Decode(&f.body)
		h(w, r)
	}))
	t.Cleanup(f.Close)
	return f
}

func clientFor(t *testing.T, srv *fake, p Provider, key string) *Client {
	t.Helper()
	u, _ := url.Parse(srv.URL + "/v1")
	return &Client{P: p, Base: u, Key: key, HTTP: NewHTTPClient(u, Policy{})}
}

func sse(s string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, s)
	}
}

func TestRequestsAreInTheProvidersFormat(t *testing.T) {
	anth, _ := Lookup("anthropic")
	oai, _ := Lookup("openai")
	orp, _ := Lookup("openrouter")
	rq := Request{System: "be brief", User: "question and pages"}

	srv := newFake(t, sse(messagesStream))
	var got strings.Builder
	if err := clientFor(t, srv, anth, "fk-ant").Answer(context.Background(), "claude-x", rq, func(s string) { got.WriteString(s) }); err != nil {
		t.Fatal(err)
	}
	if srv.path != "/v1/messages" || srv.hdr.Get("x-api-key") != "fk-ant" || srv.hdr.Get("Authorization") != "" || srv.hdr.Get("anthropic-version") == "" {
		t.Errorf("anthropic: %s %v", srv.path, srv.hdr)
	}
	if srv.body["max_tokens"] != float64(MaxOutput) || srv.body["stream"] != true || srv.body["system"] != "be brief" || srv.body["model"] != "claude-x" {
		t.Errorf("anthropic body: %v", srv.body)
	}
	if got.String() != "See [[projects/garden]] now" {
		t.Error(got.String())
	}

	srv = newFake(t, sse(chatStream))
	if err := clientFor(t, srv, oai, "fk-oai").Answer(context.Background(), "gpt-x", rq, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if srv.path != "/v1/chat/completions" || srv.hdr.Get("Authorization") != "Bearer fk-oai" || srv.hdr.Get("x-api-key") != "" {
		t.Errorf("openai: %s %v", srv.path, srv.hdr)
	}
	if _, old := srv.body["max_tokens"]; old || srv.body["max_completion_tokens"] != float64(MaxOutput) {
		t.Errorf("openai names the cap max_completion_tokens: %v", srv.body)
	}
	srv = newFake(t, sse(chatStream))
	if err := clientFor(t, srv, orp, "k").Answer(context.Background(), "m", rq, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if srv.body["max_tokens"] != float64(MaxOutput) {
		t.Errorf("openrouter body: %v", srv.body)
	}
	// the key is in a header and nowhere in the body
	if b, _ := json.Marshal(srv.body); strings.Contains(string(b), `"k"`) && strings.Contains(string(b), "Bearer") {
		t.Error("the key is in the body")
	}
}

func TestEmptyKeyIsNoHeaderForACompatibleServer(t *testing.T) {
	comp, _ := Lookup("compatible")
	srv := newFake(t, sse(chatStream))
	if err := clientFor(t, srv, comp, "").Answer(context.Background(), "m", Request{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if _, ok := srv.hdr["Authorization"]; ok {
		t.Errorf("an empty key sent a header: %v", srv.hdr)
	}
}

func TestHTTPErrorsAreFixedCodesAndNoBodyLeaks(t *testing.T) {
	oai, _ := Lookup("openai")
	for _, c := range []struct {
		status int
		body   string
		want   string
	}{
		{401, `{"error":"fk-leak"}`, CodeKey}, {403, `x`, CodeKey}, {402, `x`, CodeCredit},
		{404, `x`, CodeModel}, {429, `{"error":{"code":"insufficient_quota"}}`, CodeCredit}, {429, `{"error":"slow down"}`, CodeRate},
		{529, `x`, CodeRate}, {400, `{"error":{"message":"Your credit balance is too low"}}`, CodeCredit},
		{400, `{"error":{"message":"The model gpt-0 does not exist"}}`, CodeModel}, {500, `fk-leak`, CodeFailed}, {302, `x`, CodeFailed},
	} {
		srv := newFake(t, func(w http.ResponseWriter, r *http.Request) {
			if c.status == 302 {
				w.Header().Set("Location", "http://example.com/")
			}
			w.WriteHeader(c.status)
			io.WriteString(w, c.body)
		})
		err := clientFor(t, srv, oai, "k").Answer(context.Background(), "m", Request{}, func(string) {})
		if CodeOf(err) != c.want || strings.Contains(err.Error(), "leak") {
			t.Errorf("%d %s: %v", c.status, c.body, err)
		}
	}
	// nothing listens: unreachable
	srv := newFake(t, nil)
	cl := clientFor(t, srv, oai, "k")
	srv.Close()
	if err := cl.Answer(context.Background(), "m", Request{}, func(string) {}); CodeOf(err) != CodeUnreachable {
		t.Errorf("closed: %v", err)
	}
}

func TestAnEmptyAnswerIsNamed(t *testing.T) {
	oai, _ := Lookup("openai")
	srv := newFake(t, sse("data: [DONE]\n\n"))
	if err := clientFor(t, srv, oai, "k").Answer(context.Background(), "m", Request{}, func(string) {}); CodeOf(err) != CodeEmpty {
		t.Error(err)
	}
}

func TestCancellingStopsTheCall(t *testing.T) {
	oai, _ := Lookup("openai")
	started := make(chan struct{})
	srv := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done()
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- clientFor(t, srv, oai, "k").Answer(ctx, "m", Request{}, func(string) {}) }()
	<-started
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("%v", err)
	}
}

func TestModelsAreListedAndSorted(t *testing.T) {
	g, _ := Lookup("google")
	srv := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"data":[{"id":"models/zeta"},{"id":"models/alpha"},{"id":""}]}`)
	})
	m, err := clientFor(t, srv, g, "k").Models(context.Background())
	if err != nil || len(m) != 2 || m[0] != "alpha" || m[1] != "zeta" || srv.path != "/v1/models" {
		t.Errorf("%v %v %s", m, err, srv.path)
	}
	bad := newFake(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) })
	if _, err := clientFor(t, bad, g, "k").Models(context.Background()); CodeOf(err) != CodeKey {
		t.Error(err)
	}
}

func TestAddressPolicy(t *testing.T) {
	for _, c := range []struct {
		scheme  string
		local   bool
		ip      string
		allowed bool
	}{
		{"https", false, "93.184.216.34", true}, {"https", false, "2606:2800:220:1::1", true},
		{"https", false, "127.0.0.1", false}, {"https", false, "::1", false}, {"https", false, "10.0.0.5", false},
		{"https", false, "192.168.1.9", false}, {"https", false, "172.16.0.1", false}, {"https", false, "169.254.169.254", false},
		{"https", false, "fe80::1", false}, {"https", false, "fd00::1", false}, {"https", false, "100.64.0.1", false},
		{"https", false, "0.0.0.0", false}, {"https", false, "::ffff:127.0.0.1", false}, {"https", false, "224.0.0.1", false},
		{"https", true, "192.168.1.9", true}, {"https", true, "127.0.0.1", true}, {"https", true, "93.184.216.34", true},
		{"http", false, "127.0.0.1", true}, {"http", false, "::1", true}, {"http", true, "192.168.1.9", false},
		{"http", true, "93.184.216.34", false},
		// ranges IsPrivate and friends miss
		{"https", false, "198.18.0.1", false}, {"https", false, "198.19.255.255", false}, {"https", false, "192.0.0.8", false},
		{"https", false, "240.0.0.1", false}, {"https", false, "255.255.255.255", false}, {"https", false, "100.127.255.255", false},
		{"https", false, "198.20.0.1", true}, {"https", false, "100.128.0.1", true},
		// an IPv6 address that carries an IPv4 one lands where that one lands
		{"https", false, "64:ff9b::7f00:1", false}, {"https", false, "64:ff9b::a00:5", false}, {"https", false, "64:ff9b::5db8:d822", true},
		{"https", false, "2002:7f00:1::1", false}, {"https", false, "2002:c0a8:109::1", false}, {"https", false, "2002:5db8:d822::1", true},
		{"https", true, "64:ff9b::7f00:1", true},
	} {
		if got := (Policy{Scheme: c.scheme, LocalNet: c.local}).allowed(netip.MustParseAddr(c.ip)); got != c.allowed {
			t.Errorf("%s local=%v %s: %v", c.scheme, c.local, c.ip, got)
		}
	}
}

func TestHTTPSToLoopbackIsRefusedAtTheDialer(t *testing.T) {
	// a test server on loopback, reached over https without the owner's tick: the dialer refuses before any byte
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("reached") }))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	oai, _ := Lookup("openai")
	cl := &Client{P: oai, Base: u, HTTP: NewHTTPClient(u, Policy{})}
	if err := cl.Answer(context.Background(), "m", Request{}, func(string) {}); CodeOf(err) != CodeUnreachable {
		t.Errorf("%v", err)
	}
}

func TestHTTPToAnotherHostIsRefusedAtTheDialer(t *testing.T) {
	u, _ := url.Parse("http://192.0.2.1:9/v1") // never dialled: the policy says no first
	oai, _ := Lookup("compatible")
	cl := &Client{P: oai, Base: u, HTTP: NewHTTPClient(u, Policy{LocalNet: true})}
	if err := cl.Answer(context.Background(), "m", Request{}, func(string) {}); CodeOf(err) != CodeUnreachable {
		t.Errorf("%v", err)
	}
}

func TestOnlyTheConfiguredHostIsCalled(t *testing.T) {
	srv := newFake(t, func(http.ResponseWriter, *http.Request) {})
	u, _ := url.Parse(srv.URL + "/v1")
	hc := NewHTTPClient(u, Policy{})
	r, _ := http.NewRequest("GET", "http://example.com/v1/models", nil)
	if _, err := hc.Do(r); err == nil {
		t.Error("another host was called")
	}
	if hc.Transport.(oneHost).rt.(*http.Transport).Proxy != nil {
		t.Error("a proxy is set")
	}
}

func TestNoRedirectIsFollowed(t *testing.T) {
	var hit bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit = true }))
	defer other.Close()
	srv := newFake(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL, http.StatusFound) })
	oai, _ := Lookup("compatible")
	u, _ := url.Parse(srv.URL + "/v1")
	cl := &Client{P: oai, Base: u, HTTP: NewHTTPClient(u, Policy{})}
	if err := cl.Answer(context.Background(), "m", Request{}, func(string) {}); CodeOf(err) != CodeFailed || hit {
		t.Errorf("%v hit=%v", err, hit)
	}
}

func TestTheAnswerIsCappedAt4MiB(t *testing.T) {
	oai, _ := Lookup("compatible")
	srv := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		chunk := `data: {"choices":[{"delta":{"content":"` + strings.Repeat("x", 60000) + `"}}]}` + "\n\n"
		for i := 0; i < 100; i++ {
			if _, err := io.WriteString(w, chunk); err != nil {
				return
			}
		}
	})
	var n int
	err := clientFor(t, srv, oai, "").Answer(context.Background(), "m", Request{}, func(s string) { n += len(s) })
	if err == nil || n > MaxBody {
		t.Errorf("read %d bytes: %v", n, err)
	}
}

func TestABodyOfExactlyTheLimitSucceedsAndOneMoreByteFails(t *testing.T) {
	for _, c := range []struct {
		size int
		ok   bool
	}{{MaxBody, true}, {MaxBody + 1, false}} {
		c := c
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", strconv.Itoa(c.size))
			io.CopyN(w, zeroReader{}, int64(c.size))
		}))
		u, _ := url.Parse(srv.URL)
		resp, err := NewHTTPClient(u, Policy{LocalNet: true}).Get(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		n, err := io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		srv.Close()
		if (err == nil) != c.ok || (c.ok && n != int64(c.size)) {
			t.Errorf("size %d: read %d, err %v", c.size, n, err)
		}
	}
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func TestTheHeadersOfAnAnswerAreCapped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Big", strings.Repeat("a", 100<<10))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	if resp, err := NewHTTPClient(u, Policy{LocalNet: true}).Get(srv.URL); err == nil {
		resp.Body.Close()
		t.Error("a 100 KiB header was accepted")
	}
}

func TestParseBase(t *testing.T) {
	comp, _ := Lookup("compatible")
	for in, ok := range map[string]bool{"http://localhost:11434/v1/": true, "https://llm.example.com": true, "ftp://x": false, "http://u:p@x": false,
		"https://x/v1?k=1": false, "": false, "https://": false, "//x": false} {
		if _, err := comp.ParseBase(in); (err == nil) != ok {
			t.Errorf("%q: %v", in, err)
		}
	}
	u, _ := comp.ParseBase("http://localhost:11434/v1/")
	if u.String() != "http://localhost:11434/v1" || !Loopback(u) {
		t.Error(u)
	}
	an, _ := Lookup("anthropic")
	if u, err := an.ParseBase("http://evil.example"); err != nil || u.Host != "api.anthropic.com" {
		t.Errorf("a typed address was used for a fixed provider: %v %v", u, err)
	}
}
