package model

import (
	"fmt"
	"math"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// Portion is one traversed edge portion of a candidate path: the edge ID,
// its graph class index, and the traversed length in metres (a partial first
// or last edge portion carries its clipped length).
type Portion struct {
	Edge  int32
	Class uint16
	Len   float64
}

// Candidate is one candidate path for a transition.
type Candidate struct {
	Portions []Portion
	Matched  bool
	Locked   bool
}

// PortionKey identifies an edge-sequence of portions.
func PortionKey(portions []Portion) string {
	var b strings.Builder
	for i, p := range portions {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Itoa(int(p.Edge)))
	}
	return b.String()
}

// PortionsCost returns the expected travel time of a candidate path under
// cost: sum over portions of length*sec_per_m(class) + junction_s.
func PortionsCost(cost *CostTable, portions []Portion) float64 {
	total := 0.0
	for i := range portions {
		total += portions[i].Len*cost.SecPerM[portions[i].Class] + cost.JunctionS
	}
	return total
}

// InitialCostTable builds the fixed initial cost table used for candidate
// generation: fast 45 / arterial 28 / local 15 km/h, 14 s per junction unit.
func InitialCostTable(c *GraphCache) (*CostTable, error) {
	rates := make(map[string]float64, len(c.ClassNames))
	for _, name := range c.ClassNames {
		rates[name] = 3.6 / InitialSpeedKPH(GroupOf(name))
	}
	return c.BuildCostTable(rates, 3.6/InitSpeedLocalKPH, InitJunctionS)
}

func clampFrac(f float64) float64 {
	if f < 0 {
		return 0
	}
	if f > 1 {
		return 1
	}
	return f
}

// preparedTransition holds validated endpoint data and the matched path
// portions of one transition.
type preparedTransition struct {
	e0, e1     int
	f0, f1     float64
	sameFwd    bool
	matched    []Portion
	matchedKey string
}

func prepareTransition(c *GraphCache, t *Transition) (*preparedTransition, error) {
	e0, e1 := t.FromEdge, t.ToEdge
	if e0 < 0 || e0 >= c.M || e1 < 0 || e1 >= c.M {
		return nil, fmt.Errorf("transition edges out of range (%d -> %d)", e0, e1)
	}
	f0, f1 := clampFrac(t.FromFrac), clampFrac(t.ToFrac)
	if math.IsNaN(f0) || math.IsNaN(f1) {
		return nil, fmt.Errorf("non-finite transition fractions")
	}
	matched := make([]Portion, 0, len(t.Edges))
	for _, eu := range t.Edges {
		if eu.ID < 0 || eu.ID >= c.M {
			return nil, fmt.Errorf("matched edge %d out of range", eu.ID)
		}
		matched = append(matched, Portion{Edge: int32(eu.ID), Class: c.EdgeClass[eu.ID], Len: eu.LengthM})
	}
	return &preparedTransition{
		e0: e0, e1: e1, f0: f0, f1: f1,
		sameFwd:    e0 == e1 && f1 >= f0,
		matched:    matched,
		matchedKey: PortionKey(matched),
	}, nil
}

