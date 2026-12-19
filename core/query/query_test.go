package query

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"

	"blr-drive-time-map/core/graph"
)

type testNode struct {
	lat, lon float64
}

type testEdge struct {
	src, dst int
	lengthM  float32
	class    uint8
	interior []graph.Point // Lat, Lon in degrees
}

func putBin(t *testing.T, w *bytes.Buffer, v any) {
	t.Helper()
	if err := binary.Write(w, binary.LittleEndian, v); err != nil {
		t.Fatalf("binary.Write: %v", err)
	}
}

func e7(deg float64) int32 { return int32(math.Round(deg * 1e7)) }

// buildTestGraph encodes a minimal valid graph.bin image. edges must be in
// CSR order, grouped by nondecreasing source node.
func buildTestGraph(t *testing.T, nodes []testNode, edges []testEdge, classes []string) *graph.Graph {
	t.Helper()
	n := len(nodes)
	m := len(edges)

	// Verify CSR grouping and compute offsets.
	offsets := make([]uint32, n+1)
	idx := 0
	for u := 0; u < n; u++ {
		offsets[u] = uint32(idx)
		for idx < m && edges[idx].src == u {
			idx++
		}
	}
	offsets[n] = uint32(m)
	if idx != m {
		t.Fatalf("test edges are not in CSR order: consumed %d of %d (next src %d)", idx, m, edges[idx].src)
	}
	totalInterior := 0
	for _, e := range edges {
		totalInterior += len(e.interior)
	}

	var b bytes.Buffer
	b.WriteString(graph.FormatMagic)
	putBin(t, &b, uint32(graph.FormatVersion))
	putBin(t, &b, uint32(graph.HeaderSize))
	putBin(t, &b, uint32(n))
	putBin(t, &b, uint32(m))
	putBin(t, &b, uint32(len(classes)))
	putBin(t, &b, uint32(totalInterior))
	putBin(t, &b, math.Float64bits(2.0))
	putBin(t, &b, uint32(0)) // flags
	putBin(t, &b, uint32(0)) // reserved
	putBin(t, &b, uint64(0))
	putBin(t, &b, uint64(0))

	for _, c := range classes {
		putBin(t, &b, uint16(len(c)))
		b.WriteString(c)
	}
	for i := range nodes {
		putBin(t, &b, uint64(1000+i))
	}
	for _, nd := range nodes {
		putBin(t, &b, e7(nd.lat))
	}
	for _, nd := range nodes {
		putBin(t, &b, e7(nd.lon))
	}
	for _, off := range offsets {
		putBin(t, &b, off)
	}
	for _, e := range edges {
		putBin(t, &b, uint32(e.dst))
	}
	for _, e := range edges {
		putBin(t, &b, math.Float32bits(e.lengthM))
	}
	for range edges {
		putBin(t, &b, uint32(0)) // speed kph absent
	}
	for _, e := range edges {
		b.WriteByte(e.class)
	}
	for range edges {
		b.WriteByte(0) // OSMnx parallel edge key
	}
	for _, e := range edges {
		putBin(t, &b, uint16(len(e.interior)))
	}
	for _, e := range edges {
		for _, p := range e.interior {
			putBin(t, &b, e7(p.Lat))
			putBin(t, &b, e7(p.Lon))
		}
	}

	g, err := graph.LoadBytes(b.Bytes())
	if err != nil {
		t.Fatalf("LoadBytes synthetic graph: %v", err)
	}
	return g
}

