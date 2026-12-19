package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"blr-drive-time-map/core/model"
	"blr-drive-time-map/core/query"
)

func TestParseModelRates(t *testing.T) {
	model := `{
		"version": 1,
		"graphVersion": "1",
		"method": "test",
		"buckets": {"weekday_00": {"n": 0, "junction_s": 1.5, "classes": {"primary": {"sec_per_m": 0.2, "nested": [1, true, null, "x"]}}}},
		"all_day": {
			"junction_s": 22.5,
			"default_class": "residential",
			"classes": {
				"primary": {"sec_per_m": 0.05, "mu": -3.0, "n": 10, "shrunk": false},
				"residential": {"sec_per_m": 0.2, "mu": -1.6, "n": 20, "shrunk": true}
			},
			"extra": {"a": [1, 2, {"b": "c"}]}
		}
	}`
	rt, err := parseModelRates([]byte(model))
	if err != nil {
		t.Fatalf("parseModelRates: %v", err)
	}
	if rt.JunctionS != 22.5 || rt.DefaultClass != "residential" {
		t.Fatalf("unexpected rt: %+v", rt)
	}
	if rt.Classes["primary"] != 0.05 || rt.Classes["residential"] != 0.2 || len(rt.Classes) != 2 {
		t.Fatalf("unexpected classes: %v", rt.Classes)
	}

	bad := []string{
		`{"version":2,"method":"x","all_day":{"junction_s":1,"default_class":"r","classes":{"r":{"sec_per_m":0.1}}}}`,
		`{"version":1,"method":"","all_day":{"junction_s":1,"default_class":"r","classes":{"r":{"sec_per_m":0.1}}}}`,
		`{"version":1,"method":"x","all_day":{"junction_s":1,"default_class":"r","classes":{"r":{"sec_per_m":0}}}}`,
		`{"version":1,"method":"x","all_day":{"junction_s":1,"default_class":"r","classes":{}}}`,
		`{"version":1,"method":"x"}`,
		`{"version":1,"method":"x","all_day":{"junction_s":1,"default_class":"r","classes":{"r":{"sec_per_m":0.1}}} `,
	}
	for i, s := range bad {
		if _, err := parseModelRates([]byte(s)); err == nil {
			t.Errorf("bad model %d: expected error", i)
		}
	}
}

func TestParseVenuesAndPoints(t *testing.T) {
	venuesJSON := `[
		{"name":"A \"quoted\" & \u0026 \u00e9 \ud83d\ude00\nline","category":"restobar","lat":12.97,"lon":77.6,"node":123,"cuisine":"south_indian","area":"MG Road","ignored":[1,2,3]},
		{"name":"simple","category":"pub","lat":13.0,"lon":77.7,"node":0,"cuisine":"","area":""}
	]`
	vs, err := parseVenues([]byte(venuesJSON))
	if err != nil {
		t.Fatalf("parseVenues: %v", err)
	}
	if len(vs) != 2 {
		t.Fatalf("venues len=%d, want 2", len(vs))
	}
	wantName := "A \"quoted\" & & \u00e9 \U0001F600\nline"
	if vs[0].Name != wantName {
		t.Errorf("name = %q, want %q", vs[0].Name, wantName)
	}
	if vs[0].Category != "restobar" || vs[0].Lat != 12.97 || vs[0].Lon != 77.6 || vs[0].Node != 123 || vs[0].Cuisine != "south_indian" || vs[0].Area != "MG Road" {
		t.Errorf("venue 0 fields wrong: %+v", vs[0])
	}
	if vs[1].Node != 0 || vs[1].Name != "simple" {
		t.Errorf("venue 1 fields wrong: %+v", vs[1])
	}
	for _, bad := range []string{`null`, `{}`, `[{"name":"x","node":1.5}]`, `[{"name":"x"}] trailing`} {
		if _, err := parseVenues([]byte(bad)); err == nil {
			t.Errorf("parseVenues(%s): expected error", bad)
		}
	}

	pts, err := parsePoints([]byte(` [[12.9757, 77.6065], [12.9698,77.75]] `))
	if err != nil {
		t.Fatalf("parsePoints: %v", err)
	}
	if len(pts) != 2 || pts[0].Lat != 12.9757 || pts[0].Lon != 77.6065 || pts[1].Lat != 12.9698 || pts[1].Lon != 77.75 {
		t.Fatalf("points = %+v", pts)
	}
	for _, bad := range []string{`null`, `{}`, `[[1]]`, `[[1,2,3]]`, `[[1,"x"]]`, `[[1,2]] x`} {
		if _, err := parsePoints([]byte(bad)); err == nil {
			t.Errorf("parsePoints(%s): expected error", bad)
		}
	}
}

