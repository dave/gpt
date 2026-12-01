package vnxbuild

// The trail notes come from the Wikiexplora section pages, downloaded once
// into a dated snapshot folder next to the KMZ (#907). wiki-refresh takes the
// download and writes the manifest (wiki-snapshot.json), which pins every
// page; the build reads only the snapshot, never the network.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"time"

	"github.com/dave/gpt/globals"
	"github.com/dave/gpt/kml"
	"github.com/dave/gpt/routedata"
	"golang.org/x/net/html"
)

// WikiSnapshotFile is the manifest's file name, next to the KMZ by default.
const WikiSnapshotFile = "wiki-snapshot.json"

// wikiSnapshot is one download of every GPT section page.
type wikiSnapshot struct {
	// Folder is the snapshot folder's name, in the KMZ's folder:
	// "Scraped (html) 2026-11-17".
	Folder string             `json:"folder"`
	Date   string             `json:"date"` // the day of the download, yyyy-mm-dd
	Pages  []wikiSnapshotPage `json:"pages"`
}

type wikiSnapshotPage struct {
	Code     string `json:"code"`      // the section code, "01", "17P"
	File     string `json:"file"`      // "GPT01.html", in Folder
	URL      string `json:"url"`       // the URL asked for
	FinalURL string `json:"final_url"` // the URL the page came from, after redirects
	Revision int    `json:"revision"`  // the page's wgRevisionId
	Size     int    `json:"size"`
	SHA256   string `json:"sha256"`
}

// wikiRevisionRe finds a MediaWiki page's revision id in its config script.
var wikiRevisionRe = regexp.MustCompile(`"wgRevisionId":([0-9]+)`)

// checkWikiPage is a section page's revision id. A page with no revision id
// or no #mw-content-text is not the article (a challenge page, an error
// page): an error naming the URL.
func checkWikiPage(rawURL string, page []byte) (int, error) {
	m := wikiRevisionRe.FindSubmatch(page)
	if m == nil {
		return 0, fmt.Errorf("%s: the page has no wgRevisionId: not a wiki article (a challenge page?)", rawURL)
	}
	rev, err := strconv.Atoi(string(m[1]))
	if err != nil || rev <= 0 {
		return 0, fmt.Errorf("%s: wgRevisionId %q", rawURL, m[1])
	}
	doc, err := html.Parse(bytes.NewReader(page))
	if err != nil {
		return 0, fmt.Errorf("%s: %w", rawURL, err)
	}
	if findByID(doc, "mw-content-text") == nil {
		return 0, fmt.Errorf("%s: the page has no #mw-content-text: not a wiki article (a challenge page?)", rawURL)
	}
	return rev, nil
}

// refreshWiki downloads base/GPT<code> for every code into the new folder dir
// and returns its manifest. It downloads into dir + ".partial" and renames it
// at the end, so a stopped download leaves no folder the build could read.
// It stops at the first page that fails (checkWikiPage), and removes the
// partial folder: it never retries. It refuses a dir that already exists,
// and a partial folder left by a run that was killed part-way.
func refreshWiki(f *wikiFetcher, base string, codes []string, dir, date string) (snap *wikiSnapshot, err error) {
	tmp := dir + ".partial"
	for _, c := range []struct{ dir, why string }{
		{dir, "a snapshot is never overwritten"},
		{tmp, "a download was stopped part-way: remove it and run again"},
	} {
		if _, err := os.Stat(c.dir); err == nil {
			return nil, fmt.Errorf("%s exists: %s", c.dir, c.why)
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			if rmErr := os.RemoveAll(tmp); rmErr != nil {
				err = fmt.Errorf("%w; and removing %s: %v", err, tmp, rmErr)
			}
		}
	}()
	snap = &wikiSnapshot{Folder: filepath.Base(dir), Date: date}
	for _, code := range codes {
		u := base + "/GPT" + code
		body, final, err := f.get(u)
		if err != nil {
			return nil, err
		}
		rev, err := checkWikiPage(u, body)
		if err != nil {
			return nil, err
		}
		file := "GPT" + code + ".html"
		if err := os.WriteFile(filepath.Join(tmp, file), body, 0o644); err != nil {
			return nil, err
		}
		sum := sha256.Sum256(body)
		snap.Pages = append(snap.Pages, wikiSnapshotPage{
			Code: code, File: file, URL: u, FinalURL: final.String(),
			Revision: rev, Size: len(body), SHA256: hex.EncodeToString(sum[:]),
		})
		fmt.Printf("  %s: revision %d, %d bytes\n", file, rev, len(body))
	}
	if err := os.Rename(tmp, dir); err != nil {
		return nil, err
	}
	return snap, nil
}

