package testutil

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	// The golden package registers the -update flag. Golden reads that flag, so no package defines it twice.
	_ "github.com/charmbracelet/x/exp/golden"
)

// Golden compares got with testdata/<name>.golden. With -update it writes the file.
func Golden(t testing.TB, name string, got string) {
	t.Helper()
	path := filepath.Join("testdata", name+".golden")
	if f := flag.Lookup("update"); f != nil && f.Value.String() == "true" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != got {
		t.Fatalf("output differs from %s\nwant:\n%s\ngot:\n%s", path, want, got)
	}
}
