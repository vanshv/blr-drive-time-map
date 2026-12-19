// Command carcheck runs the T08 external car-speed sanity check on the five
// Google Maps trips hard-coded in core/model/carcheck.go using leave-one-out calibration of a
// single multiplicative car scale, and writes data/car_check.json.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"blr-drive-time-map/core/graph"
	"blr-drive-time-map/core/model"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "carcheck: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	graphPath := flag.String("graph", "data/graph.bin", "compact graph binary")
	modelPath := flag.String("model", "data/model.json", "fitted model JSON")
	outPath := flag.String("out", "data/car_check.json", "output car check JSON")
	flag.Parse()

	start := time.Now()
	g, err := graph.Load(*graphPath)
	if err != nil {
		return err
	}
	cache, err := model.NewGraphCache(g)
	if err != nil {
		return err
	}
	m, err := model.Load(*modelPath)
	if err != nil {
		return err
	}
	ws := model.NewWorkspace(cache)
	rep, err := model.RunCarCheck(cache, ws, m)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(*outPath), 0o755); err != nil {
		return err
	}
	if err := model.WriteJSONFile(*outPath, rep); err != nil {
		return err
	}

	fmt.Printf("car check: model=%s graph=%s (%d nodes, %d edges)\n", *modelPath, *graphPath, cache.N, cache.M)
	fmt.Printf("LOOCV: for each held-out trip, 1 multiplicative car scale fitted on the other 4 trips by log-space least squares (geometric mean of Google/model ratios), then applied to the model's all-day shortest-path time\n")
	fmt.Printf("%-30s %6s %8s %8s %8s %8s %7s %8s %8s %7s %-6s\n",
		"trip", "google", "model", "scale", "pred", "err", "abs%", "old_min", "old_abs", "old%", "better")
	for _, t := range rep.Trips {
		fmt.Printf("%-30s %6.0f %8.2f %8.4f %8.2f %+8.2f %7.2f %8.2f %8.2f %7.2f %-6v\n",
			t.Name, t.GoogleMin, t.ModelRawMin, t.FoldCarScale, t.PredictedMin, t.SignedErrorMin, t.AbsErrorPct,
			t.OldTableMin, t.OldTableAbsErrorMin, t.OldTableAbsErrorPct, t.NewNotWorse)
	}
	fmt.Printf("  columns: google/model/pred/err/old_min/old_abs in minutes; abs%% and old%% are absolute percentage errors; old table has no car scale\n")
	s := rep.Summary
	fmt.Printf("\nSummary: LOOCV MAPE %.3f%% (gate <= 25%%); worst abs trip error %.3f min (gate <= 20 min); new not worse on %d/5 trips (gate >= 3/5); old-table MAPE %.3f%%, old worst abs error %.3f min; full-fit car scale (informational) %.4f\n",
		s.LOOCVMAPEPct, s.WorstAbsErrorMin, s.NewNotWorseCount, s.OldTableMAPEPct, s.OldTableWorstAbsErrorMin, s.FullFitCarScale)
	c := rep.Checks
	status := func(ok bool) string {
		if ok {
			return "PASS"
		}
		return "FAIL"
	}
	fmt.Printf("  [%s] leave-one-out MAPE <= 25%%: %.4f%%\n", status(c.LOOCVMAPEAtMost25), c.LOOCVMAPEPct)
	fmt.Printf("  [%s] worst absolute trip error <= 20 min: %.4f min\n", status(c.WorstAbsErrorAtMost20), c.WorstAbsErrorMin)
	fmt.Printf("  [%s] new model not worse than old table on >= 3 of 5 trips: %d/5\n", status(c.NotWorseAtLeast3Of5), c.NewNotWorseCount)
	fmt.Printf("  [%s] all numbers finite: %v\n", status(c.AllFinite), c.AllFinite)
	fmt.Printf("carcheck: wrote %s; total runtime %s\n", *outPath, time.Since(start).Round(time.Millisecond))
	if !rep.Pass {
		fmt.Println("CAR CHECK: FAIL")
		return fmt.Errorf("one or more T08 gates failed")
	}
	fmt.Println("CAR CHECK: PASS")
	return nil
}
