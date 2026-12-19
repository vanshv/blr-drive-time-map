// Package matcher implements Newson & Krumm (2009) hidden Markov map matching
// for GPS pings on the compact Bengaluru road graph.
//
// Standard library only. The package is safe for concurrent use of the
// immutable graph and index; matching parallelises across vehicles while
// producing deterministic results.
package matcher

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"time"
)

// Params are the HMM and candidate-generation parameters.
type Params struct {
	SigmaM           float64 `json:"sigma_m"`
	BetaM            float64 `json:"beta_m"`
	CandidateRadiusM float64 `json:"candidate_radius_m"`
	MaxCandidates    int     `json:"max_candidates"`
}

// DefaultParams returns sigma 15 m, beta 30 m, radius 100 m, top 6 candidates.
func DefaultParams() Params {
	return Params{SigmaM: 15, BetaM: 30, CandidateRadiusM: 100, MaxCandidates: 6}
}

// Validate checks that the parameters are usable.
func (p Params) Validate() error {
	if !(p.SigmaM > 0) || math.IsInf(p.SigmaM, 0) || math.IsNaN(p.SigmaM) {
		return fmt.Errorf("invalid sigma_m %v", p.SigmaM)
	}
	if !(p.BetaM > 0) || math.IsInf(p.BetaM, 0) || math.IsNaN(p.BetaM) {
		return fmt.Errorf("invalid beta_m %v", p.BetaM)
	}
	if !(p.CandidateRadiusM > 0) || math.IsInf(p.CandidateRadiusM, 0) || math.IsNaN(p.CandidateRadiusM) {
		return fmt.Errorf("invalid candidate_radius_m %v", p.CandidateRadiusM)
	}
	if p.MaxCandidates <= 0 {
		return fmt.Errorf("invalid max_candidates %d", p.MaxCandidates)
	}
	return nil
}

const (
	gpsTimeLayout = "02-01-2006 15:04:05"
	timeSourceGPS = "gps_time"
)

// istZone is the fixed India Standard Time offset used by gps_time.
var istZone = time.FixedZone("IST", 5*60*60+30*60)

// Ping is one cleaned GPS observation. Time is the parsed gps_time in IST
// (+05:30), which is the time axis used for sorting, chain splitting and
// travel-time observations. FetchedAt is kept only as a deterministic
// tie-break between pings with equal gps_time.
type Ping struct {
	VehicleNo string
	FetchedAt string
	Time      time.Time
	Lat       float64
	Lon       float64

	fetchedTime time.Time
}

type rawPing struct {
	VehicleNo string  `json:"vehicle_no"`
	Lat       float64 `json:"lat"`
	Lon       float64 `json:"lon"`
	FetchedAt string  `json:"fetched_at"`
	GPSTime   string  `json:"gps_time"`
}

// formatGPSTime renders a parsed gps_time as RFC3339 in IST (+05:30).
func formatGPSTime(t time.Time) string {
	return t.In(istZone).Format(time.RFC3339)
}

// LoadPings reads the gzipped JSONL ping file. Every line must carry
// vehicle_no, fetched_at (RFC3339), gps_time (DD-MM-YYYY HH:MM:SS in +05:30),
// lat and lon. The returned slice is sorted by vehicle_no, then gps_time, then
// fetched_at, then original input line order.
func LoadPings(path string) ([]Ping, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	defer zr.Close()
	pings, err := ParsePings(zr)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return pings, nil
}

