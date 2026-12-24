package vault

import "regexp"

// The shapes of secrets added to the first four of valueShapes. (?-i:…) keeps a prefix in its own case where the words
// of a sentence could be taken for it.

type shape struct {
	expr, kind string
	// words are what the expression cannot match without, in lower case
	words []string
}

const (
	kindPrefix  = "token of a known prefix"
	kindWebhook = "webhook address"
	kindKey     = "private key"
)

// keyBlockExpr is a BEGIN line with its body, so that a text that only names the line is none; the END line may be missing.
// A JSON string writes the line breaks as \n.
const keyBlockExpr = `(?-i:-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----(?:(?:\s|\\[rn])+[A-Za-z-]+: [^\n\\]*)*` +
	`(?:(?:\s|\\[rn])+[A-Za-z0-9+/=]{16,})+(?:(?:(?:\s|\\[rn])+[A-Za-z0-9+/=]+){0,2}(?:\s|\\[rn])*` +
	`-----END [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----)?)`

var keyBlock = pattern{regexp.MustCompile(keyBlockExpr), []string{"private key"}}

var moreShapes = []shape{
	{`\b(?-i:(?:sk_live_|sk_test_|rk_live_)[A-Za-z0-9]{16,})`, kindPrefix, []string{"sk_live_", "sk_test_", "rk_live_"}},
	{`\b(?-i:AIza[\w-]{35,})`, kindPrefix, []string{"aiza"}},
	{`\b(?-i:GOCSPX-[\w-]{20,})`, kindPrefix, []string{"gocspx-"}},
	{`\b(?-i:SG\.[\w-]{16,}\.[\w-]{30,})`, kindPrefix, []string{"sg."}},
	{`\b(?-i:npm_[A-Za-z0-9]{36,})`, kindPrefix, []string{"npm_"}},
	{`\b(?-i:pypi-AgE[\w-]{20,})`, kindPrefix, []string{"pypi-"}},
	{`\b(?-i:hf_[A-Za-z0-9]{30,})`, kindPrefix, []string{"hf_"}},
	{`\b(?-i:ASIA[A-Z0-9]{16})\b`, kindPrefix, []string{"asia"}},
	{`\b1//0[\w-]{30,}`, kindPrefix, []string{"1//0"}},
	// Telegram's: the bot's number, then 35 characters starting with AA
	{`(?:\bbot|\b)\d{8,10}:(?-i:AA)[\w-]{33}`, "bot token", []string{":aa"}},
	{`\bhooks\.slack\.com/(?:services|workflows|triggers)/[\w/-]*[A-Za-z0-9]{16,}`, kindWebhook, []string{"hooks.slack.com/"}},
	{`\bdiscord(?:app)?\.com/api/(?:v\d+/)?webhooks/\d+/[\w-]{30,}`, kindWebhook, []string{"/webhooks/"}},
	{keyBlockExpr, kindKey, []string{"private key"}},
	{`\b(?-i:AGE-SECRET-KEY-1[0-9A-Z]{40,})`, kindKey, []string{"age-secret-key-1"}},
}
