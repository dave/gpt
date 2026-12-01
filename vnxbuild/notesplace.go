package vnxbuild

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/dave/vnx/go/pkg/vnx"
)

// placeNotes puts each note of Claude's readings where it is about, the
// first of these that fits:
//
//   - two or more track-file places far apart in one section: a highlight
//     over the trail between the first and the last (a stretch);
//   - one track-file place: that point's notes;
//   - a coordinate a hiker gave for a camp, water, shop, lodging or
//     viewpoint the track files lack: a new point there, with a Hiker
//     report record (#1092);
//   - another coordinate: the point within 300 m of it, else a new point;
//   - a note about the section as a whole (scope "section"): the section's
//     notes, whatever places or routes it names;
//   - a trip report (kind "report"): the section's notes; a place it only
//     names never places it;
//   - a resupply town a note about shops, lodging or getting there names:
//     the town's notes;
//   - places it names: a stretch or a point, as for track-file places;
//   - anything else, a note that names routes too: the section's notes,
//     under its part of the page, once. Its header names its routes in
//     words; no route piece carries a note.
//
// Each note goes on exactly ONE item (Dave, 2026-11-18: "Notes should never
// be duplicated in the GPT file"): every placement goes through put, and
// checkPlacedOnce fails the build otherwise. Units are placed page by page,
// in snapshot order; the section of the page that places a unit first is
// its home, the section its notes go on. A copy of placed text, from
// another page or unit, is left out of a later note, and a note that is a
// copy is left out with its new places (noteMarkdown, notesdedupe.go). Short
// lines ("Day 1:", a signature) are never left out on their own.
//
// What it cannot do as the reading says is a placement error, naming the
// note, the cause and where the note went (placeError): a stretch that
// fails (it goes on the section), an unknown route, a place far from every
// point when the note names no route (a report never reads its places, so
// never has one; a note that names a route goes on the section, counted
// "far place, the note names a route"), a note about an item that names
// none. A note's warning is a Hazard
// on the point, stretch or town it went to; a section is not one place, so
// it has none. Every place a paragraph names is a location link.

// samePlaceM is how near two places are to count as one.
const samePlaceM = 300

// placeToPointM is how far a place a note names may be from the point it
// is pinned to.
const placeToPointM = 5000

// at is a point a note is about.
type at struct {
	sb  *sectionBuild
	idx int
	lat float64
	lon float64
}

// addPoint adds a point to pts unless one is within samePlaceM of it.
func addPoint(pts []at, p at) []at {
	for _, q := range pts {
		if q.sb == p.sb && q.idx == p.idx || haversine(q.lat, q.lon, p.lat, p.lon) < samePlaceM {
			return pts
		}
	}
	return append(pts, p)
}

// noteTown is the resupply town a note about shops, lodging or getting
// there names, if any.
func noteTown(n noteReading, lib *library) *libraryTown {
	for _, place := range townPlaces(n) {
		if t, ok := lib.towns[normName(place)]; ok {
			return t
		}
	}
	return nil
}

// namedPoints is the nearest point to each place a note names that the
// name index knows, in the note's order. A known place with no point within
// placeToPointM is in far instead; a name the index does not know is no
// place (the reader writes any name it reads).
func namedPoints(n noteReading, u *notesUnit, names *nameIndex, home *sectionBuild, secs map[string]*sectionBuild) (pts []at, far []string) {
	for _, place := range n.Places {
		lat, lon, ok := names.find(normName(place), home)
		if !ok {
			continue
		}
		sb, idx, d := nearestPoint(lat, lon, u.Codes, secs)
		if d > placeToPointM {
			far = append(far, fmt.Sprintf("%q is %.1f km from a point", place, d/1000))
			continue
		}
		p := sb.net.Points[idx].At
		pts = addPoint(pts, at{sb, idx, p.Lat, p.Lon})
	}
	return pts, far
}

// routeLookup is a reading's route code as the sections of codes key their
// routes (normRoute), and whether any of them has that route.
func routeLookup(r string, codes []string, secs map[string]*sectionBuild) (string, bool) {
	code := normRoute(r, codes)
	for _, c := range codes {
		if len(secs[c].routes[code]) > 0 {
			return code, true
		}
	}
	return code, false
}

type placedNote struct {
	md     string
	kind   string
	date   string // as the note's header shows it: "2025-12-19", "2024/25", "wiki 2026-11-17"
	key    string // the date it sorts by, yyyy-mm-dd (noteDate)
	order  int
	hazard string
	unit   string   // the unit's key, for the once-only check
	title  string   // the note's title, for the once-only check
	items  []string // every item put placed it on (want exactly one)
}

// noteDest is an item a note can go on: what it is, for the once-only
// check, and how the note is added to it.
type noteDest struct {
	what string
	add  func(*placedNote)
}

// put places a note on an item. Every placement goes through it, so each
// note's placements are counted (checkPlacedOnce).
func put(pn *placedNote, d noteDest) {
	d.add(pn)
	pn.items = append(pn.items, d.what)
}

