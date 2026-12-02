package forge

import (
	"errors"
	"strings"
	"testing"
)

type item struct {
	ID int `json:"id"`
}

func ids(items []item) []int {
	out := []int{}
	for _, i := range items {
		out = append(out, i.ID)
	}
	return out
}

func TestDecodeStream(t *testing.T) {
	cases := []struct {
		name, in string
		want     []int
	}{
		{"empty", "", []int{}},
		{"blank", " \n ", []int{}},
		{"one array", `[{"id":1},{"id":2}]`, []int{1, 2}},
		{"pages", `[{"id":1}][{"id":2}][]` + "\n" + `[{"id":3}]`, []int{1, 2, 3}},
		{"ndjson", "{\"id\":1}\n{\"id\":2}\n", []int{1, 2}},
		{"mixed", "[{\"id\":1}]\n{\"id\":2}", []int{1, 2}},
	}
	for _, c := range cases {
		got, err := DecodeStream[item]("glab", []byte(c.in))
		if err != nil || len(got) != len(c.want) {
			t.Errorf("%s: %v %v", c.name, got, err)
			continue
		}
		for i, id := range ids(got) {
			if id != c.want[i] {
				t.Errorf("%s: ids %v", c.name, ids(got))
			}
		}
	}
}

func TestDecodeStreamBad(t *testing.T) {
	for _, in := range []string{"<html>", `[{"id":1}] garbage`, `[{"id":"x"}]`, `{"id":1`} {
		_, err := DecodeStream[item]("glab", []byte(in))
		var oe *OutputError
		if !errors.As(err, &oe) || oe.Tool != "glab" {
			t.Errorf("%q: err = %v", in, err)
		}
	}
}

func TestDecodeJSON(t *testing.T) {
	var v item
	if err := DecodeJSON("gh", []byte(` {"id":7} `), &v); err != nil || v.ID != 7 {
		t.Fatalf("v = %+v err = %v", v, err)
	}
	for _, in := range []string{"", "  ", "not json", `{"id":1}{"id":2}`, "\x1b[31mred\x1b[0m"} {
		err := DecodeJSON("gh", []byte(in), &v)
		var oe *OutputError
		if !errors.As(err, &oe) {
			t.Errorf("%q: err = %v", in, err)
		}
	}
}

func TestSnippet(t *testing.T) {
	long := strings.Repeat("a", 300)
	s := Snippet([]byte(long))
	if len(s) != 203 || !strings.HasSuffix(s, "...") {
		t.Errorf("len = %d", len(s))
	}
	if got := Snippet([]byte("a\x1b[31m\n\tb\x00\xff")); strings.ContainsAny(got, "\x1b\n\t\x00") || !strings.HasPrefix(got, "a [31m b") {
		t.Errorf("got %q", got)
	}
	err := DecodeJSON("gh", []byte("<html>\n"+long), &item{})
	if !strings.Contains(err.Error(), "gh output is not valid JSON") || strings.Contains(err.Error(), "\n") {
		t.Errorf("err = %q", err)
	}
}
