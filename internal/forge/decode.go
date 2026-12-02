package forge

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode"
)

const snippetBytes = 200

// OutputError says that the output of a tool is not the expected JSON.
type OutputError struct {
	Tool    string
	Snippet string
	Err     error
}

func (e *OutputError) Error() string {
	who := "output"
	if e.Tool != "" {
		who = e.Tool + " output"
	}
	return fmt.Sprintf("%s is not valid JSON (%v): %s", who, e.Err, e.Snippet)
}

func (e *OutputError) Unwrap() error { return e.Err }

// Snippet returns the first 200 bytes of data on one line, with no control character.
func Snippet(data []byte) string {
	cut := len(data) > snippetBytes
	if cut {
		data = data[:snippetBytes]
	}
	text := strings.ToValidUTF8(string(data), "?")
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)
	text = strings.Join(strings.Fields(text), " ")
	if cut {
		text += "..."
	}
	return text
}

// DecodeJSON decodes one JSON value from the output of a tool.
func DecodeJSON(tool string, stdout []byte, v any) error {
	if len(bytes.TrimSpace(stdout)) == 0 {
		return &OutputError{Tool: tool, Err: io.ErrUnexpectedEOF, Snippet: "(empty)"}
	}
	dec := json.NewDecoder(bytes.NewReader(stdout))
	if err := dec.Decode(v); err != nil {
		return &OutputError{Tool: tool, Err: err, Snippet: Snippet(stdout)}
	}
	if _, err := dec.Token(); err != io.EOF {
		return &OutputError{Tool: tool, Err: fmt.Errorf("data after the value"), Snippet: Snippet(stdout)}
	}
	return nil
}

// DecodeStream decodes JSON values that follow each other. An array adds its elements.
// Any other value adds itself. It reads "[...][...]" and one value per line.
func DecodeStream[T any](tool string, stdout []byte) ([]T, error) {
	dec := json.NewDecoder(bytes.NewReader(stdout))
	out := []T{}
	for {
		var raw json.RawMessage
		err := dec.Decode(&raw)
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return out, &OutputError{Tool: tool, Err: err, Snippet: Snippet(stdout)}
		}
		if len(raw) > 0 && raw[0] == '[' {
			var items []T
			if err := json.Unmarshal(raw, &items); err != nil {
				return out, &OutputError{Tool: tool, Err: err, Snippet: Snippet(raw)}
			}
			out = append(out, items...)
			continue
		}
		var item T
		if err := json.Unmarshal(raw, &item); err != nil {
			return out, &OutputError{Tool: tool, Err: err, Snippet: Snippet(raw)}
		}
		out = append(out, item)
	}
}
