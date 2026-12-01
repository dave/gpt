package vnxbuild

import (
	"reflect"
	"strings"
	"testing"

	"github.com/dave/gpt/geo"
	"github.com/dave/gpt/globals"
	"github.com/dave/gpt/routedata"
	"github.com/dave/vnx/go/pkg/vnx"
)

// testSection is a section with a regular route of two trail segments, an
// option of one and a variant of one.
func testSection() *routedata.Section {
	sec := &routedata.Section{Key: globals.SectionKey{Number: 7}, Name: "Laguna Dial", Routes: map[routedata.RouteKey]*routedata.Route{}}
	seg := func(code string, lat float64) *routedata.Segment {
		return &routedata.Segment{Code: code, Terrains: []string{"TL"}, Verification: "V", Directional: "2", Line: geo.Line{
			{Lat: lat, Lon: -71.0, Ele: 1000}, {Lat: lat - 0.01, Lon: -71.0, Ele: 1100}, {Lat: lat - 0.02, Lon: -71.0, Ele: 1200}}}
	}
	rr := routedata.RouteKey{Required: globals.REGULAR}
	op := routedata.RouteKey{Required: globals.OPTIONAL, Option: 2}
	va := routedata.RouteKey{Required: globals.OPTIONAL, Variant: "A"}
	sec.RouteKeys = []routedata.RouteKey{rr, op, va}
	reg := []*routedata.Segment{seg("RR", -36.0), seg("RR", -36.02)}
	sec.Routes[rr] = &routedata.Route{Section: sec, Key: rr, All: reg, Modes: map[globals.ModeType]*routedata.RouteModeData{
		globals.HIKE: {Segments: reg}, globals.RAFT: {Segments: reg}}}
	sec.Routes[op] = &routedata.Route{Section: sec, Key: op, Option: "Ridge", All: []*routedata.Segment{seg("OH", -36.5)}}
	sec.Routes[va] = &routedata.Route{Section: sec, Key: va, All: []*routedata.Segment{seg("OH", -36.7)}}
	return sec
}

// A route highlight has its name as the highlight's own, and one Route
// record with no rating (the GPT rates no route) and no name: Route has no
// name field. Only a route highlight has a name. Twin route and
// terrain highlights stay apart.
func TestRouteHighlightsNamedWithOneRouteRecord(t *testing.T) {
	st := &Stats{Highlights: map[string]int{}}
	sb, err := sectionNetwork(testSection(), st)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	routeOf := func(h vnx.Highlight) []vnx.Record {
		return append(append(recordsOf(h, typeRoute), recordsOf(h, gptOptionType)...), recordsOf(h, gptVariantType)...)
	}
	for i, h := range sb.net.Highlights {
		routes := routeOf(h)
		if len(routes) == 0 {
			continue
		}
		if len(routes) != 1 {
			t.Errorf("highlight %d: %d route records, want 1", i, len(routes))
		}
		body := routes[0].Body
		if _, ok := body[mainField(typeRoute)]; ok {
			t.Errorf("highlight %d: Route %v has a rating", i, body)
		}
		if _, ok := body["name"]; ok {
			t.Errorf("highlight %d: Route %v has a name key", i, body)
		}
		names = append(names, h.Name)
	}
	if want := []string{"GPT07", "Option 2 (Ridge)", "Variant A"}; !reflect.DeepEqual(names, want) {
		t.Errorf("route highlight names %q, want %q", names, want)
	}
	for i, h := range sb.net.Highlights {
		if len(routeOf(h)) == 0 && h.Name != "" {
			t.Errorf("highlight %d is not a route but has the name %q", i, h.Name)
		}
	}
	// The three routes' walks are also the three terrain runs: twins, kept
	// apart.
	if st.Highlights["route"] != 3 || st.Highlights["terrain"] != 3 {
		t.Errorf("highlights %v, want 3 route and 3 terrain (twins not merged)", st.Highlights)
	}
}