// Small four-node Bangalore graph (all coordinates inside the bbox):
//
//	n0 (12.9700, 77.6000) --e1(primary,100m)--> n1 (12.9710, 77.6000)
//	n1 --e3(primary,100m)--> n2 (12.9720, 77.6000)
//	n1 --e4(residential,100m)--> n3 (12.9710, 77.6010)
//	n2 --e6(residential,20m)--> n3
//	n3 --e8(primary,60m)--> n2
//
// with a short parallel edge e0 (n0->n1, 10 m), reverse duplicates, and a
// second parallel n1->n3 edge e5 (200 m primary, same cost as e4). Rates:
// junction 34 s, primary 0.1 s/m,
// residential 0.2 s/m, default residential (service missing -> fallback).
// From n0: dist = [0, 36, 80, 90] seconds.
func testGraphAndRates(t *testing.T) (*graph.Graph, RateTable) {
	t.Helper()
	nodes := []testNode{
		{12.9700, 77.6000},
		{12.9710, 77.6000},
		{12.9720, 77.6000},
		{12.9710, 77.6010},
	}
	edges := []testEdge{
		{src: 0, dst: 1, lengthM: 10, class: 1},
		{src: 0, dst: 1, lengthM: 100, class: 0, interior: []graph.Point{
			{Lat: 12.97001, Lon: 77.6000}, // within 1e-4 of n0 -> dropped
			{Lat: 12.9705, Lon: 77.6003},  // kept
		}},
		{src: 1, dst: 0, lengthM: 120, class: 0},
		{src: 1, dst: 2, lengthM: 100, class: 0},
		{src: 1, dst: 3, lengthM: 100, class: 1},
		{src: 1, dst: 3, lengthM: 200, class: 0},
		{src: 2, dst: 3, lengthM: 20, class: 1},
		{src: 2, dst: 1, lengthM: 100, class: 0},
		{src: 3, dst: 2, lengthM: 60, class: 0},
		{src: 3, dst: 1, lengthM: 100, class: 1},
	}
	g := buildTestGraph(t, nodes, edges, []string{"primary", "residential", "service"})
	rt := RateTable{
		JunctionS:    34,
		DefaultClass: "residential",
		Classes: map[string]float64{
			"primary":     0.1,
			"residential": 0.2,
		},
	}
	return g, rt
}

func testVenues() []Venue {
	return []Venue{
		{Name: "Zulu", Category: "pub", Lat: 12.9701, Lon: 77.6001, Node: 0, Cuisine: "indian", Area: "MG Road"},
		{Name: "Charlie", Category: "restaurant", Lat: 12.9711, Lon: 77.6001, Node: 1, Cuisine: "pizza", Area: "Ashok Nagar"},
		{Name: "bravo", Category: "bar", Lat: 12.9721, Lon: 77.6001, Node: 2, Cuisine: "", Area: ""},
		{Name: "Alpha", Category: "restobar", Lat: 12.9722, Lon: 77.6002, Node: 2, Cuisine: "italian", Area: "Indiranagar"},
		{Name: "echo", Category: "pub", Lat: 12.9711, Lon: 77.6011, Node: 3, Cuisine: "craft", Area: "Ulsoor"},
		{Name: "Delta", Category: "restaurant", Lat: 12.9712, Lon: 77.6012, Node: 3, Cuisine: "south indian", Area: "Ulsoor"},
	}
}

func mustEngine(t *testing.T, g *graph.Graph, rt RateTable, vs []Venue) *Engine {
	t.Helper()
	e, err := NewEngine(g, rt, vs)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	return e
}

