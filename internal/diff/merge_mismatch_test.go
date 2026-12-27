package diff

import (
	"errors"
	"fmt"
	"math/rand"
	"testing"
)

// readTwoStates reads the staged diff while the index holds index1, then the unstaged diff while it holds index2.
func readTwoStates(tr trio, head, index1, index2, work string, has [4]bool, unified string, extra ...string) (staged, unstaged *File) {
	tr.set(head, index1, work, has[0], has[1], has[3])
	staged, _ = tr.diffs(unified, has[1], has[3], extra...)
	tr.c.setIndex(index2, has[2])
	_, unstaged = tr.diffs(unified, has[2], has[3], extra...)
	return staged, unstaged
}

func TestMergeMismatchLineEndsBetweenReads(t *testing.T) {
	for _, tc := range []struct{ name, head, index1, index2, work string }{
		{"carriage return", "a\r\nz\n", "a\r\nZ\n", "a\nZ\n", "a\nZ\nw\n"},
		{"newline", "a\nB", "a\nb", "a\nb\n", "a\nb\nc\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := newTrio(t)
			s, u := readTwoStates(tr, tc.head, tc.index1, tc.index2, tc.work, [4]bool{true, true, true, true}, fullContext, "--full-index")
			if s == nil || u == nil {
				t.Fatalf("a side is missing: %+v, %+v", s, u)
			}
			if _, err := Merge(s, u); !errors.Is(err, ErrMismatch) {
				t.Errorf("with the blob ids: %v", err)
			}
			s.NewBlob, u.OldBlob = "", ""
			if _, err := Merge(s, u); !errors.Is(err, ErrMismatch) {
				t.Errorf("without the blob ids: %v", err)
			}
		})
	}
}

