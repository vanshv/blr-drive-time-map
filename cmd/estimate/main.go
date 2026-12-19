// Command estimate fits the Hunter et al. road-class travel-time model to the
// matched bus transitions and writes data/model.json and
// data/model_report.json. It is the T06 deliverable.
package main

import (
	"flag"
	"fmt"
	"os"
	"sort"
	"time"

	"blr-drive-time-map/core/graph"
	"blr-drive-time-map/core/model"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "estimate: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	graphPath := flag.String("graph", "data/graph.bin", "compact graph binary")
	transPath := flag.String("transitions", "data/matched/transitions.jsonl.gz", "matched transitions JSONL gzip")
	modelPath := flag.String("model", "data/model.json", "output model JSON")
	reportPath := flag.String("report", "data/model_report.json", "output report JSON")
	workers := flag.Int("workers", 0, "candidate-generation worker goroutines (0 = GOMAXPROCS)")
	kPairs := flag.Int("kshortest-pairs", 40, "number of node pairs used to cross-check k-shortest against core/graph")
	flag.Parse()

	totalStart := time.Now()
	g, err := graph.Load(*graphPath)
	if err != nil {
		return err
	}
	cache, err := model.NewGraphCache(g)
	if err != nil {
		return err
	}
	all, err := model.LoadTransitions(*transPath)
	if err != nil {
		return err
	}
	filtered := model.FilterTeleports(all)
	hygiene := model.HygieneFromFilter(filtered, filtered.Kept)
	fmt.Printf("estimate: loaded graph (%d nodes, %d edges, %d classes) and %d transitions in %s\n",
		cache.N, cache.M, len(cache.ClassNames), len(all), time.Since(totalStart).Round(time.Millisecond))

	fitStart := time.Now()
	out, err := model.SharedFit(model.SharedFitInput{
		Cache:          cache,
		Transitions:    filtered.Kept,
		Hygiene:        hygiene,
		Vehicles:       model.DistinctVehicles(filtered.Kept),
		FittedOn:       "data/matched/transitions.jsonl.gz (all vehicles; transitions with implied_kph > 90 dropped before fitting)",
		SplitSeed:      0,
		Workers:        *workers,
		KShortestPairs: *kPairs,
	})
	if err != nil {
		return err
	}
	fitDur := time.Since(fitStart)
	fmt.Printf("estimate: candidate generation + 20 EM iterations + assembly finished in %s\n", fitDur.Round(time.Millisecond))

	writeStart := time.Now()
	if err := model.WriteJSONFile(*modelPath, out.Model); err != nil {
		return err
	}
	if err := model.WriteJSONFile(*reportPath, out.Report); err != nil {
		return err
	}
	rep := out.Report
	cand := rep.Candidates
	em := rep.EM

	fmt.Printf("\nInputs / data hygiene\n")
	fmt.Printf("  transitions total:          %d\n", rep.DataHygiene.TransitionsTotal)
	fmt.Printf("  dropped implied_kph > %.0f: %d (%.3f%%)\n", rep.DataHygiene.TeleportThresholdKPH, rep.DataHygiene.DroppedImpliedKPHGT90, rep.DataHygiene.DroppedPct)
	fmt.Printf("  fitting transitions:        %d\n", rep.DataHygiene.FittingTransitions)
	fmt.Printf("  vehicles in fitting:        %d\n", rep.VehiclesInFitting)

	fmt.Printf("\nCandidates (up to 4 k-shortest, fixed under initial parameters)\n")
	fmt.Printf("  observations: %d, mean candidates %.4f, histogram %v\n", cand.Observations, cand.MeanCandidates, cand.Histogram)
	fmt.Printf("  locked: %d (to matched %d, to non-matched %d); latent: %d\n", cand.Locked, cand.LockedToMatched, cand.LockedToOther, cand.Latent)
	fmt.Printf("  matched path included in %d observations; single-candidate (locked): %d\n", cand.MatchedIncluded, cand.SingleCandidate)
	kc := rep.KShortestVerification
	fmt.Printf("  k-shortest verification vs core/graph on %d pairs (k=%d): valid-path matches %d/%d, cost-sequence matches %d/%d, exact edge-sequence matches %d/%d\n",
		kc.Pairs, kc.K, kc.ValidPaths, kc.ReferencePaths, kc.CostMatches, kc.Pairs, kc.ExactMatches, kc.Pairs)
	if len(kc.Mismatches) > 0 {
		for _, mm := range kc.Mismatches {
			fmt.Printf("    mismatch: %s\n", mm)
		}
	}

	fmt.Printf("\nEM (exactly %d iterations; LL definition: Fenton-Wilkinson lognormal mixture, locks applied)\n", em.Iterations)
	fmt.Printf("  observations %d; locked observations %d (%.2f%%, %d active path slots); latent observations %d (%.2f%%, %d active path slots)\n",
		em.Observations, em.LockedObservations, em.LockedObservationPct, em.LockedActivePathSlots,
		em.LatentObservations, em.LatentObservationPct, em.LatentActivePathSlots)
	fmt.Printf("  LL sequence (index 0 = initial state, then after each iteration):\n")
	for i, ll := range em.LogLikelihood {
		if i == 0 {
			fmt.Printf("    iter %2d: %18.6f\n", 0, ll)
		} else {
			rec := em.PerIteration[i-1]
			fmt.Printf("    iter %2d: %18.6f  delta %+13.6e  mstep_iters %3d conv %-5v  qlift %.4g  backtracks %2d  step %.3g\n",
				i, ll, rec.LogLikelihoodDelta, rec.MStepIterations, rec.MStepConverged, rec.MStepQLift, rec.BacktrackSteps, rec.AcceptedStep)
		}
	}
	fmt.Printf("  initial LL %.6f -> final LL %.6f; per-observation %.6f; max decrease %.3g (gate <= %.0e: %v); safeguard backtracked iterations %d, total halvings %d; BFGS M-step iterations %d, all converged %v, guards %d, line-search failures %d\n",
		em.InitialLogLikelihood, em.FinalLogLikelihood, em.FinalLogLikelihoodPerObservation, em.MaxDecrease, em.MonotonicityTolerance,
		em.NonDecreasing, em.BacktrackedIterations, em.TotalBacktrackSteps, em.TotalMStepIterations, em.AllMStepConverged, em.TotalMStepGuards, em.TotalMStepLineSearchFailures)

	fmt.Printf("\nAll-day model (junction_s = %.4f s; junction mu=%.6f sigma=%.6f n=%d n_eff=%.2f; default_class=%s)\n",
		rep.AllDay.JunctionS, rep.AllDay.JunctionMu, rep.AllDay.JunctionSigma, rep.AllDay.JunctionN, rep.AllDay.JunctionNEff, rep.AllDay.DefaultClass)
	fmt.Printf("Grouped all-day parameters (8 scalars; every named class inherits its group's mu/sigma):\n")
	for _, gname := range model.GroupNames {
		gr := rep.AllDay.Groups[gname]
		fmt.Printf("  %-8s mu %.6f sigma %.6f sec_per_m %.6f kmh %.3f n_eff %.2f classes=%v\n",
			gname, gr.RawMu, gr.RawSigma, model.MeanRate(gr.RawMu, gr.RawSigma), gr.RawKmh, gr.NEff, gr.Classes)
	}
	fmt.Printf("  %-14s %-8s %9s %9s %8s %7s %11s %8s %10s %-6s\n", "class", "group", "kmh", "raw_kmh", "mu", "sigma", "sec_per_m", "n", "n_eff", "shrunk")
	classNames := make([]string, 0, len(rep.AllDay.Classes))
	for name := range rep.AllDay.Classes {
		classNames = append(classNames, name)
	}
	sort.Slice(classNames, func(i, j int) bool {
		a, b := rep.AllDay.Classes[classNames[i]], rep.AllDay.Classes[classNames[j]]
		if a.Group != b.Group {
			return groupRank(a.Group) < groupRank(b.Group)
		}
		if a.N != b.N {
			return a.N > b.N
		}
		return a.Class < b.Class
	})
	for _, name := range classNames {
		c := rep.AllDay.Classes[name]
		fmt.Printf("  %-14s %-8s %9.3f %9.3f %8.4f %7.4f %11.6f %8d %10.2f %-6v\n",
			c.Class, c.Group, c.Kmh, c.RawKmh, c.Mu, c.Sigma, c.SecPerM, c.N, c.NEff, c.Shrunk)
	}

	fmt.Printf("\nGroup median-speed band check (%s)\n", rep.BandCheck.Formula)
	for _, gname := range []string{"fast", "arterial", "local"} {
		bg := rep.BandCheck.Groups[gname]
		fmt.Printf("  %-8s median %.3f km/h in [%.0f, %.0f]: %v (total n=%d; members: ", gname, bg.GroupMedianKmh, bg.BandMinKmh, bg.BandMaxKmh, bg.Pass, bg.TotalN)
		for i, m := range bg.Members {
			if i > 0 {
				fmt.Printf(", ")
			}
			fmt.Printf("%s=%.2f(n=%d)", m.Class, m.Kmh, m.N)
		}
		fmt.Printf(")\n")
	}

	fmt.Printf("\nHour buckets (IST weekday/weekend x hour)\n")
	fmt.Printf("  total 48; non-empty %d; n>=500 %d; n>=1000 %d; thin (n<500) %d; thin all shrunk: %v; max n %d\n",
		rep.BucketSummary.NonEmpty, rep.BucketSummary.AtLeast500, rep.BucketSummary.AtLeast1000,
		rep.BucketSummary.Thin, rep.BucketSummary.ThinAllShrunk, rep.BucketSummary.MaxN)
	keys := model.BucketKeys()
	var nonEmpty []string
	for _, k := range keys {
		if rep.Buckets[k].N > 0 {
			nonEmpty = append(nonEmpty, k)
		}
	}
	sort.SliceStable(nonEmpty, func(i, j int) bool { return rep.Buckets[nonEmpty[i]].N > rep.Buckets[nonEmpty[j]].N })
	fmt.Printf("  %-12s %8s %-7s %10s %-10s\n", "bucket", "n", "shrunk", "junction_s", "classes_n>0")
	for _, k := range nonEmpty {
		b := rep.Buckets[k]
		nonZero := 0
		for _, c := range b.Classes {
			if c.N > 0 {
				nonZero++
			}
		}
		fmt.Printf("  %-12s %8d %-7v %10.3f %-10d\n", k, b.N, b.Shrunk, b.JunctionS, nonZero)
	}
	thinKeys := 0
	for _, k := range keys {
		b := rep.Buckets[k]
		if b.N < model.ThinThreshold {
			thinKeys++
			if !b.Shrunk {
				fmt.Printf("  WARNING thin bucket %s not shrunk\n", k)
			}
		}
	}
	fmt.Printf("  thin buckets (n<500): %d; all marked shrunk: %v\n", thinKeys, rep.BucketSummary.ThinAllShrunk)

	chk := rep.Checks
	fmt.Printf("\nContract checks\n")
	fmt.Printf("  em_iterations_eq_20: %v\n", chk.EMItersEquals20)
	fmt.Printf("  log_likelihood_non_decreasing_within_1e-9: %v (max decrease %.3g)\n", chk.LogLikelihoodNonDecreasing, em.MaxDecrease)
	fmt.Printf("  all_numbers_finite: %v\n", chk.AllFinite)
	fmt.Printf("  group_median_speeds_in_bands: %v\n", chk.GroupMedianBands)
	fmt.Printf("  at_least_4_buckets_n_ge_1000: %v (%d)\n", chk.AtLeast4BucketsN1000, chk.BucketCountN1000)
	fmt.Printf("  all_buckets_n_lt_500_shrunk: %v\n", chk.ThinBucketsAllShrunk)
	fmt.Printf("  fitting_transitions_ge_100000: %v (%d)\n", chk.FittingTransitionsAtLeast100k, chk.FittingTransitions)
	fmt.Printf("  wrote %s (%d bytes) and %s in %s\n", *modelPath, fileSize(*modelPath), *reportPath, time.Since(writeStart).Round(time.Millisecond))
	fmt.Printf("estimate: total runtime %s\n", time.Since(totalStart).Round(time.Millisecond))
	if !chk.Pass {
		fmt.Println("ESTIMATE: FAIL")
		return fmt.Errorf("one or more T06 contract checks failed")
	}
	fmt.Println("ESTIMATE: PASS")
	return nil
}

func groupRank(g string) int {
	switch g {
	case "fast":
		return 0
	case "arterial":
		return 1
	default:
		return 2
	}
}

func fileSize(path string) int64 {
	fi, err := os.Stat(path)
	if err != nil {
		return -1
	}
	return fi.Size()
}
