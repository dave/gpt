package vnxbuild

import (
	"strings"
	"testing"
)

// The #976 /prep review's cases (Dave, 2026-11-18: "Notes should never be
// duplicated in the GPT file"; the dedupe must not lose real content).

// twoPages places unit a from GPT07's page and unit b from GPT08's, one
// note each, b's with its new places.
func (f *placeFixture) twoPages(t *testing.T, a, b *notesUnit, na, nb noteReading, refsA, refsB map[string]string) {
	t.Helper()
	f.addSection(t, 8, -1.0)
	if na.Kind == "" {
		na.Kind = "report"
	}
	if nb.Kind == "" {
		nb.Kind = "report"
	}
	err := f.placePages([]*notesPage{
		{File: "GPT07.html", Code: "07", Units: []*notesUnit{a}},
		{File: "GPT08.html", Code: "08", Units: []*notesUnit{b}},
	},
		unitReading{Key: a.Key, Refs: refsA, Notes: []noteReading{na}},
		unitReading{Key: b.Key, Refs: refsB, Notes: []noteReading{nb}},
	)
	if err != nil {
		t.Fatal(err)
	}
}

// newPoints is how many points the fixture's sections have beyond their
// four track-file waypoints each.
func (f *placeFixture) newPoints() int {
	n := 0
	for _, sb := range f.secs {
		n += len(sb.net.Points) - 4
	}
	return n
}

