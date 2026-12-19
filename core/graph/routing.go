package graph

import (
	"math"
	"strconv"
	"strings"
)

// CostFunc returns the non-negative cost of traversing edgeID. Costs may be
// meters, seconds, or any other additive quantity. Return +Inf to forbid an
// edge. Negative costs are not supported.
type CostFunc func(edgeID int) float64

// HeuristicFunc returns an admissible lower bound on the cost from node to the
// target for A*. It must be non-negative; nil is treated as the zero heuristic
// (which makes A* behave like Dijkstra).
type HeuristicFunc func(node int) float64

// Path is a node/edge sequence from a source to a target.
//
// Nodes has len(Edges)+1 entries. Edges[i] leaves Nodes[i] and arrives at
// Nodes[i+1]. Cost is the sum of the edge-cost function along Edges.
type Path struct {
	Nodes []int
	Edges []int
	Cost  float64
}

// heapEntry is shared by Dijkstra and A*.
type heapEntry struct {
	node int
	f, g float64
}

// searchHeap is a binary min-heap ordered by f, then by larger g (prefer
// progress toward the target on A* ties), then by smaller node index so
// results are deterministic.
type searchHeap []heapEntry

func (h *searchHeap) push(e heapEntry) {
	*h = append(*h, e)
	i := len(*h) - 1
	for i > 0 {
		p := (i - 1) / 2
		if !h.less(i, p) {
			break
		}
		(*h)[i], (*h)[p] = (*h)[p], (*h)[i]
		i = p
	}
}

func (h *searchHeap) pop() heapEntry {
	old := *h
	n := len(old)
	top := old[0]
	last := old[n-1]
	old[n-1] = heapEntry{}
	old = old[:n-1]
	if len(old) > 0 {
		old[0] = last
		i := 0
		for {
			l := 2*i + 1
			if l >= len(old) {
				break
			}
			best := l
			if r := l + 1; r < len(old) && old.less(r, l) {
				best = r
			}
			if !old.less(best, i) {
				break
			}
			old[i], old[best] = old[best], old[i]
			i = best
		}
	}
	*h = old
	return top
}

func (h searchHeap) less(i, j int) bool {
	if h[i].f != h[j].f {
		return h[i].f < h[j].f
	}
	if h[i].g != h[j].g {
		return h[i].g > h[j].g
	}
	return h[i].node < h[j].node
}

// reconstruct builds a Path from predecessor arrays produced by Dijkstra/A*.
// prevNode/prevEdge use -1 for "no predecessor".
func reconstruct(source, target int, prevNode, prevEdge []int32) (Path, bool) {
	if target == source {
		return Path{Nodes: []int{source}, Edges: []int{}, Cost: 0}, true
	}
	count := 0
	cur := target
	for cur != source {
		if cur < 0 || cur >= len(prevNode) {
			return Path{}, false
		}
		p := int(prevNode[cur])
		e := int(prevEdge[cur])
		if p < 0 || e < 0 {
			return Path{}, false
		}
		count++
		if count > len(prevNode) {
			return Path{}, false
		}
		cur = p
	}
	nodes := make([]int, count+1)
	edges := make([]int, count)
	cur = target
	nodes[count] = target
	idx := count
	for cur != source {
		e := int(prevEdge[cur])
		p := int(prevNode[cur])
		idx--
		edges[idx] = e
		nodes[idx] = p
		cur = p
	}
	return Path{Nodes: nodes, Edges: edges}, true
}

// Dijkstra finds a minimum-cost path from source to target for the supplied
// edge-cost function. It returns (Path{}, false) if no path exists or either
// node index is invalid. A nil cost uses length in meters. If source == target
// it returns a one-node, zero-edge path with cost 0.
//
// Dijkstra is deterministic for a fixed graph and cost function.
func (g *Graph) Dijkstra(source, target int, cost CostFunc) (Path, bool) {
	n := g.NumNodes()
	if source < 0 || source >= n || target < 0 || target >= n {
		return Path{}, false
	}
	if cost == nil {
		cost = g.LengthCost
	}
	if source == target {
		return Path{Nodes: []int{source}, Edges: []int{}, Cost: 0}, true
	}
	ws := newDijkstraWorkspace(n)
	return g.dijkstraRestricted(source, target, cost, ws, nil, 0)
}

type dijkstraWorkspace struct {
	dist     []float64
	prevNode []int32
	prevEdge []int32
}

func newDijkstraWorkspace(n int) *dijkstraWorkspace {
	return &dijkstraWorkspace{
		dist:     make([]float64, n),
		prevNode: make([]int32, n),
		prevEdge: make([]int32, n),
	}
}

