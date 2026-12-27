package diff

import "testing"

func TestMergedTextsHoldEachSideOnce(t *testing.T) {
	tr := newTrio(t)
	tr.set("a\nb\nc\nd\n", "a\nc\nS3\nd\n", "a\nc\n", true, true, true)
	s, u := tr.diffs(fullContext, true, true)
	m, err := Merge(s, u)
	if err != nil {
		t.Fatal(err)
	}
	if got := OldText(m.File); got != "a\nb\nc\nd" {
		t.Errorf("OldText %q, want the lines of HEAD", got)
	}
	if got := NewText(m.File); got != "a\nc" {
		t.Errorf("NewText %q, want the lines of the working tree", got)
	}
}

func TestPlainDiffTextsDoNotChange(t *testing.T) {
	f := File{Lines: []Line{ctx(1, 1, "a"), rem(2, "b"), add(2, "c"), {Kind: Gap, Text: "@@"}, ctx(3, 3, "d")}}
	if got := OldText(f); got != "a\nb\nd" {
		t.Errorf("OldText %q", got)
	}
	if got := NewText(f); got != "a\nc\nd" {
		t.Errorf("NewText %q", got)
	}
}
