package model

import (
	"fmt"
	"math"

	"blr-drive-time-map/core/graph"
)

// GraphCache holds flat copies of the graph arrays used by the model's
// routing routines. It is immutable after construction and safe for
// concurrent reads.
type GraphCache struct {
	G          *graph.Graph
	N, M       int
	NodeLat    []float64
	NodeLon    []float64
	Offsets    []int32
	EdgeSource []int32
	Targets    []int32
	EdgeLen    []float64
	EdgeClass  []uint16
	ClassNames []string
	ClassIdx   map[string]int

	degM         float64
	heurLatScale float64
	heurLonScale float64
}

// NewGraphCache builds the flat cache from a compact graph.
func NewGraphCache(g *graph.Graph) (*GraphCache, error) {
	if g == nil {
		return nil, fmt.Errorf("model: nil graph")
	}
	n, m := g.NumNodes(), g.NumEdges()
	c := &GraphCache{
		G:          g,
		N:          n,
		M:          m,
		NodeLat:    make([]float64, n),
		NodeLon:    make([]float64, n),
		Offsets:    make([]int32, n+1),
		EdgeSource: make([]int32, m),
		Targets:    make([]int32, m),
		EdgeLen:    make([]float64, m),
		EdgeClass:  make([]uint16, m),
		ClassNames: g.Classes(),
		ClassIdx:   make(map[string]int),
	}
	c.degM = graph.EarthRadiusMeters * math.Pi / 180
	maxAbsLat := 0.0
	for i := 0; i < n; i++ {
		lat, lon := g.NodeLatLon(i)
		c.NodeLat[i] = lat
		c.NodeLon[i] = lon
		if a := math.Abs(lat); a > maxAbsLat {
			maxAbsLat = a
		}
	}
	for i, name := range c.ClassNames {
		c.ClassIdx[name] = i
	}
	filled := 0
	for u := 0; u < n; u++ {
		s, e := g.OutRange(u)
		if s != filled || e < s || e > m {
			return nil, fmt.Errorf("model: non-contiguous CSR at node %d (%d..%d, filled %d)", u, s, e, filled)
		}
		c.Offsets[u] = int32(s)
		for eid := s; eid < e; eid++ {
			c.Targets[eid] = int32(g.EdgeTarget(eid))
			c.EdgeSource[eid] = int32(u)
			c.EdgeLen[eid] = g.EdgeLength(eid)
			ci := g.EdgeClassIndex(eid)
			if ci < 0 || ci >= len(c.ClassNames) {
				return nil, fmt.Errorf("model: edge %d has class index %d out of range", eid, ci)
			}
			c.EdgeClass[eid] = uint16(ci)
		}
		filled = e
	}
	if filled != m {
		return nil, fmt.Errorf("model: CSR covers %d of %d edges", filled, m)
	}
	c.Offsets[n] = int32(m)
	cosMax := math.Cos(maxAbsLat * math.Pi / 180)
	if cosMax < 0.01 {
		cosMax = 0.01
	}
	// 1% slack keeps the cheap planar heuristic a lower bound on the
	// great-circle distance anywhere inside the graph's latitude band.
	c.heurLatScale = c.degM * 0.99
	c.heurLonScale = c.degM * cosMax * 0.99
	return c, nil
}

// CostTable is an additive edge-cost table: every edge costs
// length*rate[class] + junctionS. EdgeCost caches the seconds per edge.
type CostTable struct {
	SecPerM     []float64 // by graph class index
	JunctionS   float64
	DefaultRate float64
	MinSecPerM  float64
	EdgeCost    []float64 // seconds per edge, length M
}

// BuildCostTable builds an additive travel-time cost table for the graph.
// secPerM must contain a positive finite rate for every graph class name.
func (c *GraphCache) BuildCostTable(secPerM map[string]float64, defaultSecPerM, junctionS float64) (*CostTable, error) {
	if !finitePos(defaultSecPerM) {
		return nil, fmt.Errorf("model: invalid default sec_per_m %v", defaultSecPerM)
	}
	if math.IsNaN(junctionS) || math.IsInf(junctionS, 0) || junctionS < 0 {
		return nil, fmt.Errorf("model: invalid junction_s %v", junctionS)
	}
	t := &CostTable{
		SecPerM:     make([]float64, len(c.ClassNames)),
		JunctionS:   junctionS,
		DefaultRate: defaultSecPerM,
		MinSecPerM:  defaultSecPerM,
		EdgeCost:    make([]float64, c.M),
	}
	for i, name := range c.ClassNames {
		r, ok := secPerM[name]
		if !ok {
			return nil, fmt.Errorf("model: cost table missing class %q", name)
		}
		if !finitePos(r) {
			return nil, fmt.Errorf("model: invalid sec_per_m %v for class %q", r, name)
		}
		t.SecPerM[i] = r
		if r < t.MinSecPerM {
			t.MinSecPerM = r
		}
	}
	for e := 0; e < c.M; e++ {
		t.EdgeCost[e] = c.EdgeLen[e]*t.SecPerM[c.EdgeClass[e]] + junctionS
	}
	for e := 0; e < c.M; e++ {
		if math.IsNaN(t.EdgeCost[e]) || math.IsInf(t.EdgeCost[e], 0) || t.EdgeCost[e] < 0 {
			return nil, fmt.Errorf("model: non-finite edge cost at edge %d", e)
		}
	}
	return t, nil
}

// ModelCostTable builds the all-day routing cost table from a fitted model.
func (c *GraphCache) ModelCostTable(m *Model) (*CostTable, error) {
	secPerM, junctionS := m.AllClassParams()
	// Fill any graph class missing from model.json with the default class so
	// the routing formula's "default class for unknown names" still applies.
	def, ok := m.AllDay.Classes[m.AllDay.DefaultClass]
	if !ok {
		def, ok = m.AllDay.Classes[DefaultClass]
	}
	if !ok {
		return nil, fmt.Errorf("model: default class %q missing from all_day.classes", m.AllDay.DefaultClass)
	}
	for _, name := range c.ClassNames {
		if _, exists := secPerM[name]; !exists {
			secPerM[name] = def.SecPerM
		}
	}
	return c.BuildCostTable(secPerM, def.SecPerM, junctionS)
}

// BaselineSecPerM returns the old ad-hoc table's per-class rates
// (fast 45 / arterial 36 / local 10 km/h) and 14 s per junction unit.
func BaselineSecPerM(classNames []string) (map[string]float64, float64) {
	out := make(map[string]float64, len(classNames))
	for _, name := range classNames {
		kph := 10.0
		switch GroupOf(name) {
		case "fast":
			kph = 45.0
		case "arterial":
			kph = 36.0
		}
		out[name] = 3.6 / kph
	}
	return out, 14.0
}

// BaselineCostTable builds the old ad-hoc table's routing cost table.
func (c *GraphCache) BaselineCostTable() (*CostTable, error) {
	rates, j := BaselineSecPerM(c.ClassNames)
	return c.BuildCostTable(rates, 3.6/10.0, j)
}