// assembleCandidates builds the candidate list of one transition from
// precomputed path edge sequences. For sameForward transitions paths are loop
// alternatives target(e0)->source(e0); otherwise paths are middle paths
// target(e0)->source(e1) (a single empty path for the trivial u==v case).
func assembleCandidates(c *GraphCache, cost *CostTable, p *preparedTransition, paths [][]int32, sameForward bool) []Candidate {
	L0, L1 := c.EdgeLen[p.e0], c.EdgeLen[p.e1]
	cls0, cls1 := c.EdgeClass[p.e0], c.EdgeClass[p.e1]
	var cands []Candidate
	if sameForward {
		cands = append(cands, Candidate{Portions: []Portion{{Edge: int32(p.e0), Class: cls0, Len: (p.f1 - p.f0) * L0}}})
		if len(paths) > MaxCandidates-1 {
			paths = paths[:MaxCandidates-1]
		}
		for _, mid := range paths {
			portions := make([]Portion, 0, len(mid)+2)
			portions = append(portions, Portion{Edge: int32(p.e0), Class: cls0, Len: (1 - p.f0) * L0})
			for _, e := range mid {
				portions = append(portions, Portion{Edge: e, Class: c.EdgeClass[e], Len: c.EdgeLen[e]})
			}
			portions = append(portions, Portion{Edge: int32(p.e1), Class: cls1, Len: p.f1 * L1})
			cands = append(cands, Candidate{Portions: portions})
		}
	} else {
		for _, mid := range paths {
			portions := make([]Portion, 0, len(mid)+2)
			portions = append(portions, Portion{Edge: int32(p.e0), Class: cls0, Len: (1 - p.f0) * L0})
			for _, e := range mid {
				portions = append(portions, Portion{Edge: e, Class: c.EdgeClass[e], Len: c.EdgeLen[e]})
			}
			portions = append(portions, Portion{Edge: int32(p.e1), Class: cls1, Len: p.f1 * L1})
			cands = append(cands, Candidate{Portions: portions})
		}
	}

	foundMatched := false
	for i := range cands {
		if PortionKey(cands[i].Portions) == p.matchedKey {
			cands[i].Matched = true
			foundMatched = true
		}
	}
	if !foundMatched {
		mc := Candidate{Portions: p.matched, Matched: true}
		if len(cands) >= MaxCandidates {
			cands[len(cands)-1] = mc
		} else {
			cands = append(cands, mc)
		}
	}
	if len(cands) == 0 {
		cands = append(cands, Candidate{Portions: p.matched, Matched: true})
	}

	// Deterministic order: cost ascending, then edge-sequence key.
	type keyed struct {
		cand Candidate
		cost float64
		key  string
	}
	items := make([]keyed, len(cands))
	for i := range cands {
		items[i] = keyed{cand: cands[i], cost: PortionsCost(cost, cands[i].Portions), key: PortionKey(cands[i].Portions)}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].cost != items[j].cost {
			return items[i].cost < items[j].cost
		}
		return items[i].key < items[j].key
	})
	out := make([]Candidate, len(items))
	for i := range items {
		out[i] = items[i].cand
		out[i].Locked = false
	}
	// Paper's 50% gap rule: lock the shortest candidate when it is at least
	// 50% shorter than the second-shortest one; a single candidate is locked.
	if len(items) == 1 {
		out[0].Locked = true
	} else if items[0].cost <= LockGapFraction*items[1].cost {
		out[0].Locked = true
	}
	return out
}

// BuildCandidates constructs the up-to-4 candidate paths for one transition
// under the fixed initial cost table, always includes the matched path,
// applies the paper's 50% gap lock, and sorts candidates by initial cost.
func BuildCandidates(ws *Workspace, c *GraphCache, cost *CostTable, t *Transition) ([]Candidate, error) {
	p, err := prepareTransition(c, t)
	if err != nil {
		return nil, err
	}
	var paths [][]int32
	if p.sameFwd {
		paths = ws.KShortest(int(c.Targets[p.e0]), int(c.EdgeSource[p.e0]), MaxCandidates-1, cost)
	} else {
		u := int(c.Targets[p.e0])
		v := int(c.EdgeSource[p.e1])
		if u == v {
			paths = [][]int32{{}}
		} else {
			paths = ws.KShortest(u, v, MaxCandidates, cost)
		}
	}
	return assembleCandidates(c, cost, p, paths, p.sameFwd), nil
}

// CandidateStats summarizes candidate generation for the report.
type CandidateStats struct {
	Observations        int            `json:"observations"`
	WithCandidates      int            `json:"observations_with_candidates"`
	SingleCandidate     int            `json:"observations_single_candidate"`
	Locked              int            `json:"observations_locked"`
	Latent              int            `json:"observations_latent"`
	LockedToMatched     int            `json:"locked_to_matched"`
	LockedToOther       int            `json:"locked_to_non_matched"`
	MatchedIncluded     int            `json:"observations_with_matched_path"`
	FallbackMatchedOnly int            `json:"observations_fallback_matched_only"`
	TotalPaths          int            `json:"total_candidate_paths"`
	Histogram           map[string]int `json:"candidate_count_histogram"`
	MeanCandidates      float64        `json:"mean_candidates_per_observation"`
	UniqueMiddlePairs   int            `json:"unique_middle_endpoint_pairs"`
	UniqueLoopPairs     int            `json:"unique_loop_endpoint_pairs"`
	KShortestTasks      int            `json:"kshortest_tasks"`
}

