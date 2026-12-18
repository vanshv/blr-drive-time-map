// Command buildgraph stream-parses data/blr_drive.graphml and emits the compact
// binary graph (data/graph.bin) plus a deterministic human-readable report
// (data/graph_report.json).
package main

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	cg "blr-drive-time-map/core/graph"
)

type xmlKey struct {
	ID   string `xml:"id,attr"`
	For  string `xml:"for,attr"`
	Name string `xml:"attr.name,attr"`
}

type xmlData struct {
	Key   string `xml:"key,attr"`
	Value string `xml:",chardata"`
}

type xmlNode struct {
	ID   string    `xml:"id,attr"`
	Data []xmlData `xml:"data"`
}

type xmlEdge struct {
	Source string    `xml:"source,attr"`
	Target string    `xml:"target,attr"`
	ID     string    `xml:"id,attr"`
	Data   []xmlData `xml:"data"`
}

type latLon struct {
	lat, lon float64
}

type geomPointE7 struct {
	lat, lon int32
}

type builtEdge struct {
	target    uint32
	length    float32
	speed     float32
	class     uint8 // dynamic index during parsing, remapped to sorted table before writing
	key       uint8
	geomCount uint16
}

type builtGraph struct {
	classNames  []string
	nodeOSM     []uint64
	nodeLatE7   []int32
	nodeLonE7   []int32
	offsets     []uint32
	edges       []builtEdge
	geomPts     []geomPointE7
	simplifyEps float64

	rawClassCounts map[string]int
	pairCounts     map[uint64]uint16
	selfLoops      int
	speedPresent   int
	geomEdges      int
	interiorRaw    int
	interiorKept   int
	maxInterior    int
	zeroOrNegLen   int
	nanCoords      int
}

type reportFile struct {
	Nodes                        int            `json:"nodes"`
	Edges                        int            `json:"edges"`
	EdgesByClass                 map[string]int `json:"edges_by_class"`
	EdgesByClassNormalized       map[string]int `json:"edges_by_class_normalized"`
	ZeroOrNegativeLength         int            `json:"zero_or_negative_length"`
	NaNCoords                    int            `json:"nan_coords"`
	Bytes                        int64          `json:"bytes"`
	SelfLoops                    int            `json:"self_loops"`
	ParallelEdgeGroups           int            `json:"parallel_edge_groups"`
	ParallelEdgeEntries          int            `json:"parallel_edge_entries"`
	ParallelEdgesExtra           int            `json:"parallel_edges_extra"`
	SpeedKPHPresent              int            `json:"speed_kph_present"`
	EdgesWithGeometry            int            `json:"edges_with_geometry"`
	GeometryInteriorPointsRaw    int            `json:"geometry_interior_points_raw"`
	GeometryInteriorPointsStored int            `json:"geometry_interior_points_stored"`
	GeometryMaxInteriorPerEdge   int            `json:"geometry_max_interior_per_edge"`
	SimplifyEpsilonM             float64        `json:"simplify_epsilon_m"`
	NormalizedClassCount         int            `json:"normalized_class_count"`
	RawClassCount                int            `json:"raw_class_count"`
	NormalizedClasses            []string       `json:"normalized_classes"`
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "buildgraph: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	inPath := flag.String("in", "data/blr_drive.graphml", "input OSMnx GraphML file")
	outBin := flag.String("out", "data/graph.bin", "output compact binary graph")
	outReport := flag.String("report", "data/graph_report.json", "output JSON report")
	epsMeters := flag.Float64("simplify-m", 2.0, "Douglas-Peucker tolerance in meters for interior geometry points")
	flag.Parse()
	if *epsMeters < 0 || math.IsNaN(*epsMeters) || math.IsInf(*epsMeters, 0) {
		return fmt.Errorf("invalid simplification tolerance %v", *epsMeters)
	}

	t0 := time.Now()
	bg, err := parseGraphML(*inPath, *epsMeters)
	if err != nil {
		return err
	}
	if bg.zeroOrNegLen != 0 || bg.nanCoords != 0 {
		return fmt.Errorf("invalid input data: zero_or_negative_length=%d nan_coords=%d", bg.zeroOrNegLen, bg.nanCoords)
	}
	if err := validateBuiltGraph(bg); err != nil {
		return err
	}

	sizeBytes, err := writeGraphBin(*outBin, bg)
	if err != nil {
		return fmt.Errorf("write %s: %w", *outBin, err)
	}

	rep, err := makeReport(bg, sizeBytes)
	if err != nil {
		return err
	}
	if err := writeReport(*outReport, rep); err != nil {
		return fmt.Errorf("write %s: %w", *outReport, err)
	}

	fmt.Printf("nodes: %d\n", rep.Nodes)
	fmt.Printf("edges: %d\n", rep.Edges)
	fmt.Printf("classes: %d raw, %d normalized\n", rep.RawClassCount, rep.NormalizedClassCount)
	fmt.Printf("parallel edges: %d groups, %d entries (%d extra)\n", rep.ParallelEdgeGroups, rep.ParallelEdgeEntries, rep.ParallelEdgesExtra)
	fmt.Printf("geometry: %d edges, %d -> %d interior points (max %d/edge, epsilon %.2f m)\n",
		rep.EdgesWithGeometry, rep.GeometryInteriorPointsRaw, rep.GeometryInteriorPointsStored, rep.GeometryMaxInteriorPerEdge, rep.SimplifyEpsilonM)
	fmt.Printf("graph.bin: %d bytes (%.2f MiB) in %s\n", rep.Bytes, float64(rep.Bytes)/(1024*1024), time.Since(t0).Round(time.Millisecond))
	fmt.Printf("report: %s\n", *outReport)
	return nil
}

