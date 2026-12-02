package overlay

import (
	"strings"
	"testing"
)

func TestPanelWidthLimits(t *testing.T) {
	short := NewConfirm(theTheme(), "Ok?", nil)
	long := NewConfirm(theTheme(), "Ok?", []string{strings.Repeat("word ", 30)})
	pick := NewPicker(theTheme(), "Themes", themeItems(), "")
	for _, tc := range []struct {
		name string
		size func(w, h int) (int, int)
		max  int
		want int
	}{
		{"short confirmation", short.Size, 100, 44},
		{"long confirmation", long.Size, 100, 60},
		{"picker", pick.Size, 100, 44},
		{"narrow caller", short.Size, 30, 30},
	} {
		if w, _ := tc.size(tc.max, 20); w != tc.want {
			t.Errorf("%s: width %d, want %d", tc.name, w, tc.want)
		}
	}
}
