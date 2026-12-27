package theme

import (
	"fmt"
	"math"
	"strconv"
)

// colors use the key names of the themes of opencode (MIT licence).
type colors struct {
	primary, secondary, accent, error, warning, success, info                string
	text, textMuted, background, backgroundPanel, backgroundElement, border  string
	diffAdded, diffRemoved, diffHunkHeader, diffHighlightAdded               string
	diffHighlightRemoved, diffAddedBg, diffRemovedBg, diffLineNumber         string
	diffAddedStrongBg, diffRemovedStrongBg                                   string
	syntaxComment, syntaxKeyword, syntaxFunction, syntaxString, syntaxNumber string
	syntaxType, syntaxOperator, syntaxPunctuation                            string
}

var githubDark = colors{
	primary: "#58a6ff", secondary: "#bc8cff", accent: "#39c5cf", error: "#f85149", warning: "#e3b341", success: "#3fb950", info: "#d29922",
	text: "#c9d1d9", textMuted: "#8b949e", background: "#0d1117", backgroundPanel: "#010409", backgroundElement: "#161b22", border: "#30363d",
	diffAdded: "#3fb950", diffRemoved: "#f85149", diffHunkHeader: "#58a6ff", diffHighlightAdded: "#3fb950",
	diffHighlightRemoved: "#f85149", diffAddedBg: "#033a16", diffRemovedBg: "#67060c", diffLineNumber: "#95999e",
	diffAddedStrongBg: "#1f6f3a", diffRemovedStrongBg: "#9b2c2c",
	syntaxComment: "#8b949e", syntaxKeyword: "#ff7b72", syntaxFunction: "#bc8cff", syntaxString: "#39c5cf", syntaxNumber: "#58a6ff",
	syntaxType: "#d29922", syntaxOperator: "#ff7b72", syntaxPunctuation: "#c9d1d9",
}

var githubLight = colors{
	primary: "#0969da", secondary: "#8250df", accent: "#1b7c83", error: "#cf222e", warning: "#9a6700", success: "#1a7f37", info: "#bc4c00",
	text: "#24292f", textMuted: "#57606a", background: "#ffffff", backgroundPanel: "#f6f8fa", backgroundElement: "#f0f3f6", border: "#d0d7de",
	diffAdded: "#1a7f37", diffRemoved: "#cf222e", diffHunkHeader: "#0969da", diffHighlightAdded: "#1a7f37",
	diffHighlightRemoved: "#cf222e", diffAddedBg: "#dafbe1", diffRemovedBg: "#ffebe9", diffLineNumber: "#57606a",
	diffAddedStrongBg: "#6ccf88", diffRemovedStrongBg: "#ff8d8a",
	syntaxComment: "#57606a", syntaxKeyword: "#cf222e", syntaxFunction: "#8250df", syntaxString: "#0969da", syntaxNumber: "#1b7c83",
	syntaxType: "#bc4c00", syntaxOperator: "#cf222e", syntaxPunctuation: "#24292f",
}

var opencodeDark = colors{
	primary: "#7699fe", secondary: "#5c9cf5", accent: "#9d7cd8", error: "#ef6c6c", warning: "#f5a742", success: "#9ee77a", info: "#7699fe",
	text: "#ffffff", textMuted: "#808080", background: "#080808", backgroundPanel: "#141414", backgroundElement: "#202020", border: "#484848",
	diffAdded: "#4fd6be", diffRemoved: "#c53b53", diffHunkHeader: "#828bb8", diffHighlightAdded: "#7ee787",
	diffHighlightRemoved: "#ff7b85", diffAddedBg: "#173a24", diffRemovedBg: "#45191f", diffLineNumber: "#8f8f8f",
	diffAddedStrongBg: "#2a6b3f", diffRemovedStrongBg: "#8c2f3a",
	syntaxComment: "#808080", syntaxKeyword: "#9d7cd8", syntaxFunction: "#fab283", syntaxString: "#7fd88f", syntaxNumber: "#f5a742",
	syntaxType: "#e5c07b", syntaxOperator: "#56b6c2", syntaxPunctuation: "#ffffff",
}