func parseGraphML(path string, epsMeters float64) (*builtGraph, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	bg := &builtGraph{
		simplifyEps:    epsMeters,
		rawClassCounts: make(map[string]int),
		pairCounts:     make(map[uint64]uint16),
	}
	dec := xml.NewDecoder(f)
	keyNames := map[string]map[string]string{} // for -> key id -> attr.name
	idToIndex := make(map[uint64]uint32)
	classIndex := make(map[string]uint8)
	classNames := make([]string, 0, 32)
	sourceCounts := make([]uint32, 0)
	lastSource := -1
	sawNode := false
	sawEdge := false
	edgeNumber := 0

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse GraphML: %w", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "key":
			var k xmlKey
			if err := dec.DecodeElement(&k, &se); err != nil {
				return nil, fmt.Errorf("decode <key>: %w", err)
			}
			if k.For == "node" || k.For == "edge" {
				if keyNames[k.For] == nil {
					keyNames[k.For] = make(map[string]string)
				}
				keyNames[k.For][k.ID] = k.Name
			}

		case "node":
			var xn xmlNode
			if err := dec.DecodeElement(&xn, &se); err != nil {
				return nil, fmt.Errorf("decode node: %w", err)
			}
			sawNode = true
			if sawEdge {
				return nil, fmt.Errorf("node %s appears after edges; expected all nodes first", xn.ID)
			}
			osmID, err := strconv.ParseUint(strings.TrimSpace(xn.ID), 10, 64)
			if err != nil {
				return nil, fmt.Errorf("invalid node id %q: %w", xn.ID, err)
			}
			if _, dup := idToIndex[osmID]; dup {
				return nil, fmt.Errorf("duplicate node id %d", osmID)
			}
			var latStr, lonStr string
			var haveLat, haveLon bool
			for _, d := range xn.Data {
				switch keyNames["node"][d.Key] {
				case "y":
					latStr, haveLat = strings.TrimSpace(d.Value), true
				case "x":
					lonStr, haveLon = strings.TrimSpace(d.Value), true
				}
			}
			if !haveLat || !haveLon {
				return nil, fmt.Errorf("node %d missing y/x coordinates", osmID)
			}
			lat, err := strconv.ParseFloat(latStr, 64)
			if err != nil {
				return nil, fmt.Errorf("node %d invalid latitude %q: %w", osmID, latStr, err)
			}
			lon, err := strconv.ParseFloat(lonStr, 64)
			if err != nil {
				return nil, fmt.Errorf("node %d invalid longitude %q: %w", osmID, lonStr, err)
			}
			if !isFinite(lat) || !isFinite(lon) || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
				bg.nanCoords++
				lat, lon = 0, 0
			}
			qLat, ok1 := coordToE7(lat)
			qLon, ok2 := coordToE7(lon)
			if !ok1 || !ok2 {
				return nil, fmt.Errorf("node %d coordinates out of E7 range", osmID)
			}
			idx := uint32(len(bg.nodeOSM))
			idToIndex[osmID] = idx
			bg.nodeOSM = append(bg.nodeOSM, osmID)
			bg.nodeLatE7 = append(bg.nodeLatE7, qLat)
			bg.nodeLonE7 = append(bg.nodeLonE7, qLon)
			sourceCounts = append(sourceCounts, 0)

		case "edge":
			var xe xmlEdge
			if err := dec.DecodeElement(&xe, &se); err != nil {
				return nil, fmt.Errorf("decode edge: %w", err)
			}
			if !sawNode {
				return nil, fmt.Errorf("edge appears before any node")
			}
			sawEdge = true
			edgeNumber++
			srcID, err := strconv.ParseUint(strings.TrimSpace(xe.Source), 10, 64)
			if err != nil {
				return nil, fmt.Errorf("edge %d invalid source %q: %w", edgeNumber, xe.Source, err)
			}
			dstID, err := strconv.ParseUint(strings.TrimSpace(xe.Target), 10, 64)
			if err != nil {
				return nil, fmt.Errorf("edge %d invalid target %q: %w", edgeNumber, xe.Target, err)
			}
			src, ok := idToIndex[srcID]
			if !ok {
				return nil, fmt.Errorf("edge %d references unknown source node %d", edgeNumber, srcID)
			}
			dst, ok := idToIndex[dstID]
			if !ok {
				return nil, fmt.Errorf("edge %d references unknown target node %d", edgeNumber, dstID)
			}
			if int(src) < lastSource {
				return nil, fmt.Errorf("edge %d: edges are not grouped by source node (source %d after %d)", edgeNumber, src, lastSource)
			}
			lastSource = int(src)
			sourceCounts[src]++

			var lengthStr, classStr, geomStr, speedStr string
			var haveLength, haveSpeed bool
			for _, d := range xe.Data {
				switch keyNames["edge"][d.Key] {
				case "length":
					lengthStr, haveLength = strings.TrimSpace(d.Value), true
				case "highway":
					classStr = d.Value
				case "geometry":
					geomStr = d.Value
				case "speed_kph":
					speedStr, haveSpeed = strings.TrimSpace(d.Value), true
				}
			}
			if !haveLength {
				return nil, fmt.Errorf("edge %d missing length", edgeNumber)
			}
			length, err := strconv.ParseFloat(lengthStr, 64)
			if err != nil {
				return nil, fmt.Errorf("edge %d invalid length %q: %w", edgeNumber, lengthStr, err)
			}
			if !(length > 0) || !isFinite(length) {
				bg.zeroOrNegLen++
				length = 0
			}
			var speed float64
			if haveSpeed && speedStr != "" {
				speed, err = strconv.ParseFloat(speedStr, 64)
				if err != nil || !isFinite(speed) || speed < 0 {
					return nil, fmt.Errorf("edge %d invalid speed_kph %q", edgeNumber, speedStr)
				}
				if speed > 0 {
					bg.speedPresent++
				}
			}

			keyStr := strings.TrimSpace(xe.ID)
			if keyStr == "" {
				keyStr = "0"
			}
			keyNum, err := strconv.Atoi(keyStr)
			if err != nil || keyNum < 0 || keyNum > 255 {
				return nil, fmt.Errorf("edge %d invalid edge key %q", edgeNumber, xe.ID)
			}

			rawClass := strings.TrimSpace(classStr)
			rawKey := rawClass
			if rawKey == "" {
				rawKey = "road"
			}
			bg.rawClassCounts[rawKey]++

			normClass := normalizeHighway(rawClass)
			ci, exists := classIndex[normClass]
			if !exists {
				if len(classNames) >= 256 {
					return nil, fmt.Errorf("more than 256 normalized highway classes")
				}
				ci = uint8(len(classNames))
				classIndex[normClass] = ci
				classNames = append(classNames, normClass)
			}

			var rawInterior []latLon
			if strings.TrimSpace(geomStr) != "" {
				pts, err := parseLineString(geomStr)
				if err != nil {
					return nil, fmt.Errorf("edge %d invalid geometry: %w", edgeNumber, err)
				}
				if len(pts) < 2 {
					return nil, fmt.Errorf("edge %d geometry has fewer than 2 points", edgeNumber)
				}
				bg.geomEdges++
				rawInterior = pts[1 : len(pts)-1]
			}
			bg.interiorRaw += len(rawInterior)

			start := latLon{
				lat: float64(bg.nodeLatE7[src]) / 1e7,
				lon: float64(bg.nodeLonE7[src]) / 1e7,
			}
			end := latLon{
				lat: float64(bg.nodeLatE7[dst]) / 1e7,
				lon: float64(bg.nodeLonE7[dst]) / 1e7,
			}
			simp := simplifyInterior(rawInterior, start, end, epsMeters)
			if len(simp) > 65535 {
				return nil, fmt.Errorf("edge %d has %d simplified interior points (max 65535)", edgeNumber, len(simp))
			}
			for _, p := range simp {
				qLat, ok1 := coordToE7(p.lat)
				qLon, ok2 := coordToE7(p.lon)
				if !ok1 || !ok2 {
					return nil, fmt.Errorf("edge %d geometry coordinate out of E7 range", edgeNumber)
				}
				bg.geomPts = append(bg.geomPts, geomPointE7{lat: qLat, lon: qLon})
			}
			bg.interiorKept += len(simp)
			if len(simp) > bg.maxInterior {
				bg.maxInterior = len(simp)
			}

			bg.edges = append(bg.edges, builtEdge{
				target:    dst,
				length:    float32(length),
				speed:     float32(speed),
				class:     ci,
				key:       uint8(keyNum),
				geomCount: uint16(len(simp)),
			})

			pairKey := uint64(src)<<32 | uint64(dst)
			bg.pairCounts[pairKey]++
			if src == dst {
				bg.selfLoops++
			}

		case "graph":
			// Metadata <data> children carry no graph topology; the token loop
			// visits nested <node>/<edge> elements as usual.
		}
	}

	if len(bg.nodeOSM) == 0 || len(bg.edges) == 0 {
		return nil, fmt.Errorf("graph has no nodes or no edges")
	}

	// Sort the normalized class table and remap edge class indices.
	bg.classNames = append([]string(nil), classNames...)
	sort.Strings(bg.classNames)
	sortedIndex := make(map[string]uint8, len(bg.classNames))
	for i, name := range bg.classNames {
		sortedIndex[name] = uint8(i)
	}
	remap := make([]uint8, len(classNames))
	for old, name := range classNames {
		remap[old] = sortedIndex[name]
	}
	for i := range bg.edges {
		bg.edges[i].class = remap[bg.edges[i].class]
	}

	// Derive CSR offsets from per-source edge counts. Because edges were
	// appended in nondecreasing source order, edge IDs already match CSR order.
	bg.offsets = make([]uint32, len(bg.nodeOSM)+1)
	var acc uint64
	for u, c := range sourceCounts {
		acc += uint64(c)
		bg.offsets[u+1] = uint32(acc)
	}
	if acc != uint64(len(bg.edges)) {
		return nil, fmt.Errorf("internal error: source counts sum to %d, have %d edges", acc, len(bg.edges))
	}
	return bg, nil
}

