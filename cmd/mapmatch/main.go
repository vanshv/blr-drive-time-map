// Command mapmatch runs Newson & Krumm HMM map matching over cleaned BMTC bus
// pings and emits usable transitions, matched fixes, a diagnostic report and a
// three-vehicle GeoJSON sample.
package main

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"blr-drive-time-map/core/graph"
	"blr-drive-time-map/core/matcher"
)

var newline = []byte{'\n'}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "mapmatch: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	graphPath := flag.String("graph", "data/graph.bin", "compact graph binary")
	pingsPath := flag.String("pings", "data/clean/pings.jsonl.gz", "cleaned pings JSONL gzip")
	outDir := flag.String("out", "data/matched", "output directory")
	flag.Parse()

	start := time.Now()
	g, err := graph.Load(*graphPath)
	if err != nil {
		return err
	}
	pings, err := matcher.LoadPings(*pingsPath)
	if err != nil {
		return err
	}
	params := matcher.DefaultParams()
	res, err := matcher.Match(g, pings, params)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		return err
	}

	transPath := filepath.Join(*outDir, "transitions.jsonl.gz")
	if err := writeJSONLGz(transPath, len(res.Transitions), func(i int) any { return res.Transitions[i] }); err != nil {
		return fmt.Errorf("write %s: %w", transPath, err)
	}
	fixesPath := filepath.Join(*outDir, "fixes.jsonl.gz")
	if err := writeJSONLGz(fixesPath, len(res.Fixes), func(i int) any { return res.Fixes[i] }); err != nil {
		return fmt.Errorf("write %s: %w", fixesPath, err)
	}
	sample, err := matcher.SampleGeoJSON(g, res)
	if err != nil {
		return err
	}
	samplePath := filepath.Join(*outDir, "sample.geojson")
	if err := writeAtomic(samplePath, func(w io.Writer) error {
		if _, err := w.Write(sample); err != nil {
			return err
		}
		_, err := w.Write(newline)
		return err
	}); err != nil {
		return fmt.Errorf("write %s: %w", samplePath, err)
	}

	rep := matcher.Summarize(res, params, 0)
	rep.RuntimeSeconds = time.Since(start).Seconds()
	repPath := filepath.Join(*outDir, "report.json")
	if err := writeReport(repPath, rep); err != nil {
		return fmt.Errorf("write %s: %w", repPath, err)
	}
	ok, failures := matcher.Gates(rep)

	fmt.Printf("graph: %d nodes, %d edges; pings: %d, vehicles: %d\n", g.NumNodes(), g.NumEdges(), rep.PingsTotal, rep.Vehicles)
	fmt.Printf("match: with_candidates=%d no_candidate=%d matched=%d fixes=%d rate=%.6f\n",
		rep.PingsWithCandidates, rep.PingsNoCandidate, rep.PingsMatched, rep.Fixes, rep.MatchRate)
	fmt.Printf("snap: median=%.3f m p90=%.3f m\n", rep.MedianSnapM, rep.P90SnapM)
	fmt.Printf("transitions: %d dt_le_0=%d route_straight_median=%.6f route_straight_p90=%.6f\n",
		rep.Transitions, rep.TransitionsDtLe0, rep.RouteStraightMedian, rep.RouteStraightP90)
	fmt.Printf("chains: %d dropped: no_candidate=%d gap_gt_300=%d dt_lt_20=%d no_route=%d route_lt_60=%d straight_zero=%d\n",
		rep.Chains, rep.Dropped.NoCandidate, rep.Dropped.GapGt300, rep.Dropped.DtLt20,
		rep.Dropped.NoRoute, rep.Dropped.RouteLt60, rep.Dropped.StraightZero)
	fmt.Printf("wrote %s in %.3fs\n", *outDir, rep.RuntimeSeconds)
	if !ok {
		fmt.Printf("FAIL: %s\n", strings.Join(failures, "; "))
		return fmt.Errorf("gates failed")
	}
	fmt.Println("PASS")
	return nil
}

func writeJSONLGz(path string, n int, row func(int) any) error {
	return writeAtomic(path, func(w io.Writer) error {
		buf := bufio.NewWriterSize(w, 1<<20)
		zw := gzip.NewWriter(buf)
		zw.Header.ModTime = time.Time{}
		zw.Header.OS = 255
		zw.Header.Name = ""
		zw.Header.Comment = ""
		zw.Header.Extra = nil
		for i := 0; i < n; i++ {
			b, err := json.Marshal(row(i))
			if err != nil {
				return err
			}
			if _, err := zw.Write(b); err != nil {
				return err
			}
			if _, err := zw.Write(newline); err != nil {
				return err
			}
		}
		if err := zw.Close(); err != nil {
			return err
		}
		return buf.Flush()
	})
}

func writeReport(path string, rep matcher.Report) error {
	data, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeAtomic(path, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

func writeAtomic(path string, write func(io.Writer) error) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	renamed := false
	defer func() {
		if !renamed {
			os.Remove(tmpName)
		}
	}()
	if err := write(tmp); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	renamed = true
	return nil
}
