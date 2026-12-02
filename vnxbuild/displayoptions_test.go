package vnxbuild

import (
	"slices"
	"strings"
	"testing"

	"github.com/dave/gpt/geo"
	"github.com/dave/gpt/globals"
	"github.com/dave/gpt/routedata"
	"github.com/dave/vnx/go/pkg/vnx"
)

// usedBySeg is a made-up segment of code from (lat0, lon0) to (lat1, lon1).
func usedBySeg(code string, lat0, lon0, lat1, lon1 float64) *routedata.Segment {
	return &routedata.Segment{Code: code, Raw: code, Terrains: []string{"TL"}, Verification: "V", Directional: "2",
		Line: geo.Line{{Lat: lat0, Lon: lon0, Ele: 1000}, {Lat: (lat0 + lat1) / 2, Lon: (lon0 + lon1) / 2, Ele: 1000}, {Lat: lat1, Lon: lon1, Ele: 1000}}}
}

// usedByRoute adds a route of key k to sec with its per-mode lines.
func usedByRoute(sec *routedata.Section, k routedata.RouteKey, name string, hike, raft []*routedata.Segment) {
	r := &routedata.Route{Section: sec, Key: k, Name: name, Modes: map[globals.ModeType]*routedata.RouteModeData{}}
	seen := map[*routedata.Segment]bool{}
	for m, segs := range [2][]*routedata.Segment{hike, raft} {
		if segs == nil {
			continue
		}
		r.Modes[globals.ModeType(m)] = &routedata.RouteModeData{Segments: segs}
		for _, s := range segs {
			if !seen[s] {
				seen[s] = true
				r.All = append(r.All, s)
			}
		}
	}
	sec.RouteKeys = append(sec.RouteKeys, k)
	sec.Routes[k] = r
}

// usedByValues builds sec, adds its Used by highlights, and returns each
// arc's Used by value.
func usedByValues(t *testing.T, sec *routedata.Section) (*sectionBuild, map[string]string) {
	t.Helper()
	st := &Stats{Highlights: map[string]int{}, UsedByArcs: map[string]int{}}
	sb, err := sectionNetwork(sec, st)
	if err != nil {
		t.Fatal(err)
	}
	if err := sb.addUsedBy(st); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, h := range sb.net.Highlights {
		for _, r := range h.Data {
			if r.Type != gptUsedByType {
				continue
			}
			v, err := bodyString(r, "used_by")
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range h.Walk {
				if _, dup := out[p.Arc]; dup {
					t.Errorf("arc %s is in two Used by highlights", p.Arc)
				}
				out[p.Arc] = v
			}
		}
	}
	for a := range sb.net.Arcs {
		if _, ok := out[a]; !ok {
			t.Errorf("arc %s is in no Used by highlight", a)
		}
	}
	return sb, out
}

// segValue is the one Used by value of every arc of segment s.
func segValue(t *testing.T, sb *sectionBuild, vals map[string]string, s *routedata.Segment) string {
	t.Helper()
	v := ""
	for _, a := range sb.b.segments[s].arcs {
		if v != "" && vals[a] != v {
			t.Fatalf("segment %s's arcs are %q and %q", s.Raw, v, vals[a])
		}
		v = vals[a]
	}
	return v
}

// TestUsedByPerArc: each arc is Hikers, Packrafters or Both by the lines
// that walk it, after the merge: the regular route's hiking line (RR, RH),
// its packrafting line (RR, RP), an option's hiking line (OH) and its
// packrafting line (OH, OP). An arc a hiking route walks and a packrafting
// option shares (the merge makes it one arc) is Both.
func TestUsedByPerArc(t *testing.T) {
	sec := &routedata.Section{Key: globals.SectionKey{Number: 7}, Name: "Test", Routes: map[routedata.RouteKey]*routedata.Route{}}
	rr := usedBySeg("RR", -36.0, -71.0, -36.01, -71.0)
	rh := usedBySeg("RH", -36.01, -71.0, -36.02, -71.0)
	rh2 := usedBySeg("RH", -36.02, -71.0, -36.03, -71.0)
	rp := usedBySeg("RP", -36.01, -71.0, -36.01, -70.99)
	oh := usedBySeg("OH", -36.0, -71.0, -35.99, -71.0)
	op := usedBySeg("OP", -35.99, -71.0, -35.98, -71.0)
	// An option of the packrafters over the regular hiking-only RH line.
	opOverRH := usedBySeg("OP", -36.01, -71.0, -36.02, -71.0)
	usedByRoute(sec, routedata.RouteKey{Required: globals.REGULAR}, "", []*routedata.Segment{rr, rh, rh2}, []*routedata.Segment{rr, rp})
	usedByRoute(sec, routedata.RouteKey{Required: globals.OPTIONAL, Option: 1}, "One", []*routedata.Segment{oh}, []*routedata.Segment{oh, op})
	usedByRoute(sec, routedata.RouteKey{Required: globals.OPTIONAL, Option: 2}, "Two", nil, []*routedata.Segment{opOverRH})
	sb, vals := usedByValues(t, sec)
	for _, c := range []struct {
		seg  *routedata.Segment
		want string
	}{
		{rr, usedBoth}, {rh, usedBoth}, {rh2, usedHikers}, {rp, usedPackrafters},
		{oh, usedBoth}, {op, usedPackrafters}, {opOverRH, usedBoth},
	} {
		if got := segValue(t, sb, vals, c.seg); got != c.want {
			t.Errorf("%s from %v: %q, want %q", c.seg.Code, c.seg.Line.Start(), got, c.want)
		}
	}
}

