// Package graph implements the compact Bengaluru road graph loader and
// routing primitives (Dijkstra, A*, Yen k-shortest paths).
//
// The package uses only the Go standard library and is safe to compile to
// WebAssembly: the binary format is little-endian and can be loaded from an
// in-memory []byte with LoadBytes.
package graph

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"sort"
)

const (
	// FormatMagic identifies the graph.bin format.
	FormatMagic = "BLRGRPH1"
	// FormatVersion is the current graph.bin version.
	FormatVersion = 1
	// HeaderSize is the fixed little-endian header size in bytes.
	HeaderSize = 64
	// EarthRadiusMeters is the spherical Earth radius used by OSMnx and by
	// this package for great-circle distances.
	EarthRadiusMeters = 6371000.0
	// HeuristicSlack slightly shrinks straight-line distance heuristics so
	// float32 edge lengths cannot make them exceed true edge costs.
	HeuristicSlack = 1e-6

	coordScale = 1e7
)

// Point is a geographic coordinate in degrees. Lat is latitude (north
// positive), Lon is longitude (east positive).
type Point struct {
	Lat float64
	Lon float64
}

// Graph is an immutable compact road graph.
//
// Nodes are numbered 0..NumNodes()-1 in GraphML file order. Edges are numbered
// 0..NumEdges()-1 in CSR order: edges are grouped by source node, so for a
// node u its outgoing edge IDs are OutRange(u). Edge IDs are stable indices
// into every edge array.
type Graph struct {
	classes       []string
	nodeOSM       []uint64
	nodeLatE7     []int32
	nodeLonE7     []int32
	offsets       []uint32 // len numNodes+1, CSR offsets into edge arrays
	targets       []uint32 // len numEdges
	lengths       []float32
	speeds        []float32 // speed_kph; 0 means unknown/absent
	edgeClass     []uint8
	edgeKey       []uint8  // OSMnx parallel-edge key
	geomOffsets   []uint32 // len numEdges+1, prefix sums into geomPts (in points)
	geomPts       []int32  // pairs [latE7, lonE7] for interior geometry points
	simplifyEpsM  float64
	interiorCount int
}

