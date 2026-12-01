package vnxbuild

import (
	"context"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"time"

	"github.com/dave/gpt/globals"
	"github.com/dave/vnx/go/pkg/merge"
	"github.com/tkrajina/go-elevations/geoelevations"
)

// srtmTimeout bounds one SRTM tile download.
const srtmTimeout = 2 * time.Minute

// checkedStatus fails every reply that is not 200 OK, so go-elevations never
// stores an error page as a tile. A redirect passes, for the client to
// follow (srtmClient follows one on the same host only).
type checkedStatus struct{ next http.RoundTripper }

func (t checkedStatus) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := t.next.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	switch resp.StatusCode {
	case http.StatusOK:
		return resp, nil
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		if resp.Header.Get("Location") != "" {
			return resp, nil
		}
	}
	resp.Body.Close()
	return nil, fmt.Errorf("GET %s: %s", r.URL, resp.Status)
}

// maxRedirects is how many redirects one SRTM request may follow.
const maxRedirects = 5

// srtmClient is the HTTP client for SRTM: a timeout, a redirect followed
// only on the same host (the SRTM server adds a missing trailing slash with
// a 301), and any other non-200 reply is an error.
func srtmClient() *http.Client {
	return &http.Client{
		Timeout:   srtmTimeout,
		Transport: checkedStatus{http.DefaultTransport},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return fmt.Errorf("GET %s: more than %d redirects", via[0].URL, maxRedirects)
			}
			if req.URL.Host != via[0].URL.Host {
				return fmt.Errorf("GET %s: redirected to another host, %s", via[0].URL, req.URL.Host)
			}
			return nil
		},
	}
}

// Heights is the SRTM lookup the build uses: every height is a number, or an
// error naming the point. It ignores the client the caller passes (routedata
// passes http.DefaultClient) and uses its own.
type Heights struct {
	src    globals.Elevations
	client *http.Client
}

// NewSRTM is Heights over go-elevations, its tiles cached in cacheDir.
func NewSRTM(cacheDir string) (*Heights, error) {
	// go-elevations logs every tile it reads through the standard logger.
	log.SetOutput(io.Discard)
	c := srtmClient()
	s, err := geoelevations.NewSrtmWithCustomCacheDir(c, cacheDir)
	if err != nil {
		return nil, fmt.Errorf("creating the SRTM client: %w", err)
	}
	return &Heights{src: s, client: c}, nil
}

// NewHeights is Heights over any source (a fake in a test).
func NewHeights(src globals.Elevations) *Heights {
	return &Heights{src: src, client: srtmClient()}
}

var _ globals.Elevations = (*Heights)(nil)

// GetElevation is the height at a point; NaN (no SRTM value) is an error.
func (h *Heights) GetElevation(_ *http.Client, lat, lon float64) (float64, error) {
	e, err := h.src.GetElevation(h.client, lat, lon)
	if err != nil {
		return 0, fmt.Errorf("SRTM height at %v,%v: %w", lat, lon, err)
	}
	if math.IsNaN(e) || math.IsInf(e, 0) {
		return 0, fmt.Errorf("SRTM has no height at %v,%v", lat, lon)
	}
	return e, nil
}

// Fill is a merge.LegOptions.FillElevation: each point with no elevation
// takes the SRTM height.
func (h *Heights) Fill(_ context.Context, pts []merge.Point) error {
	for i := range pts {
		if pts[i].Ele != nil {
			continue
		}
		e, err := h.GetElevation(nil, pts[i].Lat, pts[i].Lon)
		if err != nil {
			return fmt.Errorf("point %d: %w", i, err)
		}
		pts[i].Ele = &e
	}
	return nil
}
