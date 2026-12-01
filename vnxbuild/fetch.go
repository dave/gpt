package vnxbuild

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"time"
)

// wikiBase is the site the GPT section pages are on.
const wikiBase = "https://www.wikiexplora.com"

// wikiUserAgent names this tool to the wiki.
const wikiUserAgent = "gpt-vnx/1 (github.com/dave/gpt; one request at a time)"

// wikiRequestGap is the least time between two network requests.
const wikiRequestGap = time.Second

// wikiFetcher fetches pages and files, one request at a time, at most one
// network request per gap. With a cache directory, fetchCached keeps each
// body there: a cache hit makes no request and does not wait.
type wikiFetcher struct {
	client   *http.Client
	cacheDir string
	gap      time.Duration
	last     time.Time
}

func newWikiFetcher(cacheDir string) *wikiFetcher {
	return &wikiFetcher{
		client:   &http.Client{Timeout: 2 * time.Minute},
		cacheDir: cacheDir,
		gap:      wikiRequestGap,
	}
}

// cachePath is the cache file for a URL: <cacheDir>/<host>/<escaped path>.
func (f *wikiFetcher) cachePath(rawURL string) (string, error) {
	if f.cacheDir == "" {
		return "", fmt.Errorf("fetch %s: the fetcher has no cache directory", rawURL)
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("fetch %s: %w", rawURL, err)
	}
	if u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("fetch %s: want a URL with a host and no query", rawURL)
	}
	p := path.Clean("/" + u.EscapedPath())
	if p == "/" {
		return "", fmt.Errorf("fetch %s: no path", rawURL)
	}
	return filepath.Join(f.cacheDir, u.Host, filepath.FromSlash(p)), nil
}

// fetchCached returns the body of rawURL, from the cache when it is there.
func (f *wikiFetcher) fetchCached(rawURL string) ([]byte, error) {
	cp, err := f.cachePath(rawURL)
	if err != nil {
		return nil, err
	}
	if b, err := os.ReadFile(cp); err == nil {
		return b, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("fetch %s: read cache: %w", rawURL, err)
	}
	body, _, err := f.get(rawURL)
	if err != nil {
		return nil, err
	}
	if err := writeFileAtomic(cp, body); err != nil {
		return nil, fmt.Errorf("fetch %s: write cache: %w", rawURL, err)
	}
	return body, nil
}

// get fetches rawURL from the network, never the cache, and returns the body
// and the URL it came from after any redirect. Any failure (no answer, an
// HTTP status other than 200) is an error that names the URL.
func (f *wikiFetcher) get(rawURL string) ([]byte, *url.URL, error) {
	if wait := f.gap - time.Since(f.last); !f.last.IsZero() && wait > 0 {
		time.Sleep(wait)
	}
	f.last = time.Now()
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("fetch %s: %w", rawURL, err)
	}
	req.Header.Set("User-Agent", wikiUserAgent)
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("fetch %s: %w", rawURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("fetch %s: HTTP %s", rawURL, resp.Status)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, nil, fmt.Errorf("fetch %s: read body: %w", rawURL, err)
	}
	return body, resp.Request.URL, nil
}

// writeFileAtomic writes b to path through a temporary file, so a stopped
// build never leaves a cut file.
func writeFileAtomic(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}
