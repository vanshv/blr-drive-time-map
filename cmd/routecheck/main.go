// Command routecheck validates the compact graph loader and routing core:
// 100 seeded random node-pair routes, the fixed MG Road -> Whitefield case,
// Dijkstra/A* agreement, k-shortest smoke test, and a known unreachable pair.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"math/rand"
	"os"
	"strings"
	"time"

	"blr-drive-time-map/core/graph"
)

const (
	randomRoutes = 100
	randomSeed   = int64(42)
	mgLat        = 12.9757
	mgLon        = 77.6065
	wfLat        = 12.9698
	wfLon        = 77.7500
	mgMinKM      = 14.0
	mgMaxKM      = 20.0
	knownSrcOSM  = int64(249088109)   // dead-end node with out-degree 0
	knownDstOSM  = int64(11464483505) // nearest node to MG Road
	kspK         = 3
)

type routeRecord struct {
	Index                 int     `json:"index"`
	SourceNode            int     `json:"source_node"`
	SourceOSMID           int64   `json:"source_osm_id"`
	TargetNode            int     `json:"target_node"`
	TargetOSMID           int64   `json:"target_osm_id"`
	Found                 bool    `json:"found"`
	Hops                  int     `json:"hops"`
	RouteLengthM          float64 `json:"route_length_m"`
	SumEdgeLengthsM       float64 `json:"sum_edge_lengths_m"`
	LengthRelError        float64 `json:"length_rel_error"`
	StartMatches          bool    `json:"start_matches"`
	EndMatches            bool    `json:"end_matches"`
	EdgeChainOK           bool    `json:"edge_chain_ok"`
	LengthWithinTolerance bool    `json:"length_within_tolerance"`
	PathNodes             []int   `json:"path_nodes"`
	PathEdges             []int   `json:"path_edges"`
}

type unreachableDraw struct {
	Draw        int   `json:"draw"`
	SourceNode  int   `json:"source_node"`
	SourceOSMID int64 `json:"source_osm_id"`
	TargetNode  int   `json:"target_node"`
	TargetOSMID int64 `json:"target_osm_id"`
}

type mgRecord struct {
	SourceLat              float64 `json:"source_lat"`
	SourceLon              float64 `json:"source_lon"`
	SourceNode             int     `json:"source_node"`
	SourceOSMID            int64   `json:"source_osm_id"`
	SourceSnapM            float64 `json:"source_snap_m"`
	TargetLat              float64 `json:"target_lat"`
	TargetLon              float64 `json:"target_lon"`
	TargetNode             int     `json:"target_node"`
	TargetOSMID            int64   `json:"target_osm_id"`
	TargetSnapM            float64 `json:"target_snap_m"`
	DijkstraLengthM        float64 `json:"dijkstra_length_m"`
	AStarLengthM           float64 `json:"astar_length_m"`
	AStarAbsDiffM          float64 `json:"astar_abs_diff_m"`
	DijkstraAStarAgree     bool    `json:"dijkstra_astar_agree"`
	LengthKM               float64 `json:"length_km"`
	LengthIn14To20KM       bool    `json:"length_in_14_20_km"`
	TravelTime10MPS        float64 `json:"travel_time_s_at_10_mps"`
	TravelTimeRouteFound   bool    `json:"travel_time_route_found"`
	TravelTimePositive     bool    `json:"travel_time_positive"`
	TravelTimeRouteLengthM float64 `json:"travel_time_route_length_m"`
	TravelTimeCostMatches  bool    `json:"travel_time_cost_matches"`
	Hops                   int     `json:"hops"`
	SumEdgeLengthsM        float64 `json:"sum_edge_lengths_m"`
	LengthRelError         float64 `json:"length_rel_error"`
	StartMatches           bool    `json:"start_matches"`
	EndMatches             bool    `json:"end_matches"`
	EdgeChainOK            bool    `json:"edge_chain_ok"`
	PathNodes              []int   `json:"path_nodes"`
	PathEdges              []int   `json:"path_edges"`
}

