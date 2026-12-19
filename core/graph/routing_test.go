package graph

import (
	"math"
	"sort"
	"testing"
)

type testEdge struct {
	from, to int
	length   float64
	speed    float64
}

// makeTestGraph builds a CSR-ordered small graph for white-box routing tests.
// Nodes are laid out about 0.11 m apart so straight-line heuristics are
// admissible for the synthetic edge lengths.
func makeTestGraph(numNodes int, edges []testEdge) *Graph {
	es := append([]testEdge(nil), edges...)
	sort.SliceStable(es, func(i, j int) bool { return es[i].from < es[j].from })

	g := &Graph{
		classes:     []string{"road"},
		nodeOSM:     make([]uint64, numNodes),
		nodeLatE7:   make([]int32, numNodes),
		nodeLonE7:   make([]int32, numNodes),
		offsets:     make([]uint32, numNodes+1),
		targets:     make([]uint32, len(es)),
		lengths:     make([]float32, len(es)),
		speeds:      make([]float32, len(es)),
		edgeClass:   make([]uint8, len(es)),
		edgeKey:     make([]uint8, len(es)),
		geomOffsets: make([]uint32, len(es)+1),
	}
	for i := 0; i < numNodes; i++ {
		g.nodeOSM[i] = uint64(i + 1)
		g.nodeLatE7[i] = int32(math.Round((13.0 + float64(i)*0.000001) * 1e7))
		g.nodeLonE7[i] = int32(math.Round(77.6 * 1e7))
	}
	keyCount := make(map[[2]int]uint8)
	ei := 0
	for u := 0; u < numNodes; u++ {
		g.offsets[u] = uint32(ei)
		for ei < len(es) && es[ei].from == u {
			e := es[ei]
			if e.to < 0 || e.to >= numNodes {
				panic("test edge target out of range")
			}
			g.targets[ei] = uint32(e.to)
			g.lengths[ei] = float32(e.length)
			sp := e.speed
			if sp == 0 {
				sp = 36
			}
			g.speeds[ei] = float32(sp)
			pk := [2]int{e.from, e.to}
			g.edgeKey[ei] = keyCount[pk]
			keyCount[pk]++
			ei++
		}
	}
	g.offsets[numNodes] = uint32(len(es))
	if ei != len(es) {
		panic("test edges not all consumed")
	}
	return g
}

func kspTestEdges() []testEdge {
	return []testEdge{
		{0, 1, 1.0, 0}, {0, 1, 2.0, 0}, {0, 2, 3.0, 0},
		{1, 2, 1.0, 0}, {1, 3, 4.0, 0}, {1, 1, 0.01, 0},
		{2, 3, 1.0, 0}, {2, 1, 1.0, 0},
		{3, 4, 2.0, 0}, {3, 0, 1.5, 0},
		{4, 3, 1.0, 0}, {4, 5, 1.0, 0},
		{0, 4, 10.0, 0}, {5, 5, 0.5, 0},
	}
}

func bruteLooplessPaths(g *Graph, source, target int, cost CostFunc) []Path {
	var out []Path
	visited := make([]bool, g.NumNodes())
	var dfs func(u int, nodes, edges []int, c float64)
	dfs = func(u int, nodes, edges []int, c float64) {
		if u == target {
			out = append(out, Path{
				Nodes: append([]int(nil), nodes...),
				Edges: append([]int(nil), edges...),
				Cost:  c,
			})
			return
		}
		visited[u] = true
		start, end := g.OutRange(u)
		for e := start; e < end; e++ {
			v := g.EdgeTarget(e)
			if visited[v] {
				continue
			}
			n2 := append(append([]int(nil), nodes...), v)
			e2 := append(append([]int(nil), edges...), e)
			dfs(v, n2, e2, c+cost(e))
		}
		visited[u] = false
	}
	dfs(source, []int{source}, []int{}, 0)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Cost != out[j].Cost {
			return out[i].Cost < out[j].Cost
		}
		return pathEdgeKey(out[i].Edges) < pathEdgeKey(out[j].Edges)
	})
	return out
}

func checkPathChain(t *testing.T, g *Graph, p Path, source, target int, cost CostFunc) {
	t.Helper()
	if len(p.Nodes) != len(p.Edges)+1 || len(p.Nodes) == 0 {
		t.Fatalf("bad path lengths: %d nodes, %d edges", len(p.Nodes), len(p.Edges))
	}
	if p.Nodes[0] != source || p.Nodes[len(p.Nodes)-1] != target {
		t.Fatalf("path endpoints %d -> %d, want %d -> %d", p.Nodes[0], p.Nodes[len(p.Nodes)-1], source, target)
	}
	var sum float64
	for i, e := range p.Edges {
		s, d := g.EdgeEndpoints(e)
		if s != p.Nodes[i] || d != p.Nodes[i+1] {
			t.Fatalf("edge %d (%d -> %d) does not connect path nodes %d -> %d", e, s, d, p.Nodes[i], p.Nodes[i+1])
		}
		sum += cost(e)
	}
	if math.Abs(sum-p.Cost) > 1e-9*math.Max(1, math.Abs(sum)) {
		t.Fatalf("path cost %v != edge sum %v", p.Cost, sum)
	}
}

