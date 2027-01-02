// Package monitor says which devices answer, which one started an outage and which ones only suffer it.
package monitor

// What a device looks like on a map.
const (
	Up       = "no_ar"
	Down     = "caiu"     // stopped, and nothing before it did
	Affected = "afetado"  // every way to it goes through something that is down
	Unknown  = "sem_ping" // nobody measures it
)

// Node is a device of one map. State is Up, Down or Unknown.
type Node struct {
	ID    int64
	Y     int32
	Root  bool // the rest is reached through it
	State string
}

// Places decides what each device is. Without a root, the highest ones of each connected part are it.
func Places(nodes []Node, lines [][2]int64) map[int64]string {
	byID := make(map[int64]Node, len(nodes))
	for _, n := range nodes {
		byID[n.ID] = n
	}
	next := neighbors(lines)
	reached := map[int64]bool{}
	var queue []int64
	start := func(id int64) {
		if byID[id].State != Down && !reached[id] {
			reached[id] = true
			queue = append(queue, id)
		}
	}
	roots := map[int64]bool{}
	for _, part := range parts(nodes, next) {
		for _, id := range rootsOf(part, byID) {
			roots[id] = true
			start(id)
		}
	}
	for _, n := range nodes {
		if n.State == Up { // it answers, so there is a way to it
			start(n.ID)
		}
	}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, other := range next[id] {
			start(other)
		}
	}

	places := make(map[int64]string, len(nodes))
	for _, n := range nodes {
		switch {
		case n.State != Down && reached[n.ID]:
			places[n.ID] = n.State
		case n.State != Down:
			places[n.ID] = Affected
		default:
			places[n.ID] = Affected
			if roots[n.ID] {
				places[n.ID] = Down
			}
			for _, other := range next[n.ID] {
				if reached[other] {
					places[n.ID] = Down
				}
			}
		}
	}
	return places
}

// Behind returns the affected devices whose outage comes from id.
func Behind(id int64, places map[int64]string, lines [][2]int64) []int64 {
	next := neighbors(lines)
	seen, queue, found := map[int64]bool{id: true}, []int64{id}, []int64{}
	for len(queue) > 0 {
		for _, other := range next[queue[0]] {
			if !seen[other] && places[other] == Affected {
				seen[other] = true
				queue, found = append(queue, other), append(found, other)
			}
		}
		queue = queue[1:]
	}
	return found
}

func neighbors(lines [][2]int64) map[int64][]int64 {
	next := map[int64][]int64{}
	for _, l := range lines {
		next[l[0]] = append(next[l[0]], l[1])
		next[l[1]] = append(next[l[1]], l[0])
	}
	return next
}

// parts groups the devices that are connected to each other.
func parts(nodes []Node, next map[int64][]int64) [][]int64 {
	seen, all := map[int64]bool{}, [][]int64{}
	for _, n := range nodes {
		if seen[n.ID] {
			continue
		}
		seen[n.ID] = true
		part := []int64{n.ID}
		for i := 0; i < len(part); i++ {
			for _, other := range next[part[i]] {
				if !seen[other] {
					seen[other] = true
					part = append(part, other)
				}
			}
		}
		all = append(all, part)
	}
	return all
}

func rootsOf(part []int64, byID map[int64]Node) []int64 {
	var marked, highest []int64
	for _, id := range part {
		n := byID[id]
		if n.Root {
			marked = append(marked, id)
		}
		switch {
		case len(highest) == 0 || n.Y < byID[highest[0]].Y:
			highest = []int64{id}
		case n.Y == byID[highest[0]].Y:
			highest = append(highest, id)
		}
	}
	if len(marked) > 0 {
		return marked
	}
	return highest
}
