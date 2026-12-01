package vnxbuild

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func testPlaces() *placeIndex {
	x := newPlaceIndex()
	x.add(&refPoint{Code: "10", Index: 0, Raw: "Bridge {10-01A} [9.0/1137]", Lat: -37.8, Lon: -71.2})
	x.add(&refPoint{Code: "10", Index: 1, Raw: "Puesto {10} [14.5/1297]", Lat: -37.85, Lon: -71.25})
	x.add(&refPoint{Code: "10", Index: 2, Raw: "Camp {10} [7.1/1181]", Lat: -37.9, Lon: -71.3})
	return x
}

func findRefsT(t *testing.T, x *placeIndex, para string) []textRef {
	t.Helper()
	refs, err := x.findRefs(para, []string{"10"})
	if err != nil {
		t.Fatalf("%q: %v", para, err)
	}
	return refs
}

// dms reads what the coordinate patterns match, and refuses anything else.
func TestDMS(t *testing.T) {
	if v, err := dms("37", "45.301", ""); err != nil || math.Abs(v-(37+45.301/60)) > 1e-9 {
		t.Errorf("dms(37, 45.301): %v, %v", v, err)
	}
	if v, err := dms("42", "19", "30"); err != nil || math.Abs(v-(42+19.5/60)) > 1e-9 {
		t.Errorf("dms(42, 19, 30): %v, %v", v, err)
	}
	for _, c := range [][3]string{{"", "1", ""}, {"37", "4.5.1", ""}, {"37", "45", "x"}} {
		if _, err := dms(c[0], c[1], c[2]); err == nil {
			t.Errorf("dms%q: no error", c)
		}
	}
}

// Each way a note names a place becomes a location link at that place.
func TestFindRefs(t *testing.T) {
	x := testPlaces()
	cases := []struct {
		para, text string
		lat, lon   float64
	}{
		{"about 1.5km from the Bridge {10-01A} [9.0/1137] there was", "{10-01A} [9.0/1137]", -37.8, -71.2},
		{"fill up at the Puesto 10 [14.5/1297].", "[14.5/1297]", -37.85, -71.25},
		{"camped at [7.1/1181], where I met Elias", "[7.1/1181]", -37.9, -71.3},
		{"we stopped at Camp 7.1 for the night", "Camp 7.1", -37.9, -71.3},
		{"a campsite by a puesto -37.78871, -71.22362. So", "-37.78871, -71.22362", -37.78871, -71.22362},
		{"camped here: S 37° 45.301, W 71° 17.029 which", "S 37° 45.301, W 71° 17.029", -(37 + 45.301/60), -(71 + 17.029/60)},
	}
	for _, c := range cases {
		refs := findRefsT(t, x, c.para)
		if len(refs) != 1 {
			t.Errorf("%q: %d refs, want 1", c.para, len(refs))
			continue
		}
		r := refs[0]
		if got := c.para[r.Start:r.End]; got != c.text {
			t.Errorf("%q: ref text %q, want %q", c.para, got, c.text)
		}
		if d := haversine(r.Lat, r.Lon, c.lat, c.lon); d > 1 {
			t.Errorf("%q: at %f,%f, want %f,%f", c.para, r.Lat, r.Lon, c.lat, c.lon)
		}
	}
	// Decimal minutes take no seconds: the number after a coordinate is not
	// its seconds ("GPT23 PN Lago Puelo.txt"). Seconds need their mark.
	gpt23 := "But after couloir we find easy bush-bashing way, there no need machete. S 42°19.6970' W 71°41.7178' 100m bushing on West and start good coniferous forest."
	for _, c := range []struct {
		para, text string
		lat, lon   float64
	}{
		{gpt23, "S 42°19.6970' W 71°41.7178'", -(42 + 19.6970/60), -(71 + 41.7178/60)},
		{"at S 42°19' 30\" W 71°41' 100m on", "S 42°19' 30\" W 71°41'", -(42 + 19.5/60), -(71 + 41.0/60)},
		{"at S 42°19' 30\" W 71°41' 15\" on", "S 42°19' 30\" W 71°41' 15\"", -(42 + 19.5/60), -(71 + 41.25/60)},
	} {
		refs := findRefsT(t, x, c.para)
		if len(refs) != 1 {
			t.Errorf("%q: %d refs, want 1", c.para, len(refs))
			continue
		}
		r := refs[0]
		if got := c.para[r.Start:r.End]; got != c.text {
			t.Errorf("%q: ref text %q, want %q", c.para, got, c.text)
		}
		if d := haversine(r.Lat, r.Lon, c.lat, c.lon); d > 1 {
			t.Errorf("%q: at %f,%f, want %f,%f", c.para, r.Lat, r.Lon, c.lat, c.lon)
		}
	}
	// A kilometre with no waypoint there, and a coordinate outside
	// Patagonia, are left as text.
	for _, p := range []string{"at km [3.3/999] nothing", "in Lisbon 38.72290, -9.13930 instead", "Camp 99.9 is gone"} {
		if refs := findRefsT(t, x, p); len(refs) != 0 {
			t.Errorf("%q: refs %v, want none", p, refs)
		}
	}
}