// Two paragraphs whose scraped text is the same, because the page hides
// each email behind one placeholder, are two paragraphs: their markdown
// differs (GPT77, the Termas de Porcelana email).
func TestTwoEmailsBehindOnePlaceholderAreNotACopy(t *testing.T) {
	f := newPlaceFixture(t)
	plain := "For a room write to [email protected] a week before you reach the hot springs."
	at := strings.Index(plain, "[email protected]")
	line := func(email string) *richLine {
		return &richLine{plain: plain, subs: []richSub{{at, at + len("[email protected]"), email}}}
	}
	u := f.unit("u1", []string{"07"}, plain, plain)
	u.Rich = []*richLine{line("refugio@example.com"), line("marlysporcelana@example.com")}
	err := f.placePages([]*notesPage{{File: "GPT07.html", Code: "07", Units: []*notesUnit{u}}}, unitReading{Key: "u1", Notes: []noteReading{
		{Title: "Refugio", Kind: "resupply", Paras: []int{1}},
		{Title: "Termas", Kind: "resupply", Paras: []int{2}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !holds(f.sb.placed, "refugio@example.com") || !holds(f.sb.placed, "marlysporcelana@example.com") {
		t.Errorf("the section holds %q, want both emails", sectionMDs(f.sb.placed))
	}
}

// sectionMDs is the notes' markdown.
func sectionMDs(ns []*placedNote) []string {
	var out []string
	for _, n := range ns {
		out = append(out, n.md)
	}
	return out
}

// A note of short lines only, on two pages, is placed once, with one new
// camp ("Camp on Option 3B", 31 characters, on GPT05 and GPT06).
func TestAShortNoteOnTwoPagesIsPlacedOnce(t *testing.T) {
	f := newPlaceFixture(t)
	para := "Camped at -36.03500, -71.00500."
	refs := map[string]string{"1.1": "-36.03500, -71.00500"}
	n := noteReading{Title: "Camp on Option 3B", Paras: []int{1}, New: []newPlace{{At: "1.1", Type: "camp", Name: "Camp"}}}
	f.twoPages(t, f.unit("aa", []string{"07"}, para), f.unit("bb", []string{"08"}, para), n, n, refs, refs)
	if got := f.newPoints(); got != 1 {
		t.Errorf("%d new points, want 1", got)
	}
	if got := f.pointNotes("Camped at"); len(got) != 1 {
		t.Errorf("the note is on the points %v, want one", got)
	}
	if f.st.Notes["repeated on another page (left out)"] != 1 {
		t.Errorf("counts %v, want one note repeated on another page", f.st.Notes)
	}
}

// A note of short lines only that is no copy is placed, with its own
// coordinate, even when another note has one of its lines.
func TestAShortNoteWithItsOwnCoordinateIsPlaced(t *testing.T) {
	f := newPlaceFixture(t)
	a := f.unit("aa", []string{"07"}, "Day 5", "Camped at -36.03500, -71.00500.")
	b := f.unit("bb", []string{"08"}, "Day 5", "Camped at -36.04500, -71.00500.")
	na := noteReading{Title: "Day 5", Paras: []int{1, 2}, New: []newPlace{{At: "2.1", Type: "camp", Name: "Camp"}}}
	f.twoPages(t, a, b, na, na, map[string]string{"2.1": "-36.03500, -71.00500"}, map[string]string{"2.1": "-36.04500, -71.00500"})
	if got := f.newPoints(); got != 2 {
		t.Errorf("%d new points, want 2", got)
	}
	if got := f.pointNotes("Camped at [-36.04500"); len(got) != 1 {
		t.Errorf("the second note is on the points %v, want one", got)
	}
}

// A copy with a short prefix ("Overview: ", "Day 5 ") is a copy: it is left
// out (Ian Hikes' "Remote sections 5 and 6" on GPT05 and GPT06).
func TestACopyWithAShortPrefixIsLeftOut(t *testing.T) {
	f := newPlaceFixture(t)
	long := "Remote sections five and six take a week, and there is no resupply between them at all."
	f.twoPages(t, f.unit("aa", []string{"07"}, long), f.unit("bb", []string{"08"}, "Overview: "+long),
		noteReading{Title: "Remote", Paras: []int{1}}, noteReading{Title: "Remote sections", Paras: []int{1}}, nil, nil)
	if got := f.sectionNotes("there is no resupply between them"); len(got) != 1 || got[0] != "07" {
		t.Errorf("the paragraph is on the sections %v, want GPT07 once", got)
	}
}

// A note whose copied paragraph is left out keeps its short lines when one
// of them is in no placed text: they hold its one coordinate ("Camp by
// Bahía Pescado settler", -48.82551).
func TestANoteKeepsItsOwnShortLines(t *testing.T) {
	f := newPlaceFixture(t)
	long := "The settler at the bay sells bread and cheese, and lets hikers camp in his field."
	a := f.unit("aa", []string{"07"}, long)
	b := f.unit("bb", []string{"08"}, long, "Camp: -36.03500, -71.00500")
	f.twoPages(t, a, b, noteReading{Title: "Settler", Paras: []int{1}},
		noteReading{Title: "Camp by the settler", Paras: []int{1, 2}, New: []newPlace{{At: "2.1", Type: "camp", Name: "Camp"}}},
		nil, map[string]string{"2.1": "-36.03500, -71.00500"})
	if got := f.newPoints(); got != 1 {
		t.Errorf("%d new points, want the camp", got)
	}
	got := f.pointNotes("Camp: ")
	if len(got) != 1 || f.sectionNotes("sells bread") == nil || len(f.sectionNotes("sells bread")) != 1 {
		t.Errorf("the camp note is on the points %v, the settler paragraph on the sections %v: want each once", got, f.sectionNotes("sells bread"))
	}
}

// Sentences for the trimming tests: each is content (60 characters or
// more).
const (
	trapaCamp  = "In Trapa Trapa we stayed at the campsite of Don Pedro next to the river bridge."
	trapaShop  = "There is a small shop in the village with bread, eggs and some vegetables."
	trapaHosts = "Very nice family who runs the campsite and lets you charge your phone for free."
	trapaElse  = "Apart from that there is little else in the village, so bring what you need."
)

// The same author adapted one text onto two pages (Trapa Trapa on GPT09
// and GPT10): the later copy keeps only its own sentences, in order, and
// loses those the first page placed (Dave, 2026-11-18: notes are never
// duplicated, and the build loses nothing).
func TestARewrittenCopyKeepsOnlyItsNewSentences(t *testing.T) {
	f := newPlaceFixture(t)
	f.twoPages(t, f.unit("aa", []string{"07"}, trapaCamp+" "+trapaShop),
		f.unit("bb", []string{"08"}, trapaHosts+" "+trapaCamp+" "+trapaElse+" "+trapaShop),
		noteReading{Title: "Trapa Trapa", Paras: []int{1}}, noteReading{Title: "Trapa Trapa camp", Paras: []int{1}}, nil, nil)
	ns := f.secs["08"].placed
	want := "**Trapa Trapa camp** · 2025/26\n\n" + trapaHosts + " " + trapaElse
	if len(ns) != 1 || ns[0].md != want {
		t.Errorf("GPT08's notes %q, want %q", sectionMDs(ns), want)
	}
	if f.st.Notes["paragraph trimmed of placed sentences"] != 1 {
		t.Errorf("counts %v, want one paragraph trimmed", f.st.Notes)
	}
}

// What is left once the placed sentences go is kept when a sentence of it
// is in no placed text: a unique short fact survives.
func TestAResidueWithAUniqueShortSentenceIsKept(t *testing.T) {
	f := newPlaceFixture(t)
	f.twoPages(t, f.unit("aa", []string{"07"}, trapaCamp+" "+trapaShop),
		f.unit("bb", []string{"08"}, trapaCamp+" They were open Saturday. "+trapaShop),
		noteReading{Title: "Trapa Trapa", Paras: []int{1}}, noteReading{Title: "Shop hours", Paras: []int{1}}, nil, nil)
	ns := f.secs["08"].placed
	if len(ns) != 1 || ns[0].md != "**Shop hours** · 2025/26\n\nThey were open Saturday." {
		t.Errorf("GPT08's notes %q, want the unique fact only", sectionMDs(ns))
	}
	if f.st.Notes["residue kept (its own short sentences)"] != 1 {
		t.Errorf("counts %v, want one residue kept", f.st.Notes)
	}
}

// What is left once the placed sentences go is dropped when each of its
// sentences is in placed text already; a note with nothing else goes too.
func TestAResidueAlreadyPlacedIsDropped(t *testing.T) {
	f := newPlaceFixture(t)
	f.twoPages(t, f.unit("aa", []string{"07"}, "They were open Saturday.", trapaCamp+" "+trapaShop),
		f.unit("bb", []string{"08"}, trapaCamp+" They were open Saturday. "+trapaShop),
		noteReading{Title: "Trapa Trapa", Paras: []int{1, 2}}, noteReading{Title: "Shop hours", Paras: []int{1}}, nil, nil)
	if ns := f.secs["08"].placed; len(ns) != 0 {
		t.Errorf("GPT08's notes %q, want none", sectionMDs(ns))
	}
	if f.st.Notes["residue dropped (placed already)"] != 1 || f.st.Notes["repeated on another page (left out)"] != 1 {
		t.Errorf("counts %v, want one residue dropped and the note left out", f.st.Notes)
	}
}

// A note that tells one story in two paragraphs (GPT08's "New gate and
// landowner") keeps each sentence once: a paragraph it keeps counts as
// placed for its later paragraphs.
func TestASentenceRepeatedInOneNoteIsPlacedOnce(t *testing.T) {
	f := newPlaceFixture(t)
	u := f.unit("u1", []string{"07"}, trapaCamp+" "+trapaShop, trapaHosts+" "+trapaCamp)
	err := f.placePages([]*notesPage{{File: "GPT07.html", Code: "07", Units: []*notesUnit{u}}},
		unitReading{Key: "u1", Notes: []noteReading{{Title: "Gate", Kind: "report", Paras: []int{1, 2}}}})
	if err != nil {
		t.Fatal(err)
	}
	want := "**Gate** · 2025/26\n\n" + trapaCamp + " " + trapaShop + "\n\n" + trapaHosts
	if ns := f.sb.placed; len(ns) != 1 || ns[0].md != want {
		t.Errorf("the section's notes %q, want %q", sectionMDs(ns), want)
	}
}

// A sentence is never cut inside emphasis: a cut there would leave a "**"
// with no partner when one half is trimmed (GPT24H "Los Alerces park
// fees").
func TestASentenceIsNotCutInsideBold(t *testing.T) {
	var got []string
	for _, s := range mdSentences("**Day one went well. Day two** was wet. Then sun.") {
		got = append(got, s.md)
	}
	if want := []string{"**Day one went well. Day two** was wet.", "Then sun."}; strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("mdSentences %q, want %q", got, want)
	}
}

// An abbreviation's full stop ends no sentence: "RR+OH (var. 02, 02B)" is
// one trip header, not two.
func TestAnAbbreviationEndsNoSentence(t *testing.T) {
	text := "2025-JAN-05 to 2025-JAN-07 / 2 days / Hiking / SOBO / RR+OH (var. 02, 02B) / Ivan. Then rain."
	if got := sentences(text); len(got) != 2 {
		t.Errorf("sentences %q, want the header and then the rain", got)
	}
	if got := mdSentences(text); len(got) != 2 {
		t.Errorf("mdSentences %v, want two", got)
	}
}

// A sentence with a location link ("The bridge [3.0/1100] …") is found by
// the document check: the key placed and the note written are normalised to
// the same text (#976: 300 such sentences were "in the notes 0 times").
func TestALocationLinkedSentenceIsFoundByTheCheck(t *testing.T) {
	f := newPlaceFixture(t)
	// "[24.7 km]" is no place, so it stays escaped text; the place after it
	// becomes a link (GPT02 "El Melocotón to Coya").
	para := "It was hot on the climb to the pass [24.7 km], and the bridge [3.0/1100] no longer exists, so we had to ford the river. Then camp."
	u := f.unit("u1", []string{"07"}, para)
	err := f.placePages([]*notesPage{{File: "GPT07.html", Code: "07", Units: []*notesUnit{u}}},
		unitReading{Key: "u1", Notes: []noteReading{{Title: "Bridge", Kind: "report", Paras: []int{1}}}})
	if err != nil {
		t.Fatal(err)
	}
	if !holds(f.sb.placed, "(geo:") {
		t.Fatalf("the note %q has no location link", sectionMDs(f.sb.placed))
	}
	if _, err := checkTrailNotesOnce(f.buildDoc(t), f.st.Placed); err != nil {
		t.Error(err)
	}
}

// normText reads a markdown escape before a link: an escaped bracket is
// text, never the start of a link, so "\\[24.7 km\\] … [x](geo:…)" keeps
// its words in order.
func TestNormTextReadsEscapedBracketsAsText(t *testing.T) {
	for md, want := range map[string]string{
		`the pass \[24.7 km\], then [El Melocotón](geo:-33.69,-70.33).`: "the pass [24.7 km], then El Melocotón.",
		`the bridge [\[3.7/1045\]](geo:-33.6,-70.3) is gone`:            "the bridge [3.7/1045] is gone",
		`here \[[-33.68791, -70.34507](geo:-33.68791,-70.34507)\].`:     "here [-33.68791, -70.34507].",
		`**Mail** [Marly](mailto:marly@example.com) or *x* - y`:         "Mail Marly marly@example.com or x - y",
	} {
		if got := normText(md); got != want {
			t.Errorf("normText(%q) = %q, want %q", md, got, want)
		}
	}
}
