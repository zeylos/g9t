package diff

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

var diffOptions = []string{"-c", "core.quotePath=false", "diff", "--no-color", "--no-ext-diff", "-M"}

const fullContext = "-U2147483647"

func ctx(old, new int, text string) Line { return Line{Kind: Context, Old: old, New: new, Text: text} }
func add(new int, text string) Line      { return Line{Kind: Added, New: new, Text: text} }
func rem(old int, text string) Line      { return Line{Kind: Removed, Old: old, Text: text} }
func noEOL(l Line) Line                  { l.NoEOL = true; return l }
func cr(l Line) Line                     { l.CR = true; return l }

func gitDiff(t *testing.T, r *testutil.Repo, args ...string) []byte {
	t.Helper()
	cmd := exec.Command("git", append(append([]string{}, diffOptions...), args...)...)
	cmd.Dir = r.Dir
	cmd.Env = r.Env()
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1 && stderr.Len() == 0) {
		t.Fatalf("git diff %v: %v: %s", args, err, stderr.String())
	}
	return out.Bytes()
}

func mustParse(t *testing.T, raw []byte) File {
	t.Helper()
	f, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse: %v\ninput:\n%s", err, raw)
	}
	return f
}

func numbered(n int, prefix string) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		b.WriteString(prefix)
		b.WriteString(itoa(i))
		b.WriteString("\n")
	}
	return b.String()
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var d []byte
	for ; n > 0; n /= 10 {
		d = append([]byte{byte('0' + n%10)}, d...)
	}
	return string(d)
}

// gitApply runs git apply in dir with the patch text. It returns the error text, empty on success.
func gitApply(t *testing.T, dir, patch string, args ...string) string {
	t.Helper()
	pf := filepath.Join(t.TempDir(), "x.patch")
	if err := os.WriteFile(pf, []byte(patch), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", append(append([]string{"apply"}, args...), pf)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return err.Error() + ": " + string(out)
	}
	return ""
}

// applyOn writes base at path in a new directory, applies the patch, and returns the new content.
func applyOn(t *testing.T, path, base, patch string, check bool) string {
	t.Helper()
	dir := t.TempDir()
	full := filepath.Join(dir, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(base), 0o644); err != nil {
		t.Fatal(err)
	}
	if check {
		if msg := gitApply(t, dir, patch, "--check"); msg != "" {
			t.Fatalf("git apply --check: %s\npatch:\n%s", msg, patch)
		}
	}
	if msg := gitApply(t, dir, patch); msg != "" {
		t.Fatalf("git apply: %s\npatch:\n%s", msg, patch)
	}
	got, err := os.ReadFile(full)
	if err != nil {
		if os.IsNotExist(err) {
			return "\x00missing"
		}
		t.Fatal(err)
	}
	return string(got)
}

// simulate applies the selected changes to the base side with the rules of the model.
func simulate(f File, selected func(i int) bool) string {
	var b strings.Builder
	var last *Line
	for i := range f.Lines {
		l := &f.Lines[i]
		keep := false
		switch l.Kind {
		case Context:
			keep = true
		case Added:
			keep = selected(i)
		case Removed:
			keep = !selected(i)
		}
		if !keep {
			continue
		}
		if last != nil {
			b.WriteString(last.Text + "\n")
		}
		last = l
	}
	if last != nil {
		b.WriteString(last.Text)
		if !last.NoEOL {
			b.WriteString("\n")
		}
	}
	return b.String()
}
