package matcher

import (
	"fmt"
	"math"
	"sort"
	"sync"

	"blr-drive-time-map/core/graph"
)

type graphData struct {
	g                *graph.Graph
	n, m             int
	nodeLat, nodeLon []float64
	offsets          []int32 // len n+1
	targets          []int32 // len m
	edgeLen          []float64
	edgeSource       []int32 // len m
	cosMaxAbsLat     float64
	degM             float64
	heurLatScale     float64
	heurLonScale     float64
}

func buildGraphData(g *graph.Graph) (*graphData, error) {
	n, m := g.NumNodes(), g.NumEdges()
	d := &graphData{
		g:          g,
		n:          n,
		m:          m,
		nodeLat:    make([]float64, n),
		nodeLon:    make([]float64, n),
		offsets:    make([]int32, n+1),
		targets:    make([]int32, m),
		edgeLen:    make([]float64, m),
		edgeSource: make([]int32, m),
		degM:       graph.EarthRadiusMeters * math.Pi / 180,
	}
	maxAbsLat := 0.0
	for i := 0; i < n; i++ {
		lat, lon := g.NodeLatLon(i)
		d.nodeLat[i] = lat
		d.nodeLon[i] = lon
		if a := math.Abs(lat); a > maxAbsLat {
			maxAbsLat = a
		}
	}
	filled := 0
	for u := 0; u < n; u++ {
		s, e := g.OutRange(u)
		if s != filled || e < s || e > m {
			return nil, fmt.Errorf("graph: non-contiguous CSR at node %d (%d..%d, filled %d)", u, s, e, filled)
		}
		d.offsets[u] = int32(s)
		for eid := s; eid < e; eid++ {
			d.targets[eid] = int32(g.EdgeTarget(eid))
			d.edgeSource[eid] = int32(u)
			d.edgeLen[eid] = g.EdgeLength(eid)
		}
		filled = e
	}
	if filled != m {
		return nil, fmt.Errorf("graph: CSR covers %d of %d edges", filled, m)
	}
	d.offsets[n] = int32(m)
	d.cosMaxAbsLat = math.Cos(maxAbsLat * math.Pi / 180)
	if d.cosMaxAbsLat < 0.01 {
		d.cosMaxAbsLat = 0.01
	}
	// 1% slack keeps the cheap planar heuristic a lower bound on great-circle
	// distance anywhere inside the graph's latitude band.
	d.heurLatScale = d.degM * 0.99
	d.heurLonScale = d.degM * d.cosMaxAbsLat * 0.99
	return d, nil
}

// reachability stores SCC ids per node and the condensation DAG, so an
// unreachable (fromNode, toNode) pair is rejected without expanding the graph.
type reachability struct {
	comps []int32
	dag   [][]int32
	cache sync.Map // pairKey(sccFrom, sccTo) -> bool
}

func buildReachability(d *graphData) *reachability {
	n, m := d.n, d.m
	// Reverse adjacency CSR.
	revCount := make([]int32, n+1)
	for e := 0; e < m; e++ {
		revCount[int(d.targets[e])+1]++
	}
	for i := 0; i < n; i++ {
		revCount[i+1] += revCount[i]
	}
	revOffsets := revCount
	revTargets := make([]int32, m)
	cursor := append([]int32(nil), revOffsets[:n]...)
	for e := 0; e < m; e++ {
		v := d.targets[e]
		revTargets[cursor[v]] = d.edgeSource[e]
		cursor[v]++
	}

	// First pass: iterative DFS finishing order on the forward graph.
	visited := make([]bool, n)
	order := make([]int32, 0, n)
	stackV := make([]int32, 0, 1024)
	stackE := make([]int32, 0, 1024)
	for s := 0; s < n; s++ {
		if visited[s] {
			continue
		}
		visited[s] = true
		stackV = append(stackV[:0], int32(s))
		stackE = append(stackE[:0], d.offsets[s])
		for len(stackV) > 0 {
			top := len(stackV) - 1
			v := stackV[top]
			e := stackE[top]
			if e < d.offsets[v+1] {
				stackE[top] = e + 1
				w := d.targets[e]
				if !visited[w] {
					visited[w] = true
					stackV = append(stackV, w)
					stackE = append(stackE, d.offsets[w])
				}
			} else {
				order = append(order, v)
				stackV = stackV[:top]
				stackE = stackE[:top]
			}
		}
	}

	// Second pass: DFS on the reverse graph in reverse finishing order.
	comp := make([]int32, n)
	for i := range comp {
		comp[i] = -1
	}
	var compCount int32
	stack := make([]int32, 0, 1024)
	for idx := n - 1; idx >= 0; idx-- {
		s := order[idx]
		if comp[s] != -1 {
			continue
		}
		comp[s] = compCount
		stack = append(stack[:0], s)
		for len(stack) > 0 {
			v := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			for e := revOffsets[v]; e < revOffsets[v+1]; e++ {
				w := revTargets[e]
				if comp[w] == -1 {
					comp[w] = compCount
					stack = append(stack, w)
				}
			}
		}
		compCount++
	}

	// Condensation DAG, deduplicated deterministically.
	k := int(compCount)
	dag := make([][]int32, k)
	for e := 0; e < m; e++ {
		cu, cv := comp[d.edgeSource[e]], comp[d.targets[e]]
		if cu != cv {
			dag[cu] = append(dag[cu], cv)
		}
	}
	for i := range dag {
		if len(dag[i]) < 2 {
			continue
		}
		a := dag[i]
		sort.Slice(a, func(x, y int) bool { return a[x] < a[y] })
		out := a[:1]
		for _, v := range a[1:] {
			if v != out[len(out)-1] {
				out = append(out, v)
			}
		}
		dag[i] = out
	}
	return &reachability{comps: comp, dag: dag}
}

