// Command parity computes the fixed S1-S3 scenarios natively from
// data/graph.bin, data/model.json and data/places_osm.json (rebuilding the
// pre-mapped venues via core/venues), writes data/parity.json, prints a table
// and PARITY: NATIVE OK. With -compare browser.json it also checks the T10
// browser/native gates and prints per-scenario diffs plus PARITY: PASS/FAIL.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"

	"blr-drive-time-map/core/graph"
	"blr-drive-time-map/core/model"
	"blr-drive-time-map/core/query"
	"blr-drive-time-map/core/venues"
)

func main() {
	os.Exit(run())
}

func run() int {
	graphPath := flag.String("graph", "data/graph.bin", "compact graph binary")
	modelPath := flag.String("model", "data/model.json", "all-day travel-time model JSON")
	placesPath := flag.String("places", "data/places_osm.json", "OSM venues JSON")
	outPath := flag.String("out", "data/parity.json", "native parity summary output")
	comparePath := flag.String("compare", "", "optional browser metrics JSON to compare against")
	workers := flag.Int("workers", 0, "venue snapping workers (0 = GOMAXPROCS)")
	flag.Parse()

	fail := func(format string, args ...any) int {
		fmt.Fprintf(os.Stderr, "parity: "+format+"\n", args...)
		return 1
	}

	g, err := graph.Load(*graphPath)
	if err != nil {
		return fail("%v", err)
	}
	m, err := model.Load(*modelPath)
	if err != nil {
		return fail("%v", err)
	}
	placesJSON, err := os.ReadFile(*placesPath)
	if err != nil {
		return fail("%v", err)
	}
	venueList, err := venues.Build(g, placesJSON, *workers)
	if err != nil {
		return fail("%v", err)
	}
	eng, err := query.NewEngine(g, ratesFromModel(m), venueList)
	if err != nil {
		return fail("%v", err)
	}
	doc, err := query.BuildParity(eng)
	if err != nil {
		return fail("%v", err)
	}
	out, err := doc.Bytes()
	if err != nil {
		return fail("%v", err)
	}
	if dir := filepath.Dir(*outPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fail("%v", err)
		}
	}
	if err := os.WriteFile(*outPath, out, 0o644); err != nil {
		return fail("%v", err)
	}

	fmt.Printf("native parity: %d nodes, %d edges, %d venues (%s, %s)\n",
		g.NumNodes(), g.NumEdges(), len(venueList), *graphPath, *modelPath)
	fmt.Printf("%-8s %6s %7s %8s %8s %10s %7s %8s\n",
		"scenario", "points", "minutes", "edges", "features", "worst_min", "places", "snap_m")
	for _, row := range docRows(doc) {
		e := row.entry
		fmt.Printf("%-8s %6d %7d %8d %8d %10.2f %7d %8.1f\n",
			row.id, len(e.Points), e.Minutes, e.Edges, e.Features, e.WorstMin, e.Places, e.SnapM)
	}
	fmt.Printf("wrote %s\n", *outPath)
	fmt.Println("PARITY: NATIVE OK")

	if *comparePath == "" {
		return 0
	}

	pass := compareBrowser(doc, *comparePath)
	if pass {
		fmt.Println("PARITY: PASS")
		return 0
	}
	fmt.Println("PARITY: FAIL")
	return 1
}

func ratesFromModel(m *model.Model) query.RateTable {
	classes := make(map[string]float64, len(m.AllDay.Classes))
	for name, c := range m.AllDay.Classes {
		classes[name] = c.SecPerM
	}
	return query.RateTable{
		Classes:      classes,
		DefaultClass: m.AllDay.DefaultClass,
		JunctionS:    m.AllDay.JunctionS,
	}
}

type scenarioRow struct {
	id    string
	entry query.ParityEntry
}

func docRows(doc query.ParityDoc) []scenarioRow {
	return []scenarioRow{
		{"S1", doc.S1},
		{"S2", doc.S2},
		{"S3", doc.S3},
	}
}

