// Package review holds the types of a review and its draft file.
package review

import "time"

// Version is the version of the draft file format.
const Version = 1

type State string

const (
	Draft State = "draft"
	Sent  State = "sent"
)

type SourceKind string

const (
	SourceWorktree SourceKind = "worktree"
	SourceIndex    SourceKind = "index"
	SourceCommit   SourceKind = "commit"
)

// RefPRHead is the `Ref` of a comment on the head of a pull request.
const RefPRHead = "pr-head"

// Source says which version of the file a comment is on. `Ref` is set only for a line of the compare side of a branch or of a pull request head.
type Source struct {
	Kind SourceKind `json:"kind"`
	Hash string     `json:"hash,omitempty"`
	Ref  string     `json:"ref,omitempty"`
}

// Comment is one remark on a line range of one file.
type Comment struct {
	ID        string    `json:"id"`
	State     State     `json:"state"`
	Path      string    `json:"path"`
	Source    Source    `json:"source"`
	StartLine int       `json:"start_line"`
	EndLine   int       `json:"end_line"`
	LineText  []string  `json:"line_text"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type TargetKind string

const (
	TargetWorktree    TargetKind = "worktree"
	TargetPullRequest TargetKind = "pull_request"
)

// Values of Target.Forge.
const (
	ForgeGitHub = "github"
	ForgeGitLab = "gitlab"
)

// Target is the subject of a review. The fields after Number describe a pull request and are optional.
type Target struct {
	Kind       TargetKind `json:"kind"`
	Remote     string     `json:"remote,omitempty"`
	Number     int        `json:"number,omitempty"`
	Forge      string     `json:"forge,omitempty"`
	Host       string     `json:"host,omitempty"`
	Repo       string     `json:"repo,omitempty"`
	HeadBranch string     `json:"head_branch,omitempty"`
	BaseBranch string     `json:"base_branch,omitempty"`
	Title      string     `json:"title,omitempty"`
}

// Header returns the prompt header of a pull request target.
func (t Target) Header() Header {
	return Header{
		PullRequest:  t.Kind == TargetPullRequest,
		MergeRequest: t.Forge == ForgeGitLab,
		Number:       t.Number,
		HeadBranch:   t.HeadBranch,
		TargetBranch: t.BaseBranch,
	}
}

// Review is the content of a draft file.
type Review struct {
	Version  int       `json:"version"`
	Target   Target    `json:"target"`
	Comments []Comment `json:"comments"`
}
