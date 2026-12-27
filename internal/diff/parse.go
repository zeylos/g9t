package diff

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// Parse parses the unified diff of one file; the caller sets Partial to true when it asked git for the hunk form, because the diff alone cannot show that the file continues after the last hunk.
func Parse(raw []byte) (File, error) {
	if len(raw) == 0 {
		return File{}, nil
	}
	lines := strings.Split(string(raw), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	var blocks []File
	for i := 0; i < len(lines); {
		if lines[i] == "" && len(blocks) > 0 {
			i++
			continue
		}
		if !strings.HasPrefix(lines[i], "diff --git ") {
			return File{}, fmt.Errorf("diff: line %d: expected a diff header", i+1)
		}
		f, next, err := parseBlock(lines, i)
		if err != nil {
			return File{}, err
		}
		blocks = append(blocks, f)
		i = next
	}
	if len(blocks) == 0 {
		return File{}, nil
	}
	first := blocks[0]
	if len(blocks) > 1 {
		if second := blocks[1]; first.Status == 'D' && second.Status == 'A' && first.Path == second.Path {
			second.Status = 'T'
			second.OldBlob = first.OldBlob
			return second, nil
		}
	}
	return first, nil
}

func parseBlock(lines []string, i int) (File, int, error) {
	var f File
	gitA, gitB := splitGitHeader(strings.TrimPrefix(lines[i], "diff --git "))
	i++
	var oldName, newName, renameFrom, renameTo string
	var isNew, isDeleted, isRename, isCopy, hasMinus bool
header:
	for ; i < len(lines); i++ {
		l := lines[i]
		switch {
		case strings.HasPrefix(l, "diff --git "), strings.HasPrefix(l, "@@ "), strings.HasPrefix(l, "Binary files "):
			break header
		case strings.HasPrefix(l, "--- "):
			if i+1 >= len(lines) || !strings.HasPrefix(lines[i+1], "+++ ") {
				return f, i, fmt.Errorf("diff: line %d: expected a +++ line", i+2)
			}
			oldName = fileName(l[4:])
			newName = fileName(lines[i+1][4:])
			hasMinus = true
			i += 2
			break header
		case strings.HasPrefix(l, "old mode "):
			f.OldMode = strings.TrimSpace(l[len("old mode "):])
		case strings.HasPrefix(l, "new mode "):
			f.NewMode = strings.TrimSpace(l[len("new mode "):])
		case strings.HasPrefix(l, "index "):
			if ids, _, _ := strings.Cut(l[len("index "):], " "); strings.Contains(ids, "..") {
				f.OldBlob, f.NewBlob, _ = strings.Cut(ids, "..")
			}
		case strings.HasPrefix(l, "new file mode"):
			isNew = true
		case strings.HasPrefix(l, "deleted file mode"):
			isDeleted = true
		case strings.HasPrefix(l, "rename from "):
			isRename, renameFrom = true, unquote(l[len("rename from "):])
		case strings.HasPrefix(l, "rename to "):
			renameTo = unquote(l[len("rename to "):])
		case strings.HasPrefix(l, "copy from "):
			isCopy, renameFrom = true, unquote(l[len("copy from "):])
		case strings.HasPrefix(l, "copy to "):
			renameTo = unquote(l[len("copy to "):])
		}
	}
	if i < len(lines) && strings.HasPrefix(lines[i], "Binary files ") {
		f.Binary = true
		i++
	}
	if hasMinus {
		isNew = isNew || oldName == ""
		isDeleted = isDeleted || newName == ""
	}

	switch {
	case isRename || isCopy:
		f.Path, f.OldPath = renameTo, renameFrom
		f.Status = 'R'
		if isCopy {
			f.Status = 'C'
		}
	case isDeleted:
		f.Status = 'D'
		f.Path = firstNonEmpty(oldName, gitA)
	case isNew:
		f.Status = 'A'
		f.Path = firstNonEmpty(newName, gitB)
	default:
		f.Status = 'M'
		f.Path = firstNonEmpty(newName, oldName, gitB, gitA)
	}

	st := position{1, 1}
	for i < len(lines) && strings.HasPrefix(lines[i], "@@ ") {
		var err error
		if i, err = parseHunk(&f, &st, lines, i); err != nil {
			return f, i, err
		}
	}
	buildHunks(&f)
	return f, i, nil
}

type position struct{ oldNext, newNext int }

func parseHunk(f *File, st *position, lines []string, i int) (int, error) {
	m := hunkHeader.FindStringSubmatch(lines[i])
	if m == nil {
		return i, fmt.Errorf("diff: line %d: bad hunk header", i+1)
	}
	oldStart, oldCount := atoi(m[1]), count(m[2])
	newStart, newCount := atoi(m[3]), count(m[4])
	oldNo, newNo := oldStart, newStart
	if oldCount == 0 {
		oldNo++
	}
	if newCount == 0 {
		newNo++
	}
	if oldNo != st.oldNext || newNo != st.newNext {
		f.Partial = true
		f.Lines = append(f.Lines, Line{Kind: Gap, Text: lines[i]})
	}
	i++
	oldLeft, newLeft := oldCount, newCount
	for ; i < len(lines); i++ {
		l := lines[i]
		if strings.HasPrefix(l, `\`) {
			if n := len(f.Lines); n > 0 && f.Lines[n-1].Kind != Gap {
				f.Lines[n-1].NoEOL = true
			}
			continue
		}
		if oldLeft == 0 && newLeft == 0 {
			break
		}
		var ln Line
		switch {
		case l == "" || l[0] == ' ':
			if oldLeft == 0 || newLeft == 0 {
				return i, fmt.Errorf("diff: line %d: context line outside the hunk counts", i+1)
			}
			ln = Line{Kind: Context, Old: oldNo, New: newNo}
			oldLeft, newLeft = oldLeft-1, newLeft-1
			oldNo, newNo = oldNo+1, newNo+1
		case l[0] == '-':
			if oldLeft == 0 {
				return i, fmt.Errorf("diff: line %d: removed line outside the hunk counts", i+1)
			}
			ln = Line{Kind: Removed, Old: oldNo}
			oldLeft--
			oldNo++
		case l[0] == '+':
			if newLeft == 0 {
				return i, fmt.Errorf("diff: line %d: added line outside the hunk counts", i+1)
			}
			ln = Line{Kind: Added, New: newNo}
			newLeft--
			newNo++
		default:
			return i, fmt.Errorf("diff: line %d: unexpected line in a hunk", i+1)
		}
		if l != "" {
			l = l[1:]
		}
		if strings.HasSuffix(l, "\r") {
			l = l[:len(l)-1]
			ln.CR = true
		}
		ln.Text = l
		f.Lines = append(f.Lines, ln)
	}
	if oldLeft != 0 || newLeft != 0 {
		return i, errors.New("diff: the hunk ends before its line counts")
	}
	st.oldNext, st.newNext = oldNo, newNo
	return i, nil
}

func buildHunks(f *File) {
	start := -1
	for i, l := range f.Lines {
		changed := l.Kind == Added || l.Kind == Removed
		switch {
		case changed && start < 0:
			start = i
		case !changed && start >= 0:
			f.Hunks = append(f.Hunks, Hunk{start, i})
			start = -1
		}
	}
	if start >= 0 {
		f.Hunks = append(f.Hunks, Hunk{start, len(f.Lines)})
	}
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func count(s string) int {
	if s == "" {
		return 1
	}
	return atoi(s)
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

// unquote reads a C-style quoted name as git writes it. It works on bytes.
func unquote(s string) string {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return s
	}
	body := s[1 : len(s)-1]
	out := make([]byte, 0, len(body))
	for i := 0; i < len(body); i++ {
		c := body[i]
		if c != '\\' {
			out = append(out, c)
			continue
		}
		if i++; i >= len(body) {
			return s
		}
		switch c = body[i]; {
		case c >= '0' && c <= '7':
			n := int(c - '0')
			for k := 0; k < 2 && i+1 < len(body) && body[i+1] >= '0' && body[i+1] <= '7'; k++ {
				i++
				n = n*8 + int(body[i]-'0')
			}
			if n > 255 {
				return s
			}
			out = append(out, byte(n))
		case c == 'a':
			out = append(out, 7)
		case c == 'b':
			out = append(out, 8)
		case c == 'f':
			out = append(out, 12)
		case c == 'n':
			out = append(out, '\n')
		case c == 'r':
			out = append(out, '\r')
		case c == 't':
			out = append(out, '\t')
		case c == 'v':
			out = append(out, 11)
		case c == '\\' || c == '"':
			out = append(out, c)
		default:
			return s
		}
	}
	return string(out)
}

// fileName reads the path of a ---/+++ line without its a/ or b/ prefix. It returns "" for /dev/null.
func fileName(s string) string {
	if !strings.HasPrefix(s, `"`) {
		if i := strings.IndexByte(s, '\t'); i >= 0 {
			s = s[:i]
		}
	} else if end := closingQuote(s); end >= 0 {
		s = s[:end+1]
	}
	s = unquote(s)
	if s == "/dev/null" {
		return ""
	}
	return stripSide(s)
}

func hasSide(s string) bool { return strings.HasPrefix(s, "a/") || strings.HasPrefix(s, "b/") }

// stripSide removes one leading a/ or b/. A reverse diff puts b/ on the base side.
func stripSide(s string) string {
	if hasSide(s) {
		return s[2:]
	}
	return s
}

func closingQuote(s string) int {
	for i := 1; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '"':
			return i
		}
	}
	return -1
}

// splitGitHeader reads the two paths of a "diff --git" line, without the a/ and b/ prefixes. The prefixes come in either order.
func splitGitHeader(s string) (a, b string) {
	switch {
	case strings.HasPrefix(s, `"`):
		end := closingQuote(s)
		if end < 0 {
			return "", ""
		}
		a = unquote(s[:end+1])
		b = unquote(strings.TrimPrefix(s[end+1:], " "))
	case strings.HasSuffix(s, `"`):
		i := max(strings.LastIndex(s, ` "a/`), strings.LastIndex(s, ` "b/`))
		if i < 0 {
			return "", ""
		}
		a, b = s[:i], unquote(s[i+1:])
	default:
		first := -1
		for i := 0; i < len(s); i++ {
			if s[i] != ' ' || !hasSide(s[:i]) || !hasSide(s[i+1:]) {
				continue
			}
			if first < 0 {
				first = i
			}
			if s[2:i] == s[i+3:] {
				first = i
				break
			}
		}
		if first >= 0 {
			a, b = s[:first], s[first+1:]
		}
	}
	return stripSide(a), stripSide(b)
}
