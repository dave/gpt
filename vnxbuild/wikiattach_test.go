package vnxbuild

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dave/vnx/go/pkg/vnx"
)

// testPhoto is a small prepared photo; a different seed (0 to 39) makes a
// different photo.
func testPhoto(t *testing.T, seed int) sectionPhoto {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 40, 30))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	img.Set(seed, 3, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	ph, err := newSectionPhoto(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return ph
}

// testSectionNetwork is a one-segment network whose notes start with the
// Wikiexplora link of section code (linkCode in the URL).
func testSectionNetwork(code, linkCode string, lat float64) vnx.Network {
	e := 500.0
	nodes := map[string]vnx.Vertex{"n1": {Lat: lat, Lon: -72, Ele: &e}, "n2": {Lat: lat - 0.01, Lon: -72, Ele: &e}}
	arcs := map[string]vnx.Arc{"a1": {From: "n1", To: "n2"}}
	text := "Wikiexplora: [GPT" + code + "](https://www.wikiexplora.com/GPT" + linkCode + ")"
	return vnx.Network{Folder: gptFolder, Name: "GPT" + code + " test", Nodes: nodes, Arcs: arcs,
		Data: []vnx.Record{rec(typeNote, map[string]any{"text": text})}}
}

func testDoc(ns ...vnx.Network) *vnx.Document {
	doc := &vnx.Document{
		Folders:  []vnx.Folder{{ID: gptFolder, Name: "GPT"}},
		Networks: ns,
	}
	// writeVNZ checks the records against the document's one data type
	// entry (#895): one type with no fields, so no record must fill one.
	entry := map[string]any{"name": "GPT", "folder": gptFolder, "types": []any{
		map[string]any{"datatype": gptExperimentalType, "label": label("Experimental", "Expérimental"), "hosts": []any{"highlight"}},
	}}
	if err := doc.SetAppKey(datatypesKey, []any{entry}); err != nil {
		panic(err)
	}
	return doc
}

func TestAttachSectionPhotosAtMostTen(t *testing.T) {
	if maxSectionPhotos != 10 {
		t.Fatalf("maxSectionPhotos = %d, want 10 (Dave, 2026-11-13)", maxSectionPhotos)
	}
	var page []sectionPhoto
	for i := 0; i < 12; i++ {
		page = append(page, testPhoto(t, i))
		if i == 2 {
			page = append(page, page[1]) // a repeat: dropped before the count
		}
	}
	doc := testDoc(testSectionNetwork("01", "01", -40))
	note := doc.Networks[0].Data[0].Body["text"].(string)
	att, err := attachSectionPhotos(doc, func(string) ([]sectionPhoto, error) { return page, nil })
	if err != nil {
		t.Fatal(err)
	}
	var want []any
	wantFiles := map[string]bool{}
	for i := 0; i < 10; i++ {
		name := photoAttachmentName(testPhoto(t, i).ID)
		want = append(want, name)
		wantFiles[name] = true
	}
	data := doc.Networks[0].Data
	if len(data) != 2 || data[1].Type != typePhoto {
		t.Fatalf("data %+v: want the note then one photo record", data)
	}
	list, _ := data[1].Body[photoListField].([]any)
	if fmt.Sprint(list) != fmt.Sprint(want) {
		t.Fatalf("photo record lists\n%v\nwant the first 10 in page order\n%v", list, want)
	}
	if att.Photos != 10 || att.Refs != 10 || att.Sections != 1 || len(att.Files) != 10 {
		t.Fatalf("attached %d files, %d photos, %d refs, %d sections; want 10, 10, 10, 1", len(att.Files), att.Photos, att.Refs, att.Sections)
	}
	for _, f := range att.Files {
		if !wantFiles[f.Name] {
			t.Errorf("file %s is not one of the first 10", f.Name)
		}
	}
	if got := data[0].Body["text"].(string); got != note {
		t.Errorf("note text %q: want it unchanged, %q", got, note)
	}
}

func TestAttachSectionPhotosErrors(t *testing.T) {
	never := func(string) ([]sectionPhoto, error) {
		t.Error("photosFor was called")
		return nil, nil
	}
	t.Run("no Note record", func(t *testing.T) {
		n := testSectionNetwork("01", "01", -40)
		n.Data = nil
		if _, err := attachSectionPhotos(testDoc(n), never); err == nil || !strings.Contains(err.Error(), "no Note record") {
			t.Errorf("err %v, want a no-Note-record error", err)
		}
	})
	t.Run("link codes differ", func(t *testing.T) {
		if _, err := attachSectionPhotos(testDoc(testSectionNetwork("01", "02", -40)), never); err == nil || !strings.Contains(err.Error(), "Wikiexplora link") {
			t.Errorf("err %v, want a link error", err)
		}
	})
}

// TestWriteWithPhotos: the -photos path end to end with no network: the
// section page and its photo are already in the fetch cache. The .vnz holds
// the document and the one photo its record names.
func TestWriteWithPhotos(t *testing.T) {
	cache := t.TempDir()
	page := `<html><body><div id="mw-content-text"><p><img class="mw-file-element" src="/images/a/ab/Pass.jpg"></p></div></body></html>`
	photo := testPhoto(t, 5)
	f := newWikiFetcher(cache)
	for u, b := range map[string][]byte{wikiBase + "/GPT01": []byte(page), wikiBase + "/images/a/ab/Pass.jpg": photo.Data} {
		cp, err := f.cachePath(u)
		if err != nil {
			t.Fatal(err)
		}
		if err := writeFileAtomic(cp, b); err != nil {
			t.Fatal(err)
		}
	}
	doc := testDoc(testSectionNetwork("01", "01", -40))
	path := filepath.Join(t.TempDir(), "gpt.vnz")
	rep, err := WriteWithPhotos(path, doc, cache)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Photos != 1 || rep.Sections != 1 || rep.Refs != 1 {
		t.Fatalf("report %+v, want 1 photo on 1 section", rep)
	}
	fh, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	st, err := fh.Stat()
	if err != nil {
		t.Fatal(err)
	}
	c, _, err := vnx.DecodeContainer(fh, st.Size())
	if err != nil {
		t.Fatal(err)
	}
	want := photoAttachmentName(photo.ID)
	var names []string
	for _, a := range c.Attachments {
		names = append(names, a.Path)
	}
	if len(names) != 1 || names[0] != want {
		t.Fatalf("attachments %q, want [%s]", names, want)
	}
}
