//go:build unix

package review

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNewStoreModes(t *testing.T) {
	s := newStore(t)
	if _, err := s.Update(func(r *Review) error { r.Add(sample(), t0); return nil }); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]os.FileMode{
		filepath.Dir(s.Path()): 0o700,
		s.Path():               0o600,
		s.Path() + ".lock":     0o600,
	} {
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode().Perm(); got != want {
			t.Errorf("%s: mode %o, want %o", path, got, want)
		}
	}
}

func TestLockRefusesSymlink(t *testing.T) {
	s := newStore(t)
	if err := os.MkdirAll(filepath.Dir(s.Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "target")
	if err := os.WriteFile(target, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, s.Path()+".lock"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(func(r *Review) error { r.Add(sample(), t0); return nil }); err == nil {
		t.Fatal("the lock followed a symlink")
	}
	got, _ := os.ReadFile(target)
	fi, _ := os.Stat(target)
	if string(got) != "keep" || fi.Mode().Perm() != 0o644 {
		t.Fatal("the target changed")
	}
}

func TestUpdateTightensOldDirectoryMode(t *testing.T) {
	s := newStore(t)
	dir := filepath.Dir(s.Path())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(func(r *Review) error { r.Add(sample(), t0); return nil }); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0o700 {
		t.Errorf("mode %o, want 700", got)
	}
}