// checkPlacedOnce is an error naming every note that went on a number of
// items other than one (Dave, 2026-11-18: "Notes should never be duplicated
// in the GPT file").
func checkPlacedOnce(ns []*placedNote) error {
	var bad []string
	for _, pn := range ns {
		if len(pn.items) == 1 {
			continue
		}
		b := fmt.Sprintf("unit %s note %q is on %d items", pn.unit, pn.title, len(pn.items))
		if len(pn.items) > 0 {
			b += ": " + strings.Join(pn.items, ", ")
		}
		bad = append(bad, b)
	}
	if len(bad) > 0 {
		return fmt.Errorf("%d trail notes are not on exactly one item: %s", len(bad), strings.Join(bad, "; "))
	}
	return nil
}

// pointDest is a section point.
func pointDest(sb *sectionBuild, idx int) noteDest {
	return noteDest{fmt.Sprintf("GPT%s point %d %q", sb.section.Key.Code(), idx, sb.net.Points[idx].Name), func(pn *placedNote) {
		sb.points[idx] = append(sb.points[idx], pn)
	}}
}

// sectionDest is a section's own notes.
func sectionDest(sb *sectionBuild) noteDest {
	return noteDest{fmt.Sprintf("GPT%s section", sb.section.Key.Code()), func(pn *placedNote) {
		sb.placed = append(sb.placed, pn)
	}}
}

// townDest is a resupply town's notes.
func townDest(t *libraryTown) noteDest {
	return noteDest{fmt.Sprintf("town %q", t.w.Name), func(pn *placedNote) {
		t.placed = append(t.placed, pn)
	}}
}

// stretchDest is a new hiker-report stretch over walk, holding the note.
func stretchDest(sb *sectionBuild, walk []vnx.Pass) noteDest {
	return noteDest{fmt.Sprintf("GPT%s stretch %d", sb.section.Key.Code(), len(sb.net.Highlights)), func(pn *placedNote) {
		sb.net.Highlights = append(sb.net.Highlights, stretchHighlight(walk, pn))
	}}
}

// unitOrder is every unit once, page by page in snapshot order and each
// page's units in page order, with the section of the page that has it
// first: its home, where a note about the section goes. A unit on no page
// is an error.
func unitOrder(pages []*notesPage, units []*notesUnit, secs map[string]*sectionBuild) ([]*notesUnit, []*sectionBuild, error) {
	var order []*notesUnit
	var homes []*sectionBuild
	seen := map[string]bool{}
	for _, p := range pages {
		for _, u := range p.Units {
			if seen[u.Key] {
				continue
			}
			seen[u.Key] = true
			order = append(order, u)
			homes = append(homes, secs[p.Code])
		}
	}
	for _, u := range units {
		if !seen[u.Key] {
			return nil, nil, fmt.Errorf("trail notes unit %s is on no page", u.Key)
		}
	}
	return order, homes, nil
}