func TestSnapReachBandDedupeAndGeometry(t *testing.T) {
	g, rt := testGraphAndRates(t)
	vs := testVenues()
	e := mustEngine(t, g, rt, vs)

	// Default-class fallback: graph class "service" is not in the model.
	if len(e.rates) != 3 || !approx(e.rates[2], 0.2, 1e-12) {
		t.Fatalf("service fallback rate = %v, want 0.2; rates=%v", e.rates, e.rates)
	}
	if e.kmh[2] != 18 || !e.minor[2] {
		t.Fatalf("service class kmh=%d minor=%v, want 18/true", e.kmh[2], e.minor[2])
	}

	p0 := Point{Lat: 12.9702, Lon: 77.6001} // snaps to n0
	res, err := e.Query([]Point{p0}, 2)
	if err != nil {
		t.Fatalf("Query: %v", err)
	}

	// Snap assertions.
	snapNode, snapDist := g.NearestNode(p0.Lat, p0.Lon)
	if snapNode != 0 {
		t.Fatalf("expected P0 to snap to node 0, got %d", snapNode)
	}
	if res.Meta.SnapM != round1(snapDist) {
		t.Fatalf("meta.snap_m = %v, want %v", res.Meta.SnapM, round1(snapDist))
	}
	if len(res.Meta.Points) != 1 || res.Meta.Points[0] != [2]float64{p0.Lon, p0.Lat} {
		t.Fatalf("meta.points = %v, want [[lon,lat]]", res.Meta.Points)
	}
	if len(res.Meta.Snaps) != 1 || res.Meta.Snaps[0] != [2]float64{77.6, 12.97} {
		t.Fatalf("meta.snaps = %v, want [[77.6,12.97]]", res.Meta.Snaps)
	}

	// Node / edge counts and worst.
	if res.Meta.Nodes != 4 {
		t.Fatalf("meta.nodes = %d, want 4", res.Meta.Nodes)
	}
	if res.Meta.Edges != 4 || len(res.Features) != 4 {
		t.Fatalf("edges=%d len(features)=%d, want 4/4", res.Meta.Edges, len(res.Features))
	}
	if res.Meta.WorstMin != 1.5 {
		t.Fatalf("meta.worst_min = %v, want 1.5", res.Meta.WorstMin)
	}

	// Feature order reflects CSR first-qualifying-edge dedupe:
	// e1 (0-1), e3 (1-2), e4 (1-3), e6 (2-3). Short e0/e5 are skipped before
	// the seen check; reverse duplicates e2/e7/e9 are deduped.
	wantProps := []FeatureProps{
		{Min: 0, Kmh: 36, Minor: 0, Cls: "primary"},
		{Min: 1, Kmh: 36, Minor: 0, Cls: "primary"},
		{Min: 1, Kmh: 18, Minor: 1, Cls: "residential"},
		{Min: 1, Kmh: 18, Minor: 1, Cls: "residential"},
	}
	for i, want := range wantProps {
		if got := res.Features[i].Properties; got != want {
			t.Errorf("feature %d props = %+v, want %+v", i, got, want)
		}
		if res.Features[i].Type != "Feature" || res.Features[i].Geometry.Type != "LineString" {
			t.Errorf("feature %d type/geometry type wrong: %+v", i, res.Features[i])
		}
	}

	// Geometry simplification: dropped near-collinear interior, kept far
	// interior, endpoints kept, [lon,lat], 4-decimal rounding.
	wantCoords := [][2]float64{
		{77.6, 12.97},
		{77.6003, 12.9705},
		{77.6, 12.971},
	}
	gotCoords := res.Features[0].Geometry.Coordinates
	if len(gotCoords) != len(wantCoords) {
		t.Fatalf("feature 0 coords = %v, want %v", gotCoords, wantCoords)
	}
	for i := range wantCoords {
		if gotCoords[i] != wantCoords[i] {
			t.Errorf("feature 0 coord %d = %v, want %v", i, gotCoords[i], wantCoords[i])
		}
	}

	// Places: all 6 reachable, sorted by (raw worst, lowercase name), with
	// round-half-even min (90 s = 1.5 min -> 2) and clamp to 1.
	wantNames := []string{"Zulu", "Charlie", "Alpha", "bravo", "Delta", "echo"}
	wantMins := []int{1, 1, 1, 1, 2, 2}
	if res.Meta.Places != 6 || len(res.Places) != 6 {
		t.Fatalf("places = %d/%d, want 6/6", res.Meta.Places, len(res.Places))
	}
	for i := range wantNames {
		p := res.Places[i]
		if p.Name != wantNames[i] || p.Min != wantMins[i] {
			t.Errorf("place %d = %q min %d, want %q min %d", i, p.Name, p.Min, wantNames[i], wantMins[i])
		}
	}
	if res.Places[0].Category != "pub" || res.Places[0].Cuisine != "indian" || res.Places[0].Area != "MG Road" || res.Places[0].Lat != 12.9701 || res.Places[0].Lon != 77.6001 {
		t.Errorf("place fields not preserved: %+v", res.Places[0])
	}
}