var opencodeLight = colors{
	primary: "#6c8ffe", secondary: "#7b5bb6", accent: "#d68c27", error: "#ec6262", warning: "#d68c27", success: "#62ec62", info: "#6c8ffe",
	text: "#101010", textMuted: "#808080", background: "#ffffff", backgroundPanel: "#f2f2f2", backgroundElement: "#eeeeee", border: "#b8b8b8",
	diffAdded: "#1e725c", diffRemoved: "#c53b53", diffHunkHeader: "#7086b5", diffHighlightAdded: "#4db380",
	diffHighlightRemoved: "#f52a65", diffAddedBg: "#c9efd0", diffRemovedBg: "#ffd5d8", diffLineNumber: "#595959",
	diffAddedStrongBg: "#62c97e", diffRemovedStrongBg: "#ff8d94",
	syntaxComment: "#8a8a8a", syntaxKeyword: "#d68c27", syntaxFunction: "#3b7dd8", syntaxString: "#3d9a57", syntaxNumber: "#d68c27",
	syntaxType: "#b0851f", syntaxOperator: "#318795", syntaxPunctuation: "#101010",
}

// palette is a theme colour set plus the colours that the theme computes.
type palette struct {
	colors
	lineNumber                                                       string
	cursor, cursorAdded, cursorRemoved, idle, idleAdded, idleRemoved string
	stagedAdded, cursorStagedAdded, idleStagedAdded                  string
	stagedRemoved, cursorStagedRemoved, idleStagedRemoved            string
	stagedAddedStrong, stagedRemovedStrong                           string
	selection, match, matchFg, matchHere, matchHereFg                string
	focus                                                            string
}

const (
	rowLift       = 76
	idleLiftShare = 0.5
	selectionMix  = 0.25
	matchMix      = 0.4
	// stagedStrongSteps is the largest share of the body background in the changed part of a staged row, in steps of stagedStrongStep.
	stagedStrongSteps = 6
	stagedStrongStep  = 0.05
	// minStrongRatio is the contrast that the changed part keeps with the states of its row.
	minStrongRatio = 1.25
	// stagedMix is the share of the body background in the background of a staged row.
	stagedMix = 0.5

	// minText is the contrast that a text colour keeps on every surface that it sits on.
	minText = 4.5
	// minQuiet is the contrast that a comment, a gutter mark and a card line keep.
	minQuiet = 3.0
)

// derive computes the colours that the opencode theme has no key for. The cursor lifts the row colour towards backgroundElement by a channel sum of rowLift, so every row keeps its state.
func derive(c colors) palette {
	lift := channelLift(c.backgroundElement, c.background)
	scale := rowLift / liftSize(lift)
	onRow := func(base string, share float64) string { return shift(base, lift, scale*share) }
	p := palette{colors: c}
	p.cursor, p.cursorAdded, p.cursorRemoved = onRow(c.background, 1), onRow(c.diffAddedBg, 1), onRow(c.diffRemovedBg, 1)
	p.idle, p.idleAdded, p.idleRemoved = onRow(c.background, idleLiftShare), onRow(c.diffAddedBg, idleLiftShare), onRow(c.diffRemovedBg, idleLiftShare)
	p.stagedAdded, p.stagedRemoved = blend(c.diffAddedBg, c.background, stagedMix), blend(c.diffRemovedBg, c.background, stagedMix)
	p.cursorStagedAdded, p.cursorStagedRemoved = onRow(p.stagedAdded, 1), onRow(p.stagedRemoved, 1)
	p.idleStagedAdded, p.idleStagedRemoved = onRow(p.stagedAdded, idleLiftShare), onRow(p.stagedRemoved, idleLiftShare)
	p.selection = blend(c.background, c.primary, selectionMix)
	p.stagedAddedStrong = weakStrong(c.diffAddedStrongBg, c.background, p.stagedAdded, p.cursorStagedAdded, p.idleStagedAdded, p.selection)
	p.stagedRemovedStrong = weakStrong(c.diffRemovedStrongBg, c.background, p.stagedRemoved, p.cursorStagedRemoved, p.idleStagedRemoved, p.selection)
	p.focus = blend(c.backgroundElement, c.primary, selectionMix)
	p.match, p.matchHere = blend(c.background, c.warning, matchMix), c.warning
	p.matchFg, p.matchHereFg = textOn(p.match, c.text), textOn(p.matchHere, c.text, c.background)
	p.lineNumber = p.diffLineNumber
	return p
}