// TestUsedByOfAPackraftingSection: a P section's regular route is only a
// packrafting line, so its RR segments are Packrafters, not Both.
func TestUsedByOfAPackraftingSection(t *testing.T) {
	sec := &routedata.Section{Key: globals.SectionKey{Number: 29, Suffix: "P"}, Name: "Test", Routes: map[routedata.RouteKey]*routedata.Route{}}
	a := usedBySeg("RR", -40.0, -72.0, -40.01, -72.0)
	b := usedBySeg("RR", -40.01, -72.0, -40.02, -72.0)
	usedByRoute(sec, routedata.RouteKey{Required: globals.REGULAR}, "", nil, []*routedata.Segment{a, b})
	sb, vals := usedByValues(t, sec)
	for _, s := range []*routedata.Segment{a, b} {
		if got := segValue(t, sb, vals, s); got != usedPackrafters {
			t.Errorf("%s: %q, want packrafters", s.Raw, got)
		}
	}
	// The two RR segments meet at a node no third arc meets: one highlight.
	n := 0
	for _, h := range sb.net.Highlights {
		if len(h.Data) == 1 && h.Data[0].Type == gptUsedByType {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d Used by highlights, want 1 (one run)", n)
	}
}

// TestDisplayValueEntry: one pinned value in the GPT folder, fields Line
// style (Plain, Terrain), Show hiking, Show packrafting, in that order;
// defaults Plain, Yes, Yes.
func TestDisplayValueEntry(t *testing.T) {
	e := displayValueEntry(gptFolder)
	if e["name"] != "Display options" || e["folder"] != gptFolder || e["pinned"] == nil || e["icon"] != "lucide:sliders-horizontal" {
		t.Errorf("entry %v", e)
	}
	fields, err := required(e, "fields", "the value", asList)
	if err != nil {
		t.Fatal(err)
	}
	var names, kinds []string
	for _, f := range fields {
		m, err := asMap(f, "a field")
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, m["name"].(string))
		kinds = append(kinds, m["kind"].(string))
	}
	if strings.Join(names, ",") != "line_style,show_hiking,show_packrafting" || strings.Join(kinds, ",") != "enum,bool,bool" {
		t.Errorf("fields %v %v", names, kinds)
	}
	opts := fields[0].(map[string]any)["options"].([]any)
	if len(opts) != 2 || opts[0].(map[string]any)["value"] != "plain" || opts[1].(map[string]any)["value"] != "terrain" {
		t.Errorf("line style options %v, want plain then terrain", opts)
	}
	data := e["data"].(map[string]any)
	if data["line_style"] != "plain" || data["show_hiking"] != true || data["show_packrafting"] != true {
		t.Errorf("defaults %v, want plain, yes, yes", data)
	}
}

