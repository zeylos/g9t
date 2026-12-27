package diff

import (
	"slices"
	"unicode"
	"unicode/utf8"
)

const (
	maxHunkLines = 2000
	maxLineBytes = 2000
	maxTokens    = 400
	maxAlignment = 4096
	// The alignment scores every pair of lines, so a block of many lines or bytes pairs by position.
	maxAlignLines = 128
	maxAlignBytes = 32 << 10
	// The hunk has no other limit on the alignment, so the blocks of one Changes call share a budget. Later blocks pair by position.
	maxAlignTotalBytes = 128 << 10
	maxShortRune       = 64
	maxRuneCells       = 10000
	// Total table cells that the diffs of the line pairs of one Changes call can fill.
	maxCells = 2_000_000
	// Pairs with a lower Dice score (per mille) stay without a partner in an alignment.
	minSimilarity = 300
)

// Span is a half-open byte range in Line.Text. Start and End are on rune boundaries.
type Span struct{ Start, End int }

// Changes returns the changed ranges of each line of the hunk h of f: result[i] belongs to f.Lines[h.Start+i].
// A nil entry means: no intra-line highlight for that line. It returns nil when the hunk is invalid or too big.
func Changes(f *File, h Hunk) [][]Span {
	if f == nil || h.Start < 0 || h.End > len(f.Lines) || h.Start >= h.End || h.End-h.Start > maxHunkLines {
		return nil
	}
	lines := f.Lines[h.Start:h.End]
	out := make([][]Span, len(lines))
	d := &differ{budget: maxCells, alignBudget: maxAlignTotalBytes}
	if f.Merged {
		d.pairMerged(lines, out)
	} else {
		seq := make([]int, len(lines))
		for i := range seq {
			seq[i] = i
		}
		d.pairRuns(lines, seq, out)
	}
	return out
}

// pairMerged pairs inside each source diff only: a change that the staged diff shows does not pair with a change that the unstaged diff shows.
func (d *differ) pairMerged(lines []Line, out [][]Span) {
	var staged, unstaged []int
	flush := func() {
		d.pairRuns(lines, staged, out)
		d.pairRuns(lines, unstaged, out)
		staged, unstaged = staged[:0], unstaged[:0]
	}
	for i, l := range lines {
		switch {
		case l.Kind != Removed && l.Kind != Added:
			flush()
		case l.Stage == Staged:
			staged = append(staged, i)
		default:
			unstaged = append(unstaged, i)
		}
	}
	flush()
}

// pairRuns pairs each run of removed lines in seq with the run of added lines that follows it. seq lists positions in lines.
func (d *differ) pairRuns(lines []Line, seq []int, out [][]Span) {
	for i := 0; i < len(seq); {
		if lines[seq[i]].Kind != Removed {
			i++
			continue
		}
		j := i
		for j < len(seq) && lines[seq[j]].Kind == Removed {
			j++
		}
		k := j
		for k < len(seq) && lines[seq[k]].Kind == Added {
			k++
		}
		if k > j {
			d.block(lines, seq[i:j], seq[j:k], out)
		}
		i = k
	}
}

type differ struct {
	budget      int
	alignBudget int
	table       []int32
	ids         map[string]int32
	weights     []int32
	idsA        []int32
	idsB        []int32
}

// region is a changed part: a[as:ae] on the old side and b[bs:be] on the new side. Either side can be empty.
type region struct{ as, ae, bs, be int }

// lineInfo holds the data of one line that the alignment and the pair diff share. Each part is computed at most once.
type lineInfo struct {
	text     string
	offs     []int32
	many     bool
	scanned  bool
	counted  bool
	nonSpace int
}

// tokens returns the token boundaries of the line and whether the line has more than maxTokens tokens.
// A line above maxLineBytes has no tokens.
func (l *lineInfo) tokens() ([]int32, bool) {
	if !l.scanned {
		l.scanned = true
		if len(l.text) <= maxLineBytes {
			l.offs, l.many = scanTokens(l.text)
		}
	}
	return l.offs, l.many
}

