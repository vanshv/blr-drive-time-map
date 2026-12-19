package query

import (
	"encoding/json"
	"fmt"
)

// Scenario is one fixed native/browser parity query from SPEC T10.
type Scenario struct {
	ID      string
	Points  []Point
	Minutes int
}

// Scenarios returns fresh copies of the three fixed parity scenarios S1-S3.
func Scenarios() []Scenario {
	return []Scenario{
		{
			ID:      "S1",
			Points:  []Point{{Lat: 12.9757, Lon: 77.6065}},
			Minutes: 20,
		},
		{
			ID: "S2",
			Points: []Point{
				{Lat: 12.9757, Lon: 77.6065},
				{Lat: 12.9698, Lon: 77.7500},
			},
			Minutes: 30,
		},
		{
			ID: "S3",
			Points: []Point{
				{Lat: 12.9757, Lon: 77.6065},
				{Lat: 12.9698, Lon: 77.7500},
				{Lat: 12.8452, Lon: 77.6602},
				{Lat: 13.1976, Lon: 77.7075},
				{Lat: 12.9266, Lon: 77.5835},
			},
			Minutes: 60,
		},
	}
}

// ParityEntry is the deterministic per-scenario summary stored in
// data/parity.json and docs/data/parity.json. Points are scenario inputs in
// [lat, lon] order; SnapM is meta.snap_m, WorstMin is meta.worst_min,
// Features is len(features) and Edges is meta.edges (same value). Seconds is
// deliberately absent.
type ParityEntry struct {
	Points   [][2]float64 `json:"points"`
	Minutes  int          `json:"minutes"`
	Edges    int          `json:"edges"`
	Features int          `json:"features"`
	WorstMin float64      `json:"worst_min"`
	Places   int          `json:"places"`
	SnapM    float64      `json:"snap_m"`
}

// ParityDoc is the top-level parity.json document keyed S1/S2/S3.
type ParityDoc struct {
	S1 ParityEntry `json:"S1"`
	S2 ParityEntry `json:"S2"`
	S3 ParityEntry `json:"S3"`
}

// BuildParity runs the fixed S1-S3 scenarios on e and returns their compact
// deterministic summaries.
func BuildParity(e *Engine) (ParityDoc, error) {
	var doc ParityDoc
	if e == nil {
		return doc, fmt.Errorf("parity: nil engine")
	}
	for _, sc := range Scenarios() {
		res, err := e.Query(sc.Points, sc.Minutes)
		if err != nil {
			return ParityDoc{}, fmt.Errorf("parity scenario %s: %w", sc.ID, err)
		}
		pts := make([][2]float64, len(sc.Points))
		for i, p := range sc.Points {
			pts[i] = [2]float64{p.Lat, p.Lon}
		}
		entry := ParityEntry{
			Points:   pts,
			Minutes:  sc.Minutes,
			Edges:    res.Meta.Edges,
			Features: len(res.Features),
			WorstMin: res.Meta.WorstMin,
			Places:   res.Meta.Places,
			SnapM:    res.Meta.SnapM,
		}
		if entry.Edges != entry.Features {
			return ParityDoc{}, fmt.Errorf("parity scenario %s: meta.edges %d != len(features) %d", sc.ID, entry.Edges, entry.Features)
		}
		if entry.Places != len(res.Places) {
			return ParityDoc{}, fmt.Errorf("parity scenario %s: meta.places %d != len(places) %d", sc.ID, entry.Places, len(res.Places))
		}
		switch sc.ID {
		case "S1":
			doc.S1 = entry
		case "S2":
			doc.S2 = entry
		case "S3":
			doc.S3 = entry
		default:
			return ParityDoc{}, fmt.Errorf("parity: unexpected scenario %q", sc.ID)
		}
	}
	return doc, nil
}

// Bytes renders the parity document as deterministic indented JSON with a
// trailing newline. cmd/parity and cmd/buildsite both use this so
// data/parity.json and docs/data/parity.json are byte-identical.
func (d ParityDoc) Bytes() ([]byte, error) {
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}