// A hiker-report stretch is records only: its Hiker report record, its note text as a Note (the title is the note's bold head), and
// its hazard; no Route, because a stretch is not a route.
func TestStretchHighlightCarriesRecordsOnly(t *testing.T) {
	pn := &placedNote{md: "**Pass to Laguna Liay** · 2025-12-19\n\nWe crossed.", hazard: "Snow on the pass"}
	h := stretchHighlight(nil, pn)
	if n := len(recordsOf(h, typeRoute)); n != 0 {
		t.Errorf("stretch has %d Route records, want 0", n)
	}
	notes := recordsOf(h, typeNote)
	if len(notes) != 1 || notes[0].Body[mainField(typeNote)] != pn.md {
		t.Errorf("stretch notes %v, want one Note with the note's markdown", notes)
	}
	if hz := recordsOf(h, typeHazard); len(hz) != 1 || hz[0].Body["description"] != pn.hazard {
		t.Errorf("stretch hazards %v", hz)
	}
	if rs := recordsOf(h, gptHikerReportType); len(rs) != 1 || len(rs[0].Body) != 0 {
		t.Errorf("stretch hiker reports %v, want one with no fields", rs)
	}
	if rs := recordsOf(h, "app.viatrail.tag"); len(rs) != 0 {
		t.Errorf("stretch tags %v, want none", rs)
	}
}

// Notes about one route become Note records on its highlight, newest first,
// each with its hazard; the highlight gets no notes.
func TestRouteNotesBecomeNoteRecords(t *testing.T) {
	h := vnx.Highlight{Name: "GPT07", Data: routeRecords("RR")}
	addNoteRecords(&h.Data, []*placedNote{
		{md: "older", date: "2024-01", key: "2024-01-31", order: 1},
		{md: "newer", date: "2025-02", key: "2025-02-28", order: 2, hazard: "Ford is deep"},
	})
	var types, texts []string
	for _, r := range h.Data {
		types = append(types, r.Type)
		if r.Type != typeRoute {
			texts = append(texts, r.Body[mainField(r.Type)].(string))
		}
	}
	if want := []string{typeRoute, typeNote, typeHazard, typeNote}; !reflect.DeepEqual(types, want) {
		t.Errorf("records %v, want %v", types, want)
	}
	if want := []string{"newer", "Ford is deep", "older"}; !reflect.DeepEqual(texts, want) {
		t.Errorf("texts %q, want %q", texts, want)
	}
}

// regSection is a section whose regular route has the given hiking and
// packrafting segments (nil for a mode it has not), in parts by direction
// ("" for one part).
func regSection(code string, parts map[string][2][]*routedata.Segment) *routedata.Section {
	sec := &routedata.Section{Key: globals.SectionKey{Number: 7}, Routes: map[routedata.RouteKey]*routedata.Route{}}
	if code == "29P" {
		sec.Key = globals.SectionKey{Number: 29, Suffix: "P"}
	}
	for _, dir := range []string{"", "N", "S"} {
		p, ok := parts[dir]
		if !ok {
			continue
		}
		k := routedata.RouteKey{Required: globals.REGULAR, Direction: dir}
		r := &routedata.Route{Section: sec, Key: k, Modes: map[globals.ModeType]*routedata.RouteModeData{}}
		for m, segs := range p {
			if segs != nil {
				r.Modes[globals.ModeType(m)] = &routedata.RouteModeData{Segments: segs}
				r.All = append(r.All, segs...)
			}
		}
		sec.RouteKeys = append(sec.RouteKeys, k)
		sec.Routes[k] = r
	}
	return sec
}

