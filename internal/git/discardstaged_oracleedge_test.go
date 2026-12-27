package git

import (
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"testing"
)

func orcEOL(s string, eol bool) string {
	if s == "" {
		return s
	}
	s = strings.TrimSuffix(s, "\n") + "\n"
	if !eol {
		s = strings.TrimSuffix(s, "\n")
	}
	return s
}

// TestDiscardStagedOracleEdges runs every staged-only range of directed files, in every final-newline combination of the three sides.
func TestDiscardStagedOracleEdges(t *testing.T) {
	type tpl struct {
		name              string
		head, index, work *string
		headPath          string
		headExec          bool
	}
	var tpls []tpl
	for _, w := range []string{"a\nb\nX\n", "a\nb\nX\nW\n", "a\nb\nW\nX\n", "W\na\nb\nX\n", "a\nW\nb\nX\n"} {
		tpls = append(tpls, tpl{name: "staged add at end, work " + w, head: sp("a\nb\n"), index: sp("a\nb\nX\n"), work: sp(w)})
	}
	for _, w := range []string{"a\nb\n", "a\nb\nW\n", "a\nW\n", "W\na\nb\n", "a\n", "b\n", ""} {
		tpls = append(tpls, tpl{name: "staged removal of last line, work " + w, head: sp("a\nb\nX\n"), index: sp("a\nb\n"), work: sp(w)})
	}
	for _, w := range []string{"X\nb\n", "W\nX\nb\n", "b\n", "X\n", "W\nb\n"} {
		tpls = append(tpls, tpl{name: "staged add at start, work " + w, head: sp("b\n"), index: sp("X\nb\n"), work: sp(w)})
	}
	for _, w := range []string{"a\nb\n", "W\na\nb\n", "b\n", "a\n"} {
		tpls = append(tpls, tpl{name: "staged removal at start, work " + w, head: sp("X\na\nb\n"), index: sp("a\nb\n"), work: sp(w)})
	}
	for _, w := range []string{"a\nY\n", "a\nY\nW\n", "a\nW\nY\n", "a\n", "W\n"} {
		tpls = append(tpls, tpl{name: "staged replace of last line, work " + w, head: sp("a\nX\n"), index: sp("a\nY\n"), work: sp(w)})
	}
	tpls = append(tpls,
		tpl{name: "added file vanishes", index: sp("X\nY\n"), work: sp("X\nY\n")},
		tpl{name: "added file keeps an unstaged line", index: sp("X\nY\n"), work: sp("X\nW\nY\n")},
		tpl{name: "added file, unstaged line only removed", index: sp("X\nY\n"), work: sp("X\n")},
		tpl{name: "empty file in HEAD", head: sp(""), index: sp("X\nY\n"), work: sp("X\nY\n")},
		tpl{name: "empty file in HEAD, unstaged line", head: sp(""), index: sp("X\n"), work: sp("X\nW\n")},
		tpl{name: "file emptied in the index", head: sp("a\nb\n"), index: sp(""), work: sp("")},
		tpl{name: "file emptied in the index, work line", head: sp("a\nb\n"), index: sp(""), work: sp("W\n")},
		tpl{name: "staged delete", head: sp("a\nb\nc\n"), index: nil, work: nil},
		tpl{name: "staged delete exec", head: sp("a\nb\nc\n"), index: nil, work: nil, headExec: true},
		tpl{name: "unstaged delete and staged removal", head: sp("a\nX\nb\n"), index: sp("a\nb\n"), work: nil},
		tpl{name: "unstaged delete and staged add", head: sp("a\nb\n"), index: sp("a\nX\nb\n"), work: nil},
		tpl{name: "staged delete, file back untracked", head: sp("a\nb\n"), index: nil, work: sp("a\nb\n")},
		tpl{name: "rename with edits", head: sp("l1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\n"), headPath: "old.txt", index: sp("l1\nl2\nX\nl3\nl4\nl5\nl6\nl8\n"), work: sp("l1\nl2\nX\nl3\nl4\nW\nl5\nl6\nl8\n")},
		tpl{name: "rename with edits, work missing", head: sp("l1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\n"), headPath: "old.txt", index: sp("l1\nl2\nX\nl3\nl4\nl5\nl6\nl8\n"), work: nil},
	)
	// A mask tells which side has a final newline. The short path tries all and none.
	masks := []int{0, 7}
	if !testing.Short() {
		masks = []int{0, 1, 2, 3, 4, 5, 6, 7}
	}
	tally := &orcTally{m: map[string]int{}}
	for _, tp := range tpls {
		for _, mask := range masks {
			c := orcCase{headPath: tp.headPath, headExec: tp.headExec}
			if tp.head != nil {
				c.head = sp(orcEOL(*tp.head, mask&1 == 0))
			}
			if tp.index != nil {
				c.index = sp(orcEOL(*tp.index, mask&2 == 0))
			}
			if tp.work != nil {
				c.work = sp(orcEOL(*tp.work, mask&4 == 0))
			}
			seed := uint64(mask)
			t.Run(fmt.Sprintf("%s/%d", tp.name, mask), func(t *testing.T) {
				t.Parallel()
				orcRun(t, c, rand.New(rand.NewPCG(seed, 5)), tally, orcCtxs([]int{-1, 1}))
			})
		}
	}
	t.Cleanup(func() { t.Logf("tally:\n%s", tally) })
}

func orcCtxs(def []int) []int {
	if v := os.Getenv("G9T_ORACLE_CTX"); v != "" {
		n, _ := strconv.Atoi(v)
		return []int{n}
	}
	return def
}