func placeNotes(pages []*notesPage, units []*notesUnit, cache map[string]unitReading, x *placeIndex,
	secs map[string]*sectionBuild, lib *library, st *Stats) error {
	for _, p := range pages {
		sb, ok := secs[p.Code]
		if !ok {
			return fmt.Errorf("trail notes page %s: no section %s in the track files", p.File, p.Code)
		}
		sb.page = append(sb.page, p)
	}
	names := newNameIndex(secs, lib)
	stretches := map[string]*stretchIndex{}
	order := 0
	dd := newDedupe()
	var all []*placedNote
	ordered, homes, err := unitOrder(pages, units, secs)
	if err != nil {
		return err
	}
	for ui, u := range ordered {
		r, ok := cache[u.Key]
		if !ok {
			return fmt.Errorf("trail notes unit %s has no reading", u.Key)
		}
		refs, per, err := unitRefs(x, u)
		if err != nil {
			return err
		}
		if err := checkReading(r, u, refs); err != nil {
			return fmt.Errorf("trail notes unit %s: its reading no longer fits: %w", u.Key, err)
		}
		home := homes[ui]
		for _, n := range r.Notes {
			if n.Kind == "skip" {
				continue
			}
			order++
			kind := n.Kind
			if kind == "lodging" {
				kind = "resupply"
			}
			date, key, err := noteDate(u, n)
			if err != nil {
				return fmt.Errorf("trail notes unit %s (%s / %s) note %q: %w", u.Key, u.Part, u.Sub, n.Title, err)
			}
			n.Date = date
			words, unknown := routeHeader(n.Routes, u.Codes, secs)
			nt, err := noteMarkdown(u, n, words, per, names, home, dd)
			if err != nil {
				return fmt.Errorf("trail notes unit %s: %w", u.Key, err)
			}
			st.Notes["location links inside a wiki link (not linked)"] += nt.unlinked
			st.Notes["paragraph trimmed of placed sentences"] += nt.trimmed
			st.Notes["residue kept (its own short sentences)"] += nt.residueKept
			st.Notes["residue dropped (placed already)"] += nt.residueDropped
			if nt.md == "" {
				if nt.repeated > 0 {
					// It is a copy of placed text, from an earlier page or
					// unit (notesdedupe.go): it is left out with its new
					// places.
					st.Notes["repeated on another page (left out)"]++
				} else {
					// Every paragraph is one the page shows again under
					// its own heading (GPT06's Overview): that copy is
					// placed.
					st.Notes["repeated on the page (left out)"]++
				}
				continue
			}
			pn := &placedNote{md: nt.md, kind: kind, date: date, key: key, order: order, unit: u.Key, title: n.Title}
			all = append(all, pn)
			if n.Hazard != "" {
				pn.hazard = hazardText(n)
			}

			// The track-file points it is about, one per place.
			var pts []at
			var coords []textRef
			for _, id := range n.At {
				ref, ok := refs[id]
				if !ok {
					return fmt.Errorf("trail notes unit %s: ref %q is not one of the unit's", u.Key, id)
				}
				if ref.Point == nil {
					coords = append(coords, ref)
					continue
				}
				dup := false
				for _, p := range pts {
					if haversine(p.lat, p.lon, ref.Lat, ref.Lon) < samePlaceM {
						dup = true
					}
				}
				if !dup {
					pts = append(pts, at{secs[ref.Point.Code], ref.Point.Index, ref.Lat, ref.Lon})
				}
			}
			// The new places it locates.
			for _, np := range n.New {
				ref, ok := refs[np.At]
				if !ok {
					return fmt.Errorf("trail notes unit %s: new place ref %q is not one of the unit's", u.Key, np.At)
				}
				sb := nearestSection(ref.Lat, ref.Lon, u.Codes, secs)
				idx := len(sb.net.Points)
				sb.net.Points = append(sb.net.Points, vnx.Point{
					Name: newPlaceName(np),
					At:   vnx.Position{Lon: ref.Lon, Lat: ref.Lat},
					Data: newPlaceRecords(np.Type),
				})
				st.Notes["new point"]++
				if len(pts) == 0 {
					pts = append(pts, at{sb, idx, ref.Lat, ref.Lon})
				}
			}
			if len(pts) == 0 && len(coords) > 0 {
				c := coords[0]
				sb, idx, d := nearestPoint(c.Lat, c.Lon, u.Codes, secs)
				if d > samePlaceM {
					idx = len(sb.net.Points)
					sb.net.Points = append(sb.net.Points, vnx.Point{
						Name: n.Title,
						At:   vnx.Position{Lon: c.Lon, Lat: c.Lat},
						Data: []vnx.Record{rec(gptHikerReportType, nil)},
					})
					st.Notes["new point"]++
				}
				pts = append(pts, at{sb, idx, c.Lat, c.Lon})
			}

			var errs []placeError
			fail := func(kind, format string, a ...any) {
				errs = append(errs, placeError{Codes: strings.Join(u.Codes, "/"), Unit: u.Key, Title: n.Title,
					Kind: kind, Detail: fmt.Sprintf(format, a...)})
			}
			// onSection puts the note on a section's own notes. A section
			// is not one place, so a hazard marks nothing there: the
			// warning stays in the note's text (Dave, 2026-11-18).
			onSection := func(sb *sectionBuild) string {
				put(pn, sectionDest(sb))
				st.Notes["section"]++
				if pn.hazard != "" {
					st.Notes["section, its hazard not marked"]++
				}
				return "on the section"
			}
			// onPoints puts the note on a stretch from the first point to
			// the last, or on its one point. A stretch that fails (two
			// sections, no walk) is an error, and the note goes on the
			// section its places are in. It says where the note went.
			onPoints := func(pts []at) string {
				if len(pts) == 1 {
					put(pn, pointDest(pts[0].sb, pts[0].idx))
					st.Notes["point"]++
					return "on its point"
				}
				first, last := pts[0], pts[len(pts)-1]
				if first.sb != last.sb {
					fail("places in two sections", "its places are in GPT%s and GPT%s, so no stretch joins them: on the section",
						first.sb.section.Key.Code(), last.sb.section.Key.Code())
					return onSection(first.sb)
				}
				code := first.sb.section.Key.Code()
				sx := stretches[code]
				if sx == nil {
					sx = newStretchIndex(&first.sb.net)
					stretches[code] = sx
				}
				walk, _, why := sx.walk(first.lat, first.lon, last.lat, last.lon)
				if why != nil {
					fail(why.kind, "GPT%s: %s: on the section", code, why.detail)
					return onSection(first.sb)
				}
				put(pn, stretchDest(first.sb, walk))
				st.Highlights["hiker report"]++
				st.Notes["stretch"]++
				return "on a stretch"
			}
			// place puts the note on the one item its reading says (Dave,
			// 2026-11-18: "Notes should never be duplicated in the GPT
			// file"), and says where it went. Its home is the section of
			// the page that places its unit.
			place := func() string {
				if len(pts) > 0 {
					return onPoints(pts)
				}
				if n.Scope == "section" {
					return onSection(home)
				}
				// A trip report is about the trail: a place it only names
				// never places it.
				if n.Kind == "report" {
					return onSection(home)
				}
				// Only a note about shops, lodging or getting there goes to
				// a town it names.
				if t := noteTown(n, lib); t != nil {
					put(pn, townDest(t))
					st.Notes["town"]++
					return "on its town"
				}
				// The places it names: each at its nearest point.
				named, far := namedPoints(n, u, names, home, secs)
				if len(named) > 0 {
					return onPoints(named)
				}
				// A note that names routes goes on its section once: its
				// header names the routes in words. A far place does not
				// stop it.
				if len(far) > 0 && len(words) > 0 {
					// The routes in its header say where it is: no error.
					st.Notes["far place, the note names a route"]++
				}
				switch {
				case len(far) > 0 && len(words) == 0:
					fail("far place", "%s: no point within %d km: on the section", strings.Join(far, "; "), placeToPointM/1000)
				case n.Scope == "item" && len(n.Places) == 0 && len(n.Routes) == 0:
					fail("scope item, nothing to place", "its reading is about an item, and names no ref, place, route or new place: on the section")
				}
				return onSection(home)
			}
			to := place()
			if len(unknown) > 0 {
				fail("unknown route", "route %s is not one of GPT%s's: left out of its header; the note is %s",
					strings.Join(unknown, ", "), strings.Join(u.Codes, "/"), to)
			}
			st.PlaceErrors = append(st.PlaceErrors, errs...)
			for _, p := range nt.sources {
				st.Placed.Sentences = append(st.Placed.Sentences, p.content...)
			}
			if nt.shortKey != "" {
				st.Placed.ShortNotes = append(st.Placed.ShortNotes, nt.shortChunks)
			}
			st.Placed.Headers = append(st.Placed.Headers, nt.header)
		}
	}
	if err := checkPlacedOnce(all); err != nil {
		return err
	}

	// Each note on a point or a town is a Note record of its own, newest
	// first, after the item's records (the Timeline shows each). The item's
	// own notes stay its first Note (withNote, ownNotes).
	for _, sb := range secs {
		for idx, ns := range sb.points {
			addNoteRecords(&sb.net.Points[idx].Data, ns)
		}
	}
	for _, t := range lib.towns {
		addNoteRecords(&t.w.Data, t.placed)
	}
	return nil
}

