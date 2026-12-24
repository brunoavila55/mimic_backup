package backup

import (
	"math/rand/v2"
	"strconv"
	"testing"
)

func TestDiff(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for range 2000 {
		a, b := make([]string, rng.IntN(20)), make([]string, rng.IntN(20))
		for i := range a {
			a[i] = strconv.Itoa(rng.IntN(5))
		}
		for i := range b {
			b[i] = strconv.Itoa(rng.IntN(5))
		}
		// Compare edit distance with a small independent LCS oracle.
		var lcs [21][21]int
		for i := range a {
			for j := range b {
				lcs[i+1][j+1] = max(lcs[i][j+1], lcs[i+1][j])
				if a[i] == b[j] {
					lcs[i+1][j+1] = lcs[i][j] + 1
				}
			}
		}
		i, j, matches := 0, 0, 0
		h := Diff(a, b, 40)
		if len(h) == 0 && len(a) == len(b) && len(a) == lcs[len(a)][len(b)] {
			continue
		}
		for _, part := range h {
			for _, l := range part.Lines {
				if l.Op == " " {
					matches++
				}
				if l.Op != "+" {
					if *l.OldLine != i+1 || l.Text != a[i] {
						t.Fatal("old line")
					}
					i++
				}
				if l.Op != "-" {
					if *l.NewLine != j+1 || l.Text != b[j] {
						t.Fatal("new line")
					}
					j++
				}
			}
		}
		if i != len(a) || j != len(b) || matches != lcs[i][j] {
			t.Fatalf("%v -> %v: %v", a, b, h)
		}
	}
}

func TestLargeDiff(t *testing.T) {
	a, b := make([]string, 50000), make([]string, 50000)
	for i := range a {
		a[i] = strconv.Itoa(i)
		b[i] = a[i]
	}
	b[2] = "x"
	b[49000] = "y"
	if h := Diff(a, b, 2); len(h) != 2 || len(h[0].Lines) != 6 {
		t.Fatal("incorrect grouping")
	}
	for i := range b {
		b[i] = "unrelated"
	}
	if h := Diff(a, b, 3); len(h) != 1 || len(h[0].Lines) != 100000 {
		t.Fatal("missing edits")
	}
}
