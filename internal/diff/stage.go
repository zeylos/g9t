package diff

// Stage tells where a changed line of a merged file is.
type Stage uint8

const (
	StageNone Stage = iota // a plain diff, or an unchanged line
	Staged                 // the index has the change
	Unstaged               // only the working tree has the change
	IndexOnly              // the index has the line; HEAD and the working tree do not
)