// banState marks banned nodes/edges for one restricted search using
// generation stamps, avoiding per-search map allocations or O(N) clears.
type banState struct {
	edgeGen []uint32
	nodeGen []uint32
	gen     uint32
}

func newBanState(g *Graph) *banState {
	return &banState{
		edgeGen: make([]uint32, g.NumEdges()),
		nodeGen: make([]uint32, g.NumNodes()),
	}
}

func (b *banState) next() uint32 {
	b.gen++
	if b.gen == 0 {
		clear(b.edgeGen)
		clear(b.nodeGen)
		b.gen = 1
	}
	return b.gen
}

// dijkstraRestricted runs Dijkstra with optional generation-stamped bans and
// reusable workspace arrays. ban may be nil.
func (g *Graph) dijkstraRestricted(source, target int, cost CostFunc, ws *dijkstraWorkspace, ban *banState, gen uint32) (Path, bool) {
	if ban != nil {
		if ban.nodeGen[source] == gen || ban.nodeGen[target] == gen {
			return Path{}, false
		}
	}
	if source == target {
		return Path{Nodes: []int{source}, Edges: []int{}, Cost: 0}, true
	}

	dist := ws.dist
	for i := range dist {
		dist[i] = math.Inf(1)
	}
	prevNode := ws.prevNode
	for i := range prevNode {
		prevNode[i] = -1
	}
	prevEdge := ws.prevEdge

	dist[source] = 0
	h := make(searchHeap, 0, 256)
	h.push(heapEntry{node: source, f: 0, g: 0})

	found := false
	for len(h) > 0 {
		cur := h.pop()
		u := cur.node
		if cur.g != dist[u] {
			continue // stale heap entry
		}
		if u == target {
			found = true
			break
		}
		start, end := int(g.offsets[u]), int(g.offsets[u+1])
		for eid := start; eid < end; eid++ {
			v := int(g.targets[eid])
			if ban != nil && (ban.edgeGen[eid] == gen || ban.nodeGen[v] == gen) {
				continue
			}
			nd := cur.g + cost(eid)
			if nd < dist[v] {
				dist[v] = nd
				prevNode[v] = int32(u)
				prevEdge[v] = int32(eid)
				h.push(heapEntry{node: v, f: nd, g: nd})
			}
		}
	}
	if !found {
		return Path{}, false
	}
	path, ok := reconstruct(source, target, prevNode, prevEdge)
	if !ok {
		return Path{}, false
	}
	path.Cost = dist[target]
	return path, true
}

// AStar finds a minimum-cost path from source to target using A* with the
// supplied admissible heuristic. It returns (Path{}, false) if no path exists
// or either node index is invalid. A nil cost uses length in meters; a nil
// heuristic uses zero (equivalent to Dijkstra).
//
// With an admissible heuristic the returned path has the same optimal cost as
// Dijkstra. For length routing use StraightLineHeuristic(target, 1).
func (g *Graph) AStar(source, target int, cost CostFunc, heuristic HeuristicFunc) (Path, bool) {
	n := g.NumNodes()
	if source < 0 || source >= n || target < 0 || target >= n {
		return Path{}, false
	}
	if cost == nil {
		cost = g.LengthCost
	}
	if source == target {
		return Path{Nodes: []int{source}, Edges: []int{}, Cost: 0}, true
	}

	// Distances from source (gScore). The heuristic supplies f = g + h.
	gScore := make([]float64, n)
	for i := range gScore {
		gScore[i] = math.Inf(1)
	}
	prevNode := make([]int32, n)
	prevEdge := make([]int32, n)
	for i := range prevNode {
		prevNode[i] = -1
		prevEdge[i] = -1
	}
	gScore[source] = 0
	h := make(searchHeap, 0, 256)
	h0 := 0.0
	if heuristic != nil {
		h0 = heuristic(source)
	}
	h.push(heapEntry{node: source, f: h0, g: 0})

	found := false
	for len(h) > 0 {
		cur := h.pop()
		u := cur.node
		if cur.g != gScore[u] {
			continue // stale heap entry
		}
		if u == target {
			found = true
			break
		}
		start, end := int(g.offsets[u]), int(g.offsets[u+1])
		for eid := start; eid < end; eid++ {
			v := int(g.targets[eid])
			ng := cur.g + cost(eid)
			if ng < gScore[v] {
				gScore[v] = ng
				prevNode[v] = int32(u)
				prevEdge[v] = int32(eid)
				hv := 0.0
				if heuristic != nil {
					hv = heuristic(v)
				}
				h.push(heapEntry{node: v, f: ng + hv, g: ng})
			}
		}
	}
	if !found {
		return Path{}, false
	}
	path, ok := reconstruct(source, target, prevNode, prevEdge)
	if !ok {
		return Path{}, false
	}
	path.Cost = gScore[target]
	return path, true
}

