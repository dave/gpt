package vnxbuild

import (
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/dave/gpt/geo"
	"github.com/dave/gpt/globals"
	"github.com/dave/gpt/routedata"
	"github.com/dave/vnx/go/pkg/vnx"
)

// placeFixture is one section (GPT07) for placeNotes: a regular route in
// three pieces (RR, RH, RR, split where the code changes) and Option 2, with
// four waypoints on or near the regular route, and two library place names.
type placeFixture struct {
	part, sub string // the unit's part and sub-part (place)
	secs      map[string]*sectionBuild
	sb        *sectionBuild
	lib       *library
	x         *placeIndex
	st        *Stats
}

func newPlaceFixture(t *testing.T) *placeFixture {
	t.Helper()
	f := &placeFixture{
		st: &Stats{Highlights: map[string]int{}, Notes: map[string]int{}},
		lib: &library{towns: map[string]*libraryTown{}, names: []*libraryName{
			{key: "laguna azul", lat: -36.048, lon: -71.0}, // 220 m from Vega Larga
			{key: "volcan remoto", lat: -36.2, lon: -71.0}, // 17 km from every point
		}},
		x:    newPlaceIndex(),
		secs: map[string]*sectionBuild{},
		part: "Section Log, Alerts and Suggestions",
		sub:  "Season 2025/26",
	}
	f.sb = f.addSection(t, 7, 0)
	return f
}

// addSection adds a section like GPT07 to the fixture, its number given and
// dlat degrees north of GPT07.
func (f *placeFixture) addSection(t *testing.T, number int, dlat float64) *sectionBuild {
	t.Helper()
	sec := &routedata.Section{Key: globals.SectionKey{Number: number}, Name: "Laguna Dial", Routes: map[routedata.RouteKey]*routedata.Route{}}
	code := sec.Key.Code()
	seg := func(c string, lat float64) *routedata.Segment {
		lat += dlat
		return &routedata.Segment{Code: c, Terrains: []string{"TL"}, Verification: "V", Directional: "2", Line: geo.Line{
			{Lat: lat, Lon: -71.0, Ele: 1000}, {Lat: lat - 0.01, Lon: -71.0, Ele: 1100}, {Lat: lat - 0.02, Lon: -71.0, Ele: 1200}}}
	}
	rr := routedata.RouteKey{Required: globals.REGULAR}
	op := routedata.RouteKey{Required: globals.OPTIONAL, Option: 2}
	sec.RouteKeys = []routedata.RouteKey{rr, op}
	sec.Routes[rr] = withModes(&routedata.Route{Section: sec, Key: rr, All: []*routedata.Segment{seg("RR", -36.0), seg("RH", -36.02), seg("RR", -36.04)}})
	sec.Routes[op] = &routedata.Route{Section: sec, Key: op, Option: "Ridge", All: []*routedata.Segment{seg("OH", -36.5)}}
	wp := func(name string, lat, lon float64) routedata.Waypoint {
		return routedata.Waypoint{Pos: geo.Pos{Lat: lat + dlat, Lon: lon, Ele: 1000}, Name: strings.ReplaceAll(name, "{07}", "{"+code+"}")}
	}
	sec.Waypoints = []routedata.Waypoint{
		wp("Camp {07} [1.0/1000]", -36.005, -71.0),
		wp("Puesto {07} [3.0/1100] (Puesto Rojo)", -36.01, -71.0),
		wp("Camp {07} [5.0/1200] (Vega Larga)", -36.05, -71.0),
		wp("Camp {07} [9.0/1300] (Cerro Lejos)", -36.05, -71.03), // 2.7 km off the trail
	}
	sb, err := sectionNetwork(sec, f.st)
	if err != nil {
		t.Fatal(err)
	}
	f.secs[code] = sb
	for i, w := range sec.Waypoints {
		f.x.add(&refPoint{Code: code, Index: i, Raw: w.Name, Lat: w.Lat, Lon: w.Lon})
	}
	return sb
}

// unit is a unit of the fixture's part and sub-part, on the pages of codes,
// one paragraph per line.
func (f *placeFixture) unit(key string, codes []string, paras ...string) *notesUnit {
	u := &notesUnit{Key: key, Codes: codes, Part: f.part, Sub: f.sub, Date: "2026-11-17", Paras: paras}
	for _, p := range paras {
		u.Rich = append(u.Rich, &richLine{plain: p})
	}
	return u
}

// placePages runs placeNotes on pages, each a section code and its units in
// page order, with a reading per unit. units are every unit once, in key
// order, as loadNotes gives them.
func (f *placeFixture) placePages(pages []*notesPage, readings ...unitReading) error {
	cache := map[string]unitReading{}
	seen := map[string]bool{}
	var units []*notesUnit
	for _, p := range pages {
		for _, u := range p.Units {
			if !seen[u.Key] {
				seen[u.Key] = true
				units = append(units, u)
			}
		}
	}
	sort.Slice(units, func(i, j int) bool { return units[i].Key < units[j].Key })
	for _, r := range readings {
		cache[r.Key] = r
	}
	return placeNotes(pages, units, cache, f.x, f.secs, f.lib, f.st)
}

// place runs placeNotes on one unit of GPT07 with one note per paragraph.
func (f *placeFixture) place(t *testing.T, notes ...noteReading) {
	t.Helper()
	if err := f.tryPlace(notes...); err != nil {
		t.Fatal(err)
	}
}

func (f *placeFixture) tryPlace(notes ...noteReading) error {
	u := &notesUnit{Key: "u1", Codes: []string{"07"}, Part: f.part, Sub: f.sub, Date: "2026-11-17"}
	for i := range notes {
		p := "paragraph " + notes[i].Title
		u.Paras = append(u.Paras, p)
		u.Rich = append(u.Rich, &richLine{plain: p})
		notes[i].Paras = []int{i + 1}
		if notes[i].Kind == "" {
			notes[i].Kind = "report"
		}
	}
	return f.placePages([]*notesPage{{File: "GPT07.html", Code: "07", Units: []*notesUnit{u}}}, unitReading{Key: "u1", Notes: notes})
}

func holds(ns []*placedNote, sub string) bool {
	for _, n := range ns {
		if strings.Contains(n.md, sub) {
			return true
		}
	}
	return false
}