func writeWikiSnapshot(path string, snap *wikiSnapshot) error {
	b, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

// loadWikiSnapshot reads the manifest and every page of its folder, in
// kmzDir. A page whose size or sha-256 changed, a missing page, a page twice,
// and a file in the folder the manifest does not list are each an error
// naming the file; only Finder's ".DS_Store" is let be. It returns the pages'
// bytes by section code.
func loadWikiSnapshot(manifest, kmzDir string) (*wikiSnapshot, map[string][]byte, error) {
	b, err := os.ReadFile(manifest)
	if err != nil {
		return nil, nil, err
	}
	var snap wikiSnapshot
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&snap); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", manifest, err)
	}
	if snap.Folder == "" || snap.Date == "" || len(snap.Pages) == 0 {
		return nil, nil, fmt.Errorf("%s: no folder, date or pages", manifest)
	}
	if _, err := time.Parse("2006-01-02", snap.Date); err != nil {
		return nil, nil, fmt.Errorf("%s: date %q: %w", manifest, snap.Date, err)
	}
	dir := filepath.Join(kmzDir, snap.Folder)
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, fmt.Errorf("the wiki snapshot: %w", err)
	}
	listed := map[string]bool{}
	pages := map[string][]byte{}
	for _, p := range snap.Pages {
		if listed[p.File] || pages[p.Code] != nil {
			return nil, nil, fmt.Errorf("%s: page %s (%s) is listed twice", manifest, p.File, p.Code)
		}
		listed[p.File] = true
		body, err := os.ReadFile(filepath.Join(dir, p.File))
		if err != nil {
			return nil, nil, fmt.Errorf("the wiki snapshot page %s is missing: %w", p.File, err)
		}
		sum := sha256.Sum256(body)
		if len(body) != p.Size || hex.EncodeToString(sum[:]) != p.SHA256 {
			return nil, nil, fmt.Errorf("the wiki snapshot page %s changed: %d bytes, sha-256 %x; the manifest has %d bytes, %s",
				p.File, len(body), sum, p.Size, p.SHA256)
		}
		pages[p.Code] = body
	}
	var extra []string
	for _, e := range ents {
		// Finder writes .DS_Store into a folder it shows: expected, and
		// never a page.
		if !listed[e.Name()] && e.Name() != ".DS_Store" {
			extra = append(extra, e.Name())
		}
	}
	if len(extra) > 0 {
		sort.Strings(extra)
		return nil, nil, fmt.Errorf("the wiki snapshot folder %s has files the manifest does not list: %v", dir, extra)
	}
	return &snap, pages, nil
}

// RefreshWiki downloads every section page of the KMZ into "Scraped (html)
// <date>" next to it, and writes the manifest at manifest. It never
// overwrites a snapshot.
func RefreshWiki(kmz, manifest, date string) error {
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return fmt.Errorf("the snapshot date %q: %w", date, err)
	}
	root, err := kml.Load(kmz)
	if err != nil {
		return fmt.Errorf("loading %s: %w", kmz, err)
	}
	globals.LOG = false
	data := &routedata.Data{Sections: map[globals.SectionKey]*routedata.Section{}}
	// The section codes only: no heights.
	if err := data.Scan(root, false); err != nil {
		return fmt.Errorf("scanning %s: %w", kmz, err)
	}
	var codes []string
	for _, k := range data.Keys {
		codes = append(codes, k.Code())
	}
	dir := filepath.Join(filepath.Dir(kmz), "Scraped (html) "+date)
	snap, err := refreshWiki(newWikiFetcher(""), wikiBase, codes, dir, date)
	if err != nil {
		return err
	}
	if err := writeWikiSnapshot(manifest, snap); err != nil {
		return err
	}
	fmt.Printf("%d pages in %s; manifest %s\n", len(snap.Pages), dir, manifest)
	return nil
}