type kspRecord struct {
	K                   int       `json:"k"`
	Found               int       `json:"found"`
	CostsM              []float64 `json:"costs_m"`
	Hops                []int     `json:"hops"`
	NonDecreasing       bool      `json:"non_decreasing"`
	FirstEqualsDijkstra bool      `json:"first_equals_dijkstra"`
	AllPathsValid       bool      `json:"all_paths_valid"`
}

type knownUnreachableRecord struct {
	SourceNode        int   `json:"source_node"`
	SourceOSMID       int64 `json:"source_osm_id"`
	SourceOutDegree   int   `json:"source_out_degree"`
	TargetNode        int   `json:"target_node"`
	TargetOSMID       int64 `json:"target_osm_id"`
	DijkstraFound     bool  `json:"dijkstra_found"`
	AStarFound        bool  `json:"astar_found"`
	KShortestReturned int   `json:"kshortest_paths_returned"`
	CleanNoPath       bool  `json:"clean_no_path"`
}

type routecheckReport struct {
	GraphPath            string                 `json:"graph"`
	Nodes                int                    `json:"nodes"`
	Edges                int                    `json:"edges"`
	Seed                 int64                  `json:"seed"`
	RequestedRoutes      int                    `json:"requested_routes"`
	RoutesFound          int                    `json:"routes_found"`
	DrawAttempts         int                    `json:"draw_attempts"`
	UnreachableDraws     []unreachableDraw      `json:"unreachable_draws"`
	RandomRoutesAllValid bool                   `json:"random_routes_all_valid"`
	Routes               []routeRecord          `json:"routes"`
	MGRoadWhitefield     mgRecord               `json:"mg_road_whitefield"`
	KShortestSmoke       kspRecord              `json:"k_shortest_smoke"`
	KnownUnreachable     knownUnreachableRecord `json:"known_unreachable"`
	Failures             []string               `json:"failures"`
	Pass                 bool                   `json:"pass"`
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "routecheck: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	graphPath := flag.String("graph", "data/graph.bin", "compact graph binary")
	outPath := flag.String("out", "data/routecheck.json", "output JSON report")
	flag.Parse()

	t0 := time.Now()
	g, err := graph.Load(*graphPath)
	if err != nil {
		return err
	}
	n := g.NumNodes()
	m := g.NumEdges()
	fmt.Printf("loaded %s: %d nodes, %d edges, %d classes\n", *graphPath, n, m, g.NumClasses())

	var failures []string
	fail := func(format string, args ...any) {
		failures = append(failures, fmt.Sprintf(format, args...))
	}

	lengthCost := graph.CostFunc(g.LengthCost)

	// ---- 100 seeded random routes (uniform over all nodes, redraw unreachable) ----
	rng := rand.New(rand.NewSource(randomSeed))
	routes := make([]routeRecord, 0, randomRoutes)
	unreachable := make([]unreachableDraw, 0)
	draws := 0
	const maxDraws = 1000000
	randomValid := true
	for len(routes) < randomRoutes {
		if draws >= maxDraws {
			randomValid = false
			fail("gave up after %d draws with only %d reachable routes", draws, len(routes))
			break
		}
		draws++
		src := rng.Intn(n)
		dst := rng.Intn(n)
		p, ok := g.Dijkstra(src, dst, lengthCost)
		if !ok {
			unreachable = append(unreachable, unreachableDraw{
				Draw:        draws,
				SourceNode:  src,
				SourceOSMID: g.NodeOSMID(src),
				TargetNode:  dst,
				TargetOSMID: g.NodeOSMID(dst),
			})
			continue
		}
		rec := routeRecord{
			Index:        len(routes),
			SourceNode:   src,
			SourceOSMID:  g.NodeOSMID(src),
			TargetNode:   dst,
			TargetOSMID:  g.NodeOSMID(dst),
			Found:        true,
			Hops:         len(p.Edges),
			RouteLengthM: p.Cost,
			PathNodes:    p.Nodes,
			PathEdges:    p.Edges,
		}
		if rec.PathNodes == nil {
			rec.PathNodes = []int{}
		}
		if rec.PathEdges == nil {
			rec.PathEdges = []int{}
		}
		sum, startOK, endOK, chainOK := validatePath(g, p, src, dst, lengthCost)
		rec.SumEdgeLengthsM = sum
		rec.LengthRelError = relError(sum, p.Cost)
		rec.StartMatches = startOK
		rec.EndMatches = endOK
		rec.EdgeChainOK = chainOK
		rec.LengthWithinTolerance = rec.LengthRelError <= 0.001
		if !startOK || !endOK || !chainOK || !rec.LengthWithinTolerance {
			randomValid = false
			fail("random route %d failed validation: start=%v end=%v chain=%v relErr=%g", rec.Index, startOK, endOK, chainOK, rec.LengthRelError)
		}
		routes = append(routes, rec)
	}
	randomFound := len(routes)
	randomAllValid := randomValid && randomFound == randomRoutes
	if randomFound == randomRoutes {
		fmt.Printf("unreachable draws while sampling: %d (in %d draw attempts)\n", len(unreachable), draws)
	}
	fmt.Printf("%d/%d routes found\n", randomFound, randomRoutes)

	// ---- Fixed MG Road -> Whitefield case ----
	mgSrc, mgSnap := g.NearestNode(mgLat, mgLon)
	wfDst, wfSnap := g.NearestNode(wfLat, wfLon)
	mgRec := mgRecord{
		SourceLat: mgLat, SourceLon: mgLon,
		SourceNode: mgSrc, SourceOSMID: g.NodeOSMID(mgSrc), SourceSnapM: mgSnap,
		TargetLat: wfLat, TargetLon: wfLon,
		TargetNode: wfDst, TargetOSMID: g.NodeOSMID(wfDst), TargetSnapM: wfSnap,
	}
	fmt.Printf("MG Road -> Whitefield: source node %d (OSM %d, snap %.2f m), target node %d (OSM %d, snap %.2f m)\n",
		mgSrc, mgRec.SourceOSMID, mgSnap, wfDst, mgRec.TargetOSMID, wfSnap)

	mgPath, mgOK := g.Dijkstra(mgSrc, wfDst, lengthCost)
	astarPath, astarOK := g.AStar(mgSrc, wfDst, lengthCost, g.StraightLineHeuristic(wfDst, 1.0))
	if mgOK {
		mgRec.DijkstraLengthM = mgPath.Cost
		mgRec.Hops = len(mgPath.Edges)
		mgRec.PathNodes = mgPath.Nodes
		mgRec.PathEdges = mgPath.Edges
		sum, startOK, endOK, chainOK := validatePath(g, mgPath, mgSrc, wfDst, lengthCost)
		mgRec.SumEdgeLengthsM = sum
		mgRec.LengthRelError = relError(sum, mgPath.Cost)
		mgRec.StartMatches = startOK
		mgRec.EndMatches = endOK
		mgRec.EdgeChainOK = chainOK
		mgRec.LengthKM = mgPath.Cost / 1000.0
		mgRec.LengthIn14To20KM = mgRec.LengthKM >= mgMinKM && mgRec.LengthKM <= mgMaxKM
		if !startOK || !endOK || !chainOK || mgRec.LengthRelError > 0.001 {
			fail("MG->Whitefield length path validation failed")
		}
		if !mgRec.LengthIn14To20KM {
			fail("MG->Whitefield length %.3f km outside %.0f-%.0f km", mgRec.LengthKM, mgMinKM, mgMaxKM)
		}
	} else {
		fail("MG->Whitefield: Dijkstra found no path")
		mgRec.PathNodes = []int{}
		mgRec.PathEdges = []int{}
	}
	if astarOK {
		mgRec.AStarLengthM = astarPath.Cost
	} else {
		fail("MG->Whitefield: A* found no path")
	}
	if mgOK && astarOK {
		mgRec.AStarAbsDiffM = math.Abs(mgRec.DijkstraLengthM - mgRec.AStarLengthM)
		tol := 1e-6 * math.Max(1, mgRec.DijkstraLengthM)
		mgRec.DijkstraAStarAgree = mgRec.AStarAbsDiffM <= tol
		if !mgRec.DijkstraAStarAgree {
			fail("Dijkstra/A* disagree: %.9f vs %.9f m", mgRec.DijkstraLengthM, mgRec.AStarLengthM)
		}
	}

	// Travel-time check using a simple positive cost: length / 10 m/s.
	time10Cost := graph.CostFunc(func(edgeID int) float64 { return g.EdgeLength(edgeID) / 10.0 })
	timePath, timeOK := g.Dijkstra(mgSrc, wfDst, time10Cost)
	mgRec.TravelTimeRouteFound = timeOK
	if timeOK {
		mgRec.TravelTime10MPS = timePath.Cost
		mgRec.TravelTimePositive = timePath.Cost > 0
		mgRec.TravelTimeRouteLengthM = sumEdgeLengths(g, timePath, lengthCost)
		if mgOK {
			expect := mgRec.DijkstraLengthM / 10.0
			tol := 1e-6 * math.Max(1, expect)
			mgRec.TravelTimeCostMatches = math.Abs(timePath.Cost-expect) <= tol
			if !mgRec.TravelTimeCostMatches {
				fail("length/10 travel time %.9f does not equal length/10 %.9f", timePath.Cost, expect)
			}
		}
		if !mgRec.TravelTimePositive {
			fail("MG->Whitefield travel time is not positive")
		}
	} else {
		fail("MG->Whitefield: travel-time Dijkstra found no path")
	}

	fmt.Printf("  length: %.3f m (Dijkstra) vs %.3f m (A*), abs diff %.9f m, agree=%v, %.3f km, in 14-20 km=%v\n",
		mgRec.DijkstraLengthM, mgRec.AStarLengthM, mgRec.AStarAbsDiffM, mgRec.DijkstraAStarAgree, mgRec.LengthKM, mgRec.LengthIn14To20KM)
	fmt.Printf("  travel time @ 10 m/s: %.3f s (positive=%v)\n", mgRec.TravelTime10MPS, mgRec.TravelTimePositive)

	// ---- k-shortest smoke test on MG Road -> Whitefield ----
	ksp := g.KShortestPaths(mgSrc, wfDst, kspK, lengthCost)
	kspRec := kspRecord{K: kspK, Found: len(ksp), CostsM: make([]float64, 0, len(ksp)), Hops: make([]int, 0, len(ksp))}
	kspValid := true
	kspNonDecreasing := true
	for i, p := range ksp {
		kspRec.CostsM = append(kspRec.CostsM, p.Cost)
		kspRec.Hops = append(kspRec.Hops, len(p.Edges))
		sum, startOK, endOK, chainOK := validatePath(g, p, mgSrc, wfDst, lengthCost)
		if !startOK || !endOK || !chainOK || relError(sum, p.Cost) > 1e-9 {
			kspValid = false
			fail("k-shortest path %d failed validation (start=%v end=%v chain=%v sum=%.6f cost=%.6f)", i, startOK, endOK, chainOK, sum, p.Cost)
		}
		if i > 0 && p.Cost < ksp[i-1].Cost-1e-9 {
			kspNonDecreasing = false
			fail("k-shortest costs decrease at path %d: %.6f < %.6f", i, p.Cost, ksp[i-1].Cost)
		}
	}
	kspRec.AllPathsValid = kspValid
	kspRec.NonDecreasing = kspNonDecreasing
	if len(ksp) == kspK {
		if mgOK {
			tol := 1e-6 * math.Max(1, mgRec.DijkstraLengthM)
			kspRec.FirstEqualsDijkstra = math.Abs(ksp[0].Cost-mgRec.DijkstraLengthM) <= tol
		}
	} else {
		fail("k-shortest returned %d paths, want %d", len(ksp), kspK)
	}
	if !kspRec.FirstEqualsDijkstra {
		fail("k-shortest first path does not equal Dijkstra shortest length")
	}
	fmt.Printf("k-shortest (k=%d): found %d, costs=%v m, hops=%v, nondecreasing=%v, first==dijkstra=%v\n",
		kspRec.K, kspRec.Found, kspRec.CostsM, kspRec.Hops, kspRec.NonDecreasing, kspRec.FirstEqualsDijkstra)

	// ---- Known unreachable pair: clean no-path, not counted in the 100 ----
	knownRec := knownUnreachableRecord{SourceOSMID: knownSrcOSM, TargetOSMID: knownDstOSM}
	src, okSrc := g.FindNodeByOSMID(knownSrcOSM)
	dst, okDst := g.FindNodeByOSMID(knownDstOSM)
	if !okSrc || !okDst {
		fail("known unreachable nodes missing from graph (source found=%v, target found=%v)", okSrc, okDst)
	} else {
		knownRec.SourceNode = src
		knownRec.TargetNode = dst
		start, end := g.OutRange(src)
		knownRec.SourceOutDegree = end - start
		_, dOK := g.Dijkstra(src, dst, lengthCost)
		_, aOK := g.AStar(src, dst, lengthCost, g.StraightLineHeuristic(dst, 1.0))
		kPaths := g.KShortestPaths(src, dst, kspK, lengthCost)
		knownRec.DijkstraFound = dOK
		knownRec.AStarFound = aOK
		knownRec.KShortestReturned = len(kPaths)
		knownRec.CleanNoPath = !dOK && !aOK && len(kPaths) == 0
		if !knownRec.CleanNoPath {
			fail("known unreachable pair unexpectedly found a path (dijkstra=%v astar=%v ksp=%d)", dOK, aOK, len(kPaths))
		}
	}
	fmt.Printf("known unreachable pair: OSM %d -> OSM %d: dijkstra_found=%v astar_found=%v kshortest=%d clean_no_path=%v\n",
		knownRec.SourceOSMID, knownRec.TargetOSMID, knownRec.DijkstraFound, knownRec.AStarFound, knownRec.KShortestReturned, knownRec.CleanNoPath)

	rep := routecheckReport{
		GraphPath:            *graphPath,
		Nodes:                n,
		Edges:                m,
		Seed:                 randomSeed,
		RequestedRoutes:      randomRoutes,
		RoutesFound:          randomFound,
		DrawAttempts:         draws,
		UnreachableDraws:     unreachable,
		RandomRoutesAllValid: randomAllValid,
		Routes:               routes,
		MGRoadWhitefield:     mgRec,
		KShortestSmoke:       kspRec,
		KnownUnreachable:     knownRec,
		Failures:             failures,
		Pass:                 len(failures) == 0 && randomFound == randomRoutes && randomAllValid,
	}
	if rep.Failures == nil {
		rep.Failures = []string{}
	}
	if err := writeJSON(*outPath, &rep); err != nil {
		return fmt.Errorf("write %s: %w", *outPath, err)
	}
	elapsed := time.Since(t0).Round(time.Millisecond)
	if !rep.Pass {
		return fmt.Errorf("FAIL: %d check(s) failed: %s (wrote %s, %s)", len(failures), strings.Join(failures, "; "), *outPath, elapsed)
	}
	fmt.Printf("wrote %s\n", *outPath)
	fmt.Printf("elapsed: %s\n", elapsed)
	fmt.Println("PASS")
	return nil
}

