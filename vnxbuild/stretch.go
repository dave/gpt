package vnxbuild

import (
	"container/heap"
	"fmt"
	"math"
	"slices"
	"sort"

	"github.com/dave/vnx/go/pkg/merge"
	"github.com/dave/vnx/go/pkg/vnx"
)

// A note about the trail between two places becomes a highlight over that
// stretch: a walk from the first place to the second, starting and ending
// part-way along an arc where the places stand (VNX §3.3.3: a first pass may
// start at a position, and the last may end at one).

// maxStretchM is the longest stretch a note becomes a highlight over; a note
// whose places are further apart is pinned to its first place instead.
const maxStretchM = 40000

type arcLine struct {
	key      string
	from, to string
	pts      []vnx.Vertex
	cum      []float64 // the distance from the arc's start to each point
}

func (a *arcLine) length() float64 { return a.cum[len(a.cum)-1] }

type arcPos struct {
	arc   *arcLine
	along float64
	at    vnx.LonLat
	off   float64 // how far the place is from the arc
}

type stretchIndex struct {
	arcs []*arcLine
	adj  map[string][]*arcLine
}

func newStretchIndex(n *vnx.Network) *stretchIndex {
	x := &stretchIndex{adj: map[string][]*arcLine{}}
	keys := make([]string, 0, len(n.Arcs))
	for k := range n.Arcs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		a := n.Arcs[k]
		pts := append([]vnx.Vertex{n.Nodes[a.From]}, a.Pips...)
		pts = append(pts, n.Nodes[a.To])
		l := &arcLine{key: k, from: a.From, to: a.To, pts: pts, cum: make([]float64, len(pts))}
		for i := 1; i < len(pts); i++ {
			l.cum[i] = l.cum[i-1] + merge.HaversineMetres(pts[i-1].Lat, pts[i-1].Lon, pts[i].Lat, pts[i].Lon)
		}
		x.arcs = append(x.arcs, l)
		x.adj[a.From] = append(x.adj[a.From], l)
		x.adj[a.To] = append(x.adj[a.To], l)
	}
	return x
}

// nearest is the position on the network nearest to a place. Segments are
// short, so a flat projection per segment is close enough.
func (x *stretchIndex) nearest(lat, lon float64) arcPos {
	best := arcPos{off: math.Inf(1)}
	k := math.Cos(lat * math.Pi / 180)
	for _, a := range x.arcs {
		for i := 1; i < len(a.pts); i++ {
			p, q := a.pts[i-1], a.pts[i]
			dx, dy := (q.Lon-p.Lon)*k, q.Lat-p.Lat
			t := 0.0
			if l2 := dx*dx + dy*dy; l2 > 0 {
				t = math.Max(0, math.Min(1, ((lon-p.Lon)*k*dx+(lat-p.Lat)*dy)/l2))
			}
			at := vnx.LonLat{Lon: p.Lon + (q.Lon-p.Lon)*t, Lat: p.Lat + (q.Lat-p.Lat)*t}
			if d := merge.HaversineMetres(lat, lon, at.Lat, at.Lon); d < best.off {
				best = arcPos{arc: a, along: a.cum[i-1] + t*(a.cum[i]-a.cum[i-1]), at: at, off: d}
			}
		}
	}
	return best
}

// maxOffTrailM is how far from the trail a stretch's place may be.
const maxOffTrailM = 500

// minStretchM is the shortest stretch: two places nearer than this along the
// trail are one spot.
const minStretchM = 50

// noStretch is why no stretch joins two places: kind is the cause, for the
// placement error's kind; detail says it with the numbers.
type noStretch struct {
	kind, detail string
}

// The causes of noStretch.
const (
	noStretchOffTrail   = "no stretch: a place off the trail"
	noStretchOneSpot    = "no stretch: one spot"
	noStretchTooLong    = "no stretch: over 40 km"
	noStretchDoubleBack = "no stretch: doubles back"
)

