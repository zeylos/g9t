package git

import "errors"

// RefAt is a ref and the commit that a table showed for it.
type RefAt struct{ Ref, Hash string }

var (
	ErrStashChanged    = errors.New("The stash changed. Try again.")
	ErrBranchesChanged = errors.New("The branches changed. Try again.")
	ErrTagsChanged     = errors.New("The tags changed. Try again.")
)
