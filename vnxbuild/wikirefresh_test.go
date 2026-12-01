package vnxbuild

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// wikiTestPage is a minimal section page: a revision id and the content div.
func wikiTestPage(rev, text string) string {
	return `<html><head><script>RLCONF={"wgRevisionId":` + rev + `};</script></head><body>` +
		`<div id="mw-content-text"><p>` + text + `</p></div></body></html>`
}

// TestWikiSnapshotVerifies downloads a two-page snapshot from a test server,
// checks that it loads, then breaks it three ways: each is an error naming
// the page.
func TestWikiSnapshotVerifies(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/GPT01":
			http.Redirect(w, r, "/GPT01_Cerro_Purgatorio", http.StatusMovedPermanently)
		case "/GPT01_Cerro_Purgatorio":
			w.Write([]byte(wikiTestPage("101", "one")))
		case "/GPT17P":
			w.Write([]byte(wikiTestPage("202", "two")))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	setup := func(t *testing.T) (manifest, kmzDir, dir string) {
		kmzDir = t.TempDir()
		dir = filepath.Join(kmzDir, "Scraped (html) 2026-11-17")
		f := newWikiFetcher("")
		f.gap = 0
		snap, err := refreshWiki(f, srv.URL, []string{"01", "17P"}, dir, "2026-11-17")
		if err != nil {
			t.Fatal(err)
		}
		if snap.Pages[0].Revision != 101 || snap.Pages[1].Revision != 202 {
			t.Fatalf("revisions %d, %d", snap.Pages[0].Revision, snap.Pages[1].Revision)
		}
		if !strings.HasSuffix(snap.Pages[0].FinalURL, "/GPT01_Cerro_Purgatorio") {
			t.Fatalf("final URL %s, want the redirect's", snap.Pages[0].FinalURL)
		}
		manifest = filepath.Join(t.TempDir(), WikiSnapshotFile)
		if err := writeWikiSnapshot(manifest, snap); err != nil {
			t.Fatal(err)
		}
		return manifest, kmzDir, dir
	}

	t.Run("pass", func(t *testing.T) {
		manifest, kmzDir, dir := setup(t)
		// Finder's .DS_Store is let be; any other extra file is not.
		if err := os.WriteFile(filepath.Join(dir, ".DS_Store"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		snap, pages, err := loadWikiSnapshot(manifest, kmzDir)
		if err != nil {
			t.Fatal(err)
		}
		if snap.Date != "2026-11-17" || len(pages) != 2 || !strings.Contains(string(pages["17P"]), "two") {
			t.Fatalf("snapshot %+v, %d pages", snap, len(pages))
		}
	})
	for _, c := range []struct {
		name   string
		break_ func(t *testing.T, dir string)
		want   string
	}{
		{"changed byte", func(t *testing.T, dir string) {
			p := filepath.Join(dir, "GPT17P.html")
			b, _ := os.ReadFile(p)
			b[len(b)-3] ^= 1
			os.WriteFile(p, b, 0o644)
		}, "page GPT17P.html changed"},
		{"missing page", func(t *testing.T, dir string) {
			os.Remove(filepath.Join(dir, "GPT01.html"))
		}, "page GPT01.html is missing"},
		{"extra page", func(t *testing.T, dir string) {
			os.WriteFile(filepath.Join(dir, "GPT02.html"), []byte("x"), 0o644)
		}, "does not list: [GPT02.html]"},
		{"extra file named like .DS_Store", func(t *testing.T, dir string) {
			os.WriteFile(filepath.Join(dir, "._.DS_Store"), []byte("x"), 0o644)
		}, "does not list: [._.DS_Store]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			manifest, kmzDir, dir := setup(t)
			c.break_(t, dir)
			_, _, err := loadWikiSnapshot(manifest, kmzDir)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err %v, want %q", err, c.want)
			}
		})
	}
}

// TestWikiRefreshRefusesAChallengePage: a page with no revision id, or no
// content, stops the download, naming the URL, and leaves no snapshot folder
// and no partial one, so the next run starts clean.
func TestWikiRefreshRefusesAChallengePage(t *testing.T) {
	for _, c := range []struct{ name, body, want string }{
		{"no revision", `<html><body><div id="mw-content-text">Checking your browser</div></body></html>`, "no wgRevisionId"},
		{"no content", `<html><head><script>{"wgRevisionId":5}</script></head><body>Just a moment...</body></html>`, "no #mw-content-text"},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte(c.body))
			}))
			defer srv.Close()
			dir := filepath.Join(t.TempDir(), "Scraped (html) 2026-11-17")
			f := newWikiFetcher("")
			f.gap = 0
			_, err := refreshWiki(f, srv.URL, []string{"01"}, dir, "2026-11-17")
			if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "/GPT01") {
				t.Fatalf("err %v, want %q naming /GPT01", err, c.want)
			}
			for _, d := range []string{dir, dir + ".partial"} {
				if _, err := os.Stat(d); !os.IsNotExist(err) {
					t.Fatalf("%s exists after a refused page: %v", d, err)
				}
			}
		})
	}
}

// TestWikiRefreshRefusesAPartialFolder: a partial folder a killed run left is
// refused, and the error says what it is.
func TestWikiRefreshRefusesAPartialFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Scraped (html) 2026-11-17")
	if err := os.Mkdir(dir+".partial", 0o755); err != nil {
		t.Fatal(err)
	}
	f := newWikiFetcher("")
	f.gap = 0
	_, err := refreshWiki(f, "http://127.0.0.1:1", []string{"01"}, dir, "2026-11-17")
	if err == nil || !strings.Contains(err.Error(), ".partial exists: a download was stopped part-way") {
		t.Fatalf("err %v, want the partial folder named", err)
	}
	if _, err := os.Stat(dir + ".partial"); err != nil {
		t.Fatalf("the partial folder is gone: %v", err)
	}
}
