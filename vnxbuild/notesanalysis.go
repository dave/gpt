package vnxbuild

import (
	"fmt"
	"strings"

	"github.com/dave/gpt/routedata"
)

// An AI model reads each trail notes unit once (analysis.go): it groups the
// unit's paragraphs into notes, dates them, names their authors, and says
// which places each note is about. The readings are cached, one file per
// unit key, so a rebuild reads nothing again. Only a unit whose text changed
// (a new snapshot) has no reading.

// unitReading is Claude's reading of one unit.
//
// A ref id is a position in findRefs' output, which depends on the regexes
// and the track files as well as the unit's text (the key). Refs holds the
// text of every ref the reading names, as it was when the reading was made,
// so a changed findRefs that shifts an id is refused, not misapplied.
type unitReading struct {
	Key   string            `json:"key"`
	Notes []noteReading     `json:"notes"`
	Refs  map[string]string `json:"refs,omitempty"` // ref id: its text
}

// noteReading is one note: some of the unit's paragraphs, which go together.
type noteReading struct {
	Paras  []int      `json:"p"`                // 1-based paragraph numbers, in order
	Kind   string     `json:"kind"`             // see noteKinds
	Title  string     `json:"title,omitempty"`  // a few words
	Date   string     `json:"date,omitempty"`   // "2025-12-19", "2025-12", "2025", a season "2025/26", or "page" (none; see pageDate)
	Who    string     `json:"who,omitempty"`    // the authors, as they sign
	Dir    string     `json:"dir,omitempty"`    // "S" southbound, "N" northbound
	Routes []string   `json:"routes,omitempty"` // "RR", "01", "01A", "A": the section's routes it is about
	Topics []string   `json:"topics,omitempty"` // see noteTopics
	At     []string   `json:"at,omitempty"`     // ref ids ("3.1") of the places it is about
	Places []string   `json:"places,omitempty"` // other places it names, as written
	Hazard string     `json:"hazard,omitempty"` // a warning for a hazard mark, a short sentence
	New    []newPlace `json:"new,omitempty"`    // places a hiker located that the track files lack
	// Scope is "section" for a note about the whole section (it goes in
	// the section's own note whatever it names), "item" for one about a
	// place or route; older readings have none (#907).
	Scope string `json:"scope,omitempty"`
}

type newPlace struct {
	At   string `json:"at"`   // the ref id of the hiker's coordinate
	Type string `json:"type"` // camp, water, shop, lodging, viewpoint
	Name string `json:"name"` // a short name
}

var noteKinds = map[string]bool{
	"report":    true, // a hiker's trip report, or part of one
	"alert":     true, // the author's or a hiker's current warning or track update
	"resupply":  true, // shops, food and lodging
	"lodging":   true, // lodging alone (the readers use it; the notes file it with resupply)
	"transport": true, // buses, boats, taxis to and from the route
	"permit":    true, // permits, fees, right of way
	"info":      true, // any other section information
	"skip":      true, // nothing for a reader: a stray heading, a signature line alone, "see web page"
}

var noteTopics = map[string]bool{
	"water": true, "camp": true, "resupply": true, "lodging": true, "food": true, "transport": true,
	"boat": true, "ford": true, "packrafting": true, "trail": true, "navigation": true, "snow": true,
	"weather": true, "hazard": true, "permit": true, "people": true, "dogs": true, "wildlife": true,
	"scenery": true, "gear": true, "fees": true,
}

var newPlaceTypes = map[string]bool{"camp": true, "water": true, "shop": true, "lodging": true, "viewpoint": true}

// unitRefs is every place a unit's paragraphs name, by ref id: "3.1" is the
// first place in paragraph 3.
func unitRefs(x *placeIndex, u *notesUnit) (map[string]textRef, [][]textRef, error) {
	ids := map[string]textRef{}
	per := make([][]textRef, len(u.Paras))
	for i, p := range u.Paras {
		var err error
		if per[i], err = x.findRefs(p, u.Codes); err != nil {
			return nil, nil, fmt.Errorf("trail notes unit %s paragraph %d: %w", u.Key, i+1, err)
		}
		for j := range per[i] {
			per[i][j].Text = p[per[i][j].Start:per[i][j].End]
			ids[fmt.Sprintf("%d.%d", i+1, j+1)] = per[i][j]
		}
	}
	return ids, per, nil
}

