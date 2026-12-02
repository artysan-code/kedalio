package search

import (
	"context"
	"encoding/json"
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

func TestEmbedErrorNeverHoldsTheAPIKey(t *testing.T) {
	const key = "xxxx-yyyy-xxxx-yyyy"
	// an endpoint that refuses, and one that cannot be reached whose address holds the key, as a proxy's might
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "bad key "+r.Header.Get("Authorization"), http.StatusUnauthorized)
	}))
	defer bad.Close()
	gone := httptest.NewServer(http.NotFoundHandler())
	url := gone.URL + "/" + key
	gone.Close()
	for _, u := range []string{bad.URL, url} {
		_, err := NewOpenAIEmbedder(EmbedConfig{URL: u, Model: "m", APIKey: key}).Embed(context.Background(), []string{"q"})
		if err == nil {
			t.Fatalf("%s: no error", u)
		}
		if strings.Contains(err.Error(), key) {
			t.Errorf("error holds the key: %v", err)
		}
	}
}