// TestRegularRoutes: one Route per mode with a line, mode
// both where the two lines are the same; a two-part route is one line, the
// N part reversed; a branch section is one Route per part.
func TestRegularRoutes(t *testing.T) {
	a, b, c := &routedata.Segment{Code: "RR"}, &routedata.Segment{Code: "RH"}, &routedata.Segment{Code: "RP"}
	type got struct {
		name, mode string
		n          int
	}
	for _, tc := range []struct {
		name  string
		code  string
		parts map[string][2][]*routedata.Segment
		want  []got
	}{
		{"one line", "07", map[string][2][]*routedata.Segment{"": {{a}, {a}}}, []got{{"GPT07", "both", 1}}},
		{"two lines", "07", map[string][2][]*routedata.Segment{"": {{a, b}, {a, c}}},
			[]got{{"GPT07 hiking", "hiking", 2}, {"GPT07 packrafting", "packrafting", 2}}},
		{"packrafting only", "07", map[string][2][]*routedata.Segment{"": {nil, {c}}}, []got{{"GPT07 packrafting", "packrafting", 1}}},
		{"two parts joined", "07", map[string][2][]*routedata.Segment{"N": {{a, b}, nil}, "S": {{c}, nil}},
			[]got{{"GPT07 hiking", "hiking", 3}}},
		{"branches", "29P", map[string][2][]*routedata.Segment{"N": {nil, {a}}, "S": {nil, {c}}},
			[]got{{"GPT29P to GPT30P packrafting", "packrafting", 1}, {"GPT29P to GPT90P packrafting", "packrafting", 1}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rs, err := regularRoutes(regSection(tc.code, tc.parts), GPTRulings())
			if err != nil {
				t.Fatal(err)
			}
			var gs []got
			for _, r := range rs {
				gs = append(gs, got{r.name, r.mode, len(r.segs)})
			}
			if !reflect.DeepEqual(gs, tc.want) {
				t.Fatalf("got %v, want %v", gs, tc.want)
			}
		})
	}
	// The N part comes reversed, then the S part.
	rs, err := regularRoutes(regSection("07", map[string][2][]*routedata.Segment{"N": {{a, b}, nil}, "S": {{c}, nil}}), GPTRulings())
	if err != nil {
		t.Fatal(err)
	}
	if s := rs[0].segs; s[0] != b || s[1] != a || s[2] != c {
		t.Errorf("joined line %v, want N reversed then S", s)
	}
}

// TestRegularRouteWithAGapFails: a mode's line that is not
// one walk is an error, not two Routes.
func TestRegularRouteWithAGapFails(t *testing.T) {
	sec := testSection()
	reg := sec.Routes[routedata.RouteKey{Required: globals.REGULAR}]
	far := &routedata.Segment{Code: "RR", Terrains: []string{"TL"}, Verification: "V", Directional: "2", Line: geo.Line{
		{Lat: -37.0, Lon: -71.0, Ele: 1000}, {Lat: -37.01, Lon: -71.0, Ele: 1000}}}
	reg.All = append(reg.All, far)
	reg.Modes[globals.HIKE].Segments = append(reg.Modes[globals.HIKE].Segments, far)
	st := &Stats{Highlights: map[string]int{}}
	_, err := sectionNetwork(sec, st)
	if err == nil || !strings.Contains(err.Error(), "it has a gap") {
		t.Fatalf("%v, want a gap error", err)
	}
}

// TestOneWayWaterIsAHighlight: a one-way water segment is a
// One-way highlight; a one-way land segment is not.
func TestOneWayWaterIsAHighlight(t *testing.T) {
	sec := testSection()
	reg := sec.Routes[routedata.RouteKey{Required: globals.REGULAR}]
	reg.All[0].Directional, reg.All[0].Terrains = "1", []string{"RI"}
	reg.All[1].Directional = "1" // trail: not water
	st := &Stats{Highlights: map[string]int{}}
	sb, err := sectionNetwork(sec, st)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, h := range sb.net.Highlights {
		n += len(recordsOf(h, gptOneWayType))
	}
	if n != 1 || st.Highlights["one-way"] != 1 {
		t.Fatalf("%d one-way records, stats %v; want 1", n, st.Highlights)
	}
}

