// Package venues builds the pre-mapped venue list for the static site from
// data/places_osm.json.
//
// It is host-only build tooling (imported by cmd/buildsite and cmd/parity,
// never by cmd/wasm). Every venue is snapped to the nearest graph node with
// the exact exhaustive graph.NearestNode (Haversine distance, ties to the
// lower node index). This is a deliberate difference from the old Python
// server, which used a scipy cKDTree over raw (lon, lat) degrees; the new
// mapping therefore can differ for venues near a degree-space Voronoi
// boundary. Calls are parallelised across workers but written back by input
// index, so the output order always matches places_osm.json.
//
// Category, cuisine and area derivation mirror the v1 server's get_venues rules.
package venues

import (
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"blr-drive-time-map/core/graph"
	"blr-drive-time-map/core/query"
)

type osmFile struct {
	Places []osmPlace `json:"places"`
}

type osmPlace struct {
	Name    string            `json:"name"`
	Lat     float64           `json:"lat"`
	Lon     float64           `json:"lon"`
	Amenity string            `json:"amenity"`
	Tags    map[string]string `json:"tags"`
}

// Build parses data/places_osm.json, derives the old /meet venue fields and
// snaps every venue to its nearest graph node with g.NearestNode. workers <= 0
// uses runtime.GOMAXPROCS(0). Output order is the input order and the result
// is deterministic for a fixed graph and input.
func Build(g *graph.Graph, placesJSON []byte, workers int) ([]query.Venue, error) {
	if g == nil {
		return nil, fmt.Errorf("venues: nil graph")
	}
	var doc osmFile
	if err := json.Unmarshal(placesJSON, &doc); err != nil {
		return nil, fmt.Errorf("venues: parse places_osm.json: %w", err)
	}
	if doc.Places == nil {
		return nil, fmt.Errorf("venues: places_osm.json has no places array")
	}
	if len(doc.Places) == 0 {
		return []query.Venue{}, nil
	}

	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0)
	}
	if workers > len(doc.Places) {
		workers = len(doc.Places)
	}
	if workers < 1 {
		workers = 1
	}

	nodes := make([]int, len(doc.Places))
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		lo := w * len(doc.Places) / workers
		hi := (w + 1) * len(doc.Places) / workers
		if lo == hi {
			continue
		}
		wg.Add(1)
		go func(lo, hi int) {
			defer wg.Done()
			for i := lo; i < hi; i++ {
				node, _ := g.NearestNode(doc.Places[i].Lat, doc.Places[i].Lon)
				nodes[i] = node
			}
		}(lo, hi)
	}
	wg.Wait()

	out := make([]query.Venue, len(doc.Places))
	for i, p := range doc.Places {
		category, cuisine, area := derive(p.Name, p.Amenity, p.Tags)
		out[i] = query.Venue{
			Name:     p.Name,
			Category: category,
			Lat:      p.Lat,
			Lon:      p.Lon,
			Node:     nodes[i],
			Cuisine:  cuisine,
			Area:     area,
		}
	}
	return out, nil
}

// derive mirrors the v1 server's get_venues category/cuisine/area rules.
func derive(name, amenity string, tags map[string]string) (category, cuisine, area string) {
	if amenity == "restaurant" {
		if tags["bar"] == "yes" || hasRestobarName(name) {
			category = "restobar"
		} else {
			category = "restaurant"
		}
	} else if amenity == "pub" {
		category = "pub"
	} else {
		category = "bar"
	}

	cuisine = tags["cuisine"]
	cuisine = strings.ReplaceAll(cuisine, "_", " ")
	cuisine = strings.ReplaceAll(cuisine, ";", ", ")
	cuisine = collapseWhitespace(cuisine)

	area = tags["addr:suburb"]
	if area == "" {
		area = tags["addr:street"]
	}
	area = collapseWhitespace(area)
	if i := strings.Index(area, "("); i >= 0 {
		area = area[:i]
	}
	parts := strings.Split(area, ",")
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.Trim(part, " ,-")
		if part != "" {
			kept = append(kept, part)
		}
	}
	area = strings.Join(kept, ", ")
	if utf8.RuneCountInString(area) > 38 {
		runes := []rune(area)
		prefix := string(runes[:38])
		if i := strings.LastIndex(prefix, " "); i >= 0 {
			prefix = prefix[:i]
		}
		area = strings.Trim(prefix, " ,-")
	}
	area = strings.TrimSpace(area)
	return category, cuisine, area
}

// collapseWhitespace mirrors Python's re.sub(r"\s+", " ", s).strip() for the
// strings handled here (strings.Fields splits on Unicode whitespace).
func collapseWhitespace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// hasRestobarName mirrors Python's re.search(r"resto\s*bar|restobar", name,
// re.I): "restobar" contiguous, or "resto" followed only by optional
// whitespace before "bar".
func hasRestobarName(name string) bool {
	r := []rune(strings.ToLower(name))
	for i := 0; i+4 <= len(r); i++ {
		if r[i] != 'r' || r[i+1] != 'e' || r[i+2] != 's' || r[i+3] != 't' || r[i+4] != 'o' {
			continue
		}
		j := i + 5
		for j < len(r) && isPythonSpace(r[j]) {
			j++
		}
		if j+3 <= len(r) && r[j] == 'b' && r[j+1] == 'a' && r[j+2] == 'r' {
			return true
		}
	}
	return false
}

func isPythonSpace(r rune) bool {
	return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f)
}
