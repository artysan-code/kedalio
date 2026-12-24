package vault

import (
	"slices"
	"strings"
	"testing"
)

// Every value here is made up, and joined from parts so that no scanner takes the test for a leak.
func joined(parts ...string) string { return strings.Join(parts, "") }

var (
	alnum36 = joined("a1B2c3D4e5F6", "g7H8i9J0kLmN", "oPqRsTuVwXyZ")
	clear1  = joined("Tramonto", "!2024")
	pemBody = joined("b3BlbnNzaC1rZXktdjEAAAAABG5vbmUA", "AAAEbm9uZQAAAAAAAAAB")
)

func TestNewShapesAreHiddenNamedAndRedacted(t *testing.T) {
	for _, c := range []struct{ text, secret, kind string }{
		{joined("sk_", "live_", alnum36), alnum36, "token of a known prefix"},
		{joined("sk_", "test_", alnum36), alnum36, "token of a known prefix"},
		{joined("rk_", "live_", alnum36), alnum36, "token of a known prefix"},
		{joined("AI", "za", alnum36), alnum36, "token of a known prefix"},
		{joined("GOC", "SPX-", alnum36), alnum36, "token of a known prefix"},
		{joined("SG", ".", alnum36[:22], ".", alnum36, "abcdefg"), alnum36, "token of a known prefix"},
		{joined("npm", "_", alnum36), alnum36, "token of a known prefix"},
		{joined("py", "pi-", "AgE", alnum36), alnum36, "token of a known prefix"},
		{joined("h", "f_", alnum36[:32]), alnum36[:32], "token of a known prefix"},
		{joined("AS", "IA", "Q3EGR7XKMN2PLD9F"), "Q3EGR7XKMN2PLD9F", "token of a known prefix"},
		{joined("1/", "/0g", alnum36), alnum36, "token of a known prefix"},
		{joined("123456789", ":AA", alnum36[:33]), alnum36[:33], "bot token"},
		{joined("https://api.telegram.org/bot123456789", ":AA", alnum36[:33], "/getMe"), alnum36[:33], "bot token"},
		{joined("https://hooks.slack", ".com/services/T00AB12CD/B00EF34GH/", alnum36[:24]), alnum36[:24], "webhook address"},
		{joined("https://discord", ".com/api/webhooks/1234567890/", alnum36), alnum36, "webhook address"},
		{joined("-----BEGIN OPENSSH ", "PRIVATE KEY-----\n", pemBody, "\nAAAAMwAAAAtzc2g=\n-----END OPENSSH ", "PRIVATE KEY-----"), pemBody, "private key"},
		{joined("-----BEGIN ", "PRIVATE KEY-----\\n", pemBody, "\\n-----END ", "PRIVATE KEY-----"), pemBody, "private key"},
		{joined("AGE-SECRET", "-KEY-1", strings.ToUpper(alnum36+alnum36[:22])), strings.ToUpper(alnum36), "private key"},
		{joined("redis://:", "S3cr3tpw9", "@db.example.com:6379"), "S3cr3tpw9", "credentials in an address"},
		{joined("https://", alnum36[:24], "@github.example.com/x.git"), alnum36[:24], "credentials in an address"},
		{joined("mysql://alice:", "pa@ssw0rd", "@db.example.com/x"), "ssw0rd", "credentials in an address"},
		{joined("postgres://alice:", "pa/ss9word", "@db.example.com/x"), "ss9word", "credentials in an address"},
		{joined("https://api.example.com/v1?key=", alnum36[:20], "&q=1"), alnum36[:20], "key in an address"},
		{joined("https://api.example.com/v1?q=1&api_", "key=", alnum36[:20]), alnum36[:20], "key in an address"},
		{joined("https://api.example.com/v1?to", "ken=", alnum36[:20]), alnum36[:20], "key in an address"},
	} {
		text := "see " + c.text + " here"
		if got := MaskField("", text); strings.Contains(got, c.secret) {
			t.Errorf("%q survives the mask: %q", c.text, got)
		}
		if k := ShapeKinds(text); !slices.Contains(k, c.kind) || strings.Contains(strings.Join(k, " "), c.secret) {
			t.Errorf("%q: kinds %v, want %s", c.text, k, c.kind)
		}
		got, n := Redact(text)
		if n == 0 || strings.Contains(got, c.secret) || !strings.HasPrefix(got, "see ") || !strings.HasSuffix(got, " here") {
			t.Errorf("%q: redacted %d to %q", c.text, n, got)
		}
		if again, n := Redact(got); again != got || n != 0 || len(ShapeKinds(got)) != 0 {
			t.Errorf("%q: a redacted text is still flagged (%d): %q %v", c.text, n, again, ShapeKinds(got))
		}
		plain(t, text)
	}
}

