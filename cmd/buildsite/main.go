// Command buildsite builds the self-contained static site in docs/.
//
// It builds core.wasm from ./cmd/wasm, copies the web assets and the matching
// Go wasm_exec.js, gzips data/graph.bin deterministically, writes
// docs/data/model.json with graphVersion = first 12 hex of SHA-256(graph.bin.gz),
// snaps venues via core/venues, computes native S1-S3 parity via core/query and
// writes .nojekyll.
//
// Existing files under docs/ that are not part of the generated set (for
// example ACCEPTANCE.md or an explainer page) are left untouched; generated
// files are overwritten.
package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"blr-drive-time-map/core/graph"
	"blr-drive-time-map/core/model"
	"blr-drive-time-map/core/query"
	"blr-drive-time-map/core/venues"
)

const (
	// Use strict decimal MB limits so the gates hold under either MB reading.
	maxGraphGzBytes = 12_000_000
	maxWasmBytes    = 3_000_000
)

var webFiles = []string{
	"index.html",
	"app.css",
	"app.js",
	"worker.js",
	"style.json",
	"blr-mask.geojson",
	"blr-boundary.geojson",
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "buildsite: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	tStart := time.Now()
	dataDir := flag.String("data", "data", "input data directory (graph.bin, model.json, places_osm.json)")
	webDir := flag.String("web", "web", "web source directory")
	outDir := flag.String("out", "docs", "site output directory")
	flag.Parse()
	if flag.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flag.Args())
	}

	// Fail early on missing inputs before doing expensive work.
	graphPath := filepath.Join(*dataDir, "graph.bin")
	modelPath := filepath.Join(*dataDir, "model.json")
	placesPath := filepath.Join(*dataDir, "places_osm.json")
	for _, p := range []string{graphPath, modelPath, placesPath} {
		if _, err := os.Stat(p); err != nil {
			return fmt.Errorf("input %s: %w", p, err)
		}
	}
	webData := make(map[string][]byte, len(webFiles))
	for _, name := range webFiles {
		p := filepath.Join(*webDir, name)
		b, err := os.ReadFile(p)
		if err != nil {
			return fmt.Errorf("web asset %s: %w", p, err)
		}
		webData[name] = b
	}

	// Build core.wasm with the matching wasm_exec.js from the Go toolchain.
	goBin, err := exec.LookPath("go")
	if err != nil {
		return fmt.Errorf("find go: %w", err)
	}
	gorootOut, err := exec.Command(goBin, "env", "GOROOT").Output()
	if err != nil {
		return fmt.Errorf("go env GOROOT: %w", err)
	}
	goroot := strings.TrimSpace(string(gorootOut))
	wasmExecPath := filepath.Join(goroot, "lib", "wasm", "wasm_exec.js")
	wasmExecBytes, err := os.ReadFile(wasmExecPath)
	if err != nil {
		return fmt.Errorf("read wasm_exec.js from %s: %w", wasmExecPath, err)
	}

	tmpDir, err := os.MkdirTemp("", "blr-site-build-*")
	if err != nil {
		return fmt.Errorf("temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)
	wasmOut := filepath.Join(tmpDir, "core.wasm")

	tWasm := time.Now()
	buildCmd := exec.Command(goBin, "build", "-trimpath", "-buildvcs=false", "-ldflags=-s -w", "-o", wasmOut, "./cmd/wasm")
	env := os.Environ()
	env = setEnv(env, "GOOS", "js")
	env = setEnv(env, "GOARCH", "wasm")
	env = setEnv(env, "CGO_ENABLED", "0")
	buildCmd.Env = env
	if out, err := buildCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("go build wasm: %w\n%s", err, strings.TrimSpace(string(out)))
	}
	wasmSecs := time.Since(tWasm).Seconds()
	wasmBytes, err := os.ReadFile(wasmOut)
	if err != nil {
		return fmt.Errorf("read built core.wasm: %w", err)
	}
	if len(wasmBytes) > maxWasmBytes {
		return fmt.Errorf("core.wasm is %d bytes (%.2f MiB), exceeds 3 MB limit (%d bytes)", len(wasmBytes), float64(len(wasmBytes))/(1<<20), maxWasmBytes)
	}

	// Graph and deterministic gzip.
	rawGraph, err := os.ReadFile(graphPath)
	if err != nil {
		return fmt.Errorf("read graph.bin: %w", err)
	}
	g, err := graph.LoadBytes(rawGraph)
	if err != nil {
		return fmt.Errorf("load graph.bin: %w", err)
	}
	gzBytes, err := deterministicGzip(rawGraph)
	if err != nil {
		return fmt.Errorf("gzip graph.bin: %w", err)
	}
	if len(gzBytes) > maxGraphGzBytes {
		return fmt.Errorf("graph.bin.gz is %d bytes (%.2f MiB), exceeds 12 MB limit (%d bytes)", len(gzBytes), float64(len(gzBytes))/(1<<20), maxGraphGzBytes)
	}
	sum := sha256.Sum256(gzBytes)
	graphVersion := hex.EncodeToString(sum[:])[:12]

	// Model: validate raw data/model.json, then swap graphVersion for docs.
	rawModel, err := os.ReadFile(modelPath)
	if err != nil {
		return fmt.Errorf("read model.json: %w", err)
	}
	m, err := model.LoadBytes(rawModel)
	if err != nil {
		return fmt.Errorf("load model.json: %w", err)
	}
	docsModelBytes, err := rewriteGraphVersion(rawModel, graphVersion)
	if err != nil {
		return fmt.Errorf("model.json: %w", err)
	}

	// Venues: derive old /meet fields and snap to exact nearest graph node.
	tVenues := time.Now()
	placesJSON, err := os.ReadFile(placesPath)
	if err != nil {
		return fmt.Errorf("read places_osm.json: %w", err)
	}
	venueList, err := venues.Build(g, placesJSON, 0)
	if err != nil {
		return fmt.Errorf("venues: %w", err)
	}
	venuesBytes, err := json.Marshal(venueList)
	if err != nil {
		return fmt.Errorf("encode venues.json: %w", err)
	}
	venuesBytes = append(venuesBytes, '\n')
	venuesSecs := time.Since(tVenues).Seconds()

	// Native S1-S3 parity computed with the same engine the wasm exposes.
	tParity := time.Now()
	eng, err := query.NewEngine(g, ratesFromModel(m), venueList)
	if err != nil {
		return fmt.Errorf("query engine: %w", err)
	}
	doc, err := query.BuildParity(eng)
	if err != nil {
		return fmt.Errorf("parity: %w", err)
	}
	parityBytes, err := doc.Bytes()
	if err != nil {
		return fmt.Errorf("encode parity.json: %w", err)
	}
	paritySecs := time.Since(tParity).Seconds()

	// Everything generated successfully; overwrite only the generated files.
	if err := os.MkdirAll(filepath.Join(*outDir, "data"), 0o755); err != nil {
		return fmt.Errorf("create %s: %w", *outDir, err)
	}
	for _, name := range webFiles {
		if err := writeOut(filepath.Join(*outDir, name), webData[name]); err != nil {
			return err
		}
	}
	if err := writeOut(filepath.Join(*outDir, "wasm_exec.js"), wasmExecBytes); err != nil {
		return err
	}
	if err := writeOut(filepath.Join(*outDir, "core.wasm"), wasmBytes); err != nil {
		return err
	}
	if err := writeOut(filepath.Join(*outDir, ".nojekyll"), []byte{}); err != nil {
		return err
	}
	if err := writeOut(filepath.Join(*outDir, "data", "graph.bin.gz"), gzBytes); err != nil {
		return err
	}
	if err := writeOut(filepath.Join(*outDir, "data", "model.json"), docsModelBytes); err != nil {
		return err
	}
	if err := writeOut(filepath.Join(*outDir, "data", "venues.json"), venuesBytes); err != nil {
		return err
	}
	if err := writeOut(filepath.Join(*outDir, "data", "parity.json"), parityBytes); err != nil {
		return err
	}

	outLabel := filepath.ToSlash(strings.TrimRight(*outDir, `/\`)) + "/"
	fmt.Printf("core.wasm: %d bytes (%.2f MiB, limit 3 MB) built in %.1fs\n", len(wasmBytes), float64(len(wasmBytes))/(1<<20), wasmSecs)
	fmt.Printf("graph.bin.gz: %d bytes (%.2f MiB, limit 12 MB), graphVersion %s, %d nodes, %d edges\n", len(gzBytes), float64(len(gzBytes))/(1<<20), graphVersion, g.NumNodes(), g.NumEdges())
	fmt.Printf("venues.json: %d venues, %d bytes (snapped in %.1fs)\n", len(venueList), len(venuesBytes), venuesSecs)
	fmt.Printf("model.json: %d bytes; parity.json: %d bytes (S1-S3 in %.1fs)\n", len(docsModelBytes), len(parityBytes), paritySecs)
	for _, row := range []struct {
		id string
		e  query.ParityEntry
	}{{"S1", doc.S1}, {"S2", doc.S2}, {"S3", doc.S3}} {
		fmt.Printf("  %s: edges=%d features=%d worst_min=%.2f places=%d snap_m=%.1f\n", row.id, row.e.Edges, row.e.Features, row.e.WorstMin, row.e.Places, row.e.SnapM)
	}
	fmt.Printf("build time: %.1fs\n", time.Since(tStart).Seconds())
	fmt.Printf("site built: %s\n", outLabel)
	return nil
}

func ratesFromModel(m *model.Model) query.RateTable {
	classes := make(map[string]float64, len(m.AllDay.Classes))
	for name, c := range m.AllDay.Classes {
		classes[name] = c.SecPerM
	}
	return query.RateTable{
		Classes:      classes,
		DefaultClass: m.AllDay.DefaultClass,
		JunctionS:    m.AllDay.JunctionS,
	}
}

func deterministicGzip(data []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	zw.Header.ModTime = time.Time{}
	zw.Header.OS = 255
	zw.Header.Name = ""
	zw.Header.Comment = ""
	zw.Header.Extra = nil
	if _, err := zw.Write(data); err != nil {
		zw.Close()
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func rewriteGraphVersion(raw []byte, graphVersion string) ([]byte, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return nil, err
	}
	if top == nil {
		return nil, fmt.Errorf("expected a JSON object")
	}
	ver, err := json.Marshal(graphVersion)
	if err != nil {
		return nil, err
	}
	top["graphVersion"] = ver
	out, err := json.Marshal(top)
	if err != nil {
		return nil, err
	}
	if _, err := model.LoadBytes(out); err != nil {
		return nil, fmt.Errorf("after graphVersion rewrite: %w", err)
	}
	return append(out, '\n'), nil
}

func writeOut(path string, data []byte) error {
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

func setEnv(env []string, key, value string) []string {
	prefix := strings.ToUpper(key) + "="
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if strings.HasPrefix(strings.ToUpper(kv), prefix) {
			continue
		}
		out = append(out, kv)
	}
	return append(out, key+"="+value)
}