// StraightLineHeuristic returns a great-circle-distance heuristic for A* to
// target. scale is the cost per straight-line meter: use 1 for length cost,
// or 1/maxSpeedMps as an admissible bound for travel-time cost. The distance
// is shrunk by HeuristicSlack (1e-6) so float32 edge lengths cannot violate
// admissibility by rounding.
func (g *Graph) StraightLineHeuristic(target int, scale float64) HeuristicFunc {
	tlat, tlon := g.NodeLatLon(target)
	k := scale * (1 - HeuristicSlack)
	return func(node int) float64 {
		lat, lon := g.NodeLatLon(node)
		return HaversineMeters(lat, lon, tlat, tlon) * k
	}
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func pathEdgeKey(edges []int) string {
	var b strings.Builder
	for i, e := range edges {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Itoa(e))
	}
	return b.String()
}

type kspCandidate struct {
	path Path
	key  string
}

// KShortestPaths returns up to k loopless (no repeated node) paths from source
// to target in non-decreasing cost order, using Yen's algorithm over repeated
// Dijkstra searches. A nil cost uses length in meters. Parallel edges are
// distinguished by edge ID, so two paths with identical node sequences but
// different parallel edges count as distinct paths.
//
// If source == target, the only loopless path is the trivial one-node path.
// It returns nil for invalid nodes, k <= 0, or when target is unreachable.
func (g *Graph) KShortestPaths(source, target, k int, cost CostFunc) []Path {
	if k <= 0 {
		return nil
	}
	n := g.NumNodes()
	if source < 0 || source >= n || target < 0 || target >= n {
		return nil
	}
	if cost == nil {
		cost = g.LengthCost
	}
	if source == target {
		return []Path{{Nodes: []int{source}, Edges: []int{}, Cost: 0}}
	}

	ws := newDijkstraWorkspace(n)
	first, ok := g.dijkstraRestricted(source, target, cost, ws, nil, 0)
	if !ok {
		return nil
	}
	accepted := []Path{first}
	if k == 1 {
		return accepted
	}
	acceptedKeys := map[string]struct{}{pathEdgeKey(first.Edges): {}}
	bans := newBanState(g)
	var candidates []kspCandidate
	candidateKeys := make(map[string]struct{})

	for len(accepted) < k {
		prev := accepted[len(accepted)-1]
		for i := 0; i < len(prev.Edges); i++ {
			spurNode := prev.Nodes[i]
			gen := bans.next()

			// Root nodes before the spur node may not be revisited.
			for j := 0; j < i; j++ {
				bans.nodeGen[prev.Nodes[j]] = gen
			}
			// Remove the next edge of every accepted path sharing this root
			// edge prefix. Comparing edge prefixes (not just node prefixes)
			// keeps Yen's algorithm correct in the presence of parallel edges.
			rootEdges := prev.Edges[:i]
			for _, p := range accepted {
				if len(p.Edges) > i && equalInts(p.Edges[:i], rootEdges) {
					bans.edgeGen[p.Edges[i]] = gen
				}
			}

			spur, ok := g.dijkstraRestricted(spurNode, target, cost, ws, bans, gen)
			if !ok {
				continue
			}
			totalEdges := make([]int, 0, i+len(spur.Edges))
			totalEdges = append(totalEdges, rootEdges...)
			totalEdges = append(totalEdges, spur.Edges...)
			key := pathEdgeKey(totalEdges)
			if _, exists := acceptedKeys[key]; exists {
				continue
			}
			if _, exists := candidateKeys[key]; exists {
				continue
			}
			totalNodes := make([]int, 0, i+len(spur.Nodes))
			totalNodes = append(totalNodes, prev.Nodes[:i]...)
			totalNodes = append(totalNodes, spur.Nodes...)
			if len(totalNodes) != len(totalEdges)+1 {
				continue
			}
			var totalCost float64
			for _, e := range totalEdges {
				totalCost += cost(e)
			}
			candidates = append(candidates, kspCandidate{
				path: Path{Nodes: totalNodes, Edges: totalEdges, Cost: totalCost},
				key:  key,
			})
			candidateKeys[key] = struct{}{}
		}

		if len(candidates) == 0 {
			break
		}
		best := 0
		for j := 1; j < len(candidates); j++ {
			cj, cb := candidates[j], candidates[best]
			if cj.path.Cost < cb.path.Cost || (cj.path.Cost == cb.path.Cost && cj.key < cb.key) {
				best = j
			}
		}
		chosen := candidates[best]
		candidates = append(candidates[:best], candidates[best+1:]...)
		delete(candidateKeys, chosen.key)
		accepted = append(accepted, chosen.path)
		acceptedKeys[chosen.key] = struct{}{}
	}
	return accepted
}
