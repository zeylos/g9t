package review

import (
	"strings"

	"github.com/zeylos/g9t/internal/diff"
)

// Item is a draft comment with its place in the diff of the pull request.
type Item struct {
	Comment Comment
	// Side, StartLine and EndLine give the lines of an inline comment. StartLine equals EndLine for one line.
	Side               LineSide
	StartLine, EndLine int
	OldLine, NewLine   int
	// OldPath is the old path of a renamed file. It is empty for another file.
	OldPath string
	Body    string
}

// Plan is what a submit to a forge needs.
type Plan struct {
	// Inline are the comments that the forge accepts on their lines, in the order of Sort.
	Inline []Item
	// Outside are the other comments, in the order of Sort. Their Side and line numbers are not set.
	Outside []Item
	// MainText is the text to add to the main text of the review for the comments in Outside. It is empty when there is none.
	MainText string
	// IDs are the ids of all draft comments, for MarkSent.
	IDs []string
	// Sent holds the mark of each draft comment of the plan, for MarkSentIf.
	Sent map[string]SentMark
}

// Sides names the two commits that the files of BuildPlan were computed with.
type Sides struct {
	// Head is the head commit of the pull request. Base is the merge base commit.
	Head, Base string
}

// BuildPlan sorts the draft comments into inline comments and comments for the main text.
// A comment is a candidate for the new side when its Ref is RefPRHead. It keeps that side for an earlier head hash too, unless it is stale.
// A comment is a candidate for the old side when its source is a commit with no Ref and the hash of sides.Base.
// Every other comment goes to the main text with a note of its source. Then InDiff decides for the candidates.
// A stale comment and a comment on a file with no diff go to the main text.
// Files holds the diff of each path, parsed from the diff of the pull request.
func BuildPlan(cs []Comment, files map[string]diff.File, sides Sides, stale map[string]bool, t diff.Templates) Plan {
	var p Plan
	var parts []string
	for _, c := range sortedDrafts(cs) {
		p.IDs = append(p.IDs, c.ID)
		if p.Sent == nil {
			p.Sent = map[string]SentMark{}
		}
		p.Sent[c.ID] = MarkOf(c)
		body := strings.TrimRight(c.Body, " \t\r\n")
		candidate := false
		if side, ok := sideOf(c.Source, sides); ok {
			candidate = true
			f, has := files[c.Path]
			if pl := InDiff(f, side, c.StartLine, c.EndLine); has && !stale[c.ID] && pl.InDiff {
				p.Inline = append(p.Inline, Item{
					Comment: c, Side: side, StartLine: c.StartLine, EndLine: c.EndLine,
					OldLine: pl.OldLine, NewLine: pl.NewLine, OldPath: f.OldPath, Body: body,
				})
				continue
			}
		}
		p.Outside = append(p.Outside, Item{Comment: c, Body: body})
		ref := Reference(t, c)
		if !candidate {
			ref += sourceNote(c.Source)
		}
		if stale[c.ID] {
			ref += " (the lines changed after this comment)"
		}
		parts = append(parts, ref+"\n\n"+body)
	}
	p.MainText = strings.Join(parts, "\n\n")
	return p
}

// JoinMainText puts the text of the user and the addition of a Plan in one text.
func JoinMainText(user, addition string) string {
	user = strings.TrimRight(user, " \t\r\n")
	switch {
	case addition == "":
		return user
	case user == "":
		return addition
	}
	return user + "\n\n" + addition
}

func sortedDrafts(cs []Comment) []Comment {
	var out []Comment
	for _, c := range cs {
		if c.State == Draft {
			out = append(out, c)
		}
	}
	Sort(out)
	return out
}

func sideOf(s Source, sides Sides) (LineSide, bool) {
	if s.Kind != SourceCommit {
		return 0, false
	}
	switch {
	case s.Ref == RefPRHead:
		return SideNew, true
	case s.Ref == "" && sides.Base != "" && strings.EqualFold(s.Hash, sides.Base):
		return SideOld, true
	}
	return 0, false
}

func sourceNote(s Source) string {
	switch s.Kind {
	case SourceIndex:
		return " (staged content)"
	case SourceCommit:
		return " (at " + shortHash(s.Hash) + ")"
	}
	return ""
}
