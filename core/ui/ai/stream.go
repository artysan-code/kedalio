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
// "unreachable". The pieces are not cut at any boundary: a "[[" may end one and start the next.
func ReadStream(r io.Reader, f Format, emit func(string)) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), maxLine)
	done := false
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
		var fin bool
		var err error
		if f == Messages {
			piece, fin, err = messagesEvent(data)
		} else {
			piece, fin, err = chatEvent(data)
		}
		if err != nil {
			return err
		}
		if piece != "" {
			emit(piece)
		}
		if fin {
			done = true
			break
		}
	}
	if !done {
		return &Error{CodeUnreachable}
	}
	return nil
}

func messagesEvent(data string) (piece string, fin bool, err error) {
	var ev struct {
		Type  string `json:"type"`
		Delta struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"delta"`
		Error struct {
			Type string `json:"type"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(data), &ev) != nil {
		return "", false, &Error{CodeFailed}
	}
	switch ev.Type {
	case "content_block_delta":
		if ev.Delta.Type == "text_delta" {
			return ev.Delta.Text, false, nil
		}
	case "message_stop":
		return "", true, nil
	case "error":
		return "", false, &Error{codeOfWords(ev.Error.Type)}
	}
	return "", false, nil
}

func chatEvent(data string) (piece string, fin bool, err error) {
	if data == "[DONE]" {
		return "", true, nil
	}
	var ev struct {
		Choices []struct {
			Delta struct {
				Content string `json:"content"`
			} `json:"delta"`
		} `json:"choices"`
		Error *struct {
			Type string `json:"type"`
			Code any    `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(data), &ev) != nil {
		return "", false, &Error{CodeFailed}
	}
	if ev.Error != nil {
		w := ev.Error.Type
		if s, ok := ev.Error.Code.(string); ok {
			w += " " + s
		}
		return "", false, &Error{codeOfWords(w)}
	}
	if len(ev.Choices) > 0 {
		return ev.Choices[0].Delta.Content, false, nil
	}
	return "", false, nil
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
