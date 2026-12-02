package app

import (
	"testing"

	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/review"
)

func plannedItems(items ...review.Item) submitPlanned {
	return submitPlanned{plan: review.Plan{Inline: items}}
}

func reviewItem(id, path string, side review.LineSide, start, end, oldLine, newLine int, body string) review.Item {
	return review.Item{
		Comment: review.Comment{ID: id, Path: path}, Side: side, StartLine: start, EndLine: end,
		OldLine: oldLine, NewLine: newLine, Body: body,
	}
}

func forgeThread(path string, side forge.Side, line int, body string) forge.Thread {
	return forge.Thread{Path: path, Side: side, Line: line, Comments: []forge.ThreadComment{{Body: body}}}
}

func TestSentInlineGitHubMultiLine(t *testing.T) {
	p := plannedItems(reviewItem("c1", "a.go", review.SideNew, 3, 5, 0, 5, "range"))
	got := shownOnForge(sentInline(p, nil), []forge.Thread{forgeThread("a.go", forge.SideNew, 5, "range")})
	if len(got) != 1 {
		t.Errorf("ids = %v", got)
	}
}

func TestSentInlineGitLabMultiLinePrefix(t *testing.T) {
	p := plannedItems(reviewItem("c1", "a.go", review.SideNew, 3, 5, 0, 5, "range"))
	got := shownOnForge(sentInline(p, nil), []forge.Thread{forgeThread("a.go", forge.SideNew, 5, "Lines 3-5:\n\nrange")})
	if len(got) != 1 {
		t.Errorf("ids = %v", got)
	}
}

func TestSentInlineOldSide(t *testing.T) {
	p := plannedItems(reviewItem("c1", "a.go", review.SideOld, 4, 4, 4, 0, "gone"))
	got := shownOnForge(sentInline(p, nil), []forge.Thread{forgeThread("a.go", forge.SideOld, 4, "gone")})
	if len(got) != 1 {
		t.Errorf("ids = %v", got)
	}
}

func TestSentInlineBodyEdgeSpace(t *testing.T) {
	p := plannedItems(reviewItem("c1", "a.go", review.SideNew, 2, 2, 0, 2, "text"))
	got := shownOnForge(sentInline(p, nil), []forge.Thread{forgeThread("a.go", forge.SideNew, 2, "  text \r\n\n")})
	if len(got) != 1 {
		t.Errorf("ids = %v", got)
	}
}

func TestSentInlineChangedCommentNotListed(t *testing.T) {
	p := plannedItems(reviewItem("c1", "a.go", review.SideNew, 2, 2, 0, 2, "x"))
	if got := sentInline(p, []string{"c1"}); len(got) != 0 {
		t.Errorf("changed comment listed: %v", got)
	}
}

func TestSentInlineFileThreadAndOutdated(t *testing.T) {
	p := plannedItems(reviewItem("c1", "a.go", review.SideNew, 2, 2, 0, 2, "x"))
	th := forgeThread("a.go", forge.SideNew, 0, "x")
	th.Outdated = true
	if got := shownOnForge(sentInline(p, nil), []forge.Thread{th}); len(got) != 0 {
		t.Errorf("outdated thread without line must not remove: %v", got)
	}
}