type browserEntry struct {
	Edges        *float64 `json:"edges"`
	Places       *float64 `json:"places"`
	WorstMin     *float64 `json:"worst_min"`
	Worst        *float64 `json:"worst"`
	WorstMinutes *float64 `json:"worst_minutes"`
}

type browserData struct {
	edges  float64
	places float64
	worst  float64
	ok     bool
	why    string
}

func compareBrowser(native query.ParityDoc, path string) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		fmt.Printf("compare: cannot read %s: %v\n", path, err)
		return false
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		fmt.Printf("compare: %s is not a JSON object: %v\n", path, err)
		return false
	}
	if sc, found := top["scenarios"]; found {
		var inner map[string]json.RawMessage
		if err := json.Unmarshal(sc, &inner); err == nil {
			top = inner
		}
	}

	fmt.Printf("compare vs %s:\n", path)
	allOK := true
	for _, row := range docRows(native) {
		b := parseBrowserEntry(top, row.id)
		if !b.ok {
			fmt.Printf("%s: missing/invalid browser metrics (%s) => FAIL\n", row.id, b.why)
			allOK = false
			continue
		}
		nEdges := float64(row.entry.Edges)
		nPlaces := float64(row.entry.Places)
		nWorst := row.entry.WorstMin

		dEdges := math.Abs(b.edges - nEdges)
		edgesRel := 0.0
		if nEdges > 0 {
			edgesRel = dEdges / nEdges
		} else if dEdges != 0 {
			edgesRel = math.Inf(1)
		}
		edgesOK := dEdges <= 0.01*nEdges+1e-9

		dWorst := math.Abs(b.worst - nWorst)
		worstOK := dWorst <= 0.1+1e-9

		dPlaces := math.Abs(b.places - nPlaces)
		placesOK := dPlaces <= 1.0+1e-9

		ok := edgesOK && worstOK && placesOK
		if !ok {
			allOK = false
		}
		fmt.Printf("%s: edges %d/%s (delta %s, %s, limit 1%%) %s | worst_min %.2f/%s (delta %.2f, limit 0.10) %s | places %d/%s (delta %s, limit 1) %s => %s\n",
			row.id,
			row.entry.Edges, fmtNum(b.edges), fmtPct(edgesRel), fmtNum(dEdges), gate(edgesOK),
			nWorst, fmtNum(b.worst), dWorst, gate(worstOK),
			row.entry.Places, fmtNum(b.places), fmtNum(dPlaces), gate(placesOK),
			passFail(ok),
		)
	}
	return allOK
}

func parseBrowserEntry(top map[string]json.RawMessage, id string) browserData {
	var out browserData
	raw, found := top[id]
	if !found {
		out.why = "scenario key not found"
		return out
	}
	var e browserEntry
	if err := json.Unmarshal(raw, &e); err != nil {
		out.why = "invalid JSON: " + err.Error()
		return out
	}
	if e.Edges == nil {
		out.why = "missing edges"
		return out
	}
	if e.Places == nil {
		out.why = "missing places"
		return out
	}
	var worst *float64
	switch {
	case e.WorstMin != nil:
		worst = e.WorstMin
	case e.Worst != nil:
		worst = e.Worst
	case e.WorstMinutes != nil:
		worst = e.WorstMinutes
	default:
		out.why = "missing worst_min (or worst alias)"
		return out
	}
	vals := []float64{*e.Edges, *e.Places, *worst}
	for _, v := range vals {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			out.why = "non-finite metric"
			return out
		}
	}
	out.edges = *e.Edges
	out.places = *e.Places
	out.worst = *worst
	out.ok = true
	return out
}

func gate(ok bool) string {
	if ok {
		return "[ok]"
	}
	return "[FAIL]"
}

func passFail(ok bool) string {
	if ok {
		return "PASS"
	}
	return "FAIL"
}

func fmtNum(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func fmtPct(rel float64) string {
	if math.IsInf(rel, 0) {
		return "inf"
	}
	return strconv.FormatFloat(rel*100, 'f', 3, 64) + "%"
}
