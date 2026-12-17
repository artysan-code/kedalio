package ai

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

// Error codes: the only things the owner is ever told about a failed call. A provider's own words are never shown or
// logged, whatever they say (they may repeat a key or a prompt).
const (
	CodeKey         = "key"         // the key is wrong, or may not use this model
	CodeCredit      = "credit"      // no credit left on the account
	CodeModel       = "model"       // the model does not exist for this key
	CodeRate        = "rate"        // too many requests, or the provider is overloaded
	CodeUnreachable = "unreachable" // no answer at all, or the stream was cut
	CodeEmpty       = "empty"       // the model sent no text
	CodeFailed      = "failed"      // anything else
	// CodeCut is not a failure: the text is whole as far as it goes, and the model stopped at the output limit.
	CodeCut = "cut"
)

// Error is a failed call, as one of the fixed codes.
type Error struct{ Code string }

func (e *Error) Error() string { return "model provider: " + e.Code }

// CodeOf is the code of an error from this package, "failed" for any other.
func CodeOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return CodeFailed
}

// maxLine is the longest line of a stream that is read; a longer one is a broken provider.
const maxLine = 1 << 20

// ReadStream reads a server-sent stream in the given format and calls emit with each piece of text, in order. It
// returns nil only when the stream ended the way the format says (message_stop, or [DONE]); a stream that stops short is
// "unreachable". Some Chat servers close the connection without [DONE]: there a clean end after text counts as done.
// A stream that ended because the model reached the output limit returns the "cut" code, after all its text.
// The pieces are not cut at any boundary: a "[[" may end one and start the next.
func ReadStream(r io.Reader, f Format, emit func(string)) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), maxLine)
	done, cut, text := false, false, false
	for sc.Scan() {
		line := sc.Text()
		data, ok := strings.CutPrefix(line, "data:")
		if !ok { // event:, id:, comments (": OPENROUTER PROCESSING"), blank lines
			continue
		}
		data = strings.TrimSpace(data)
		if data == "" {
			continue
		}
		var piece string
		var fin, limit bool
		var err error
		if f == Messages {
			piece, fin, limit, err = messagesEvent(data)
		} else {
			piece, fin, limit, err = chatEvent(data)
		}
		if err != nil {
			return err
		}
		if piece != "" {
			text = true
			emit(piece)
		}
		cut = cut || limit
		if fin {
			done = true
			break
		}
	}
	// a read that failed is a cut connection; only a clean end of a Chat stream that gave text may stand for [DONE]
	if !done && !(f == Chat && text && sc.Err() == nil) {
		return &Error{CodeUnreachable}
	}
	if cut {
		return &Error{CodeCut}
	}
	return nil
}

func messagesEvent(data string) (piece string, fin, limit bool, err error) {
	var ev struct {
		Type  string `json:"type"`
		Delta struct {
			Type       string `json:"type"`
			Text       string `json:"text"`
			StopReason string `json:"stop_reason"`
		} `json:"delta"`
		Error struct {
			Type string `json:"type"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(data), &ev) != nil {
		return "", false, false, &Error{CodeFailed}
	}
	switch ev.Type {
	case "content_block_delta":
		if ev.Delta.Type == "text_delta" {
			return ev.Delta.Text, false, false, nil
		}
	case "message_delta":
		return "", false, ev.Delta.StopReason == "max_tokens", nil
	case "message_stop":
		return "", true, false, nil
	case "error":
		return "", false, false, &Error{codeOfWords(ev.Error.Type)}
	}
	return "", false, false, nil
}

func chatEvent(data string) (piece string, fin, limit bool, err error) {
	if data == "[DONE]" {
		return "", true, false, nil
	}
	var ev struct {
		Choices []struct {
			Delta struct {
				Content string `json:"content"`
			} `json:"delta"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Error *struct {
			Type string `json:"type"`
			Code any    `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(data), &ev) != nil {
		return "", false, false, &Error{CodeFailed}
	}
	if ev.Error != nil {
		w := ev.Error.Type
		if s, ok := ev.Error.Code.(string); ok {
			w += " " + s
		}
		return "", false, false, &Error{codeOfWords(w)}
	}
	if len(ev.Choices) > 0 {
		c := ev.Choices[0]
		return c.Delta.Content, false, c.FinishReason == "length", nil
	}
	return "", false, false, nil
}

// codeOfWords maps the type or code a provider names in a stream error to one of ours. Only these words are read; the
// text is dropped.
func codeOfWords(w string) string {
	w = strings.ToLower(w)
	switch {
	case strings.Contains(w, "authentication"), strings.Contains(w, "permission"), strings.Contains(w, "invalid_api_key"):
		return CodeKey
	case strings.Contains(w, "quota"), strings.Contains(w, "credit"), strings.Contains(w, "billing"):
		return CodeCredit
	case strings.Contains(w, "rate"), strings.Contains(w, "overloaded"):
		return CodeRate
	case strings.Contains(w, "not_found"), strings.Contains(w, "model_not"):
		return CodeModel
	}
	return CodeFailed
}