// A note with no ref but named places goes to the nearest point of its one
// place, or over a stretch from its first place to its last; a name the
// index does not know is no place. A trip report never goes by a place it
// only names: it goes on its section (Dave, 2026-11-18: "Notes should never
// be duplicated in the GPT file"; a report is about the trail, not the
// place it mentions).
func TestPlacesNoteByPlaces(t *testing.T) {
	f := newPlaceFixture(t)
	highlights := len(f.sb.net.Highlights)
	f.place(t,
		noteReading{Title: "A", Kind: "alert", Places: []string{"Puesto Rojo"}},
		noteReading{Title: "B", Kind: "alert", Places: []string{"Puesto Rojo", "Laguna Azul"}},
		noteReading{Title: "C", Kind: "alert", Places: []string{"Nowhere"}},
		noteReading{Title: "D", Kind: "report", Places: []string{"Puesto Rojo"}},
	)
	if !holds(f.sb.points[1], "paragraph A") || holds(f.sb.points[1], "paragraph D") {
		t.Errorf("Puesto Rojo's point holds %v, want note A and not report D", f.sb.points[1])
	}
	if len(f.sb.net.Highlights) != highlights+1 || f.st.Notes["stretch"] != 1 {
		t.Fatalf("note B made %d highlights (stretch %d), want one stretch", len(f.sb.net.Highlights)-highlights, f.st.Notes["stretch"])
	}
	if h := f.sb.net.Highlights[highlights]; len(recordsOf(h, typeNote)) != 1 || !strings.Contains(recordsOf(h, typeNote)[0].Body["text"].(string), "paragraph B") {
		t.Errorf("the stretch's notes %v, want note B", recordsOf(h, typeNote))
	}
	if len(f.sb.placed) != 2 || !holds(f.sb.placed, "paragraph C") || !holds(f.sb.placed, "paragraph D") {
		t.Errorf("the section holds %d notes, want notes C and D", len(f.sb.placed))
	}
	if len(f.st.PlaceErrors) != 0 {
		t.Errorf("placement errors %q", f.st.PlaceErrors)
	}
}

// highlightNotes is how many Note records on the fixture's highlights hold
// sub.
func (f *placeFixture) highlightNotes(sub string) int {
	n := 0
	for _, h := range f.sb.net.Highlights {
		for _, text := range noteRecordTexts(h.Data) {
			if strings.Contains(text, sub) {
				n++
			}
		}
	}
	return n
}

// A note on the regular route goes on its section once, its header naming
// the route; no route piece carries it (Dave, 2026-11-18: "Notes should
// never be duplicated in the GPT file"; it was on every piece).
func TestARouteNoteGoesOnItsSectionOnce(t *testing.T) {
	f := newPlaceFixture(t)
	f.place(t, noteReading{Title: "A", Routes: []string{"RR"}})
	// Dave, Q-592: one Route per mode; the fixture's packrafting line is
	// its first RR segment (withModes).
	if pieces := f.sb.routes["RR"]; len(pieces) != 2 {
		t.Fatalf("the regular route has %d Routes, want 2 (hiking, packrafting)", len(pieces))
	}
	if n := f.highlightNotes("paragraph A"); n != 0 {
		t.Errorf("%d route pieces carry the note, want none", n)
	}
	if len(f.sb.placed) != 1 || !holds(f.sb.placed, "**A** · 2025/26 · regular route\n") || f.st.Notes["section"] != 1 {
		t.Errorf("the section holds %+v (counts %v), want note A once, headed regular route", f.sb.placed, f.st.Notes)
	}
	if len(f.st.PlaceErrors) != 0 {
		t.Errorf("placement errors %q", f.st.PlaceErrors)
	}
}

// A note on several routes goes on its section once, its header naming each
// (Dave, 2026-11-18: "Notes should never be duplicated in the GPT file").
func TestMultiRouteNote(t *testing.T) {
	f := newPlaceFixture(t)
	f.place(t, noteReading{Title: "A", Routes: []string{"RR", "02"}})
	if n := f.highlightNotes("paragraph A"); n != 0 {
		t.Errorf("%d route pieces carry the note, want none", n)
	}
	if len(f.sb.placed) != 1 || !holds(f.sb.placed, "**A** · 2025/26 · regular route, Option 2\n") || len(f.st.PlaceErrors) != 0 {
		t.Errorf("section notes %+v, errors %q: want note A once, headed with both routes", f.sb.placed, f.st.PlaceErrors)
	}
}

// A reading writes an option with one digit ("2", "2a") as often as "02":
// its header says "Option 2", and the note is on the section (Dave,
// 2026-11-18). A code that is still unknown after the padding stays an
// error.
func TestRouteCodeWithOneDigitOption(t *testing.T) {
	f := newPlaceFixture(t)
	f.place(t, noteReading{Title: "A", Routes: []string{"2"}}, noteReading{Title: "B", Routes: []string{"9Z"}})
	if !holds(f.sb.placed, "**A** · 2025/26 · Option 2\n") {
		t.Errorf("the section's notes %+v, want note A headed Option 2", f.sb.placed)
	}
	if len(f.st.PlaceErrors) != 1 || !strings.Contains(f.st.PlaceErrors[0].String(), `note "B": unknown route: route "9Z" is not one of GPT07's`) {
		t.Errorf("placement errors %q, want one for 9Z", f.st.PlaceErrors)
	}
}

// What placement cannot do as a reading says is an error, counted and
// printed, naming the note, its cause and where it went: never a quiet move.
// Since Dave's ruling of 2026-11-18 ("Notes should never be duplicated in
// the GPT file") a stretch with no walk goes on the section, a report does
// not read the places it names (so a far one is no error), and a note that
// names a route goes on the section.
func TestPlacementErrorsAreCounted(t *testing.T) {
	f := newPlaceFixture(t)
	f.place(t,
		noteReading{Title: "Unknown route", Routes: []string{"09Z"}},
		noteReading{Title: "Far place", Kind: "alert", Places: []string{"Volcan Remoto"}},
		noteReading{Title: "No walk", Kind: "alert", Places: []string{"Puesto Rojo", "Cerro Lejos"}},
		noteReading{Title: "Far place on a route", Kind: "alert", Places: []string{"Volcan Remoto"}, Routes: []string{"02"}},
		noteReading{Title: "Far place in a report", Places: []string{"Volcan Remoto"}},
		noteReading{Title: "Nothing", Kind: "info", Scope: "item"},
	)
	want := []string{
		`note "Unknown route": unknown route: route "09Z" is not one of GPT07's: left out of its header; the note is on the section`,
		`note "Far place": far place: "Volcan Remoto" is 16.7 km from a point: no point within 5 km: on the section`,
		`note "No walk": no stretch: a place off the trail: GPT07: its last place is 2.7 km from the trail (at most 0.5 km): on the section`,
		`note "Nothing": scope item, nothing to place: its reading is about an item, and names no ref, place, route or new place: on the section`,
	}
	if len(f.st.PlaceErrors) != len(want) {
		t.Fatalf("placement errors %q, want %d", f.st.PlaceErrors, len(want))
	}
	for i, w := range want {
		if !strings.Contains(f.st.PlaceErrors[i].String(), w) {
			t.Errorf("error %d %q, want %q", i, f.st.PlaceErrors[i], w)
		}
	}
	for _, title := range []string{"Unknown route", "Far place", "No walk", "Far place on a route", "Far place in a report", "Nothing"} {
		if !endsWith(f.sb.placed, "\n\nparagraph "+title) {
			t.Errorf("note %q is not on the section", title)
		}
	}
	if len(f.sb.points) != 0 || f.highlightNotes("paragraph") != 0 {
		t.Errorf("point notes %v: want every note on the section", f.sb.points)
	}
}

