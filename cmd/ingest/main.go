// Command ingest turns the raw daily bus-ping archives into one clean,
// deterministic pings file and a JSON report.
//
// Default paths (run from the repository root):
//
//	-raw  data/raw
//	-out  (unset: data/clean/pings.jsonl.gz and data/ingest_report.json)
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"blr-drive-time-map/core/ingest"
)

func main() {
	rawDir := flag.String("raw", filepath.Join("data", "raw"), "directory containing raw *.jsonl.gz ping files")
	outDir := flag.String("out", "", "write both pings.jsonl.gz and ingest_report.json into this directory (default: data/clean/pings.jsonl.gz and data/ingest_report.json)")
	flag.Parse()
	if flag.NArg() != 0 {
		fmt.Fprintf(os.Stderr, "ingest: unexpected arguments: %v\n", flag.Args())
		flag.Usage()
		os.Exit(2)
	}

	pingsPath := filepath.Join("data", "clean", "pings.jsonl.gz")
	reportPath := filepath.Join("data", "ingest_report.json")
	if *outDir != "" {
		pingsPath = filepath.Join(*outDir, "pings.jsonl.gz")
		reportPath = filepath.Join(*outDir, "ingest_report.json")
	}

	start := time.Now()
	rep, err := ingest.Run(*rawDir, pingsPath, reportPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ingest:", err)
		os.Exit(1)
	}

	for _, f := range rep.Files {
		first, last := "-", "-"
		if f.First != nil {
			first = *f.First
		}
		if f.Last != nil {
			last = *f.Last
		}
		fmt.Printf("%-22s members=%3d rows=%7d unique=%7d skipped_bytes=%6d %s .. %s\n",
			f.File, f.Members, f.Rows, f.Unique, f.SkippedBytes, first, last)
	}
	fmt.Printf("files=%d rows=%d unique=%d vehicles=%d elapsed=%s\n",
		rep.InputFiles, rep.TotalRows, rep.TotalUnique, rep.Vehicles, time.Since(start).Round(time.Millisecond))
	fmt.Printf("wrote %s\nwrote %s\n", pingsPath, reportPath)
}
