package vnxbuild

import (
	"fmt"

	"github.com/dave/gpt/routedata"
	"github.com/dave/vnx/go/pkg/vnx"
)

// step is one segment in a walk, with the way it is travelled.
type step struct {
	seg     *routedata.Segment
	forward bool
}

// walk spells a run of connected steps as VNX passes (§3.3.3): `from` on the
// first pass, `to` on the last, and nothing in between, because each pass
// enters where the previous one left.
func (b *netBuilder) walk(steps []step) []vnx.Pass {
	return b.arcWalkOf(steps).passes()
}

// runs splits segs into runs: consecutive segments with the same key that
// join end to start. key returns ok false for a segment that belongs to no
// run (it ends the current one).
func (b *netBuilder) runs(segs []*routedata.Segment, key func(*routedata.Segment) (string, bool)) ([][]step, error) {
	var out [][]step
	var cur []step
	var curKey, at string
	flush := func() {
		if len(cur) > 0 {
			out = append(out, cur)
		}
		cur = nil
	}
	for _, s := range segs {
		k, ok := key(s)
		if !ok {
			flush()
			continue
		}
		sa, ok := b.segments[s]
		if !ok {
			return nil, fmt.Errorf("a %s segment in a run was never added to the network", s.Code)
		}
		if len(cur) > 0 && k == curKey {
			switch {
			case sa.start == at:
				cur = append(cur, step{s, true})
				at = sa.end
				continue
			case sa.end == at:
				cur = append(cur, step{s, false})
				at = sa.start
				continue
			case len(cur) == 1 && cur[0].forward:
				// The run's first segment may be travelled backwards so that
				// this one joins it.
				first := b.segments[cur[0].seg]
				switch first.start {
				case sa.start:
					cur[0].forward = false
					cur = append(cur, step{s, true})
					at = sa.end
					continue
				case sa.end:
					cur[0].forward = false
					cur = append(cur, step{s, false})
					at = sa.start
					continue
				}
			}
		}
		flush()
		cur = []step{{s, true}}
		curKey, at = k, sa.end
	}
	flush()
	return out, nil
}