// TestAnOptionInOneWalkIsOneHighlight: an option whose OH
// and OP segments are one walk is one Option, mode packrafting; one whose
// segments do not meet stays in pieces, and the build reports the gap.
func TestAnOptionInOneWalkIsOneHighlight(t *testing.T) {
	seg := func(code string, lat float64) *routedata.Segment {
		return &routedata.Segment{Code: code, Terrains: []string{"TL"}, Verification: "V", Directional: "2", Line: geo.Line{
			{Lat: lat, Lon: -71.0, Ele: 1000}, {Lat: lat - 0.02, Lon: -71.0, Ele: 1000}}}
	}
	for _, tc := range []struct {
		name      string
		segs      []*routedata.Segment
		pieces    int
		modes     []string
		joined    int
		splitWant string
	}{
		{"joined", []*routedata.Segment{seg("OH", -36.5), seg("OP", -36.52)}, 1, []string{"packrafting"}, 1, ""},
		{"a gap", []*routedata.Segment{seg("OH", -36.5), seg("OH", -36.6)}, 2, []string{"both", "both"}, 0,
			"GPT07 Option 2 (Ridge): 2 pieces: a gap of 8.9 km; no obvious regular-route link: no path over the regular route joins them"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sec := testSection()
			sec.Routes[routedata.RouteKey{Required: globals.OPTIONAL, Option: 2}].All = tc.segs
			st := &Stats{Highlights: map[string]int{}}
			sb, err := sectionNetwork(sec, st)
			if err != nil {
				t.Fatal(err)
			}
			var modes []string
			for _, h := range sb.net.Highlights {
				for _, r := range recordsOf(h, gptOptionType) {
					modes = append(modes, r.Body["mode"].(string))
				}
			}
			if !reflect.DeepEqual(modes, tc.modes) || st.AltJoined != tc.joined {
				t.Fatalf("option modes %v, joined %d; want %v, %d", modes, st.AltJoined, tc.modes, tc.joined)
			}
			split := strings.Join(st.AltSplit, "; ")
			if split != tc.splitWant {
				t.Fatalf("split %q, want %q", split, tc.splitWant)
			}
		})
	}
}

// altSection is testSection with Option 2's segments segs.
func altSection(segs ...*routedata.Segment) *routedata.Section {
	sec := testSection()
	sec.Routes[routedata.RouteKey{Required: globals.OPTIONAL, Option: 2}].All = segs
	return sec
}

func optSeg(pts ...geo.Pos) *routedata.Segment {
	return &routedata.Segment{Code: "OH", Terrains: []string{"TL"}, Verification: "V", Directional: "2", Line: geo.Line(pts)}
}

func optionHighlights(sb *sectionBuild) []vnx.Highlight {
	var out []vnx.Highlight
	for _, h := range sb.net.Highlights {
		if len(recordsOf(h, gptOptionType)) > 0 {
			out = append(out, h)
		}
	}
	return out
}

// TestAnOptionReadBackwardsIsOneWalk: two pieces that meet end to end, the second drawn the other
// way (two segments the runs cannot turn round), are one walk with the
// second read backwards.
func TestAnOptionReadBackwardsIsOneWalk(t *testing.T) {
	p := func(lat float64) geo.Pos { return geo.Pos{Lat: lat, Lon: -71.0, Ele: 1000} }
	sec := altSection(optSeg(p(-36.50), p(-36.51), p(-36.52)), optSeg(p(-36.56), p(-36.55), p(-36.54)), optSeg(p(-36.54), p(-36.53), p(-36.52)))
	st := &Stats{Highlights: map[string]int{}}
	sb, err := sectionNetwork(sec, st)
	if err != nil {
		t.Fatal(err)
	}
	if hs := optionHighlights(sb); len(hs) != 1 || len(hs[0].Walk) != 3 || st.AltBackwards != 1 {
		t.Fatalf("%d option highlights, backwards %d, split %q; want one walk of 3 arcs, read backwards", len(hs), st.AltBackwards, st.AltSplit)
	}
}

// TestAnOptionStubIsCut: a piece that runs on 111 m past
// where the next one leaves it, to a dead end, is cut there: one walk, and
// the stub's arc leaves the network.
func TestAnOptionStubIsCut(t *testing.T) {
	p := func(lat, lon float64) geo.Pos { return geo.Pos{Lat: lat, Lon: lon, Ele: 1000} }
	a := optSeg(p(-36.50, -71.0), p(-36.51, -71.0), p(-36.519, -71.0), p(-36.52, -71.0))
	b := optSeg(p(-36.519, -71.0), p(-36.519, -70.99), p(-36.519, -70.98))
	st := &Stats{Highlights: map[string]int{}}
	sb, err := sectionNetwork(altSection(a, b), st)
	if err != nil {
		t.Fatal(err)
	}
	if hs := optionHighlights(sb); len(hs) != 1 || st.AltCut != 1 {
		t.Fatalf("%d option highlights, cut %d, split %q; want one, cut", len(hs), st.AltCut, st.AltSplit)
	}
	arcs := len(sb.net.Arcs)
	dropped, err := sb.pruneUnrouted()
	if err != nil {
		t.Fatal(err)
	}
	if dropped != 1 || len(sb.net.Arcs) != arcs-1 {
		t.Fatalf("dropped %d arcs (%d to %d), want the stub's one", dropped, arcs, len(sb.net.Arcs))
	}
}

