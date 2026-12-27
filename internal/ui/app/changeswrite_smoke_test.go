package app

import "testing"

func TestChangesWriteSmoke(t *testing.T) {
	t.Parallel()
	r := trioRepo(t, map[string]trio{
		"a.txt": {head: stageLines(30, nil), index: stageLines(30, map[int]string{3: "S3"}), work: stageLines(30, map[int]string{3: "S3", 12: "W12", 25: "W25"})},
		"b.txt": {head: stageLines(10, nil), index: stageLines(10, nil), work: stageLines(10, map[int]string{5: "B5"})},
	})
	h := changesView(t, r)
	h.openBody("a.txt")
	h.goTo("+UW12")
	for range 2 {
		h.pressAndFinish("s")
	}
	if got := r.Git("status", "--short"); got != "M  a.txt\n M b.txt" {
		t.Errorf("status %q", got)
	}
}