func TestNewPairNamesTablesAndProseAreSecretPairs(t *testing.T) {
	key := alnum36[:20]
	for _, c := range []struct{ text, name, secret string }{
		{"DB_PWD=" + clear1, "DB_PWD", clear1},
		{"SMTP_PASS=" + clear1, "SMTP_PASS", clear1},
		{"pwd: " + clear1, "pwd", clear1},
		{"api-key: " + key, "api-key", key},
		{"X-API-Key: " + key, "X-API-Key", key},
		{"API key: " + key, "API key", key},
		{"**password**: " + clear1, "password", clear1},
		{"**Password:** " + clear1, "Password", clear1},
		{"| password | " + clear1 + " |", "password", clear1},
		{"| **Password** | `" + clear1 + "` | note |", "Password", clear1},
		{"la password è " + clear1 + ".", "password", clear1},
		{"La password del router è " + clear1, "password", clear1},
		{"la password del router: " + clear1, "password", clear1},
		{"la password del wifi di casa è " + clear1, "password", clear1},
		{"the password is " + clear1, "password", clear1},
		{"The password for the router is «" + clear1 + "»", "password", clear1},
		{"il pin è 48213", "pin", "48213"},
		{"il pin del bancomat è 48213.", "pin", "48213"},
		{"the pin of the card is 4821", "pin", "4821"},
	} {
		p := SecretPairs(c.text)
		if len(p) != 1 || p[0].Name != c.name {
			t.Errorf("%q: %d pairs %v, want %s", c.text, len(p), p, c.name)
			continue
		}
		got, n := Redact(c.text)
		if n != 1 || strings.Contains(got, c.secret) || !strings.Contains(got, Hidden) {
			t.Errorf("%q: redacted %d to %q", c.text, n, got)
		}
		if again, n := Redact(got); again != got || n != 0 || len(SecretPairs(got)) != 0 {
			t.Errorf("%q: a redacted text is still flagged (%d): %q", c.text, n, again)
		}
	}
}