// weakStrong blends the changed-part background towards the body background. A larger share of the body is weaker, so the first share that keeps minStrongRatio with each of the others is the weakest one.
func weakStrong(strong, body string, others ...string) string {
	for step := stagedStrongSteps; step > 0; step-- {
		out := blend(strong, body, float64(step)*stagedStrongStep)
		ok := true
		for _, o := range others {
			ok = ok && contrastOf(out, o) >= minStrongRatio
		}
		if ok {
			return out
		}
	}
	// No weaker share passes, so the changed part keeps the full strong colour.
	return strong
}

func blend(from, to string, share float64) string {
	a, b := parseHex(from), parseHex(to)
	var out [3]int
	for i := range out {
		out[i] = a[i] + int(math.Round(float64(b[i]-a[i])*share))
	}
	return fmt.Sprintf("#%02x%02x%02x", out[0], out[1], out[2])
}

func luminanceOf(hex string) float64 {
	c := parseHex(hex)
	lin := func(v int) float64 {
		x := float64(v) / 255
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c[0]) + 0.7152*lin(c[1]) + 0.0722*lin(c[2])
}

func contrastOf(a, b string) float64 {
	la, lb := luminanceOf(a), luminanceOf(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// textOn picks the candidate with the highest contrast on bg. When none reaches minText, pure black or white decides.
func textOn(bg string, candidates ...string) string {
	best := candidates[0]
	for _, c := range candidates[1:] {
		if contrastOf(c, bg) > contrastOf(best, bg) {
			best = c
		}
	}
	if contrastOf(best, bg) >= minText {
		return best
	}
	for _, c := range []string{"#000000", "#ffffff"} {
		if contrastOf(c, bg) > contrastOf(best, bg) {
			best = c
		}
	}
	return best
}

func extreme(bg string) string {
	if luminanceOf(bg) > 0.5 {
		return "#000000"
	}
	return "#ffffff"
}

// raise blends from towards to in steps of 5% until from has the floor contrast on bg. The view function, when set, gives the colours that the terminal shows.
func raise(from, to, bg string, floor float64, view func(string) string) string {
	if view == nil {
		view = func(hex string) string { return hex }
	}
	a, b := parseHex(from), parseHex(to)
	for step := 0; step <= 20; step++ {
		var mix [3]int
		for i := range mix {
			mix[i] = a[i] + int(math.Round(float64(b[i]-a[i])*float64(step)/20))
		}
		hex := fmt.Sprintf("#%02x%02x%02x", mix[0], mix[1], mix[2])
		if contrastOf(view(hex), view(bg)) >= floor {
			return hex
		}
	}
	return to
}

func channelLift(to, from string) [3]int {
	a, b := parseHex(to), parseHex(from)
	return [3]int{a[0] - b[0], a[1] - b[1], a[2] - b[2]}
}

func liftSize(l [3]int) float64 {
	return math.Abs(float64(l[0])) + math.Abs(float64(l[1])) + math.Abs(float64(l[2]))
}

func shift(hex string, lift [3]int, scale float64) string {
	c := parseHex(hex)
	var out [3]int
	for i := range c {
		out[i] = min(255, max(0, c[i]+int(math.Round(float64(lift[i])*scale))))
	}
	return fmt.Sprintf("#%02x%02x%02x", out[0], out[1], out[2])
}

func parseHex(hex string) [3]int {
	var c [3]int
	for i := range c {
		v, _ := strconv.ParseUint(hex[1+2*i:3+2*i], 16, 8)
		c[i] = int(v)
	}
	return c
}

// rows256 are the surfaces and row tints for a 256-colour terminal. The nearest-colour conversion merges the subtle steps between them or changes their hue, so each one has a fixed index.
type rows256 struct {
	panel, dialog                       string
	idle, cursor                        string
	added, idleAdded, cursorAdded       string
	removed, idleRemoved, cursorRemoved string
	addedStrong, removedStrong          string
	staged, idleStaged, cursorStaged    string
	stagedStrong                        string
	selection, match                    string
}

var (
	dark256 = rows256{
		panel: "16", dialog: "234", idle: "234", cursor: "236",
		added: "22", idleAdded: "28", cursorAdded: "29",
		removed: "52", idleRemoved: "88", cursorRemoved: "124",
		addedStrong: "34", removedStrong: "160",
		staged: "235", idleStaged: "237", cursorStaged: "239", stagedStrong: "242",
		selection: "17", match: "94",
	}
	light256 = rows256{
		panel: "255", dialog: "254", idle: "255", cursor: "254",
		added: "194", idleAdded: "157", cursorAdded: "151",
		removed: "224", idleRemoved: "217", cursorRemoved: "181",
		addedStrong: "71", removedStrong: "203", stagedStrong: "250",
		selection: "153", match: "172",
	}
)

// spec is one theme: its colours and its 256-colour rows for each variant.
type spec struct {
	dark, light       colors
	dark256, light256 rows256
}

var specs = map[string]spec{
	"github":   {githubDark, githubLight, dark256, light256},
	"opencode": {opencodeDark, opencodeLight, opencodeDark256, opencodeLight256},
}

// Names lists the themes in the order of the picker. The default theme is set in the configuration.
var Names = []string{"github", "opencode"}

var (
	opencodeDark256 = rows256{
		panel: "233", dialog: "235", idle: "234", cursor: "236",
		added: "22", idleAdded: "28", cursorAdded: "29",
		removed: "52", idleRemoved: "88", cursorRemoved: "124",
		addedStrong: "34", removedStrong: "160",
		staged: "235", idleStaged: "237", cursorStaged: "239", stagedStrong: "242",
		selection: "17", match: "94",
	}
	opencodeLight256 = rows256{
		panel: "255", dialog: "254", idle: "255", cursor: "254",
		added: "194", idleAdded: "157", cursorAdded: "151",
		removed: "224", idleRemoved: "217", cursorRemoved: "181",
		addedStrong: "71", removedStrong: "203", stagedStrong: "250",
		selection: "153", match: "130",
	}
)

func (p palette) indexed(r rows256) palette {
	p.backgroundPanel, p.backgroundElement = r.panel, r.dialog
	p.idle, p.cursor = r.idle, r.cursor
	p.diffAddedBg, p.idleAdded, p.cursorAdded = r.added, r.idleAdded, r.cursorAdded
	p.diffRemovedBg, p.idleRemoved, p.cursorRemoved = r.removed, r.idleRemoved, r.cursorRemoved
	p.diffAddedStrongBg, p.diffRemovedStrongBg = r.addedStrong, r.removedStrong
	// A light set has no staged tint: every grey that is visible on the body is darker than the full tints, so a staged row would weigh more than an unstaged row.
	if r.staged == "" {
		p.stagedAdded, p.stagedRemoved = p.background, p.background
		p.idleStagedAdded, p.idleStagedRemoved = r.idle, r.idle
		p.cursorStagedAdded, p.cursorStagedRemoved = r.cursor, r.cursor
	} else {
		p.stagedAdded, p.stagedRemoved = r.staged, r.staged
		p.idleStagedAdded, p.idleStagedRemoved = r.idleStaged, r.idleStaged
		p.cursorStagedAdded, p.cursorStagedRemoved = r.cursorStaged, r.cursorStaged
	}
	p.stagedAddedStrong, p.stagedRemovedStrong = r.stagedStrong, r.stagedStrong
	p.selection, p.match = r.selection, r.match
	p.focus = r.selection
	return p
}
