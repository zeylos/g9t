package forgetest

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// Call is one run of a fake tool script.
type Call struct {
	Args  []string
	Stdin []byte
	// Env holds the variables of gh, glab and the output settings. It never holds a token.
	Env []string
}

// FakeTool is an executable POSIX sh script named like the real tool.
type FakeTool struct {
	t    testing.TB
	Dir  string
	Name string
	n    int
}

const scriptTemplate = `#!/bin/sh
base='%s'
n=1
while ! mkdir "$base/calls/$n" 2>/dev/null; do n=$((n+1)); done
d="$base/calls/$n"
i=0
for a in "$@"; do
  i=$((i+1))
  printf '%%s' "$a" > "$d/arg.$i"
done
printf '%%s' "$i" > "$d/argc"
cat > "$d/stdin"
env | grep -E '^(GH_|GLAB_|GITLAB_|NO_PROMPT|NO_COLOR|CLICOLOR|PAGER)' | grep -v -i token > "$d/env" || true
line="$*"
while IFS='	' read -r code name pat; do
  [ -n "$name" ] || continue
  case "$line" in
    $pat)
      [ -f "$base/replies/$name.out" ] && cat "$base/replies/$name.out"
      [ -f "$base/replies/$name.err" ] && cat "$base/replies/$name.err" >&2
      exit "$code"
      ;;
  esac
done < "$base/rules"
echo "fake tool: no rule for: $line" >&2
exit 97
`

// NewFakeTool writes the script into a temporary directory. Call UsePATH to put it first in PATH.
func NewFakeTool(t testing.TB, name string) *FakeTool {
	t.Helper()
	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	for _, sub := range []string{"calls", "replies"} {
		if err := os.MkdirAll(filepath.Join(state, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(state, "rules"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf(scriptTemplate, state)
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return &FakeTool{t: t, Dir: dir, Name: name}
}

// UsePATH puts the directory of the script first in PATH for the test. It cannot run in a parallel test.
func (f *FakeTool) UsePATH() *FakeTool {
	f.t.Helper()
	f.t.Setenv("PATH", f.Dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return f
}

// Reply adds a rule. The glob is matched against the arguments joined with spaces, for example "*pr list*".
// The first rule that matches answers with the stdout and the exit code 0.
func (f *FakeTool) Reply(glob, stdout string) *FakeTool {
	return f.ReplyExit(glob, 0, stdout, "")
}

// ReplyExit adds a rule with an exit code, a stdout and a stderr.
func (f *FakeTool) ReplyExit(glob string, exit int, stdout, stderr string) *FakeTool {
	f.t.Helper()
	if strings.ContainsAny(glob, "\t\n") {
		f.t.Fatalf("forgetest: glob %q has a tab or a newline", glob)
	}
	f.n++
	name := "r" + strconv.Itoa(f.n)
	state := filepath.Join(f.Dir, "state")
	write := func(path, content string) {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			f.t.Fatal(err)
		}
	}
	write(filepath.Join(state, "replies", name+".out"), stdout)
	write(filepath.Join(state, "replies", name+".err"), stderr)
	rules := filepath.Join(state, "rules")
	old, err := os.ReadFile(rules)
	if err != nil {
		f.t.Fatal(err)
	}
	write(rules, string(old)+fmt.Sprintf("%d\t%s\t%s\n", exit, name, glob))
	return f
}

// Calls returns the recorded runs in the order of arrival.
func (f *FakeTool) Calls() []Call {
	f.t.Helper()
	root := filepath.Join(f.Dir, "state", "calls")
	entries, err := os.ReadDir(root)
	if err != nil {
		f.t.Fatal(err)
	}
	nums := make([]int, 0, len(entries))
	for _, e := range entries {
		if n, err := strconv.Atoi(e.Name()); err == nil {
			nums = append(nums, n)
		}
	}
	sort.Ints(nums)
	calls := make([]Call, 0, len(nums))
	for _, n := range nums {
		d := filepath.Join(root, strconv.Itoa(n))
		argc, err := os.ReadFile(filepath.Join(d, "argc"))
		if err != nil {
			f.t.Fatalf("forgetest: call %d is not complete: %v", n, err)
		}
		count, _ := strconv.Atoi(string(argc))
		var c Call
		for i := 1; i <= count; i++ {
			a, err := os.ReadFile(filepath.Join(d, "arg."+strconv.Itoa(i)))
			if err != nil {
				f.t.Fatal(err)
			}
			c.Args = append(c.Args, string(a))
		}
		c.Stdin, _ = os.ReadFile(filepath.Join(d, "stdin"))
		env, _ := os.ReadFile(filepath.Join(d, "env"))
		for _, line := range bytes.Split(env, []byte("\n")) {
			if len(line) > 0 {
				c.Env = append(c.Env, string(line))
			}
		}
		calls = append(calls, c)
	}
	return calls
}
