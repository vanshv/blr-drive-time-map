package matcher

import (
	"fmt"
	"math"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"

	"blr-drive-time-map/core/graph"
)

type vehiclePings struct {
	name  string
	pings []Ping
}

type activeSegment struct {
	pingIdx []int
	bp      [][]uint8 // bp[j-1][state at j] = best state at j-1
	scores  []float64 // Viterbi log scores at the last ping
}

// Match runs candidate generation, Viterbi matching and usable-transition
// extraction for all vehicles. Ping.Time (parsed gps_time) is the time axis
// everywhere. Results are deterministic: vehicles are sorted by vehicle_no and
// pings by gps_time, fetched_at, then input order (stable).
func Match(g *graph.Graph, pings []Ping, params Params) (*Result, error) {
	if g == nil {
		return nil, fmt.Errorf("matcher: nil graph")
	}
	if err := params.Validate(); err != nil {
		return nil, err
	}
	data, err := buildGraphData(g)
	if err != nil {
		return nil, err
	}
	idx := buildEdgeIndex(g, data)
	reach := buildReachability(data)
	cache := newRouteCache()

	groups := groupPings(pings)
	results := make([]VehicleResult, len(groups))
	errs := make([]error, len(groups))
	if len(groups) == 0 {
		return &Result{}, nil
	}

	workers := runtime.GOMAXPROCS(0)
	if workers < 1 {
		workers = 1
	}
	if workers > len(groups) {
		workers = len(groups)
	}
	var next atomic.Int64
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			qw := newQueryWorkspace(idx)
			rt := newRouter(data, cache, reach)
			for {
				i := int(next.Add(1) - 1)
				if i >= len(groups) {
					return
				}
				results[i], errs[i] = matchVehicle(groups[i], rt, qw, g, params)
			}
		}()
	}
	wg.Wait()
	for i, e := range errs {
		if e != nil {
			return nil, fmt.Errorf("%s: %w", groups[i].name, e)
		}
	}

	res := &Result{Vehicles: results, ctx: &sampleContext{data: data, idx: idx, cache: cache, reach: reach}}
	totalFixes := 0
	totalTrans := 0
	for i := range results {
		totalFixes += len(results[i].Fixes)
		totalTrans += len(results[i].Transitions)
	}
	res.Fixes = make([]Fix, 0, totalFixes)
	res.Transitions = make([]Transition, 0, totalTrans)
	for i := range results {
		res.Fixes = append(res.Fixes, results[i].Fixes...)
		res.Transitions = append(res.Transitions, results[i].Transitions...)
	}
	sortResults(res)
	return res, nil
}

// sortResults enforces deterministic row ordering. The final tie-break is the
// stable creation order, which follows the ping tie-break (gps_time,
// fetched_at, original input order).
func sortResults(res *Result) {
	sort.SliceStable(res.Fixes, func(i, j int) bool {
		a, b := res.Fixes[i], res.Fixes[j]
		if a.VehicleNo != b.VehicleNo {
			return a.VehicleNo < b.VehicleNo
		}
		if !a.Time.Equal(b.Time) {
			return a.Time.Before(b.Time)
		}
		if a.T != b.T {
			return a.T < b.T
		}
		return a.ChainIndex < b.ChainIndex
	})
	sort.SliceStable(res.Transitions, func(i, j int) bool {
		a, b := res.Transitions[i], res.Transitions[j]
		if a.VehicleNo != b.VehicleNo {
			return a.VehicleNo < b.VehicleNo
		}
		if !a.Time0.Equal(b.Time0) {
			return a.Time0.Before(b.Time0)
		}
		if a.T0 != b.T0 {
			return a.T0 < b.T0
		}
		if !a.Time1.Equal(b.Time1) {
			return a.Time1.Before(b.Time1)
		}
		if a.T1 != b.T1 {
			return a.T1 < b.T1
		}
		if a.FromEdge != b.FromEdge {
			return a.FromEdge < b.FromEdge
		}
		if a.FromFrac != b.FromFrac {
			return a.FromFrac < b.FromFrac
		}
		if a.ToEdge != b.ToEdge {
			return a.ToEdge < b.ToEdge
		}
		return a.ToFrac < b.ToFrac
	})
}