func TestGeneratedDocsIfPresent(t *testing.T) {
	venuesPath := filepath.Join("..", "..", "docs", "data", "venues.json")
	venuesRaw, err := os.ReadFile(venuesPath)
	if os.IsNotExist(err) {
		t.Skip("docs/data/venues.json not built")
	}
	if err != nil {
		t.Fatalf("read %s: %v", venuesPath, err)
	}
	var wantVenues []query.Venue
	if err := json.Unmarshal(venuesRaw, &wantVenues); err != nil {
		t.Fatalf("encoding/json venues: %v", err)
	}
	gotVenues, err := parseVenues(venuesRaw)
	if err != nil {
		t.Fatalf("parseVenues(docs): %v", err)
	}
	if !reflect.DeepEqual(gotVenues, wantVenues) {
		t.Fatalf("parseVenues(docs) differs from encoding/json (%d vs %d)", len(gotVenues), len(wantVenues))
	}

	modelPath := filepath.Join("..", "..", "docs", "data", "model.json")
	modelRaw, err := os.ReadFile(modelPath)
	if os.IsNotExist(err) {
		t.Skip("docs/data/model.json not built")
	}
	if err != nil {
		t.Fatalf("read %s: %v", modelPath, err)
	}
	wantModel, err := model.LoadBytes(modelRaw)
	if err != nil {
		t.Fatalf("model.LoadBytes(docs): %v", err)
	}
	rt, err := parseModelRates(modelRaw)
	if err != nil {
		t.Fatalf("parseModelRates(docs): %v", err)
	}
	if rt.JunctionS != wantModel.AllDay.JunctionS || rt.DefaultClass != wantModel.AllDay.DefaultClass {
		t.Fatalf("model rates metadata mismatch: %+v vs %+v", rt, wantModel.AllDay)
	}
	if len(rt.Classes) != len(wantModel.AllDay.Classes) {
		t.Fatalf("model class count %d != %d", len(rt.Classes), len(wantModel.AllDay.Classes))
	}
	for name, c := range wantModel.AllDay.Classes {
		if rt.Classes[name] != c.SecPerM {
			t.Errorf("model class %q rate %v != %v", name, rt.Classes[name], c.SecPerM)
		}
	}
}

func TestQueryResultJSONAndErrors(t *testing.T) {
	res := &query.Result{
		Features: []query.Feature{
			{
				Type:       "Feature",
				Properties: query.FeatureProps{Min: 3, Kmh: 36, Minor: 1, Cls: "residential"},
				Geometry: query.Geometry{
					Type:        "LineString",
					Coordinates: [][2]float64{{77.6, 12.97}, {77.6003, 12.9705}},
				},
			},
		},
		Places: []query.Place{
			{Name: "Caf\u00e9 \"X\" <&>", Category: "restobar", Lat: 12.97, Lon: 77.6, Min: 2, Cuisine: "south indian", Area: "MG Road"},
		},
		Meta: query.Meta{
			Points:   [][2]float64{{77.6065, 12.9757}},
			Snaps:    [][2]float64{{77.607965, 12.975185}},
			SnapM:    168.8,
			Nodes:    4,
			Edges:    1,
			Places:   1,
			Seconds:  0.12,
			WorstMin: 3.25,
		},
	}
	raw := queryResultJSON(res)
	var doc struct {
		Ok     bool `json:"ok"`
		Result struct {
			Features []query.Feature `json:"features"`
			Places   []query.Place   `json:"places"`
			Meta     query.Meta      `json:"meta"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("queryResultJSON produced invalid JSON: %v\n%s", err, raw)
	}
	if !doc.Ok || len(doc.Result.Features) != 1 || len(doc.Result.Places) != 1 {
		t.Fatalf("unexpected decoded doc: %+v", doc)
	}
	if doc.Result.Places[0].Name != res.Places[0].Name {
		t.Errorf("place name roundtrip = %q, want %q", doc.Result.Places[0].Name, res.Places[0].Name)
	}
	if math.Abs(doc.Result.Meta.WorstMin-3.25) > 1e-12 || doc.Result.Meta.SnapM != 168.8 || doc.Result.Meta.Seconds != 0.12 {
		t.Errorf("meta roundtrip = %+v", doc.Result.Meta)
	}
	if got := doc.Result.Features[0].Geometry.Coordinates[1]; got != [2]float64{77.6003, 12.9705} {
		t.Errorf("coord roundtrip = %v", got)
	}

	for _, msg := range []string{"plain", "with \"quotes\" and \\ slash\nnewline", "<&>"} {
		var m map[string]any
		if err := json.Unmarshal([]byte(errorJSON(msg)), &m); err != nil {
			t.Errorf("errorJSON(%q) invalid: %v", msg, err)
			continue
		}
		if m["ok"] != false || m["error"] != msg {
			t.Errorf("errorJSON(%q) decoded %v", msg, m)
		}
	}
	var initDoc map[string]any
	if err := json.Unmarshal([]byte(initOKJSON(313458, 771623)), &initDoc); err != nil {
		t.Fatalf("initOKJSON invalid: %v", err)
	}
	if initDoc["ok"] != true || initDoc["nodes"].(float64) != 313458 || initDoc["edges"].(float64) != 771623 {
		t.Errorf("initOKJSON decoded %v", initDoc)
	}
}