func (l *lineInfo) countNonSpace() int {
	if !l.counted {
		l.counted = true
		l.nonSpace = countNonSpace(l.text)
	}
	return l.nonSpace
}

// A line is in at most one pair, so nothing reads its tokens after the pair diff.
func (l *lineInfo) release() { l.offs, l.scanned = nil, false }

// block pairs the removed lines at the positions rem with the added lines at the positions add.
func (d *differ) block(lines []Line, rem, add []int, out [][]Span) {
	at := append(slices.Clone(rem), add...)
	infos := make([]lineInfo, len(at))
	for x := range infos {
		infos[x].text = lines[at[x]].Text
	}
	for _, p := range d.align(infos, len(rem)) {
		la, lb := &infos[p[0]], &infos[p[1]]
		out[at[p[0]]], out[at[p[1]]] = d.pair(la, lb)
		la.release()
		lb.release()
	}
}

// alignable limits the work of the alignment, which is quadratic in the number of lines. It returns the bytes of the block.
func alignable(infos []lineInfo, r int) (int, bool) {
	a := len(infos) - r
	if r == a || r*a > maxAlignment || len(infos) > maxAlignLines {
		return 0, false
	}
	n := 0
	for _, l := range infos {
		n += len(l.text)
	}
	return n, n <= maxAlignBytes
}

// align returns the pairs of indexes in infos, with the first r lines removed and the others added.
func (d *differ) align(infos []lineInfo, r int) [][2]int {
	a := len(infos) - r
	n, ok := alignable(infos, r)
	if !ok || n > d.alignBudget {
		pairs := make([][2]int, min(r, a))
		for x := range pairs {
			pairs[x] = [2]int{x, r + x}
		}
		return pairs
	}
	d.alignBudget -= n
	in, bags := bagsOf(infos, r)
	sims := make([]int, r*a)
	for x := 0; x < r; x++ {
		for y := 0; y < a; y++ {
			sims[x*a+y] = similarity(&in, &infos[x], &infos[r+y], bags[x], bags[r+y])
		}
	}
	w := a + 1
	best := make([]int, (r+1)*w)
	for x := 1; x <= r; x++ {
		for y := 1; y <= a; y++ {
			v := max(best[(x-1)*w+y], best[x*w+y-1])
			if s := sims[(x-1)*a+y-1]; s > 0 {
				v = max(v, best[(x-1)*w+y-1]+s)
			}
			best[x*w+y] = v
		}
	}
	var pairs [][2]int
	for x, y := r, a; x > 0 && y > 0; {
		s := sims[(x-1)*a+y-1]
		switch {
		case s > 0 && best[x*w+y] == best[(x-1)*w+y-1]+s:
			pairs = append(pairs, [2]int{x - 1, r + y - 1})
			x, y = x-1, y-1
		case best[x*w+y] == best[(x-1)*w+y]:
			x--
		default:
			y--
		}
	}
	slices.Reverse(pairs)
	return pairs
}

// bagsOf interns only the tokens of the smaller side. A token of the larger side that is not known adds only to the total of its bag.
func bagsOf(infos []lineInfo, r int) (interner, []bag) {
	var in interner
	bags := make([]bag, len(infos))
	removedSmall := r <= len(infos)-r
	for _, grow := range []bool{true, false} {
		for x := range infos {
			if onSmall := (x < r) == removedSmall; onSmall == grow {
				bags[x] = in.bagOf(&infos[x], grow)
			}
		}
	}
	return in, bags
}

// interner gives each distinct token of a block one number, so that a bag compares numbers and not strings.
type interner struct {
	ids   map[string]int32
	sizes []int32
}

type bagEntry struct{ id, n int32 }

// bag is the multiset of the non-space tokens of a line, sorted by id. total is the sum of the byte lengths.
type bag struct {
	entries []bagEntry
	total   int
}

