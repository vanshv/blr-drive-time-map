// Package query implements the pure-Go drive-time reachability engine used
// natively by the parity/build commands and in the browser through WebAssembly.
//
// It takes an immutable road graph, the all-day travel-time model parameters,
// pre-mapped venues (nearest graph node indices) and 1..5 start points, and
// returns GeoJSON road features, reachable places and metadata.
//
// Semantics mirror the v1 reach query (the old Python script was removed):
//   - each point snaps to its nearest graph node;
//   - each point gets its own Dijkstra reach set within minutes*60 seconds;
//   - a road is included only when both endpoints are in every point's reach
//     set, its length is at least 15/25/45 m for <=20/<=30/>30 minutes, and it
//     is the first qualifying directed edge for its undirected node pair in
//     CSR edge order;
//   - the feature band min is floor(max over points of max(dist[u], dist[v]) / 60);
//   - geometry is simplified like the old server (drop intermediate points
//     within 1e-4 degrees of the last kept point, keep endpoints, round to 4
//     decimals, [lon,lat]);
//   - places are filtered by the snapped node's worst reach time, sorted by
//     (raw worst seconds, lowercase name), and min is
//     max(1, round-half-even(worst/60)).
//
// Deliberate differences from the old Python prototype: travel time is
// class-based (length_m * sec_per_m[class] + junction_s), not per-edge stored
// speed; graph classes are normalized; snapping uses exact Haversine
// NearestNode instead of a Euclidean-degree KD-tree; meta.nodes is the honest
// count of nodes reachable from every point (the old /meet meta put the number
// of input points there); meta.worst_min is added for browser/native parity.
package query

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"blr-drive-time-map/core/graph"
)

// RateTable is the all-day travel-time input to NewEngine/Run. Classes maps
// normalized graph class names to sec_per_m (mean seconds per metre). Classes
// missing from the map fall back to DefaultClass, then to "residential"
// (the core/model.DefaultClass value); if neither exists construction fails.
// JunctionS is the delay in seconds added once per traversed edge.
type RateTable struct {
	Classes      map[string]float64
	DefaultClass string
	JunctionS    float64
}

// Point is a WGS84 start point (degrees).
type Point struct {
	Lat float64
	Lon float64
}

// Venue is a pre-mapped OSM place. Node is a 0-based graph node index.
type Venue struct {
	Name     string  `json:"name"`
	Category string  `json:"category"`
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
	Node     int     `json:"node"`
	Cuisine  string  `json:"cuisine"`
	Area     string  `json:"area"`
}

// FeatureProps are the road feature properties consumed by the map UI.
type FeatureProps struct {
	Min   int    `json:"min"`
	Kmh   int    `json:"kmh"`
	Minor int    `json:"minor"`
	Cls   string `json:"cls"`
}

// Geometry is a GeoJSON LineString in [lon, lat] coordinates.
type Geometry struct {
	Type        string       `json:"type"`
	Coordinates [][2]float64 `json:"coordinates"`
}

// Feature is one reachable, deduped undirected road.
type Feature struct {
	Type       string       `json:"type"`
	Properties FeatureProps `json:"properties"`
	Geometry   Geometry     `json:"geometry"`
}

// Place is one reachable venue in the old /meet wire shape.
type Place struct {
	Name     string  `json:"name"`
	Category string  `json:"category"`
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
	Min      int     `json:"min"`
	Cuisine  string  `json:"cuisine"`
	Area     string  `json:"area"`
}

// Meta is the old /meet metadata plus the honest intersection node count and
// meta.worst_min (maximum retained-feature worst time in minutes, 2 dp).
// Points and snaps use GeoJSON [lon, lat] order. SnapM is the maximum
// per-point great-circle snap distance (graph.NearestNode) rounded to 1 dp.
// Seconds is only present in live query results and is excluded from
// parity.json.
type Meta struct {
	Points   [][2]float64 `json:"points"`
	Snaps    [][2]float64 `json:"snaps"`
	SnapM    float64      `json:"snap_m"`
	Nodes    int          `json:"nodes"`
	Edges    int          `json:"edges"`
	Places   int          `json:"places"`
	Seconds  float64      `json:"seconds"`
	WorstMin float64      `json:"worst_min"`
}

// Result is the query result shape (no GeoJSON FeatureCollection wrapper).
type Result struct {
	Features []Feature `json:"features"`
	Places   []Place   `json:"places"`
	Meta     Meta      `json:"meta"`
}

