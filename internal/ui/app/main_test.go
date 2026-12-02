package app

import (
	"flag"
	"os"
	"runtime"
	"strconv"
	"testing"
)

// The tests wait for git processes, so more of them than processors can run at one time. An explicit -parallel flag wins.
func TestMain(m *testing.M) {
	if f := flag.Lookup("test.parallel"); f != nil {
		_ = f.Value.Set(strconv.Itoa(4 * runtime.GOMAXPROCS(0)))
	}
	os.Exit(m.Run())
}

// slow skips a test of a short run when it takes long and the other tests cover the same code.
func slow(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("slow test")
	}
}
