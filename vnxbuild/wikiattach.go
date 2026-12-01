package vnxbuild

// The photo pass (#783): after gpt.vnx is written, each section network gets
// the photos of its Wikiexplora page as one photo record (at most
// maxSectionPhotos; nothing is written into its notes), and the result is
// written as gpt.vnz with the photos beside the document. Build stays
// photo-free, so gpt.vnx never touches the wiki; -photos fetches them at
// build time, through a local fetch cache, and nothing is committed.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"

	"github.com/dave/vnx/go/pkg/vnx"
)

// sectionPhoto is one prepared photo: its id (the first 32 hex characters of
// the sha-256 of the prepared bytes) and the bytes.
type sectionPhoto struct {
	ID   string
	Data []byte
}

// maxSectionPhotos is the most photos one section's record holds: the first
// ones in page order, after repeats are dropped (Dave, 2026-11-13).
const maxSectionPhotos = 10

// newSectionPhoto prepares data by the app's photo rules and names it.
func newSectionPhoto(data []byte) (sectionPhoto, error) {
	b, err := preparePhoto(data)
	if err != nil {
		return sectionPhoto{}, err
	}
	sum := sha256.Sum256(b)
	id := hex.EncodeToString(sum[:])[:32]
	if !photoIDRe.MatchString(id) {
		return sectionPhoto{}, fmt.Errorf("photo id %q is not one the store takes", id)
	}
	return sectionPhoto{ID: id, Data: b}, nil
}

// photoIDRe is a photo id the app's store takes: 32 lower-case hex digits.
var photoIDRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

// The app's photo record and where its files sit in a .vnz, as strings.
const (
	typePhoto      = "app.viatrail.photo"
	photoListField = "photos"
)

// photoAttachmentName is a photo's file name in the .vnz.
func photoAttachmentName(id string) string { return typePhoto + "/" + id + ".jpg" }

// attachment is one file of the .vnz beside the document.
type attachment struct {
	Name string
	Data []byte
}

// attachReport is what the photo pass added.
type attachReport struct {
	Files    []attachment // each photo once for the whole document, by name
	Photos   int          // len(Files)
	Sections int          // networks with a photo record
	// Refs is how many record entries name a photo. A photo in two
	// sections is one file and two refs; the import stores one copy per ref.
	Refs int
}

// sectionLinkRe finds a section's code in the link that starts its notes
// (sectionBuild.notes): the first line that starts with it, as the map key
// comes before it (mapKeyNote; Dave, B-518).
var sectionLinkRe = regexp.MustCompile(`(?m)^Wikiexplora: \[GPT([0-9A-Za-z]+)\]\(` + regexp.QuoteMeta(wikiBase) + `/GPT([0-9A-Za-z]+)\)`)

// attachSectionPhotos asks photosFor for each section network's photos (once
// per code) and adds them as one photo record at the end of the network's
// data: no repeats, and at most maxSectionPhotos, the first in page order.
// Only photos a record names go into the .vnz. Nothing is written into the
// notes (Dave, 2026-11-13: no credit lines). The section code comes from the
// network's first Note record; one with no line that starts with the
// section link is an error: the build no longer makes the notes this pass reads.
func attachSectionPhotos(doc *vnx.Document, photosFor func(code string) ([]sectionPhoto, error)) (attachReport, error) {
	var rep attachReport
	files := map[string][]byte{}
	cache := map[string][]sectionPhoto{}
	for i := range doc.Networks {
		n := &doc.Networks[i]
		note := -1
		for j, r := range n.Data {
			if r.Type == typeNote {
				note = j
				break
			}
		}
		if note < 0 {
			return rep, fmt.Errorf("network %q: no Note record with its Wikiexplora link", n.Name)
		}
		text, err := bodyString(n.Data[note], "text")
		if err != nil {
			return rep, fmt.Errorf("network %q: %w", n.Name, err)
		}
		m := sectionLinkRe.FindStringSubmatch(text)
		if m == nil || m[1] != m[2] {
			return rep, fmt.Errorf("network %q: no line of its notes starts with the Wikiexplora link", n.Name)
		}
		code := m[2]
		photos, ok := cache[code]
		if !ok {
			var err error
			if photos, err = photosFor(code); err != nil {
				return rep, fmt.Errorf("section GPT%s: %w", code, err)
			}
			cache[code] = photos
		}
		var list []any
		seen := map[string]bool{}
		for _, p := range photos {
			if len(list) == maxSectionPhotos {
				break
			}
			if seen[p.ID] {
				continue
			}
			seen[p.ID] = true
			name := photoAttachmentName(p.ID)
			list = append(list, name)
			files[name] = p.Data
		}
		if len(list) == 0 {
			continue
		}
		n.Data = append(n.Data, vnx.Record{Type: typePhoto, Body: map[string]any{photoListField: list}})
		rep.Sections++
		rep.Refs += len(list)
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		rep.Files = append(rep.Files, attachment{Name: name, Data: files[name]})
	}
	rep.Photos = len(rep.Files)
	return rep, nil
}

