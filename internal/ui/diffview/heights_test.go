package diffview

import (
	"math/rand"
	"testing"
)

func TestFenwickBasics(t *testing.T) {
	var f fenwick
	f.build(nil)
	if f.total() != 0 || f.prefix(3) != 0 {
		t.Fatalf("empty tree: %d", f.total())
	}
	f.build([]int{3, 1, 4, 1, 5})
	for n, want := range []int{0, 3, 4, 8, 9, 14} {
		if got := f.prefix(n); got != want {
			t.Errorf("prefix(%d) = %d, want %d", n, got, want)
		}
	}
	f.set(2, 10)
	if f.total() != 20 || f.prefix(3) != 14 {
		t.Errorf("after set: total %d, prefix(3) %d", f.total(), f.prefix(3))
	}
	if f.prefix(99) != 20 || f.prefix(-1) != 0 {
		t.Errorf("out of range prefix")
	}
}

func TestFenwickMatchesSlice(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for _, n := range []int{1, 2, 3, 7, 8, 9, 100, 1000} {
		vals := make([]int, n)
		for i := range vals {
			vals[i] = 1 + rng.Intn(9)
		}
		var f fenwick
		f.build(vals)
		for step := 0; step < 500; step++ {
			i, v := rng.Intn(n), 1+rng.Intn(20)
			vals[i] = v
			f.set(i, v)
			k, sum := rng.Intn(n+1), 0
			for _, x := range vals[:k] {
				sum += x
			}
			if got := f.prefix(k); got != sum {
				t.Fatalf("n %d step %d: prefix(%d) = %d, want %d", n, step, k, got, sum)
			}
		}
		sum := 0
		for _, x := range vals {
			sum += x
		}
		if f.total() != sum {
			t.Fatalf("n %d: total %d, want %d", n, f.total(), sum)
		}
	}
}

func TestFenwickRebuildReusesStorage(t *testing.T) {
	var f fenwick
	f.build([]int{1, 2, 3, 4})
	f.build([]int{5, 5})
	if f.total() != 10 || f.prefix(1) != 5 {
		t.Errorf("rebuild: total %d", f.total())
	}
}
