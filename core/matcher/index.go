package matcher

import (
	"math"

	"blr-drive-time-map/core/graph"
)

const cellDeg = 0.0025 // ~278 m of latitude; larger than the default 100 m search radius

type segment struct {
	edge   int32
	aLat   float64
	aLon   float64
	bLat   float64
	bLon   float64
	cum    float64 // along-edge length from edge start to aLat/aLon
	length float64 // geodesic length of this segment
}

// edgeIndex is the read-only edge-geometry segment grid. Segments of one edge
// are contiguous in segments[edgeSegStart[e]:edgeSegStart[e+1]].
type edgeIndex struct {
	data         *graphData
	segments     []segment
	edgeSegStart []int32
	edgeGeomLen  []float64
	cells        map[uint64][]int32
}

func cellIdx(v float64) int {
	return int(math.Floor(v / cellDeg))
}

func cellKey(i, j int) uint64 {
	return uint64(uint32(i))<<32 | uint64(uint32(j))
}

func buildEdgeIndex(g *graph.Graph, data *graphData) *edgeIndex {
	m := g.NumEdges()
	idx := &edgeIndex{
		data:         data,
		segments:     make([]segment, 0, m+g.NumInteriorPoints()),
		edgeSegStart: make([]int32, m+1),
		edgeGeomLen:  make([]float64, m),
		cells:        make(map[uint64][]int32, 1<<16),
	}
	buf := make([]graph.Point, 0, 16)
	for e := 0; e < m; e++ {
		idx.edgeSegStart[e] = int32(len(idx.segments))
		buf = g.AppendEdgeGeometry(buf[:0], e)
		if len(buf) < 2 {
			buf = append(buf, graph.Point{Lat: 0, Lon: 0})
		}
		cum := 0.0
		for i := 1; i < len(buf); i++ {
			a, b := buf[i-1], buf[i]
			l := graph.HaversineMeters(a.Lat, a.Lon, b.Lat, b.Lon)
			segIdx := int32(len(idx.segments))
			idx.segments = append(idx.segments, segment{
				edge: int32(e), aLat: a.Lat, aLon: a.Lon, bLat: b.Lat, bLon: b.Lon,
				cum: cum, length: l,
			})
			cum += l
			latMin, latMax := a.Lat, b.Lat
			if latMin > latMax {
				latMin, latMax = latMax, latMin
			}
			lonMin, lonMax := a.Lon, b.Lon
			if lonMin > lonMax {
				lonMin, lonMax = lonMax, lonMin
			}
			ciMin, ciMax := cellIdx(latMin), cellIdx(latMax)
			cjMin, cjMax := cellIdx(lonMin), cellIdx(lonMax)
			for ci := ciMin; ci <= ciMax; ci++ {
				for cj := cjMin; cj <= cjMax; cj++ {
					k := cellKey(ci, cj)
					idx.cells[k] = append(idx.cells[k], segIdx)
				}
			}
		}
		idx.edgeGeomLen[e] = cum
	}
	idx.edgeSegStart[m] = int32(len(idx.segments))
	return idx
}

// queryWorkspace holds per-worker candidate-query scratch space.
type queryWorkspace struct {
	idx      *edgeIndex
	seen     []uint32
	gen      uint32
	hitEdges []int32
}

func newQueryWorkspace(idx *edgeIndex) *queryWorkspace {
	return &queryWorkspace{
		idx:      idx,
		seen:     make([]uint32, idx.data.m),
		hitEdges: make([]int32, 0, 256),
	}
}

// candidates fills dst (reset first) with every edge whose geometry is within
// radius meters of (lat, lon). Order is unspecified; the caller sorts.
func (qw *queryWorkspace) candidates(lat, lon, radius float64, dst []Candidate) []Candidate {
	dst = dst[:0]
	idx := qw.idx
	qw.gen++
	if qw.gen == 0 {
		clear(qw.seen)
		qw.gen = 1
	}
	degM := idx.data.degM
	cosMax := idx.data.cosMaxAbsLat
	if cosMax < 0.01 {
		cosMax = 0.01
	}
	// Conservative search box around the circle.
	dLat := radius/degM*1.0001 + 1e-12
	dLon := radius/(degM*cosMax)*1.0001 + 1e-12
	ciMin, ciMax := cellIdx(lat-dLat), cellIdx(lat+dLat)
	cjMin, cjMax := cellIdx(lon-dLon), cellIdx(lon+dLon)
	qw.hitEdges = qw.hitEdges[:0]
	for ci := ciMin; ci <= ciMax; ci++ {
		for cj := cjMin; cj <= cjMax; cj++ {
			for _, si := range idx.cells[cellKey(ci, cj)] {
				e := idx.segments[si].edge
				if qw.seen[e] != qw.gen {
					qw.seen[e] = qw.gen
					qw.hitEdges = append(qw.hitEdges, e)
				}
			}
		}
	}
	limit := radius + 1e-9
	for _, e := range qw.hitEdges {
		c := idx.projectEdge(int(e), lat, lon)
		if c.DistM <= limit {
			dst = append(dst, c)
		}
	}
	return dst
}

// projectEdge computes the closest point on edge geometry to (lat, lon).
func (idx *edgeIndex) projectEdge(e int, lat, lon float64) Candidate {
	segs := idx.segments[idx.edgeSegStart[e]:idx.edgeSegStart[e+1]]
	latScale := idx.data.degM
	lonScale := idx.data.degM * math.Cos(lat*math.Pi/180)
	bestDist := math.Inf(1)
	bestT := 0.0
	bestSeg := 0
	for i := range segs {
		s := &segs[i]
		ya := (s.aLat - lat) * latScale
		xa := (s.aLon - lon) * lonScale
		yb := (s.bLat - lat) * latScale
		xb := (s.bLon - lon) * lonScale
		dx := xb - xa
		dy := yb - ya
		l2 := dx*dx + dy*dy
		t := 0.0
		if l2 > 0 {
			t = -(xa*dx + ya*dy) / l2
			if t < 0 {
				t = 0
			} else if t > 1 {
				t = 1
			}
		}
		cx := xa + t*dx
		cy := ya + t*dy
		d := math.Sqrt(cx*cx + cy*cy)
		if d < bestDist {
			bestDist = d
			bestT = t
			bestSeg = i
		}
	}
	s := &segs[bestSeg]
	total := idx.edgeGeomLen[e]
	frac := 0.0
	if total > 0 {
		frac = (s.cum + bestT*s.length) / total
		if frac < 0 {
			frac = 0
		} else if frac > 1 {
			frac = 1
		}
	}
	return Candidate{
		Edge:    e,
		Frac:    frac,
		DistM:   bestDist,
		ProjLat: s.aLat + bestT*(s.bLat-s.aLat),
		ProjLon: s.aLon + bestT*(s.bLon-s.aLon),
	}
}