// Load reads and validates a graph.bin file from disk.
func Load(path string) (*Graph, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	g, err := LoadBytes(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return g, nil
}

// LoadBytes parses and validates an in-memory graph.bin image. The returned
// Graph does not retain data.
func LoadBytes(data []byte) (*Graph, error) {
	if len(data) < HeaderSize {
		return nil, fmt.Errorf("graph: file too short (%d bytes)", len(data))
	}
	if string(data[0:8]) != FormatMagic {
		return nil, fmt.Errorf("graph: bad magic %q", string(data[0:8]))
	}
	le := binary.LittleEndian
	version := le.Uint32(data[8:12])
	if version != FormatVersion {
		return nil, fmt.Errorf("graph: unsupported version %d", version)
	}
	headerSize := le.Uint32(data[12:16])
	if headerSize != HeaderSize {
		return nil, fmt.Errorf("graph: unsupported header size %d", headerSize)
	}
	numNodesU := le.Uint32(data[16:20])
	numEdgesU := le.Uint32(data[20:24])
	numClassesU := le.Uint32(data[24:28])
	numInteriorU := le.Uint32(data[28:32])
	simplifyEps := math.Float64frombits(le.Uint64(data[32:40]))
	flags := le.Uint32(data[40:44])
	if flags != 0 {
		return nil, fmt.Errorf("graph: unsupported flags 0x%x", flags)
	}
	if le.Uint32(data[44:48]) != 0 || le.Uint64(data[48:56]) != 0 || le.Uint64(data[56:64]) != 0 {
		return nil, fmt.Errorf("graph: nonzero reserved header fields")
	}
	if math.IsNaN(simplifyEps) || math.IsInf(simplifyEps, 0) || simplifyEps < 0 {
		return nil, fmt.Errorf("graph: invalid simplification epsilon %v", simplifyEps)
	}

	off := HeaderSize

	// Class table: repeated (uint16 len, UTF-8 bytes).
	if uint64(numClassesU) > uint64(len(data)-off)/3 {
		return nil, fmt.Errorf("graph: class table exceeds file size")
	}
	classes := make([]string, int(numClassesU))
	for i := range classes {
		if len(data)-off < 2 {
			return nil, fmt.Errorf("graph: truncated class table")
		}
		n := int(le.Uint16(data[off : off+2]))
		off += 2
		if n == 0 || n > len(data)-off {
			return nil, fmt.Errorf("graph: invalid class string length %d", n)
		}
		classes[i] = string(data[off : off+n])
		off += n
	}

	// Fixed-size typed arrays follow. Validate the exact byte count before
	// allocating anything.
	n := uint64(numNodesU)
	m := uint64(numEdgesU)
	p := uint64(numInteriorU)
	need := 16*n + 4*(n+1) + 16*m + 8*p
	if need != uint64(len(data)-off) {
		return nil, fmt.Errorf("graph: payload size mismatch: have %d bytes, need %d", len(data)-off, need)
	}
	// need <= len(data), so every count fits in int on 32-bit wasm as well.
	numNodes := int(numNodesU)
	numEdges := int(numEdgesU)
	numInterior := int(numInteriorU)

	g := &Graph{
		classes:       classes,
		nodeOSM:       make([]uint64, numNodes),
		nodeLatE7:     make([]int32, numNodes),
		nodeLonE7:     make([]int32, numNodes),
		offsets:       make([]uint32, numNodes+1),
		targets:       make([]uint32, numEdges),
		lengths:       make([]float32, numEdges),
		speeds:        make([]float32, numEdges),
		edgeClass:     make([]uint8, numEdges),
		edgeKey:       make([]uint8, numEdges),
		geomOffsets:   make([]uint32, numEdges+1),
		geomPts:       make([]int32, 2*numInterior),
		simplifyEpsM:  simplifyEps,
		interiorCount: numInterior,
	}

	for i := range g.nodeOSM {
		g.nodeOSM[i] = le.Uint64(data[off : off+8])
		off += 8
	}
	for i := range g.nodeLatE7 {
		v := int32(le.Uint32(data[off : off+4]))
		off += 4
		if v < -90*coordScale || v > 90*coordScale {
			return nil, fmt.Errorf("graph: node %d latitude out of range", i)
		}
		g.nodeLatE7[i] = v
	}
	for i := range g.nodeLonE7 {
		v := int32(le.Uint32(data[off : off+4]))
		off += 4
		if v < -180*coordScale || v > 180*coordScale {
			return nil, fmt.Errorf("graph: node %d longitude out of range", i)
		}
		g.nodeLonE7[i] = v
	}
	for i := range g.offsets {
		g.offsets[i] = le.Uint32(data[off : off+4])
		off += 4
	}
	if g.offsets[0] != 0 || g.offsets[numNodes] != numEdgesU {
		return nil, fmt.Errorf("graph: invalid CSR endpoints (%d, %d)", g.offsets[0], g.offsets[numNodes])
	}
	for i := 0; i < numNodes; i++ {
		if g.offsets[i] > g.offsets[i+1] {
			return nil, fmt.Errorf("graph: CSR offsets decrease at node %d", i)
		}
	}
	for i := range g.targets {
		v := le.Uint32(data[off : off+4])
		off += 4
		if v >= numNodesU {
			return nil, fmt.Errorf("graph: edge %d target %d out of range", i, v)
		}
		g.targets[i] = v
	}
	for i := range g.lengths {
		bits := le.Uint32(data[off : off+4])
		off += 4
		f := math.Float32frombits(bits)
		if math.IsNaN(float64(f)) || math.IsInf(float64(f), 0) || f <= 0 {
			return nil, fmt.Errorf("graph: edge %d has invalid length %v", i, f)
		}
		g.lengths[i] = f
	}
	for i := range g.speeds {
		bits := le.Uint32(data[off : off+4])
		off += 4
		f := math.Float32frombits(bits)
		if math.IsNaN(float64(f)) || math.IsInf(float64(f), 0) || f < 0 {
			return nil, fmt.Errorf("graph: edge %d has invalid speed %v", i, f)
		}
		g.speeds[i] = f
	}
	for i := range g.edgeClass {
		c := data[off]
		off++
		if int(c) >= len(classes) {
			return nil, fmt.Errorf("graph: edge %d class index %d out of range", i, c)
		}
		g.edgeClass[i] = c
	}
	copy(g.edgeKey, data[off:off+numEdges])
	off += numEdges

	// Geometry: per-edge uint16 interior counts, then packed interior points.
	g.geomOffsets[0] = 0
	var acc uint64
	for i := 0; i < numEdges; i++ {
		cnt := uint64(le.Uint16(data[off : off+2]))
		off += 2
		acc += cnt
		if acc > p {
			return nil, fmt.Errorf("graph: geometry counts exceed declared interior points")
		}
		g.geomOffsets[i+1] = uint32(acc)
	}
	if acc != p {
		return nil, fmt.Errorf("graph: geometry counts sum to %d, header says %d", acc, p)
	}
	for i := range g.geomPts {
		g.geomPts[i] = int32(le.Uint32(data[off : off+4]))
		off += 4
	}
	for i := 0; i < numInterior; i++ {
		lat := g.geomPts[2*i]
		lon := g.geomPts[2*i+1]
		if lat < -90*coordScale || lat > 90*coordScale || lon < -180*coordScale || lon > 180*coordScale {
			return nil, fmt.Errorf("graph: geometry point %d out of range", i)
		}
	}
	if off != len(data) {
		return nil, fmt.Errorf("graph: trailing data after payload")
	}
	return g, nil
}

// NumNodes returns the number of nodes.
func (g *Graph) NumNodes() int { return len(g.nodeOSM) }

// NumEdges returns the number of directed edge entries (including parallel
// edges and self-loops).
func (g *Graph) NumEdges() int { return len(g.targets) }

// NumClasses returns the number of normalized highway classes.
func (g *Graph) NumClasses() int { return len(g.classes) }

// NumInteriorPoints returns the total number of stored interior geometry
// points. Edge endpoints are stored once per node, not here.
func (g *Graph) NumInteriorPoints() int { return g.interiorCount }

// SimplifyEpsilonMeters returns the Douglas-Peucker tolerance recorded in the
// file's header.
func (g *Graph) SimplifyEpsilonMeters() float64 { return g.simplifyEpsM }

// Classes returns a copy of the normalized highway class table. Class indices
// are positions in this slice.
func (g *Graph) Classes() []string {
	out := make([]string, len(g.classes))
	copy(out, g.classes)
	return out
}

// Class returns the normalized highway class name at index idx.
func (g *Graph) Class(idx int) string { return g.classes[idx] }

// NodeOSMID returns the OpenStreetMap node ID for node index node.
func (g *Graph) NodeOSMID(node int) int64 { return int64(g.nodeOSM[node]) }

// FindNodeByOSMID finds the internal node index for an OSM node ID. It is a
// linear scan intended for occasional lookups, not hot loops.
func (g *Graph) FindNodeByOSMID(osmID int64) (int, bool) {
	if osmID < 0 {
		return -1, false
	}
	want := uint64(osmID)
	for i, id := range g.nodeOSM {
		if id == want {
			return i, true
		}
	}
	return -1, false
}

// NodeLatLon returns node coordinates in degrees.
func (g *Graph) NodeLatLon(node int) (lat, lon float64) {
	return float64(g.nodeLatE7[node]) / coordScale, float64(g.nodeLonE7[node]) / coordScale
}

// OutRange returns the half-open range [start, end) of edge IDs leaving node.
// Edge IDs are contiguous because the graph is stored in CSR order.
func (g *Graph) OutRange(node int) (start, end int) {
	return int(g.offsets[node]), int(g.offsets[node+1])
}

// EdgeSource returns the source node of edgeID. Because edges are grouped by
// source, this is a binary search over the CSR offsets (O(log N)).
func (g *Graph) EdgeSource(edgeID int) int {
	if edgeID < 0 || edgeID >= len(g.targets) {
		panic("graph: edge ID out of range")
	}
	e := uint32(edgeID)
	return sort.Search(len(g.nodeOSM), func(i int) bool { return g.offsets[i+1] > e })
}

// EdgeTarget returns the target node of edgeID.
func (g *Graph) EdgeTarget(edgeID int) int { return int(g.targets[edgeID]) }

// EdgeEndpoints returns (source, target) node indices of edgeID.
func (g *Graph) EdgeEndpoints(edgeID int) (source, target int) {
	return g.EdgeSource(edgeID), int(g.targets[edgeID])
}

// EdgeLength returns the edge length in meters.
func (g *Graph) EdgeLength(edgeID int) float64 { return float64(g.lengths[edgeID]) }

// EdgeSpeedKPH returns the stored speed_kph, or 0 if the source graph had no
// speed for this edge.
func (g *Graph) EdgeSpeedKPH(edgeID int) float64 { return float64(g.speeds[edgeID]) }

// EdgeHasSpeed reports whether edgeID has a stored speed_kph value.
func (g *Graph) EdgeHasSpeed(edgeID int) bool { return g.speeds[edgeID] > 0 }

// EdgeClassIndex returns the normalized highway class index of edgeID.
func (g *Graph) EdgeClassIndex(edgeID int) int { return int(g.edgeClass[edgeID]) }

// EdgeClass returns the normalized highway class name of edgeID. List-valued
// GraphML highway tags were reduced to their primary (first) class at build
// time; missing/empty tags were normalized to "road".
func (g *Graph) EdgeClass(edgeID int) string { return g.classes[g.edgeClass[edgeID]] }

// EdgeKey returns the OSMnx parallel-edge key (the GraphML edge id attribute:
// 0 for the first edge between an ordered node pair, 1 for the second, ...).
func (g *Graph) EdgeKey(edgeID int) int { return int(g.edgeKey[edgeID]) }

// EdgeGeometryLen returns the number of points in the reconstructed polyline
// for edgeID (endpoints plus stored interior points).
func (g *Graph) EdgeGeometryLen(edgeID int) int {
	return 2 + int(g.geomOffsets[edgeID+1]-g.geomOffsets[edgeID])
}

// EdgeGeometry returns the reconstructed polyline of edgeID: source node,
// stored simplified interior points, target node. Coordinates are (lat, lon)
// degrees. For a straight edge (or a self-loop without geometry) the result
// has two points.
func (g *Graph) EdgeGeometry(edgeID int) []Point {
	n := g.EdgeGeometryLen(edgeID)
	out := make([]Point, 0, n)
	return g.AppendEdgeGeometry(out, edgeID)
}

// AppendEdgeGeometry appends the reconstructed polyline of edgeID to dst and
// returns the extended slice. Endpoints come from the node table; interior
// points come from the simplified geometry table.
func (g *Graph) AppendEdgeGeometry(dst []Point, edgeID int) []Point {
	src, target := g.EdgeEndpoints(edgeID)
	slat, slon := g.NodeLatLon(src)
	tlat, tlon := g.NodeLatLon(target)
	dst = append(dst, Point{Lat: slat, Lon: slon})
	a, b := g.geomOffsets[edgeID], g.geomOffsets[edgeID+1]
	for i := a; i < b; i++ {
		dst = append(dst, Point{
			Lat: float64(g.geomPts[2*uint32(i)]) / coordScale,
			Lon: float64(g.geomPts[2*uint32(i)+1]) / coordScale,
		})
	}
	dst = append(dst, Point{Lat: tlat, Lon: tlon})
	return dst
}

// LengthCost is an edge-cost function returning length in meters. It can be
// passed directly as a CostFunc.
func (g *Graph) LengthCost(edgeID int) float64 { return float64(g.lengths[edgeID]) }

// SpeedTimeCost is an edge-cost function returning travel time in seconds
// using the stored speed_kph (speed 0/unknown yields +Inf).
func (g *Graph) SpeedTimeCost(edgeID int) float64 {
	s := float64(g.speeds[edgeID])
	if s <= 0 {
		return math.Inf(1)
	}
	return float64(g.lengths[edgeID]) / (s / 3.6)
}

// HaversineMeters returns the great-circle distance in meters between two
// coordinates in degrees, using EarthRadiusMeters (the OSMnx radius).
func HaversineMeters(lat1, lon1, lat2, lon2 float64) float64 {
	const degToRad = math.Pi / 180
	p1 := lat1 * degToRad
	p2 := lat2 * degToRad
	dp := (lat2 - lat1) * degToRad
	dl := (lon2 - lon1) * degToRad
	s1 := math.Sin(dp / 2)
	s2 := math.Sin(dl / 2)
	h := s1*s1 + math.Cos(p1)*math.Cos(p2)*s2*s2
	if h < 0 {
		h = 0
	} else if h > 1 {
		h = 1
	}
	return 2 * EarthRadiusMeters * math.Asin(math.Sqrt(h))
}

// NearestNode returns the node with the smallest great-circle distance to
// (lat, lon) and that distance in meters. It is an exhaustive scan (about
// 313k nodes for Bengaluru) and returns (-1, +Inf) for an empty graph. Ties
// resolve to the lower node index.
func (g *Graph) NearestNode(lat, lon float64) (node int, distMeters float64) {
	best := -1
	bestD := math.Inf(1)
	for i := range g.nodeOSM {
		la := float64(g.nodeLatE7[i]) / coordScale
		lo := float64(g.nodeLonE7[i]) / coordScale
		d := HaversineMeters(lat, lon, la, lo)
		if d < bestD {
			bestD = d
			best = i
		}
	}
	return best, bestD
}
