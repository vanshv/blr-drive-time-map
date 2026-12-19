package venues

import "testing"

func TestDeriveCategoryCuisineArea(t *testing.T) {
	cases := []struct {
		name, amenity string
		tags          map[string]string
		wantCat       string
		wantCuisine   string
		wantArea      string
	}{
		{
			name: "080 Domestic lounge", amenity: "restaurant",
			tags:    map[string]string{"bar": "yes", "addr:street": "Terminal"},
			wantCat: "restobar", wantCuisine: "", wantArea: "Terminal",
		},
		{
			name: "Resto Bar & Kitchen", amenity: "restaurant",
			tags:    map[string]string{},
			wantCat: "restobar",
		},
		{
			name: "Restobar 9", amenity: "restaurant",
			tags:    map[string]string{},
			wantCat: "restobar",
		},
		{
			name: "Resto  BAR", amenity: "restaurant",
			tags:    map[string]string{},
			wantCat: "restobar",
		},
		{
			name: "Resto-bar", amenity: "restaurant",
			tags:    map[string]string{},
			wantCat: "restaurant",
		},
		{
			name: "Some Pub", amenity: "pub",
			tags:    map[string]string{"cuisine": "south_indian;north_indian;  cafe_  food ", "addr:suburb": "  Indiranagar  ", "addr:street": "100 Feet Road"},
			wantCat: "pub", wantCuisine: "south indian, north indian, cafe food", wantArea: "Indiranagar",
		},
		{
			name: "Garden", amenity: "biergarten",
			tags:    map[string]string{"addr:street": "Outer Ring Road (Opp. Multiplex), Marathahalli, Bangalore"},
			wantCat: "bar", wantCuisine: "", wantArea: "Outer Ring Road",
		},
		{
			name: "Long", amenity: "bar",
			tags:    map[string]string{"addr:street": "12345678901234567890123456789012345678 X"},
			wantCat: "bar", wantCuisine: "", wantArea: "12345678901234567890123456789012345678",
		},
		{
			name: "Commas", amenity: "bar",
			tags:    map[string]string{"addr:street": " Main Road , -Near Park- , , Bengaluru "},
			wantCat: "bar", wantCuisine: "", wantArea: "Main Road, Near Park, Bengaluru",
		},
	}
	for _, tc := range cases {
		cat, cuisine, area := derive(tc.name, tc.amenity, tc.tags)
		if cat != tc.wantCat || cuisine != tc.wantCuisine || area != tc.wantArea {
			t.Errorf("derive(%q,%q,%v) = (%q,%q,%q), want (%q,%q,%q)",
				tc.name, tc.amenity, tc.tags, cat, cuisine, area, tc.wantCat, tc.wantCuisine, tc.wantArea)
		}
	}
}
