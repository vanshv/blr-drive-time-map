package model

import (
	"fmt"

	"blr-drive-time-map/core/graph"
)

// HygieneFromFilter builds the data-hygiene block from the teleport filter
// result over the fitting transition set.
func HygieneFromFilter(res FilterResult, fitting []Transition) DataHygiene {
	veh := make(map[string]struct{}, 1024)
	for i := range fitting {
		veh[fitting[i].VehicleNo] = struct{}{}
	}
	pct := 0.0
	if res.Total > 0 {
		pct = 100 * float64(res.Teleports) / float64(res.Total)
	}
	return DataHygiene{
		TransitionsTotal:      res.Total,
		DroppedImpliedKPHGT90: res.Teleports,
		FittingTransitions:    len(fitting),
		TeleportThresholdKPH:  TeleportKPH,
		VehiclesInTransitions: len(veh),
		DroppedPct:            pct,
	}
}

// SampleNodePairs selects up to maxPairs deterministic node pairs from
// transitions for the k-shortest equivalence check: the middle-path endpoints
// target(from_edge) -> source(to_edge) of evenly spaced transitions with
// distinct endpoints.
func SampleNodePairs(c *GraphCache, trans []Transition, maxPairs int) [][2]int {
	if maxPairs <= 0 || len(trans) == 0 {
		return nil
	}
	var pairs [][2]int
	seen := make(map[[2]int]struct{})
	step := len(trans) / (maxPairs * 2)
	if step < 1 {
		step = 1
	}
	for i := 0; i < len(trans) && len(pairs) < maxPairs; i += step {
		t := &trans[i]
		if t.FromEdge < 0 || t.FromEdge >= c.M || t.ToEdge < 0 || t.ToEdge >= c.M {
			continue
		}
		u := int(c.Targets[t.FromEdge])
		v := int(c.EdgeSource[t.ToEdge])
		if u == v {
			continue
		}
		p := [2]int{u, v}
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		pairs = append(pairs, p)
	}
	return pairs
}

// SharedFitInput configures one end-to-end fit via the shared code path used
// by both cmd/estimate and cmd/validate.
type SharedFitInput struct {
	Cache          *GraphCache
	Transitions    []Transition // teleport-filtered fitting transitions
	Hygiene        DataHygiene
	Vehicles       int
	FittedOn       string
	SplitSeed      int
	Workers        int
	KShortestPairs int
}

// SharedFitOutput is the complete result of the shared fit.
type SharedFitOutput struct {
	Candidates     [][]Candidate
	Obs            []Observation
	Fit            *FitResult
	Acc            *FinalAccum
	Model          *Model
	Report         *ModelReport
	CandidateStats CandidateStats
	KShortestCheck KShortestCheck
	InitialCost    *CostTable
}

// SharedFit builds candidate paths under the fixed initial cost table, runs
// the 20-iteration EM, accumulates final allocations, checks the private
// k-shortest search against core/graph.KShortestPaths on a deterministic
// sample, and assembles model.json + model_report.json.
func SharedFit(in SharedFitInput) (*SharedFitOutput, error) {
	if in.Cache == nil {
		return nil, fmt.Errorf("model: nil graph cache")
	}
	if len(in.Transitions) == 0 {
		return nil, fmt.Errorf("model: no fitting transitions")
	}
	initCost, err := InitialCostTable(in.Cache)
	if err != nil {
		return nil, err
	}
	alt := BuildLandmarks(in.Cache, initCost, 8)
	cands, cstats, err := BuildAllCandidates(in.Cache, initCost, in.Transitions, in.Workers, alt)
	if err != nil {
		return nil, err
	}
	obs, err := BuildObservations(in.Transitions, cands, in.Cache.ClassNames)
	if err != nil {
		return nil, err
	}
	initial := InitialState()
	fit, err := Fit(obs, initial)
	if err != nil {
		return nil, err
	}
	acc, err := AccumulateFinal(obs, &fit.Final, len(in.Cache.ClassNames))
	if err != nil {
		return nil, err
	}
	// Verify the private workspace-reusing k-shortest search against
	// core/graph.KShortestPaths on a deterministic sample of node pairs.
	ws := NewWorkspace(in.Cache)
	pairs := SampleNodePairs(in.Cache, in.Transitions, in.KShortestPairs)
	kchk := VerifyKShortest(ws, in.Cache, initCost, pairs, MaxCandidates)
	m, rep, err := BuildModel(ModelBuildInput{
		ClassNames:   in.Cache.ClassNames,
		DefaultClass: DefaultClass,
		FittedOn:     in.FittedOn,
		SplitSeed:    in.SplitSeed,
		Vehicles:     in.Vehicles,
		Hygiene:      in.Hygiene,
		Candidates:   cstats,
		KShortest:    kchk,
		Fit:          fit,
		Acc:          acc,
	})
	if err != nil {
		return nil, err
	}
	return &SharedFitOutput{
		Candidates:     cands,
		Obs:            obs,
		Fit:            fit,
		Acc:            acc,
		Model:          m,
		Report:         rep,
		CandidateStats: cstats,
		KShortestCheck: kchk,
		InitialCost:    initCost,
	}, nil
}

// DistinctVehicles counts distinct vehicle_no values in transitions.
func DistinctVehicles(trans []Transition) int {
	seen := make(map[string]struct{}, 1024)
	for i := range trans {
		seen[trans[i].VehicleNo] = struct{}{}
	}
	return len(seen)
}

// KeepGraph is a compile-time anchor documenting the graph type dependency of
// FitSharedInput's cache; no runtime effect.
var _ *graph.Graph