// noteSeasonRe reads a season sub-part: "Season 2024/25", or with the
// second year in full, "Season 2025/2026" (GPT33H).
var noteSeasonRe = regexp.MustCompile(`^Season ([0-9]{4})/([0-9]{2}|[0-9]{4})$`)

// subSeason is the season a sub-part heading names, as "2025/26"; "" when
// the heading is not a season. A full second year must follow the first.
func subSeason(sub string) (string, error) {
	m := noteSeasonRe.FindStringSubmatch(sub)
	if m == nil {
		return "", nil
	}
	if len(m[2]) == 4 {
		y, _ := strconv.Atoi(m[1])
		if m[2] != strconv.Itoa(y+1) {
			return "", fmt.Errorf("sub-part %q: %s does not follow %s", sub, m[2], m[1])
		}
		m[2] = m[2][2:]
	}
	return m[1] + "/" + m[2], nil
}

// pageDate is the date a reading gives a note whose text has no date and
// sits under no season: the reader says so, and the note is dated by the
// snapshot ("wiki 2026-11-17"). An empty date stays an error in a log part,
// so a date the reader missed is never covered up (#907, GPT20's preamble).
const pageDate = "page"

// nonLogParts are the parts of a page that are not a dated log: what they
// say is as of the page. A note there with no date of its own is dated by
// the snapshot ("wiki 2026-11-17"): the page gives no other date.
var nonLogParts = map[string]bool{
	"Overview": true,
	"Permits, Entry Fees and Right-of-Way Issues": true,
	"Resupply and Accommodation":                  true,
	"Transport to and from Route":                 true,
}

// noteDate is the date a note's header shows and the day it sorts by. Its
// own date first; with none, its season sub-part's season ("2024/25"); in a
// part that is not a log, or when the reading says "page", the snapshot's
// ("wiki 2026-11-17"). No other date is made up: a note with none, "page"
// under a season, or a date this cannot read, is an error.
func noteDate(u *notesUnit, n noteReading) (date, key string, err error) {
	season, err := subSeason(u.Sub)
	if err != nil {
		return "", "", err
	}
	date = n.Date
	switch {
	case date == pageDate:
		if season != "" {
			return "", "", fmt.Errorf("date %q under season %s: the season dates it", pageDate, season)
		}
		if u.Date == "" {
			return "", "", fmt.Errorf("date %q, and the unit has no snapshot date", pageDate)
		}
		date = "wiki " + u.Date
	case date != "":
	case season != "":
		date = season
	case nonLogParts[u.Part]:
		if u.Date == "" {
			return "", "", fmt.Errorf("no date, and the unit has no snapshot date")
		}
		date = "wiki " + u.Date
	default:
		return "", "", fmt.Errorf("no date: not under a season, and %q is a log part", u.Part)
	}
	key, err = dateKey(strings.TrimPrefix(date, "wiki "))
	if err != nil {
		return "", "", err
	}
	return date, key, nil
}