// wikiSectionPhotos is attachSectionPhotos' source for the real build: the
// section's page, fetched once through f, and each photo it keeps.
func wikiSectionPhotos(f *wikiFetcher) func(code string) ([]sectionPhoto, error) {
	return func(code string) ([]sectionPhoto, error) {
		page, err := f.fetchCached(wikiBase + "/GPT" + code)
		if err != nil {
			return nil, err
		}
		found, err := wikiPhotos(page)
		if err != nil {
			return nil, fmt.Errorf("page GPT%s: %w", code, err)
		}
		var out []sectionPhoto
		for _, w := range found {
			b, err := f.fetchCached(w.URL)
			if err != nil {
				return nil, err
			}
			p, err := newSectionPhoto(b)
			if err != nil {
				return nil, fmt.Errorf("photo %s: %w", w.URL, err)
			}
			out = append(out, p)
		}
		return out, nil
	}
}

// writeVNZ writes doc as the root document of a .vnz with files beside it,
// and prints its size and sha-256. It returns the size.
func writeVNZ(path string, doc *vnx.Document, files []attachment) (int, error) {
	b, err := vnx.Encode(doc)
	if err != nil {
		return 0, fmt.Errorf("encoding %s: %w", path, err)
	}
	if _, err := checkNoTypePhrases(b); err != nil {
		return 0, fmt.Errorf("%s: %w", path, err)
	}
	atts := make([]vnx.Attachment, len(files))
	for i, f := range files {
		atts[i] = vnx.Attachment{Name: f.Name, Body: bytes.NewReader(f.Data)}
	}
	var out bytes.Buffer
	produce := func(w io.Writer) error { _, err := w.Write(b); return err }
	if err := vnx.WriteContainerWithAttachments(&out, vnx.RootDocumentName, produce, atts); err != nil {
		return 0, fmt.Errorf("writing %s: %w", path, err)
	}
	if err := os.WriteFile(path, out.Bytes(), 0o644); err != nil {
		return 0, err
	}
	sum := sha256.Sum256(out.Bytes())
	fmt.Printf("%s: %d bytes, sha-256 %s\n", path, out.Len(), hex.EncodeToString(sum[:]))
	return out.Len(), nil
}

// PhotoReport is what WriteWithPhotos added.
type PhotoReport struct {
	Photos, Sections, Refs, Bytes int
}

// WriteWithPhotos fetches each section's Wikiexplora photos (through a
// fetch cache in cacheDir), adds them to doc as one photo record per
// network, and writes doc with the photos as a .vnz at path. The notes must
// be built: a network's photos are found by its note's Wikiexplora link.
func WriteWithPhotos(path string, doc *vnx.Document, cacheDir string) (PhotoReport, error) {
	if cacheDir == "" {
		return PhotoReport{}, fmt.Errorf("no photo fetch cache directory")
	}
	rep, err := attachSectionPhotos(doc, wikiSectionPhotos(newWikiFetcher(cacheDir)))
	if err != nil {
		return PhotoReport{}, err
	}
	n, err := writeVNZ(path, doc, rep.Files)
	if err != nil {
		return PhotoReport{}, err
	}
	return PhotoReport{Photos: rep.Photos, Sections: rep.Sections, Refs: rep.Refs, Bytes: n}, nil
}
