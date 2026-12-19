package model

import (
	"math"
)

const maxLandmarks = 16

// LandmarkTable holds exact forward shortest-path distances from a small set
// of landmark nodes under one additive cost table. It powers an admissible,
// consistent ALT heuristic d(v,t) >= d(L,t) - d(L,v) that makes the private
// A* searches dramatically tighter than the planar lower bound while
// preserving exact shortest-path and k-shortest semantics.
type LandmarkTable struct {
	Cost  *CostTable
	Dists [][]float64 // len(landmarks) x NumNodes
}

func fullDijkstra(c *GraphCache, cost *CostTable, source int32) []float64 {
	inf := math.Inf(1)
	dist := make([]float64, c.N)
	for i := range dist {
		dist[i] = inf
	}
	heap := make(aHeap, 0, 1024)
	dist[source] = 0
	heap.push(aEntry{node: source, f: 0, g: 0})
	for len(heap) > 0 {
		cur := heap.pop()
		u := cur.node
		if cur.g != dist[u] {
			continue
		}
		start, end := c.Offsets[u], c.Offsets[u+1]
		for e := start; e < end; e++ {
			v := c.Targets[e]
			ng := cur.g + cost.EdgeCost[e]
			if ng < dist[v] {
				dist[v] = ng
				heap.push(aEntry{node: v, f: ng, g: ng})
			}
		}
	}
	return dist
}

// BuildLandmarks selects up to num landmark nodes by deterministic
// farthest-point sampling (starting at node 0) and computes their forward
// shortest-path distances under cost. Returns nil for num <= 0 or an empty
// graph. The cost table is not mutated.
func BuildLandmarks(c *GraphCache, cost *CostTable, num int) *LandmarkTable {
	if c == nil || cost == nil || num <= 0 || c.N == 0 {
		return nil
	}
	if num > maxLandmarks {
		num = maxLandmarks
	}
	lt := &LandmarkTable{Cost: cost}
	minDist := make([]float64, c.N)
	for i := range minDist {
		minDist[i] = math.Inf(1)
	}
	picked := make([]bool, c.N)
	cur := int32(0)
	for len(lt.Dists) < num {
		row := fullDijkstra(c, cost, cur)
		lt.Dists = append(lt.Dists, row)
		picked[cur] = true
		bestNode := int32(-1)
		bestVal := -1.0
		for v := 0; v < c.N; v++ {
			if picked[v] {
				continue
			}
			d := row[v]
			if !math.IsInf(d, 0) && d < minDist[v] {
				minDist[v] = d
			}
			if math.IsInf(minDist[v], 0) || math.IsNaN(minDist[v]) {
				continue
			}
			if minDist[v] > bestVal {
				bestVal = minDist[v]
				bestNode = int32(v)
			}
		}
		if bestNode < 0 {
			break
		}
		cur = bestNode
	}
	return lt
}

// SetLandmarks attaches an ALT landmark table to the workspace. It is used
// only when the table's cost pointer matches the cost passed to a search, so
// a stale table can never produce invalid bounds.
func (ws *Workspace) SetLandmarks(lt *LandmarkTable) { ws.landmarks = lt }
