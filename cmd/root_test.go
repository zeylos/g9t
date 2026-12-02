package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/config"
)

func TestRunInformationFlags(t *testing.T) {
	tests := []struct {
		name   string
		args   []string
		code   int
		stdout string
		stderr string
	}{
		{"help", []string{"--help"}, 0, "Usage:", ""},
		{"short help", []string{"-h"}, 0, "Usage:", ""},
		{"version", []string{"--version"}, 0, "g9t ", ""},
		{"wrong flag", []string{"--nope"}, 2, "", "Usage:"},
		{"two directories", []string{"a", "b"}, 2, "", "Usage:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(tt.args, &stdout, &stderr); code != tt.code {
				t.Errorf("exit code %d, want %d", code, tt.code)
			}
			if !strings.Contains(stdout.String(), tt.stdout) || (tt.stdout == "" && stdout.Len() > 0) {
				t.Errorf("stdout %q, want it to contain %q", stdout.String(), tt.stdout)
			}
			if !strings.Contains(stderr.String(), tt.stderr) || (tt.stderr == "" && stderr.Len() > 0) {
				t.Errorf("stderr %q, want it to contain %q", stderr.String(), tt.stderr)
			}
		})
	}
}

func TestRunBadDirectory(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(t.TempDir(), "missing")
	tests := []struct{ name, arg, stderr string }{
		{"file", file, file + ": not a directory"},
		{"missing", missing, missing + ": no such directory"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run([]string{tt.arg}, &stdout, &stderr); code != 1 {
				t.Errorf("exit code %d, want 1", code)
			}
			if got := strings.TrimSpace(stderr.String()); got != "g9t: "+tt.stderr {
				t.Errorf("stderr %q, want %q", got, "g9t: "+tt.stderr)
			}
		})
	}
}

func TestRunStatError(t *testing.T) {
	old := stat
	t.Cleanup(func() { stat = old })
	stat = func(name string) (os.FileInfo, error) {
		return nil, &os.PathError{Op: "stat", Path: name, Err: os.ErrPermission}
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"/locked"}, &stdout, &stderr); code != 1 {
		t.Errorf("exit code %d, want 1", code)
	}
	if got, want := strings.TrimSpace(stderr.String()), "g9t: /locked: permission denied"; got != want {
		t.Errorf("stderr %q, want %q", got, want)
	}
}

func TestHelpText(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code %d, want 0", code)
	}
	want := []string{config.Path(os.Getenv), ":diff", ":branches", ":review"}
	for _, w := range want {
		if !strings.Contains(stdout.String(), w) {
			t.Errorf("help text lacks %q", w)
		}
	}
}

type stopModel struct {
	tea.Model
	stopped *int
}

func (m stopModel) Shutdown() { *m.stopped++ }

func TestShutdownModelStopsTheFinalModel(t *testing.T) {
	var first, final int
	shutdownModel(stopModel{stopped: &final}, stopModel{stopped: &first})
	if first != 0 || final != 1 {
		t.Errorf("first = %d, final = %d, want 0 and 1", first, final)
	}
	shutdownModel(nil, stopModel{stopped: &first})
	if first != 1 {
		t.Errorf("first = %d after a nil final model, want 1", first)
	}
}
