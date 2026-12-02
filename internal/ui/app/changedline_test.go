package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/ui/theme"
)

func strongSGR(th *theme.Theme, row theme.Row) string {
	r, g, b, _ := th.ChangedCode(0, row).GetBackground().RGBA()
	return fmt.Sprintf("48;2;%d;%d;%d", r>>8, g>>8, b>>8)
}

func TestDiffShowsChangedPart(t *testing.T) {
	r := cleanRepo(t)
	r.Write("a.go", "package main\n\nfunc total() int {\n\treturn count(first, second)\n}\n")
	r.Commit("add a.go")
	r.Write("a.go", "package main\n\nfunc total() int {\n\treturn count(first, third)\n}\n")
	h := diffHarness(t, r)
	h.paint(true)
	th := h.a.buildTheme()
	out := h.raw()
	for _, row := range []theme.Row{theme.RowAdded, theme.RowRemoved} {
		if sgr := strongSGR(th, row); !strings.Contains(out, sgr) {
			t.Errorf("the screen has no strong background %s for row kind %v", sgr, row)
		}
	}
	if !strings.Contains(h.screen(), "third") {
		t.Errorf("the diff does not show the new line:\n%s", h.screen())
	}
}