func isFinite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func coordToE7(deg float64) (int32, bool) {
	v := math.Round(deg * 1e7)
	if math.IsNaN(v) || v < math.MinInt32 || v > math.MaxInt32 {
		return 0, false
	}
	return int32(v), true
}

// knownHighwayClasses are the normalized highway values accepted into the
// class table. Anything else falls back to "road".
var knownHighwayClasses = map[string]bool{
	"motorway": true, "motorway_link": true,
	"trunk": true, "trunk_link": true,
	"primary": true, "primary_link": true,
	"secondary": true, "secondary_link": true,
	"tertiary": true, "tertiary_link": true,
	"unclassified": true, "residential": true, "living_street": true,
	"service": true, "road": true, "busway": true,
}

// normalizeHighway reduces an OSMnx GraphML highway attribute to its primary
// (first) class. OSMnx writes list-valued tags as Python list reprs such as
// "['residential', 'living_street']". Empty or unknown values fall back to
// "road".
func normalizeHighway(raw string) string {
	cand := ""
	s := strings.TrimSpace(raw)
	if s == "" {
		return "road"
	}
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		inner := strings.TrimSpace(s[1 : len(s)-1])
		if len(inner) > 0 && (inner[0] == '\'' || inner[0] == '"') {
			quote := inner[0]
			if end := strings.IndexByte(inner[1:], quote); end >= 0 {
				cand = strings.TrimSpace(inner[1 : 1+end])
			}
		}
		if cand == "" {
			if i := strings.IndexByte(inner, ','); i >= 0 {
				inner = inner[:i]
			}
			cand = strings.Trim(strings.TrimSpace(inner), "'\" ")
		}
	} else {
		cand = s
	}
	if !knownHighwayClasses[cand] {
		return "road"
	}
	return cand
}

