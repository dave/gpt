package vnxbuild

import (
	"context"
	"strings"

	"github.com/dave/gpt/geo"
	"github.com/dave/gpt/globals"
	"github.com/dave/gpt/routedata"
	"github.com/dave/vnx/go/pkg/vnx"
)

// testRulings are the rulings sectionNetwork builds with: none, unless a
// test sets them.
var testRulings Rulings

// sectionNetwork is one section built on its own, as Build builds each: its
// segments merged, its highlights and its points. The notes tests build
// sections with it.
func sectionNetwork(section *routedata.Section, st *Stats) (*sectionBuild, error) {
	ctx := context.Background()
	sb, err := addSection(ctx, section, NewHeights(&fakeHeights{}), st)
	if err != nil {
		return nil, err
	}
	if err := sb.convert(ctx); err != nil {
		return nil, err
	}
	if err := sb.walkHighlights(st, testRulings); err != nil {
		return nil, err
	}
	for _, w := range section.Waypoints {
		p, err := sectionPoint(w, &st.Cleanup)
		if err != nil {
			return nil, err
		}
		sb.net.Points = append(sb.net.Points, p)
	}
	return sb, nil
}

// withModes gives a test regular route the mode lines routedata's scanner
// gives it: hiking RR+RH, packrafting RR+RP, in All's order, each cut where
// the next segment does not meet the line (within 20 m, either way round):
// a join fixture's regular segments need not make one line, and the
func withModes(r *routedata.Route) *routedata.Route {
	r.Modes = map[globals.ModeType]*routedata.RouteModeData{}
	for m, codes := range map[globals.ModeType]string{globals.HIKE: "RR RH", globals.RAFT: "RR RP"} {
		var line []*routedata.Segment
		var at geo.Pos
		near := func(p, q geo.Pos) bool { return p.Distance(q) < 0.02 }
		for _, s := range r.All {
			if !strings.Contains(codes, s.Code) {
				continue
			}
			start, end := s.Line.Start(), s.Line.End()
			switch {
			case len(line) == 0:
				at = end
			case near(start, at):
				at = end
			case near(end, at):
				at = start
			case len(line) == 1 && (near(line[0].Line.Start(), start) || near(line[0].Line.Start(), end)):
				if near(line[0].Line.Start(), start) {
					at = end
				} else {
					at = start
				}
			default:
				goto done
			}
			line = append(line, s)
		}
	done:
		if len(line) > 0 {
			r.Modes[m] = &routedata.RouteModeData{Segments: line}
		}
	}
	return r
}
func recordsOf(h vnx.Highlight, typ string) []vnx.Record {
	var out []vnx.Record
	for _, r := range h.Data {
		if r.Type == typ {
			out = append(out, r)
		}
	}
	return out
}

// noteRecordTexts is the text of each Note record in recs, in order.
func noteRecordTexts(recs []vnx.Record) []string {
	var out []string
	for _, r := range recs {
		if r.Type != typeNote {
			continue
		}
		if s, ok := r.Body["text"].(string); ok {
			out = append(out, s)
		}
	}
	return out
}