// TestAnOptionLinkedByTheRegularRoute: two option
// pieces that leave the regular route at two of its nodes are one walk over
// the one shortest stretch of the regular route between them.
func TestAnOptionLinkedByTheRegularRoute(t *testing.T) {
	p := func(lat, lon float64) geo.Pos { return geo.Pos{Lat: lat, Lon: lon, Ele: 1000} }
	a := optSeg(p(-36.0, -70.98), p(-36.0, -70.99), p(-36.0, -71.0))
	b := optSeg(p(-36.02, -71.0), p(-36.02, -70.99), p(-36.02, -70.98))
	st := &Stats{Highlights: map[string]int{}}
	sb, err := sectionNetwork(altSection(a, b), st)
	if err != nil {
		t.Fatal(err)
	}
	hs := optionHighlights(sb)
	if len(hs) != 1 || len(st.AltLinked) != 1 {
		t.Fatalf("%d option highlights, linked %q, split %q; want one, linked", len(hs), st.AltLinked, st.AltSplit)
	}
	if len(hs[0].Walk) != 3 {
		t.Fatalf("walk %v, want piece, regular link, piece", hs[0].Walk)
	}
}

// TestADuplicatePieceIsDropped (GPT22 Option 13): an
// option piece that is another piece again, point for point, is dropped.
func TestADuplicatePieceIsDropped(t *testing.T) {
	p := func(lat float64) geo.Pos { return geo.Pos{Lat: lat, Lon: -71.0, Ele: 1000} }
	st := &Stats{Highlights: map[string]int{}}
	sb, err := sectionNetwork(altSection(
		optSeg(p(-36.50), p(-36.51), p(-36.52)), optSeg(p(-36.52), p(-36.53), p(-36.54)),
		optSeg(p(-36.50), p(-36.51), p(-36.52)), optSeg(p(-36.52), p(-36.53), p(-36.54))), st)
	if err != nil {
		t.Fatal(err)
	}
	if hs := optionHighlights(sb); len(hs) != 1 || len(st.AltDuplicates) != 1 {
		t.Fatalf("%d option highlights, duplicates %q; want one, one duplicate", len(hs), st.AltDuplicates)
	}
}

// TestAWayBackIsNotADuplicate (GPT14 Option 1 B): a piece
// that is an earlier piece the other way round is the way back of an
// out-and-back, and stays; one the same way round is a duplicate, dropped.
func TestAWayBackIsNotADuplicate(t *testing.T) {
	p := func(lat float64) geo.Pos { return geo.Pos{Lat: lat, Lon: -71.0, Ele: 1000} }
	out := optSeg(p(-36.50), p(-36.51), p(-36.52))
	back := optSeg(p(-36.52), p(-36.51), p(-36.50))
	again := optSeg(p(-36.50), p(-36.51), p(-36.52))
	pieces := [][]step{{{out, true}}, {{back, true}}, {{again, true}}}
	kept := dropDuplicatePieces(pieces)
	if len(kept) != 2 || kept[1][0].seg != back {
		t.Fatalf("kept %d pieces, want the way out and the way back", len(kept))
	}
}