// parseLineString parses WKT "LINESTRING (lon lat, lon lat, ...)" into
// (lat, lon) points.
func parseLineString(wkt string) ([]latLon, error) {
	s := strings.TrimSpace(wkt)
	const prefix = "LINESTRING"
	if !strings.HasPrefix(s, prefix) {
		return nil, fmt.Errorf("not a LINESTRING")
	}
	s = strings.TrimSpace(s[len(prefix):])
	if len(s) < 2 || s[0] != '(' || s[len(s)-1] != ')' {
		return nil, fmt.Errorf("missing LINESTRING parentheses")
	}
	body := strings.TrimSpace(s[1 : len(s)-1])
	if body == "" {
		return nil, fmt.Errorf("empty LINESTRING")
	}
	parts := strings.Split(body, ",")
	pts := make([]latLon, 0, len(parts))
	for i, part := range parts {
		fields := strings.Fields(part)
		if len(fields) != 2 {
			return nil, fmt.Errorf("coordinate %d has %d fields, want 2", i, len(fields))
		}
		lon, err := strconv.ParseFloat(fields[0], 64)
		if err != nil {
			return nil, fmt.Errorf("coordinate %d longitude: %w", i, err)
		}
		lat, err := strconv.ParseFloat(fields[1], 64)
		if err != nil {
			return nil, fmt.Errorf("coordinate %d latitude: %w", i, err)
		}
		if !isFinite(lat) || !isFinite(lon) || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
			return nil, fmt.Errorf("coordinate %d out of range", i)
		}
		pts = append(pts, latLon{lat: lat, lon: lon})
	}
	return pts, nil
}

