package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

// MaxOutput is the output cap of one answer, in tokens: reasoning models spend part of it thinking, and a smaller cap
// gives them empty answers (ADR 0012 §5).
const MaxOutput = 4096

// Request is what one answer sends: the instructions and the one user message. Nothing else leaves.
type Request struct {
	System string
	User   string
}

// Client talks to one provider at one base address with one key.
type Client struct {
	P    Provider
	Base *url.URL
	Key  string
	// HTTP is the client made by NewHTTPClient; tests give it a plain one.
	HTTP *http.Client
}

func (c *Client) url(path string) string { return c.Base.String() + path }

func (c *Client) auth(r *http.Request) {
	if c.P.Fmt == Messages {
		r.Header.Set("x-api-key", c.Key)
		r.Header.Set("anthropic-version", "2023-06-01")
		return
	}
	if c.Key != "" {
		r.Header.Set("Authorization", "Bearer "+c.Key)
	}
}

// Models lists the models the key may use, sorted. It is asked only once a key is given.
func (c *Client) Models(ctx context.Context) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url("/models"), nil)
	if err != nil {
		return nil, &Error{CodeFailed}
	}
	c.auth(req)
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, &Error{CodeUnreachable}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, statusError(resp)
	}
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out) != nil {
		return nil, &Error{CodeFailed}
	}
	var ids []string
	for _, m := range out.Data {
		// Google lists "models/<name>" and takes "<name>"
		if id := strings.TrimPrefix(m.ID, "models/"); id != "" {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids, nil
}

// body is the request of one answer in the provider's own format.
func (c *Client) body(model string, rq Request) ([]byte, string) {
	if c.P.Fmt == Messages {
		b, _ := json.Marshal(map[string]any{
			"model": model, "max_tokens": MaxOutput, "stream": true, "system": rq.System,
			"messages": []map[string]string{{"role": "user", "content": rq.User}},
		})
		return b, "/messages"
	}
	b, _ := json.Marshal(map[string]any{
		"model": model, "stream": true, c.P.CapField: MaxOutput,
		"messages": []map[string]string{{"role": "system", "content": rq.System}, {"role": "user", "content": rq.User}},
	})
	return b, "/chat/completions"
}

// Answer asks the model and passes its text to emit as it comes. It returns when the stream ends, or ctx does.
func (c *Client) Answer(ctx context.Context, model string, rq Request, emit func(string)) error {
	b, path := c.body(model, rq)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url(path), bytes.NewReader(b))
	if err != nil {
		return &Error{CodeFailed}
	}
	c.auth(req)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &Error{CodeUnreachable}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return statusError(resp)
	}
	n := 0
	err = ReadStream(resp.Body, c.P.Fmt, func(s string) { n += len(s); emit(s) })
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if n == 0 && (err == nil || CodeOf(err) == CodeCut) {
		return &Error{CodeEmpty}
	}
	return err
}

// statusError maps a refusal to a fixed code. The body is read (a little of it) only to tell "no credit" from "too many
// requests" and a missing model from a bad request; it is never kept or shown.
func statusError(resp *http.Response) error {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
	w := strings.ToLower(string(b))
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return &Error{CodeKey}
	case http.StatusPaymentRequired:
		return &Error{CodeCredit}
	case http.StatusNotFound:
		return &Error{CodeModel}
	case http.StatusTooManyRequests:
		if strings.Contains(w, "insufficient_quota") || strings.Contains(w, "credit") {
			return &Error{CodeCredit}
		}
		return &Error{CodeRate}
	case 529:
		return &Error{CodeRate}
	case http.StatusBadRequest:
		if strings.Contains(w, "credit balance") {
			return &Error{CodeCredit}
		}
		if strings.Contains(w, "model") && (strings.Contains(w, "not found") || strings.Contains(w, "does not exist") || strings.Contains(w, "invalid model")) {
			return &Error{CodeModel}
		}
	}
	return &Error{CodeFailed}
}
