package online

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"strings"
)

// CheckPath answers the check from outside, and only to who holds the key in Settings; to anybody else it is whatever
// the core answers there.
const CheckPath = "/.well-known/kedalio-check"

const checkHeader = "X-Kedalio-Check"

type checkAnswer struct {
	Proof string `json:"proof"`
	// Visitor is the address the limits count this request under.
	Visitor string `json:"visitor"`
}

func sign(key, what, nonce string) string {
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(what + "\n" + nonce))
	return hex.EncodeToString(m.Sum(nil))
}

// Handler is the core behind a way in. It answers for its own address only (a page open in this computer's browser can
// reach the loopback port under a name of its own, and must find nothing there), never in the clear, and it proves to
// `online` that it is the one the address leads to.
func Handler(next http.Handler, s Settings, visitor func(*http.Request) string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, port, err := net.SplitHostPort(host); err == nil && port == "443" {
			host = h
		}
		if !strings.EqualFold(host, s.Host()) {
			http.Error(w, "this Kedalio answers at its own address only", http.StatusMisdirectedRequest)
			return
		}
		if strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "http") {
			if r.Method == http.MethodGet || r.Method == http.MethodHead {
				http.Redirect(w, r, s.Address+r.URL.RequestURI(), http.StatusPermanentRedirect)
			} else {
				// what it carried has already travelled in the clear: say no instead of repeating it
				http.Error(w, "https only", http.StatusForbidden)
			}
			return
		}
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		if nonce, mac, ok := strings.Cut(r.Header.Get(checkHeader), "."); ok && s.Key != "" && r.URL.Path == CheckPath &&
			hmac.Equal([]byte(mac), []byte(sign(s.Key, "ask", nonce))) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			_ = json.NewEncoder(w).Encode(checkAnswer{Proof: sign(s.Key, "answer", nonce), Visitor: visitor(r)})
			return
		}
		next.ServeHTTP(w, r)
	})
}
