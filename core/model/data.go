package model

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"sort"
	"time"
)

// EdgeUse is one traversed edge portion of a matched transition (portion
// length, already clipped to from_frac/to_frac by the matcher).
type EdgeUse struct {
	ID      int     `json:"id"`
	Class   string  `json:"class"`
	LengthM float64 `json:"length_m"`
}

// Transition is one row of data/matched/transitions.jsonl.gz.
type Transition struct {
	VehicleNo     string    `json:"vehicle_no"`
	T0            string    `json:"t0"`
	T1            string    `json:"t1"`
	DtS           float64   `json:"dt_s"`
	ImpliedKPH    float64   `json:"implied_kph"`
	LengthM       float64   `json:"length_m"`
	StraightM     float64   `json:"straight_m"`
	RouteStraight float64   `json:"route_straight"`
	FromEdge      int       `json:"from_edge"`
	FromFrac      float64   `json:"from_frac"`
	ToEdge        int       `json:"to_edge"`
	ToFrac        float64   `json:"to_frac"`
	Edges         []EdgeUse `json:"edges"`
	NEdges        int       `json:"n_edges"`
	JunctionCount int       `json:"junction_count"`

	Time0 time.Time `json:"-"`
	Time1 time.Time `json:"-"`
}

// Fix is one row of data/matched/fixes.jsonl.gz.
type Fix struct {
	VehicleNo string  `json:"vehicle_no"`
	T         string  `json:"t"`
	Lat       float64 `json:"lat"`
	Lon       float64 `json:"lon"`
	Edge      int     `json:"edge"`
	Frac      float64 `json:"frac"`
	SnapM     float64 `json:"snap_m"`
	ChainID   string  `json:"chain_id"`

	Time time.Time `json:"-"`
}

type rawTransition struct {
	VehicleNo     string    `json:"vehicle_no"`
	T0            string    `json:"t0"`
	T1            string    `json:"t1"`
	DtS           float64   `json:"dt_s"`
	ImpliedKPH    float64   `json:"implied_kph"`
	LengthM       float64   `json:"length_m"`
	StraightM     float64   `json:"straight_m"`
	RouteStraight float64   `json:"route_straight"`
	FromEdge      int       `json:"from_edge"`
	FromFrac      float64   `json:"from_frac"`
	ToEdge        int       `json:"to_edge"`
	ToFrac        float64   `json:"to_frac"`
	Edges         []EdgeUse `json:"edges"`
	NEdges        int       `json:"n_edges"`
	JunctionCount int       `json:"junction_count"`
}

type rawFix struct {
	VehicleNo string  `json:"vehicle_no"`
	T         string  `json:"t"`
	Lat       float64 `json:"lat"`
	Lon       float64 `json:"lon"`
	Edge      int     `json:"edge"`
	Frac      float64 `json:"frac"`
	SnapM     float64 `json:"snap_m"`
	ChainID   string  `json:"chain_id"`
}

func openGzLines(path string) (*os.File, *gzip.Reader, *bufio.Scanner, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, nil, err
	}
	zr, err := gzip.NewReader(f)
	if err != nil {
		f.Close()
		return nil, nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	sc := bufio.NewScanner(zr)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	return f, zr, sc, nil
}

// LoadTransitions reads data/matched/transitions.jsonl.gz.
func LoadTransitions(path string) ([]Transition, error) {
	f, zr, sc, err := openGzLines(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	defer zr.Close()
	out := make([]Transition, 0, 1<<17)
	line := 0
	for sc.Scan() {
		line++
		raw := sc.Bytes()
		if len(raw) == 0 {
			continue
		}
		var rt rawTransition
		if err := json.Unmarshal(raw, &rt); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, line, err)
		}
		t0, err := time.Parse(time.RFC3339Nano, rt.T0)
		if err != nil {
			return nil, fmt.Errorf("%s:%d: t0: %w", path, line, err)
		}
		t1, err := time.Parse(time.RFC3339Nano, rt.T1)
		if err != nil {
			return nil, fmt.Errorf("%s:%d: t1: %w", path, line, err)
		}
		if !(rt.DtS > 0) || math.IsNaN(rt.DtS) || math.IsInf(rt.DtS, 0) {
			return nil, fmt.Errorf("%s:%d: invalid dt_s %v", path, line, rt.DtS)
		}
		if len(rt.Edges) == 0 {
			return nil, fmt.Errorf("%s:%d: empty edges", path, line)
		}
		out = append(out, Transition{
			VehicleNo: rt.VehicleNo, T0: rt.T0, T1: rt.T1, DtS: rt.DtS,
			ImpliedKPH: rt.ImpliedKPH, LengthM: rt.LengthM, StraightM: rt.StraightM,
			RouteStraight: rt.RouteStraight, FromEdge: rt.FromEdge, FromFrac: rt.FromFrac,
			ToEdge: rt.ToEdge, ToFrac: rt.ToFrac, Edges: rt.Edges, NEdges: rt.NEdges,
			JunctionCount: rt.JunctionCount, Time0: t0, Time1: t1,
		})
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return out, nil
}