func (in *interner) bagOf(l *lineInfo, grow bool) bag {
	offs, _ := l.tokens()
	if len(offs) == 0 {
		return bag{}
	}
	if in.ids == nil {
		in.ids = map[string]int32{}
	}
	s := l.text
	var ids []int32
	total := 0
	for i := 1; i < len(offs); i++ {
		t := s[offs[i-1]:offs[i]]
		if isSpaceToken(t) {
			continue
		}
		total += len(t)
		id, ok := in.ids[t]
		if !ok {
			if !grow {
				continue
			}
			id = int32(len(in.sizes))
			in.ids[t] = id
			in.sizes = append(in.sizes, int32(len(t)))
		}
		ids = append(ids, id)
	}
	slices.Sort(ids)
	var es []bagEntry
	for _, id := range ids {
		if n := len(es); n > 0 && es[n-1].id == id {
			es[n-1].n++
			continue
		}
		es = append(es, bagEntry{id, 1})
	}
	return bag{es, total}
}

// similarity returns a Dice score from 0 to 1000, or 0 when the lines are too different to be partners.
func similarity(in *interner, la, lb *lineInfo, ba, bb bag) int {
	if la.text == lb.text {
		return 1000
	}
	if len(la.text) > maxLineBytes || len(lb.text) > maxLineBytes || ba.total+bb.total == 0 {
		return 0
	}
	shared := 0
	for x, y := 0, 0; x < len(ba.entries) && y < len(bb.entries); {
		ea, eb := ba.entries[x], bb.entries[y]
		switch {
		case ea.id < eb.id:
			x++
		case ea.id > eb.id:
			y++
		default:
			shared += int(min(ea.n, eb.n) * in.sizes[ea.id])
			x, y = x+1, y+1
		}
	}
	s := 2000 * shared / (ba.total + bb.total)
	if s < minSimilarity {
		return 0
	}
	return s
}

func (d *differ) pair(la, lb *lineInfo) (ra, rb []Span) {
	a, b := la.text, lb.text
	if a == b || len(a) > maxLineBytes || len(b) > maxLineBytes {
		return nil, nil
	}
	rs := mergeRegions(a, d.diffLines(la, lb))
	if len(rs) == 0 || tooDifferent(la, lb, rs) {
		return nil, nil
	}
	for _, r := range rs {
		if r.as < r.ae {
			ra = append(ra, Span{r.as, r.ae})
		}
		if r.bs < r.be {
			rb = append(rb, Span{r.bs, r.be})
		}
	}
	return ra, rb
}

func (d *differ) diffLines(la, lb *lineInfo) []region {
	a, b := la.text, lb.text
	oa, manyA := la.tokens()
	ob, manyB := lb.tokens()
	if manyA || manyB {
		return trimRegion(a, b)
	}
	na, nb := len(oa)-1, len(ob)-1
	p, s := trimTokens(a, b, oa, ob)
	ms := d.middleMatches(a, b, oa, ob, p, na-s, nb-s)
	var rs []region
	pi, pj := p, p
	for _, m := range append(ms, [2]int{na - s, nb - s}) {
		if pi < m[0] || pj < m[1] {
			r := region{int(oa[pi]), int(oa[m[0]]), int(ob[pj]), int(ob[m[1]])}
			rs = append(rs, d.refine(a, b, r)...)
		}
		pi, pj = m[0]+1, m[1]+1
	}
	return rs
}

// trimTokens returns the lengths of the common prefix and suffix of the tokens of a and b.
func trimTokens(a, b string, oa, ob []int32) (p, s int) {
	na, nb := len(oa)-1, len(ob)-1
	tok := func(s string, o []int32, i int) string { return s[o[i]:o[i+1]] }
	for p < na && p < nb && tok(a, oa, p) == tok(b, ob, p) {
		p++
	}
	for s < na-p && s < nb-p && tok(a, oa, na-1-s) == tok(b, ob, nb-1-s) {
		s++
	}
	return p, s
}

