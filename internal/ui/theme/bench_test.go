package theme

import (
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
)

func BenchmarkRowStyle(b *testing.B) {
	for _, prof := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
		th := New("github", true, prof)
		bases := []lipgloss.Style{th.TableName, th.TableDim, th.TableID, th.TreeDir, th.TreeFile, th.StatusAdded, th.StatusDeleted}
		b.Run(prof.String(), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				for _, st := range bases {
					_ = th.RowStyle(st, i&1 == 0, false)
					_ = th.RowStyleIdle(st)
				}
			}
		})
	}
}
