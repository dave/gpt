package vnxbuild

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestSRTMClient: the SRTM server's 301 that adds a trailing slash is
// followed; a redirect to another host, and any other non-200 reply, is an
// error naming the URL.
func TestSRTMClient(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "elsewhere") }))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/SRTM1/Region_01":
			http.Redirect(w, r, "/SRTM1/Region_01/", http.StatusMovedPermanently)
		case "/SRTM1/Region_01/":
			io.WriteString(w, "listing")
		case "/away":
			http.Redirect(w, r, other.URL+"/x", http.StatusMovedPermanently)
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "/gone":
			http.Error(w, "gone", http.StatusNotFound)
		}
	}))
	defer srv.Close()
	c := srtmClient()
	resp, err := c.Get(srv.URL + "/SRTM1/Region_01")
	if err != nil {
		t.Fatalf("the trailing-slash 301: %v", err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(b) != "listing" {
		t.Errorf("body %q, want the redirected page", b)
	}
	for path, want := range map[string]string{"/away": "another host", "/loop": "redirects", "/gone": "404"} {
		resp, err := c.Get(srv.URL + path)
		if err == nil {
			resp.Body.Close()
			t.Errorf("%s: no error", path)
			continue
		}
		if !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), path) {
			t.Errorf("%s: %v, want an error naming %s with %q", path, err, path, want)
		}
	}
}
