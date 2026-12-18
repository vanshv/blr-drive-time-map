package main

import "testing"

func TestNormalizeHighway(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"residential", "residential"},
		{"  trunk_link ", "trunk_link"},
		{"['residential', 'living_street']", "residential"},
		{`["tertiary", "primary"]`, "tertiary"},
		{"['road', 'unclassified']", "road"},
		{"['', 'primary']", "road"},
		{"", "road"},
		{"[]", "road"},
		{"something_unknown", "road"},
		{"['something_unknown', 'primary']", "road"},
	}
	for _, tc := range cases {
		if got := normalizeHighway(tc.raw); got != tc.want {
			t.Errorf("normalizeHighway(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestSimplifyInterior(t *testing.T) {
	start := latLon{lat: 12.97, lon: 77.60}
	end := latLon{lat: 12.97, lon: 77.61}

	// Dense collinear points are all removed.
	var straight []latLon
	for i := 1; i < 10; i++ {
		straight = append(straight, latLon{lat: 12.97, lon: 77.60 + 0.01*float64(i)/10})
	}
	if got := simplifyInterior(straight, start, end, 2.0); len(got) != 0 {
		t.Fatalf("collinear points kept: %v", got)
	}

	// A corner far off the chord survives; points on the two retained
	// segments are removed. Endpoints are never returned as interior points.
	corner := latLon{lat: 12.971, lon: 77.605}
	mid1 := latLon{lat: (start.lat + corner.lat) / 2, lon: (start.lon + corner.lon) / 2}
	mid2 := latLon{lat: (corner.lat + end.lat) / 2, lon: (corner.lon + end.lon) / 2}
	got := simplifyInterior([]latLon{mid1, corner, mid2}, start, end, 2.0)
	if len(got) != 1 || got[0] != corner {
		t.Fatalf("expected only the corner, got %v", got)
	}

	// Points 1 m and 3 m off the straight chord are dropped/kept at eps=2 m.
	const metersPerDegLat = 111320.0
	near := latLon{lat: start.lat + 1.0/metersPerDegLat, lon: 77.605}
	far := latLon{lat: start.lat + 3.0/metersPerDegLat, lon: 77.605}
	if got := simplifyInterior([]latLon{near}, start, end, 2.0); len(got) != 0 {
		t.Fatalf("1 m deviation should be dropped at eps=2 m, got %v", got)
	}
	if got := simplifyInterior([]latLon{far}, start, end, 2.0); len(got) != 1 {
		t.Fatalf("3 m deviation should be kept at eps=2 m, got %v", got)
	}
}
