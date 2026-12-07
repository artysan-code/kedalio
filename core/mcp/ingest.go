package mcp

import (
	"context"
	"strings"

	"kedalio/protocol"
)

// An ingest token is for an outside tool (a call recorder) that may only drop things in: a text document into the one
// collection chosen when the token was made, and a line into the inbox, where the owner places it. It reads nothing: not
// the memory, not the collections, not the tasks. Its policy (ingestPolicy) names the two tools; what is inside them is
// narrowed here, before the op runs, and a refusal is the default for everything not named.

// IngestPolicy is the name `tokens create -policy` and the named_tokens table give it.
const IngestPolicy = "ingest"

const ingestMayList = "memory_sources (op add_document, with text, into its own collection) and memory_write (op append, where inbox, one line)"

// ingestKey carries the collection a request's ingest token was made for.
type ingestKey struct{}

// ingestWrite is what memory_write allows an ingest token: one line appended to the inbox, and nothing else.
func (s *Server) ingestWrite(ctx context.Context, a protocol.MemoryWrite) error {
	if a.Op != "append" || a.Where != "inbox" {
		return refusal("op", "an ingest token only appends one line to the inbox", "use op append with where inbox")
	}
	if strings.Contains(strings.TrimSpace(a.Text), "\n") {
		return refusal("text", "an ingest token appends one line", "send one line per call")
	}
	return s.cloudWrite(ctx, a)
}

// checkSource is the policy's judgement of a memory_sources call, nil when it lets it through.
func (s *Server) checkSource(ctx context.Context, a protocol.MemorySources) error {
	if p := s.policyOf(ctx); p != nil && p.source != nil {
		return p.source(s, ctx, a)
	}
	return nil
}

// ingestSource is what memory_sources allows an ingest token: add_document of pasted text into its collection. Fetching
// an address and sending bytes (base64) are refused, so what lands is text the caller wrote, screened as any text is.
func (s *Server) ingestSource(ctx context.Context, a protocol.MemorySources) error {
	if a.Op != "add_document" {
		return refusal("op", "an ingest token only adds documents", "use op add_document")
	}
	want, _ := ctx.Value(ingestKey{}).(string)
	if want == "" || a.Collection != want {
		return refusal("collection", "an ingest token adds to one collection only", "pass collection "+want)
	}
	if a.URL != "" {
		return refusal("url", "an ingest token does not fetch addresses", "send the text with file_name and text")
	}
	if a.Base64 != nil {
		return refusal("base64", "an ingest token sends text only", "send the text with file_name and text")
	}
	if a.Text == nil {
		return refusal("text", "an ingest token sends text", "give file_name and text")
	}
	// the same name would replace a document: an ingest token drops things in, it does not overwrite
	ds, err := s.collections.Documents(ctx, a.Collection)
	if err != nil {
		return err
	}
	name := strings.TrimSpace(a.FileName)
	for _, d := range ds {
		if d.Origin == name {
			return refusal("file_name", "a document named "+name+" is already in the collection, and an ingest token does not replace one",
				"use another file_name, for example with the date")
		}
	}
	return nil
}