// middleMatches runs the LCS on token ids for the tokens [p, ea) of a and [p, eb) of b, and returns the matches with indexes of the full lines.
func (d *differ) middleMatches(a, b string, oa, ob []int32, p, ea, eb int) [][2]int {
	if ea == p || eb == p || !d.fits(ea-p, eb-p) {
		return nil
	}
	if d.ids == nil {
		d.ids = map[string]int32{}
	}
	clear(d.ids)
	d.weights = d.weights[:0]
	d.idsA = d.intern(d.idsA[:0], a, oa, p, ea)
	d.idsB = d.intern(d.idsB[:0], b, ob, p, eb)
	ms := matchMiddle(d, d.idsA, d.idsB, func(id int32) int32 { return d.weights[id] })
	for i := range ms {
		ms[i][0] += p
		ms[i][1] += p
	}
	return ms
}

func (d *differ) intern(dst []int32, s string, offs []int32, from, to int) []int32 {
	for i := from; i < to; i++ {
		t := s[offs[i]:offs[i+1]]
		id, ok := d.ids[t]
		if !ok {
			id = int32(len(d.weights))
			d.ids[t] = id
			d.weights = append(d.weights, tokenWeight(t))
		}
		dst = append(dst, id)
	}
	return dst
}

// refine splits a replaced region at rune level when this stays readable.
func (d *differ) refine(a, b string, r region) []region {
	sa, sb := a[r.as:r.ae], b[r.bs:r.be]
	if sa == "" || sb == "" {
		return []region{r}
	}
	oneWord := countWords(sa) == 1 && countWords(sb) == 1
	short := utf8.RuneCountInString(sa) <= maxShortRune && utf8.RuneCountInString(sb) <= maxShortRune
	if !oneWord && !short {
		return []region{r}
	}
	sub := d.runeDiff(sa, sb)
	for i := range sub {
		sub[i].as += r.as
		sub[i].ae += r.as
		sub[i].bs += r.bs
		sub[i].be += r.bs
	}
	return sub
}

// runeDiff diffs two non-empty strings by runes. It marks both whole when the result is confetti.
func (d *differ) runeDiff(sa, sb string) []region {
	whole := []region{{0, len(sa), 0, len(sb)}}
	ka, oa := runeKeys(sa)
	kb, ob := runeKeys(sb)
	var ms [][2]int
	if len(ka)*len(kb) <= maxRuneCells {
		ms = lcs(d, ka, kb, runeWeight)
	} else {
		ms = trimMatches(ka, kb)
	}
	var rs []region
	pi, pj := 0, 0
	for _, m := range append(ms, [2]int{len(ka), len(kb)}) {
		if pi < m[0] || pj < m[1] {
			rs = append(rs, region{oa[pi], oa[m[0]], ob[pj], ob[m[1]]})
		}
		pi, pj = m[0]+1, m[1]+1
	}
	var na, nb int
	for _, r := range rs {
		if r.as < r.ae {
			na++
		}
		if r.bs < r.be {
			nb++
		}
	}
	if na > 2 || nb > 2 || len(ms)*2 < min(len(ka), len(kb)) {
		return whole
	}
	return rs
}

// trimRegion works on bytes, because it runs for lines with more than maxTokens tokens.
func trimRegion(a, b string) []region {
	p := 0
	for p < len(a) && p < len(b) {
		ca, wa := utf8.DecodeRuneInString(a[p:])
		cb, wb := utf8.DecodeRuneInString(b[p:])
		if wa != wb || ca != cb || a[p:p+wa] != b[p:p+wb] {
			break
		}
		p += wa
	}
	s := 0
	for s < len(a)-p && s < len(b)-p && a[len(a)-1-s] == b[len(b)-1-s] {
		s++
	}
	for s > 0 {
		sa, sb := snapForward(a, p, len(a)-s), snapForward(b, p, len(b)-s)
		if n := min(len(a)-sa, len(b)-sb); n < s {
			s = n
			continue
		}
		s = len(a) - sa
		break
	}
	if p == len(a)-s && p == len(b)-s {
		return nil
	}
	return []region{{p, len(a) - s, p, len(b) - s}}
}

// snapForward returns the first rune boundary of s at or after off, when the runes are decoded from the boundary from.
func snapForward(s string, from, off int) int {
	for from < off {
		_, w := utf8.DecodeRuneInString(s[from:])
		from += w
	}
	return from
}

