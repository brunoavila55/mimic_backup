package queue

import "slices"

// SetDiff installs the backup service's zero-context diff before any uploads.
// Inverting this dependency avoids a cycle: backup release calls Enqueue.
func SetDiff(fn func(old, current []string) (removed, added []int)) {
	diff = fn
}

var diff func(old, current []string) (removed, added []int)

// lineMap returns one-based destinations, zero for removed or changed lines.
// Zero-context hunks omit unchanged lines, so walk the gaps between edits.
func lineMap(old, current []string) []int32 {
	if diff == nil {
		return matchLines(old, current)
	}
	oldEdits, newEdits := diff(old, current)
	if len(oldEdits)+len(newEdits) == 0 && !slices.Equal(old, current) {
		return matchLines(old, current)
	}
	removed, added := make([]bool, len(old)+1), make([]bool, len(current)+1)
	for _, i := range oldEdits {
		removed[i] = true
	}
	for _, i := range newEdits {
		added[i] = true
	}
	m := make([]int32, len(old)+1)
	for i, j := 1, 1; i <= len(old) && j <= len(current); {
		switch {
		case removed[i]:
			i++
		case added[j]:
			j++
		default:
			if old[i-1] == current[j-1] {
				m[i] = int32(j)
			}
			i++
			j++
		}
	}
	return m
}

// matchLines is a linear fallback for a diff provider that returned no hunks.
// Keep equal ends and use unique common lines as anchors in the middle.
func matchLines(old, current []string) []int32 {
	m := make([]int32, len(old)+1)
	a, b := len(old), len(current)
	i := 0
	for i < min(a, b) && old[i] == current[i] {
		i++
		m[i] = int32(i)
	}
	for i < min(a, b) && old[a-1] == current[b-1] {
		m[a] = int32(b)
		a--
		b--
	}
	positions := map[string]int{}
	for j := i; j < b; j++ {
		if _, ok := positions[current[j]]; ok {
			positions[current[j]] = -1
		} else {
			positions[current[j]] = j
		}
	}
	j := i
	for i < a && j < b {
		if old[i] != current[j] {
			if pos, ok := positions[old[i]]; ok && pos >= j {
				j = pos
			} else {
				i++
				continue
			}
		}
		i++
		j++
		m[i] = int32(j)
	}
	return m
}
