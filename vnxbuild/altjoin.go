package vnxbuild

// Joining an option's or variant's pieces into one walk (Dave, Q-630 "join
// if possible"; the geometry of the 27 left in pieces, 2026-11-25). The
// segment runs (netBuilder.runs) join a segment only end to start, turning
// round at most a run's first segment, so two kinds of pieces that do make
// one walk stayed apart:
//
//   - pieces that meet end to end or start to start: one is read backwards;
//   - a piece that runs a short way past the point where the next leaves it,
//     or starts a short way before the point where the last one ends: an
//     overshoot, a stub or an overlap of at most maxStubM, which is cut.
//
// A walk here is a run of arcs over the merged network: the pieces are cut
// at nodes, which the merge made wherever a line end lands part-way along
// another line.

import (
	"fmt"
	"math"
	"reflect"
	"slices"

	"github.com/dave/vnx/go/pkg/merge"
	"github.com/dave/vnx/go/pkg/vnx"
)

// maxStubM is the longest overshoot, stub or overlap a join cuts (Dave,
// 2026-11-25: "up to 300 m").
const maxStubM = 300.0

// arcWalk is a walk over arcs: nodes[i] is where arcs[i] is entered, and
// nodes[len(arcs)] where the walk ends.
type arcWalk struct {
	arcs  []string
	nodes []string
}

func (w arcWalk) entry() string { return w.nodes[0] }
func (w arcWalk) exit() string  { return w.nodes[len(w.nodes)-1] }

func (w arcWalk) reversed() arcWalk {
	r := arcWalk{arcs: slices.Clone(w.arcs), nodes: slices.Clone(w.nodes)}
	slices.Reverse(r.arcs)
	slices.Reverse(r.nodes)
	return r
}

// then is w followed by v, which starts where w ends.
func (w arcWalk) then(v arcWalk) arcWalk {
	return arcWalk{arcs: append(slices.Clone(w.arcs), v.arcs...), nodes: append(slices.Clone(w.nodes), v.nodes[1:]...)}
}

// passes is w as VNX passes (§3.3.3).
func (w arcWalk) passes() []vnx.Pass {
	ps := make([]vnx.Pass, len(w.arcs))
	for i, a := range w.arcs {
		ps[i] = vnx.Pass{Arc: a}
	}
	ps[0].From = &vnx.Endpoint{Node: w.entry()}
	ps[len(ps)-1].To = &vnx.Endpoint{Node: w.exit()}
	return ps
}

// arcWalkOf is a run of steps as an arcWalk.
func (b *netBuilder) arcWalkOf(steps []step) arcWalk {
	var w arcWalk
	for _, st := range steps {
		sa := b.segments[st.seg]
		seg := arcWalk{arcs: slices.Clone(sa.arcs), nodes: slices.Clone(sa.nodes)}
		if !st.forward {
			seg = seg.reversed()
		}
		if len(w.nodes) == 0 {
			w = seg
			continue
		}
		w = w.then(seg)
	}
	return w
}

// arcLenM is arc a's length in metres, over its nodes and pips.
func (b *netBuilder) arcLenM(a string) float64 {
	arc := b.arcs[a]
	pts := append(append([]vnx.Vertex{b.nodes[arc.From]}, arc.Pips...), b.nodes[arc.To])
	m := 0.0
	for i := 1; i < len(pts); i++ {
		m += merge.HaversineMetres(pts[i-1].Lat, pts[i-1].Lon, pts[i].Lat, pts[i].Lon)
	}
	return m
}

// lenM is the length of arcs in metres.
func (b *netBuilder) lenM(arcs []string) float64 {
	m := 0.0
	for _, a := range arcs {
		m += b.arcLenM(a)
	}
	return m
}

// head and tail are w up to, and from, its node at index i.
func (w arcWalk) head(i int) arcWalk {
	return arcWalk{arcs: slices.Clone(w.arcs[:i]), nodes: slices.Clone(w.nodes[:i+1])}
}

func (w arcWalk) tail(i int) arcWalk {
	return arcWalk{arcs: slices.Clone(w.arcs[i:]), nodes: slices.Clone(w.nodes[i:])}
}

