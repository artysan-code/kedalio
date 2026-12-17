// Package ai is how the page's server asks a model provider for an answer, with the owner's own API key (ADR 0012).
// Two wire formats, standard library only; the hosts are a table here and never typed by the owner, but for the one
// "compatible" entry. Nothing in this package logs or returns a provider's error body: an error is a fixed Code.
package ai

import (
	"errors"
	"net/url"
	"strings"
)

// Format is the shape of the requests and of the stream a provider speaks.
type Format int

const (
	// Messages is Anthropic's Messages API (x-api-key).
	Messages Format = iota
	// Chat is OpenAI-compatible Chat Completions (Authorization: Bearer).
	Chat
)

// Provider is one row of the table.
type Provider struct {
	ID    string
	Label string
	Fmt   Format
	// Base is the address every path is added to, with its version prefix. Empty for the compatible entry, whose base
	// the owner types.
	Base string
	// CapField names the output cap in the request: OpenAI's reasoning models refuse the old name.
	CapField string
	// Compatible marks the entry with a typed base URL, whose key may be empty on loopback.
	Compatible bool
}

// Providers is the table, in the order the form shows it.
var Providers = []Provider{
	{ID: "anthropic", Label: "Anthropic", Fmt: Messages, Base: "https://api.anthropic.com/v1", CapField: "max_tokens"},
	{ID: "openai", Label: "OpenAI", Fmt: Chat, Base: "https://api.openai.com/v1", CapField: "max_completion_tokens"},
	{ID: "openrouter", Label: "OpenRouter", Fmt: Chat, Base: "https://openrouter.ai/api/v1", CapField: "max_tokens"},
	{ID: "google", Label: "Google AI Studio", Fmt: Chat, Base: "https://generativelanguage.googleapis.com/v1beta/openai", CapField: "max_tokens"},
	{ID: "compatible", Label: "Compatible", Fmt: Chat, CapField: "max_tokens", Compatible: true},
}

// Lookup finds a provider by its id.
func Lookup(id string) (Provider, bool) {
	for _, p := range Providers {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

// ErrBase is a base URL the compatible entry refuses.
var ErrBase = errors.New("the address must be http:// or https:// with a host, and no login, query or fragment")

// ParseBase reads the base URL of a provider: the table's own, or the one typed for "compatible" (rawBase). The result
// has no trailing slash.
func (p Provider) ParseBase(rawBase string) (*url.URL, error) {
	raw := p.Base
	if p.Compatible {
		raw = strings.TrimSpace(rawBase)
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return nil, ErrBase
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	return u, nil
}