// Engine holds the immutable graph, pre-mapped venues and resolved per-class
// all-day rates. It is read-only after NewEngine and safe for concurrent
// queries; each Query allocates its own workspaces.
type Engine struct {
	g         *graph.Graph
	venues    []Venue
	rates     []float64 // sec_per_m by graph class index
	kmh       []int     // round(3.6/sec_per_m) by graph class index
	minor     []bool    // by graph class index
	junctionS float64
}

// NewEngine resolves rt for every graph class and validates venues. Graph
// class names missing from rt.Classes use rt.DefaultClass, falling back to
// "residential" (the core/model.DefaultClass value).
func NewEngine(g *graph.Graph, rt RateTable, venues []Venue) (*Engine, error) {
	if g == nil {
		return nil, fmt.Errorf("query: nil graph")
	}
	if g.NumNodes() == 0 {
		return nil, fmt.Errorf("query: graph has no nodes")
	}
	js := rt.JunctionS
	if math.IsNaN(js) || math.IsInf(js, 0) || js < 0 {
		return nil, fmt.Errorf("query: invalid junction_s %v", js)
	}

	const fallbackClass = "residential"
	defRate, ok := rt.Classes[rt.DefaultClass]
	if !ok {
		defRate, ok = rt.Classes[fallbackClass]
		if !ok {
			return nil, fmt.Errorf("query: default class %q (fallback %q) missing from rate table", rt.DefaultClass, fallbackClass)
		}
	}
	if !finitePos(defRate) {
		return nil, fmt.Errorf("query: invalid default class sec_per_m %v", defRate)
	}

	nc := g.NumClasses()
	rates := make([]float64, nc)
	kmh := make([]int, nc)
	minor := make([]bool, nc)
	for i := 0; i < nc; i++ {
		name := g.Class(i)
		rate, found := rt.Classes[name]
		if !found {
			rate = defRate
		}
		if !finitePos(rate) {
			return nil, fmt.Errorf("query: invalid sec_per_m %v for class %q", rate, name)
		}
		rates[i] = rate
		kmh[i] = roundedKmh(rate)
		minor[i] = isMinorClass(name)
	}

	n := g.NumNodes()
	if n <= 0 {
		return nil, fmt.Errorf("query: graph has no nodes")
	}
	vs := make([]Venue, len(venues))
	copy(vs, venues)
	for i := range vs {
		v := &vs[i]
		if !isFinite(v.Lat) || !isFinite(v.Lon) {
			return nil, fmt.Errorf("query: venue %d (%q) has non-finite coordinates", i, v.Name)
		}
		if v.Node < 0 || v.Node >= n {
			return nil, fmt.Errorf("query: venue %d (%q) node %d out of range [0,%d)", i, v.Name, v.Node, n)
		}
	}

	return &Engine{
		g:         g,
		venues:    vs,
		rates:     rates,
		kmh:       kmh,
		minor:     minor,
		junctionS: js,
	}, nil
}

// Run is the convenience entry point: graph + resolved all-day class rates +
// pre-mapped venues + points + minutes -> {features, places, meta}. Callers
// serving many queries (blrQuery, parity) should build an Engine once and call
// Query.
func Run(g *graph.Graph, rt RateTable, venues []Venue, points []Point, minutes int) (Result, error) {
	e, err := NewEngine(g, rt, venues)
	if err != nil {
		return Result{}, err
	}
	return e.Query(points, minutes)
}