// joinNext is cur followed by p, if they make one walk: p as it is or read
// backwards from cur's end; cur read backwards when it is the first piece
// alone (first); or cur's end cut at most maxStubM back to where p starts,
// or p's start cut to where cur ends. how says which it took: "backwards",
// "cut" or "" (end to start).
func (b *netBuilder) joinNext(cur, p arcWalk, first bool, o joinOpts) (arcWalk, string, arcWalk, bool) {
	switch {
	case cur.exit() == p.entry():
		return cur.then(p), "", arcWalk{}, true
	case cur.exit() == p.exit():
		return cur.then(p.reversed()), "backwards", arcWalk{}, true
	case first && cur.entry() == p.entry():
		return cur.reversed().then(p), "backwards", arcWalk{}, true
	case first && cur.entry() == p.exit():
		return cur.reversed().then(p.reversed()), "backwards", arcWalk{}, true
	}
	for _, q := range []arcWalk{p, p.reversed()} {
		// cur runs on past where q starts: cut cur's tail.
		if i := slices.Index(cur.nodes[1:len(cur.nodes)-1], q.entry()) + 1; i > 0 && b.cuttable(cur.tail(i), cur.exit(), q, o) {
			return cur.head(i).then(q), "cut", cur.tail(i), true
		}
		// q starts before where cur ends: cut q's head.
		if i := slices.Index(q.nodes[1:len(q.nodes)-1], cur.exit()) + 1; i > 0 && b.cuttable(q.head(i), q.entry(), cur, o) {
			return cur.then(q.tail(i)), "cut", q.head(i), true
		}
	}
	return arcWalk{}, "", arcWalk{}, false
}

// cuttable is whether a join may cut part, the end of one piece out to the
// node far: it is at most maxStubM long, and it loses no trail, because
// another route already walks every arc of it (routed), or it is a dead end
// (no other arc meets far, so it is an overshoot), or every point of it
// lies within joinOverlapM of the piece kept (an overlap: the other piece
// runs along it).
func (b *netBuilder) cuttable(part arcWalk, far string, kept arcWalk, o joinOpts) bool {
	if b.lenM(part.arcs) > o.stubM {
		return false
	}
	if o.keepCut {
		return true
	}
	if !slices.ContainsFunc(part.arcs, func(a string) bool { return !o.routed[a] }) {
		return true
	}
	degree := 0
	for _, a := range b.arcs {
		if a.From == far || a.To == far {
			degree++
		}
	}
	if degree == 1 {
		return true
	}
	keptPts := b.walkPoints(kept)
	for _, p := range b.walkPoints(part) {
		if distToLineM(p, keptPts) > joinOverlapM {
			return false
		}
	}
	return true
}

// alongM is how many metres of p run within joinOverlapM of w.
func (b *netBuilder) alongM(p, w arcWalk) float64 {
	line := b.walkPoints(w)
	pts := b.walkPoints(p)
	m := 0.0
	for i := 1; i < len(pts); i++ {
		if distToLineM(pts[i-1], line) <= joinOverlapM && distToLineM(pts[i], line) <= joinOverlapM {
			m += merge.HaversineMetres(pts[i-1].Lat, pts[i-1].Lon, pts[i].Lat, pts[i].Lon)
		}
	}
	return m
}

// joinOverlapM is how near the kept piece a cut overlap must run.
const joinOverlapM = 15.0

// walkPoints is every point of w's arcs: nodes and pips.
func (b *netBuilder) walkPoints(w arcWalk) []vnx.Vertex {
	var pts []vnx.Vertex
	for _, a := range w.arcs {
		arc := b.arcs[a]
		pts = append(pts, b.nodes[arc.From])
		pts = append(pts, arc.Pips...)
		pts = append(pts, b.nodes[arc.To])
	}
	return pts
}