var (
	seasonDateRe = regexp.MustCompile(`^([0-9]{4})/([0-9]{2})$`)
	yearDateRe   = regexp.MustCompile(`^[0-9]{4}$`)
	monthDateRe  = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}$`)
)

// dateKey is the day a date sorts as, yyyy-mm-dd: a day as itself; a month,
// a year and a season ("2025/26", July to June) as their last day, so a
// season sorts after every day in its first year.
func dateKey(d string) (string, error) {
	var t time.Time
	var err error
	switch {
	case seasonDateRe.MatchString(d):
		m := seasonDateRe.FindStringSubmatch(d)
		y, _ := strconv.Atoi(m[1])
		if fmt.Sprintf("%02d", (y+1)%100) != m[2] {
			return "", fmt.Errorf("season %q is not two years in a row", d)
		}
		return fmt.Sprintf("%04d-06-30", y+1), nil
	case yearDateRe.MatchString(d):
		return d + "-12-31", nil
	case monthDateRe.MatchString(d):
		if t, err = time.Parse("2006-01", d); err != nil {
			return "", fmt.Errorf("date %q: %w", d, err)
		}
		return t.AddDate(0, 1, -1).Format("2006-01-02"), nil
	}
	if t, err = time.Parse("2006-01-02", d); err != nil {
		return "", fmt.Errorf("date %q is not a day, month, year or season", d)
	}
	return t.Format("2006-01-02"), nil
}

// stretchHighlight is a hiker-report stretch: records only (#161). Its note
// as a Note (the note's title is the bold head of its markdown), its hazard,
// then its Hiker report record (#1092: no Tag). It has no Route: a stretch
// is not a route. The report comes last: it and the Note are both secondary
// marks, so with no primary mark the map draws the first in record order
// (db.MapMarks), and a stretch drew its Note before #1092.
func stretchHighlight(walk []vnx.Pass, pn *placedNote) vnx.Highlight {
	data := []vnx.Record{rec(typeNote, map[string]any{"text": pn.md})}
	if pn.hazard != "" {
		data = append(data, rec(typeHazard, map[string]any{"description": pn.hazard}))
	}
	data = append(data, rec(gptHikerReportType, nil))
	return vnx.Highlight{Walk: walk, Data: data}
}

// addNoteRecords adds notes to an item's records as Note records, newest
// first, each followed by its hazard. A highlight has no notes of its own
// (#161); a point's or town's own notes become its first Note.
func addNoteRecords(data *[]vnx.Record, ns []*placedNote) {
	for _, n := range sortNotes(ns) {
		*data = append(*data, rec(typeNote, map[string]any{"text": n.md}))
		if n.hazard != "" {
			*data = append(*data, rec(typeHazard, map[string]any{"description": n.hazard}))
		}
	}
}

// newPlaceName is a new place's name, or none when the name only says its
// type ("Camp", "Water"): its card row says that already, so the name would
// repeat it (the build's card-row check).
func newPlaceName(np newPlace) string {
	if strings.EqualFold(strings.TrimSpace(np.Name), np.Type) {
		return ""
	}
	return np.Name
}

// newPlaceRecords is a new place's records by its type, with the Hiker
// report record that says a hiker reported it (#1092: no Tag), after the
// type's record. A point that holds only the report (the note placer's
// coordinate point) keeps it first, before its notes: before #1092 its tag
// drew message-circle whatever notes it held, and the report, first of its
// secondary marks, still draws it.
func newPlaceRecords(typ string) []vnx.Record {
	report := rec(gptHikerReportType, nil)
	switch typ {
	case "viewpoint":
		return []vnx.Record{rec(gptViewpointType, nil), report}
	case "camp":
		return []vnx.Record{rec(typeCamp, nil), report}
	case "water":
		return []vnx.Record{rec(typeWater, nil), report}
	case "shop":
		return []vnx.Record{rec(typeShop, nil), report}
	case "lodging":
		return []vnx.Record{rec(typeHotel, nil), report}
	}
	panic("new place type " + typ + " is not one checkReading allows")
}

// hazardText is a note's warning, with when and by whom: a hiker's report is
// one moment, and the reader should see how old it is.
func hazardText(n noteReading) string {
	t := strings.TrimSpace(n.Hazard)
	if !strings.HasSuffix(t, ".") && !strings.HasSuffix(t, "!") {
		t += "."
	}
	var src []string
	if n.Who != "" {
		src = append(src, n.Who)
	}
	if n.Date != "" {
		src = append(src, n.Date)
	}
	if len(src) > 0 {
		t += " (" + strings.Join(src, ", ") + ")"
	}
	return t
}

// sortNotes is notes newest first (by noteDate's day), then in page order.
func sortNotes(ns []*placedNote) []*placedNote {
	out := append([]*placedNote(nil), ns...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].key != out[j].key {
			return out[i].key > out[j].key
		}
		return out[i].order < out[j].order
	})
	return out
}

var dirWords = map[string]string{"S": "southbound", "N": "northbound"}

// noteText is a note as noteMarkdown writes it.
type noteText struct {
	md          string    // the note, or "" when it is left out
	header      string    // its header line, normalised
	sources     []paraSrc // each paragraph in md, as dedupe sees it
	shortKey    string    // for a note of short paragraphs only: their whole text
	shortChunks []string  // and its chunks, normalised
	unlinked    int       // places inside a wiki link, which stay that link
	repeated    int       // paragraphs left out as copies of placed text
	// Paragraphs whose placed content sentences were left out (trim): with
	// content left, with only a short residue of their own, and with a
	// residue in placed text already (left out).
	trimmed, residueKept, residueDropped int
}

// sourceOf is a paragraph's markdown as dedupe sees it.
func sourceOf(md string) paraSrc {
	var src paraSrc
	src.norm, src.content = paraSource(md)
	for _, c := range strings.Split(md, "\n\n") {
		if c := normText(c); c != "" {
			src.chunks = append(src.chunks, c)
		}
	}
	return src
}

// paraSrc is one paragraph as dedupe sees it (paraSource).
type paraSrc struct {
	norm    string
	content []string // its content sentences: none for a short paragraph
	chunks  []string // its blank-line chunks, normalised
}

// noteMarkdown is a note as markdown: a header line with its title, date,
// authors, direction and routes (in words, routeHeader), then its paragraphs
// (the page's markdown) with every place a location link.
//
// A paragraph the page shows again under its own heading is left out. So
// is a copy of placed text (notesdedupe.go), from an earlier page or unit:
// a long paragraph that d.isCopy finds. A short paragraph is never left out
// on its own. The note is "" (left out) when no paragraph is left; when only
// short paragraphs are left after a copy is left out and each is in placed
// text already; and when it is all short paragraphs from the start and the
// same short note is placed (two pages' "Camped at -35.64057, -70.78693.").
// A note left with short paragraphs of its own keeps them: they may hold
// its one coordinate ("Camp by Bahía Pescado settler").
func noteMarkdown(u *notesUnit, n noteReading, routes []string, per [][]textRef, names *nameIndex, home *sectionBuild, d *dedupe) (noteText, error) {
	var head []string
	if n.Title != "" {
		head = append(head, "**"+escapeMD(n.Title)+"**")
	}
	if n.Date != "" {
		head = append(head, n.Date)
	}
	if n.Who != "" {
		head = append(head, escapeMD(n.Who))
	}
	if d := dirWords[n.Dir]; d != "" {
		head = append(head, d)
	}
	if len(routes) > 0 {
		head = append(head, strings.Join(routes, ", "))
	}
	var nt noteText
	var parts []string
	if len(head) > 0 {
		parts = append(parts, strings.Join(head, " · "))
		nt.header = normText(parts[0])
	}

	// Which paragraphs it keeps, by their markdown with no location links.
	type kept struct {
		i    int
		src  paraSrc
		trim map[string]bool // its placed content sentences, left out (trim)
	}
	var shown []kept
	allShort := true
	for _, i := range n.Paras {
		if u.Rich[i-1].again {
			continue
		}
		md, _, err := u.Rich[i-1].markdown(nil)
		if err != nil {
			return noteText{}, fmt.Errorf("paragraph %d: %w", i, err)
		}
		src := sourceOf(md)
		if len(src.content) > 0 {
			allShort = false
		}
		shown = append(shown, kept{i: i, src: src})
	}
	if len(shown) == 0 {
		return nt, nil
	}
	var keep []kept
	if allShort {
		var chunks []string
		for _, k := range shown {
			chunks = append(chunks, k.src.chunks...)
		}
		key := strings.Join(chunks, "\n")
		if d.shortNotes[key] {
			nt.repeated = len(shown)
			return nt, nil
		}
		nt.shortKey, nt.shortChunks = key, chunks
		keep = shown
		d.shortNotes[key] = true
		for _, k := range keep {
			d.add(k.src)
		}
	} else {
		long := 0
		own := false // a short paragraph kept is in no placed text
		for _, k := range shown {
			if len(k.src.content) > 0 {
				if d.isWholeCopy(k.src.norm, k.src.content) {
					nt.repeated++
					continue
				}
				md, _, err := u.Rich[k.i-1].markdown(nil)
				if err != nil {
					return noteText{}, fmt.Errorf("paragraph %d: %w", k.i, err)
				}
				placed := d.placedSentences(md)
				if rest, removed := trim(md, placed); removed > 0 {
					k.trim, k.src = placed, sourceOf(rest)
					switch {
					case len(k.src.content) > 0:
						nt.trimmed++
					case d.residuePlaced(k.src.norm):
						if k.src.norm != "" {
							nt.residueDropped++
						}
						nt.repeated++
						continue
					default:
						nt.residueKept++
					}
				}
			}
			if len(k.src.content) > 0 {
				long++
			} else if !d.hasText(k.src.norm) {
				own = true
			}
			keep = append(keep, k)
			d.add(k.src)
		}
		if long == 0 {
			// Only short paragraphs are left: the note is a copy, unless
			// one of them is in no placed text (own, read before each was
			// recorded).
			if !own {
				return nt, nil
			}
		}
	}

	linked := map[string]bool{}
	for _, k := range keep {
		i := k.i
		para := u.Paras[i-1]
		refs := append([]textRef(nil), per[i-1]...)
		for _, place := range n.Places {
			key := normName(place)
			if linked[key] {
				continue
			}
			lat, lon, ok := names.find(key, home)
			if !ok {
				continue
			}
			s, e, ok := findPlace(para, place)
			if !ok {
				continue
			}
			overlap := false
			for _, r := range refs {
				if s < r.End && e > r.Start {
					overlap = true
				}
			}
			if overlap {
				continue
			}
			refs = append(refs, textRef{Start: s, End: e, Lat: lat, Lon: lon})
			linked[key] = true
		}
		sort.Slice(refs, func(a, b int) bool { return refs[a].Start < refs[b].Start })
		md, un, err := u.Rich[i-1].markdown(refs)
		if err != nil {
			return noteText{}, fmt.Errorf("paragraph %d: %w", i, err)
		}
		if k.trim != nil {
			md, _ = trim(md, k.trim)
		}
		nt.unlinked += un
		nt.sources = append(nt.sources, k.src)
		parts = append(parts, md)
	}
	nt.md = strings.Join(parts, "\n\n")
	return nt, nil
}

// findPlace is the byte span of the first whole-word place name in para,
// in any case. The span is in para itself: a lower-cased copy can differ in
// length ("İ"), so its offsets are not para's.
func findPlace(para, place string) (start, end int, ok bool) {
	if strings.TrimSpace(place) == "" {
		return 0, 0, false
	}
	re := regexp.MustCompile(`(?i)(?:^|[^\pL\pN])(` + regexp.QuoteMeta(place) + `)(?:$|[^\pL\pN])`)
	m := re.FindStringSubmatchIndex(para)
	if m == nil {
		return 0, 0, false
	}
	return m[2], m[3], true
}

var (
	// oneDigitOptionRe is an option code written without its leading
	// zero: "3", "2A". A reading writes these as often as "03", "02A".
	oneDigitOptionRe = regexp.MustCompile(`^[0-9][A-Z]*$`)
	// optionalHikingRe is an option or variant written with the optional
	// hiking segment code in front: "OH1", "OH 02", "OH-1A", "OH D".
	optionalHikingRe = regexp.MustCompile(`^OH[ -]?([0-9]{1,2}[A-Z]?|[A-Z])$`)
	// sectionDashRe is a code written with a section in front: "05-01"
	// (GPT05's Option 1), "06-RR", "35-J"; or an option with a dash
	// before its variant: "03-A".
	sectionDashRe = regexp.MustCompile(`^([0-9]{2}[A-Z]?)-([0-9A-Z]+)$`)
)

// normRoute is a reading's route code as the section's routes are keyed:
// upper case; "OH" in front dropped ("OH 8" is "08"); a section of codes in
// front dropped ("05-01" in GPT05 is "01"), and a dash after any other
// number dropped ("03-A" is "03A", "05-01" in GPT06 is "0501", which no
// section has); an option with one digit padded to two ("2A" is "02A"). Any
// other code is left as it is, so an unknown one stays unknown.
func normRoute(r string, codes []string) string {
	code := strings.ToUpper(strings.TrimSpace(r))
	if m := optionalHikingRe.FindStringSubmatch(code); m != nil {
		code = m[1]
	}
	if m := sectionDashRe.FindStringSubmatch(code); m != nil {
		if slices.Contains(codes, m[1]) {
			code = m[2]
		} else {
			code = m[1] + m[2]
		}
	}
	if oneDigitOptionRe.MatchString(code) {
		code = "0" + code
	}
	return code
}

// routeWords is a route code in words: "RR" the regular route, "RH" and "RP"
// its hiking-only and packrafting-only pieces (modeOf), "01A" or
// "1A" Option 1A, "A" Variant A. A code that is not one of the routes of the
// sections of codes is an error: it has no words.
func routeWords(r string, codes []string, secs map[string]*sectionBuild) (string, error) {
	code, ok := routeLookup(r, codes, secs)
	if !ok {
		return "", fmt.Errorf("route %q is not one of GPT%s's", r, strings.Join(codes, "/"))
	}
	switch {
	case code == "RR":
		return "regular route", nil
	case code == "RH":
		return "regular hiking route", nil
	case code == "RP":
		return "regular packrafting route", nil
	case code[0] >= '0' && code[0] <= '9':
		return "Option " + strings.TrimLeft(code, "0"), nil
	}
	return "Variant " + code, nil
}

// routeHeader is the words for a note's header of each route it names, once
// each, and the codes (quoted) that are none of its sections' routes.
func routeHeader(routes, codes []string, secs map[string]*sectionBuild) (words, unknown []string) {
	seen := map[string]bool{}
	for _, r := range routes {
		w, err := routeWords(r, codes, secs)
		if err != nil {
			unknown = append(unknown, fmt.Sprintf("%q", r))
			continue
		}
		if !seen[w] {
			seen[w] = true
			words = append(words, w)
		}
	}
	return words, unknown
}

// escapeMD escapes the characters that would start markdown in a title or a
// name.
func escapeMD(s string) string {
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`, `_`, `\_`, `[`, `\[`, `]`, `\]`).Replace(s)
}

