// Command validate performs the T07 held-out validation: a fixed-seed 90/10
// split by vehicle, a refit of the shared model on the train vehicles, and
// evaluation of transition-linked test chains against the old ad-hoc table,
// with literal fixes-only chains reported as a non-gating diagnostic.
//
// For a fresh clone (SPEC T14) that has only data/release/graph.bin.gz and
// data/release/pings.jsonl.gz, it falls back to gunzipping the graph in
// memory and running core/matcher.Match in memory, without writing
// data/matched/.
package main

import (
	"bytes"
	"compress/gzip"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"blr-drive-time-map/core/graph"
	"blr-drive-time-map/core/matcher"
	"blr-drive-time-map/core/model"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "validate: %v\n", err)
		os.Exit(1)
	}
}

func fileExists(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir()
}

func run() error {
	matchedDir := flag.String("matched", "data/matched", "directory containing transitions.jsonl.gz and fixes.jsonl.gz from cmd/mapmatch")
	graphPath := flag.String("graph", "data/release/graph.bin.gz", "release graph (gzip format) for the fresh-clone fallback; also used as the graph override if it exists when matched files are present")
	pingsPath := flag.String("pings", "data/release/pings.jsonl.gz", "release cleaned pings JSONL gzip for the fresh-clone fallback")
	outPath := flag.String("out", "data/validation.json", "output validation JSON")
	workers := flag.Int("workers", 0, "candidate-generation worker goroutines (0 = GOMAXPROCS)")
	kPairs := flag.Int("kshortest-pairs", 20, "number of node pairs used to cross-check k-shortest against core/graph")
	flag.Parse()

	graphFlagSet := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "graph" {
			graphFlagSet = true
		}
	})

	totalStart := time.Now()
	transFile := filepath.Join(*matchedDir, "transitions.jsonl.gz")
	fixesFile := filepath.Join(*matchedDir, "fixes.jsonl.gz")
	useMatched := fileExists(transFile) && fileExists(fixesFile)

	var (
		g           *graph.Graph
		transitions []model.Transition
		fixes       []model.Fix
		input       model.ValidationInput
	)
	if useMatched {
		gp := *graphPath
		if graphFlagSet {
			if !fileExists(gp) {
				return fmt.Errorf("-graph file not found: %s", gp)
			}
		} else if fileExists(*graphPath) {
			// Release graph present: it is the same graph as data/graph.bin.
		} else if fileExists("data/graph.bin") {
			gp = "data/graph.bin"
		} else {
			return fmt.Errorf("matched files found in %s but no graph: %s missing and data/graph.bin missing; pass -graph", *matchedDir, *graphPath)
		}
		var err error
		g, err = loadGraphInMemory(gp)
		if err != nil {
			return err
		}
		transitions, err = model.LoadTransitions(transFile)
		if err != nil {
			return err
		}
		fixes, err = model.LoadFixes(fixesFile)
		if err != nil {
			return err
		}
		input = model.ValidationInput{
			Mode:            "matched_files",
			MatchedDir:      *matchedDir,
			TransitionsFile: transFile,
			FixesFile:       fixesFile,
			GraphSource:     gp,
		}
		fmt.Printf("validate: using matched files from %s (fixes=%d transitions=%d); graph=%s\n", *matchedDir, len(fixes), len(transitions), gp)
	} else {
		if !fileExists(*graphPath) || !fileExists(*pingsPath) {
			var missing []string
			if !fileExists(*graphPath) {
				missing = append(missing, "graph "+*graphPath)
			}
			if !fileExists(*pingsPath) {
				missing = append(missing, "pings "+*pingsPath)
			}
			return fmt.Errorf("no inputs: matched files %s and %s not found, and release inputs missing (%s); run `go run ./cmd/mapmatch` or provide -graph and -pings (release fallback needs both)",
				transFile, fixesFile, strings.Join(missing, ", "))
		}
		var err error
		g, err = loadGraphInMemory(*graphPath)
		if err != nil {
			return fmt.Errorf("release graph %s: %w", *graphPath, err)
		}
		pings, err := matcher.LoadPings(*pingsPath)
		if err != nil {
			return fmt.Errorf("release pings %s: %w", *pingsPath, err)
		}
		params := matcher.DefaultParams()
		res, err := matcher.Match(g, pings, params)
		if err != nil {
			return fmt.Errorf("in-memory matcher: %w", err)
		}
		transitions = convertTransitions(res.Transitions)
		fixes = convertFixes(res.Fixes)
		input = model.ValidationInput{
			Mode:            "release_fallback_in_memory",
			GraphSource:     *graphPath,
			PingsSource:     *pingsPath,
			FallbackMatcher: fmt.Sprintf("core/matcher.Match(g, pings, matcher.DefaultParams()) in memory (sigma_m=%g beta_m=%g candidate_radius_m=%g max_candidates=%d); no files written", params.SigmaM, params.BetaM, params.CandidateRadiusM, params.MaxCandidates),
		}
		fmt.Printf("validate: matched files absent in %s; fell back to release graph %s + pings %s matched in memory (fixes=%d transitions=%d)\n",
			*matchedDir, *graphPath, *pingsPath, len(fixes), len(transitions))
	}
	fmt.Printf("validate: loaded graph (%d nodes, %d edges, %d classes), %d transitions, %d fixes in %s\n",
		g.NumNodes(), g.NumEdges(), len(g.Classes()), len(transitions), len(fixes), time.Since(totalStart).Round(time.Millisecond))

	cache, err := model.NewGraphCache(g)
	if err != nil {
		return err
	}
	filtered := model.FilterTeleports(transitions)
	input.TransitionsTotal = len(transitions)
	input.TransitionsFit = len(filtered.Kept)
	input.Fixes = len(fixes)
	input.VehiclesFixes = len(model.SortedUniqueVehicles(fixVehicleNos(fixes)))
	input.VehiclesTransFit = model.DistinctVehicles(filtered.Kept)

	// Fixed-seed 90/10 vehicle split on sorted fixes vehicles.
	split := model.SplitByVehicle(fixes, filtered.Kept, model.SplitSeed)
	fmt.Printf("split: seed=%d vehicles=%d train=%d test=%d overlap=%d (vehicles with fitting transitions: total=%d train=%d test=%d)\n",
		split.Seed, split.VehiclesTotal, split.TrainVehicles, split.TestVehicles, split.Overlap,
		split.VehiclesInTransitions, split.TrainWithTransitions, split.TestWithTransitions)
	if split.Overlap != 0 {
		return fmt.Errorf("split assertion failed: train/test vehicle overlap = %d (must be 0)", split.Overlap)
	}
	fmt.Println("split: overlap == 0 asserted")

	trainSet := model.VehicleSet(split.Train)
	testSet := model.VehicleSet(split.Test)

	// Train-only fitting through the exact same shared pipeline as cmd/estimate.
	trainAll := model.FilterByVehicles(transitions, trainSet)
	trainFilter := model.FilterTeleports(trainAll)
	trainKept := trainFilter.Kept
	hygiene := model.HygieneFromFilter(trainFilter, trainKept)
	fittedOn := fmt.Sprintf("train vehicles only: fixed-seed %d 90/10 vehicle split of %d fixes vehicles (train=%d test=%d, overlap=%d); %d train transitions with implied_kph <= 90 (from %d train transitions, %d teleports dropped)",
		split.Seed, split.VehiclesTotal, split.TrainVehicles, split.TestVehicles, split.Overlap, len(trainKept), trainFilter.Total, trainFilter.Teleports)
	fmt.Printf("train fit: fitting %d transitions from %d train vehicles (dropped %d teleports of %d train transitions)\n",
		len(trainKept), model.DistinctVehicles(trainKept), trainFilter.Teleports, trainFilter.Total)
	fitStart := time.Now()
	fitOut, err := model.SharedFit(model.SharedFitInput{
		Cache:          cache,
		Transitions:    trainKept,
		Hygiene:        hygiene,
		Vehicles:       model.DistinctVehicles(trainKept),
		FittedOn:       fittedOn,
		SplitSeed:      model.SplitSeed,
		Workers:        *workers,
		KShortestPairs: *kPairs,
	})
	if err != nil {
		return fmt.Errorf("train fit: %w", err)
	}
	fmt.Printf("train fit: candidates + 20 EM iterations finished in %s\n", time.Since(fitStart).Round(time.Millisecond))
	if !fitOut.Report.EM.NonDecreasing {
		return fmt.Errorf("train fit log-likelihood decreased by %g (tolerance %g)", fitOut.Report.EM.MaxDecrease, model.LLGateTol)
	}

	newCost, err := cache.ModelCostTable(fitOut.Model)
	if err != nil {
		return err
	}
	baseCost, err := cache.BaselineCostTable()
	if err != nil {
		return err
	}

	// Chains are built once on all sorted fixes after the deterministic
	// duplicate-fix collapse; the same runs restricted to test vehicles form
	// the test chain sets.
	buildStart := time.Now()
	uniqueFixes, fixCollapse := model.CollapseDuplicateFixes(fixes)
	fmt.Printf("fixes collapse: raw=%d unique=%d repeated_rows_collapsed=%d duplicate_vehicle_time_groups=%d (keeping first row in (vehicle_no,time)-sorted order)\n",
		fixCollapse.InputRows, fixCollapse.UniqueRows, fixCollapse.RepeatedRowsCollapsed, fixCollapse.DuplicateVehicleTimeGroups)
	transChainsAll, transStats := model.BuildTransitionChains(uniqueFixes, transitions)
	literalChainsAll, literalStats := model.BuildLiteralChains(uniqueFixes, transitions)
	transStats.FixCollapse = fixCollapse
	literalStats.FixCollapse = fixCollapse
	transTrain := model.FilterChainsByVehicles(transChainsAll, trainSet)
	transTest := model.FilterChainsByVehicles(transChainsAll, testSet)
	literalTrain := model.FilterChainsByVehicles(literalChainsAll, trainSet)
	literalTest := model.FilterChainsByVehicles(literalChainsAll, testSet)
	transTrainStats, transTestStats := model.ChainStatsOf(transTrain), model.ChainStatsOf(transTest)
	literalTrainStats, literalTestStats := model.ChainStatsOf(literalTrain), model.ChainStatsOf(literalTest)
	fmt.Printf("chains (deduped fixes): built in %s; transition-linked all fixes: %d chains (%d vehicles); literal all fixes: %d chains (teleport-excluded runs=%d)\n",
		time.Since(buildStart).Round(time.Millisecond), transStats.Chains, transStats.VehiclesWithChains, literalStats.Chains, literalStats.ExcludedTeleport)

	evalStart := time.Now()
	ws := model.NewWorkspace(cache)
	primaryEval, _, err := model.EvaluateChainsMatchedPath(transTest, cache, newCost, baseCost)
	if err != nil {
		return fmt.Errorf("evaluate transition-linked chains along matched paths: %w", err)
	}
	primaryShortest, _, err := model.EvaluateChains(transTest, cache, ws, newCost, baseCost)
	if err != nil {
		return fmt.Errorf("evaluate transition-linked shortest-path diagnostic: %w", err)
	}
	literalEval, _, err := model.EvaluateChains(literalTest, cache, ws, newCost, baseCost)
	if err != nil {
		return fmt.Errorf("evaluate literal chains: %w", err)
	}
	fmt.Printf("evaluation: predicted %d primary matched-path + %d primary shortest-path diagnostic + %d literal test chains in %s\n",
		primaryEval.Evaluated, primaryShortest.Evaluated, literalEval.Evaluated, time.Since(evalStart).Round(time.Millisecond))

	trainFit := model.TrainFitSummary{
		FittedOn:             fittedOn,
		Observations:         fitOut.Report.EM.Observations,
		EMIterations:         fitOut.Report.EM.Iterations,
		InitialLogLikelihood: fitOut.Report.EM.InitialLogLikelihood,
		FinalLogLikelihood:   fitOut.Report.EM.FinalLogLikelihood,
		MaxLogLikelihoodDecr: fitOut.Report.EM.MaxDecrease,
		LogLikelihoodNonDecr: fitOut.Report.EM.NonDecreasing,
		AllNumbersFinite:     fitOut.Report.Checks.AllFinite,
		Candidates:           fitOut.Report.Candidates,
		AllDayJunctionS:      fitOut.Model.AllDay.JunctionS,
		AllDayDefaultClass:   fitOut.Model.AllDay.DefaultClass,
		AllDayClasses:        fitOut.Model.AllDay.Classes,
	}
	primary := model.ChainTypeReport{
		Gating:                 true,
		Definition:             model.PrimaryChainDef,
		BuildStats:             transStats,
		Train:                  transTrainStats,
		Test:                   transTestStats,
		Evaluation:             primaryEval,
		ShortestPathDiagnostic: &primaryShortest,
	}
	literal := model.ChainTypeReport{
		Gating:     false,
		Definition: model.LiteralChainDef,
		BuildStats: literalStats,
		Train:      literalTrainStats,
		Test:       literalTestStats,
		Evaluation: literalEval,
	}
	gates := model.ValidationGates{
		OverlapEqZero:             split.Overlap == 0,
		Overlap:                   split.Overlap,
		TestChainsAtLeast500:      primaryEval.Evaluated >= 500,
		TestChains:                primaryEval.Evaluated,
		MAPEAtMost25Pct:           primaryEval.New.MAPEPct <= 25,
		TestMAPEPct:               primaryEval.New.MAPEPct,
		MAEAtMost3p5Min:           primaryEval.New.MAEMin <= 3.5,
		TestMAEMin:                primaryEval.New.MAEMin,
		AbsBiasAtMost10Pct:        math.Abs(primaryEval.New.BiasPct) <= 10,
		TestBiasPct:               primaryEval.New.BiasPct,
		TestAbsBiasPct:            math.Abs(primaryEval.New.BiasPct),
		BaselineRelWorseAtLeast10: primaryEval.Comparison.BaselineAtLeast10PctWorse,
		BaselineRelativeWorsePct:  primaryEval.Comparison.BaselineRelativeWorsePct,
		AllNumbersFinite:          true,
	}
	rep := &model.ValidationReport{
		Version:       model.Version,
		GraphVersion:  model.GraphVersionPlaceholder,
		Input:         input,
		Split:         split,
		SplitAsserted: true,
		TrainFit:      trainFit,
		Chains: model.ValidationChains{
			TransitionLinked: primary,
			LiteralFixesOnly: literal,
		},
		PrimaryDef:  model.PrimaryChainDef,
		LiteralDef:  model.LiteralChainDef,
		BaselineDef: model.ValidationBaselineDef,
		Gates:       gates,
	}
	allFinite := model.AllFinite(rep)
	gates.AllNumbersFinite = allFinite
	gates.Pass = gates.OverlapEqZero && gates.TestChainsAtLeast500 && gates.MAPEAtMost25Pct &&
		gates.MAEAtMost3p5Min && gates.AbsBiasAtMost10Pct && gates.BaselineRelWorseAtLeast10 && gates.AllNumbersFinite
	rep.Gates = gates
	rep.Pass = gates.Pass

	if err := os.MkdirAll(filepath.Dir(*outPath), 0o755); err != nil {
		return err
	}
	if err := model.WriteJSONFile(*outPath, rep); err != nil {
		return err
	}

	fmt.Printf("\nTrain refit summary (fitted on train vehicles only)\n")
	fmt.Printf("  observations: %d, EM iterations: %d, LL %.6f -> %.6f, max decrease %.3g, non-decreasing: %v\n",
		trainFit.Observations, trainFit.EMIterations, trainFit.InitialLogLikelihood, trainFit.FinalLogLikelihood, trainFit.MaxLogLikelihoodDecr, trainFit.LogLikelihoodNonDecr)
	fmt.Printf("  candidates: mean %.4f, histogram %v, locked %d, latent %d\n",
		trainFit.Candidates.MeanCandidates, trainFit.Candidates.Histogram, trainFit.Candidates.Locked, trainFit.Candidates.Latent)
	fmt.Printf("  train all-day junction_s=%.4f default_class=%s\n", trainFit.AllDayJunctionS, trainFit.AllDayDefaultClass)

	fmt.Printf("\nHeld-out test chains (new model vs old ad-hoc baseline, identical evaluated chains)\n")
	fmt.Printf("  %-34s %7s %7s %8s %9s %8s %10s %12s\n", "chain set", "test", "eval", "MAPE %", "MAE min", "bias %", "medAE min", "base MAPE %")
	printChainRow := func(label string, testCount int, ev model.EvalSet) {
		fmt.Printf("  %-34s %7d %7d %8.3f %9.4f %+8.3f %10.4f %12.3f\n",
			label, testCount, ev.Evaluated, ev.New.MAPEPct, ev.New.MAEMin, ev.New.BiasPct, ev.New.MedianAbsErrorMin, ev.Baseline.MAPEPct)
	}
	printChainRow("primary matched path (gating)", transTestStats.Chains, primaryEval)
	printChainRow("primary shortest re-route (diag)", transTestStats.Chains, primaryShortest)
	printChainRow("literal shortest re-route (diag)", literalTestStats.Chains, literalEval)
	fmt.Printf("  primary matched-path baseline: MAPE %.3f%%, MAE %.4f min, bias %+.3f%%, medAE %.4f min (baseline relative worse %.3f%%)\n",
		primaryEval.Baseline.MAPEPct, primaryEval.Baseline.MAEMin, primaryEval.Baseline.BiasPct, primaryEval.Baseline.MedianAbsErrorMin, primaryEval.Comparison.BaselineRelativeWorsePct)
	fmt.Printf("  primary shortest-path diagnostic (NON-GATING): new MAPE %.3f%%, MAE %.4f min, bias %+.3f%%; baseline MAPE %.3f%%, MAE %.4f min, bias %+.3f%%\n",
		primaryShortest.New.MAPEPct, primaryShortest.New.MAEMin, primaryShortest.New.BiasPct,
		primaryShortest.Baseline.MAPEPct, primaryShortest.Baseline.MAEMin, primaryShortest.Baseline.BiasPct)
	fmt.Printf("  literal diagnostic (NON-GATING) baseline: MAPE %.3f%%, MAE %.4f min, bias %+.3f%%, medAE %.4f min\n",
		literalEval.Baseline.MAPEPct, literalEval.Baseline.MAEMin, literalEval.Baseline.BiasPct, literalEval.Baseline.MedianAbsErrorMin)
	fmt.Printf("  primary dropped (no route): matched-path new=%d baseline=%d; shortest-path new=%d baseline=%d of %d test chains; literal dropped: new=%d baseline=%d of %d\n",
		primaryEval.DroppedNoRouteNew, primaryEval.DroppedNoRouteBaseline,
		primaryShortest.DroppedNoRouteNew, primaryShortest.DroppedNoRouteBaseline, len(transTest),
		literalEval.DroppedNoRouteNew, literalEval.DroppedNoRouteBaseline, len(literalTest))

	printGate := func(ok bool, format string, args ...any) {
		status := "PASS"
		if !ok {
			status = "FAIL"
		}
		fmt.Printf("  [%s] %s\n", status, fmt.Sprintf(format, args...))
	}
	fmt.Printf("\nT07 gates\n")
	printGate(gates.OverlapEqZero, "train/test vehicle overlap == 0: %d", gates.Overlap)
	printGate(gates.TestChainsAtLeast500, "test transition-linked chains >= 500: %d (built %d, evaluated %d)", gates.TestChains, transTestStats.Chains, primaryEval.Evaluated)
	printGate(gates.MAPEAtMost25Pct, "chain-level MAPE <= 25%%: %.4f%%", gates.TestMAPEPct)
	printGate(gates.MAEAtMost3p5Min, "chain-level MAE <= 3.5 min: %.4f min", gates.TestMAEMin)
	printGate(gates.AbsBiasAtMost10Pct, "absolute bias <= 10%%: %+.4f%% (|bias| %.4f%%)", gates.TestBiasPct, gates.TestAbsBiasPct)
	printGate(gates.BaselineRelWorseAtLeast10, "baseline MAPE at least 10%% relatively worse: baseline %.4f%% vs new %.4f%% (%.4f%% relatively worse)",
		primaryEval.Baseline.MAPEPct, primaryEval.New.MAPEPct, gates.BaselineRelativeWorsePct)
	printGate(gates.AllNumbersFinite, "all numbers finite: %v", gates.AllNumbersFinite)
	fmt.Printf("validate: wrote %s in %s; total runtime %s\n", *outPath, time.Since(evalStart).Round(time.Millisecond), time.Since(totalStart).Round(time.Millisecond))
	if !gates.Pass {
		fmt.Println("VALIDATION: FAIL")
		return fmt.Errorf("one or more T07 gates failed")
	}
	fmt.Println("VALIDATION: PASS")
	return nil
}