func groupPings(pings []Ping) []vehiclePings {
	m := make(map[string][]Ping, 1024)
	for _, p := range pings {
		m[p.VehicleNo] = append(m[p.VehicleNo], p)
	}
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]vehiclePings, len(names))
	for i, name := range names {
		ps := m[name]
		sort.SliceStable(ps, func(a, b int) bool { return pingLess(ps[a], ps[b]) })
		out[i] = vehiclePings{name: name, pings: ps}
	}
	return out
}

func matchVehicle(vp vehiclePings, rt *router, qw *queryWorkspace, g *graph.Graph, params Params) (VehicleResult, error) {
	pings := vp.pings
	n := len(pings)
	vr := VehicleResult{VehicleNo: vp.name, PingsTotal: n}
	if n == 0 {
		return vr, nil
	}

	// Candidate lists stored flat: ping i uses flat[off[i]:off[i+1]].
	flat := make([]Candidate, 0, n*params.MaxCandidates)
	off := make([]int, n+1)
	hits := make([]Candidate, 0, 64)
	for i := range pings {
		off[i] = len(flat)
		hits = qw.candidates(pings[i].Lat, pings[i].Lon, params.CandidateRadiusM, hits)
		if len(hits) > 1 {
			sort.Slice(hits, func(a, b int) bool {
				if hits[a].DistM != hits[b].DistM {
					return hits[a].DistM < hits[b].DistM
				}
				return hits[a].Edge < hits[b].Edge
			})
		}
		k := len(hits)
		if k > params.MaxCandidates {
			k = params.MaxCandidates
		}
		if k > 0 {
			flat = append(flat, hits[:k]...)
			vr.PingsWithCandidates++
		} else {
			vr.PingsNoCandidate++
		}
		off[i+1] = len(flat)
	}
	candsOf := func(i int) []Candidate { return flat[off[i]:off[i+1]] }

	// Pair-level reasons that do not depend on Viterbi routing.
	for i := 1; i < n; i++ {
		c0, c1 := candsOf(i-1), candsOf(i)
		if len(c0) == 0 || len(c1) == 0 {
			vr.Dropped.NoCandidate++
			continue
		}
		dt := pings[i].Time.Sub(pings[i-1].Time).Seconds()
		if dt > 300 {
			vr.Dropped.GapGt300++
		} else if dt < 20 {
			vr.Dropped.DtLt20++
		}
	}

	emission := func(c Candidate) float64 {
		z := c.DistM / params.SigmaM
		return -0.5 * z * z
	}

	var seg activeSegment
	chainIdx := 0
	startSeg := func(i int) {
		cs := candsOf(i)
		scores := make([]float64, len(cs))
		for k := range cs {
			scores[k] = emission(cs[k])
		}
		seg = activeSegment{pingIdx: []int{i}, scores: scores}
	}

	finalize := func() error {
		if len(seg.pingIdx) == 0 {
			return nil
		}
		m := len(seg.pingIdx)
		chosen := make([]int, m)
		bestState := 0
		bestScore := seg.scores[0]
		for k := 1; k < len(seg.scores); k++ {
			if seg.scores[k] > bestScore {
				bestScore = seg.scores[k]
				bestState = k
			}
		}
		chosen[m-1] = bestState
		for j := m - 1; j >= 1; j-- {
			chosen[j-1] = int(seg.bp[j-1][chosen[j]])
		}

		chainID := fmt.Sprintf("%s:%d", vp.name, chainIdx)
		chain := Chain{
			ID:        chainID,
			VehicleNo: vp.name,
			Index:     chainIdx,
			Fixes:     make([]Fix, m),
		}
		for j, pi := range seg.pingIdx {
			c := candsOf(pi)[chosen[j]]
			p := pings[pi]
			chain.Fixes[j] = Fix{
				VehicleNo:  vp.name,
				T:          formatGPSTime(p.Time),
				Lat:        p.Lat,
				Lon:        p.Lon,
				Edge:       c.Edge,
				Frac:       c.Frac,
				SnapM:      c.DistM,
				ChainID:    chainID,
				Time:       p.Time,
				ProjLat:    c.ProjLat,
				ProjLon:    c.ProjLon,
				ChainIndex: chainIdx,
			}
		}

		for j := 1; j < m; j++ {
			f0, f1 := chain.Fixes[j-1], chain.Fixes[j]
			dt := f1.Time.Sub(f0.Time).Seconds()
			if dt < 20 || dt > 300 {
				continue
			}
			rd := rt.routeDistance(f0.Edge, f0.Frac, f1.Edge, f1.Frac)
			if math.IsInf(rd, 1) || math.IsNaN(rd) {
				return fmt.Errorf("chosen transition has no route at %s -> %s", f0.T, f1.T)
			}
			if rd < 60 {
				vr.Dropped.RouteLt60++
				continue
			}
			portions, lengthM, err := rt.buildRoute(f0.Edge, f0.Frac, f1.Edge, f1.Frac)
			if err != nil {
				return err
			}
			if lengthM < 60 {
				vr.Dropped.RouteLt60++
				continue
			}
			straight := graph.HaversineMeters(f0.Lat, f0.Lon, f1.Lat, f1.Lon)
			if straight <= 0 {
				vr.Dropped.StraightZero++
				continue
			}
			edges := make([]EdgeUse, len(portions))
			for k, p := range portions {
				edges[k] = EdgeUse{ID: p.Edge, Class: g.EdgeClass(p.Edge), LengthM: p.LengthM}
			}
			vr.Transitions = append(vr.Transitions, Transition{
				VehicleNo:     vp.name,
				T0:            formatGPSTime(f0.Time),
				T1:            formatGPSTime(f1.Time),
				DtS:           dt,
				ImpliedKPH:    lengthM / dt * 3.6,
				LengthM:       lengthM,
				StraightM:     straight,
				RouteStraight: lengthM / straight,
				FromEdge:      f0.Edge,
				FromFrac:      f0.Frac,
				ToEdge:        f1.Edge,
				ToFrac:        f1.Frac,
				Edges:         edges,
				NEdges:        len(edges),
				JunctionCount: len(edges) - 1,
				Time0:         f0.Time,
				Time1:         f1.Time,
			})
		}

		vr.Chains = append(vr.Chains, chain)
		vr.Fixes = append(vr.Fixes, chain.Fixes...)
		chainIdx++
		seg = activeSegment{}
		return nil
	}

	for i := 0; i < n; i++ {
		cs := candsOf(i)
		if len(cs) == 0 {
			if err := finalize(); err != nil {
				return vr, err
			}
			continue
		}
		if len(seg.pingIdx) == 0 {
			startSeg(i)
			continue
		}
		prevIdx := seg.pingIdx[len(seg.pingIdx)-1]
		dt := pings[i].Time.Sub(pings[prevIdx].Time).Seconds()
		if dt > 300 {
			if err := finalize(); err != nil {
				return vr, err
			}
			startSeg(i)
			continue
		}

		cPrev := candsOf(prevIdx)
		cCur := cs
		straight := graph.HaversineMeters(pings[prevIdx].Lat, pings[prevIdx].Lon, pings[i].Lat, pings[i].Lon)
		curScores := make([]float64, len(cCur))
		bp := make([]uint8, len(cCur))
		anyFinite := false
		for b := range cCur {
			best := math.Inf(-1)
			bestA := 0
			em := emission(cCur[b])
			for a := range cPrev {
				ps := seg.scores[a]
				if math.IsInf(ps, -1) || math.IsNaN(ps) {
					continue
				}
				rd := rt.routeDistance(cPrev[a].Edge, cPrev[a].Frac, cCur[b].Edge, cCur[b].Frac)
				if math.IsInf(rd, 1) || math.IsNaN(rd) {
					continue
				}
				sc := ps - math.Abs(rd-straight)/params.BetaM + em
				if sc > best {
					best = sc
					bestA = a
				}
			}
			if math.IsInf(best, -1) {
				curScores[b] = math.Inf(-1)
			} else {
				curScores[b] = best
				bp[b] = uint8(bestA)
				anyFinite = true
			}
		}
		if !anyFinite {
			if dt >= 20 {
				vr.Dropped.NoRoute++
			}
			if err := finalize(); err != nil {
				return vr, err
			}
			startSeg(i)
			continue
		}
		seg.pingIdx = append(seg.pingIdx, i)
		seg.bp = append(seg.bp, bp)
		seg.scores = curScores
	}
	if err := finalize(); err != nil {
		return vr, err
	}
	return vr, nil
}