// simplifyInterior runs Douglas-Peucker in local equirectangular meters with
// both endpoints pinned (endpoints are never stored; they come from the node
// table). It returns the surviving subset of interior, in original order.
func simplifyInterior(interior []latLon, start, end latLon, epsMeters float64) []latLon {
	if len(interior) == 0 {
		return nil
	}
	n := len(interior) + 2
	const metersPerDegLat = 111320.0
	cosLat := math.Cos((start.lat + end.lat) * 0.5 * math.Pi / 180)
	kx := metersPerDegLat * cosLat
	ky := metersPerDegLat

	pts := make([]latLon, n)
	pts[0] = start
	copy(pts[1:], interior)
	pts[n-1] = end
	xs := make([]float64, n)
	ys := make([]float64, n)
	for i, p := range pts {
		xs[i] = p.lon * kx
		ys[i] = p.lat * ky
	}

	keep := make([]bool, n)
	keep[0] = true
	keep[n-1] = true
	type span struct{ i, j int }
	stack := make([]span, 1, 32)
	stack[0] = span{0, n - 1}
	for len(stack) > 0 {
		sp := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if sp.j <= sp.i+1 {
			continue
		}
		ax, ay := xs[sp.i], ys[sp.i]
		bx, by := xs[sp.j], ys[sp.j]
		dx, dy := bx-ax, by-ay
		segLen2 := dx*dx + dy*dy
		maxD := -1.0
		maxK := -1
		for k := sp.i + 1; k < sp.j; k++ {
			px, py := xs[k], ys[k]
			var d float64
			if segLen2 == 0 {
				d = math.Hypot(px-ax, py-ay)
			} else {
				t := ((px-ax)*dx + (py-ay)*dy) / segLen2
				if t < 0 {
					t = 0
				} else if t > 1 {
					t = 1
				}
				d = math.Hypot(px-(ax+t*dx), py-(ay+t*dy))
			}
			if d > maxD {
				maxD = d
				maxK = k
			}
		}
		if maxK >= 0 && maxD > epsMeters {
			keep[maxK] = true
			stack = append(stack, span{maxK, sp.j}, span{sp.i, maxK})
		}
	}
	out := make([]latLon, 0, len(interior))
	for k := 1; k < n-1; k++ {
		if keep[k] {
			out = append(out, interior[k-1])
		}
	}
	return out
}