// Query computes the roads and places reachable from every point within
// minutes. Points are validated with the same Bengaluru bounding box and
// 1..5 / 1..120 limits as the old /meet endpoint.
func (e *Engine) Query(points []Point, minutes int) (Result, error) {
	if minutes < 1 || minutes > 120 {
		return Result{}, fmt.Errorf("query: minutes must be between 1 and 120, got %d", minutes)
	}
	if len(points) < 1 || len(points) > 5 {
		return Result{}, fmt.Errorf("query: expected 1 to 5 points, got %d", len(points))
	}
	for i, p := range points {
		if !isFinite(p.Lat) || !isFinite(p.Lon) {
			return Result{}, fmt.Errorf("query: point %d has non-finite coordinates", i)
		}
		if !(p.Lat > 12.5 && p.Lat < 13.4 && p.Lon > 77.2 && p.Lon < 78.0) {
			return Result{}, fmt.Errorf("query: point %d (%v,%v) is outside Bengaluru", i, p.Lat, p.Lon)
		}
	}

	t0 := time.Now()
	n := e.g.NumNodes()
	cutoff := float64(minutes) * 60

	meta := Meta{
		Points: make([][2]float64, len(points)),
		Snaps:  make([][2]float64, len(points)),
	}
	snapNodes := make([]int, len(points))
	for i, p := range points {
		node, distM := e.g.NearestNode(p.Lat, p.Lon)
		lat, lon := e.g.NodeLatLon(node)
		snapNodes[i] = node
		meta.Points[i] = [2]float64{p.Lon, p.Lat}
		meta.Snaps[i] = [2]float64{lon, lat}
		if sm := round1(distM); sm > meta.SnapM {
			meta.SnapM = sm
		}
	}

	// Per-point Dijkstra reach sets; worst[v] is the maximum travel time to v
	// across all points, and inAll[v] reports membership in every reach set.
	worst := make([]float64, n)
	inAll := make([]bool, n)
	dist := make([]float64, n)
	h := make(nodeHeap, 0, 1024)
	for pi, src := range snapNodes {
		e.dijkstra(src, cutoff, dist, &h)
		if pi == 0 {
			for v := 0; v < n; v++ {
				if dist[v] <= cutoff {
					inAll[v] = true
					worst[v] = dist[v]
				}
			}
			continue
		}
		for v := 0; v < n; v++ {
			if !inAll[v] {
				continue
			}
			if dist[v] <= cutoff {
				if dist[v] > worst[v] {
					worst[v] = dist[v]
				}
			} else {
				inAll[v] = false
			}
		}
	}

	nodeCount := 0
	for v := 0; v < n; v++ {
		if inAll[v] {
			nodeCount++
		}
	}
	meta.Nodes = nodeCount

	minLen := float64(minEdgeLength(minutes))
	features := make([]Feature, 0, 4096)
	seen := make(map[uint64]struct{}, 4096)
	maxWorst := 0.0
	var geomScratch []graph.Point

	for u := 0; u < n; u++ {
		if !inAll[u] {
			continue
		}
		start, end := e.g.OutRange(u)
		for eid := start; eid < end; eid++ {
			v := e.g.EdgeTarget(eid)
			if !inAll[v] {
				continue
			}
			// Mirror the v1 reach query: length check happens before the
			// undirected seen check, so a skipped short parallel edge does
			// not hide a longer one.
			if e.g.EdgeLength(eid) < minLen {
				continue
			}
			key := pairKey(u, v)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}

			w := worst[u]
			if worst[v] > w {
				w = worst[v]
			}
			if w > maxWorst {
				maxWorst = w
			}

			ci := e.g.EdgeClassIndex(eid)
			geomScratch = e.g.AppendEdgeGeometry(geomScratch[:0], eid)
			coords := simplifyGeometry(geomScratch)

			features = append(features, Feature{
				Type: "Feature",
				Properties: FeatureProps{
					Min:   int(w / 60),
					Kmh:   e.kmh[ci],
					Minor: boolToInt(e.minor[ci]),
					Cls:   e.g.EdgeClass(eid),
				},
				Geometry: Geometry{
					Type:        "LineString",
					Coordinates: coords,
				},
			})
		}
	}

	type placeRow struct {
		worst     float64
		idx       int
		nameLower string
	}
	rows := make([]placeRow, 0, len(e.venues))
	for i := range e.venues {
		v := &e.venues[i]
		if !inAll[v.Node] {
			continue
		}
		rows = append(rows, placeRow{
			worst:     worst[v.Node],
			idx:       i,
			nameLower: strings.ToLower(v.Name),
		})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].worst != rows[j].worst {
			return rows[i].worst < rows[j].worst
		}
		return rows[i].nameLower < rows[j].nameLower
	})
	places := make([]Place, len(rows))
	for i, r := range rows {
		v := e.venues[r.idx]
		places[i] = Place{
			Name:     v.Name,
			Category: v.Category,
			Lat:      v.Lat,
			Lon:      v.Lon,
			Min:      placeMin(r.worst),
			Cuisine:  v.Cuisine,
			Area:     v.Area,
		}
	}

	meta.Edges = len(features)
	meta.Places = len(places)
	meta.WorstMin = round2(maxWorst / 60)
	meta.Seconds = round2(time.Since(t0).Seconds())

	return Result{
		Features: features,
		Places:   places,
		Meta:     meta,
	}, nil
}