func mergeRegions(a string, rs []region) []region {
	var out []region
	for _, r := range rs {
		if n := len(out); n > 0 && joinable(a, out[n-1], r) {
			out[n-1].ae, out[n-1].be = r.ae, r.be
			continue
		}
		out = append(out, r)
	}
	return out
}

// joinable lets two replacements swallow the one rune between them. An insertion or a deletion never covers an unchanged rune.
func joinable(a string, p, r region) bool {
	gap := r.as - p.ae
	if gap != r.bs-p.be {
		return false
	}
	if gap == 0 {
		return true
	}
	if p.as == p.ae || p.bs == p.be || r.as == r.ae || r.bs == r.be {
		return false
	}
	c, w := utf8.DecodeRuneInString(a[p.ae:])
	return w == gap && !unicode.IsSpace(c)
}

// tooDifferent reports whether both lines changed by more than half of their non-space runes.
// A pure addition or a pure removal is never too different.
func tooDifferent(la, lb *lineInfo, rs []region) bool {
	var ca, cb int
	for _, r := range rs {
		ca += countNonSpace(la.text[r.as:r.ae])
		cb += countNonSpace(lb.text[r.bs:r.be])
	}
	return mostlyChanged(ca, la.countNonSpace()) && mostlyChanged(cb, lb.countNonSpace())
}

func mostlyChanged(changed, total int) bool { return total == 0 || 2*changed > total }

func countNonSpace(s string) int {
	n := 0
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			if !isASCIISpace(c) {
				n++
			}
			i++
			continue
		}
		r, w := utf8.DecodeRuneInString(s[i:])
		if !unicode.IsSpace(r) {
			n++
		}
		i += w
	}
	return n
}

// scanTokens splits s into words, runs of white space, and single other runes.
// It returns the end offset of each token after a leading 0, and it stops at maxTokens tokens with many set.
func scanTokens(s string) (offs []int32, many bool) {
	offs = make([]int32, 1, min(len(s), maxTokens)+1)
	for i := 0; i < len(s); {
		if len(offs) > maxTokens {
			return offs, true
		}
		i = tokenEnd(s, i)
		offs = append(offs, int32(i))
	}
	return offs, false
}

func tokenEnd(s string, i int) int {
	c := s[i]
	if c < utf8.RuneSelf {
		switch {
		case isASCIIWord(c):
			return wordEnd(s, i+1)
		case isASCIISpace(c):
			return spaceEnd(s, i+1)
		}
		return i + 1
	}
	r, w := utf8.DecodeRuneInString(s[i:])
	switch {
	case isWordRune(r):
		return wordEnd(s, i+w)
	case unicode.IsSpace(r):
		return spaceEnd(s, i+w)
	}
	return i + w
}

func wordEnd(s string, n int) int {
	for n < len(s) {
		if c := s[n]; c < utf8.RuneSelf {
			if !isASCIIWord(c) {
				break
			}
			n++
			continue
		}
		r, w := utf8.DecodeRuneInString(s[n:])
		if !isWordRune(r) {
			break
		}
		n += w
	}
	return n
}

func spaceEnd(s string, n int) int {
	for n < len(s) {
		if c := s[n]; c < utf8.RuneSelf {
			if !isASCIISpace(c) {
				break
			}
			n++
			continue
		}
		r, w := utf8.DecodeRuneInString(s[n:])
		if !unicode.IsSpace(r) {
			break
		}
		n += w
	}
	return n
}

