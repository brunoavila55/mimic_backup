package monitor

import (
	"maps"
	"slices"
	"testing"
)

func TestPlaces(t *testing.T) {
	// 1 is on top. 2 and 3 are below it, 4 below 2, 5 below 4. A line between 4 and 3 closes a ring.
	tree := [][2]int64{{1, 2}, {1, 3}, {2, 4}, {4, 5}}
	ring := append(slices.Clone(tree), [2]int64{3, 4})
	level := map[int64]int32{1: 1, 2: 4, 3: 4, 4: 7, 5: 10}
	for _, c := range []struct {
		name  string
		lines [][2]int64
		down  []int64
		blind []int64 // without ping
		root  int64
		want  map[int64]string // the others are up
	}{
		{"all up", tree, nil, nil, 0, nil},
		{"one origin, the rest is affected", tree, []int64{2, 4, 5}, nil, 0, map[int64]string{2: Down, 4: Affected, 5: Affected}},
		{"another way is alive", ring, []int64{2}, nil, 0, map[int64]string{2: Down}},
		{"two problems with another way", ring, []int64{2, 5}, nil, 0, map[int64]string{2: Down, 5: Down}},
		{"both ways are down", ring, []int64{2, 3, 4, 5}, nil, 0, map[int64]string{2: Down, 3: Down, 4: Affected, 5: Affected}},
		{"no ping behind an outage", tree, []int64{2, 5}, []int64{4}, 0, map[int64]string{2: Down, 4: Affected, 5: Affected}},
		{"no ping on the way", tree, []int64{5}, []int64{2, 4}, 0, map[int64]string{2: Unknown, 4: Unknown, 5: Down}},
		{"it still answers", tree, []int64{2, 5}, nil, 0, map[int64]string{2: Down, 5: Down}},
		{"top is down", tree, []int64{1, 2, 3, 4, 5}, nil, 0, map[int64]string{1: Down, 2: Affected, 3: Affected, 4: Affected, 5: Affected}},
		{"root chosen by hand", tree, []int64{4, 2, 1, 3}, nil, 5, map[int64]string{4: Down, 2: Affected, 1: Affected, 3: Affected}},
		{"without lines each one is alone", nil, []int64{2, 4}, nil, 0, map[int64]string{2: Down, 4: Down}},
	} {
		t.Run(c.name, func(t *testing.T) {
			nodes, want := []Node{}, map[int64]string{}
			for id := int64(1); id <= 5; id++ {
				n := Node{ID: id, Y: level[id], Root: id == c.root, State: Up}
				if slices.Contains(c.down, id) {
					n.State = Down
				}
				if slices.Contains(c.blind, id) {
					n.State = Unknown
				}
				nodes, want[id] = append(nodes, n), Up
			}
			maps.Copy(want, c.want)
			if got := Places(nodes, c.lines); !maps.Equal(got, want) {
				t.Errorf("got %v, want %v", got, want)
			}
		})
	}
}

func TestBehindStopsAtTheOtherOrigin(t *testing.T) {
	lines := [][2]int64{{1, 2}, {2, 3}, {1, 4}, {4, 5}}
	places := map[int64]string{1: Up, 2: Down, 3: Affected, 4: Down, 5: Affected}
	if got := Behind(2, places, lines); !slices.Equal(got, []int64{3}) {
		t.Error(got)
	}
}