// usedRefs is every ref id a reading names.
func usedRefs(r unitReading) []string {
	var ids []string
	for _, n := range r.Notes {
		ids = append(ids, n.At...)
		for _, np := range n.New {
			ids = append(ids, np.At)
		}
	}
	return ids
}

// withRefTexts is a new reading with the text of each ref
// it names, from the refs it was read against.
func withRefTexts(r unitReading, refs map[string]textRef) unitReading {
	r.Refs = map[string]string{}
	for _, id := range usedRefs(r) {
		if ref, ok := refs[id]; ok {
			r.Refs[id] = ref.Text
		}
	}
	if len(r.Refs) == 0 {
		r.Refs = nil
	}
	return r
}

// checkReading refuses a reading that does not fit its unit: every paragraph
// in exactly one note, known kinds and topics, and refs that exist with the
// text the reading was made against.
func checkReading(r unitReading, u *notesUnit, refs map[string]textRef) error {
	if r.Key != u.Key {
		return fmt.Errorf("reading for unit %s", r.Key)
	}
	for _, id := range usedRefs(r) {
		ref, ok := refs[id]
		if !ok {
			return fmt.Errorf("ref %q is not one of the unit's", id)
		}
		want, ok := r.Refs[id]
		if !ok {
			return fmt.Errorf("ref %q has no text in the reading", id)
		}
		if ref.Text != want {
			return fmt.Errorf("ref %q is %q, but the reading was made against %q", id, ref.Text, want)
		}
	}
	seen := make([]bool, len(u.Paras))
	for i, n := range r.Notes {
		if !noteKinds[n.Kind] {
			return fmt.Errorf("note %d: kind %q", i+1, n.Kind)
		}
		if len(n.Paras) == 0 {
			return fmt.Errorf("note %d: no paragraphs", i+1)
		}
		for _, p := range n.Paras {
			if p < 1 || p > len(u.Paras) {
				return fmt.Errorf("note %d: paragraph %d of %d", i+1, p, len(u.Paras))
			}
			if seen[p-1] {
				return fmt.Errorf("note %d: paragraph %d is in two notes", i+1, p)
			}
			seen[p-1] = true
		}
		for _, t := range n.Topics {
			if !noteTopics[t] {
				return fmt.Errorf("note %d: topic %q", i+1, t)
			}
		}
		if n.Dir != "" && n.Dir != "S" && n.Dir != "N" {
			return fmt.Errorf("note %d: dir %q", i+1, n.Dir)
		}
		if n.Scope != "" && n.Scope != "section" && n.Scope != "item" {
			return fmt.Errorf("note %d: scope %q", i+1, n.Scope)
		}
		for _, a := range n.At {
			if _, ok := refs[a]; !ok {
				return fmt.Errorf("note %d: ref %q is not one of the unit's", i+1, a)
			}
		}
		for _, np := range n.New {
			r, ok := refs[np.At]
			if !ok || r.Point != nil {
				return fmt.Errorf("note %d: new place at %q is not a coordinate ref", i+1, np.At)
			}
			if !newPlaceTypes[np.Type] || np.Name == "" {
				return fmt.Errorf("note %d: new place %+v", i+1, np)
			}
		}
	}
	for i, s := range seen {
		if !s {
			return fmt.Errorf("paragraph %d is in no note", i+1)
		}
	}
	return nil
}

// recheckReadings checks every unit's cached reading against the unit as
// this build finds its refs, and returns each refusal.
func recheckReadings(units []*notesUnit, cache map[string]unitReading, x *placeIndex) ([]string, error) {
	var bad []string
	for _, u := range units {
		r, ok := cache[u.Key]
		if !ok {
			bad = append(bad, fmt.Sprintf("unit %s (%s): no reading", u.Key, strings.Join(u.Pages, "; ")))
			continue
		}
		refs, _, err := unitRefs(x, u)
		if err != nil {
			return nil, err
		}
		if err := checkReading(r, u, refs); err != nil {
			bad = append(bad, fmt.Sprintf("unit %s (%s): %v", u.Key, strings.Join(u.Pages, "; "), err))
		}
	}
	return bad, nil
}

// sectionPlaces indexes every section waypoint a note can name.
func sectionPlaces(data *routedata.Data) *placeIndex {
	x := newPlaceIndex()
	for _, key := range data.Keys {
		s := data.Sections[key]
		for i, w := range s.Waypoints {
			x.add(&refPoint{Code: key.Code(), Index: i, Raw: w.Name, Lat: w.Lat, Lon: w.Lon})
		}
	}
	return x
}