func TestDijkstraAStarAllPairs(t *testing.T) {
	g := makeTestGraph(6, kspTestEdges())
	length := CostFunc(g.LengthCost)
	custom := CostFunc(func(e int) float64 { return g.EdgeLength(e) + 10*float64(g.EdgeKey(e)) })

	for src := 0; src < g.NumNodes(); src++ {
		for dst := 0; dst < g.NumNodes(); dst++ {
			d, okD := g.Dijkstra(src, dst, length)
			a, okA := g.AStar(src, dst, length, g.StraightLineHeuristic(dst, 1.0))
			if okD != okA {
				t.Fatalf("%d->%d: Dijkstra found=%v, A* found=%v", src, dst, okD, okA)
			}
			if okD {
				if math.Abs(d.Cost-a.Cost) > 1e-12*math.Max(1, d.Cost) {
					t.Fatalf("%d->%d: Dijkstra %.12f != A* %.12f", src, dst, d.Cost, a.Cost)
				}
				checkPathChain(t, g, d, src, dst, length)
				checkPathChain(t, g, a, src, dst, length)
			}

			dc, okDC := g.Dijkstra(src, dst, custom)
			ac, okAC := g.AStar(src, dst, custom, g.StraightLineHeuristic(dst, 1.0))
			if okDC != okAC {
				t.Fatalf("%d->%d custom: Dijkstra found=%v, A* found=%v", src, dst, okDC, okAC)
			}
			if okDC {
				if math.Abs(dc.Cost-ac.Cost) > 1e-12*math.Max(1, dc.Cost) {
					t.Fatalf("%d->%d custom: Dijkstra %.12f != A* %.12f", src, dst, dc.Cost, ac.Cost)
				}
				checkPathChain(t, g, dc, src, dst, custom)
			}
		}
	}

	// Unreachable from the sink node 5; trivial source == target; invalid indices.
	if _, ok := g.Dijkstra(5, 0, length); ok {
		t.Fatal("Dijkstra found 5->0, want no path")
	}
	if _, ok := g.AStar(5, 0, length, g.StraightLineHeuristic(0, 1.0)); ok {
		t.Fatal("A* found 5->0, want no path")
	}
	triv, ok := g.Dijkstra(3, 3, length)
	if !ok || triv.Cost != 0 || len(triv.Nodes) != 1 || len(triv.Edges) != 0 {
		t.Fatalf("trivial path wrong: %+v found=%v", triv, ok)
	}
	if _, ok := g.Dijkstra(-1, 0, length); ok {
		t.Fatal("invalid source should not be found")
	}
	if _, ok := g.AStar(0, 99, length, nil); ok {
		t.Fatal("invalid target should not be found")
	}
}

func TestKShortestMatchesBruteForce(t *testing.T) {
	g := makeTestGraph(6, kspTestEdges())
	costs := []struct {
		name string
		cost CostFunc
	}{
		{"length", CostFunc(g.LengthCost)},
		{"length+parallel_penalty", func(e int) float64 { return g.EdgeLength(e) + 10*float64(g.EdgeKey(e)) }},
	}
	for _, tc := range costs {
		all := bruteLooplessPaths(g, 0, 5, tc.cost)
		if len(all) < 5 {
			t.Fatalf("%s: brute force found only %d paths", tc.name, len(all))
		}
		for _, k := range []int{1, 3, len(all), len(all) + 5} {
			got := g.KShortestPaths(0, 5, k, tc.cost)
			wantN := k
			if wantN > len(all) {
				wantN = len(all)
			}
			if len(got) != wantN {
				t.Fatalf("%s k=%d: got %d paths, want %d", tc.name, k, len(got), wantN)
			}
			for i, p := range got {
				if math.Abs(p.Cost-all[i].Cost) > 1e-9*math.Max(1, all[i].Cost) {
					t.Fatalf("%s k=%d path %d: cost %.9f, want %.9f", tc.name, k, i, p.Cost, all[i].Cost)
				}
				if i > 0 && p.Cost < got[i-1].Cost-1e-12 {
					t.Fatalf("%s k=%d: costs not non-decreasing at %d", tc.name, k, i)
				}
				checkPathChain(t, g, p, 0, 5, tc.cost)
			}
			if len(got) == len(all) {
				wantKeys := make(map[string]bool)
				for _, p := range all {
					wantKeys[pathEdgeKey(p.Edges)] = true
				}
				for _, p := range got {
					delete(wantKeys, pathEdgeKey(p.Edges))
				}
				if len(wantKeys) != 0 {
					t.Fatalf("%s k=%d: missing %d brute-force paths", tc.name, k, len(wantKeys))
				}
			}
		}
	}

	// Unreachable, k <= 0, invalid nodes, and trivial source == target.
	if got := g.KShortestPaths(5, 0, 3, g.LengthCost); got != nil {
		t.Fatalf("unreachable k-shortest = %v, want nil", got)
	}
	if got := g.KShortestPaths(0, 5, 0, g.LengthCost); got != nil {
		t.Fatalf("k=0 = %v, want nil", got)
	}
	if got := g.KShortestPaths(-1, 5, 3, g.LengthCost); got != nil {
		t.Fatalf("invalid node = %v, want nil", got)
	}
	triv := g.KShortestPaths(4, 4, 3, g.LengthCost)
	if len(triv) != 1 || triv[0].Cost != 0 || len(triv[0].Nodes) != 1 || len(triv[0].Edges) != 0 {
		t.Fatalf("trivial k-shortest = %+v, want one zero-edge path", triv)
	}
}