// walk is the stretch from one place to another, and its length, or why there
// is none: a place more than maxOffTrailM from the trail, the two at one spot,
// no walk of at most maxStretchM, or a shortest walk that runs back over the
// arc it starts or ends on.
func (x *stretchIndex) walk(aLat, aLon, bLat, bLon float64) ([]vnx.Pass, float64, *noStretch) {
	a, b := x.nearest(aLat, aLon), x.nearest(bLat, bLon)
	if a.arc == nil || b.arc == nil {
		return nil, 0, &noStretch{noStretchOffTrail, "the section has no trail"}
	}
	for i, p := range []arcPos{a, b} {
		if p.off > maxOffTrailM {
			which := [2]string{"first", "last"}[i]
			return nil, 0, &noStretch{noStretchOffTrail,
				fmt.Sprintf("its %s place is %.1f km from the trail (at most %.1f km)", which, p.off/1000, maxOffTrailM/1000.0)}
		}
	}
	if a.arc == b.arc {
		if a.along > b.along {
			a, b = b, a
		}
		if d := b.along - a.along; d < minStretchM {
			return nil, 0, &noStretch{noStretchOneSpot,
				fmt.Sprintf("its first and last places are %.0f m apart on the trail (at least %d m)", d, minStretchM)}
		} else if d > maxStretchM {
			return nil, 0, &noStretch{noStretchTooLong,
				fmt.Sprintf("its first and last places are %.1f km apart on one arc (at most %d km)", d/1000, maxStretchM/1000)}
		}
		return []vnx.Pass{{Arc: a.arc.key, From: &vnx.Endpoint{At: &a.at}, To: &vnx.Endpoint{At: &b.at}}}, b.along - a.along, nil
	}
	type end struct {
		node string
		part float64
	}
	aEnds := []end{{a.arc.from, a.along}, {a.arc.to, a.arc.length() - a.along}}
	bEnds := []end{{b.arc.from, b.along}, {b.arc.to, b.arc.length() - b.along}}
	// A path over the arc either place is on doubles back, so it is never
	// the stretch: an equal or longer one without it is (#1101 /prep: a
	// place on an arc's end node tied with the path out along that arc).
	bestLen, backLen := math.Inf(1), math.Inf(1)
	var bestA, bestB end
	var bestPath []*arcLine
	for _, ea := range aEnds {
		dist, prev := x.dijkstra(ea.node, maxStretchM)
		for _, eb := range bEnds {
			d, ok := dist[eb.node]
			if !ok {
				continue
			}
			total := ea.part + d + eb.part
			path := pathTo(prev, eb.node)
			if slices.ContainsFunc(path, func(l *arcLine) bool { return l == a.arc || l == b.arc }) {
				backLen = math.Min(backLen, total)
				continue
			}
			if total < bestLen {
				bestLen, bestA, bestB, bestPath = total, ea, eb, path
			}
		}
	}
	if math.IsInf(bestLen, 1) && !math.IsInf(backLen, 1) && backLen <= maxStretchM {
		return nil, 0, &noStretch{noStretchDoubleBack,
			fmt.Sprintf("the shortest stretch (%.1f km) runs back over the arc it starts or ends on", backLen/1000)}
	}
	if math.IsInf(bestLen, 1) || bestLen > maxStretchM {
		return nil, 0, &noStretch{noStretchTooLong,
			fmt.Sprintf("no stretch of at most %d km on the trail joins its first and last places", maxStretchM/1000)}
	}
	passes := []vnx.Pass{{Arc: a.arc.key, From: &vnx.Endpoint{At: &a.at}, To: &vnx.Endpoint{Node: bestA.node}}}
	for _, l := range bestPath {
		passes = append(passes, vnx.Pass{Arc: l.key})
	}
	passes = append(passes, vnx.Pass{Arc: b.arc.key, To: &vnx.Endpoint{At: &b.at}})
	_ = bestB
	return passes, bestLen, nil
}

type step2 struct {
	arc  *arcLine
	from string
}

// dijkstra is the distance from start to every node within limit, and the
// arc each was reached by.
func (x *stretchIndex) dijkstra(start string, limit float64) (map[string]float64, map[string]step2) {
	dist := map[string]float64{start: 0}
	prev := map[string]step2{}
	q := &nodeQueue{{start, 0}}
	for q.Len() > 0 {
		it := heap.Pop(q).(nodeItem)
		if it.d > dist[it.node] {
			continue
		}
		for _, l := range x.adj[it.node] {
			other := l.to
			if other == it.node {
				other = l.from
			}
			nd := it.d + l.length()
			if nd > limit {
				continue
			}
			if d, ok := dist[other]; !ok || nd < d {
				dist[other] = nd
				prev[other] = step2{l, it.node}
				heap.Push(q, nodeItem{other, nd})
			}
		}
	}
	return dist, prev
}

func pathTo(prev map[string]step2, node string) []*arcLine {
	var out []*arcLine
	for {
		s, ok := prev[node]
		if !ok {
			break
		}
		out = append([]*arcLine{s.arc}, out...)
		node = s.from
	}
	return out
}

type nodeItem struct {
	node string
	d    float64
}

type nodeQueue []nodeItem

func (q nodeQueue) Len() int { return len(q) }
func (q nodeQueue) Less(i, j int) bool {
	return q[i].d < q[j].d || q[i].d == q[j].d && q[i].node < q[j].node
}
func (q nodeQueue) Swap(i, j int) { q[i], q[j] = q[j], q[i] }
func (q *nodeQueue) Push(x any)   { *q = append(*q, x.(nodeItem)) }
func (q *nodeQueue) Pop() any     { o := *q; it := o[len(o)-1]; *q = o[:len(o)-1]; return it }