func pairKey(a, b int32) uint64 {
	return uint64(uint32(a))<<32 | uint64(uint32(b))
}

const cacheShardCount = 256

type cacheShard struct {
	mu sync.RWMutex
	m  map[uint64]float64
}

type routeCache struct {
	shards [cacheShardCount]cacheShard
}

func newRouteCache() *routeCache {
	c := &routeCache{}
	for i := range c.shards {
		c.shards[i].m = make(map[uint64]float64, 256)
	}
	return c
}

func (c *routeCache) shard(key uint64) *cacheShard {
	return &c.shards[(key*0x9E3779B97F4A7C15)>>(64-8)]
}

func (c *routeCache) get(key uint64) (float64, bool) {
	sh := c.shard(key)
	sh.mu.RLock()
	v, ok := sh.m[key]
	sh.mu.RUnlock()
	return v, ok
}

func (c *routeCache) put(key uint64, v float64) {
	sh := c.shard(key)
	sh.mu.Lock()
	sh.m[key] = v
	sh.mu.Unlock()
}

// aEntry is an A* open-set entry.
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

// router is a per-worker reusable A* workspace plus shared caches.
type router struct {
	data  *graphData
	cache *routeCache
	reach *reachability

	gen      uint32
	dist     []float64
	stamp    []uint32
	prevNode []int32
	prevEdge []int32
	heap     aHeap

	compGen   uint32
	compStamp []uint32
	compStack []int32
}

func newRouter(d *graphData, cache *routeCache, reach *reachability) *router {
	return &router{
		data:      d,
		cache:     cache,
		reach:     reach,
		dist:      make([]float64, d.n),
		stamp:     make([]uint32, d.n),
		prevNode:  make([]int32, d.n),
		prevEdge:  make([]int32, d.n),
		compStamp: make([]uint32, len(reach.dag)),
		compStack: make([]int32, 0, 1024),
	}
}

func (rt *router) canReach(cs, ct int32) bool {
	if cs == ct {
		return true
	}
	key := pairKey(cs, ct)
	if v, ok := rt.reach.cache.Load(key); ok {
		return v.(bool)
	}
	rt.compGen++
	if rt.compGen == 0 {
		clear(rt.compStamp)
		rt.compGen = 1
	}
	gen := rt.compGen
	rt.compStamp[cs] = gen
	rt.compStack = append(rt.compStack[:0], cs)
	found := false
	for len(rt.compStack) > 0 && !found {
		v := rt.compStack[len(rt.compStack)-1]
		rt.compStack = rt.compStack[:len(rt.compStack)-1]
		for _, w := range rt.reach.dag[v] {
			if w == ct {
				found = true
				break
			}
			if rt.compStamp[w] != gen {
				rt.compStamp[w] = gen
				rt.compStack = append(rt.compStack, w)
			}
		}
	}
	rt.reach.cache.Store(key, found)
	return found
}

