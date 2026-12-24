package mcp

import (
	"context"
	"strings"
	"unicode"

	"kedalio/core/memory/docs"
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
	if strings.IndexFunc(strings.TrimSpace(a.Text), isLineBreakOrControl) >= 0 {
		return refusal("text", "an ingest token appends one line, with no line break or control character", "send one plain line per call")
	}
	return s.cloudWrite(ctx, a)
}

// IngestMaxText is the most text one ingest call may carry, in bytes.
const IngestMaxText = 1 << 20

// isLineBreakOrControl is true for what could start a new line or forge structure in a page: \n, \r, the other control
// characters (tab included), U+2028 and U+2029.
func isLineBreakOrControl(r rune) bool { return unicode.IsControl(r) || r == ' ' || r == ' ' }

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
	if len(*a.Text) > IngestMaxText {
		return refusal("text", "an ingest token sends at most 1 MB of text per document", "split the text in parts, each with its own file_name")
	}
	// text is all this token drops in: nothing of it goes to the readers of binary formats
	if docs.NotText(a.FileName, []byte(*a.Text)) {
		return refusal("file_name", "an ingest token sends text formats only, not a PDF or a workbook", "name the file .txt or .md and send plain text")
	}
	// the title is written on the collection's hub page: one plain line
	if strings.IndexFunc(a.Title, isLineBreakOrControl) >= 0 {
		return refusal("title", "an ingest token's title is one plain line, with no line break or control character", "send a title on one line")
	}
	// a name already in the collection is refused where the document is added (Collections.AddNewDocument), atomically
	return nil
}