func validateBuiltGraph(bg *builtGraph) error {
	n := len(bg.nodeOSM)
	m := len(bg.edges)
	if len(bg.nodeLatE7) != n || len(bg.nodeLonE7) != n || len(bg.offsets) != n+1 {
		return fmt.Errorf("internal error: inconsistent node/offset sizes")
	}
	if len(bg.offsets) == 0 || bg.offsets[0] != 0 || bg.offsets[n] != uint32(m) {
		return fmt.Errorf("internal error: invalid CSR endpoints")
	}
	if len(bg.geomPts) != bg.interiorKept {
		return fmt.Errorf("internal error: geometry point count mismatch")
	}
	if len(bg.classNames) > 256 {
		return fmt.Errorf("internal error: too many classes")
	}
	sumRaw := 0
	for _, c := range bg.rawClassCounts {
		sumRaw += c
	}
	normCounts := make([]int, len(bg.classNames))
	for _, e := range bg.edges {
		if int(e.class) >= len(bg.classNames) {
			return fmt.Errorf("internal error: edge class index out of range")
		}
		normCounts[e.class]++
	}
	sumNorm := 0
	for _, c := range normCounts {
		sumNorm += c
	}
	if sumRaw != m || sumNorm != m {
		return fmt.Errorf("internal error: class counts sum to %d/%d, want %d", sumRaw, sumNorm, m)
	}
	return nil
}