func isASCIIWord(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

func isASCIISpace(c byte) bool { return c == ' ' || c >= '\t' && c <= '\r' }

// isWordRune includes marks so that a combining mark stays with its base letter.
func isWordRune(c rune) bool {
	if c < utf8.RuneSelf {
		return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
	}
	return c == '_' || unicode.IsLetter(c) || unicode.IsDigit(c) || unicode.IsMark(c)
}

func isSpaceToken(t string) bool {
	c, _ := utf8.DecodeRuneInString(t)
	return unicode.IsSpace(c)
}

// tokenWeight lets a space count less than any other token, so that a tie still matches the spaces.
func tokenWeight(t string) int32 {
	if isSpaceToken(t) {
		return 1
	}
	return int32(len(t)) * (maxTokens + 1)
}

func runeWeight(int32) int32 { return 1 }

func countWords(s string) int {
	n := 0
	for i := 0; i < len(s); {
		c, _ := utf8.DecodeRuneInString(s[i:])
		if isWordRune(c) {
			n++
		}
		i = tokenEnd(s, i)
	}
	return n
}

// runeKeys returns one key per rune and the byte offsets, with one more offset for the end.
// An invalid byte gets a key above the range of the runes, so that it never equals U+FFFD.
func runeKeys(s string) (keys []int32, offs []int) {
	keys, offs = make([]int32, 0, len(s)), make([]int, 0, len(s)+1)
	for i := 0; i < len(s); {
		c, w := utf8.DecodeRuneInString(s[i:])
		k := int32(c)
		if c == utf8.RuneError && w == 1 {
			k = unicode.MaxRune + 1 + int32(s[i])
		}
		keys = append(keys, k)
		offs = append(offs, i)
		i += w
	}
	return keys, append(offs, len(s))
}

func trimEnds[T comparable](a, b []T) (p, s int) {
	for p < len(a) && p < len(b) && a[p] == b[p] {
		p++
	}
	for s < len(a)-p && s < len(b)-p && a[len(a)-1-s] == b[len(b)-1-s] {
		s++
	}
	return p, s
}

func trimMatches[T comparable](a, b []T) [][2]int {
	p, s := trimEnds(a, b)
	return joinMatches(a, b, p, s, nil)
}

// joinMatches adds the matches of the common prefix and suffix around the matches mid of the part between them.
func joinMatches[T any](a, b []T, p, s int, mid [][2]int) [][2]int {
	ms := make([][2]int, 0, p+len(mid)+s)
	for i := 0; i < p; i++ {
		ms = append(ms, [2]int{i, i})
	}
	for _, m := range mid {
		ms = append(ms, [2]int{p + m[0], p + m[1]})
	}
	for i := s; i > 0; i-- {
		ms = append(ms, [2]int{len(a) - i, len(b) - i})
	}
	return ms
}

// lcs returns the matched index pairs of a common subsequence of the greatest total weight, in order.
// It keeps only the prefix and suffix matches when the work budget of d is spent.
func lcs[T comparable](d *differ, a, b []T, weight func(T) int32) [][2]int {
	p, s := trimEnds(a, b)
	return joinMatches(a, b, p, s, matchMiddle(d, a[p:len(a)-s], b[p:len(b)-s], weight))
}

func (d *differ) fits(na, nb int) bool { return (na+1)*(nb+1) <= d.budget }

// matchMiddle returns the matches of a best common subsequence of two parts without common ends. It returns nil when the budget is spent.
func matchMiddle[T comparable](d *differ, a, b []T, weight func(T) int32) [][2]int {
	if len(a) == 0 || len(b) == 0 || !d.fits(len(a), len(b)) {
		return nil
	}
	w := len(b) + 1
	t := d.newTable((len(a) + 1) * w)
	// Only the last row and column need zeroing: the fill writes every other cell before it reads it.
	clear(t[len(a)*w:])
	for i := range len(a) {
		t[i*w+len(b)] = 0
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				t[i*w+j] = t[(i+1)*w+j+1] + weight(a[i])
			} else {
				t[i*w+j] = max(t[(i+1)*w+j], t[i*w+j+1])
			}
		}
	}
	var ms [][2]int
	for i, j := 0, 0; i < len(a) && j < len(b); {
		switch {
		case a[i] == b[j]:
			ms = append(ms, [2]int{i, j})
			i, j = i+1, j+1
		case t[(i+1)*w+j] >= t[i*w+j+1]:
			i++
		default:
			j++
		}
	}
	return ms
}

// newTable charges n cells to the budget. The table is reused and grows by doubling, so that a rising size does not allocate a lot.
func (d *differ) newTable(n int) []int32 {
	d.budget -= n
	if cap(d.table) < n {
		d.table = make([]int32, max(n, 2*cap(d.table)))
	}
	return d.table[:n]
}
