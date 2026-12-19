package matcher

import (
	"math"
	"math/rand"
	"os"
	"strings"
	"testing"
	"time"

	"blr-drive-time-map/core/graph"
)

func TestParsePingsUsesGPSTimeAndTieBreaks(t *testing.T) {
	input := strings.Join([]string{
		`{"vehicle_no":"V2","fetched_at":"2026-12-14T12:05:00+05:30","lat":1,"lon":1,"gps_time":"14-12-2026 11:50:00"}`,
		`{"vehicle_no":"V1","fetched_at":"2026-12-14T12:01:05+05:30","lat":2,"lon":2,"gps_time":"14-12-2026 11:58:35"}`,
		`{"vehicle_no":"V1","fetched_at":"2026-12-14T12:00:05+05:30","lat":3,"lon":3,"gps_time":"14-12-2026 11:58:35"}`,
		`{"vehicle_no":"V1","fetched_at":"2026-12-14T12:00:05+05:30","lat":4,"lon":4,"gps_time":"14-12-2026 11:58:35"}`,
		`{"vehicle_no":"V1","fetched_at":"2026-12-14T12:10:00+05:30","lat":5,"lon":5,"gps_time":"14-12-2026 11:58:25"}`,
	}, "\n")
	pings, err := ParsePings(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	wantLat := []float64{5, 3, 4, 2, 1}
	if len(pings) != len(wantLat) {
		t.Fatalf("got %d pings, want %d", len(pings), len(wantLat))
	}
	wantTimes := []string{
		"2026-12-14T11:58:25+05:30",
		"2026-12-14T11:58:35+05:30",
		"2026-12-14T11:58:35+05:30",
		"2026-12-14T11:58:35+05:30",
		"2026-12-14T11:50:00+05:30",
	}
	for i, p := range pings {
		if p.Lat != wantLat[i] {
			t.Fatalf("ping %d: lat=%v, want %v (order %v)", i, p.Lat, wantLat[i], pings)
		}
		if got := p.Time.Format(time.RFC3339); got != wantTimes[i] {
			t.Fatalf("ping %d: gps time=%s, want %s", i, got, wantTimes[i])
		}
		if got := formatGPSTime(p.Time); got != wantTimes[i] {
			t.Fatalf("ping %d: formatted time=%s, want %s", i, got, wantTimes[i])
		}
		if _, offset := p.Time.Zone(); offset != 5*3600+30*60 {
			t.Fatalf("ping %d: offset=%d, want +05:30", i, offset)
		}
	}
}

func TestParsePingsRejectsMissingOrBadGPSTime(t *testing.T) {
	cases := []string{
		`{"vehicle_no":"V1","fetched_at":"2026-12-14T12:01:05+05:30","lat":1,"lon":1}`,
		`{"vehicle_no":"V1","fetched_at":"2026-12-14T12:01:05+05:30","lat":1,"lon":1,"gps_time":"2026-12-14 11:58:35"}`,
	}
	for _, line := range cases {
		_, err := ParsePings(strings.NewReader(line))
		if err == nil || !strings.Contains(err.Error(), "gps_time") {
			t.Fatalf("ParsePings(%s) error = %v, want gps_time error", line, err)
		}
	}
}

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
