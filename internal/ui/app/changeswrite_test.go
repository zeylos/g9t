package app

import (
	"cmp"
	"slices"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

// selectRows starts a V selection on the row from and extends it to the row to.
func (h *harness) selectRows(from, to string) {
	h.t.Helper()
	h.goTo(from)
	h.keys("V")
	rows := h.rows()
	a, b := slices.Index(rows, from), slices.Index(rows, to)
	if a < 0 || b < 0 {
		h.t.Fatalf("rows %q and %q are not in %v", from, to, rows)
	}
	for ; a < b; a++ {
		h.keys("j")
	}
	for ; a > b; a-- {
		h.keys("k")
	}
}

// mixedFile has a staged hunk (line 3), a hunk with a staged removal, an index only row and an unstaged add (line 10), and two unstaged hunks (lines 15 and 18).
// Rows: -Sl03 +SS3 | -Sl10 -IS10 +UW10 | -Ul15 +UW15 | -Ul18
func mixedFile() trio {
	return trio{
		head:  stageLines(20, nil),
		index: stageLines(20, map[int]string{3: "S3", 10: "S10"}),
		work:  stageLines(20, map[int]string{3: "S3", 10: "W10", 15: "W15", 18: ""}),
	}
}

func mixedIndex(edits map[int]string) string {
	return stageLines(20, edits)
}

type writeCase struct {
	name  string
	files map[string]trio
	// setup changes the repository after trioRepo made it.
	setup func(t *testing.T, r *testutil.Repo)
	open  string
	at    string // the row of the cursor, or the first row of the selection
	to    string // the last row of the selection
	keys  []string
	msg   string
	// want holds the states that the real repository must have after the action. An empty field is not compared.
	want map[string]trio
	// idle means that no action starts.
	idle bool
	// title is the title of the confirmation of a discard; "Discard?" when empty.
	title string
}

func runWriteCase(t *testing.T, c writeCase) {
	t.Helper()
	r := trioRepo(t, c.files)
	if c.setup != nil {
		c.setup(t, r)
	}
	before := map[string]trio{}
	for p := range c.files {
		before[p] = state(t, r, p)
	}
	h := changesView(t, r)
	h.openBody(c.open)
	switch {
	case c.to != "":
		h.selectRows(c.at, c.to)
	case c.at != "":
		h.goTo(c.at)
	}
	discard := slices.Contains(c.keys, "<C-x>")
	h.keys(c.keys...)
	if discard && !c.idle {
		h.wantDialog(cmp.Or(c.title, "Discard?"))
		h.noOp()
		h.keys("y")
	}
	if c.idle {
		h.noOp()
	}
	h.finishAllOps()
	if c.msg != "" {
		h.wantExactMessage(c.msg)
	}
	for p, st := range before {
		want := c.want[p]
		got := state(t, r, p)
		if want.head == "" {
			want.head = st.head
		}
		if want.index == "" {
			want.index = st.index
		}
		if want.work == "" {
			want.work = st.work
		}
		if got != want {
			t.Errorf("%s:\n HEAD  %q want %q\n index %q want %q\n work  %q want %q", p, got.head, want.head, got.index, want.index, got.work, want.work)
		}
	}
}

func TestChangesWriteOnLines(t *testing.T) {
	t.Parallel()
	idx := func(m map[int]string) string { return mixedIndex(m) }
	cases := []writeCase{
		{name: "s on a staged hunk", at: "-Sl03", keys: []string{"s"}, idle: true, msg: "Nothing to stage in this hunk"},
		{name: "u on a staged hunk", at: "-Sl03", keys: []string{"u"}, msg: "Unstaged hunk (2 lines)",
			want: map[string]trio{"m.txt": {index: idx(map[int]string{10: "S10"})}}},
		{name: "s on the mixed hunk", at: "-Sl10", keys: []string{"s"}, msg: "Staged hunk (2 lines)",
			want: map[string]trio{"m.txt": {index: idx(map[int]string{3: "S3", 10: "W10"})}}},
		{name: "u on the mixed hunk", at: "-IS10", keys: []string{"u"}, msg: "Unstaged hunk (2 lines)",
			want: map[string]trio{"m.txt": {index: idx(map[int]string{3: "S3"})}}},
		{name: "s on an unstaged edit", at: "+UW15", keys: []string{"s"}, msg: "Staged hunk (2 lines)",
			want: map[string]trio{"m.txt": {index: idx(map[int]string{3: "S3", 10: "S10", 15: "W15"})}}},
		{name: "s on an unstaged removal", at: "-Ul18", keys: []string{"s"}, msg: "Staged hunk (1 line)",
			want: map[string]trio{"m.txt": {index: idx(map[int]string{3: "S3", 10: "S10", 18: ""})}}},
		{name: "u on an unstaged hunk", at: "-Ul15", keys: []string{"u"}, idle: true, msg: "Nothing to unstage in this hunk"},
		{name: "S works as s", at: "-Ul15", keys: []string{"S"}, msg: "Staged hunk (2 lines)",
			want: map[string]trio{"m.txt": {index: idx(map[int]string{3: "S3", 10: "S10", 15: "W15"})}}},
		{name: "U works as u", at: "-Sl03", keys: []string{"U"}, msg: "Unstaged hunk (2 lines)",
			want: map[string]trio{"m.txt": {index: idx(map[int]string{10: "S10"})}}},
		{name: "s on the added row of the mixed hunk", at: "+UW10", to: "+UW10", keys: []string{"s"}, msg: "Staged 1 line",
			want: map[string]trio{"m.txt": {index: idx(map[int]string{3: "S3", 10: "S10\nW10"})}}},
		{name: "s on the index only row", at: "-IS10", to: "-IS10", keys: []string{"s"}, msg: "Staged 1 line",
			want: map[string]trio{"m.txt": {index: idx(map[int]string{3: "S3", 10: ""})}}},
		{name: "u on the index only row gives the same index", at: "-IS10", to: "-IS10", keys: []string{"u"}, msg: "Unstaged 1 line",
			want: map[string]trio{"m.txt": {index: idx(map[int]string{3: "S3", 10: ""})}}},
		{name: "u on a staged removal row", at: "-Sl10", to: "-Sl10", keys: []string{"u"}, msg: "Unstaged 1 line",
			want: map[string]trio{"m.txt": {index: idx(map[int]string{3: "S3", 10: "l10\nS10"})}}},
		{name: "s on a selection of the mixed hunk", at: "-Sl10", to: "+UW10", keys: []string{"s"}, msg: "Staged 2 lines",
			want: map[string]trio{"m.txt": {index: idx(map[int]string{3: "S3", 10: "W10"})}}},
		{name: "u on a selection of the mixed hunk", at: "-Sl10", to: "+UW10", keys: []string{"u"}, msg: "Unstaged 2 lines",
			want: map[string]trio{"m.txt": {index: idx(map[int]string{3: "S3"})}}},
		{name: "s on a selection over two hunks", at: "-Sl10", to: "+UW15", keys: []string{"s"}, msg: "Staged 4 lines",
			want: map[string]trio{"m.txt": {index: idx(map[int]string{3: "S3", 10: "W10", 15: "W15"})}}},
		{name: "u on a selection over two hunks", at: "+SS3", to: "-Ul15", keys: []string{"u"}, msg: "Unstaged 3 lines",
			want: map[string]trio{"m.txt": {index: idx(map[int]string{3: ""})}}},
		{name: "s on a selection with no unstaged row", at: "-Sl03", to: "+SS3", keys: []string{"s"}, idle: true, msg: "Nothing to stage in the selection"},
		{name: "u on a selection with no staged row", at: "-Ul15", to: "+UW15", keys: []string{"u"}, idle: true, msg: "Nothing to unstage in the selection"},
		{name: "s on a selection that ends in a context row", at: "-Ul18", to: " l19", keys: []string{"s"}, msg: "Staged 1 line",
			want: map[string]trio{"m.txt": {index: idx(map[int]string{3: "S3", 10: "S10", 18: ""})}}},
		{name: "ctrl-x on an unstaged hunk", at: "-Ul15", keys: []string{"<C-x>"}, msg: "Discarded hunk (2 lines)",
			want: map[string]trio{"m.txt": {work: stageLines(20, map[int]string{3: "S3", 10: "W10", 18: ""})}}},
		{name: "ctrl-x on the mixed hunk", at: "+UW10", keys: []string{"<C-x>"}, msg: "Discarded hunk (2 lines)",
			want: map[string]trio{"m.txt": {work: stageLines(20, map[int]string{3: "S3", 10: "S10", 15: "W15", 18: ""})}}},
		{name: "ctrl-x on a selection of one row", at: "+UW15", to: "+UW15", keys: []string{"<C-x>"}, msg: "Discarded 1 line",
			want: map[string]trio{"m.txt": {work: stageLines(20, map[int]string{3: "S3", 10: "W10", 15: "", 18: ""})}}},
		{name: "ctrl-x on a staged hunk", at: "-Sl03", keys: []string{"<C-x>"}, title: "Discard staged lines?", msg: "Discarded hunk (2 lines)",
			want: map[string]trio{"m.txt": {index: idx(map[int]string{10: "S10"}), work: stageLines(20, map[int]string{10: "W10", 15: "W15", 18: ""})}}},
		{name: "ctrl-x on a staged selection", at: "-Sl03", to: "+SS3", keys: []string{"<C-x>"}, title: "Discard staged lines?", msg: "Discarded 2 lines",
			want: map[string]trio{"m.txt": {index: idx(map[int]string{10: "S10"}), work: stageLines(20, map[int]string{10: "W10", 15: "W15", 18: ""})}}},
	}
	for _, c := range cases {
		c.files, c.open = map[string]trio{"m.txt": mixedFile()}, "m.txt"
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			runWriteCase(t, c)
		})
	}
}