// endsWith says whether a note in ns ends with suffix.
func endsWith(ns []*placedNote, suffix string) bool {
	for _, n := range ns {
		if strings.HasSuffix(n.md, suffix) {
			return true
		}
	}
	return false
}

// A trip report that names a place it is not at goes on its section, and its
// hazard marks nothing: a section is not one place (Dave, 2026-11-18: "Notes
// should never be duplicated in the GPT file"; Tobias's "dry lakes along the
// long road walk" marked one waypoint).
func TestAReportNamingAPlaceGoesOnItsSection(t *testing.T) {
	f := newPlaceFixture(t)
	f.place(t, noteReading{Title: "Long road walk", Who: "Tobias", Places: []string{"Puesto Rojo", "Laguna Azul"},
		Hazard: "The lakes along the long road walk are dry"})
	if len(f.sb.placed) != 1 || !holds(f.sb.placed, "paragraph Long road walk") {
		t.Errorf("the section holds %+v, want the report", f.sb.placed)
	}
	if len(f.sb.points) != 0 || f.highlightNotes("paragraph") != 0 {
		t.Errorf("point notes %v: want the report on the section only", f.sb.points)
	}
	for _, p := range f.sb.net.Points {
		for _, r := range p.Data {
			if r.Type == typeHazard {
				t.Errorf("point %q has a hazard %v", p.Name, r.Body)
			}
		}
	}
	for _, h := range f.sb.net.Highlights {
		if len(recordsOf(h, typeHazard)) != 0 {
			t.Errorf("highlight %q has a hazard", h.Name)
		}
	}
	if len(f.st.PlaceErrors) != 0 {
		t.Errorf("placement errors %q", f.st.PlaceErrors)
	}
}

// An alert about one place keeps its point, and its hazard is on that point
// (Dave, 2026-11-18: "Alerts and info notes about one place keep their
// waypoint").
func TestAnAlertNamingOnePlaceKeepsItsPointAndHazard(t *testing.T) {
	f := newPlaceFixture(t)
	f.place(t, noteReading{Title: "Bull", Kind: "alert", Places: []string{"Puesto Rojo"}, Hazard: "An angry bull at the puesto"})
	texts := noteRecordTexts(f.sb.net.Points[1].Data)
	if len(texts) != 1 || !strings.Contains(texts[0], "paragraph Bull") {
		t.Errorf("Puesto Rojo's notes %q, want the alert", texts)
	}
	var hazards []string
	for _, r := range f.sb.net.Points[1].Data {
		if r.Type == typeHazard {
			hazards = append(hazards, r.Body["description"].(string))
		}
	}
	if len(hazards) != 1 || !strings.HasPrefix(hazards[0], "An angry bull at the puesto.") {
		t.Errorf("Puesto Rojo's hazards %q, want the alert's", hazards)
	}
	if len(f.sb.placed) != 0 {
		t.Errorf("the section holds %+v, want nothing", f.sb.placed)
	}
}