func writeGraphBin(path string, bg *builtGraph) (size int64, err error) {
	n := len(bg.nodeOSM)
	m := len(bg.edges)
	if uint64(n) > math.MaxUint32 || uint64(m) > math.MaxUint32 || uint64(len(bg.geomPts)) > math.MaxUint32 {
		return 0, fmt.Errorf("graph exceeds uint32 format limits")
	}
	f, err := os.Create(path)
	if err != nil {
		return 0, err
	}
	closed := false
	defer func() {
		if !closed {
			if cerr := f.Close(); err == nil && cerr != nil {
				err = cerr
			}
		}
	}()
	w := bufio.NewWriterSize(f, 1<<20)
	le := binary.LittleEndian

	var hdr [cg.HeaderSize]byte
	copy(hdr[0:8], cg.FormatMagic)
	le.PutUint32(hdr[8:12], cg.FormatVersion)
	le.PutUint32(hdr[12:16], uint32(cg.HeaderSize))
	le.PutUint32(hdr[16:20], uint32(n))
	le.PutUint32(hdr[20:24], uint32(m))
	le.PutUint32(hdr[24:28], uint32(len(bg.classNames)))
	le.PutUint32(hdr[28:32], uint32(len(bg.geomPts)))
	le.PutUint64(hdr[32:40], math.Float64bits(bg.simplifyEps))
	// bytes 40..63 are flags/reserved zeros
	if _, err := w.Write(hdr[:]); err != nil {
		return 0, err
	}

	writeLE := func(v any) error { return binary.Write(w, le, v) }
	for _, name := range bg.classNames {
		if len(name) == 0 || len(name) > math.MaxUint16 {
			return 0, fmt.Errorf("invalid class string length %d", len(name))
		}
		if err := writeLE(uint16(len(name))); err != nil {
			return 0, err
		}
		if _, err := w.WriteString(name); err != nil {
			return 0, err
		}
	}
	if err := writeLE(bg.nodeOSM); err != nil {
		return 0, err
	}
	if err := writeLE(bg.nodeLatE7); err != nil {
		return 0, err
	}
	if err := writeLE(bg.nodeLonE7); err != nil {
		return 0, err
	}
	if err := writeLE(bg.offsets); err != nil {
		return 0, err
	}

	targets := make([]uint32, m)
	lengths := make([]float32, m)
	speeds := make([]float32, m)
	classIdx := make([]uint8, m)
	keys := make([]uint8, m)
	geomCounts := make([]uint16, m)
	for i, e := range bg.edges {
		targets[i] = e.target
		lengths[i] = e.length
		speeds[i] = e.speed
		classIdx[i] = e.class
		keys[i] = e.key
		geomCounts[i] = e.geomCount
	}
	if err := writeLE(targets); err != nil {
		return 0, err
	}
	if err := writeLE(lengths); err != nil {
		return 0, err
	}
	if err := writeLE(speeds); err != nil {
		return 0, err
	}
	if err := writeLE(classIdx); err != nil {
		return 0, err
	}
	if err := writeLE(keys); err != nil {
		return 0, err
	}
	if err := writeLE(geomCounts); err != nil {
		return 0, err
	}
	pts := make([]int32, 0, 2*len(bg.geomPts))
	for _, p := range bg.geomPts {
		pts = append(pts, p.lat, p.lon)
	}
	if err := writeLE(pts); err != nil {
		return 0, err
	}
	if err := w.Flush(); err != nil {
		return 0, err
	}
	if err := f.Close(); err != nil {
		return 0, err
	}
	closed = true
	st, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return st.Size(), nil
}

func makeReport(bg *builtGraph, sizeBytes int64) (*reportFile, error) {
	m := len(bg.edges)
	normCounts := make(map[string]int, len(bg.classNames))
	for _, e := range bg.edges {
		normCounts[bg.classNames[e.class]]++
	}
	rawCopy := make(map[string]int, len(bg.rawClassCounts))
	rawSum := 0
	for k, v := range bg.rawClassCounts {
		rawCopy[k] = v
		rawSum += v
	}
	normSum := 0
	for _, v := range normCounts {
		normSum += v
	}
	if rawSum != m || normSum != m {
		return nil, fmt.Errorf("class count sums %d/%d do not equal edges %d", rawSum, normSum, m)
	}
	groups, entries, extra := 0, 0, 0
	for _, c := range bg.pairCounts {
		if c > 1 {
			groups++
			entries += int(c)
			extra += int(c) - 1
		}
	}
	rep := &reportFile{
		Nodes:                        len(bg.nodeOSM),
		Edges:                        m,
		EdgesByClass:                 rawCopy,
		EdgesByClassNormalized:       normCounts,
		ZeroOrNegativeLength:         bg.zeroOrNegLen,
		NaNCoords:                    bg.nanCoords,
		Bytes:                        sizeBytes,
		SelfLoops:                    bg.selfLoops,
		ParallelEdgeGroups:           groups,
		ParallelEdgeEntries:          entries,
		ParallelEdgesExtra:           extra,
		SpeedKPHPresent:              bg.speedPresent,
		EdgesWithGeometry:            bg.geomEdges,
		GeometryInteriorPointsRaw:    bg.interiorRaw,
		GeometryInteriorPointsStored: bg.interiorKept,
		GeometryMaxInteriorPerEdge:   bg.maxInterior,
		SimplifyEpsilonM:             bg.simplifyEps,
		NormalizedClassCount:         len(bg.classNames),
		RawClassCount:                len(rawCopy),
		NormalizedClasses:            append([]string(nil), bg.classNames...),
	}
	return rep, nil
}

func writeReport(path string, rep *reportFile) error {
	data, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o644)
}