// ParsePings decodes uncompressed JSONL pings from r and returns them sorted by
// vehicle_no, gps_time, fetched_at, then original input line order. gps_time
// must be present and formatted as DD-MM-YYYY HH:MM:SS in IST (+05:30).
func ParsePings(r io.Reader) ([]Ping, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	pings := make([]Ping, 0, 1<<18)
	line := 0
	for sc.Scan() {
		line++
		raw := sc.Bytes()
		if len(raw) == 0 {
			continue
		}
		var rp rawPing
		if err := json.Unmarshal(raw, &rp); err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		if rp.VehicleNo == "" {
			return nil, fmt.Errorf("line %d: missing vehicle_no", line)
		}
		if rp.GPSTime == "" {
			return nil, fmt.Errorf("line %d: missing gps_time", line)
		}
		if rp.FetchedAt == "" {
			return nil, fmt.Errorf("line %d: missing fetched_at", line)
		}
		if math.IsNaN(rp.Lat) || math.IsInf(rp.Lat, 0) || math.IsNaN(rp.Lon) || math.IsInf(rp.Lon, 0) {
			return nil, fmt.Errorf("line %d: non-finite coordinates", line)
		}
		t, err := time.ParseInLocation(gpsTimeLayout, rp.GPSTime, istZone)
		if err != nil {
			return nil, fmt.Errorf("line %d: gps_time %q (want DD-MM-YYYY HH:MM:SS in +05:30): %w", line, rp.GPSTime, err)
		}
		ft, err := time.Parse(time.RFC3339Nano, rp.FetchedAt)
		if err != nil {
			return nil, fmt.Errorf("line %d: fetched_at: %w", line, err)
		}
		pings = append(pings, Ping{
			VehicleNo:   rp.VehicleNo,
			FetchedAt:   rp.FetchedAt,
			Time:        t,
			Lat:         rp.Lat,
			Lon:         rp.Lon,
			fetchedTime: ft,
		})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(pings, func(i, j int) bool {
		return pingLess(pings[i], pings[j])
	})
	return pings, nil
}

// pingLess orders pings by vehicle_no, gps_time, fetched_at, then the order in
// which the caller supplied them (sort.SliceStable preserves that final tie).
func pingLess(a, b Ping) bool {
	if a.VehicleNo != b.VehicleNo {
		return a.VehicleNo < b.VehicleNo
	}
	if !a.Time.Equal(b.Time) {
		return a.Time.Before(b.Time)
	}
	if !a.fetchedTime.Equal(b.fetchedTime) {
		return a.fetchedTime.Before(b.fetchedTime)
	}
	if a.fetchedTime.IsZero() && b.fetchedTime.IsZero() {
		return a.FetchedAt < b.FetchedAt
	}
	return false
}

// Candidate is one edge state for a ping.
type Candidate struct {
	Edge    int
	Frac    float64
	DistM   float64
	ProjLat float64
	ProjLon float64
}

// Fix is one matched ping. The JSON fields are the fixes.jsonl.gz row schema.
type Fix struct {
	VehicleNo  string    `json:"vehicle_no"`
	T          string    `json:"t"`
	Lat        float64   `json:"lat"`
	Lon        float64   `json:"lon"`
	Edge       int       `json:"edge"`
	Frac       float64   `json:"frac"`
	SnapM      float64   `json:"snap_m"`
	ChainID    string    `json:"chain_id"`
	Time       time.Time `json:"-"`
	ProjLat    float64   `json:"-"`
	ProjLon    float64   `json:"-"`
	ChainIndex int       `json:"-"`
}

// Chain is a contiguous matched chain for one vehicle.
type Chain struct {
	ID        string
	VehicleNo string
	Index     int
	Fixes     []Fix
}

// EdgeUse is one traversed edge portion of an emitted transition.
type EdgeUse struct {
	ID      int     `json:"id"`
	Class   string  `json:"class"`
	LengthM float64 `json:"length_m"`
}

// Transition is one usable matched transition (row schema of transitions.jsonl.gz).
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

// Dropped counts consecutive-ping pairs not emitted, partitioned by reason.
type Dropped struct {
	GapGt300     int `json:"gap_gt_300"`
	DtLt20       int `json:"dt_lt_20"`
	RouteLt60    int `json:"route_lt_60"`
	NoRoute      int `json:"no_route"`
	NoCandidate  int `json:"no_candidate"`
	StraightZero int `json:"straight_zero"`
}

// VehicleResult is all matching output for one vehicle.
type VehicleResult struct {
	VehicleNo           string
	PingsTotal          int
	PingsWithCandidates int
	PingsNoCandidate    int
	Chains              []Chain
	Fixes               []Fix
	Transitions         []Transition
	Dropped             Dropped
}

// Result is the deterministic matching output over all vehicles.
type Result struct {
	Vehicles    []VehicleResult
	Fixes       []Fix        // sorted (vehicle_no, t)
	Transitions []Transition // sorted (vehicle_no, t0)
	ctx         *sampleContext
}

// Report is data/matched/report.json.
type Report struct {
	PingsTotal          int     `json:"pings_total"`
	PingsWithCandidates int     `json:"pings_with_candidates"`
	PingsNoCandidate    int     `json:"pings_no_candidate"`
	PingsMatched        int     `json:"pings_matched"`
	Fixes               int     `json:"fixes"`
	MatchRate           float64 `json:"match_rate"`
	MedianSnapM         float64 `json:"median_snap_m"`
	P90SnapM            float64 `json:"p90_snap_m"`
	RouteStraightMedian float64 `json:"route_straight_median"`
	RouteStraightP90    float64 `json:"route_straight_p90"`
	Transitions         int     `json:"transitions"`
	Vehicles            int     `json:"vehicles"`
	Chains              int     `json:"chains"`
	Dropped             Dropped `json:"dropped"`
	TransitionsDtLe0    int     `json:"transitions_dt_le_0"`
	Parameters          Params  `json:"parameters"`
	TimeSource          string  `json:"time_source"`
	RuntimeSeconds      float64 `json:"runtime_seconds"`
}

// Summarize computes the report metrics for a completed match.
func Summarize(res *Result, params Params, runtimeSeconds float64) Report {
	rep := Report{
		PingsTotal:     len(res.Fixes), // overwritten below from vehicle totals
		Transitions:    len(res.Transitions),
		Vehicles:       len(res.Vehicles),
		Parameters:     params,
		TimeSource:     timeSourceGPS,
		RuntimeSeconds: runtimeSeconds,
	}
	rep.PingsTotal = 0
	rep.PingsWithCandidates = 0
	rep.PingsNoCandidate = 0
	snaps := make([]float64, 0, len(res.Fixes))
	for _, vr := range res.Vehicles {
		rep.PingsTotal += vr.PingsTotal
		rep.PingsWithCandidates += vr.PingsWithCandidates
		rep.PingsNoCandidate += vr.PingsNoCandidate
		rep.Chains += len(vr.Chains)
		rep.Dropped.GapGt300 += vr.Dropped.GapGt300
		rep.Dropped.DtLt20 += vr.Dropped.DtLt20
		rep.Dropped.RouteLt60 += vr.Dropped.RouteLt60
		rep.Dropped.NoRoute += vr.Dropped.NoRoute
		rep.Dropped.NoCandidate += vr.Dropped.NoCandidate
		rep.Dropped.StraightZero += vr.Dropped.StraightZero
	}
	rep.Fixes = len(res.Fixes)
	rep.PingsMatched = len(res.Fixes)
	if rep.PingsTotal > 0 {
		rep.MatchRate = float64(rep.PingsMatched) / float64(rep.PingsTotal)
	}
	for _, f := range res.Fixes {
		snaps = append(snaps, f.SnapM)
	}
	rep.MedianSnapM = percentile(snaps, 0.5)
	rep.P90SnapM = percentile(snaps, 0.9)
	ratios := make([]float64, 0, len(res.Transitions))
	for _, tr := range res.Transitions {
		ratios = append(ratios, tr.RouteStraight)
		if tr.DtS <= 0 {
			rep.TransitionsDtLe0++
		}
	}
	rep.RouteStraightMedian = percentile(ratios, 0.5)
	rep.RouteStraightP90 = percentile(ratios, 0.9)
	return rep
}

// percentile sorts a copy of vals and uses linear interpolation between the
// two closest ranks. Returns 0 for an empty slice.
func percentile(vals []float64, p float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	a := append([]float64(nil), vals...)
	sort.Float64s(a)
	if p <= 0 {
		return a[0]
	}
	if p >= 1 {
		return a[len(a)-1]
	}
	rank := p * float64(len(a)-1)
	lo := int(math.Floor(rank))
	hi := lo + 1
	if hi >= len(a) {
		return a[len(a)-1]
	}
	frac := rank - float64(lo)
	return a[lo] + (a[hi]-a[lo])*frac
}

// Gates is the contract pass/fail result for the report.
func Gates(rep Report) (ok bool, failures []string) {
	check := func(cond bool, msg string) {
		if !cond {
			failures = append(failures, msg)
		}
	}
	finite := func(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
	check(finite(rep.MatchRate) && rep.MatchRate >= 0.90, fmt.Sprintf("match_rate %.6f < 0.90", rep.MatchRate))
	check(finite(rep.MedianSnapM) && rep.MedianSnapM <= 20, fmt.Sprintf("median_snap_m %.3f > 20", rep.MedianSnapM))
	check(finite(rep.RouteStraightMedian) && rep.RouteStraightMedian <= 1.35, fmt.Sprintf("route_straight_median %.3f > 1.35", rep.RouteStraightMedian))
	check(finite(rep.RouteStraightP90) && rep.RouteStraightP90 <= 2.5, fmt.Sprintf("route_straight_p90 %.3f > 2.5", rep.RouteStraightP90))
	check(rep.Transitions >= 100000, fmt.Sprintf("transitions %d < 100000", rep.Transitions))
	check(rep.TransitionsDtLe0 == 0, fmt.Sprintf("transitions_dt_le_0 %d != 0", rep.TransitionsDtLe0))
	check(rep.Fixes == rep.PingsMatched, fmt.Sprintf("fixes %d != pings_matched %d", rep.Fixes, rep.PingsMatched))
	return len(failures) == 0, failures
}
