package git

import (
	"context"
	"strings"
	"testing"
)

// A staged mode change plus a staged line: the revert of the line only.
func TestDiscardStagedModeChangePlusLine(t *testing.T) {
	c := orcCase{head: sp("a\nb\n"), index: sp("a\nX\nb\n"), work: sp("a\nX\nb\n")}
	tr, r := orcBuild(t, c)
	orcSetIndex(t, tr.Dir, orcPath, c.index, "100755")
	orcSetWork(t, tr.Dir, c.work, true)
	orcGit(t, tr.Dir, "", "update-index", "-q", "--really-refresh")
	ctx := context.Background()
	m, _, err := orcLoad(ctx, r, -1)
	if err != nil {
		t.Fatal(err)
	}
	rg, ok := orcTake(m, "X")
	if !ok {
		t.Fatalf("rows\n%s", orcRows(m))
	}
	rv, err := m.RevertPatch(rg)
	if err != nil {
		t.Fatal(err)
	}
	_, derr := r.DiscardStaged(ctx, rv)
	gotI, _, imode := orcIndex(t, tr.Dir)
	gotW, _, wmode := orcRead(tr.Dir)
	t.Logf("err %v\nindex patch:\n%s\nworktree patch:\n%s\nindex %q mode %s\nwork %q mode %v\nstatus:\n%s", derr, rv.Index, rv.Worktree, gotI, imode, gotW, wmode,
		strings.TrimSpace(orcMust(t, tr.Dir, "", "status", "--short")))
	if imode != "100755" {
		t.Errorf("the revert of a line changed the staged mode to %s", imode)
	}
}