// These rules refuse an owner's write: an ordinary sentence must stay as it is and be allowed.
func TestOrdinarySentencesStayAsTheyAre(t *testing.T) {
	for _, s := range []string{
		"la password è nel portachiavi", "la password è stata cambiata il 12/11", "the password is in 1Password",
		"il pin è quello del bancomat", "password: vedi KeePass", "the token is valid for 30 days", "token: 1500 al giorno",
		"Bearer in un passo", "sk-learn", "API key: chiedere ad Alice", "https://user@example.com/path",
		"mailto:alice@example.com", "npm_config_cache", "SG. Rossi", "key: value",
		"la chiave è sotto il vaso", "the secret is to rest", "the password is case-sensitive",
		"The password is required!", "la password è lunga almeno 12 caratteri", "the password is 8-characters long",
		"la password è 1Password", "the password is SHA256-hashed", "the password is UTF-8 encoded",
		"la password del router è scritta sul retro", "la password del router: vedi il pannello",
		"the password for the router is on the label", "la password è la stessa di prima", "la password è $DB_PASSWORD",
		"the password is `KEDALIO_VAULT_PASSWORD`", "la password è cloudflare.alice.password", "la password è <da chiedere>",
		"il pin è cambiato il 12/11", "PIN: 2026-12-01", "il pin è di 4 cifre", "the PIN is 4 to 8 digits",
		"pin: 12/11 the meeting", "pin is 1024x768", "DB_PWD=changeme", "SMTP_PASS=$SMTP_PASS", "pwd: /home/alice/projects",
		"PWD=~/src/kedalio-2", "tests pass: 42/42", "pass: 120/120", "SMTP_PASS=<your password>",
		"api-key: <your key>", "api-key: string", "API key: see docs/ci.md", "API key: 1Password",
		"**password**: vedi KeePass", "**Password:** nel pannello di Coolify.", "**password:** (in KeePass)",
		"| password | see KeePass |", "| password | — |", "| password | changed 12/11 |", "| Password | URL | 2FA |\n|---|---|---|",
		"| password | [reset](https://example.com/reset) |", "git commit 5242d63a1b2c3d4e5f60718293a4b5c6d7e8f901 fixes it",
		"id 3f2504e0-4f89-11d3-9a0c-0305e82c3301", "- 9989026c perf(vault): look first\n- fcca109e chore(release): 1.14.0",
		"Il core legge `KEDALIO_CORE_TOKEN` e `BACKUP_S3_SECRET_KEY`.", "http://localhost:3000/@vite/client",
		"http://localhost:PORT/@vite/client", "https://example.com:8443/users/alice@example.com",
		"https://example.com/a?key=sort_by_creation_date", "https://example.com/?token=abc", "?key=<your-key>&q=1",
		"git+ssh://git@example.com/example/repo.git", "https://firstname.lastname2000@example.com/",
		joined("the file starts with -----BEGIN RSA ", "PRIVATE KEY----- and ends with a matching line"),
		"a key that starts with AGE-SECRET-KEY-1 is the private one", "ASIA and EMEA sales", "hf_hub_download(repo)",
		"sk_test_helper_function_name", "npm_package_version and pypi-server", "see hooks.slack.com/services for the docs",
		"meeting 123456789:30 in the log", "Alice keeps the key under the flowerpot. Her pin: 4821.",
	} {
		if MaskField("", s) != s || len(ShapeKinds(s)) > 0 || len(SecretPairs(s)) > 0 {
			t.Errorf("%q: mask %q, kinds %v, pairs %v", s, MaskField("", s), ShapeKinds(s), SecretPairs(s))
		}
		if got, n := Redact(s); got != s || n != 0 {
			t.Errorf("%q redacted to %q", s, got)
		}
		plain(t, s)
	}
}

// A key given as a value is redacted whole: a scan that then says «clean» must be right.
func TestAPrivateKeyInAPairIsRedactedWhole(t *testing.T) {
	line := "-----"
	body := strings.Repeat("b3BlbnNzaC1rZXktdjEAAAAA", 3)
	block := line + "BEGIN OPENSSH " + "PRIVATE KEY" + line + "\n" + body + "\n" + body + "\n" + line + "END OPENSSH " + "PRIVATE KEY" + line
	for _, name := range []string{"SSH_PRIVATE_KEY=", "secret: ", "password: ", "private_key = \""} {
		got, n := Redact("note\n" + name + block + "\nafter\n")
		if strings.Contains(got, body[:16]) || n == 0 {
			t.Errorf("%s: %d values, left %q", name, n, got)
		}
		if again, m := Redact(got); again != got || m != 0 {
			t.Errorf("%s: a redacted text changes again (%d): %q", name, m, again)
		}
	}
}

func TestNumbersOfAListAreNoPins(t *testing.T) {
	for _, s := range []string{"pin di consegna: 2026", "Il pin del progetto è: 2025, anno di avvio", "pin per il meeting: 1530 in sala", "API-Key: sezione3.2"} {
		if p := SecretPairs(s); len(p) > 0 {
			t.Errorf("%q is taken for a secret", s)
		}
	}
	if p := SecretPairs("il pin della sim è " + "48" + "213"); len(p) != 1 {
		t.Error("a pin said in a sentence passes")
	}
}