func TestMergeMismatchBlobs(t *testing.T) {
	line := []Line{ctx(1, 1, "a")}
	for _, tc := range []struct {
		name         string
		staged, work string
		bad          bool
	}{
		{"same", "1234567890", "1234567890", false},
		{"different", "1234567890", "1234567891", true},
		{"abbreviated prefix", "1234567890abcdef", "1234567", false},
		{"abbreviated other id", "1234567890abcdef", "1234568", true},
		{"no id in the staged diff", "", "1234567", false},
		{"no id in the unstaged diff", "1234567", "", false},
	} {
		s := &File{Path: "f", Status: 'M', NewBlob: tc.staged, Lines: line}
		u := &File{Path: "f", Status: 'M', OldBlob: tc.work, Lines: line}
		if _, err := Merge(s, u); errors.Is(err, ErrMismatch) != tc.bad || (err != nil) != tc.bad {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
	s := &File{Path: "f", Status: 'M', NewBlob: "1234567", Lines: line}
	if _, err := Merge(s, nil); err != nil {
		t.Errorf("a nil side has no id to compare: %v", err)
	}
}

func TestMergeRandomTwoIndexStates(t *testing.T) {
	iterations := 40
	if testing.Short() {
		iterations = 15
	}
	tr := newTrio(t)
	rng := rand.New(rand.NewSource(47))
	checked, mismatches, consistent := 0, 0, 0
	for it := 0; it < iterations; it++ {
		head, hasHead := randomContent(rng, true)
		index1, hasIndex1 := randomContent(rng, true)
		index2, hasIndex2 := randomContent(rng, true)
		work, hasWork := randomContent(rng, true)
		if rng.Intn(4) == 0 {
			index2, hasIndex2 = index1, hasIndex1
		}
		for _, unified := range []string{fullContext, "-U1"} {
			s, u := readTwoStates(tr, head, index1, index2, work, [4]bool{hasHead, hasIndex1, hasIndex2, hasWork}, unified, "--full-index")
			if s == nil && u == nil {
				continue
			}
			_, err := Merge(s, u)
			detail := fmt.Sprintf("%s head %q index1 %q index2 %q work %q\nstaged %+v\nunstaged %+v", unified, head, index1, index2, work, s, u)
			switch {
			case s != nil && u != nil && s.NewBlob != "" && u.OldBlob != "" && s.NewBlob != u.OldBlob:
				mismatches++
				if !errors.Is(err, ErrMismatch) {
					t.Errorf("two index states: %v\n%s", err, detail)
				}
			case index1 == index2 && hasIndex1 == hasIndex2:
				consistent++
				if err != nil {
					t.Errorf("one index state: %v\n%s", err, detail)
				}
			}
			checked++
		}
	}
	t.Logf("%d pairs, %d mismatches, %d consistent", checked, mismatches, consistent)
	if mismatches < iterations/4 || consistent < iterations/4 {
		t.Errorf("%d mismatches and %d consistent pairs", mismatches, consistent)
	}
}

func TestMergeBlobIdsAbbreviated(t *testing.T) {
	tr := newTrio(t)
	head := numbered(30, "line ")
	index := replaceLine(head, 5, "line 5 s\n")
	work := replaceLine(index, 25, "line 25 w\n")
	tr.set(head, index, work, true, true, true)
	for _, extra := range [][]string{nil, {"--full-index"}, {"--abbrev=12"}} {
		for _, unified := range []string{fullContext, "-U3"} {
			s, u := tr.diffs(unified, true, true, extra...)
			if s == nil || u == nil || s.NewBlob == "" || u.OldBlob == "" {
				t.Fatalf("%v: no blob id: %+v, %+v", extra, s, u)
			}
			if _, err := Merge(s, u); err != nil {
				t.Errorf("%v %s: %v", extra, unified, err)
			}
		}
	}
	s, _ := tr.diffs(fullContext, true, true, "--full-index")
	_, u := tr.diffs(fullContext, true, true)
	if len(s.NewBlob) != 40 || len(u.OldBlob) >= 40 {
		t.Fatalf("the ids are %q and %q", s.NewBlob, u.OldBlob)
	}
	if _, err := Merge(s, u); err != nil {
		t.Errorf("a full id and an abbreviated id: %v", err)
	}
}

func TestMergeModeBackAndForth(t *testing.T) {
	line := []Line{ctx(1, 1, "a")}
	s := &File{Path: "f", Status: 'M', OldMode: "100644", NewMode: "100755", Lines: line}
	u := &File{Path: "f", Status: 'M', OldMode: "100755", NewMode: "100644", Lines: line}
	m, err := Merge(s, u)
	if err != nil {
		t.Fatal(err)
	}
	if m.File.OldMode != "" || m.File.NewMode != "" {
		t.Errorf("modes %q -> %q after a change and its undo", m.File.OldMode, m.File.NewMode)
	}
	u = &File{Path: "f", Status: 'M', Lines: line}
	if m, err = Merge(s, u); err != nil || m.File.OldMode != "100644" || m.File.NewMode != "100755" {
		t.Errorf("a staged mode change must stay: %+v, %v", m.File, err)
	}
}

func TestParseBlobIds(t *testing.T) {
	f := mustParse(t, []byte("diff --git a/f b/f\nindex 1234567..89abcde 100644\n--- a/f\n+++ b/f\n@@ -1 +1 @@\n-a\n+b\n"))
	if f.OldBlob != "1234567" || f.NewBlob != "89abcde" {
		t.Errorf("ids %q, %q", f.OldBlob, f.NewBlob)
	}
	f = mustParse(t, []byte("diff --git a/f b/f\nold mode 100644\nnew mode 100755\n"))
	if f.OldBlob != "" || f.NewBlob != "" {
		t.Errorf("a diff with no index line has ids %q, %q", f.OldBlob, f.NewBlob)
	}
	f = mustParse(t, []byte("diff --git a/f b/g\nsimilarity index 100%\nrename from f\nrename to g\n"))
	if f.OldBlob != "" || f.NewBlob != "" {
		t.Errorf("a pure rename has ids %q, %q", f.OldBlob, f.NewBlob)
	}
	f = mustParse(t, []byte("diff --git a/f b/f\ndeleted file mode 100644\nindex 1111111..0000000\n--- a/f\n+++ /dev/null\n@@ -1 +0,0 @@\n-a\ndiff --git a/f b/f\nnew file mode 120000\nindex 0000000..2222222\n--- /dev/null\n+++ b/f\n@@ -0,0 +1 @@\n+g\n"))
	if f.Status != 'T' || f.OldBlob != "1111111" || f.NewBlob != "2222222" {
		t.Errorf("type change: %c %q, %q", f.Status, f.OldBlob, f.NewBlob)
	}
}
