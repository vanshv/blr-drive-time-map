package model

import (
	"math"
	"strconv"
	"strings"
)

type aEntry struct {
	node int32
	f, g float64
}

type aHeap []aEntry

func aLess(a, b aEntry) bool {
	if a.f != b.f {
		return a.f < b.f
	}
	if a.g != b.g {
		return a.g > b.g
	}
	return a.node < b.node
}

func (h *aHeap) push(e aEntry) {
	*h = append(*h, e)
	i := len(*h) - 1
	for i > 0 {
		p := (i - 1) / 2
		if !aLess((*h)[i], (*h)[p]) {
			break
		}
		(*h)[i], (*h)[p] = (*h)[p], (*h)[i]
		i = p
	}
}

func (h *aHeap) pop() aEntry {
	old := *h
	top := old[0]
	last := old[len(old)-1]
	old = old[:len(old)-1]
	if len(old) > 0 {
		old[0] = last
		i := 0
		for {
			l := 2*i + 1
			if l >= len(old) {
				break
			}
			best := l
			if r := l + 1; r < len(old) && aLess(old[r], old[l]) {
				best = r
			}
			if !aLess(old[best], old[i]) {
				break
			}
			old[i], old[best] = old[best], old[i]
			i = best
		}
	}
	*h = old
	return top
}

// Workspace is a per-worker reusable A*/Dijkstra search workspace. It is not
// safe for concurrent use; create one per goroutine.
type Workspace struct {
	c *GraphCache

	gen      uint32
	dist     []float64
	stamp    []uint32
	prevNode []int32
	prevEdge []int32
	heap     aHeap

	banGen  uint32
	banNode []uint32
	banEdge []uint32

	landmarks *LandmarkTable

	DbgCalls     int
	DbgPops      int
	DbgExhausted int
}

// NewWorkspace allocates a search workspace for graph cache c.
func NewWorkspace(c *GraphCache) *Workspace {
	return &Workspace{
		c:        c,
		dist:     make([]float64, c.N),
		stamp:    make([]uint32, c.N),
		prevNode: make([]int32, c.N),
		prevEdge: make([]int32, c.N),
		heap:     make(aHeap, 0, 256),
		banNode:  make([]uint32, c.N),
		banEdge:  make([]uint32, c.M),
	}
}

// search runs A* from->to under the additive cost table. With needPath it
// reconstructs the edge sequence. When useBans is true, nodes/edges stamped
// with the workspace's current banGen are skipped. The heuristic is the
// planar distance to the target times the cheapest per-metre rate, shrunk by
// 1e-6 (and the planar scale itself is 1% conservative), so it is admissible
// for costs of the form length*rate + junction.
func (ws *Workspace) search(from, to int32, cost *CostTable, needPath, useBans bool) (float64, []int32, bool) {
	c := ws.c
	if from == to {
		if useBans && ws.banNode[from] == ws.banGen {
			return math.Inf(1), nil, false
		}
		return 0, nil, true
	}
	if useBans && (ws.banNode[from] == ws.banGen || ws.banNode[to] == ws.banGen) {
		return math.Inf(1), nil, false
	}
	ws.gen++
	ws.DbgCalls++
	if ws.gen == 0 {
		clear(ws.stamp)
		ws.gen = 1
	}
	gen := ws.gen
	latT, lonT := c.NodeLat[to], c.NodeLon[to]
	latScale, lonScale := c.heurLatScale, c.heurLonScale
	hScale := cost.MinSecPerM * (1 - 1e-6)
	var lm *LandmarkTable
	var lt [maxLandmarks]float64
	nLM := 0
	if ws.landmarks != nil && ws.landmarks.Cost == cost {
		lm = ws.landmarks
		for l := 0; l < len(lm.Dists) && l < maxLandmarks; l++ {
			lt[l] = lm.Dists[l][to]
			nLM = l + 1
		}
	}
	heur := func(v int32) float64 {
		dy := (c.NodeLat[v] - latT) * latScale
		dx := (c.NodeLon[v] - lonT) * lonScale
		h := math.Sqrt(dx*dx+dy*dy) * hScale
		for l := 0; l < nLM; l++ {
			if math.IsInf(lt[l], 0) {
				continue
			}
			dv := lm.Dists[l][v]
			if math.IsInf(dv, 0) {
				continue
			}
			if cand := lt[l] - dv; cand > h {
				h = cand
			}
		}
		return h
	}
	ws.stamp[from] = gen
	ws.dist[from] = 0
	ws.heap = ws.heap[:0]
	ws.heap.push(aEntry{node: from, f: heur(from), g: 0})
	found := false
	costOut := math.Inf(1)
	for len(ws.heap) > 0 {
		cur := ws.heap.pop()
		u := cur.node
		if ws.stamp[u] != gen || cur.g != ws.dist[u] {
			continue
		}
		ws.DbgPops++
		if u == to {
			found = true
			costOut = cur.g
			break
		}
		start, end := c.Offsets[u], c.Offsets[u+1]
		for e := start; e < end; e++ {
			if useBans && ws.banEdge[e] == ws.banGen {
				continue
			}
			v := c.Targets[e]
			if useBans && ws.banNode[v] == ws.banGen {
				continue
			}
			ng := cur.g + cost.EdgeCost[e]
			if ws.stamp[v] != gen || ng < ws.dist[v] {
				ws.stamp[v] = gen
				ws.dist[v] = ng
				if needPath {
					ws.prevNode[v] = u
					ws.prevEdge[v] = e
				}
				ws.heap.push(aEntry{node: v, f: ng + heur(v), g: ng})
			}
		}
	}
	if !found {
		ws.DbgExhausted++
		return math.Inf(1), nil, false
	}
	if !needPath {
		return costOut, nil, true
	}
	n := 0
	for cur := to; cur != from; {
		if ws.stamp[cur] != gen || ws.prevNode[cur] < 0 {
			return math.Inf(1), nil, false
		}
		n++
		if n > c.N {
			return math.Inf(1), nil, false
		}
		cur = ws.prevNode[cur]
	}
	edges := make([]int32, n)
	cur := to
	for i := n - 1; i >= 0; i-- {
		edges[i] = ws.prevEdge[cur]
		cur = ws.prevNode[cur]
	}
	return costOut, edges, true
}

