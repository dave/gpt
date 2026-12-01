package vnxbuild

import (
	"context"
	"fmt"
	"math"
	"net/http"

	"github.com/dave/gpt/globals"
	"github.com/dave/vnx/go/pkg/merge"
)

// Heights is the height source the build uses: routedata's scan reads it as
// globals.SrtmClient, and the merge as each leg's FillElevation. Every
// height is a number, or an error naming the point. It ignores the client
// the caller passes (routedata passes http.DefaultClient).
type Heights struct {
	src globals.Elevations
}

// NewHeights is Heights over any source (a fake in a test).
func NewHeights(src globals.Elevations) *Heights { return &Heights{src: src} }

var _ globals.Elevations = (*Heights)(nil)

// GetElevation is the height at a point.
func (h *Heights) GetElevation(_ *http.Client, lat, lon float64) (float64, error) {
	e, err := h.src.GetElevation(nil, lat, lon)
	if err != nil {
		return 0, fmt.Errorf("the height at %v,%v: %w", lat, lon, err)
	}
	if math.IsNaN(e) || math.IsInf(e, 0) {
		return 0, fmt.Errorf("the height at %v,%v is %v", lat, lon, e)
	}
	return e, nil
}

// Fill is a merge.LegOptions.FillElevation: each point with no elevation
// takes its height.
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
