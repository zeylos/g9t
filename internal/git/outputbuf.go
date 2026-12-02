package git

import "unicode/utf8"

const (
	outputHead = 1 << 20
	outputTail = 3 << 20
	cutLine    = "(... output cut ...)"
)

// limitedBuffer keeps the first headMax bytes and the last tailMax bytes of what it receives.
type limitedBuffer struct {
	head    []byte
	tail    []byte
	total   int64
	headMax int
	tailMax int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	b.total += int64(n)
	if room := b.headMax - len(b.head); room > 0 {
		k := min(room, len(p))
		b.head = append(b.head, p[:k]...)
		p = p[k:]
	}
	if len(p) == 0 {
		return n, nil
	}
	b.tail = append(b.tail, p...)
	if len(b.tail) > 2*b.tailMax {
		b.tail = append(b.tail[:0], b.tail[len(b.tail)-b.tailMax:]...)
	}
	return n, nil
}

func (b *limitedBuffer) String() string {
	tail := b.tail
	if len(tail) > b.tailMax {
		tail = tail[len(tail)-b.tailMax:]
	}
	if b.total <= int64(b.headMax+b.tailMax) {
		return string(b.head) + string(tail)
	}
	head := b.head
	for i := len(head) - 1; i >= 0 && i >= len(head)-3; i-- {
		if utf8.RuneStart(head[i]) {
			if !utf8.FullRune(head[i:]) {
				head = head[:i]
			}
			break
		}
	}
	for len(tail) > 0 && !utf8.RuneStart(tail[0]) {
		tail = tail[1:]
	}
	sep := cutLine + "\n"
	if len(head) > 0 && head[len(head)-1] != '\n' {
		sep = "\n" + sep
	}
	return string(head) + sep + string(tail)
}