// nameIndex finds a place a note names: a resupply town, a place name, or a
// section waypoint's local name.
type nameIndex struct {
	byKey map[string][][2]float64
}

func newNameIndex(secs map[string]*sectionBuild, lib *library) *nameIndex {
	x := &nameIndex{byKey: map[string][][2]float64{}}
	for _, n := range lib.names {
		x.byKey[n.key] = append(x.byKey[n.key], [2]float64{n.lat, n.lon})
	}
	for _, sb := range secs {
		for _, w := range sb.section.Waypoints {
			if m := pointNameRe.FindStringSubmatch(w.Name); m != nil && strings.TrimSpace(m[5]) != "" {
				k := normName(m[5])
				x.byKey[k] = append(x.byKey[k], [2]float64{w.Lat, w.Lon})
			}
		}
	}
	return x
}

// find is the place of that name nearest the section, if one is within
// 40 km of one of its points.
func (x *nameIndex) find(key string, sb *sectionBuild) (float64, float64, bool) {
	best, bestD := [2]float64{}, math.Inf(1)
	for _, c := range x.byKey[key] {
		for _, w := range sb.section.Waypoints {
			if d := haversine(c[0], c[1], w.Lat, w.Lon); d < bestD {
				best, bestD = c, d
			}
		}
	}
	return best[0], best[1], bestD < 40000
}