// A note whose places (refs) no stretch joins goes on the section of its
// places, with a placement error that says so (Dave, 2026-11-18: it was on
// the first place's point).
func TestAFailedStretchFromRefsGoesOnTheSection(t *testing.T) {
	f := newPlaceFixture(t)
	para := "From {07} [3.0/1100] to {07} [9.0/1300] the path is gone."
	u := f.unit("u1", []string{"07"}, para)
	err := f.placePages([]*notesPage{{File: "GPT07.html", Code: "07", Units: []*notesUnit{u}}},
		unitReading{Key: "u1", Refs: map[string]string{"1.1": "{07} [3.0/1100]", "1.2": "{07} [9.0/1300]"},
			Notes: []noteReading{{Title: "Gone", Kind: "alert", Paras: []int{1}, At: []string{"1.1", "1.2"}, Hazard: "No path"}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.sb.placed) != 1 || !holds(f.sb.placed, "the path is gone") {
		t.Errorf("the section holds %+v, want the note", f.sb.placed)
	}
	if len(f.sb.points) != 0 {
		t.Errorf("point notes %v, want none", f.sb.points)
	}
	if len(f.st.PlaceErrors) != 1 || !strings.Contains(f.st.PlaceErrors[0].String(), `note "Gone": no stretch: a place off the trail: GPT07: its last place is 2.7 km from the trail (at most 0.5 km): on the section`) {
		t.Errorf("placement errors %q, want one saying on the section", f.st.PlaceErrors)
	}
}

// Every note's header has its date, and a point's notes are Note records
// of their own, newest first. The notes are alerts: since Dave's ruling of
// 2026-11-18 a report naming a place goes on its section. A note with no date takes its season, or in
// a part that is not a log the snapshot's date; anywhere else, or with a
// date the code cannot read, it is an error naming the note.
func TestNotesNewestFirstAndDated(t *testing.T) {
	f := newPlaceFixture(t)
	f.place(t,
		noteReading{Title: "A", Kind: "alert", Date: "2024-03-13", Who: "Michaela", Places: []string{"Puesto Rojo"}},
		noteReading{Title: "B", Kind: "alert", Places: []string{"Puesto Rojo"}},
		noteReading{Title: "C", Kind: "alert", Date: "2025-12", Places: []string{"Puesto Rojo"}},
		noteReading{Title: "D", Kind: "alert", Date: "2025", Places: []string{"Puesto Rojo"}},
	)
	var heads []string
	for _, text := range noteRecordTexts(f.sb.net.Points[1].Data) {
		heads = append(heads, strings.SplitN(text, "\n", 2)[0])
	}
	want := []string{"**B** · 2025/26", "**C** · 2025-12", "**D** · 2025", "**A** · 2024-03-13 · Michaela"}
	if !reflect.DeepEqual(heads, want) {
		t.Errorf("Puesto Rojo's notes %q, want %q", heads, want)
	}

	f = newPlaceFixture(t)
	f.part, f.sub = "Transport to and from Route", "Parque Ingles"
	f.place(t, noteReading{Title: "Bus"})
	if len(f.sb.placed) != 1 || f.sb.placed[0].date != "wiki 2026-11-17" || !strings.HasPrefix(f.sb.placed[0].md, "**Bus** · wiki 2026-11-17") {
		t.Errorf("a transport note with no date: %+v, want the snapshot's date", f.sb.placed)
	}

	for _, c := range []struct {
		part, sub, date, want string
	}{
		{"Comments to GPT Track File Updates and Options", "", "", `note "X": no date: not under a season`},
		{"Section Log, Alerts and Suggestions", "Season 2025/26", "2025-13-01", `note "X": date "2025-13-01"`},
		{"Section Log, Alerts and Suggestions", "Season 2025/26", "summer 2025", `note "X": date "summer 2025"`},
	} {
		f = newPlaceFixture(t)
		f.part, f.sub = c.part, c.sub
		err := f.tryPlace(noteReading{Title: "X", Date: c.date})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s / %s, date %q: err %v, want %q", c.part, c.sub, c.date, err, c.want)
		}
	}
}

// A season heading with the second year in full ("Season 2025/2026", GPT33H)
// dates a note as "2025/26"; years that do not follow each other are an error.
func TestSeasonHeadingWithFullSecondYear(t *testing.T) {
	f := newPlaceFixture(t)
	f.part, f.sub = "Section Log, Alerts and Suggestions", "Season 2025/2026"
	// An alert, so it goes on the point it names (Dave, 2026-11-18: a
	// report would go on the section).
	f.place(t, noteReading{Title: "Day 1", Kind: "alert", Places: []string{"Puesto Rojo"}})
	if len(f.sb.placed) != 0 {
		t.Fatalf("a point note went to the section: %+v", f.sb.placed)
	}
	heads := noteRecordTexts(f.sb.net.Points[1].Data)
	if len(heads) != 1 || !strings.HasPrefix(heads[0], "**Day 1** · 2025/26") {
		t.Errorf("Puesto Rojo's notes %q, want one dated 2025/26", heads)
	}
	f = newPlaceFixture(t)
	f.part, f.sub = "Section Log, Alerts and Suggestions", "Season 2025/2027"
	if err := f.tryPlace(noteReading{Title: "X"}); err == nil || !strings.Contains(err.Error(), `"Season 2025/2027": 2027 does not follow 2025`) {
		t.Errorf("Season 2025/2027: err %v", err)
	}
}

// A reading's "page" date marks text in a log part that gives no date and
// sits under no season: the note is dated by the snapshot. "page" under a
// season is an error, and an empty date there stays one.
func TestPageDateIsTheSnapshot(t *testing.T) {
	f := newPlaceFixture(t)
	f.part, f.sub = "Section Log, Alerts and Suggestions", ""
	f.place(t, noteReading{Title: "Go north", Date: "page"})
	if len(f.sb.placed) != 1 || f.sb.placed[0].date != "wiki 2026-11-17" || !strings.HasPrefix(f.sb.placed[0].md, "**Go north** · wiki 2026-11-17") {
		t.Errorf("a page-dated note: %+v, want the snapshot's date", f.sb.placed)
	}
	f = newPlaceFixture(t)
	f.part, f.sub = "Section Log, Alerts and Suggestions", "Season 2025/26"
	if err := f.tryPlace(noteReading{Title: "X", Date: "page"}); err == nil || !strings.Contains(err.Error(), `date "page" under season 2025/26`) {
		t.Errorf("page under a season: err %v", err)
	}
	f = newPlaceFixture(t)
	f.part, f.sub = "Section Log, Alerts and Suggestions", ""
	if err := f.tryPlace(noteReading{Title: "X"}); err == nil || !strings.Contains(err.Error(), "no date: not under a season") {
		t.Errorf("no date in a log part: err %v", err)
	}
}

// A season sorts as its end (July to June): 2025/26 after 2025-04-02 and
// after every day of 2025, before 2026-07-01.
func TestSeasonSortsAsItsEnd(t *testing.T) {
	key := func(d string) string {
		k, err := dateKey(d)
		if err != nil {
			t.Fatalf("%s: %v", d, err)
		}
		return k
	}
	if s := key("2025/26"); s != "2026-06-30" || s <= key("2025-04-02") || s <= key("2025-12-31") || s >= key("2026-07-01") {
		t.Errorf("2025/26 sorts as %s", s)
	}
	if key("2024-02") != "2024-02-29" || key("2025") != "2025-12-31" {
		t.Errorf("a month sorts as %s, a year as %s: want their last days", key("2024-02"), key("2025"))
	}
	if _, err := dateKey("2025/27"); err == nil {
		t.Error("season 2025/27 is not refused")
	}
	got := sortNotes([]*placedNote{
		{md: "april", key: key("2025-04-02"), order: 1},
		{md: "season", key: key("2025/26"), order: 2},
	})
	if got[0].md != "season" {
		t.Errorf("newest first: %s, %s", got[0].md, got[1].md)
	}
}

// sectionNoteFixture is GPT07's section with its page and one note about
// the whole section.
func sectionNoteFixture(t *testing.T) *sectionBuild {
	f := newPlaceFixture(t)
	f.part, f.sub = "Overview", ""
	f.place(t, noteReading{Title: "About", Date: "2025-01-02"})
	f.sb.page = []*notesPage{{File: "GPT07.html", Code: "07", Date: "2026-11-17", Revision: 127863}}
	return f.sb
}

// The section's note has no terrain table, and the parser no longer reads
// one: a "#1 at 0.0 km" line before the first part is an error.
func TestSectionNoteHasNoTerrainTable(t *testing.T) {
	md, err := sectionNoteFixture(t).notes()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(md, "Terrain") || strings.Contains(md, "| From |") {
		t.Errorf("the section note has a terrain table:\n%s", md)
	}
	if !strings.Contains(md, "## Hikers' notes\n\n**About** · 2025-01-02") {
		t.Errorf("the section note lacks its note:\n%s", md)
	}
	if _, err := parsePage("GPT07.html", "● GPT07 (Laguna Dial)\n\n#1 at 0.0 km: Trail (V) for 4.2 km\n\n● Overview\n\nText\n"); err == nil {
		t.Error("a terrain line before the first part is read")
	}
}

// The section's note starts with the plain link the photo pass finds the
// section by, then the snapshot's date and the page's revision.
func TestSectionNoteStartsWithTheLink(t *testing.T) {
	md, err := sectionNoteFixture(t).notes()
	if err != nil {
		t.Fatal(err)
	}
	want := "Wikiexplora: [GPT07](https://www.wikiexplora.com/GPT07)\n\nFrom the page as it was on 2026-11-17 (revision 127863).\n\n"
	if !strings.HasPrefix(md, want) {
		t.Errorf("the section note starts\n%q\nwant\n%q", md[:min(len(md), len(want))], want)
	}
	if m := sectionLinkRe.FindStringSubmatch(md); m == nil || m[1] != "07" {
		t.Errorf("sectionLinkRe does not find GPT07 in the section note")
	}
}

// A reading names a route in every way the page does: "RH" and "RP" for the
// regular route's hiking-only and packrafting-only pieces, an option with
// "OH" in front ("OH 2", "OH-02"), with its own section in front ("07-02"),
// or with a dash before a variant ("03-A"). A section in front that is not
// the note's ("05-02" in GPT07) is another section's route: unknown, as is a
// code no section has. An unknown code has no words in the header.
func TestRouteCodesAReadingWrites(t *testing.T) {
	for _, c := range []struct {
		code  string
		codes []string
		want  string
	}{
		{"OH1", []string{"19"}, "01"},
		{"OH 02", []string{"19"}, "02"},
		{"OH-1A", []string{"09"}, "01A"},
		{"OH4a", []string{"19"}, "04A"},
		{"OH 8", []string{"33H"}, "08"},
		{"OH-A", []string{"16"}, "A"},
		{"OH D", []string{"19"}, "D"},
		{"OH", []string{"07"}, "OH"},
		{"05-01", []string{"05"}, "01"},
		{"05-01", []string{"06"}, "0501"},
		{"06-RR", []string{"06"}, "RR"},
		{"06-9B", []string{"06"}, "09B"},
		{"35-J", []string{"35"}, "J"},
		{"03-A", []string{"19"}, "03A"},
		{"21-02A", []string{"21"}, "02A"},
		{"RH", []string{"07"}, "RH"},
		{"Laguna Sucia", []string{"39"}, "LAGUNA SUCIA"},
	} {
		if got := normRoute(c.code, c.codes); got != c.want {
			t.Errorf("normRoute(%q) in GPT%v = %q, want %q", c.code, c.codes, got, c.want)
		}
	}

	f := newPlaceFixture(t)
	f.place(t,
		noteReading{Title: "Hiking piece", Routes: []string{"RH"}},
		noteReading{Title: "Option", Routes: []string{"OH 2", "07-02", "OH-02"}},
		noteReading{Title: "Other section", Routes: []string{"05-02"}},
		noteReading{Title: "Not a route", Routes: []string{"RR", "RP", "Laguna Sucia"}},
	)
	// Since Dave's ruling of 2026-11-18 ("Notes should never be duplicated
	// in the GPT file") each note is on the section once; its header names
	// its routes in words.
	rh := f.sb.routes["RH"]
	if len(rh) != 1 || !strings.HasSuffix(f.sb.net.Highlights[rh[0]].Name, " hiking") {
		t.Fatalf("RH Routes %v, want the one hiking Route", rh)
	}
	for _, head := range []string{
		"**Hiking piece** · 2025/26 · regular hiking route\n",
		"**Option** · 2025/26 · Option 2\n",
		"**Other section** · 2025/26\n",
		"**Not a route** · 2025/26 · regular route\n",
	} {
		if !holds(f.sb.placed, head) {
			t.Errorf("no section note starts %q: %+v", head, f.sb.placed)
		}
	}
	if len(f.sb.placed) != 4 || f.highlightNotes("paragraph") != 0 {
		t.Errorf("the section holds %d notes, route pieces %d: want 4 on the section only", len(f.sb.placed), f.highlightNotes("paragraph"))
	}
	want := []string{
		`note "Other section": unknown route: route "05-02" is not one of GPT07's: left out of its header; the note is on the section`,
		`note "Not a route": unknown route: route "RP", "Laguna Sucia" is not one of GPT07's: left out of its header; the note is on the section`,
	}
	if len(f.st.PlaceErrors) != len(want) {
		t.Fatalf("placement errors %q, want %d", f.st.PlaceErrors, len(want))
	}
	for i, w := range want {
		if !strings.Contains(f.st.PlaceErrors[i].String(), w) {
			t.Errorf("error %d %q, want %q", i, f.st.PlaceErrors[i], w)
		}
	}
	if _, err := routeWords("Laguna Sucia", []string{"07"}, f.secs); err == nil {
		t.Error(`routeWords("Laguna Sucia") has words`)
	}
}

// A note about the section as a whole goes on the section only, whatever
// route or place it names (and since Dave's ruling of 2026-11-18, a note
// that names a route goes on the section too).
func TestSectionScopeNoteStaysOnSection(t *testing.T) {
	f := newPlaceFixture(t)
	f.place(t,
		noteReading{Title: "Route", Scope: "section", Routes: []string{"RR", "02"}},
		noteReading{Title: "Place", Scope: "section", Places: []string{"Puesto Rojo"}},
	)
	if len(f.sb.placed) != 2 || !holds(f.sb.placed, "paragraph Route") || !holds(f.sb.placed, "paragraph Place") {
		t.Errorf("the section holds %+v, want both notes", f.sb.placed)
	}
	if len(f.sb.points) != 0 || f.highlightNotes("paragraph") != 0 || f.st.Notes["section"] != 2 || len(f.st.PlaceErrors) != 0 {
		t.Errorf("point notes %v, counts %v, errors %q: want the section only", f.sb.points, f.st.Notes, f.st.PlaceErrors)
	}
}

// A line the page shows again under its own heading is left out of a note;
// a note with no other line is not placed, and is counted.
func TestLinesShownTwiceAreLeftOut(t *testing.T) {
	f := newPlaceFixture(t)
	u := &notesUnit{Key: "u1", Codes: []string{"07"}, Part: f.part, Sub: f.sub, Date: "2026-11-17",
		Paras: []string{"own line", "copy one", "copy two"}}
	u.Rich = []*richLine{{plain: "own line"}, {plain: "copy one", again: true}, {plain: "copy two", again: true}}
	if err := f.placePages([]*notesPage{{File: "GPT07.html", Code: "07", Units: []*notesUnit{u}}}, unitReading{Key: "u1", Notes: []noteReading{
		{Title: "Mixed", Kind: "report", Paras: []int{1, 2}},
		{Title: "Only copies", Kind: "report", Paras: []int{3}},
	}}); err != nil {
		t.Fatal(err)
	}
	if len(f.sb.placed) != 1 || f.sb.placed[0].md != "**Mixed** · 2025/26\n\nown line" {
		t.Errorf("the section holds %+v, want only note Mixed without its copied line", f.sb.placed)
	}
	if f.st.Notes["repeated on the page (left out)"] != 1 {
		t.Errorf("counts %v, want one note left out", f.st.Notes)
	}
}

// A section note of a kind the section's notes have no part for is an
// error: it would be lost.
func TestSectionNoteOfUnknownKindIsAnError(t *testing.T) {
	sb := sectionNoteFixture(t)
	sb.placed = append(sb.placed, &placedNote{md: "x", kind: "weather"})
	if _, err := sb.notes(); err == nil || !strings.Contains(err.Error(), `GPT07: a section note of kind "weather"`) {
		t.Errorf("err %v, want one naming the kind", err)
	}
}

// walk says why no stretch joins two places: a place off the trail, the two
// at one spot, or more than 40 km of trail between them on one arc or many.
func TestStretchSaysWhyNone(t *testing.T) {
	v := func(lat float64) vnx.Vertex { return vnx.Vertex{Lat: lat, Lon: -71.0} }
	net := &vnx.Network{
		Nodes: map[string]vnx.Vertex{"a": v(-36.0), "b": v(-36.4), "c": v(-36.8)},
		Arcs: map[string]vnx.Arc{
			"ab": {From: "a", To: "b", Pips: []vnx.Vertex{v(-36.1), v(-36.2), v(-36.3)}},
			"bc": {From: "b", To: "c", Pips: []vnx.Vertex{v(-36.5), v(-36.6), v(-36.7)}},
		},
	}
	x := newStretchIndex(net)
	if _, l, why := x.walk(-36.05, -71.0, -36.25, -71.0); why != nil || l < 22000 || l > 22500 {
		t.Fatalf("a 22 km stretch: length %.0f, %+v", l, why)
	}
	for _, c := range []struct {
		name                   string
		aLat, aLon, bLat, bLon float64
		kind, detail           string
	}{
		{"off the trail", -36.05, -71.0, -36.25, -71.03, noStretchOffTrail, "its last place is 2.7 km from the trail"},
		{"one spot", -36.1, -71.0, -36.1002, -71.0, noStretchOneSpot, "are 22 m apart on the trail"},
		{"over 40 km on one arc", -36.0, -71.0, -36.4, -71.0, noStretchTooLong, "44.5 km apart on one arc"},
		{"over 40 km on two arcs", -36.2, -71.0, -36.7, -71.0, noStretchTooLong, "no stretch of at most 40 km"},
	} {
		_, _, why := x.walk(c.aLat, c.aLon, c.bLat, c.bLon)
		if why == nil || why.kind != c.kind || !strings.Contains(why.detail, c.detail) {
			t.Errorf("%s: %+v, want %s with %q", c.name, why, c.kind, c.detail)
		}
	}
}

// pointNotes is every placed note on a point of the fixture's sections that
// holds sub, by section code and point index.
func (f *placeFixture) pointNotes(sub string) []string {
	var out []string
	for code, sb := range f.secs {
		for idx, ns := range sb.points {
			for _, n := range ns {
				if strings.Contains(n.md, sub) {
					out = append(out, code+"/"+strconv.Itoa(idx))
				}
			}
		}
	}
	return out
}

// sectionNotes is the codes of the fixture's sections whose own notes hold
// sub, once per note.
func (f *placeFixture) sectionNotes(sub string) []string {
	var out []string
	for code, sb := range f.secs {
		for _, n := range sb.placed {
			if strings.Contains(n.md, sub) {
				out = append(out, code)
			}
		}
	}
	sort.Strings(out)
	return out
}

// A unit on the pages of two sections is placed by the page that has it
// first: a note about the section goes on that section only, never on each
// (Dave, 2026-11-18: "Notes should never be duplicated in the GPT file").
func TestASectionNoteGoesOnItsOwnSectionOnly(t *testing.T) {
	f := newPlaceFixture(t)
	f.addSection(t, 8, -1.0)
	u := f.unit("u1", []string{"07", "08"}, "both pages say this")
	err := f.placePages([]*notesPage{
		{File: "GPT07.html", Code: "07", Units: []*notesUnit{u}},
		{File: "GPT08.html", Code: "08", Units: []*notesUnit{u}},
	}, unitReading{Key: "u1", Notes: []noteReading{{Title: "Shared", Kind: "report", Paras: []int{1}}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.sectionNotes("both pages say this"); !reflect.DeepEqual(got, []string{"07"}) {
		t.Errorf("the note is on the sections %v, want GPT07 only", got)
	}
	if f.st.Notes["section"] != 1 {
		t.Errorf("counts %v, want one section note", f.st.Notes)
	}
}

// The same paragraph on two pages, in two units, is placed once: the first
// page's copy, with its one new point. The second copy, with nothing else,
// is left out with its new place and counted (Dave, 2026-11-18).
func TestTheSameParagraphOnTwoPagesIsPlacedOnce(t *testing.T) {
	f := newPlaceFixture(t)
	f.addSection(t, 8, -1.0)
	para := "Camp by small bushes at -36.03500, -71.00500"
	coord := "-36.03500, -71.00500"
	a := f.unit("aa", []string{"08"}, para)
	b := f.unit("bb", []string{"07"}, para)
	reading := func(key string) unitReading {
		return unitReading{Key: key, Refs: map[string]string{"1.1": coord}, Notes: []noteReading{
			{Title: "Camp by small bushes", Kind: "report", Paras: []int{1}, New: []newPlace{{At: "1.1", Type: "camp", Name: "Camp by small bushes"}}},
		}}
	}
	points := len(f.secs["07"].net.Points) + len(f.secs["08"].net.Points)
	err := f.placePages([]*notesPage{
		{File: "GPT07.html", Code: "07", Units: []*notesUnit{b}},
		{File: "GPT08.html", Code: "08", Units: []*notesUnit{a}},
	}, reading("aa"), reading("bb"))
	if err != nil {
		t.Fatal(err)
	}
	if got := len(f.secs["07"].net.Points) + len(f.secs["08"].net.Points) - points; got != 1 || f.st.Notes["new point"] != 1 {
		t.Errorf("%d new points (counted %d), want 1", got, f.st.Notes["new point"])
	}
	if got := f.pointNotes("Camp by small bushes at"); len(got) != 1 || !strings.HasPrefix(got[0], "07/") {
		t.Errorf("the note is on the points %v, want one point of GPT07", got)
	}
	if f.st.Notes["repeated on another page (left out)"] != 1 {
		t.Errorf("counts %v, want one note repeated on another page", f.st.Notes)
	}
}

// The same paragraph read twice, in two units, under another title and kind
// (as "Waiting for the ferry" in GPT17H and GPT18) is placed once. A note
// with other paragraphs too keeps those only, under its own header.
func TestAParagraphReadTwiceUnderAnotherTitleIsPlacedOnce(t *testing.T) {
	f := newPlaceFixture(t)
	f.addSection(t, 8, -1.0)
	a := f.unit("aa", []string{"07"}, "Waiting for the ferry at Puerto Yungay took us two whole days.")
	b := f.unit("bb", []string{"08"}, "Waiting for the ferry at Puerto Yungay took us two whole days.", "The ferry from Puerto Yungay runs on Tuesdays and Fridays.")
	err := f.placePages([]*notesPage{
		{File: "GPT07.html", Code: "07", Units: []*notesUnit{a}},
		{File: "GPT08.html", Code: "08", Units: []*notesUnit{b}},
	},
		unitReading{Key: "aa", Notes: []noteReading{{Title: "Waiting for the ferry", Kind: "report", Paras: []int{1}}}},
		unitReading{Key: "bb", Notes: []noteReading{{Title: "Ferry", Kind: "transport", Paras: []int{1, 2}}}},
	)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.sectionNotes("Waiting for the ferry at Puerto Yungay took us two whole days."); !reflect.DeepEqual(got, []string{"07"}) {
		t.Errorf("the shared paragraph is on the sections %v, want GPT07 once", got)
	}
	ns := f.secs["08"].placed
	if len(ns) != 1 || ns[0].md != "**Ferry** · 2025/26\n\nThe ferry from Puerto Yungay runs on Tuesdays and Fridays." {
		t.Errorf("GPT08's notes %+v, want the ferry note with its own paragraph only", ns)
	}
}

// Units are placed page by page, in snapshot order, whatever their keys'
// order: the first page's copy of a paragraph is the one kept.
func TestUnitsArePlacedInPageOrder(t *testing.T) {
	f := newPlaceFixture(t)
	f.addSection(t, 8, -1.0)
	first := f.unit("zz", []string{"07"}, "the same words on both pages, long enough to be a note")
	second := f.unit("aa", []string{"08"}, "the same words on both pages, long enough to be a note")
	err := f.placePages([]*notesPage{
		{File: "GPT07.html", Code: "07", Units: []*notesUnit{first}},
		{File: "GPT08.html", Code: "08", Units: []*notesUnit{second}},
	},
		unitReading{Key: "zz", Notes: []noteReading{{Title: "First", Kind: "report", Paras: []int{1}}}},
		unitReading{Key: "aa", Notes: []noteReading{{Title: "Second", Kind: "report", Paras: []int{1}}}},
	)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.sectionNotes("the same words on both pages, long enough to be a note"); !reflect.DeepEqual(got, []string{"07"}) || !holds(f.secs["07"].placed, "**First**") {
		t.Errorf("the paragraph is on the sections %v, want GPT07's copy (First) only", got)
	}
}

// Each note is placed exactly once: a note placed twice, or never, fails the
// build, naming its unit, its title and every item it went to.
func TestANotePlacedTwiceFailsTheBuild(t *testing.T) {
	once := &placedNote{unit: "u1", title: "Once"}
	put(once, noteDest{"GPT07 section", func(*placedNote) {}})
	if err := checkPlacedOnce([]*placedNote{once}); err != nil {
		t.Errorf("a note placed once: %v", err)
	}
	twice := &placedNote{unit: "u2", title: "Twice"}
	put(twice, noteDest{"GPT07 section", func(*placedNote) {}})
	put(twice, noteDest{"GPT08 section", func(*placedNote) {}})
	never := &placedNote{unit: "u3", title: "Never"}
	err := checkPlacedOnce([]*placedNote{once, twice, never})
	for _, w := range []string{`unit u2 note "Twice" is on 2 items: GPT07 section, GPT08 section`, `unit u3 note "Never" is on 0 items`} {
		if err == nil || !strings.Contains(err.Error(), w) {
			t.Errorf("err %v, want %q", err, w)
		}
	}
}

// The same paragraph copied onto another page under another part (the
// Molina to Radal bus times, the Lago O'Higgins ferry) is placed once: a
// paragraph is keyed by its plain text only, its spaces normalised.
func TestTheSameParagraphUnderAnotherPartIsPlacedOnce(t *testing.T) {
	f := newPlaceFixture(t)
	f.addSection(t, 8, -1.0)
	a := f.unit("aa", []string{"07"}, "The bus from Molina to Radal leaves at 07:30 and 16:00 daily.")
	f.part, f.sub = "Transport to and from Route", "Molina"
	b := f.unit("bb", []string{"08"}, "The bus from Molina to  Radal leaves at 07:30 and 16:00 daily.")
	err := f.placePages([]*notesPage{
		{File: "GPT07.html", Code: "07", Units: []*notesUnit{a}},
		{File: "GPT08.html", Code: "08", Units: []*notesUnit{b}},
	},
		unitReading{Key: "aa", Notes: []noteReading{{Title: "Bus", Kind: "report", Paras: []int{1}}}},
		unitReading{Key: "bb", Notes: []noteReading{{Title: "Bus times", Kind: "transport", Paras: []int{1}}}},
	)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.sectionNotes("leaves at 07:30"); !reflect.DeepEqual(got, []string{"07"}) {
		t.Errorf("the bus paragraph is on the sections %v, want GPT07 once", got)
	}
	if f.st.Notes["repeated on another page (left out)"] != 1 {
		t.Errorf("counts %v, want one note repeated on another page", f.st.Notes)
	}
}

// buildDoc is the fixture's sections as the build writes them: each
// section's own notes and its points' Note records.
func (f *placeFixture) buildDoc(t *testing.T) *vnx.Document {
	t.Helper()
	doc := &vnx.Document{}
	codes := make([]string, 0, len(f.secs))
	for c := range f.secs {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	for _, c := range codes {
		sb := f.secs[c]
		md, err := sb.notes()
		if err != nil {
			t.Fatal(err)
		}
		sb.net.Data = withNote(md, sb.net.Data)
		doc.Networks = append(doc.Networks, sb.net)
	}
	return doc
}

// A short line ("Day 1:", "Water:", "Difficulty 3/5", a signature) is the
// structure of a note, not its words: two notes each keep theirs, and the
// document check does not count it.
func TestShortStructureLinesMayRepeat(t *testing.T) {
	f := newPlaceFixture(t)
	f.addSection(t, 8, -1.0)
	a := f.unit("aa", []string{"07"}, "Day 1:", "We walked from the puesto up the long valley to the green lake.")
	b := f.unit("bb", []string{"08"}, "Day 1:", "Rain all day long, so we stayed in the old refugio by the river.")
	err := f.placePages([]*notesPage{
		{File: "GPT07.html", Code: "07", Units: []*notesUnit{a}},
		{File: "GPT08.html", Code: "08", Units: []*notesUnit{b}},
	},
		unitReading{Key: "aa", Notes: []noteReading{{Title: "A", Kind: "report", Paras: []int{1, 2}}}},
		unitReading{Key: "bb", Notes: []noteReading{{Title: "B", Kind: "report", Paras: []int{1, 2}}}},
	)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.sectionNotes("\n\nDay 1:\n\n"); !reflect.DeepEqual(got, []string{"07", "08"}) {
		t.Errorf("\"Day 1:\" is in the notes of the sections %v, want both", got)
	}
	if slices.Contains(f.st.Placed.Sentences, "Day 1:") {
		t.Errorf("placed sentences %q hold the short line", f.st.Placed.Sentences)
	}
	if _, err := checkTrailNotesOnce(f.buildDoc(t), f.st.Placed); err != nil {
		t.Error(err)
	}
}

// A note left with only short lines once its copied paragraph is left out,
// each of them in placed text, is left out too, with its new places, and
// counted (Dave, 2026-11-18; the #976 /prep review: no new point is made).
func TestANoteLeftWithOnlyStructureIsLeftOut(t *testing.T) {
	f := newPlaceFixture(t)
	f.addSection(t, 8, -1.0)
	long := "Subsidized ferry Serenade II runs twice a week, camp at -36.03500, -71.00500 by the port."
	a := f.unit("aa", []string{"07"}, "Day 1:", long)
	b := f.unit("bb", []string{"08"}, "Day 1:", long)
	refs := map[string]string{"2.1": "-36.03500, -71.00500"}
	err := f.placePages([]*notesPage{
		{File: "GPT07.html", Code: "07", Units: []*notesUnit{a}},
		{File: "GPT08.html", Code: "08", Units: []*notesUnit{b}},
	},
		unitReading{Key: "aa", Notes: []noteReading{{Title: "Ferry", Kind: "report", Paras: []int{1, 2}}}},
		unitReading{Key: "bb", Refs: refs, Notes: []noteReading{{Title: "Ferry again", Kind: "report", Paras: []int{1, 2},
			New: []newPlace{{At: "2.1", Type: "camp", Name: "Camp"}}}}},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.secs["08"].placed) != 0 || len(f.secs["08"].points) != 0 {
		t.Errorf("GPT08's notes %+v, points %v, want none", f.secs["08"].placed, f.secs["08"].points)
	}
	if n := len(f.secs["07"].net.Points) + len(f.secs["08"].net.Points); n != 8 || f.st.Notes["new point"] != 0 {
		t.Errorf("%d points (new %d), want the 8 track-file points only", n, f.st.Notes["new point"])
	}
	if f.st.Notes["repeated on another page (left out)"] != 1 {
		t.Errorf("counts %v, want one note repeated on another page", f.st.Notes)
	}
}

// A unit that no page holds is an error: every unit comes from a page, so
// one with none was lost on the way.
func TestAUnitOnNoPageIsAnError(t *testing.T) {
	f := newPlaceFixture(t)
	u := f.unit("u1", []string{"07"}, "a paragraph")
	cache := map[string]unitReading{"u1": {Key: "u1", Notes: []noteReading{{Title: "A", Kind: "report", Paras: []int{1}}}}}
	err := placeNotes(nil, []*notesUnit{u}, cache, f.x, f.secs, f.lib, f.st)
	if err == nil || !strings.Contains(err.Error(), "trail notes unit u1 is on no page") {
		t.Errorf("err %v, want the unit on no page named", err)
	}
}

// A note with a hazard that goes on its section has no hazard mark there
// (a section is not one place), and the build counts it.
func TestASectionNoteHazardIsCounted(t *testing.T) {
	f := newPlaceFixture(t)
	f.place(t, noteReading{Title: "Dry", Hazard: "The lakes are dry"}, noteReading{Title: "Wet"})
	if len(f.sb.placed) != 2 || f.st.Notes["section, its hazard not marked"] != 1 {
		t.Errorf("section notes %d, counts %v: want 2, one with its hazard not marked", len(f.sb.placed), f.st.Notes)
	}
}

// A far place on a note that names a route is no error, and is counted.
func TestAFarPlaceOnARouteNoteIsCounted(t *testing.T) {
	f := newPlaceFixture(t)
	f.place(t, noteReading{Title: "Far", Kind: "alert", Places: []string{"Volcan Remoto"}, Routes: []string{"02"}})
	if len(f.st.PlaceErrors) != 0 || f.st.Notes["far place, the note names a route"] != 1 {
		t.Errorf("errors %q, counts %v: want no error and one counted", f.st.PlaceErrors, f.st.Notes)
	}
}

// A place on an arc's end node and one just past the arc's other end tie:
// out along the start's arc and back (rejected, it runs over that arc), or
// along it to its other end. The walk takes the second (#1101 /prep: GPT06
// "CONAF registration at Parque Ingles", once a48's end joined a1's middle).
func TestStretchTakesTheTieThatDoesNotDoubleBack(t *testing.T) {
	v := func(lat, lon float64) vnx.Vertex { return vnx.Vertex{Lat: lat, Lon: lon} }
	net := &vnx.Network{
		Nodes: map[string]vnx.Vertex{"a": v(-36.0, -71.0), "j": v(-36.1, -71.0), "k": v(-36.1, -70.98)},
		Arcs: map[string]vnx.Arc{
			"aj": {From: "a", To: "j", Pips: []vnx.Vertex{v(-36.05, -71.0)}},
			"jk": {From: "j", To: "k", Pips: []vnx.Vertex{v(-36.1, -70.99)}},
		},
	}
	x := newStretchIndex(net)
	walk, l, why := x.walk(-36.0, -71.0, -36.1, -70.9997)
	if why != nil {
		t.Fatalf("no stretch: %+v", why)
	}
	var arcs []string
	for _, p := range walk {
		arcs = append(arcs, p.Arc)
	}
	if !reflect.DeepEqual(arcs, []string{"aj", "jk"}) || l < 11100 || l > 11200 {
		t.Errorf("walk %v, %.0f m; want aj then jk, about 11.15 km", arcs, l)
	}
	if walk[0].To == nil || walk[0].To.Node != "j" {
		t.Errorf("the first pass ends at %+v, want node j", walk[0].To)
	}
}
