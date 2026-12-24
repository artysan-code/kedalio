package vault

import (
	"go/ast"
	"go/parser"
	"go/token"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// ordinary is 1.3 KB of Markdown prose with no secret in it, what most stored revisions are.
var ordinary = strings.Repeat("## Notes\n\nThe **deploy** runs after the green check: see [the steps](docs/ci.md) and ask Alice "+
	"when the image is late. Il server riparte da solo, poi si controlla la pagina di stato.\n\n"+
	"- [ ] write the summary, 12/11 at 10:30\n- [x] rename `core/memory` helpers\n\n| step | owner |\n|---|---|\n| build | Ada |\n\n", 4)

func BenchmarkScanOrdinaryProse(b *testing.B) {
	b.SetBytes(int64(len(ordinary)))
	for b.Loop() {
		ShapeKinds(ordinary)
		SecretPairs(ordinary)
		MaskField("", ordinary)
	}
}

// allPatterns is every pattern that is skipped on a text without its words.
func allPatterns() []pattern {
	return slices.Concat([]pattern{secretValue, credentialsInURL, slashPassword, tokenUser, queryKey}, shapeRes, pairShapes)
}

// plain is the reference: a regexp that matches a text the words would have skipped changes what is found.
func plain(t *testing.T, s string) {
	t.Helper()
	f := fold(s)
	for _, p := range allPatterns() {
		if !f.may(p) && p.MatchString(s) {
			t.Fatalf("%q: %s matches a text with none of %q", s, p, p.words)
		}
	}
	want := secretValue.ReplaceAllStringFunc(s, func(m string) string {
		if alreadyHidden(m) || bearerWord(m) {
			return m
		}
		return Hidden
	})
	if got := MaskValues(s); got != want {
		t.Fatalf("MaskValues(%q) = %q, plain %q", s, got, want)
	}
	for _, rule := range addressRules {
		want = rule.ReplaceAllStringFunc(s, func(m string) string {
			if m == urlCredentialsHidden {
				return m
			}
			return rule.hide(m)
		})
		got := s
		if f.may(rule.pattern) {
			got = rule.ReplaceAllStringFunc(s, func(m string) string {
				if m == urlCredentialsHidden {
					return m
				}
				return rule.hide(m)
			})
		}
		if got != want {
			t.Fatalf("%s on %q = %q, plain %q", rule.kind, s, got, want)
		}
	}
}

// literals is every string written in the package's tests, those joined with + too.
func literals(t *testing.T) []string {
	files, err := filepath.Glob("*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	var join func(ast.Expr) (string, bool)
	join = func(e ast.Expr) (string, bool) {
		switch x := e.(type) {
		case *ast.BasicLit:
			s, err := strconv.Unquote(x.Value)
			return s, x.Kind == token.STRING && err == nil
		case *ast.BinaryExpr:
			a, okA := join(x.X)
			b, okB := join(x.Y)
			return a + b, okA && okB
		}
		return "", false
	}
	for _, name := range files {
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if e, ok := n.(ast.Expr); ok {
				if s, ok := join(e); ok {
					out = append(out, s)
				}
			}
			return true
		})
	}
	return out
}

// fragments are secrets, halves of them, names, separators and prose, with the two letters (?i) folds beyond ASCII.
var fragments = []string{
	"ey", "J", "hbGci", ".", "xo", "xd-", "xb-", "gh", "p_", "o_", "github_", "pat_", "sk-", "ant-", "AK", "IA", "gl", "pat-",
	"kdl_", "Bearer", "bearer ", "BEARER ", "abc", "DEF", "0123456789", "Xk92mPq7", "-", "_", "%2F", "+", "/", "=", ":",
	"://", "@", "?", "&", " ", " ", " ", "\n", "\"", "'", "`", "*", "|", "(", ")", "{", "}", "$", "<", ">", ";", ",",
	"password", "PassWord", "passwd", "passphrase", "secret", "token", "TOKEN", "apikey", "api_key", "api-key", "API key",
	"private_key", "credential", "totp", "_pin", "pin", "pwd", "_pass", "dsn", "auth", "jwt", "connection_string",
	"session_id", "access_key_id", "è", " is ", "la ", " del router", "https", "example.com", "alice", "changeme",
	"ſ", "K", "İ", "é", "…", "‹hidden", "sk_live_", "rk_live_", "AIza", "GOCSPX-", "SG.", ":AA", "123456789",
	"hooks.slack.com/services/", "discord.com/api/webhooks/", "npm_", "pypi-AgE", "hf_", "ASIA", "1//0",
	"-----BEGIN ", "PRIVATE KEY", "-----", "-----END ", "AGE-SECRET-KEY-1", "key=", "ab12CD34ef56GH78ij90KL",
	"pa\u017f", "toKen", "\u017fecret", "to\u212aen", "s\u212a-",
}

func randomTexts(seed uint64, n int) []string {
	r := rand.New(rand.NewPCG(seed, seed))
	out := make([]string, n)
	for i := range out {
		var b strings.Builder
		for range 1 + r.IntN(24) {
			f := fragments[r.IntN(len(fragments))]
			switch r.IntN(8) {
			case 0:
				f = strings.ToUpper(f)
			case 1:
				f = strings.ToLower(f)
			}
			b.WriteString(f)
		}
		out[i] = b.String()
	}
	return out
}

func TestSkippingAPatternWithoutItsWordsChangesNothing(t *testing.T) {
	for _, s := range literals(t) {
		plain(t, s)
	}
	for _, s := range randomTexts(1, 12000) {
		plain(t, s)
	}
}
