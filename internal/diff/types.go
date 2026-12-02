// Package diff holds the model of the diff of one file.
package diff

type Kind int

const (
	Context Kind = iota
	Added
	Removed
	Gap // separates two hunks when the file is partial; its Text is the hunk header
)

// Line is one line of a file diff.
type Line struct {
	Kind  Kind
	Old   int    // line number on the base side; 0 for Added and Gap
	New   int    // line number on the compare side; 0 for Removed and Gap
	Text  string // no line ending and no "+", "-" or " " sign
	NoEOL bool   // the side has no newline after this line
	CR    bool   // the line ends with a carriage return before the newline
}

// Hunk is a group of changed lines that touch each other. Start and End are a half-open range in File.Lines.
type Hunk struct{ Start, End int }

// File is the diff of one file.
type File struct {
	Path, OldPath string
	Status        byte
	Binary        bool
	OldMode       string // from an "old mode" header; "" when the mode does not change
	NewMode       string
	Partial       bool // Lines has Gap lines and is not the full file
	Lines         []Line
	Hunks         []Hunk
}

// Range is a half-open index range in File.Lines.
type Range struct{ Start, End int }

// Templates are reference templates with {path}, {line}, {start}, {end}.
type Templates struct{ File, Line, Range string }

// DefaultTemplates returns the default reference templates.
func DefaultTemplates() Templates {
	return Templates{File: "{path}", Line: "{path}:{line}", Range: "{path}:{start}-{end}"}
}
