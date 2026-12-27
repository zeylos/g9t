package git

import (
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"testing"
)

// orcN returns the case count that the variable name sets, else the short count under -short, else the long count.
func orcN(name string, short, long int) int {
	if n, err := strconv.Atoi(os.Getenv(name)); err == nil && n > 0 {
		return n
	}
	if testing.Short() {
		return short
	}
	return long
}

func orcText(rng *rand.Rand, lines []string, crNoise bool) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l)
		if crNoise && rng.IntN(4) == 0 {
			b.WriteByte('\r')
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func orcDropEOL(rng *rand.Rand, s string) string {
	if s != "" && rng.IntN(4) == 0 {
		return strings.TrimSuffix(s, "\n")
	}
	return s
}

func cat(parts ...[]string) []string {
	var out []string
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

var orcAlpha = []string{"a", "b", "", "a", "}"}

func orcWords(rng *rand.Rand, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = orcAlpha[rng.IntN(len(orcAlpha))]
	}
	return out
}

func orcEdit(rng *rand.Rand, base []string, tag string) []string {
	cur := append([]string{}, base...)
	for e, k := 0, 1+rng.IntN(3); e < k; e++ {
		at := rng.IntN(len(cur) + 1)
		switch rng.IntN(5) {
		case 0, 1:
			if at < len(cur) {
				n := min(1+rng.IntN(2), len(cur)-at)
				cur = cat(cur[:at:at], cur[at+n:])
			}
		case 2:
			if len(cur) > 2 {
				s := rng.IntN(len(cur) - 1)
				n := min(2+rng.IntN(3), len(cur)-s)
				cur = cat(cur[:at:at], cur[s:s+n], cur[at:])
			}
		default:
			var ins []string
			for j := 0; j < 1+rng.IntN(3); j++ {
				if rng.IntN(3) == 0 {
					ins = append(ins, fmt.Sprintf("%s%d", tag, e))
				} else {
					ins = append(ins, orcAlpha[rng.IntN(len(orcAlpha))])
				}
			}
			cur = cat(cur[:at:at], ins, cur[at:])
		}
	}
	return cur
}

// orcTwins: two equal blocks; staged edits in one block; unstaged edits above, inside, adjacent, between.
func orcTwins(rng *rand.Rand) orcCase {
	blk := orcWords(rng, 4+rng.IntN(5))
	fill := make([]string, rng.IntN(4))
	for i := range fill {
		fill[i] = orcAlpha[rng.IntN(len(orcAlpha))]
	}
	head := cat(blk, fill, blk)
	second := len(blk) + len(fill)
	target := second
	if rng.IntN(4) == 0 {
		target = 0
	}
	index := append([]string{}, head...)
	at := target + rng.IntN(len(blk)+1)
	var st []string
	for i := 0; i < 1+rng.IntN(3); i++ {
		if rng.IntN(2) == 0 {
			st = append(st, blk[rng.IntN(len(blk))])
		} else {
			st = append(st, "S"+strconv.Itoa(i))
		}
	}
	switch rng.IntN(4) {
	case 0:
		index = cat(index[:at], st, index[at:])
	case 1:
		n := min(1+rng.IntN(2), len(index)-at)
		index = cat(index[:at], index[at+n:])
	case 2:
		n := min(1+rng.IntN(2), len(index)-at)
		index = cat(index[:at], st, index[at+n:])
	default:
		// two separate staged edits so that a selection spans an unstaged change between them
		b := min(at+2, len(index))
		index = cat(index[:at], st[:1], index[at:b], []string{"S9"}, index[b:])
	}
	work := append([]string{}, index...)
	for e := 0; e < rng.IntN(4); e++ {
		if len(work) == 0 {
			break
		}
		p := rng.IntN(len(work) + 1)
		switch rng.IntN(6) {
		case 0, 1:
			var ins []string
			for i := 0; i < 1+rng.IntN(4); i++ {
				if rng.IntN(2) == 0 {
					ins = append(ins, "W"+strconv.Itoa(i))
				} else {
					ins = append(ins, blk[rng.IntN(len(blk))])
				}
			}
			work = cat(work[:p], ins, work[p:])
		case 2:
			if p < len(work) {
				work = cat(work[:p], work[p+1:])
			}
		case 3:
			if p < len(work) {
				work[p] = "C" + work[p]
			}
		case 4:
			work = cat(work[:p], st, work[p:])
		default:
			work = cat(work[:min(p, len(work))], []string{""}, work[min(p, len(work)):])
		}
	}
	cr := rng.IntN(5) == 0
	c := orcCase{head: sp(orcText(rng, head, cr)), index: sp(orcText(rng, index, cr)), work: sp(orcText(rng, work, cr))}
	if rng.IntN(3) == 0 {
		*c.head = orcDropEOL(rng, *c.head)
		*c.index = orcDropEOL(rng, *c.index)
		*c.work = orcDropEOL(rng, *c.work)
	}
	return c
}

func orcGeneral(rng *rand.Rand) orcCase {
	head := orcWords(rng, rng.IntN(12))
	index := orcEdit(rng, head, "I")
	work := index
	if rng.IntN(10) < 7 {
		work = orcEdit(rng, index, "W")
	}
	cr := rng.IntN(4) == 0
	c := orcCase{
		head:  sp(orcDropEOL(rng, orcText(rng, head, cr))),
		index: sp(orcDropEOL(rng, orcText(rng, index, cr))),
		work:  sp(orcDropEOL(rng, orcText(rng, work, cr))),
	}
	switch rng.IntN(12) {
	case 0, 1:
		c.head = nil
	case 2, 3:
		c.work = nil
	case 4:
		c.head = nil
		c.work = sp(*c.index)
	case 5:
		c.work = sp(*c.index)
	case 6:
		c.headExec = true
		c.work = nil
	case 7:
		c.head = sp("")
	case 8:
		c.index, c.work = sp(""), sp("")
	}
	return c
}

func TestDiscardStagedOracleTwins(t *testing.T) {
	n := orcN("G9T_ORACLE_TWINS", 24, 40)
	tally := &orcTally{m: map[string]int{}}
	workers := 4
	for w := 0; w < workers; w++ {
		t.Run(strconv.Itoa(w), func(t *testing.T) {
			t.Parallel()
			for i := orcN("G9T_ORACLE_START", 0, 0) + w; i < orcN("G9T_ORACLE_START", 0, 0)+n; i += workers {
				rng := rand.New(rand.NewPCG(uint64(i), 777))
				c := orcTwins(rng)
				orcRun(t, c, rng, tally, []int{-1, 1, 3})
			}
		})
	}
	t.Cleanup(func() { t.Logf("tally:\n%s", tally) })
}

func TestDiscardStagedOracleGeneral(t *testing.T) {
	n := orcN("G9T_ORACLE_GENERAL", 24, 40)
	tally := &orcTally{m: map[string]int{}}
	workers := 4
	for w := 0; w < workers; w++ {
		t.Run(strconv.Itoa(w), func(t *testing.T) {
			t.Parallel()
			for i := orcN("G9T_ORACLE_START", 0, 0) + w; i < orcN("G9T_ORACLE_START", 0, 0)+n; i += workers {
				rng := rand.New(rand.NewPCG(uint64(i), 991))
				c := orcGeneral(rng)
				orcRun(t, c, rng, tally, orcCtxs([]int{-1, 0, 2}))
			}
		})
	}
	t.Cleanup(func() { t.Logf("tally:\n%s", tally) })
}
