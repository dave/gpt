package vnxbuild

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/dave/vnx/go/pkg/vnx"
)

// fixtureWikiPage is a made-up section page in the shape the wiki serves:
// its revision, its title and two parts, one with a season.
func fixtureWikiPage(title, overview, log string) string {
	return `<!DOCTYPE html><html><head><script>RLCONF={"wgRevisionId":4242};</script></head><body>
<h1><span class="mw-page-title-main">` + title + `</span></h1>
<div id="mw-content-text">
<h1><span class="mw-headline">Overview</span></h1>
<p>` + overview + `</p>
<h1><span class="mw-headline">Section Log, Alerts and Suggestions</span></h1>
<h2><span class="mw-headline">Season 2025/26</span></h2>
<p>` + log + `</p>
</div></body></html>`
}

// writeFixtureSnapshot writes a snapshot of both fixture sections' pages
// next to the KMZ, and its manifest.
func writeFixtureSnapshot(t *testing.T, kmz string) string {
	t.Helper()
	const folder = "Scraped (html) 2026-11-17"
	dir := filepath.Join(filepath.Dir(kmz), folder)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	snap := wikiSnapshot{Folder: folder, Date: "2026-11-17"}
	for _, p := range []struct{ code, title, overview, log string }{
		{"01", "GPT01 (Alpha)", "The trail climbs gently to a windy pass above the lake.", "GPT01/2025-12-19/SOBO/RR/Ana: we found clear water at the pass."},
		{"02", "GPT02 (Beta)", "A short road walk to the next village.", "GPT02/2026-01-03/NOBO/RR/Ben: the road was dusty but easy."},
	} {
		body := []byte(fixtureWikiPage(p.title, p.overview, p.log))
		file := "GPT" + p.code + ".html"
		if err := os.WriteFile(filepath.Join(dir, file), body, 0o644); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(body)
		u := wikiBase + "/GPT" + p.code
		snap.Pages = append(snap.Pages, wikiSnapshotPage{Code: p.code, File: file, URL: u, FinalURL: u,
			Revision: 4242, Size: len(body), SHA256: hex.EncodeToString(sum[:])})
	}
	manifest := filepath.Join(filepath.Dir(kmz), WikiSnapshotFile)
	if err := writeWikiSnapshot(manifest, &snap); err != nil {
		t.Fatal(err)
	}
	return manifest
}

// readsAll is a fake model that reads every unit as one section note of all
// its paragraphs.
type readsAll struct{ calls int }

var paraLineRe = regexp.MustCompile(`(?m)^\[([0-9]+)\] `)

func (f *readsAll) Name() string { return "reads-all" }

func (f *readsAll) Read(_ context.Context, _, unit string) (string, error) {
	f.calls++
	var ps []int
	for range paraLineRe.FindAllStringSubmatch(unit, -1) {
		ps = append(ps, len(ps)+1)
	}
	b, err := json.Marshal(map[string]any{"notes": []any{map[string]any{"p": ps, "kind": "info", "title": "The section", "scope": "section"}}})
	return string(b), err
}

// TestBuildWithNotes: the made-up KMZ and wiki snapshot build end to end with
// notes on and a fake model; each placed note is in the written file, under
// the map key; a second build reads nothing.
func TestBuildWithNotes(t *testing.T) {
	kmz := fixtureKMZ(t, 0)
	manifest := writeFixtureSnapshot(t, kmz)
	cache := t.TempDir()
	model := &readsAll{}
	o := Options{Input: kmz, Heights: NewHeights(&fakeHeights{}), Rulings: emptyRulings(),
		Notes: &NotesOptions{Manifest: manifest, Analyse: AnalyseOptions{Provider: model, Analyse: true, CacheDir: cache}}}
	doc, st, err := Build(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if model.calls != 4 {
		t.Errorf("%d model calls, want 4 (two units on each page)", model.calls)
	}
	if len(st.PlaceErrors) != 0 {
		t.Errorf("placement errors %v", st.PlaceErrors)
	}
	out := filepath.Join(t.TempDir(), "gpt.vnx")
	if err := Write(out, doc); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	back, _, err := vnx.Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"windy pass above the lake", "the road was dusty but easy"} {
		n := back.Networks[i]
		notes := noteTexts(n.Data)
		if len(notes) != 1 {
			t.Fatalf("%s: %d notes, want 1", n.Name, len(notes))
		}
		note := notes[0]
		if !strings.HasPrefix(note, "| | |\n|---|---|\n") {
			t.Errorf("%s: the note does not start with the map key", n.Name)
		}
		if !strings.Contains(note, want) || !strings.Contains(note, "revision 4242") {
			t.Errorf("%s: the note has no %q or no revision:\n%s", n.Name, want, note)
		}
		if m := sectionLinkRe.FindStringSubmatch(note); m == nil || m[1] != fmt.Sprintf("%02d", i+1) {
			t.Errorf("%s: sectionLinkRe does not find the section link below the key", n.Name)
		}
	}
	// The readings are cached: a second build reads nothing.
	model2 := &readsAll{}
	o.Notes.Analyse.Provider = model2
	if _, _, err := Build(context.Background(), o); err != nil || model2.calls != 0 {
		t.Fatalf("the cached rebuild: %v, %d model calls", err, model2.calls)
	}
}