// ShortestCost returns the minimum travel time from node from to node to under
// cost, or (0, false) if unreachable.
func (ws *Workspace) ShortestCost(from, to int, cost *CostTable) (float64, bool) {
	c := ws.c
	if from < 0 || to < 0 || from >= c.N || to >= c.N {
		return 0, false
	}
	v, _, ok := ws.search(int32(from), int32(to), cost, false, false)
	return v, ok
}

// ShortestPath returns one minimum-cost edge sequence from node from to node
// to under cost, or nil/false if unreachable.
func (ws *Workspace) ShortestPath(from, to int, cost *CostTable) ([]int32, float64, bool) {
	c := ws.c
	if from < 0 || to < 0 || from >= c.N || to >= c.N {
		return nil, 0, false
	}
	v, edges, ok := ws.search(int32(from), int32(to), cost, true, false)
	return edges, v, ok
}

type kPath struct {
	edges []int32
	nodes []int32
	cost  float64
	key   string
}

func edgeKey(edges []int32) string {
	var b strings.Builder
	for i, e := range edges {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Itoa(int(e)))
	}
	return b.String()
}

func equalEdges(a, b []int32) bool {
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

func makeKPath(from int32, edges []int32, cost float64, c *GraphCache) kPath {
	nodes := make([]int32, 0, len(edges)+1)
	nodes = append(nodes, from)
	for _, e := range edges {
		nodes = append(nodes, c.Targets[e])
	}
	return kPath{edges: edges, nodes: nodes, cost: cost, key: edgeKey(edges)}
}

// KShortest returns up to k loopless shortest paths from node from to node to
// under cost (Yen's algorithm over the workspace-reusing A*). It mirrors the
// semantics of core/graph.KShortestPaths: parallel edges are distinct, paths
// are in non-decreasing cost order with lexicographic edge-key tie-breaking,
// and from == to yields the single trivial (zero-edge) path.
func (ws *Workspace) KShortest(from, to, k int, cost *CostTable) [][]int32 {
	c := ws.c
	if k <= 0 || from < 0 || to < 0 || from >= c.N || to >= c.N {
		return nil
	}
	f, t := int32(from), int32(to)
	if f == t {
		return [][]int32{{}}
	}
	firstCost, firstEdges, ok := ws.search(f, t, cost, true, false)
	if !ok {
		return nil
	}
	accepted := []kPath{makeKPath(f, firstEdges, firstCost, c)}
	if k == 1 {
		return [][]int32{accepted[0].edges}
	}
	acceptedKeys := map[string]struct{}{accepted[0].key: {}}
	var cands []kPath
	candKeys := make(map[string]struct{})

	for len(accepted) < k {
		prev := accepted[len(accepted)-1]
		for i := 0; i < len(prev.edges); i++ {
			spurNode := prev.nodes[i]
			ws.banGen++
			if ws.banGen == 0 {
				clear(ws.banNode)
				clear(ws.banEdge)
				ws.banGen = 1
			}
			bg := ws.banGen
			for j := 0; j < i; j++ {
				ws.banNode[prev.nodes[j]] = bg
			}
			rootEdges := prev.edges[:i]
			for _, p := range accepted {
				if len(p.edges) > i && equalEdges(p.edges[:i], rootEdges) {
					ws.banEdge[p.edges[i]] = bg
				}
			}
			_, spurEdges, ok := ws.search(spurNode, t, cost, true, true)
			if !ok {
				continue
			}
			totalEdges := make([]int32, 0, i+len(spurEdges))
			totalEdges = append(totalEdges, rootEdges...)
			totalEdges = append(totalEdges, spurEdges...)
			key := edgeKey(totalEdges)
			if _, exists := acceptedKeys[key]; exists {
				continue
			}
			if _, exists := candKeys[key]; exists {
				continue
			}
			totalNodes := make([]int32, 0, len(totalEdges)+1)
			totalNodes = append(totalNodes, prev.nodes[:i]...)
			totalNodes = append(totalNodes, spurNode)
			for _, e := range spurEdges {
				totalNodes = append(totalNodes, c.Targets[e])
			}
			if len(totalNodes) != len(totalEdges)+1 {
				continue
			}
			var totalCost float64
			for _, e := range totalEdges {
				totalCost += cost.EdgeCost[e]
			}
			cands = append(cands, kPath{edges: totalEdges, nodes: totalNodes, cost: totalCost, key: key})
			candKeys[key] = struct{}{}
		}
		if len(cands) == 0 {
			break
		}
		best := 0
		for j := 1; j < len(cands); j++ {
			cj, cb := cands[j], cands[best]
			if cj.cost < cb.cost || (cj.cost == cb.cost && cj.key < cb.key) {
				best = j
			}
		}
		chosen := cands[best]
		cands = append(cands[:best], cands[best+1:]...)
		delete(candKeys, chosen.key)
		accepted = append(accepted, chosen)
		acceptedKeys[chosen.key] = struct{}{}
	}
	out := make([][]int32, len(accepted))
	for i := range accepted {
		out[i] = accepted[i].edges
	}
	return out
}
