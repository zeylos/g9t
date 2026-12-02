package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSequenceEditorCopiesPrepared(t *testing.T) {
	dir := t.TempDir()
	prepared := filepath.Join(dir, "prepared file")
	todo := filepath.Join(dir, "todo")
	want := "pick abcdef0123456789\nexec git commit --amend --no-edit\n"
	if err := os.WriteFile(prepared, []byte(want), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(todo, []byte("pick abcdef0 subject\n\n# a long comment\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"sequence-editor", prepared, todo}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code %d, stderr %q", code, stderr.String())
	}
	got, err := os.ReadFile(todo)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("todo %q, want %q", got, want)
	}
	if stdout.Len() > 0 || stderr.Len() > 0 {
		t.Errorf("output %q %q, want none", stdout.String(), stderr.String())
	}
}

func TestSequenceEditorErrors(t *testing.T) {
	dir := t.TempDir()
	todo := filepath.Join(dir, "todo")
	tests := []struct {
		name string
		args []string
	}{
		{"missing prepared", []string{"sequence-editor", filepath.Join(dir, "none"), todo}},
		{"no todo directory", []string{"sequence-editor", todo, filepath.Join(dir, "none", "todo")}},
		{"flag as argument", []string{"sequence-editor", "--nope", "b"}},
	}
	if err := os.WriteFile(todo, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(tt.args, &stdout, &stderr); code != 1 {
				t.Errorf("exit code %d, want 1", code)
			}
			if lines := strings.Count(strings.TrimRight(stderr.String(), "\n"), "\n"); lines != 0 || stderr.Len() == 0 {
				t.Errorf("stderr %q, want one line", stderr.String())
			}
			if stdout.Len() > 0 {
				t.Errorf("stdout %q, want none", stdout.String())
			}
		})
	}
}

func TestSequenceEditorHidden(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	if strings.Contains(stdout.String(), "sequence-editor") || strings.Contains(stdout.String(), "Available Commands") {
		t.Errorf("help shows the sub-command:\n%s", stdout.String())
	}
}

func TestMissingDirectoryWithCommandNameReportsError(t *testing.T) {
	for _, name := range []string{"help", "seq", "sequence-edito", "sequence-editor2"} {
		t.Run(name, func(t *testing.T) {
			missing := filepath.Join(t.TempDir(), name)
			var stdout, stderr bytes.Buffer
			if code := run([]string{missing}, &stdout, &stderr); code != 1 {
				t.Errorf("exit code %d, want 1", code)
			}
			if want := "g9t: " + missing + ": no such directory"; strings.TrimSpace(stderr.String()) != want {
				t.Errorf("stderr %q, want %q", stderr.String(), want)
			}
		})
	}
	t.Run("relative", func(t *testing.T) {
		t.Chdir(t.TempDir())
		var stdout, stderr bytes.Buffer
		if code := run([]string{"help"}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "help: no such directory") {
			t.Errorf("exit code %d, stderr %q", code, stderr.String())
		}
	})
}

func TestSequenceEditorArgumentCount(t *testing.T) {
	want := "g9t: sequence-editor needs a prepared file and a todo file. To open a directory with this name, write ./sequence-editor"
	for _, args := range [][]string{{"sequence-editor"}, {"sequence-editor", "a"}, {"sequence-editor", "a", "b", "c"}} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 2 {
			t.Errorf("%v: exit code %d, want 2", args, code)
		}
		if got := strings.TrimRight(stderr.String(), "\n"); got != want {
			t.Errorf("%v: stderr %q, want %q", args, got, want)
		}
		if stdout.Len() > 0 {
			t.Errorf("stdout %q, want none", stdout.String())
		}
	}
}

func TestSequenceEditorChecksTheCommits(t *testing.T) {
	const prepared = "pick 1111111111111111111111111111111111111111\n" +
		"exec git commit --amend\n" +
		"pick 2222222222222222222222222222222222222222\n"
	const gitTodo = "pick 1111111 first\npick 2222222 second\n\n# Rebase 1..2 onto 0 (2 commands)\n# p, pick <commit> = use commit\n"
	tests := []struct {
		name string
		todo string
		ok   bool
	}{
		{"same commits", gitTodo, true},
		{"short command names", "p 1111111 first\np 2222222 second\n", true},
		{"full hashes", "pick 1111111111111111111111111111111111111111 a\npick 2222222222222222222222222222222222222222 b\n", true},
		{"extra commit", gitTodo[:len("pick 1111111 first\npick 2222222 second\n")] + "pick 3333333 third\n", false},
		{"missing commit", "pick 1111111 first\n", false},
		{"other commit", "pick 1111111 first\npick 9999999 second\n", false},
		{"other order", "pick 2222222 second\npick 1111111 first\n", false},
		{"extra fixup line from autosquash", "pick 1111111 first\nfixup 3333333 fixup! first\npick 2222222 second\n", false},
		{"empty todo", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			prep := filepath.Join(dir, "prepared")
			todo := filepath.Join(dir, "todo")
			if err := os.WriteFile(prep, []byte(prepared), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(todo, []byte(tt.todo), 0o644); err != nil {
				t.Fatal(err)
			}
			var stdout, stderr bytes.Buffer
			code := run([]string{"sequence-editor", prep, todo}, &stdout, &stderr)
			got, _ := os.ReadFile(todo)
			if tt.ok {
				if code != 0 || string(got) != prepared {
					t.Errorf("exit code %d, todo %q, stderr %q", code, got, stderr.String())
				}
				return
			}
			if code != 1 {
				t.Errorf("exit code %d, want 1", code)
			}
			if string(got) != tt.todo {
				t.Errorf("todo was written: %q", got)
			}
			if n := strings.Count(strings.TrimRight(stderr.String(), "\n"), "\n"); n != 0 || stderr.Len() == 0 {
				t.Errorf("stderr %q, want one line", stderr.String())
			}
		})
	}
}
