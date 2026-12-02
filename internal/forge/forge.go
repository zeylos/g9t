package forge

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Kind names a forge product.
type Kind string

// The supported forges.
const (
	GitHub Kind = "github"
	GitLab Kind = "gitlab"
)

// Tool returns the name of the command line tool of the forge.
func (k Kind) Tool() string {
	if k == GitLab {
		return "glab"
	}
	return "gh"
}

// Name returns the display name of the forge.
func (k Kind) Name() string {
	if k == GitLab {
		return "GitLab"
	}
	return "GitHub"
}

// Noun returns the word of the forge for a pull request: "pull request" or "merge request".
func (k Kind) Noun() string {
	if k == GitLab {
		return "merge request"
	}
	return "pull request"
}

// Prefix returns the character that goes before a pull request number: "#" or "!".
func (k Kind) Prefix() string {
	if k == GitLab {
		return "!"
	}
	return "#"
}

// Repo identifies the base repository on a forge.
type Repo struct {
	Kind Kind
	Host string
	// Path is "owner/name" on GitHub and "group/sub/name" on GitLab.
	Path string
	// Remote is the name of the git remote that holds the base repository.
	Remote string
}

// Slug returns "host/path", the form that "gh -R" takes.
func (r Repo) Slug() string { return r.Host + "/" + r.Path }

// EscapedPath returns the path with each slash as %2F, the project form of the GitLab API.
func (r Repo) EscapedPath() string { return url.PathEscape(r.Path) }

// Ref returns the number as the user reads it: "#12" or "!12".
func (r Repo) Ref(number int) string { return r.Kind.Prefix() + strconv.Itoa(number) }

// Values of PR.Review.
const (
	ReviewNone     = ""
	ReviewApproved = "approved"
	ReviewChanges  = "changes"
	ReviewPending  = "review"
)

// Values of PR.Checks.
const (
	ChecksNone    = ""
	ChecksPass    = "pass"
	ChecksFail    = "fail"
	ChecksPending = "pending"
)

// PR is a pull request or a merge request.
type PR struct {
	Number     int
	Title      string
	Author     string
	HeadBranch string
	BaseBranch string
	// HeadSHA is the head commit that the forge reports.
	HeadSHA string
	// BaseSHA and StartSHA are the GitLab diff_refs. They are empty on GitHub.
	BaseSHA  string
	StartSHA string
	Draft    bool
	// Review is one of the Review* values.
	Review string
	// Checks is one of the Checks* values. GitLab leaves it empty.
	Checks  string
	Updated time.Time
	URL     string
	// Body is filled by Get only.
	Body string
	// Fork is true when the head branch is in another repository.
	Fork bool
}

// Side tells which file a line number belongs to.
type Side int

const (
	// SideNew is an added or unchanged line: the number is the line of the new file.
	SideNew Side = iota
	// SideOld is a removed line: the number is the line of the old file.
	SideOld
)

// ThreadComment is one comment of a thread.
type ThreadComment struct {
	Author  string
	Body    string
	Created time.Time
}

// Thread is a review thread that exists on the forge.
type Thread struct {
	ID   string
	Path string
	Side Side
	// Line and StartLine are 0 when the forge gives no line on the current head.
	Line, StartLine int
	Resolved        bool
	Outdated        bool
	// File is true for a comment on a whole file. Line is 0 then and Outdated is false.
	File     bool
	Comments []ThreadComment
}

// Verdict is the outcome of a review.
type Verdict int

const (
	VerdictComment Verdict = iota
	VerdictApprove
	VerdictRequestChanges
)

func (v Verdict) String() string {
	switch v {
	case VerdictApprove:
		return "approve"
	case VerdictRequestChanges:
		return "request changes"
	}
	return "comment"
}

// InlineComment is one comment on a line or a range of lines.
type InlineComment struct {
	Path string
	Side Side
	// Line is the last line of the range. StartLine is 0 for one line.
	Line, StartLine int
	// OldLine and NewLine are both numbers of the last line when known. GitLab needs both for an unchanged line.
	OldLine, NewLine int
	// OldPath is the old name of a renamed file. Empty means Path.
	OldPath string
	Body    string
}

// Review is a set of inline comments with a verdict and a main text.
type Review struct {
	Verdict Verdict
	Body    string
	// HeadSHA is the head commit that the comments refer to.
	HeadSHA  string
	Comments []InlineComment
}

// SubmitResult is the outcome of a submit.
type SubmitResult struct {
	URL string
	// Note is a text for the user, for example "GitLab stored the review as reviewed".
	Note string
}

// DefaultReviewBody is the main text that the caller adds when the user writes none.
const DefaultReviewBody = "Review from g9t."

// ErrStaleHead says that the pull request has a newer head than the review. Submit sends nothing then.
var ErrStaleHead = errors.New("The pull request has new commits. Fetch it again.")

// HeadReporter is an optional interface of a Forge. LastHead returns the head commit that the last
// successful Threads call saw, or "" when there is none.
type HeadReporter interface {
	LastHead() string
}

// Validator is an optional interface of a Forge. Validate checks a review with no request.
type Validator interface {
	Validate(Review) error
}

type gateKey struct{}

// WithWriteGate returns a context whose gate Submit calls once, after its checks and before its first write request.
// A gate error stops the submit with nothing sent.
func WithWriteGate(ctx context.Context, gate func(ctx context.Context) error) context.Context {
	return context.WithValue(ctx, gateKey{}, gate)
}

func writeGate(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return &NotSentError{Err: err}
	}
	if gate, ok := ctx.Value(gateKey{}).(func(ctx context.Context) error); ok {
		if err := gate(ctx); err != nil {
			return &NotSentError{Err: err}
		}
	}
	return nil
}

// Forge is the access to the pull requests of one base repository.
type Forge interface {
	Repo() Repo
	// Check tells if the tool is installed and has a login for the host.
	Check(ctx context.Context) error
	// Viewer returns the login of the user on the host.
	Viewer(ctx context.Context) (login string, err error)
	// List returns the open pull requests, newest update first, 100 at most.
	List(ctx context.Context) ([]PR, error)
	// Get returns one pull request with Body and the hashes.
	Get(ctx context.Context, number int) (PR, error)
	// Threads returns the review threads that exist on the forge.
	Threads(ctx context.Context, number int) ([]Thread, error)
	// HeadRef returns the ref to fetch: refs/pull/<n>/head or refs/merge-requests/<n>/head.
	HeadRef(number int) string
	// Submit sends the review as one action.
	Submit(ctx context.Context, number int, r Review) (SubmitResult, error)
}

// TrimLines removes trailing spaces and line ends.
func TrimLines(text string) string { return strings.TrimRight(text, " \t\r\n") }