// loadGraphInMemory reads a graph (plain graph.bin or gzip-compressed
// graph.bin.gz) into memory and parses it with core/graph.LoadBytes. For gzip
// input this is gzip.NewReader -> io.ReadAll -> core/graph.LoadBytes.
func loadGraphInMemory(path string) (*graph.Graph, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(raw) >= 2 && raw[0] == 0x1f && raw[1] == 0x8b {
		zr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("%s: gzip: %w", path, err)
		}
		plain, err := io.ReadAll(zr)
		closeErr := zr.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: gunzip: %w", path, err)
		}
		if closeErr != nil {
			return nil, fmt.Errorf("%s: gunzip close: %w", path, closeErr)
		}
		g, err := graph.LoadBytes(plain)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		return g, nil
	}
	g, err := graph.LoadBytes(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return g, nil
}

func fixVehicleNos(fixes []model.Fix) []string {
	out := make([]string, len(fixes))
	for i := range fixes {
		out[i] = fixes[i].VehicleNo
	}
	return out
}

// convertFixes converts in-memory matcher fixes to the model's fix rows and
// applies the same stable (vehicle_no, time) sort as model.LoadFixes so the
// fallback path produces the identical sequence as the file path.
func convertFixes(in []matcher.Fix) []model.Fix {
	out := make([]model.Fix, len(in))
	for i, f := range in {
		out[i] = model.Fix{
			VehicleNo: f.VehicleNo,
			T:         f.T,
			Lat:       f.Lat,
			Lon:       f.Lon,
			Edge:      f.Edge,
			Frac:      f.Frac,
			SnapM:     f.SnapM,
			ChainID:   f.ChainID,
			Time:      f.Time,
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].VehicleNo != out[j].VehicleNo {
			return out[i].VehicleNo < out[j].VehicleNo
		}
		return out[i].Time.Before(out[j].Time)
	})
	return out
}

// convertTransitions converts in-memory matcher transitions to model rows,
// preserving matcher result order exactly as cmd/mapmatch writes it to
// transitions.jsonl.gz.
func convertTransitions(in []matcher.Transition) []model.Transition {
	out := make([]model.Transition, len(in))
	for i, t := range in {
		edges := make([]model.EdgeUse, len(t.Edges))
		for j, e := range t.Edges {
			edges[j] = model.EdgeUse{ID: e.ID, Class: e.Class, LengthM: e.LengthM}
		}
		out[i] = model.Transition{
			VehicleNo:     t.VehicleNo,
			T0:            t.T0,
			T1:            t.T1,
			DtS:           t.DtS,
			ImpliedKPH:    t.ImpliedKPH,
			LengthM:       t.LengthM,
			StraightM:     t.StraightM,
			RouteStraight: t.RouteStraight,
			FromEdge:      t.FromEdge,
			FromFrac:      t.FromFrac,
			ToEdge:        t.ToEdge,
			ToFrac:        t.ToFrac,
			Edges:         edges,
			NEdges:        t.NEdges,
			JunctionCount: t.JunctionCount,
			Time0:         t.Time0,
			Time1:         t.Time1,
		}
	}
	return out
}
