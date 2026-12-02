package highlight

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/alecthomas/chroma/v2"
)

func classOfText(lines [][]Span, text string) (Class, bool) {
	for _, l := range lines {
		for _, s := range l {
			if strings.Contains(s.Text, text) {
				return s.Class, true
			}
		}
	}
	return Plain, false
}

func TestLinesGo(t *testing.T) {
	src := "package main\n\n// note\nfunc add() string {\n\treturn \"x\"\n}\n"
	lines, err := Lines(context.Background(), "a.go", src)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Class{"func": Keyword, "\"x\"": String, "// note": Comment, "add": Function}
	for text, class := range want {
		if got, ok := classOfText(lines, text); !ok || got != class {
			t.Errorf("%q: got class %v (found %v), want %v", text, got, ok, class)
		}
	}
}

func TestLinesMarkdown(t *testing.T) {
	lines, err := Lines(context.Background(), "a.md", "# Title\n\nSome `code` here\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 3 {
		t.Fatalf("got %d lines, want 3", len(lines))
	}
	if got, _ := classOfText(lines, "`code`"); got != String {
		t.Errorf("the code span has the class %v", got)
	}
}

func TestLinesCount(t *testing.T) {
	cases := map[string]int{
		"":              1,
		"a":             1,
		"a\n":           1,
		"a\n\nb":        3,
		"a\r\nb\r\n":    2,
		"a\r\n\r\nb":    3,
		"\n":            1,
		"a\n\n":         2,
		"x := 1\r\ny\n": 2,
	}
	for _, name := range []string{"a.go", "a.md", "a.unknownext"} {
		for src, want := range cases {
			lines, err := Lines(context.Background(), name, src)
			if err != nil {
				t.Fatal(err)
			}
			if len(lines) != want {
				t.Errorf("%s %q: got %d lines, want %d", name, src, len(lines), want)
			}
			for _, l := range lines {
				for _, s := range l {
					if strings.ContainsAny(s.Text, "\r\n") || s.Text == "" {
						t.Errorf("%s %q: bad span %q", name, src, s.Text)
					}
				}
			}
		}
	}
}

func TestLinesMerge(t *testing.T) {
	lines, _ := Lines(context.Background(), "a.txt", "hello world\n")
	want := [][]Span{{{Text: "hello world", Class: Plain}}}
	if !reflect.DeepEqual(lines, want) {
		t.Errorf("got %v, want %v", lines, want)
	}
}

func TestLinesUnknownExtension(t *testing.T) {
	lines, err := Lines(context.Background(), "a.unknownext", "just words\nmore words")
	if err != nil {
		t.Fatal(err)
	}
	want := [][]Span{{{Text: "just words"}}, {{Text: "more words"}}}
	if !reflect.DeepEqual(lines, want) {
		t.Errorf("got %v, want %v", lines, want)
	}
}

func TestLinesCancel(t *testing.T) {
	src := strings.Repeat("(/*{[<'`", 10000)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	lines, err := Lines(ctx, "a.go", src)
	elapsed := time.Since(start)
	t.Logf("elapsed %v, err %v", elapsed, err)
	if elapsed > time.Second {
		t.Fatalf("Lines took %v", elapsed)
	}
	if err == nil && lines == nil {
		t.Error("nil lines with nil error")
	}
	if err != nil && (lines != nil || err != context.DeadlineExceeded) {
		t.Errorf("got %v lines and error %v", len(lines), err)
	}
}

func TestLinesCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	lines, err := Lines(ctx, "a.go", "package main\n")
	if lines != nil || err != context.Canceled {
		t.Errorf("got %v and %v", lines, err)
	}
}

func TestLinesConcurrent(t *testing.T) {
	src := strings.Repeat("package main\n\nfunc f() int { return 42 } // c\n", 200)
	results := make([][][]Span, 8)
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], _ = Lines(context.Background(), "a.go", src)
		}()
	}
	wg.Wait()
	for i := 1; i < len(results); i++ {
		if !reflect.DeepEqual(results[0], results[i]) {
			t.Fatalf("result %d differs", i)
		}
	}
}

func TestClassOf(t *testing.T) {
	cases := map[chroma.TokenType]Class{
		chroma.Error:                Plain,
		chroma.Keyword:              Keyword,
		chroma.KeywordType:          Type,
		chroma.Name:                 Name,
		chroma.NameFunction:         Function,
		chroma.NameClass:            Type,
		chroma.LiteralString:        String,
		chroma.LiteralStringDouble:  String,
		chroma.LiteralNumberInteger: Number,
		chroma.Operator:             Operator,
		chroma.OperatorWord:         Operator,
		chroma.Punctuation:          Punctuation,
		chroma.Comment:              Comment,
		chroma.CommentPreproc:       Comment,
		chroma.Text:                 Plain,
		chroma.TextWhitespace:       Plain,
	}
	for tt, want := range cases {
		if got := ClassOf(tt); got != want {
			t.Errorf("%v: got %v, want %v", tt, got, want)
		}
	}
}