// dijkstra fills dist with shortest travel times from src to nodes within
// cutoff seconds (unreached nodes are +Inf) and reuses the caller's heap.
func (e *Engine) dijkstra(src int, cutoff float64, dist []float64, h *nodeHeap) {
	inf := math.Inf(1)
	for i := range dist {
		dist[i] = inf
	}
	dist[src] = 0
	*h = (*h)[:0]
	heapPush(h, heapItem{node: src, dist: 0})

	g := e.g
	for len(*h) > 0 {
		it := heapPop(h)
		if it.dist > dist[it.node] {
			continue
		}
		u := it.node
		start, end := g.OutRange(u)
		for eid := start; eid < end; eid++ {
			v := g.EdgeTarget(eid)
			nd := it.dist + g.EdgeLength(eid)*e.rates[g.EdgeClassIndex(eid)] + e.junctionS
			if nd <= cutoff && nd < dist[v] {
				dist[v] = nd
				heapPush(h, heapItem{node: v, dist: nd})
			}
		}
	}
}

type heapItem struct {
	node int
	dist float64
}

type nodeHeap []heapItem

func heapLess(a, b heapItem) bool {
	if a.dist != b.dist {
		return a.dist < b.dist
	}
	return a.node < b.node
}

func heapPush(h *nodeHeap, it heapItem) {
	*h = append(*h, it)
	i := len(*h) - 1
	for i > 0 {
		p := (i - 1) / 2
		if !heapLess((*h)[i], (*h)[p]) {
			break
		}
		(*h)[i], (*h)[p] = (*h)[p], (*h)[i]
		i = p
	}
}

func heapPop(h *nodeHeap) heapItem {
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
			m := l
			if r := l + 1; r < len(old) && heapLess(old[r], old[l]) {
				m = r
			}
			if !heapLess(old[m], old[i]) {
				break
			}
			old[i], old[m] = old[m], old[i]
			i = m
		}
	}
	*h = old
	return top
}

const simplifyToleranceDeg = 1e-4

// simplifyGeometry mirrors the v1 server's simplify: keep the first point,
// keep an interior point only when its lon or lat differs from the last kept
// (raw) point by more than 1e-4 degrees, always keep the last point, then
// round coordinates to 4 decimals. Output coordinates are [lon, lat].
func simplifyGeometry(pts []graph.Point) [][2]float64 {
	n := len(pts)
	out := make([][2]float64, 0, n)
	if n == 0 {
		return out
	}
	if n < 3 {
		for _, p := range pts {
			out = append(out, [2]float64{round4(p.Lon), round4(p.Lat)})
		}
		return out
	}
	out = append(out, [2]float64{round4(pts[0].Lon), round4(pts[0].Lat)})
	lastLon, lastLat := pts[0].Lon, pts[0].Lat
	for i := 1; i < n-1; i++ {
		lon, lat := pts[i].Lon, pts[i].Lat
		if math.Abs(lon-lastLon) > simplifyToleranceDeg || math.Abs(lat-lastLat) > simplifyToleranceDeg {
			out = append(out, [2]float64{round4(lon), round4(lat)})
			lastLon, lastLat = lon, lat
		}
	}
	last := pts[n-1]
	out = append(out, [2]float64{round4(last.Lon), round4(last.Lat)})
	return out
}

// minEdgeLength mirrors the v1 reach rule: 15 m for <=20 min, 25 m for <=30 min, else
// 45 m.
func minEdgeLength(minutes int) int {
	switch {
	case minutes <= 20:
		return 15
	case minutes <= 30:
		return 25
	default:
		return 45
	}
}

// placeMin mirrors Python int(round(worst/60)) with round-half-even, clamped
// to at least 1 minute.
func placeMin(worstSeconds float64) int {
	r := int(math.RoundToEven(worstSeconds / 60))
	if r < 1 {
		return 1
	}
	return r
}

func isMinorClass(name string) bool {
	switch name {
	case "residential", "living_street", "service", "unclassified":
		return true
	default:
		return false
	}
}

func roundedKmh(rate float64) int {
	v := 3.6 / rate
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return math.MaxInt32
	}
	r := math.Round(v)
	if r > math.MaxInt32 {
		return math.MaxInt32
	}
	if r < 0 {
		return 0
	}
	return int(r)
}

func pairKey(a, b int) uint64 {
	if a > b {
		a, b = b, a
	}
	return uint64(uint32(a))<<32 | uint64(uint32(b))
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func finitePos(v float64) bool {
	return v > 0 && !math.IsNaN(v) && !math.IsInf(v, 0)
}

func round1(v float64) float64 {
	r := math.Round(v*10) / 10
	if r == 0 {
		return 0
	}
	return r
}

func round2(v float64) float64 {
	r := math.Round(v*100) / 100
	if r == 0 {
		return 0
	}
	return r
}

func round4(v float64) float64 {
	r := math.Round(v*1e4) / 1e4
	if r == 0 {
		return 0
	}
	return r
}