// nearestSection is the section of codes with a point nearest the place.
func nearestSection(lat, lon float64, codes []string, secs map[string]*sectionBuild) *sectionBuild {
	sb, _, _ := nearestPoint(lat, lon, codes, secs)
	return sb
}

// nearestPoint is the point of the sections of codes nearest the place.
func nearestPoint(lat, lon float64, codes []string, secs map[string]*sectionBuild) (*sectionBuild, int, float64) {
	var best *sectionBuild
	bestI, bestD := -1, math.Inf(1)
	for _, c := range codes {
		sb := secs[c]
		for i, p := range sb.net.Points {
			if d := haversine(lat, lon, p.At.Lat, p.At.Lon); d < bestD {
				best, bestI, bestD = sb, i, d
			}
		}
	}
	return best, bestI, bestD
}

// partHeadings are the section notes' parts, by note kind, in order.
var partHeadings = []struct{ kind, heading string }{
	{"alert", "Alerts and track updates"},
	{"info", "About this section"},
	{"permit", "Permits, fees and right of way"},
	{"resupply", "Resupply and lodging"},
	{"transport", "Getting there"},
	{"report", "Hikers' notes"},
}

// notes is the section's own notes: the plain link to its Wikiexplora page
// first (the photo pass finds the section by it, sectionLinkRe; the build
// puts the map key before it, mapKeyNote), then the
// snapshot's date and the page's revision, then every note about the
// section as a whole, newest first under its part. A section has one page;
// a note of a kind with no part is an error: it would be lost.
func (sb *sectionBuild) notes() (string, error) {
	code := sb.section.Key.Code()
	if len(sb.page) != 1 {
		return "", fmt.Errorf("GPT%s has %d wiki pages, want 1", code, len(sb.page))
	}
	printed := map[string]bool{}
	for _, ph := range partHeadings {
		printed[ph.kind] = true
	}
	for _, n := range sb.placed {
		if !printed[n.kind] {
			return "", fmt.Errorf("GPT%s: a section note of kind %q, which the section's notes have no part for", code, n.kind)
		}
	}
	p := sb.page[0]
	parts := []string{
		fmt.Sprintf("Wikiexplora: [GPT%s](%s/GPT%s)", code, wikiBase, code),
		fmt.Sprintf("From the page as it was on %s (revision %d).", p.Date, p.Revision),
	}
	for _, ph := range partHeadings {
		var ns []*placedNote
		for _, n := range sb.placed {
			if n.kind == ph.kind {
				ns = append(ns, n)
			}
		}
		if len(ns) == 0 {
			continue
		}
		parts = append(parts, "## "+ph.heading)
		for _, n := range sortNotes(ns) {
			parts = append(parts, n.md)
		}
	}
	return strings.Join(parts, "\n\n"), nil
}

func townPlaces(n noteReading) []string {
	if n.Kind != "resupply" && n.Kind != "lodging" && n.Kind != "transport" {
		return nil
	}
	return n.Places
}