// BuildAllCandidates generates candidate paths for all transitions in
// parallel using the optional ALT landmark table (which must be built for
// this exact cost table; pass nil to disable). Because many transitions share
// the same middle-path endpoint pair target(from_edge)->source(to_edge), the
// expensive k-shortest searches are memoized per unique endpoint pair
// (separately for same-edge loop pairs) for this fixed initial cost table.
// Results are indexed by transition index and deterministic regardless of
// worker scheduling.
func BuildAllCandidates(c *GraphCache, cost *CostTable, trans []Transition, workers int, alt *LandmarkTable) ([][]Candidate, CandidateStats, error) {
	n := len(trans)
	out := make([][]Candidate, n)
	stats := CandidateStats{Histogram: make(map[string]int)}
	if n == 0 {
		return out, stats, nil
	}
	type pairKey struct{ u, v int32 }
	type task struct {
		key pairKey
		k   int
	}
	tasks := make([]task, 0, n/2)
	taskIdx := make(map[pairKey]int, n/2)
	transTask := make([]int, n)
	transSame := make([]bool, n)
	prepared := make([]*preparedTransition, n)
	uniqueMiddle := make(map[pairKey]struct{})
	uniqueLoop := make(map[pairKey]struct{})
	addTask := func(key pairKey, k int) int {
		if idx, ok := taskIdx[key]; ok {
			if k > tasks[idx].k {
				tasks[idx].k = k
			}
			return idx
		}
		idx := len(tasks)
		tasks = append(tasks, task{key: key, k: k})
		taskIdx[key] = idx
		return idx
	}
	for i := range trans {
		p, err := prepareTransition(c, &trans[i])
		if err != nil {
			return nil, stats, fmt.Errorf("transition %d (%s %s): %w", i, trans[i].VehicleNo, trans[i].T0, err)
		}
		prepared[i] = p
		transSame[i] = p.sameFwd
		if p.sameFwd {
			key := pairKey{u: c.Targets[p.e0], v: c.EdgeSource[p.e0]}
			uniqueLoop[key] = struct{}{}
			transTask[i] = addTask(key, MaxCandidates-1)
		} else {
			u := c.Targets[p.e0]
			v := c.EdgeSource[p.e1]
			if u == v {
				transTask[i] = -1
				continue
			}
			key := pairKey{u: u, v: v}
			uniqueMiddle[key] = struct{}{}
			transTask[i] = addTask(key, MaxCandidates)
		}
	}

	// Compute the unique k-shortest tasks in parallel, results indexed by
	// task (fully deterministic).
	results := make([][][]int32, len(tasks))
	if len(tasks) > 0 {
		if workers < 1 {
			workers = runtime.GOMAXPROCS(0)
		}
		if workers > len(tasks) {
			workers = len(tasks)
		}
		var next atomic.Int64
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ws := NewWorkspace(c)
				ws.SetLandmarks(alt)
				for {
					idx := int(next.Add(1)) - 1
					if idx >= len(tasks) {
						return
					}
					tk := tasks[idx]
					results[idx] = ws.KShortest(int(tk.key.u), int(tk.key.v), tk.k, cost)
				}
			}()
		}
		wg.Wait()
	}

	for i := range trans {
		var paths [][]int32
		if transTask[i] >= 0 {
			paths = results[transTask[i]]
		} else {
			paths = [][]int32{{}}
		}
		out[i] = assembleCandidates(c, cost, prepared[i], paths, transSame[i])
		if len(out[i]) == 0 {
			return nil, stats, fmt.Errorf("transition %d: no candidates", i)
		}
	}
	stats.Observations = n
	stats.UniqueMiddlePairs = len(uniqueMiddle)
	stats.UniqueLoopPairs = len(uniqueLoop)
	stats.KShortestTasks = len(tasks)
	for i := 0; i < n; i++ {
		cands := out[i]
		stats.WithCandidates++
		stats.TotalPaths += len(cands)
		stats.Histogram[strconv.Itoa(len(cands))]++
		if len(cands) == 1 {
			stats.SingleCandidate++
		}
		hasMatched := false
		for j := range cands {
			if cands[j].Matched {
				hasMatched = true
			}
		}
		if hasMatched {
			stats.MatchedIncluded++
		} else {
			stats.FallbackMatchedOnly++
		}
		if cands[0].Locked {
			stats.Locked++
			if cands[0].Matched {
				stats.LockedToMatched++
			} else {
				stats.LockedToOther++
			}
		} else {
			stats.Latent++
		}
	}
	stats.MeanCandidates = float64(stats.TotalPaths) / float64(n)
	return out, stats, nil
}

