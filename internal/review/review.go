package review

import (
	"bytes"
	"errors"
	"sort"
	"time"
)

var (
	ErrNotFound = errors.New("comment not found")
	ErrNotSent  = errors.New("comment is not sent")
)

func stamp(t time.Time) time.Time { return t.UTC().Truncate(time.Second) }

func (r *Review) index(id string) int {
	for i := range r.Comments {
		if r.Comments[i].ID == id {
			return i
		}
	}
	return -1
}

// Add stores a new draft comment and returns it.
func (r *Review) Add(c Comment, now time.Time) Comment {
	for c.ID == "" || r.index(c.ID) >= 0 {
		c.ID = NewID()
	}
	c.State = Draft
	c.CreatedAt = stamp(now)
	c.UpdatedAt = c.CreatedAt
	r.Comments = append(r.Comments, c)
	return c
}

// Edit sets the body of a comment. A sent comment becomes draft again.
func (r *Review) Edit(id, body string, now time.Time) error {
	i := r.index(id)
	if i < 0 {
		return ErrNotFound
	}
	if r.Comments[i].Body == body {
		return nil
	}
	r.Comments[i].Body = body
	r.Comments[i].State = Draft
	r.Comments[i].UpdatedAt = stamp(now)
	return nil
}

// Remove deletes a comment.
func (r *Review) Remove(id string) error {
	i := r.index(id)
	if i < 0 {
		return ErrNotFound
	}
	r.Comments = append(r.Comments[:i], r.Comments[i+1:]...)
	return nil
}

// Resolve deletes a sent comment.
func (r *Review) Resolve(id string) error {
	i := r.index(id)
	if i < 0 {
		return ErrNotFound
	}
	if r.Comments[i].State != Sent {
		return ErrNotSent
	}
	return r.Remove(id)
}

// MarkSent changes the draft comments with these ids to sent.
func (r *Review) MarkSent(ids []string, now time.Time) {
	for _, id := range ids {
		if i := r.index(id); i >= 0 && r.Comments[i].State == Draft {
			r.Comments[i].State = Sent
			r.Comments[i].UpdatedAt = stamp(now)
		}
	}
}

// SentMark is the body and the update time of a comment at the moment that a submit read it.
type SentMark struct {
	Body      string
	UpdatedAt time.Time
}

// MarkOf returns the mark of a comment.
func MarkOf(c Comment) SentMark { return SentMark{Body: c.Body, UpdatedAt: c.UpdatedAt} }

func (m SentMark) matches(c Comment) bool {
	return c.State == Draft && c.Body == m.Body && c.UpdatedAt.Equal(m.UpdatedAt)
}

// ChangedSince returns the ids, in order, of the comments that are gone, no longer draft, or have another body or update time than their mark.
func (r *Review) ChangedSince(sent map[string]SentMark) []string {
	var out []string
	for _, id := range sortedKeys(sent) {
		if c, ok := r.Find(id); !ok || !sent[id].matches(c) {
			out = append(out, id)
		}
	}
	return out
}

// MarkSentIf changes a draft comment to sent only when its body and update time still equal its mark.
// A comment that changed stays draft and its id is in changed. A comment that no longer exists is ignored.
func (r *Review) MarkSentIf(sent map[string]SentMark, now time.Time) (changed []string) {
	for _, id := range sortedKeys(sent) {
		i := r.index(id)
		if i < 0 {
			continue
		}
		if !sent[id].matches(r.Comments[i]) {
			changed = append(changed, id)
			continue
		}
		r.Comments[i].State = Sent
		r.Comments[i].UpdatedAt = stamp(now)
	}
	return changed
}

func sortedKeys(m map[string]SentMark) []string {
	ids := make([]string, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// ClearSent removes all sent comments and returns their number.
func (r *Review) ClearSent() int {
	kept := r.Comments[:0]
	n := 0
	for _, c := range r.Comments {
		if c.State == Sent {
			n++
			continue
		}
		kept = append(kept, c)
	}
	r.Comments = kept
	return n
}

// ClearAll removes all comments and returns their number.
func (r *Review) ClearAll() int {
	n := len(r.Comments)
	r.Comments = []Comment{}
	return n
}

// Find returns the comment with this id.
func (r *Review) Find(id string) (Comment, bool) {
	if i := r.index(id); i >= 0 {
		return r.Comments[i], true
	}
	return Comment{}, false
}

// Drafts returns the draft comments in the order of Sort.
func (r *Review) Drafts() []Comment {
	var out []Comment
	for _, c := range r.Comments {
		if c.State == Draft {
			out = append(out, c)
		}
	}
	Sort(out)
	return out
}

// Sort orders comments by path, start line, end line and id.
func Sort(cs []Comment) {
	sort.SliceStable(cs, func(i, j int) bool {
		a, b := cs[i], cs[j]
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		if a.StartLine != b.StartLine {
			return a.StartLine < b.StartLine
		}
		if a.EndLine != b.EndLine {
			return a.EndLine < b.EndLine
		}
		return a.ID < b.ID
	})
}

// Counts returns the number of draft, sent and stale comments.
func Counts(cs []Comment, stale map[string]bool) (draft, sent, staleCount int) {
	for _, c := range cs {
		switch c.State {
		case Draft:
			draft++
		case Sent:
			sent++
		}
		if stale[c.ID] {
			staleCount++
		}
	}
	return
}

// SideID identifies one side of a diff view.
type SideID struct {
	Kind SourceKind
	Hash string // for a commit: the hash that the diff uses for this side
	Ref  string // for a commit: the full branch name, or "pr-head"; else ""
}

type Where int

const (
	Hidden Where = iota
	OnBase
	OnCompare
)

func matches(src Source, s SideID) bool {
	if src.Kind != s.Kind {
		return false
	}
	if src.Kind != SourceCommit {
		return true
	}
	if src.Ref != "" {
		return src.Ref == s.Ref
	}
	return src.Hash != "" && src.Hash == s.Hash
}

// Shows tells where a comment shows in a view. The compare side wins.
func Shows(c Comment, base, compare SideID) Where {
	switch {
	case matches(c.Source, compare):
		return OnCompare
	case matches(c.Source, base):
		return OnBase
	}
	return Hidden
}

// LineRange returns the lines start..end (1-based, inclusive) of a content.
func LineRange(content []byte, start, end int) (lines []string, ok bool) {
	if start < 1 || end < start {
		return nil, false
	}
	if len(content) == 0 {
		return nil, false
	}
	content = bytes.TrimSuffix(content, []byte("\n"))
	all := bytes.Split(content, []byte("\n"))
	if end > len(all) {
		return nil, false
	}
	for _, l := range all[start-1 : end] {
		lines = append(lines, string(bytes.TrimSuffix(l, []byte("\r"))))
	}
	return lines, true
}

// IsStale tells whether the current lines differ from the lines of the comment.
func IsStale(c Comment, content []byte, exists bool) bool {
	if c.Source.Kind == SourceCommit && c.Source.Ref == "" {
		return false
	}
	if !exists {
		return true
	}
	lines, ok := LineRange(content, c.StartLine, c.EndLine)
	if !ok || len(lines) != len(c.LineText) {
		return true
	}
	for i := range lines {
		if lines[i] != c.LineText[i] {
			return true
		}
	}
	return false
}
