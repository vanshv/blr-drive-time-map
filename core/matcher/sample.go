package matcher

import (
	"encoding/json"
	"fmt"
	"math"

	"blr-drive-time-map/core/graph"
)

type sampleContext struct {
	data  *graphData
	idx   *edgeIndex
	cache *routeCache
	reach *reachability
}

type geoJSONFeature struct {
	Type       string          `json:"type"`
	Properties map[string]any  `json:"properties"`
	Geometry   geoJSONGeometry `json:"geometry"`
}

type geoJSONGeometry struct {
	Type        string       `json:"type"`
	Coordinates [][2]float64 `json:"coordinates"`
}

type geoJSONCollection struct {
	Type     string           `json:"type"`
	Features []geoJSONFeature `json:"features"`
}

// SampleGeoJSON traces the longest matched chain of the first three vehicles
// (sorted vehicle_no) that have at least 20 usable transitions. Each feature is
// one LineString following the traversed edge geometry; properties are
// vehicle_no and points (matched-ping count in the traced chain).
func SampleGeoJSON(g *graph.Graph, res *Result) ([]byte, error) {
	if res == nil || res.ctx == nil {
		return nil, fmt.Errorf("sample: result has no matching context")
	}
	counts := make(map[string]int)
	for i := range res.Transitions {
		counts[res.Transitions[i].VehicleNo]++
	}
	type choice struct {
		vr    *VehicleResult
		chain *Chain
	}
	chosen := make([]choice, 0, 3)
	for i := range res.Vehicles {
		vr := &res.Vehicles[i]
		if counts[vr.VehicleNo] < 20 {
			continue
		}
		if len(vr.Chains) == 0 {
			continue
		}
		// A chain made only of repeated stationary pings cannot form a valid
		// road-following LineString, so choose the longest chain that has at
		// least one usable transition; ties go to the earliest chain.
		usableT0 := make(map[string]struct{}, len(vr.Transitions))
		for j := range vr.Transitions {
			usableT0[vr.Transitions[j].T0] = struct{}{}
		}
		var best *Chain
		for j := range vr.Chains {
			ch := &vr.Chains[j]
			moving := false
			for k := 0; k+1 < len(ch.Fixes); k++ {
				if _, ok := usableT0[ch.Fixes[k].T]; ok {
					moving = true
					break
				}
			}
			if !moving {
				continue
			}
			if best == nil || len(ch.Fixes) > len(best.Fixes) {
				best = ch
			}
		}
		if best == nil {
			continue
		}
		chosen = append(chosen, choice{vr: vr, chain: best})
		if len(chosen) == 3 {
			break
		}
	}
	if len(chosen) != 3 {
		return nil, fmt.Errorf("sample: only %d vehicles have >=20 usable transitions (need 3)", len(chosen))
	}

	ctx := res.ctx
	rt := newRouter(ctx.data, ctx.cache, ctx.reach)
	features := make([]geoJSONFeature, 0, 3)
	for _, ch := range chosen {
		coords := make([][2]float64, 0, 256)
		fixes := ch.chain.Fixes
		for j := 1; j < len(fixes); j++ {
			f0, f1 := fixes[j-1], fixes[j]
			portions, _, err := rt.buildRoute(f0.Edge, f0.Frac, f1.Edge, f1.Frac)
			if err != nil {
				return nil, fmt.Errorf("sample: %s %s -> %s: %w", ch.vr.VehicleNo, f0.T, f1.T, err)
			}
			for _, p := range portions {
				coords = ctx.idx.appendPortionCoords(coords, p)
			}
		}
		if len(coords) < 2 {
			return nil, fmt.Errorf("sample: vehicle %s chain %d produced %d coordinates", ch.vr.VehicleNo, ch.chain.Index, len(coords))
		}
		features = append(features, geoJSONFeature{
			Type: "Feature",
			Properties: map[string]any{
				"vehicle_no": ch.vr.VehicleNo,
				"points":     len(ch.chain.Fixes),
			},
			Geometry: geoJSONGeometry{Type: "LineString", Coordinates: coords},
		})
	}
	fc := geoJSONCollection{Type: "FeatureCollection", Features: features}
	data, err := json.MarshalIndent(fc, "", "  ")
	if err != nil {
		return nil, err
	}
	return data, nil
}

// appendPortionCoords appends coordinates (lon, lat) for the traversed portion
// of one edge, following the stored geometry vertices and deduplicating
// consecutive identical points.
func (idx *edgeIndex) appendPortionCoords(coords [][2]float64, p routeEdge) [][2]float64 {
	e := p.Edge
	segs := idx.segments[idx.edgeSegStart[e]:idx.edgeSegStart[e+1]]
	total := idx.edgeGeomLen[e]
	fromFrac, toFrac := p.FromFrac, p.ToFrac
	if fromFrac > toFrac {
		fromFrac, toFrac = toFrac, fromFrac
	}
	if fromFrac < 0 {
		fromFrac = 0
	}
	if toFrac > 1 {
		toFrac = 1
	}
	startLat, startLon := idx.edgePointAtFrac(e, fromFrac)
	coords = appendCoord(coords, startLat, startLon)
	if total <= 0 {
		return coords
	}
	fromDist := fromFrac * total
	toDist := toFrac * total
	eps := 1e-7
	for i := range segs {
		endCum := segs[i].cum + segs[i].length
		if endCum > fromDist+eps && endCum < toDist-eps {
			coords = appendCoord(coords, segs[i].bLat, segs[i].bLon)
		}
	}
	endLat, endLon := idx.edgePointAtFrac(e, toFrac)
	coords = appendCoord(coords, endLat, endLon)
	return coords
}

func appendCoord(coords [][2]float64, lat, lon float64) [][2]float64 {
	if n := len(coords); n > 0 {
		last := coords[n-1]
		if math.Abs(last[0]-lon) < 1e-9 && math.Abs(last[1]-lat) < 1e-9 {
			return coords
		}
	}
	return append(coords, [2]float64{lon, lat})
}

func (idx *edgeIndex) edgePointAtFrac(edge int, frac float64) (lat, lon float64) {
	segs := idx.segments[idx.edgeSegStart[edge]:idx.edgeSegStart[edge+1]]
	if len(segs) == 0 {
		return 0, 0
	}
	total := idx.edgeGeomLen[edge]
	if frac <= 0 || total <= 0 {
		return segs[0].aLat, segs[0].aLon
	}
	if frac >= 1 {
		last := segs[len(segs)-1]
		return last.bLat, last.bLon
	}
	target := frac * total
	for i := range segs {
		s := &segs[i]
		if target <= s.cum+s.length || i == len(segs)-1 {
			t := 0.0
			if s.length > 0 {
				t = (target - s.cum) / s.length
				if t < 0 {
					t = 0
				} else if t > 1 {
					t = 1
				}
			}
			return s.aLat + t*(s.bLat-s.aLat), s.aLon + t*(s.bLon-s.aLon)
		}
	}
	last := segs[len(segs)-1]
	return last.bLat, last.bLon
}