// distToLineM is the distance in metres from p to the polyline line, on a
// local flat projection (good to a few centimetres over a few hundred
// metres).
func distToLineM(p vnx.Vertex, line []vnx.Vertex) float64 {
	const r = 6371000.0
	k := math.Cos(p.Lat * math.Pi / 180)
	xy := func(v vnx.Vertex) (float64, float64) {
		return (v.Lon - p.Lon) * math.Pi / 180 * r * k, (v.Lat - p.Lat) * math.Pi / 180 * r
	}
	best := math.Inf(1)
	for i := 0; i+1 < len(line); i++ {
		ax, ay := xy(line[i])
		bx, by := xy(line[i+1])
		dx, dy := bx-ax, by-ay
		t := 0.0
		if l := dx*dx + dy*dy; l > 0 {
			t = max(0, min(1, -(ax*dx+ay*dy)/l))
		}
		best = min(best, math.Hypot(ax+t*dx, ay+t*dy))
	}
	if len(line) == 1 {
		x, y := xy(line[0])
		best = math.Hypot(x, y)
	}
	return best
}

// joinOpts is what one route's join may do beyond joinNext's defaults
// (Dave's rulings, 2026-11-25): go out and back over its own ground (Q-637,
// named routes only), cut a longer tail and keep it (Q-644, one route), and link two
// pieces over the regular route (Q-630 widened).
type joinOpts struct {
	routed     map[string]bool // arcs a route highlight walks already
	outAndBack bool            // the walk may go back over its own ground
	stubM      float64         // the longest stub or overlap a join cuts
	keepCut    bool            // a cut part may lose trail: it is kept as a highlight of its own (Q-644)
	regular    map[string]bool // the regular Routes' arcs, for links
}

// joinResult is a join: the walk, and how it was made.
type joinResult struct {
	w              arcWalk
	backwards, cut bool
	links          []float64 // each regular-route link's length, metres
	pieceM         float64   // the pieces' own length, metres
	cutParts       []arcWalk // the parts cut off, kept when keepCut
	outAndBack, ok bool      // outAndBack: the walk goes back over its own ground
	notObvious     string    // why a regular-route link was refused
}

// joinPieces is pieces (runs, in order) as one walk, if every next piece
// joins: directly (joinNext), or by the one shortest path over the
// regular route's arcs (linkNext). A walk that goes back over its own
// ground (an arc twice, or a piece within joinOverlapM of the walk so far
// for more than maxStubM) is an out-and-back: not joined unless o allows it.
func (b *netBuilder) joinPieces(pieces [][]step, o joinOpts) joinResult {
	var r joinResult
	r.w = b.arcWalkOf(pieces[0])
	pieceM := 0.0
	for _, p := range pieces {
		pieceM += b.lenM(b.arcWalkOf(p).arcs)
	}
	for i, p := range pieces[1:] {
		pw := b.arcWalkOf(p)
		if b.alongM(pw, r.w) > maxStubM {
			if !o.outAndBack {
				return joinResult{outAndBack: true}
			}
			r.outAndBack = true
		}
		w, how, part, ok := b.joinNext(r.w, pw, i == 0, o)
		if how == "cut" {
			r.cutParts = append(r.cutParts, part)
		}
		if !ok {
			var linkM float64
			var why string
			w, linkM, why, ok = b.linkNext(r.w, pw, i == 0, o.regular)
			if !ok {
				return joinResult{notObvious: why}
			}
			r.links = append(r.links, linkM)
		}
		r.w = w
		r.backwards = r.backwards || how == "backwards"
		r.cut = r.cut || how == "cut"
	}
	{
		seen := map[string]bool{}
		for _, a := range r.w.arcs {
			if seen[a] {
				if len(r.links) > 0 {
					return joinResult{notObvious: "the regular-route links walk an arc twice"}
				}
				if !o.outAndBack {
					return joinResult{outAndBack: true}
				}
				r.outAndBack = true
			}
			seen[a] = true
		}
	}
	linkM := 0.0
	for _, m := range r.links {
		linkM += m
	}
	if linkM > pieceM {
		return joinResult{notObvious: fmt.Sprintf("the regular-route links (%.0f m) are longer than the pieces (%.0f m)", linkM, pieceM)}
	}
	r.ok, r.pieceM = true, pieceM
	return r
}

