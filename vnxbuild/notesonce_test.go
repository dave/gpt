package vnxbuild

import (
	"strings"
	"testing"

	"github.com/dave/vnx/go/pkg/vnx"
)

// notesDoc is a document of one network, GPT07, whose own notes are
// sectionNotes, with a point per text in pointNotes holding it as a Note.
func notesDoc(sectionNotes string, pointNotes ...string) *vnx.Document {
	net := vnx.Network{Name: "GPT07", Data: withNote(sectionNotes, nil)}
	for i, text := range pointNotes {
		net.Points = append(net.Points, vnx.Point{Name: "P" + string(rune('1'+i)), Data: withNote(text, nil)})
	}
	return &vnx.Document{Networks: []vnx.Network{net}}
}

const (
	ferry    = "The ferry from Puerto Yungay runs on Tuesdays and Fridays in the summer."
	ferryHdr = "**Ferry** · 2025/26"
)

// A trail note's content sentence on two items fails the build, naming it
// and both items (Dave, 2026-11-18: "Notes should never be duplicated in the
// GPT file"). A near copy with a prefix shares the sentence, so it fails
// too (#976 /prep: "Overview: ").
func TestATrailNoteOnTwoItemsFailsTheBuild(t *testing.T) {
	doc := notesDoc("Wikiexplora: GPT07\n\n## Hikers' notes\n\n"+ferryHdr+"\n\nOverview: Notes. "+ferry,
		ferryHdr+"\n\n"+ferry)
	_, err := checkTrailNotesOnce(doc, placedText{Sentences: []string{ferry}})
	for _, w := range []string{`sentence "` + ferry + `" is in the notes 2 times`, `network "GPT07"`, `network "GPT07" point "P1"`} {
		if err == nil || !strings.Contains(err.Error(), w) {
			t.Errorf("err %v, want %q", err, w)
		}
	}
}

// Two copies in one item fail too: copies are counted, not items (audit
// N4).
func TestACopyInOneItemFailsTheBuild(t *testing.T) {
	doc := notesDoc("Wikiexplora: GPT07\n\n## Hikers' notes\n\n" + ferryHdr + "\n\n" + ferry + "\n\n**Again** · 2025\n\n" + ferry)
	_, err := checkTrailNotesOnce(doc, placedText{Sentences: []string{ferry}})
	if err == nil || !strings.Contains(err.Error(), "is in the notes 2 times") {
		t.Errorf("err %v, want the copy in one item found", err)
	}
}

// A placed sentence the document lacks fails the build too: it was lost.
func TestATrailNoteMissingFromTheFileFailsTheBuild(t *testing.T) {
	doc := notesDoc("Wikiexplora: GPT07", ferryHdr+"\n\n"+ferry)
	gone := "The bus from Cochrane to Tortel no longer runs on Sundays or holidays."
	_, err := checkTrailNotesOnce(doc, placedText{Sentences: []string{ferry, gone}})
	if err == nil || !strings.Contains(err.Error(), `"`+gone+`" is in the notes 0 times`) {
		t.Errorf("err %v, want the lost sentence named", err)
	}
}

// A Note record whose text is not a string fails the check: it is not
// skipped (audit N3).
func TestANoteWhoseTextIsNotAStringFailsTheCheck(t *testing.T) {
	doc := notesDoc("Wikiexplora: GPT07")
	doc.Networks[0].Points = []vnx.Point{{Name: "P1", Data: []vnx.Record{rec(typeNote, map[string]any{"text": 7})}}}
	_, err := checkTrailNotesOnce(doc, placedText{})
	if err == nil || !strings.Contains(err.Error(), `network "GPT07" point "P1" has a Note whose text is int`) {
		t.Errorf("err %v, want the Note named", err)
	}
}

// A note of short lines only is looked for as a whole note, after its
// header: on two items it fails; inside a longer note it is not that note.
func TestAShortNoteOnTwoItemsFailsTheBuild(t *testing.T) {
	short := []string{"Day 5", "Camped at the lake."}
	hdr := "**Day 5** · 2026-01-08"
	placed := placedText{ShortNotes: [][]string{short}, Headers: []string{normText(hdr)}}
	doc := notesDoc("Wikiexplora: GPT07\n\n## Hikers' notes\n\n"+hdr+"\n\nDay 5\n\nCamped at the lake.\n\n## Getting there",
		hdr+"\n\nDay 5\n\nCamped at the lake.\n\nThen it rained.")
	if n, err := checkTrailNotesOnce(doc, placed); err != nil || n != 1 {
		t.Errorf("once and once inside a longer note: %d, %v, want 1 and no error", n, err)
	}
	doc = notesDoc("Wikiexplora: GPT07", hdr+"\n\nDay 5\n\nCamped at the lake.", hdr+"\n\nDay 5\n\nCamped at the lake.")
	_, err := checkTrailNotesOnce(doc, placed)
	if err == nil || !strings.Contains(err.Error(), `short note "Day 5 / Camped at the lake." is in the notes 2 times`) {
		t.Errorf("err %v, want the short note on two items found", err)
	}
}

// Dave's own track-file descriptions ("Camp: not confirmed") are on many
// points, but they are no placed text, so the check never sees them.
func TestRepeatedTrackDescriptionsPassTheNotesCheck(t *testing.T) {
	doc := notesDoc("Wikiexplora: GPT07\n\n## Hikers' notes\n\n"+ferryHdr+"\n\n"+ferry,
		"Camp: not confirmed", "Camp: not confirmed", "Water: the stream by the camp is dry in February and March.",
		"Water: the stream by the camp is dry in February and March.")
	n, err := checkTrailNotesOnce(doc, placedText{Sentences: []string{ferry, ferry}})
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("%d checked, want 1", n)
	}
}
