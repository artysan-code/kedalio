package search

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func TestEmbedSendsTheAPIKeyAsBearerOnlyWhenSet(t *testing.T) {
	var auth atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth.Store(r.Header.Values("Authorization"))
		json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"index": 0, "embedding": []float32{1}}}})
	}))
	defer srv.Close()
	for _, tc := range []struct {
		key  string
		want []string
	}{{"xxxx-yyyy-xxxx-yyyy", []string{"Bearer xxxx-yyyy-xxxx-yyyy"}}, {"", nil}} {
		if _, err := NewOpenAIEmbedder(EmbedConfig{URL: srv.URL, Model: "m", APIKey: tc.key}).Embed(context.Background(), []string{"q"}); err != nil {
			t.Fatal(err)
		}
		if got, _ := auth.Load().([]string); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("key %q: Authorization = %q, want %q", tc.key, got, tc.want)
		}
	}
}

func TestKeyedEmbedDoesNotFollowARedirect(t *testing.T) {
	var elsewhere atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { elsewhere.Add(1) }))
	defer target.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/v1/embeddings", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	_, err := NewOpenAIEmbedder(EmbedConfig{URL: srv.URL, Model: "m", APIKey: "xxxx-yyyy-xxxx-yyyy"}).Embed(context.Background(), []string{"q"})
	if !errors.Is(err, errBadAnswer) || !strings.Contains(err.Error(), "HTTP 307") {
		t.Errorf("err = %v, want the HTTP 307 error", err)
	}
	if elsewhere.Load() != 0 {
		t.Error("the redirect was followed with the key")
	}
}

func TestEmbedErrorNeverHoldsTheAPIKey(t *testing.T) {
	const key = "xxxx-yyyy-xxxx-yyyy"
	// an unreachable endpoint whose address holds the key, as a proxy's might: the transport error quotes the address,
	// so this is where redaction does its work (a status error never carries the answer's body)
	gone := httptest.NewServer(http.NotFoundHandler())
	url := gone.URL + "/" + key
	gone.Close()
	_, err := NewOpenAIEmbedder(EmbedConfig{URL: url, Model: "m", APIKey: key}).Embed(context.Background(), []string{"q"})
	if err == nil {
		t.Fatal("no error")
	}
	if strings.Contains(err.Error(), key) || !strings.Contains(err.Error(), "[redacted]") {
		t.Errorf("error = %v, want the key replaced by [redacted]", err)
	}
}
