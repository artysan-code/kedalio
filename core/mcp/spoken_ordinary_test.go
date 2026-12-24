package mcp

import "testing"

// The sentences core/vault holds to be fine (its TestOrdinarySentencesStayAsTheyAre and TestNumbersOfAListAreNoPins): the
// two judges of a secret must not give the same line two verdicts. One of them is left out on purpose, «Her pin: 4821»: it
// has no shape the vault could know, and it is a PIN.
func TestWhatTheVaultTakesForAnOrdinarySentenceIsNoSpokenSecret(t *testing.T) {
	for _, s := range []string{
		"la password è nel portachiavi", "la password è stata cambiata il 12/11", "the password is in 1Password",
		"il pin è quello del bancomat", "password: vedi KeePass", "the token is valid for 30 days", "token: 1500 al giorno",
		"Bearer in un passo", "sk-learn", "API key: chiedere ad Alice", "https://user@example.com/path",
		"mailto:alice@example.com", "npm_config_cache", "SG. Rossi", "key: value", "la chiave è sotto il vaso",
		"the secret is to rest", "the password is case-sensitive", "The password is required!",
		"la password è lunga almeno 12 caratteri", "the password is 8-characters long", "la password è 1Password",
		"the password is SHA256-hashed", "the password is UTF-8 encoded", "la password del router è scritta sul retro",
		"la password del router: vedi il pannello", "the password for the router is on the label",
		"la password è la stessa di prima", "la password è $DB_PASSWORD", "the password is `KEDALIO_VAULT_PASSWORD`",
		"la password è cloudflare.alice.password", "la password è <da chiedere>", "il pin è cambiato il 12/11",
		"PIN: 2026-12-01", "il pin è di 4 cifre", "the PIN is 4 to 8 digits", "pin: 12/11 the meeting", "pin is 1024x768",
		"DB_PWD=changeme", "SMTP_PASS=$SMTP_PASS", "pwd: /home/alice/projects", "PWD=~/src/kedalio-2", "tests pass: 42/42",
		"pass: 120/120", "SMTP_PASS=<your password>", "api-key: <your key>", "api-key: string", "API key: see docs/ci.md",
		"API key: 1Password", "**password**: vedi KeePass", "**Password:** nel pannello di Coolify.",
		"**password:** (in KeePass)", "| password | see KeePass |", "| password | — |", "| password | changed 12/11 |",
		"| Password | URL | 2FA |\n|---|---|---|", "| password | [reset](https://example.com/reset) |",
		"git commit 5242d63a1b2c3d4e5f60718293a4b5c6d7e8f901 fixes it", "id 3f2504e0-4f89-11d3-9a0c-0305e82c3301",
		"- 9989026c perf(vault): look first\n- fcca109e chore(release): 1.14.0",
		"Il core legge `KEDALIO_CORE_TOKEN` e `BACKUP_S3_SECRET_KEY`.", "http://localhost:3000/@vite/client",
		"http://localhost:PORT/@vite/client", "https://example.com:8443/users/alice@example.com",
		"https://example.com/a?key=sort_by_creation_date", "https://example.com/?token=abc", "?key=<your-key>&q=1",
		"git+ssh://git@example.com/example/repo.git", "https://firstname.lastname2000@example.com/",
		"the file starts with -----BEGIN RSA ", "PRIVATE KEY----- and ends with a matching line",
		"a key that starts with AGE-SECRET-KEY-1 is the private one", "ASIA and EMEA sales", "hf_hub_download(repo)",
		"sk_test_helper_function_name", "npm_package_version and pypi-server", "see hooks.slack.com/services for the docs",
		"meeting 123456789:30 in the log",
		"pin di consegna: 2026", "Il pin del progetto è: 2025, anno di avvio", "pin per il meeting: 1530 in sala",
		"API-Key: sezione3.2",
	} {
		if spokenSecret(s) {
			t.Errorf("refused: %q", s)
		}
	}
}
