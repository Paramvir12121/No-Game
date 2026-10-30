package sky

import (
	"math"
	"sort"
)

// A month's constellation joins its brightest stars, as star charts draw
// figures: the shortest links that reach them all (a spanning tree), no
// star with more than three lines, no long jumps across the month, and,
// where one fits, a single short link closing a loop.
const (
	maxDegree = 3
	maxLink   = 0.30 // chart units: about a month's width at the rim
)

// figureSize is how many of a month's n stars its constellation joins.
func figureSize(n int) int {
	if n < 3 {
		return 0
	}
	return min(n, max(5, min(5+n/8, 14)))
}

// constellation is month m's figure among stars: pairs of indexes, in an
// order to draw them in (outward from its brightest star).
func constellation(stars []Placed, m int) [][2]int {
	var idx []int
	for i, s := range stars {
		if s.Month == m {
			idx = append(idx, i)
		}
	}
	k := figureSize(len(idx))
	if k == 0 {
		return nil
	}
	sort.SliceStable(idx, func(a, b int) bool {
		sa, sb := stars[idx[a]], stars[idx[b]]
		if sa.Sec != sb.Sec {
			return sa.Sec > sb.Sec
		}
		return sa.ID < sb.ID
	})
	idx = idx[:k]

	type edge struct {
		a, b int // into idx
		d    float64
	}
	var edges []edge
	for a := 0; a < k; a++ {
		for b := a + 1; b < k; b++ {
			pa, pb := stars[idx[a]], stars[idx[b]]
			edges = append(edges, edge{a, b, math.Hypot(pa.X-pb.X, pa.Y-pb.Y)})
		}
	}
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].d != edges[j].d {
			return edges[i].d < edges[j].d
		}
		return edges[i].a*k+edges[i].b < edges[j].a*k+edges[j].b
	})

	// Kruskal, with the degree and length limits.
	parent := make([]int, k)
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(i int) int {
		if parent[i] != i {
			parent[i] = find(parent[i])
		}
		return parent[i]
	}
	deg := make([]int, k)
	adj := make([][]int, k)
	var tree []edge
	for _, e := range edges {
		if e.d > maxLink || deg[e.a] >= maxDegree || deg[e.b] >= maxDegree {
			continue
		}
		ra, rb := find(e.a), find(e.b)
		if ra == rb {
			continue
		}
		parent[ra] = rb
		deg[e.a]++
		deg[e.b]++
		adj[e.a], adj[e.b] = append(adj[e.a], e.b), append(adj[e.b], e.a)
		tree = append(tree, e)
	}

	// One loop, as many figures have: the shortest link not in the tree
	// that closes a ring of four or more stars and is no longer than the
	// tree's typical link.
	if k >= 7 && len(tree) > 2 {
		ds := make([]float64, len(tree))
		for i, e := range tree {
			ds[i] = e.d
		}
		sort.Float64s(ds)
		median := ds[len(ds)/2]
		for _, e := range edges {
			if e.d > median*1.25 {
				break
			}
			if deg[e.a] >= maxDegree || deg[e.b] >= maxDegree || find(e.a) != find(e.b) || hops(adj, e.a, e.b) < 3 {
				continue
			}
			deg[e.a]++
			deg[e.b]++
			adj[e.a], adj[e.b] = append(adj[e.a], e.b), append(adj[e.b], e.a)
			break
		}
	}

	// Drawing order: outward from the brightest star, each piece of the
	// figure in turn.
	var out [][2]int
	seen := make([]bool, k)
	done := map[[2]int]bool{}
	for start := 0; start < k; start++ {
		if seen[start] {
			continue
		}
		queue := []int{start}
		seen[start] = true
		for len(queue) > 0 {
			a := queue[0]
			queue = queue[1:]
			for _, b := range adj[a] {
				key := [2]int{min(a, b), max(a, b)}
				if !done[key] {
					done[key] = true
					out = append(out, [2]int{idx[a], idx[b]})
				}
				if !seen[b] {
					seen[b] = true
					queue = append(queue, b)
				}
			}
		}
	}
	return out
}

// hops is how many links apart a and b are in adj (-1 if not joined).
func hops(adj [][]int, a, b int) int {
	dist := map[int]int{a: 0}
	queue := []int{a}
	for len(queue) > 0 {
		x := queue[0]
		queue = queue[1:]
		if x == b {
			return dist[x]
		}
		for _, y := range adj[x] {
			if _, ok := dist[y]; !ok {
				dist[y] = dist[x] + 1
				queue = append(queue, y)
			}
		}
	}
	return -1
}
