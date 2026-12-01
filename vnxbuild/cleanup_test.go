package vnxbuild

import (
	"strings"
	"testing"

	"github.com/dave/gpt/kml"
	"github.com/dave/gpt/routedata"
	"github.com/dave/vnx/go/pkg/vnx"
)

// Every item that had GPT codes in its name keeps none of them: no record
// carries them, and its notes
// hold only real text, or none.
func TestCodesDropped(t *testing.T) {
	var c cleanupCounts
	km, err := sectionPoint(routedata.Waypoint{Name: "Camp $ {06-A} [0.1/647]"}, &c)
	if err != nil {
		t.Fatal(err)
	}
	if ownNotes(km) != "Camp: costs money" {
		t.Errorf("km waypoint notes %q, want the mark in words only", ownNotes(km))
	}
	hash, err := sectionPoint(routedata.Waypoint{Name: "Pass {10} [#1/2251]"}, &c)
	if err != nil {
		t.Fatal(err)
	}
	if c.CodeOnlyNotes != 0 {
		t.Errorf("%d code-only notes on the section points, want none", c.CodeOnlyNotes)
	}
	if ownNotes(hash) != "" {
		t.Errorf("#n waypoint notes %q, want none", ownNotes(hash))
	}

	pm := func(name string) *kml.Placemark {
		return &kml.Placemark{Name: name, Point: &kml.Point{Coordinates: "-70.5,-34.5,900"}}
	}
	root := kml.Root{Document: kml.Document{Folders: []*kml.Folder{{Name: "Points", Folders: []*kml.Folder{
		{Name: "Resupply Locations", Placemarks: []*kml.Placemark{pm("Cameron {60P, 61, 62}")}},
		{Name: "Important Information", Placemarks: []*kml.Placemark{pm("GPT02: Emergency Exit {02}")}},
	}}}}}
	sb := &sectionBuild{}
	st := &Stats{Library: map[string]int{}, LibraryRecs: map[string]int{}}
	lib, err := libraryWaypoints(root, map[string]*sectionBuild{"02": sb}, NewHeights(&fakeHeights{}), st)
	if err != nil {
		t.Fatal(err)
	}
	if len(lib.waypoints) != 1 || len(sb.net.Points) != 1 {
		t.Fatalf("%d library waypoints and %d section points, want 1 and 1", len(lib.waypoints), len(sb.net.Points))
	}
	town := *lib.waypoints[0]
	if town.Name != "Cameron" {
		t.Errorf("resupply town name %q", town.Name)
	}
	if len(town.Data) != 1 || town.Data[0].Type != typeSettlement {
		t.Errorf("resupply town records %v, want the Settlement only", town.Data)
	}
	info := sb.net.Points[0]
	if info.Name != "Emergency Exit" {
		t.Errorf("important information name %q", info.Name)
	}
	// The town's and the point's codes are dropped, in any form.
	if ownNotes(town) != "" {
		t.Errorf("resupply town notes %q, want none", ownNotes(town))
	}
	// The point's only Note is its Important Information record, which
	// names its route (importantRecords).
	if got := ownNotes(info); got != "GPT02 regular route" {
		t.Errorf("important information notes %q, want its record's only", got)
	}
	if st.Cleanup.CodeOnlyNotes != 0 {
		t.Errorf("%d code-only notes in the library, want none", st.Cleanup.CodeOnlyNotes)
	}
}

// ownNotes is w's Note texts, joined by "|".
func ownNotes(w vnx.Point) string {
	return strings.Join(noteRecordTexts(w.Data), "|")
}

// codeOnlyNotes finds notes that hold only codes, in every form the sample
// wrote, and ownNotes counts them; countHighlights counts the highlights. The
// counts the build prints.
func TestCountCleanup(t *testing.T) {
	var c cleanupCounts
	for _, n := range []string{"Resupply for GPT60P, GPT61", "GPT06, km 48.3", "GPT10, #1", "GPT02: Emergency Exit {02}",
		"GPT02: Emergency Exit", "Resupply for GPT60P\n\n## Hikers' notes\n\nShop open"} {
		if recs := c.ownNotes(n, nil); len(recs) != 1 {
			t.Errorf("%q gave %d records, want its Note", n, len(recs))
		}
	}
	for _, n := range []string{"Real text", ""} {
		c.ownNotes(n, nil)
	}
	if c.CodeOnlyNotes != 6 {
		t.Errorf("%d code-only notes, want 6", c.CodeOnlyNotes)
	}
	doc := &vnx.Document{Networks: []vnx.Network{{Highlights: []vnx.Highlight{{}, {}, {}, {}}}}}
	if got := countHighlights(doc); got != 4 {
		t.Errorf("%d highlights, want 4", got)
	}
}

// A section point named only by bare tags has no name, with marks or without:
// "Camp ?" and "Water $" would repeat their card rows ("Camp", "Water"), as
// "Camp" would (the build's card-row check). A tag with a place name keeps it.
func TestBarePointWithMarksHasNoName(t *testing.T) {
	for raw, want := range map[string]string{
		"Camp ? {01-01} [18.9/983]":            "",
		"Water $, Camp ? {01-02A} [3.8/2106]":  "",
		"Camp {37H-01A} [3.0/120]":             "",
		"Hot spring {01} [1/100]":              "",
		"Camp $ {06-A} [0.1/647] (Los Ríos)":   "Camp (Los Ríos)",
		"Lodging $$$ {03-A} [6.3/746] (Hotel)": "Lodging (Hotel)",
	} {
		w, err := sectionPoint(routedata.Waypoint{Name: raw}, &cleanupCounts{})
		if err != nil {
			t.Fatal(err)
		}
		if w.Name != want {
			t.Errorf("%q: name %q, want %q", raw, w.Name, want)
		}
	}
}