// search runs A* with edge length as cost and the conservative planar
// straight-line heuristic. It returns the shortest length and, when needPath
// is set, the edge sequence.
func (rt *router) search(from, to int32, needPath bool) (float64, []int, bool) {
	d := rt.data
	if from == to {
		return 0, nil, true
	}
	rt.gen++
	if rt.gen == 0 {
		clear(rt.stamp)
		rt.gen = 1
	}
	gen := rt.gen
	latT, lonT := d.nodeLat[to], d.nodeLon[to]
	latScale, lonScale := d.heurLatScale, d.heurLonScale
	heur := func(v int32) float64 {
		dy := (d.nodeLat[v] - latT) * latScale
		dx := (d.nodeLon[v] - lonT) * lonScale
		return math.Sqrt(dx*dx + dy*dy)
	}
	rt.stamp[from] = gen
	rt.dist[from] = 0
	rt.heap = rt.heap[:0]
	rt.heap.push(aEntry{node: from, f: heur(from), g: 0})
	found := false
	cost := math.Inf(1)
	for len(rt.heap) > 0 {
		cur := rt.heap.pop()
		u := cur.node
		if rt.stamp[u] != gen || cur.g != rt.dist[u] {
			continue
		}
		if u == to {
			found = true
			cost = cur.g
			break
		}
		start, end := d.offsets[u], d.offsets[u+1]
		for e := start; e < end; e++ {
			v := d.targets[e]
			ng := cur.g + d.edgeLen[e]
			if rt.stamp[v] != gen || ng < rt.dist[v] {
				rt.stamp[v] = gen
				rt.dist[v] = ng
				if needPath {
					rt.prevNode[v] = u
					rt.prevEdge[v] = e
				}
				rt.heap.push(aEntry{node: v, f: ng + heur(v), g: ng})
			}
		}
	}
	if !found {
		return math.Inf(1), nil, false
	}
	if !needPath {
		return cost, nil, true
	}
	nEdges := 0
	cur := to
	for cur != from {
		if rt.stamp[cur] != gen || rt.prevNode[cur] < 0 {
			return math.Inf(1), nil, false
		}
		nEdges++
		if nEdges > d.n {
			return math.Inf(1), nil, false
		}
		cur = rt.prevNode[cur]
	}
	edges := make([]int, nEdges)
	cur = to
	for i := nEdges - 1; i >= 0; i-- {
		edges[i] = int(rt.prevEdge[cur])
		cur = rt.prevNode[cur]
	}
	return cost, edges, true
}

// nodeDistance returns the cached shortest-path length between two graph nodes.
func (rt *router) nodeDistance(from, to int32) float64 {
	if from == to {
		return 0
	}
	key := pairKey(from, to)
	if v, ok := rt.cache.get(key); ok {
		return v
	}
	cs, ct := rt.reach.comps[from], rt.reach.comps[to]
	if cs != ct && !rt.canReach(cs, ct) {
		rt.cache.put(key, math.Inf(1))
		return math.Inf(1)
	}
	cost, _, ok := rt.search(from, to, false)
	if !ok {
		cost = math.Inf(1)
	}
	rt.cache.put(key, cost)
	return cost
}

func (rt *router) path(from, to int32) ([]int, error) {
	if from == to {
		return nil, nil
	}
	_, edges, ok := rt.search(from, to, true)
	if !ok {
		return nil, fmt.Errorf("no route from node %d to %d", from, to)
	}
	return edges, nil
}

// routeDistance is the Newson-Krumm route distance between matched states
// (edge e0, fraction f0) -> (edge e1, fraction f1).
func (rt *router) routeDistance(e0 int, f0 float64, e1 int, f1 float64) float64 {
	d := rt.data
	if e0 == e1 && f1 >= f0 {
		return (f1 - f0) * d.edgeLen[e0]
	}
	mid := rt.nodeDistance(d.targets[e0], d.edgeSource[e1])
	if math.IsInf(mid, 1) || math.IsNaN(mid) {
		return math.Inf(1)
	}
	return (1-f0)*d.edgeLen[e0] + mid + f1*d.edgeLen[e1]
}

// routeEdge is a traversed portion of one graph edge.
type routeEdge struct {
	Edge     int
	FromFrac float64
	ToFrac   float64
	LengthM  float64
}

// buildRoute reconstructs the full traversed edge portions and their summed
// length for one matched state pair.
func (rt *router) buildRoute(e0 int, f0 float64, e1 int, f1 float64) ([]routeEdge, float64, error) {
	d := rt.data
	if e0 == e1 && f1 >= f0 {
		l := (f1 - f0) * d.edgeLen[e0]
		return []routeEdge{{Edge: e0, FromFrac: f0, ToFrac: f1, LengthM: l}}, l, nil
	}
	middle, err := rt.path(d.targets[e0], d.edgeSource[e1])
	if err != nil {
		return nil, 0, err
	}
	out := make([]routeEdge, 0, len(middle)+2)
	suffix := (1 - f0) * d.edgeLen[e0]
	total := suffix
	out = append(out, routeEdge{Edge: e0, FromFrac: f0, ToFrac: 1, LengthM: suffix})
	for _, e := range middle {
		l := d.edgeLen[e]
		total += l
		out = append(out, routeEdge{Edge: e, FromFrac: 0, ToFrac: 1, LengthM: l})
	}
	prefix := f1 * d.edgeLen[e1]
	total += prefix
	out = append(out, routeEdge{Edge: e1, FromFrac: 0, ToFrac: f1, LengthM: prefix})
	return out, total, nil
}