// TestDisplayRules: at the end of "GPT lines", the three Close rules on
// Used by (Hikers when Show hiking is No, Packrafters when Show packrafting
// is No, Both when both are No) and one hue per land terrain when Line style
// is Terrain; no Display options rule matches in the value's default state;
// the close rule's name says "close".
func TestDisplayRules(t *testing.T) {
	lines, _, _, err := gptRuleSets()
	if err != nil {
		t.Fatal(err)
	}
	var display []map[string]any
	for i, x := range lines {
		r := x.(map[string]any)
		if strings.HasPrefix(r["name"].(string), displayRulePrefix) {
			display = append(display, r)
		} else if len(display) > 0 {
			t.Errorf("rule %d %q comes after a Display options rule: they must be last", i, r["name"])
		}
	}
	if len(display) != 8 {
		t.Fatalf("%d Display options rules, want 8", len(display))
	}
	defaults := displayValueEntry(gptFolder)["data"].(map[string]any)
	matchesDefault := func(c map[string]any) bool {
		v := defaults[c["data-field"].(string)]
		switch c["operator"] {
		case "is_false":
			return v == false
		case "is_true":
			return v == true
		case "one_of":
			for _, o := range c["operand"].([]any) {
				if o == v {
					return true
				}
			}
			return false
		}
		t.Fatalf("operator %v", c["operator"])
		return false
	}
	closes := map[string][]string{}
	hues := map[string]int{}
	for _, r := range display {
		name := r["name"].(string)
		offInDefault, usedBy, terrain := false, "", ""
		for _, x := range r["conditions"].([]any) {
			c := x.(map[string]any)
			switch {
			case c["field"] == "value":
				if c["value-name"] != "Display options" {
					t.Errorf("%q: a value condition on %v", name, c["value-name"])
				}
				if !matchesDefault(c) {
					offInDefault = true
				}
			case c["type"] == gptUsedByType:
				usedBy = c["operand"].([]any)[0].(string)
			case c["type"] == typeTerrain:
				terrain = c["operand"].(string)
			default:
				t.Errorf("%q: a condition on %v", name, c)
			}
		}
		if !offInDefault {
			t.Errorf("%q matches in the default state", name)
		}
		switch {
		case usedBy != "":
			b, ok := r["behaviour"].(map[string]any)
			if !ok || b["close"] != "yes" || r["style"] != nil || !strings.HasSuffix(name, " → close") {
				t.Errorf("%q: behaviour %v, style %v, want close only", name, r["behaviour"], r["style"])
			}
			var fs []string
			for _, x := range r["conditions"].([]any) {
				if c := x.(map[string]any); c["field"] == "value" {
					fs = append(fs, c["data-field"].(string)+" "+c["operator"].(string))
				}
			}
			closes[usedBy] = fs
		case terrain != "":
			l, ok, err := ruleRecord(r, typeStyleLine)
			if err != nil || !ok || len(l) != 2 {
				t.Fatalf("%q: line %v (%v), want a hue only", name, l, err)
			}
			hues[terrain] = l["hue"].(int)
		}
	}
	want := map[string]string{
		usedHikers:      "show_hiking is_false",
		usedPackrafters: "show_packrafting is_false",
		usedBoth:        "show_hiking is_false,show_packrafting is_false",
	}
	for v, w := range want {
		if got := strings.Join(closes[v], ","); got != w {
			t.Errorf("Close %s when %q, want %q", v, got, w)
		}
	}
	wantHues := map[string]int{"trail": 140, "major_road": 30, "minor_road": 55, "cross_country": 330, "bush_bash": 285}
	for k, h := range wantHues {
		if hues[k] != h {
			t.Errorf("Terrain %s hue %d, want %d", k, hues[k], h)
		}
	}
	// Water and ferry have no Terrain rule: fjord, lake and river keep the
	// Paddling blue, ferry the route red.
	for _, k := range []string{"fjord", "lake", "river", "ferry"} {
		if _, ok := hues[k]; ok {
			t.Errorf("Line style Terrain colours %s", k)
		}
	}
}

// TestUsedByTypeHasItsFieldAndMarker: the Used by type's used_by field
// offers hikers, packrafters and both, and the type has its own marker.
func TestUsedByTypeHasItsFieldAndMarker(t *testing.T) {
	for _, x := range gptDatatypeEntry(gptFolder)["types"].([]any) {
		m := x.(map[string]any)
		if m["datatype"] != gptUsedByType {
			continue
		}
		if _, ok := m["marker"]; !ok {
			t.Error("no marker")
		}
		f := m["fields"].([]any)[0].(map[string]any)
		var vs []string
		for _, o := range f["options"].([]any) {
			vs = append(vs, o.(map[string]any)["value"].(string))
		}
		if f["name"] != "used_by" || strings.Join(vs, ",") != "hikers,packrafters,both" {
			t.Errorf("field %v options %v", f["name"], vs)
		}
		return
	}
	t.Fatal("no Used by type")
}

// TestNoUsedByMarkerDraws: the Used by type has its marker, but the "Used by
// → no marker" rule gives it marker type none, so a network of Used by
// highlights draws no marker and its map key has no row for them: the
// default map looks as before.
func TestNoUsedByMarkerDraws(t *testing.T) {
	n := &vnx.Network{Name: "GPT99 test", Arcs: map[string]vnx.Arc{"a1": {}, "a2": {}, "a3": {}}}
	for i, v := range []string{usedHikers, usedPackrafters, usedBoth} {
		a := []string{"a1", "a2", "a3"}[i]
		n.Highlights = append(n.Highlights,
			vnx.Highlight{Walk: []vnx.Pass{{Arc: a}}, Data: routeRecords("RR")},
			vnx.Highlight{Walk: []vnx.Pass{{Arc: a}}, Data: []vnx.Record{rec(gptUsedByType, map[string]any{"used_by": v})}})
	}
	rows, err := networkMarkRows(n)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Errorf("marker rows %q, want none", rows)
	}
	key, err := networkMapKey(n)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(key, "Used by") || strings.Contains(key, "lucide:users") {
		t.Errorf("the map key has a Used by row:\n%s", key)
	}
	rules, err := gptMarkRules()
	if err != nil {
		t.Fatal(err)
	}
	hidden := false
	for _, mr := range rules {
		if slices.Contains(mr.hidden, gptUsedByType) {
			hidden = true
		}
	}
	if !hidden {
		t.Error("no rule hides the Used by marker")
	}
}