func TestTooLarge(t *testing.T) {
	if TooLarge(MaxBytes, MaxLines) {
		t.Error("the limits are inclusive")
	}
	if !TooLarge(MaxBytes+1, 1) || !TooLarge(1, MaxLines+1) {
		t.Error("a value above a limit must be too large")
	}
}

func TestCacheEvictsOldest(t *testing.T) {
	c := NewCache(2)
	c.Put("a", [][]Span{{{Text: "a"}}})
	c.Put("b", nil)
	c.Get("a")
	c.Put("c", nil)
	if _, ok := c.Get("b"); ok {
		t.Error("b must be evicted")
	}
	if _, ok := c.Get("a"); !ok {
		t.Error("a must stay")
	}
	if _, ok := c.Get("c"); !ok {
		t.Error("c must stay")
	}
}

func TestCacheConcurrent(t *testing.T) {
	c := NewCache(4)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 500 {
				k := fmt.Sprint((i + j) % 10)
				c.Put(k, nil)
				c.Get(k)
			}
		}()
	}
	wg.Wait()
	if len(c.entries) > 4 {
		t.Errorf("cache holds %d entries", len(c.entries))
	}
}

func TestKey(t *testing.T) {
	if Key("a.go", "x") != Key("a.go", "x") {
		t.Error("the key is not stable")
	}
	if Key("a.go", "x") == Key("a.go", "y") || Key("a.go", "x") == Key("b.go", "x") {
		t.Error("different input gives the same key")
	}
}

func BenchmarkLines5k(b *testing.B) {
	src := strings.Repeat("func f(a int) string {\n\treturn \"x\" // c\n}\n\n", 1250)
	for b.Loop() {
		Lines(context.Background(), "a.go", src)
	}
}

func TestLinesReturnsAtDeadline(t *testing.T) {
	src := strings.Repeat("a", 20000)
	for _, name := range []string{"a.desktop", "a.plt"} {
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		start := time.Now()
		lines, err := Lines(ctx, name, src)
		cancel()
		if d := time.Since(start); d > 400*time.Millisecond {
			t.Errorf("%s: Lines took %v", name, d)
		}
		if lines == nil && err == nil {
			t.Errorf("%s: nil lines with nil error", name)
		}
		if err != nil && lines != nil {
			t.Errorf("%s: lines with error %v", name, err)
		}
	}
}

func TestLinesInvalidUTF8(t *testing.T) {
	content := "a := \"\xff\xfe\"\nb\n"
	lines, err := Lines(context.Background(), "a.go", content)
	if err != nil {
		t.Fatal(err)
	}
	want := [][]Span{{{Text: "a := \"\xff\xfe\"", Class: Plain}}, {{Text: "b", Class: Plain}}}
	if !reflect.DeepEqual(lines, want) {
		t.Errorf("got %v", lines)
	}
}

func TestLinesKeepsInnerCarriageReturn(t *testing.T) {
	cases := map[string][]string{
		"a\rb\n":      {"a\rb"},
		"a\r\nb\r\n":  {"a", "b"},
		"a\r\r\nb":    {"a\r", "b"},
		"x := 1\rend": {"x := 1\rend"},
		"last line\r": {"last line"},
	}
	for content, want := range cases {
		lines, err := Lines(context.Background(), "a.go", content)
		if err != nil {
			t.Fatal(err)
		}
		if got := lineTexts(lines); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %q, want %q", content, got, want)
		}
	}
}

func lineTexts(lines [][]Span) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		for _, s := range l {
			out[i] += s.Text
		}
	}
	return out
}

func TestLinesTextEqualsContent(t *testing.T) {
	root := runtime.GOROOT()
	exts := map[string]int{".go": 12, ".md": 5, ".html": 5, ".json": 5, ".sh": 5, ".s": 8}
	taken := map[string]int{}
	total := 0
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		ext := filepath.Ext(p)
		if err != nil || d.IsDir() || taken[ext] >= exts[ext] {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil || len(data) > 100000 || !utf8.Valid(data) {
			return nil
		}
		taken[ext]++
		total++
		content := string(data)
		lines, err := Lines(context.Background(), p, content)
		if err != nil {
			t.Errorf("%s: %v", p, err)
			return nil
		}
		want := strings.Split(strings.TrimSuffix(strings.ReplaceAll(content, "\r\n", "\n"), "\n"), "\n")
		got := lineTexts(lines)
		if !reflect.DeepEqual(got, want) {
			for i := range want {
				if i >= len(got) || got[i] != want[i] {
					t.Errorf("%s: line %d differs", p, i+1)
					break
				}
			}
		}
		return nil
	})
	if total == 0 {
		t.Skip("GOROOT has no source")
	}
	t.Logf("%d files checked: %v", total, taken)
}