// LoadFixes reads data/matched/fixes.jsonl.gz and returns fixes sorted by
// (vehicle_no, time) with a stable sort.
func LoadFixes(path string) ([]Fix, error) {
	f, zr, sc, err := openGzLines(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	defer zr.Close()
	out := make([]Fix, 0, 1<<18)
	line := 0
	for sc.Scan() {
		line++
		raw := sc.Bytes()
		if len(raw) == 0 {
			continue
		}
		var rf rawFix
		if err := json.Unmarshal(raw, &rf); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, line, err)
		}
		t, err := time.Parse(time.RFC3339Nano, rf.T)
		if err != nil {
			return nil, fmt.Errorf("%s:%d: t: %w", path, line, err)
		}
		out = append(out, Fix{
			VehicleNo: rf.VehicleNo, T: rf.T, Lat: rf.Lat, Lon: rf.Lon, Edge: rf.Edge,
			Frac: rf.Frac, SnapM: rf.SnapM, ChainID: rf.ChainID, Time: t,
		})
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].VehicleNo != out[j].VehicleNo {
			return out[i].VehicleNo < out[j].VehicleNo
		}
		return out[i].Time.Before(out[j].Time)
	})
	return out, nil
}

// PairKey identifies a consecutive-fix pair by vehicle and timestamps.
type PairKey struct {
	VehicleNo string
	T0, T1    int64
}

// KeyOf builds the PairKey of a pair of timestamps.
func KeyOf(vehicleNo string, t0, t1 time.Time) PairKey {
	return PairKey{VehicleNo: vehicleNo, T0: t0.UnixNano(), T1: t1.UnixNano()}
}

// Key returns the transition's pair key.
func (t *Transition) Key() PairKey { return KeyOf(t.VehicleNo, t.Time0, t.Time1) }

// FilterResult is the outcome of the teleport (implied_kph > 90) filter.
type FilterResult struct {
	Total        int
	Teleports    int
	Kept         []Transition
	TeleportKeys map[PairKey]struct{}
}

// FilterTeleports drops transitions with implied_kph > TeleportKPH from
// fitting and records the keys of dropped teleport transitions so validation
// chains containing them can be excluded.
func FilterTeleports(all []Transition) FilterResult {
	res := FilterResult{
		Total:        len(all),
		Kept:         make([]Transition, 0, len(all)),
		TeleportKeys: make(map[PairKey]struct{}),
	}
	for i := range all {
		t := &all[i]
		if t.ImpliedKPH > TeleportKPH {
			res.Teleports++
			res.TeleportKeys[t.Key()] = struct{}{}
			continue
		}
		res.Kept = append(res.Kept, *t)
	}
	return res
}

// SplitByVehicle deterministically splits vehicles 90/10: the sorted unique
// vehicle_no values of fixes are shuffled with math/rand seeded by seed, the
// first floor(0.9*N) become train and the remainder test. Both slices are
// returned sorted.
type VehicleSplit struct {
	Seed                  int64    `json:"seed"`
	Method                string   `json:"method"`
	VehiclesTotal         int      `json:"vehicles_total"`
	TrainVehicles         int      `json:"train_vehicles"`
	TestVehicles          int      `json:"test_vehicles"`
	Overlap               int      `json:"overlap"`
	VehiclesInTransitions int      `json:"vehicles_in_transitions"`
	TrainWithTransitions  int      `json:"train_vehicles_with_transitions"`
	TestWithTransitions   int      `json:"test_vehicles_with_transitions"`
	Train                 []string `json:"-"`
	Test                  []string `json:"-"`
}

// SplitByVehicle performs the fixed-seed vehicle split.
func SplitByVehicle(fixes []Fix, transitions []Transition, seed int64) VehicleSplit {
	seen := make(map[string]struct{}, 1024)
	for i := range fixes {
		seen[fixes[i].VehicleNo] = struct{}{}
	}
	vehs := make([]string, 0, len(seen))
	for v := range seen {
		vehs = append(vehs, v)
	}
	sort.Strings(vehs)
	n := len(vehs)
	rng := rand.New(rand.NewSource(seed))
	rng.Shuffle(n, func(i, j int) { vehs[i], vehs[j] = vehs[j], vehs[i] })
	nTrain := int(math.Floor(0.9 * float64(n)))
	train := append([]string(nil), vehs[:nTrain]...)
	test := append([]string(nil), vehs[nTrain:]...)
	sort.Strings(train)
	sort.Strings(test)

	trainSet := make(map[string]struct{}, len(train))
	for _, v := range train {
		trainSet[v] = struct{}{}
	}
	overlap := 0
	for _, v := range test {
		if _, ok := trainSet[v]; ok {
			overlap++
		}
	}
	inTrans := make(map[string]struct{}, 1024)
	for i := range transitions {
		inTrans[transitions[i].VehicleNo] = struct{}{}
	}
	sp := VehicleSplit{
		Seed:                  seed,
		Method:                "vehicles = sorted unique vehicle_no in fixes; shuffled with math/rand NewSource(seed); first floor(0.9*N) train, remainder test",
		VehiclesTotal:         n,
		TrainVehicles:         len(train),
		TestVehicles:          len(test),
		Overlap:               overlap,
		VehiclesInTransitions: len(inTrans),
		Train:                 train,
		Test:                  test,
	}
	for v := range inTrans {
		if _, ok := trainSet[v]; ok {
			sp.TrainWithTransitions++
		} else {
			sp.TestWithTransitions++
		}
	}
	return sp
}

// VehicleSet returns a lookup set of vehicle numbers.
func VehicleSet(vehicles []string) map[string]struct{} {
	m := make(map[string]struct{}, len(vehicles))
	for _, v := range vehicles {
		m[v] = struct{}{}
	}
	return m
}

// FilterByVehicles keeps transitions whose vehicle is in set, preserving order.
func FilterByVehicles(kept []Transition, set map[string]struct{}) []Transition {
	out := make([]Transition, 0, len(kept))
	for i := range kept {
		if _, ok := set[kept[i].VehicleNo]; ok {
			out = append(out, kept[i])
		}
	}
	return out
}