// The records come from the tags, and no field value is made up: a field is
// set only when the name says it.
func TestSectionRecords(t *testing.T) {
	cases := map[string]string{
		"Water, Camp $ {06} [48.3/1837]":                        `[{"@type":"app.viatrail.water"},{"@type":"app.viatrail.camp","paid":true}]`,
		"Puesto abandoned {06} [45.7/1887] (Don Victor)":        `[{"@type":"com.wikiexplora.gpt.building","abandoned":true,"kind":"puesto"}]`,
		"Ford {05} [20.1/1200] (La Picota, often not fordable)": `[{"@type":"com.wikiexplora.gpt.crossing","kind":"ford"},{"@type":"app.viatrail.hazard","description":"Often too deep to ford."}]`,
		"Camp Without Water {12} [3.0/900]":                     `[{"@type":"app.viatrail.camp"},{"@type":"app.viatrail.note","text":"No water here."}]`,
		"X, Pass ? {10} [17.7/1676]":                            `[{"@type":"com.wikiexplora.gpt.junction"},{"@type":"com.wikiexplora.gpt.pass"}]`,
	}
	for raw, want := range cases {
		recs, err := sectionRecords(raw)
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		var got []map[string]any
		for _, r := range recs {
			m := map[string]any{"@type": r.Type}
			for k, v := range r.Body {
				m[k] = v
			}
			got = append(got, m)
		}
		b, _ := json.Marshal(got)
		if string(b) != want {
			t.Errorf("%s:\n got %s\nwant %s", raw, b, want)
		}
	}
	if _, err := sectionRecords("Wormhole {10} [1.0/100]"); err == nil {
		t.Error("an unknown tag is not refused")
	}
}

// "X" is a junction: a Junction record, and no word in the name. A junction with a local name is named by it alone.
func TestJunctionIsUnnamed(t *testing.T) {
	cases := map[string]string{
		"X {07} [149.4+0.2/1248]":            "",
		"X, Puesto {26} [55.2/649]":          "Puesto",
		"X {36H} [98.2/349] (River Xersion)": "River Xersion",
	}
	for raw, want := range cases {
		name, _, _, err := sectionPointName(raw)
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if name != want {
			t.Errorf("%s: name %q, want %q", raw, name, want)
		}
	}
}

// A place name links only as a whole word, in any case, at its span in the
// paragraph itself.
func TestFindPlace(t *testing.T) {
	cases := []struct {
		para, place string
		at          int // the span's start, -1 for none
	}{
		{"met the Lago Puelo ranger", "Lago Puelo", 8},
		{"paddled the RIO AZUL down", "Rio Azul", 12},
		{"Puelos are not Puelo", "Puelo", 15},       // the whole word, not the first substring
		{"İİİ then Cholila", "Cholila", 12},         // lower-casing "İ" lengthens the string
		{"via Ñirehuao, then north", "Ñirehuao", 4}, // a non-ASCII first letter
		{"the Cholilan valley", "Cholila", -1},
	}
	for _, c := range cases {
		s, e, ok := findPlace(c.para, c.place)
		if !ok {
			s = -1
		}
		if s != c.at || ok && !strings.EqualFold(c.para[s:e], c.place) {
			t.Errorf("findPlace(%q, %q) = %d (ok %v), want %d", c.para, c.place, s, ok, c.at)
		}
	}
}

// A new place named only by its type has no name: "Camp" would repeat its
// camp row. A real name stays.
func TestNewPlaceNameDropsABareType(t *testing.T) {
	for _, tc := range []struct {
		np   newPlace
		want string
	}{
		{newPlace{Type: "camp", Name: "Camp"}, ""},
		{newPlace{Type: "water", Name: " water "}, ""},
		{newPlace{Type: "water", Name: "Clean water"}, "Clean water"},
	} {
		if got := newPlaceName(tc.np); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.np, got, tc.want)
		}
	}
}
