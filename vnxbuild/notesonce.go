package vnxbuild

import (
	"fmt"
	"slices"
	"strings"

	"github.com/dave/vnx/go/pkg/vnx"
)

// maxNotesOnceShown is how many failures the error names.
const maxNotesOnceShown = 5

// checkTrailNotesOnce checks the built document against what placeNotes
// placed, by source (placed; Dave, 2026-11-18: "Notes should never be
// duplicated in the GPT file"):
//
//   - each placed content sentence (contentChars or more, notesdedupe.go)
//     is in the notes exactly once, copies in one item counted too. So a
//     near copy the dedupe let through (a long paragraph with a prefix that
//     shares a sentence) fails the build;
//   - each placed note of short paragraphs only is in the notes exactly
//     once, as a whole note: after a placed note's header, and followed by
//     the end of its Note record, another note's header or a "## " part.
//
// An item is a point, an area, a track, a plan, a highlight or a network
// (its own notes text); its notes are its Note records, each cut at blank
// lines into chunks and each chunk normalised (normText) as the source
// paragraphs were. A Note record whose text is not a string is an error.
// Dave's own track-file descriptions per point (withNote, ownNotes) are not
// placed text, so they are never looked for, however often they repeat.
//
// It returns how many sentences and short notes it checked; an error names
// up to maxNotesOnceShown of each kind that is not on the notes once, with
// the items holding it.
func checkTrailNotesOnce(doc *vnx.Document, placed placedText) (int, error) {
	type record struct {
		item  string
		raw   []string // its chunks
		norms []string // normalised
	}
	var recs []record
	var errs []string
	add := func(name string, data []vnx.Record) {
		for _, r := range data {
			if r.Type != typeNote {
				continue
			}
			text, ok := r.Body["text"].(string)
			if !ok {
				errs = append(errs, fmt.Sprintf("%s has a Note whose text is %T, not a string", name, r.Body["text"]))
				continue
			}
			rec := record{item: name}
			for _, c := range strings.Split(text, "\n\n") {
				if n := normText(c); n != "" {
					rec.raw = append(rec.raw, c)
					rec.norms = append(rec.norms, n)
				}
			}
			recs = append(recs, rec)
		}
	}
	for _, p := range doc.Points {
		add(fmt.Sprintf("point %q", p.Name), p.Data)
	}
	for _, a := range doc.Areas {
		add(fmt.Sprintf("area %q", a.Name), a.Data)
	}
	for _, tr := range doc.Tracks {
		add(fmt.Sprintf("track %q", tr.Name), tr.Data)
	}
	for _, pl := range doc.Plans {
		add(fmt.Sprintf("plan %q", pl.Name), pl.Data)
	}
	for _, n := range doc.Networks {
		add(fmt.Sprintf("network %q", n.Name), n.Data)
		for _, p := range n.Points {
			add(fmt.Sprintf("network %q point %q", n.Name, p.Name), p.Data)
		}
		for i, h := range n.Highlights {
			add(fmt.Sprintf("network %q highlight %d %q", n.Name, i, h.Name), h.Data)
		}
		for _, a := range n.Areas {
			add(fmt.Sprintf("network %q area %q", n.Name, a.Name), a.Data)
		}
	}
	if len(errs) > 0 {
		return 0, fmt.Errorf("trail notes check: %s", strings.Join(errs, "; "))
	}

	// Each content sentence of the notes, every copy, with its items.
	found := map[string][]string{}
	for _, r := range recs {
		for _, n := range r.norms {
			for _, s := range contentOf(n) {
				found[s] = append(found[s], r.item)
			}
		}
	}
	var bad []string
	nBad := 0
	fail := func(what string, items []string) {
		nBad++
		if len(bad) >= 2*maxNotesOnceShown {
			return
		}
		b := fmt.Sprintf("%s is in the notes %d times", what, len(items))
		if len(items) > 0 {
			b += ": " + strings.Join(items, ", ")
		}
		bad = append(bad, b)
	}
	checked := map[string]bool{}
	shownSentences := 0
	for _, s := range placed.Sentences {
		if checked[s] {
			continue
		}
		checked[s] = true
		if items := found[s]; len(items) != 1 {
			if shownSentences < maxNotesOnceShown {
				shownSentences++
				fail(fmt.Sprintf("sentence %q", s), items)
			} else {
				nBad++
			}
		}
	}

	// Each note of short paragraphs only, as a whole note.
	headers := map[string]bool{}
	for _, h := range placed.Headers {
		if h != "" {
			headers[h] = true
		}
	}
	byFirst := map[string][]int{}
	for i, sn := range placed.ShortNotes {
		if len(sn) == 0 {
			return 0, fmt.Errorf("trail notes check: short note %d has no text", i)
		}
		byFirst[sn[0]] = append(byFirst[sn[0]], i)
	}
	shortAt := make([][]string, len(placed.ShortNotes))
	for _, r := range recs {
		for j := 0; j+1 < len(r.norms); j++ {
			if !headers[r.norms[j]] {
				continue
			}
			for _, i := range byFirst[r.norms[j+1]] {
				sn := placed.ShortNotes[i]
				end := j + 1 + len(sn)
				if end > len(r.norms) || !slices.Equal(r.norms[j+1:end], sn) {
					continue
				}
				if end < len(r.norms) && !headers[r.norms[end]] && !strings.HasPrefix(r.raw[end], "## ") {
					continue
				}
				shortAt[i] = append(shortAt[i], r.item)
			}
		}
	}
	shownShort := 0
	for i, sn := range placed.ShortNotes {
		if len(shortAt[i]) == 1 {
			continue
		}
		if shownShort < maxNotesOnceShown {
			shownShort++
			fail(fmt.Sprintf("short note %q", strings.Join(sn, " / ")), shortAt[i])
		} else {
			nBad++
		}
	}
	total := len(checked) + len(placed.ShortNotes)
	if nBad > 0 {
		return 0, fmt.Errorf("%d of %d trail note sentences and short notes are not in the notes exactly once: %s", nBad, total, strings.Join(bad, "; "))
	}
	return total, nil
}
