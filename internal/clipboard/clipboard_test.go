package clipboard

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestDetect(t *testing.T) {
	xclip := Tool{Name: "xclip", Args: []string{"-selection", "clipboard"}}
	xsel := Tool{Name: "xsel", Args: []string{"--clipboard", "--input"}}
	cases := []struct {
		name   string
		goos   string
		env    map[string]string
		exists []string
		want   Tool
		ok     bool
	}{
		{"darwin", "darwin", nil, []string{"pbcopy"}, Tool{Name: "pbcopy"}, true},
		{"wayland", "linux", map[string]string{"WAYLAND_DISPLAY": "w0", "DISPLAY": ":0"}, []string{"wl-copy", "xclip"}, Tool{Name: "wl-copy"}, true},
		{"wayland without tool", "linux", map[string]string{"WAYLAND_DISPLAY": "w0", "DISPLAY": ":0"}, []string{"xclip"}, xclip, true},
		{"x11 xclip", "linux", map[string]string{"DISPLAY": ":0"}, []string{"xclip", "xsel"}, xclip, true},
		{"x11 xsel", "linux", map[string]string{"DISPLAY": ":0"}, []string{"xsel"}, xsel, true},
		{"wsl", "linux", map[string]string{"WSL_DISTRO_NAME": "Debian"}, []string{"clip.exe"}, Tool{Name: "clip.exe"}, true},
		{"wsl after x11", "linux", map[string]string{"WSL_DISTRO_NAME": "Debian", "DISPLAY": ":0"}, []string{"clip.exe"}, Tool{Name: "clip.exe"}, true},
		{"no variable", "linux", nil, []string{"xclip", "wl-copy", "clip.exe"}, Tool{}, false},
		{"no tool", "linux", map[string]string{"DISPLAY": ":0"}, nil, Tool{}, false},
		{"darwin no tool", "darwin", nil, nil, Tool{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			getenv := func(k string) string { return tc.env[k] }
			lookPath := func(name string) (string, error) {
				for _, e := range tc.exists {
					if e == name {
						return "/bin/" + name, nil
					}
				}
				return "", errors.New("not found")
			}
			got, ok := Detect(tc.goos, getenv, lookPath)
			if ok != tc.ok || !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %+v, %v; want %+v, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestCopy(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh is not available")
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	script := filepath.Join(dir, "fake")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ncat > \"$1\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	tool := Tool{Name: script, Args: []string{out}}
	if err := tool.Copy(context.Background(), "hello\nworld"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(out)
	if err != nil || string(got) != "hello\nworld" {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestCopyMissingTool(t *testing.T) {
	err := Tool{Name: filepath.Join(t.TempDir(), "none")}.Copy(context.Background(), "x")
	if err == nil {
		t.Error("want an error")
	}
}

func TestCopyFailure(t *testing.T) {
	if _, err := exec.LookPath("false"); err != nil {
		t.Skip("false is not available")
	}
	if err := (Tool{Name: "false"}).Copy(context.Background(), "x"); err == nil {
		t.Error("want an error")
	}
}

func TestCopyTimeout(t *testing.T) {
	if _, err := exec.LookPath("sleep"); err != nil {
		t.Skip("sleep is not available")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := (Tool{Name: "sleep", Args: []string{"5"}}).Copy(ctx, "x"); err == nil {
		t.Error("want an error")
	}
	if time.Since(start) > 2*time.Second {
		t.Error("Copy did not stop")
	}
}

func TestCopyToolLeavesChild(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh is not available")
	}
	out := filepath.Join(t.TempDir(), "out")
	t.Setenv("OUT", out)
	tool := Tool{Name: "sh", Args: []string{"-c", `cat > "$OUT"; sleep 3 &`}}
	start := time.Now()
	if err := tool.Copy(context.Background(), "hello"); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Fatalf("Copy took %v", d)
	}
	if got, _ := os.ReadFile(out); string(got) != "hello" {
		t.Errorf("got %q", got)
	}
}

func TestCopyFailureShowsStderr(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh is not available")
	}
	err := (Tool{Name: "sh", Args: []string{"-c", "echo boom >&2; exit 1"}}).Copy(context.Background(), "x")
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("got %v", err)
	}
}