// linkNext is cur, a path over the regular route's arcs, then p (either way
// round; cur either way round too when it is the first piece alone): the
// shortest such path, when it is the only shortest path between those two
// ends and shorter than every other way round. It returns the link's
// length, or why there is no obvious link.
func (b *netBuilder) linkNext(cur, p arcWalk, first bool, regular map[string]bool) (arcWalk, float64, string, bool) {
	type cand struct {
		from arcWalk // ends where the link starts
		to   arcWalk // starts where the link ends
		path arcWalk
		m    float64
		ties int
	}
	var cands []cand
	froms := []arcWalk{cur}
	if first {
		froms = append(froms, cur.reversed())
	}
	for _, f := range froms {
		for _, t := range []arcWalk{p, p.reversed()} {
			path, m, ties, ok := b.shortestPath(f.exit(), t.entry(), regular)
			if ok {
				cands = append(cands, cand{f, t, path, m, ties})
			}
		}
	}
	if len(cands) == 0 {
		return arcWalk{}, 0, "no path over the regular route joins them", false
	}
	slices.SortFunc(cands, func(x, y cand) int { return cmpFloat(x.m, y.m) })
	c := cands[0]
	if c.ties > 1 {
		return arcWalk{}, 0, fmt.Sprintf("%d equal shortest paths over the regular route (%.0f m)", c.ties, c.m), false
	}
	if len(cands) > 1 && cands[1].m-c.m < 1 {
		return arcWalk{}, 0, fmt.Sprintf("two ways round link them equally (%.0f m)", c.m), false
	}
	return c.from.then(c.path).then(c.to), c.m, "", true
}

func cmpFloat(x, y float64) int {
	switch {
	case x < y:
		return -1
	case x > y:
		return 1
	}
	return 0
}

// shortestPath is the shortest walk from node a to node z over the arcs in
// allowed (Dijkstra by arc length), its length, and how many walks share
// that length (within 1 m). A walk from a node to itself is empty.
func (b *netBuilder) shortestPath(a, z string, allowed map[string]bool) (arcWalk, float64, int, bool) {
	if a == z {
		return arcWalk{nodes: []string{a}}, 0, 1, true
	}
	adj := map[string][]string{}
	for k := range allowed {
		arc := b.arcs[k]
		adj[arc.From] = append(adj[arc.From], k)
		adj[arc.To] = append(adj[arc.To], k)
	}
	for _, l := range adj {
		slices.Sort(l)
	}
	dist := map[string]float64{a: 0}
	count := map[string]int{a: 1}
	prev := map[string]string{} // node -> arc it was reached by
	done := map[string]bool{}
	for {
		u, best := "", math.Inf(1)
		for k, d := range dist {
			if !done[k] && (d < best || d == best && k < u) {
				u, best = k, d
			}
		}
		if u == "" || u == z {
			break
		}
		done[u] = true
		for _, k := range adj[u] {
			arc := b.arcs[k]
			v := arc.To
			if v == u {
				v = arc.From
			}
			nd := best + b.arcLenM(k)
			old, seen := dist[v]
			switch {
			case !seen || nd < old-1:
				dist[v], count[v], prev[v] = nd, count[u], k
			case math.Abs(nd-old) <= 1:
				count[v] += count[u]
			}
		}
	}
	m, ok := dist[z]
	if !ok {
		return arcWalk{}, 0, 0, false
	}
	var arcs []string
	nodes := []string{z}
	for at := z; at != a; {
		k := prev[at]
		arc := b.arcs[k]
		if arc.From == at {
			at = arc.To
		} else {
			at = arc.From
		}
		arcs = append(arcs, k)
		nodes = append(nodes, at)
	}
	slices.Reverse(arcs)
	slices.Reverse(nodes)
	return arcWalk{arcs: arcs, nodes: nodes}, m, count[z], true
}

// sharedNode is the node arcs a and b meet at, one walk's passes in a row.
func (sb *sectionBuild) sharedNode(a, b string) (string, error) {
	x, y := sb.net.Arcs[a], sb.net.Arcs[b]
	var shared []string
	for _, k := range []string{x.From, x.To} {
		if (k == y.From || k == y.To) && !slices.Contains(shared, k) {
			shared = append(shared, k)
		}
	}
	if len(shared) != 1 {
		return "", fmt.Errorf("arcs %q and %q meet at %d nodes, want 1", a, b, len(shared))
	}
	return shared[0], nil
}