func TestCutoffAndMinLengthThresholds(t *testing.T) {
	g, rt := testGraphAndRates(t)
	e := mustEngine(t, g, rt, testVenues())
	p0 := Point{Lat: 12.9702, Lon: 77.6001}

	// 1 minute: cutoff 60 s reaches n0 (0) and n1 (36) only.
	res1, err := e.Query([]Point{p0}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if res1.Meta.Nodes != 2 || res1.Meta.Edges != 1 || len(res1.Features) != 1 {
		t.Fatalf("1 min: nodes=%d edges=%d features=%d, want 2/1/1", res1.Meta.Nodes, res1.Meta.Edges, len(res1.Features))
	}
	if res1.Meta.WorstMin != 0.6 {
		t.Fatalf("1 min worst_min=%v, want 0.6", res1.Meta.WorstMin)
	}
	if len(res1.Places) != 2 || res1.Places[0].Name != "Zulu" || res1.Places[1].Name != "Charlie" {
		t.Fatalf("1 min places=%v, want Zulu,Charlie", res1.Places)
	}

	// 30 minutes: min edge length rises to 25 m. e6 (20 m) is skipped before
	// the seen check, so e8 (n3->n2, 60 m, primary) is the qualifying edge for
	// pair (2,3) instead of residential e6.
	res30, err := e.Query([]Point{p0}, 30)
	if err != nil {
		t.Fatal(err)
	}
	if res30.Meta.Edges != 4 || len(res30.Features) != 4 {
		t.Fatalf("30 min edges=%d features=%d, want 4/4", res30.Meta.Edges, len(res30.Features))
	}
	got := res30.Features[3].Properties
	if got.Cls != "primary" || got.Kmh != 36 || got.Min != 1 {
		t.Fatalf("30 min pair(2,3) feature = %+v, want primary/kmh36/min1", got)
	}

	if minEdgeLength(20) != 15 || minEdgeLength(21) != 25 || minEdgeLength(30) != 25 || minEdgeLength(31) != 45 || minEdgeLength(60) != 45 {
		t.Fatalf("minEdgeLength thresholds wrong")
	}
}

func TestTwoPointIntersectionWorstAndPlaceSort(t *testing.T) {
	g, rt := testGraphAndRates(t)
	e := mustEngine(t, g, rt, testVenues())
	p0 := Point{Lat: 12.9702, Lon: 77.6001} // n0
	p3 := Point{Lat: 12.9711, Lon: 77.6011} // n3

	res, err := e.Query([]Point{p0, p3}, 2)
	if err != nil {
		t.Fatal(err)
	}
	// From n0: [0,36,80,90]; from n3: [100,54,40,0]; worst: [100,54,80,90].
	if res.Meta.Nodes != 4 || res.Meta.Edges != 4 || len(res.Features) != 4 {
		t.Fatalf("two-point nodes=%d edges=%d features=%d, want 4/4/4", res.Meta.Nodes, res.Meta.Edges, len(res.Features))
	}
	if res.Meta.WorstMin != 1.67 {
		t.Fatalf("two-point worst_min=%v, want 1.67", res.Meta.WorstMin)
	}
	for i, f := range res.Features {
		if f.Properties.Min != 1 {
			t.Errorf("two-point feature %d min=%d, want 1", i, f.Properties.Min)
		}
	}
	wantPoints := [][2]float64{{p0.Lon, p0.Lat}, {p3.Lon, p3.Lat}}
	for i := range wantPoints {
		if res.Meta.Points[i] != wantPoints[i] {
			t.Errorf("meta.points[%d]=%v, want %v", i, res.Meta.Points[i], wantPoints[i])
		}
	}
	if res.Meta.Snaps[0] != [2]float64{77.6, 12.97} || res.Meta.Snaps[1] != [2]float64{77.601, 12.971} {
		t.Errorf("meta.snaps=%v", res.Meta.Snaps)
	}
	_, d0 := g.NearestNode(p0.Lat, p0.Lon)
	_, d3 := g.NearestNode(p3.Lat, p3.Lon)
	wantSnap := math.Max(round1(d0), round1(d3))
	if res.Meta.SnapM != wantSnap {
		t.Errorf("meta.snap_m=%v, want %v", res.Meta.SnapM, wantSnap)
	}

	// Worst per node [100,54,80,90] -> order Charlie, Alpha/bravo, Delta/echo, Zulu.
	wantNames := []string{"Charlie", "Alpha", "bravo", "Delta", "echo", "Zulu"}
	wantMins := []int{1, 1, 1, 2, 2, 2}
	if len(res.Places) != len(wantNames) {
		t.Fatalf("two-point places=%d, want %d", len(res.Places), len(wantNames))
	}
	for i := range wantNames {
		if res.Places[i].Name != wantNames[i] || res.Places[i].Min != wantMins[i] {
			t.Errorf("two-point place %d = %q min %d, want %q min %d", i, res.Places[i].Name, res.Places[i].Min, wantNames[i], wantMins[i])
		}
	}
}

func TestRunConvenienceAndScenarios(t *testing.T) {
	g, rt := testGraphAndRates(t)
	res, err := Run(g, rt, testVenues(), []Point{{Lat: 12.9702, Lon: 77.6001}}, 2)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Meta.Edges != 4 || res.Meta.WorstMin != 1.5 {
		t.Fatalf("Run result edges=%d worst=%v, want 4/1.5", res.Meta.Edges, res.Meta.WorstMin)
	}

	sc := Scenarios()
	if len(sc) != 3 {
		t.Fatalf("Scenarios len=%d, want 3", len(sc))
	}
	wantIDs := []string{"S1", "S2", "S3"}
	wantMin := []int{20, 30, 60}
	wantPts := []int{1, 2, 5}
	for i := range sc {
		if sc[i].ID != wantIDs[i] || sc[i].Minutes != wantMin[i] || len(sc[i].Points) != wantPts[i] {
			t.Errorf("scenario %d = %+v, want id=%s minutes=%d points=%d", i, sc[i], wantIDs[i], wantMin[i], wantPts[i])
		}
	}
	if sc[0].Points[0] != (Point{Lat: 12.9757, Lon: 77.6065}) {
		t.Errorf("S1 point = %+v", sc[0].Points[0])
	}
	if sc[1].Points[1] != (Point{Lat: 12.9698, Lon: 77.75}) {
		t.Errorf("S2 second point = %+v", sc[1].Points[1])
	}
	wantS3 := []Point{
		{Lat: 12.9757, Lon: 77.6065},
		{Lat: 12.9698, Lon: 77.75},
		{Lat: 12.8452, Lon: 77.6602},
		{Lat: 13.1976, Lon: 77.7075},
		{Lat: 12.9266, Lon: 77.5835},
	}
	for i := range wantS3 {
		if sc[2].Points[i] != wantS3[i] {
			t.Errorf("S3 point %d = %+v, want %+v", i, sc[2].Points[i], wantS3[i])
		}
	}
}

func TestHelpersAndValidation(t *testing.T) {
	if got := placeMin(90); got != 2 { // 1.5 -> round-half-even 2
		t.Errorf("placeMin(90)=%d, want 2", got)
	}
	if got := placeMin(150); got != 2 { // 2.5 -> 2
		t.Errorf("placeMin(150)=%d, want 2", got)
	}
	if got := placeMin(210); got != 4 { // 3.5 -> 4
		t.Errorf("placeMin(210)=%d, want 4", got)
	}
	if got := placeMin(30); got != 1 { // 0.5 -> 0 -> clamp 1
		t.Errorf("placeMin(30)=%d, want 1", got)
	}
	if got := placeMin(0); got != 1 {
		t.Errorf("placeMin(0)=%d, want 1", got)
	}

	g, rt := testGraphAndRates(t)
	e := mustEngine(t, g, rt, testVenues())
	if _, err := e.Query(nil, 20); err == nil {
		t.Error("expected error for zero points")
	}
	if _, err := e.Query([]Point{{Lat: 12.9702, Lon: 77.6001}}, 0); err == nil {
		t.Error("expected error for minutes=0")
	}
	if _, err := e.Query([]Point{{Lat: 10.0, Lon: 77.6}}, 20); err == nil {
		t.Error("expected error for point outside Bengaluru")
	}

	// Default class missing from the model falls back to model.DefaultClass.
	rt2 := RateTable{
		JunctionS:    1,
		DefaultClass: "does-not-exist",
		Classes:      map[string]float64{"residential": 0.25},
	}
	e2, err := NewEngine(g, rt2, nil)
	if err != nil {
		t.Fatalf("fallback default class NewEngine: %v", err)
	}
	if !approx(e2.rates[0], 0.25, 1e-12) || !approx(e2.rates[1], 0.25, 1e-12) {
		t.Errorf("fallback rates = %v, want 0.25", e2.rates)
	}
}

func TestBuildParityDoc(t *testing.T) {
	g, rt := testGraphAndRates(t)
	e := mustEngine(t, g, rt, testVenues())
	doc, err := BuildParity(e)
	if err != nil {
		t.Fatalf("BuildParity: %v", err)
	}
	if doc.S1.Minutes != 20 || len(doc.S1.Points) != 1 || doc.S1.Edges != doc.S1.Features {
		t.Errorf("unexpected S1 parity entry: %+v", doc.S1)
	}
	if doc.S2.Minutes != 30 || len(doc.S2.Points) != 2 {
		t.Errorf("unexpected S2 parity entry: %+v", doc.S2)
	}
	if doc.S3.Minutes != 60 || len(doc.S3.Points) != 5 {
		t.Errorf("unexpected S3 parity entry: %+v", doc.S3)
	}
	b1, err := doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	b2, err := doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b1, b2) {
		t.Error("ParityDoc.Bytes is not deterministic")
	}
}

func approx(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}
