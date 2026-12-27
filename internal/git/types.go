// Package git runs the git command and parses its output.
package git

import "time"

type SideKind int

const (
	SideWorktree SideKind = iota
	SideIndex
	SideRef
)

// Side is the working tree, the index or a ref. Ref is the name the user gave: branch, tag or hash.
type Side struct {
	Kind SideKind
	Ref  string
}

func Worktree() Side { return Side{Kind: SideWorktree} }

func Index() Side { return Side{Kind: SideIndex} }

func Ref(name string) Side { return Side{Kind: SideRef, Ref: name} }

// String returns "WORKTREE", "INDEX" or the ref.
func (s Side) String() string {
	switch s.Kind {
	case SideWorktree:
		return "WORKTREE"
	case SideIndex:
		return "INDEX"
	}
	return s.Ref
}

type PairKind int

const (
	PairSides   PairKind = iota // free pair with the merge base rule
	PairCommit                  // one commit against its first parent
	PairStash                   // one stash entry
	PairChanges                 // HEAD against the working tree, with the staged and the unstaged changes joined
)

// Pair is a base and a compare side; PairCommit diffs Compare against its first parent, or Base^1 when Base is a ref; PairStash sets only Compare; PairChanges resolves as the PairSides of the same sides.
type Pair struct {
	Kind          PairKind
	Base, Compare Side
}

// Resolved is a Pair after g9t asked git for the hashes.
type Resolved struct {
	Pair Pair
	// BaseRev is the hash that the diff uses as base. It is "" for the index or the working tree,
	// the merge base when the rule uses one, and the empty tree hash for a root commit.
	BaseRev string
	// CompareRev is the hash of the compare side. It is "" for the index or the working tree.
	CompareRev string
	// Args are the arguments of `git diff` for this pair, without paths.
	Args []string
	// Untracked is true when the file list must include the untracked files.
	Untracked bool
}

// FileChange is one changed file. Status is one of A M D R C T U ?.
type FileChange struct {
	Path    string
	OldPath string
	Status  byte
}

// StatusEntry is one entry of `git status`.
type StatusEntry struct {
	Path, OldPath string
	X, Y          byte
	Untracked     bool
	Unmerged      bool
}

// Head describes HEAD.
type Head struct {
	Branch   string
	Hash     string
	Short    string
	Detached bool
	Unborn   bool
}

// Branch is a local or remote branch.
type Branch struct {
	Name, Ref, Hash, Short, Upstream, Subject string
	Time                                      time.Time
	Current, Remote                           bool
}

// Tag is a tag.
type Tag struct {
	Name, Ref, Hash, Short, Subject string
	// Object is the hash that the ref holds: the tag object for an annotated tag, else Hash.
	Object    string
	Time      time.Time
	Annotated bool
}

// Commit is a commit.
type Commit struct {
	Hash, Short, Author, Subject string
	Parents                      []string
	Time                         time.Time
}

// Stash is a stash entry. Name is "stash@{0}".
type Stash struct {
	Name, Hash, Branch, Subject string
	Time                        time.Time
}
