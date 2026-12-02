package vnxbuild

import (
	"fmt"
	"slices"
	"strings"

	"github.com/dave/gpt/globals"
	"github.com/dave/vnx/go/pkg/vnx"
)

// The Used by values: who travels a stretch.
const (
	usedHikers      = "hikers"
	usedPackrafters = "packrafters"
	usedBoth        = "both"
)

// arcModes is, for each arc of the section's network, whether a hiking line
// and whether a packrafting line walks it. A line is a mode's segments of
// one route (routedata's per-mode Segments): the regular route's hiking
// line is RR and RH, its packrafting line RR and RP; an option's hiking
// line OH, its packrafting line OH and OP. The hiking alternatives are left
// out: their RH segments are in the regular hiking line already.
func (sb *sectionBuild) arcModes() (map[string][2]bool, error) {
	out := map[string][2]bool{}
	for _, rk := range sb.section.RouteKeys {
		if rk.Alternatives {
			continue
		}
		r := sb.section.Routes[rk]
		for m, md := range r.Modes {
			if m != globals.HIKE && m != globals.RAFT {
				return nil, fmt.Errorf("%s: route %+v has mode %d", sb.net.Name, rk, m)
			}
			for _, s := range md.Segments {
				sa, ok := sb.b.segments[s]
				if !ok {
					return nil, fmt.Errorf("%s: segment %q was never merged", sb.net.Name, s.Raw)
				}
				for _, a := range sa.arcs {
					v := out[a]
					v[m] = true
					out[a] = v
				}
			}
		}
	}
	return out, nil
}

// usedByOf is an arc's Used by value.
func usedByOf(m [2]bool) (string, error) {
	switch {
	case m[globals.HIKE] && m[globals.RAFT]:
		return usedBoth, nil
	case m[globals.HIKE]:
		return usedHikers, nil
	case m[globals.RAFT]:
		return usedPackrafters, nil
	}
	return "", fmt.Errorf("no line walks it")
}

// addUsedBy writes the Used by highlights: after the merge, each arc of the
// network is Hikers, Packrafters or Both by the lines that walk it, and one
// highlight walks each chain of arcs with one value that meet end to end at
// nodes no third arc meets, each arc in one highlight only. Arcs are taken
// in id order, so a build is the same each time. An arc no line walks is an
// error: every arc is some segment's.
func (sb *sectionBuild) addUsedBy(st *Stats) error {
	modes, err := sb.arcModes()
	if err != nil {
		return err
	}
	value := map[string]string{}
	at := map[string][]string{} // the arcs at each node
	var ids []string
	for k, a := range sb.net.Arcs {
		v, err := usedByOf(modes[k])
		if err != nil {
			return fmt.Errorf("%s: arc %q: %w", sb.net.Name, k, err)
		}
		value[k] = v
		at[a.From] = append(at[a.From], k)
		at[a.To] = append(at[a.To], k)
		ids = append(ids, k)
	}
	slices.SortFunc(ids, func(x, y string) int { return cmpArcKey(x, y) })
	done := map[string]bool{}
	// next is the arc that continues a chain through node n from arc a:
	// the one other arc at n, when it has a's value and is not taken.
	next := func(a, n string) string {
		if len(at[n]) != 2 {
			return ""
		}
		o := at[n][0]
		if o == a {
			o = at[n][1]
		}
		if o == a || done[o] || value[o] != value[a] {
			return ""
		}
		return o
	}
	other := func(a, n string) string {
		arc := sb.net.Arcs[a]
		if arc.From == n {
			return arc.To
		}
		return arc.From
	}
	for _, k := range ids {
		if done[k] {
			continue
		}
		done[k] = true
		arc := sb.net.Arcs[k]
		arcs, nodes := []string{k}, []string{arc.From, arc.To}
		// Forward from To, then back from From.
		for a, n := k, arc.To; ; {
			o := next(a, n)
			if o == "" {
				break
			}
			done[o] = true
			n = other(o, n)
			arcs, nodes = append(arcs, o), append(nodes, n)
			a = o
		}
		for a, n := k, arc.From; ; {
			o := next(a, n)
			if o == "" {
				break
			}
			done[o] = true
			n = other(o, n)
			arcs, nodes = append([]string{o}, arcs...), append([]string{n}, nodes...)
			a = o
		}
		ps := make([]vnx.Pass, len(arcs))
		for i, a := range arcs {
			ps[i] = vnx.Pass{Arc: a}
		}
		ps[0].From = &vnx.Endpoint{Node: nodes[0]}
		ps[len(ps)-1].To = &vnx.Endpoint{Node: nodes[len(nodes)-1]}
		v := value[k]
		sb.net.Highlights = append(sb.net.Highlights, vnx.Highlight{Walk: ps,
			Data: []vnx.Record{rec(gptUsedByType, map[string]any{"used_by": v})}})
		st.Highlights["used by"]++
		st.UsedByArcs[v] += len(arcs)
	}
	return nil
}

// cmpArcKey orders arc keys "a1", "a2", ..., "a10" by their number.
func cmpArcKey(x, y string) int {
	if len(x) != len(y) {
		return len(x) - len(y)
	}
	return strings.Compare(x, y)
}
