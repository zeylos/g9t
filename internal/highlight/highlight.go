package highlight

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
)

const (
	MaxBytes = 1 << 20
	MaxLines = 20000
)

// TooLarge reports whether a file is above the limits of colouring.
func TooLarge(size int64, lines int) bool {
	return size > MaxBytes || lines > MaxLines
}

// ClassOf maps a chroma token type to a Class.
func ClassOf(t chroma.TokenType) Class {
	switch t.Category() {
	case chroma.Keyword:
		if t == chroma.KeywordType {
			return Type
		}
		return Keyword
	case chroma.Name:
		switch t {
		case chroma.NameFunction, chroma.NameFunctionMagic:
			return Function
		case chroma.NameClass, chroma.NameBuiltin, chroma.NameBuiltinPseudo, chroma.NameNamespace:
			return Type
		}
		return Name
	case chroma.Literal:
		switch {
		case t.InSubCategory(chroma.LiteralString):
			return String
		case t.InSubCategory(chroma.LiteralNumber):
			return Number
		}
	case chroma.Operator:
		return Operator
	case chroma.Punctuation:
		return Punctuation
	case chroma.Comment:
		return Comment
	}
	return Plain
}

const analyseBytes = 16 << 10

type result struct {
	lines [][]Span
	err   error
}

// Lines colours content and returns the spans of each line.
func Lines(ctx context.Context, filename, content string) ([][]Span, error) {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	if !strings.HasSuffix(content, "\n") {
		content = strings.TrimSuffix(content, "\r")
	}
	count := strings.Count(strings.TrimSuffix(content, "\n"), "\n") + 1
	if !utf8.ValidString(content) {
		return plainLines(content, count), nil
	}
	done := make(chan result, 1)
	go func() {
		lines, err := colour(ctx, filename, content, count)
		done <- result{lines, err}
	}()
	select {
	case r := <-done:
		return r.lines, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func colour(ctx context.Context, filename, content string, count int) ([][]Span, error) {
	lexer := lexers.Match(filename)
	if lexer == nil {
		lexer = lexers.Analyse(content[:min(len(content), analyseBytes)])
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	if lexer == nil {
		lexer = lexers.Fallback
	}
	it, err := chroma.Coalesce(lexer).Tokenise(&chroma.TokeniseOptions{State: "root"}, content)
	if err != nil {
		return plainLines(content, count), nil
	}

	lines := make([][]Span, 1, count)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		tok := it()
		if tok == chroma.EOF {
			break
		}
		class := ClassOf(tok.Type)
		for i, part := range strings.Split(tok.Value, "\n") {
			if i > 0 {
				lines = append(lines, nil)
			}
			if part == "" {
				continue
			}
			last := len(lines) - 1
			if n := len(lines[last]); n > 0 && lines[last][n-1].Class == class {
				lines[last][n-1].Text += part
			} else {
				lines[last] = append(lines[last], Span{Text: part, Class: class})
			}
		}
	}
	for len(lines) < count {
		lines = append(lines, nil)
	}
	return lines[:count], nil
}

func plainLines(content string, count int) [][]Span {
	parts := strings.Split(strings.TrimSuffix(content, "\n"), "\n")
	lines := make([][]Span, count)
	for i, p := range parts {
		if p != "" {
			lines[i] = []Span{{Text: p, Class: Plain}}
		}
	}
	return lines
}