// TestAKeptTailIsItsOwnHighlight: a route in keptTails joins
// its main line into one walk by cutting a tail that runs on to other trail,
// and keeps the tail as an Option highlight of its own: nothing leaves the
// network.
func TestAKeptTailIsItsOwnHighlight(t *testing.T) {
	testRulings = Rulings{KeptTails: map[string]float64{"GPT07 Option 2 (Ridge)": 850}}
	t.Cleanup(func() { testRulings = Rulings{} })
	p := func(lat, lon float64) geo.Pos { return geo.Pos{Lat: lat, Lon: lon, Ele: 1000} }
	// A ends on the regular route's first node, 111 m past where B leaves it.
	a := optSeg(p(-35.95, -71.0), p(-35.999, -71.0), p(-36.0, -71.0))
	b := optSeg(p(-35.999, -71.0), p(-35.999, -70.99), p(-35.999, -70.98))
	st := &Stats{Highlights: map[string]int{}}
	sb, err := sectionNetwork(altSection(a, b), st)
	if err != nil {
		t.Fatal(err)
	}
	hs := optionHighlights(sb)
	if len(hs) != 2 || len(st.AltKeptTails) != 1 || len(st.AltSplit) != 0 {
		t.Fatalf("%d option highlights, kept tails %q, split %q; want the main walk and its tail", len(hs), st.AltKeptTails, st.AltSplit)
	}
	if dropped, err := sb.pruneUnrouted(); err != nil || dropped != 0 {
		t.Fatalf("pruned %d arcs (%v), want none: the tail stays", dropped, err)
	}
}

// stubSection is TestAnOptionStubIsCut's option: a piece that runs on 111 m
// past where the next leaves it, to a dead end, built and joined.
func stubSection(t *testing.T) *sectionBuild {
	t.Helper()
	p := func(lat, lon float64) geo.Pos { return geo.Pos{Lat: lat, Lon: lon, Ele: 1000} }
	a := optSeg(p(-36.50, -71.0), p(-36.51, -71.0), p(-36.519, -71.0), p(-36.52, -71.0))
	b := optSeg(p(-36.519, -71.0), p(-36.519, -70.99), p(-36.519, -70.98))
	st := &Stats{Highlights: map[string]int{}}
	sb, err := sectionNetwork(altSection(a, b), st)
	if err != nil {
		t.Fatal(err)
	}
	if len(sb.cutArcs) != 1 {
		t.Fatalf("cut arcs %v, want the stub's one", sb.cutArcs)
	}
	return sb
}

// TestPruneDropsOnlyCutArcs: an arc no route walks that no join
// cut stays, for networkMapKey to refuse; only the cut stub goes.
func TestPruneDropsOnlyCutArcs(t *testing.T) {
	sb := stubSection(t)
	var any vnx.Arc
	for _, a := range sb.net.Arcs {
		any = a
		break
	}
	sb.net.Arcs["stray"] = vnx.Arc{From: any.From, To: any.To}
	dropped, err := sb.pruneUnrouted()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := sb.net.Arcs["stray"]; !ok || dropped != 1 {
		t.Fatalf("dropped %d, stray kept %v; want the stub only, the stray kept", dropped, ok)
	}
}

// TestPruneRefusesToLoseAHighlight: a highlight that walks only
// a cut stub would be lost with its records: an error.
func TestPruneRefusesToLoseAHighlight(t *testing.T) {
	sb := stubSection(t)
	var stub string
	for a := range sb.cutArcs {
		stub = a
	}
	arc := sb.net.Arcs[stub]
	sb.net.Highlights = append(sb.net.Highlights, vnx.Highlight{
		Walk: []vnx.Pass{{Arc: stub, From: &vnx.Endpoint{Node: arc.From}, To: &vnx.Endpoint{Node: arc.To}}},
		Data: []vnx.Record{rec(typeNote, map[string]any{"text": "a placed note"})}})
	if _, err := sb.pruneUnrouted(); err == nil || !strings.Contains(err.Error(), "it would be lost") {
		t.Fatalf("%v, want an error: the highlight would be lost", err)
	}
}

// TestCheckNamedRoutes: a piecesKept or keptTails key that no
// route matched fails the build.
func TestCheckNamedRoutes(t *testing.T) {
	rl := GPTRulings()
	used := map[string]bool{}
	for k := range rl.PiecesKept {
		used[k] = true
	}
	for k := range rl.KeptTails {
		used[k] = true
	}
	if err := checkNamedRoutes(used, rl); err != nil {
		t.Fatal(err)
	}
	for k := range rl.KeptTails {
		delete(used, k)
		break
	}
	if err := checkNamedRoutes(used, rl); err == nil {
		t.Fatal("a keptTails key no route matched passed")
	}
}
