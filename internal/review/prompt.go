package review

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/zeylos/g9t/internal/diff"
)

// Header describes the target of a prompt.
type Header struct {
	Branch       string // current branch; "" when HEAD is detached
	ShortHash    string // used when HEAD is detached
	PullRequest  bool
	MergeRequest bool // with PullRequest: the forge calls it a merge request
	Number       int
	HeadBranch   string
	TargetBranch string
}

// Reference returns the reference of a comment from the templates.
func Reference(t diff.Templates, c Comment) string {
	if c.StartLine == c.EndLine {
		return strings.NewReplacer(
			"{path}", c.Path,
			"{line}", strconv.Itoa(c.StartLine),
		).Replace(t.Line)
	}
	return strings.NewReplacer(
		"{path}", c.Path,
		"{start}", strconv.Itoa(c.StartLine),
		"{end}", strconv.Itoa(c.EndLine),
	).Replace(t.Range)
}

// Prompt returns the agent prompt for the comments.
func Prompt(h Header, cs []Comment, stale map[string]bool, t diff.Templates) string {
	sorted := append([]Comment(nil), cs...)
	Sort(sorted)
	count := "1 comment."
	if len(sorted) != 1 {
		count = fmt.Sprintf("%d comments.", len(sorted))
	}
	var b strings.Builder
	switch {
	case h.PullRequest && h.MergeRequest:
		fmt.Fprintf(&b, "Review of merge request !%d (`%s` into `%s`). %s\n", h.Number, h.HeadBranch, h.TargetBranch, count)
	case h.PullRequest:
		fmt.Fprintf(&b, "Review of pull request #%d (`%s` into `%s`). %s\n", h.Number, h.HeadBranch, h.TargetBranch, count)
	case h.Branch != "":
		fmt.Fprintf(&b, "Review of the working tree on branch `%s`. %s\n", h.Branch, count)
	default:
		fmt.Fprintf(&b, "Review of the working tree at `%s`. %s\n", h.ShortHash, count)
	}
	b.WriteString("Verify each comment against the current code before you change the code.\n")
	for _, c := range sorted {
		b.WriteString("\n")
		b.WriteString(Reference(t, c))
		switch c.Source.Kind {
		case SourceIndex:
			b.WriteString(" (staged content)")
		case SourceCommit:
			b.WriteString(" (at " + shortHash(c.Source.Hash) + ")")
		}
		if stale[c.ID] {
			b.WriteString(" (the lines changed after this comment)")
		}
		b.WriteString("\n")
		b.WriteString(strings.TrimRight(c.Body, " \t\r\n"))
		b.WriteString("\n")
	}
	return b.String()
}

func shortHash(h string) string {
	if len(h) > 7 {
		return h[:7]
	}
	return h
}
