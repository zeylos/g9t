package diff

import (
	"errors"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

func randomExactText(rng *rand.Rand) string {
	alphabet := []string{"a", "b", "c", "", "a\r", "x y", "-", "+", " "}
	var b strings.Builder
	n := rng.Intn(9)
	for i := 0; i < n; i++ {
		b.WriteString(alphabet[rng.Intn(len(alphabet))])
		if i < n-1 || rng.Intn(4) != 0 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func rawGit(t *testing.T, tr *testutil.Repo, stdin string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env, cmd.Stdin = tr.Dir, tr.Env(), strings.NewReader(stdin)
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			t.Fatalf("git %v: %v %s", args, err, ee.Stderr)
		}
		t.Fatal(err)
	}
	return string(out)
}

func TestApplyExactGivesTheBytesOfGitApply(t *testing.T) {
	tr := testutil.NewRepo(t)
	file := filepath.Join(tr.Dir, "f.txt")
	rng := rand.New(rand.NewSource(7))
	applied := 0
	for it := 0; it < 150; it++ {
		from, to := randomExactText(rng), randomExactText(rng)
		if rng.Intn(3) == 0 {
			to = strings.Replace(from, "b", "B", 1+rng.Intn(2))
		}
		tr.Write("f.txt", from)
		tr.Git("add", "f.txt")
		tr.Write("f.txt", to)
		patch := rawGit(t, tr, "", "diff", "--no-ext-diff", "-U"+[]string{"1", "2", "3"}[rng.Intn(3)], "f.txt")
		if patch == "" {
			continue
		}
		tr.Write("f.txt", from)
		rawGit(t, tr, patch, "apply")
		viaGit, _ := os.ReadFile(file)
		got, err := ApplyExact(patch, []byte(from))
		if err != nil {
			t.Fatalf("ApplyExact: %v\nfrom %q to %q\n%q", err, from, to, patch)
		}
		if string(got) != string(viaGit) || string(got) != to {
			t.Fatalf("ApplyExact %q, git apply %q, want %q\nfrom %q\n%q", got, viaGit, to, from, patch)
		}
		applied++
	}
	if applied < 100 {
		t.Errorf("only %d patches applied", applied)
	}
}

func TestApplyExactRefusesAContentThatDiffers(t *testing.T) {
	patch := "diff --git a/f b/f\n--- a/f\n+++ b/f\n@@ -2,3 +2,2 @@\n b\n-X\n c\n"
	got, err := ApplyExact(patch, []byte("a\nb\nX\nc\nd\n"))
	if err != nil || string(got) != "a\nb\nc\nd\n" {
		t.Fatalf("%q, %v", got, err)
	}
	if _, err := ApplyExact(patch, []byte("a\nb\nY\nc\nd\n")); err == nil {
		t.Error("a content with another line")
	}
}

func TestApplyExactCreatesAndEmptiesAFile(t *testing.T) {
	creation := "diff --git a/f b/f\nnew file mode 100644\n--- /dev/null\n+++ b/f\n@@ -0,0 +1,2 @@\n+x\n+y\n"
	if got, err := ApplyExact(creation, nil); err != nil || string(got) != "x\ny\n" {
		t.Errorf("creation %q, %v", got, err)
	}
	deletion := "diff --git a/f b/f\ndeleted file mode 100644\n--- a/f\n+++ /dev/null\n@@ -1,2 +0,0 @@\n-x\n-y\n"
	if got, err := ApplyExact(deletion, []byte("x\ny\n")); err != nil || len(got) != 0 {
		t.Errorf("deletion %q, %v", got, err)
	}
}

func TestTouchedLines(t *testing.T) {
	patch := "diff --git a/f b/f\n--- a/f\n+++ b/f\n@@ -2,4 +2,4 @@\n b\n-X\n+Y\n+Z\n c\n-d\n"
	taken, added, err := TouchedLines(patch)
	if err != nil || !slices.Equal(taken, []int{3, 5}) || !slices.Equal(added, []int{3, 4}) {
		t.Errorf("taken %v, added %v, %v", taken, added, err)
	}
}