// validatePath checks endpoint agreement and that every edge connects the
// corresponding consecutive nodes. It returns the sum of cost(edge) over the
// path.
func validatePath(g *graph.Graph, p graph.Path, source, target int, cost graph.CostFunc) (sum float64, startOK, endOK, chainOK bool) {
	if len(p.Nodes) == 0 {
		return 0, false, false, false
	}
	startOK = p.Nodes[0] == source
	endOK = p.Nodes[len(p.Nodes)-1] == target
	if len(p.Nodes) != len(p.Edges)+1 {
		return 0, startOK, endOK, false
	}
	chainOK = true
	for i, e := range p.Edges {
		if e < 0 || e >= g.NumEdges() {
			chainOK = false
			break
		}
		s, t := g.EdgeEndpoints(e)
		if s != p.Nodes[i] || t != p.Nodes[i+1] {
			chainOK = false
			break
		}
		sum += cost(e)
	}
	return sum, startOK, endOK, chainOK
}

func sumEdgeLengths(g *graph.Graph, p graph.Path, cost graph.CostFunc) float64 {
	var sum float64
	for _, e := range p.Edges {
		sum += cost(e)
	}
	return sum
}

func relError(actual, reported float64) float64 {
	if reported == 0 {
		if actual == 0 {
			return 0
		}
		return math.Inf(1)
	}
	return math.Abs(actual-reported) / math.Abs(reported)
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o644)
}
