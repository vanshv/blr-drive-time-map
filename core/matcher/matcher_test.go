package matcher

import (
	"math"
	"math/rand"
	"os"
	"testing"

	"blr-drive-time-map/core/graph"
)

func TestPercentile(t *testing.T) {
	vals := []float64{4, 1, 3, 2}
	if got := percentile(vals, 0.5); math.Abs(got-2.5) > 1e-12 {
		t.Fatalf("median = %v, want 2.5", got)
	}
	if got := percentile(nil, 0.5); got != 0 {
		t.Fatalf("empty median = %v, want 0", got)
	}
	if got := percentile([]float64{7}, 0.9); got != 7 {
		t.Fatalf("single p90 = %v, want 7", got)
	}
}

// TestRouterMatchesDijkstra checks the workspace-reusing A* and SCC
// reachability precheck against core/graph Dijkstra on the local snapshot
// graph. Skipped when data/graph.bin is absent (it is gitignored).
func TestRouterMatchesDijkstra(t *testing.T) {
	const graphPath = "../../data/graph.bin"
	if _, err := os.Stat(graphPath); err != nil {
		t.Skip("data/graph.bin not present")
	}
	g, err := graph.Load(graphPath)
	if err != nil {
		t.Fatal(err)
	}
	data, err := buildGraphData(g)
	if err != nil {
		t.Fatal(err)
	}
	reach := buildReachability(data)
	rt := newRouter(data, newRouteCache(), reach)
	rng := rand.New(rand.NewSource(42))
	checked := 0
	for tries := 0; tries < 200 && checked < 20; tries++ {
		from := rng.Intn(g.NumNodes())
		to := rng.Intn(g.NumNodes())
		wantPath, ok := g.Dijkstra(from, to, g.LengthCost)
		got := rt.nodeDistance(int32(from), int32(to))
		if !ok {
			if !math.IsInf(got, 1) {
				t.Fatalf("pair %d->%d: Dijkstra unreachable but router gave %v", from, to, got)
			}
			continue
		}
		if math.Abs(got-wantPath.Cost) > 1e-6*math.Max(1, wantPath.Cost) {
			t.Fatalf("pair %d->%d: router %.9f != dijkstra %.9f", from, to, got, wantPath.Cost)
		}
		_ = wantPath
		checked++
	}
	// Explicitly exercise the unreachable precheck path using the known
	// dead-end source and central target from routecheck.
	src, ok1 := g.FindNodeByOSMID(249088109)
	dst, ok2 := g.FindNodeByOSMID(11464483505)
	if ok1 && ok2 {
		if _, reachable := g.Dijkstra(src, dst, g.LengthCost); reachable {
			t.Fatalf("known unreachable pair unexpectedly reachable")
		}
		if got := rt.nodeDistance(int32(src), int32(dst)); !math.IsInf(got, 1) {
			t.Fatalf("known unreachable pair gave distance %v", got)
		}
	}
	if checked == 0 {
		t.Fatal("no reachable random pairs checked")
	}
}
