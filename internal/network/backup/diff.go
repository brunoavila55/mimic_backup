// Package backup receives, cleans, masks, versions and releases configuration files.
package backup

// DiffLine is one line of a hunk. Op is " ", "+" or "-".
type DiffLine struct {
	Op      string `json:"op"`
	OldLine *int   `json:"old_line"`
	NewLine *int   `json:"new_line"`
	Text    string `json:"text"`
}

// Hunk is a group of nearby changes with context.
type Hunk struct {
	Lines []DiffLine `json:"lines"`
}

// Diff compares two versions line by line, keeping the given number of context lines.
func Diff(old, next []string, context int) []Hunk {
	context = max(0, min(context, len(old)+len(next)))
	var edits []DiffLine
	var walk func(int, int, int, int)
	walk = func(a, b, c, d int) {
		for a < b && c < d && old[a] == next[c] {
			edits = append(edits, DiffLine{" ", new(a + 1), new(c + 1), old[a]})
			a++
			c++
		}
		end := b
		for a < b && c < d && old[b-1] == next[d-1] {
			b--
			d--
		}
		x, y := bisect(old[a:b], next[c:d])
		if x > 0 || y > 0 {
			walk(a, a+x, c, c+y)
			walk(a+x, b, c+y, d)
		} else {
			for i := a; i < b; i++ {
				edits = append(edits, DiffLine{"-", new(i + 1), nil, old[i]})
			}
			for j := c; j < d; j++ {
				edits = append(edits, DiffLine{"+", nil, new(j + 1), next[j]})
			}
		}
		for i := b; i < end; i++ {
			edits = append(edits, DiffLine{" ", new(i + 1), new(d + i - b + 1), old[i]})
		}
	}
	walk(0, len(old), 0, len(next))
	hunks := []Hunk{}
	start, end := 0, 0
	for i, l := range edits {
		if l.Op == " " {
			continue
		}
		if end == 0 || i-context > end {
			if end > 0 {
				hunks = append(hunks, Hunk{edits[start:end]})
			}
			start = max(0, i-context)
		}
		end = min(i+context+1, len(edits))
	}
	if end > 0 {
		hunks = append(hunks, Hunk{edits[start:end]})
	}
	return hunks
}

// Myers' bidirectional search stores two frontiers instead of the edit
// history. Cap work on unrelated exports and emit a replacement for the
// unresolved middle. Prefix and suffix matches have already been removed.
func bisect(a, b []string) (int, int) {
	n, m := len(a), len(b)
	if n == 0 || m == 0 {
		return 0, 0
	}
	delta := n - m
	limit := min((n+m+1)/2, 2048)
	offset := limit + 1
	front, back := make([]int, 2*limit+3), make([]int, 2*limit+3)
	for depth := 0; depth <= limit; depth++ {
		for _, reverse := range []bool{false, true} {
			v, other := front, back
			otherDepth := depth - 1
			if reverse {
				v, other = back, front
				otherDepth = depth
			}
			for k := -depth; k <= depth; k += 2 {
				i := offset + k
				x := v[i+1]
				if k != -depth && (k == depth || v[i-1] >= v[i+1]) {
					x = v[i-1] + 1
				}
				y := x - k
				for x < n && y < m {
					if reverse && a[n-1-x] != b[m-1-y] || !reverse && a[x] != b[y] {
						break
					}
					x++
					y++
				}
				v[i] = x
				opposite := delta - k
				if opposite < -otherDepth || opposite > otherDepth || (opposite+otherDepth)%2 != 0 {
					continue
				}
				if x+other[offset+opposite] >= n && x <= n && y <= m && x+y > 0 && x+y < n+m {
					if reverse {
						return n - x, m - y
					}
					return x, y
				}
			}
		}
	}
	return 0, 0
}