// KShortestCheck is the result of comparing Workspace.KShortest with
// core/graph.KShortestPaths on sample node pairs.
type KShortestCheck struct {
	Pairs          int      `json:"pairs"`
	K              int      `json:"k"`
	ExactMatches   int      `json:"exact_edge_sequence_matches"`
	CostMatches    int      `json:"cost_sequence_matches"`
	ValidPaths     int      `json:"valid_paths"`
	ReferencePaths int      `json:"reference_paths"`
	Mismatches     []string `json:"mismatches,omitempty"`
}

// VerifyKShortest checks the private k-shortest implementation against
// core/graph.KShortestPaths on the supplied node pairs with the same additive
// costs (length*sec_per_m + junction_s).
func VerifyKShortest(ws *Workspace, c *GraphCache, cost *CostTable, pairs [][2]int, k int) KShortestCheck {
	chk := KShortestCheck{Pairs: len(pairs), K: k}
	refCost := func(e int) float64 {
		return c.EdgeLen[e]*cost.SecPerM[c.EdgeClass[e]] + cost.JunctionS
	}
	for _, p := range pairs {
		u, v := p[0], p[1]
		mine := ws.KShortest(u, v, k, cost)
		ref := c.G.KShortestPaths(u, v, k, refCost)
		chk.ReferencePaths += len(ref)
		for _, edges := range mine {
			ok := true
			cur := u
			nodes := make(map[int]struct{}, len(edges)+1)
			nodes[cur] = struct{}{}
			var sum float64
			for _, e := range edges {
				if int(c.EdgeSource[e]) != cur {
					ok = false
					break
				}
				cur = int(c.Targets[e])
				if _, dup := nodes[cur]; dup {
					ok = false
					break
				}
				nodes[cur] = struct{}{}
				sum += cost.EdgeCost[e]
			}
			if cur != v || (len(edges) == 0 && u != v) {
				ok = false
			}
			if !ok {
				continue
			}
			var refSum float64
			for _, e := range edges {
				refSum += refCost(int(e))
			}
			if math.Abs(refSum-sum) <= 1e-9*math.Max(1, sum) {
				chk.ValidPaths++
			}
		}
		if len(mine) != len(ref) {
			if len(chk.Mismatches) < 10 {
				chk.Mismatches = append(chk.Mismatches, fmt.Sprintf("%d->%d: path count mine=%d ref=%d", u, v, len(mine), len(ref)))
			}
			continue
		}
		exact := true
		costOK := true
		for i := range mine {
			if len(mine[i]) != len(ref[i].Edges) {
				exact = false
				continue
			}
			for j := range mine[i] {
				if int(mine[i][j]) != ref[i].Edges[j] {
					exact = false
				}
			}
		}
		for i := range ref {
			var rc, mc float64
			for _, e := range ref[i].Edges {
				rc += refCost(int(e))
			}
			for _, e := range mine[i] {
				mc += refCost(int(e))
			}
			if math.Abs(rc-mc) > 1e-9*math.Max(1, rc) {
				costOK = false
			}
		}
		if exact {
			chk.ExactMatches++
		} else if len(chk.Mismatches) < 10 {
			chk.Mismatches = append(chk.Mismatches, fmt.Sprintf("%d->%d: edge sequences differ (costs equal=%v)", u, v, costOK))
		}
		if costOK {
			chk.CostMatches++
		}
	}
	return chk
}