// pruneUnrouted drops the arcs the joins cut off (a dead-end stub, an
// overlap, a duplicate piece: sb.cutArcs) from the network: every highlight
// that walks one loses it from the start or end of its walk, and a node no
// arc touches goes too. A cut arc a route still walks, a cut arc inside
// another highlight's walk (cutting it would split that highlight), or a
// highlight that walks only cut arcs (it would be lost, with any note on
// it) is an error. It returns how many arcs it dropped. Any other arc with
// no route stays: networkMapKey fails on it.
func (sb *sectionBuild) pruneUnrouted() (int, error) {
	n := &sb.net
	routed := map[string]bool{}
	for _, h := range n.Highlights {
		if slices.ContainsFunc(h.Data, func(r vnx.Record) bool { return slices.Contains(routeClasses, r.Type) }) {
			for _, p := range h.Walk {
				routed[p.Arc] = true
			}
		}
	}
	// Only the arcs the joins cut off or dropped as a duplicate piece
	// (sb.cutArcs) leave the network; any other arc with no route stays
	// for networkMapKey to refuse. Each of them must have lost its route.
	drop := map[string]bool{}
	for a := range sb.cutArcs {
		if routed[a] {
			return 0, fmt.Errorf("%s: arc %q was cut from a route, but a route still walks it", n.Name, a)
		}
		if _, ok := n.Arcs[a]; !ok {
			return 0, fmt.Errorf("%s: arc %q was cut from a route, but the network has no such arc", n.Name, a)
		}
		drop[a] = true
	}
	if len(drop) == 0 {
		return 0, nil
	}
	var kept []vnx.Highlight
	for _, h := range n.Highlights {
		if !slices.ContainsFunc(h.Walk, func(p vnx.Pass) bool { return drop[p.Arc] }) {
			kept = append(kept, h)
			continue
		}
		ps := h.Walk
		lo, hi := 0, len(ps)
		for lo < hi && drop[ps[lo].Arc] {
			lo++
		}
		for hi > lo && drop[ps[hi-1].Arc] {
			hi--
		}
		if slices.ContainsFunc(ps[lo:hi], func(p vnx.Pass) bool { return drop[p.Arc] }) {
			return 0, fmt.Errorf("%s: highlight %q walks a cut stub inside its walk", n.Name, h.Name)
		}
		if lo == hi {
			// On a duplicate piece's arcs alone, a highlight with the same
			// records on the piece kept is its twin, and goes with it.
			twin := !slices.ContainsFunc(ps, func(p vnx.Pass) bool { return !sb.dupArcs[p.Arc] }) &&
				slices.ContainsFunc(n.Highlights, func(o vnx.Highlight) bool {
					return !slices.ContainsFunc(o.Walk, func(p vnx.Pass) bool { return drop[p.Arc] }) &&
						reflect.DeepEqual(o.Data, h.Data)
				})
			if !twin {
				return 0, fmt.Errorf("%s: highlight %q walks only arcs a join cut off: it would be lost", n.Name, h.Name)
			}
			continue
		}
		walk := slices.Clone(ps[lo:hi])
		if lo > 0 {
			k, err := sb.sharedNode(ps[lo-1].Arc, ps[lo].Arc)
			if err != nil {
				return 0, fmt.Errorf("%s: highlight %q: %w", n.Name, h.Name, err)
			}
			walk[0].From = &vnx.Endpoint{Node: k}
		}
		if hi < len(ps) {
			k, err := sb.sharedNode(ps[hi-1].Arc, ps[hi].Arc)
			if err != nil {
				return 0, fmt.Errorf("%s: highlight %q: %w", n.Name, h.Name, err)
			}
			walk[len(walk)-1].To = &vnx.Endpoint{Node: k}
		}
		h.Walk = walk
		kept = append(kept, h)
	}
	n.Highlights = kept
	for a := range drop {
		delete(n.Arcs, a)
	}
	used := map[string]bool{}
	for _, a := range n.Arcs {
		used[a.From], used[a.To] = true, true
	}
	for k := range n.Nodes {
		if !used[k] {
			delete(n.Nodes, k)
		}
	}
	return len(drop), nil
}
