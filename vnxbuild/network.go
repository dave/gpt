package vnxbuild

import (
	"context"
	"fmt"
	"math"
	"slices"

	"github.com/dave/gpt/routedata"
	"github.com/dave/vnx/go/pkg/merge"
	"github.com/dave/vnx/go/pkg/vnx"
)

// A section's network is built with vnx merge (Dave, 2026-12-02): each
// segment is one leg merged into the section's canon with merge.AddLeg, which
// joins it to the lines already there (an end within 15 m of a node lands on
// it, a line that runs along another shares its arcs, an end part-way along
// a line cuts that line). The canon keeps each segment's walk on live arcs
// (walkCanon). Then the cross-section pass (crossJoin) joins the line ends
// that one section's merge left loose onto another section's line, and the
// canon is turned into a vnx.Network (convert), whose arcs the highlights
// walk.

// netBuilder is one section's network as vnx keys, for the highlight walks.
type netBuilder struct {
	nodes    map[string]vnx.Vertex
	arcs     map[string]vnx.Arc
	segments map[*routedata.Segment]*segArcs
}

// segArcs is one segment's walk over the network, in the segment's own
// direction: nodes[i] is where arcs[i] is entered, the last node where the
// segment ends.
type segArcs struct {
	start, end string
	arcs       []string
	nodes      []string
}

func nodeKey(id merge.NodeID) string { return fmt.Sprintf("n%d", id) }
func arcKey(id merge.ArcID) string   { return fmt.Sprintf("a%d", id) }

// legPoints is a segment's line as a merge leg. Every point has a height:
// routedata's scan looked each one up (Heights fails on a missing one).
func legPoints(s *routedata.Segment) ([]merge.Point, error) {
	if len(s.Line) < 2 {
		return nil, fmt.Errorf("segment %q has %d points, need at least 2", s.Raw, len(s.Line))
	}
	pts := make([]merge.Point, len(s.Line))
	for i, p := range s.Line {
		if math.IsNaN(p.Ele) {
			return nil, fmt.Errorf("segment %q: point %d (%v,%v) has no height", s.Raw, i, p.Lat, p.Lon)
		}
		e := p.Ele
		pts[i] = merge.Point{Lat: p.Lat, Lon: p.Lon, Ele: &e}
	}
	return pts, nil
}

// addSegment merges one segment into the section's canon, once: a segment
// two routes share (the hiking alternatives re-use the regular route's RH
// segments) is one leg.
func (sb *sectionBuild) addSegment(ctx context.Context, s *routedata.Segment, fill func(context.Context, []merge.Point) error) error {
	if _, ok := sb.segIDs[s]; ok {
		return nil
	}
	pts, err := legPoints(s)
	if err != nil {
		return err
	}
	res, err := merge.AddLeg(ctx, sb.canon, pts, merge.LegOptions{FillElevation: fill, Label: s.Raw})
	if err != nil {
		return fmt.Errorf("merging segment %q: %w", s.Raw, err)
	}
	id := len(sb.segs)
	if err := sb.canon.keep(id, res.Pieces); err != nil {
		return fmt.Errorf("segment %q: %w", s.Raw, err)
	}
	sb.segIDs[s] = id
	sb.segs = append(sb.segs, s)
	return nil
}

// convert turns the section's canon into its vnx.Network nodes and arcs, and
// each segment's walk into vnx keys.
func (sb *sectionBuild) convert(ctx context.Context) error {
	snap, err := sb.canon.Snapshot()
	if err != nil {
		return err
	}
	b := &netBuilder{nodes: map[string]vnx.Vertex{}, arcs: map[string]vnx.Arc{}, segments: map[*routedata.Segment]*segArcs{}}
	for _, n := range snap.Nodes {
		if n.Ele == nil {
			return fmt.Errorf("node %d at %v,%v has no height", n.ID, n.Lat, n.Lon)
		}
		e := *n.Ele
		b.nodes[nodeKey(n.ID)] = vnx.Vertex{Lon: n.Lon, Lat: n.Lat, Ele: &e}
	}
	for _, a := range snap.Arcs {
		pips := make([]vnx.Vertex, len(a.Polyline))
		for i, p := range a.Polyline {
			if math.IsNaN(p.Ele) {
				return fmt.Errorf("arc %d: pip %d at %v,%v has no height", a.ID, i, p.Lat, p.Lon)
			}
			e := p.Ele
			pips[i] = vnx.Vertex{Lon: p.Lon, Lat: p.Lat, Ele: &e}
		}
		b.arcs[arcKey(a.ID)] = vnx.Arc{From: nodeKey(a.StartNodeID), To: nodeKey(a.EndNodeID), Pips: pips}
	}
	for _, s := range sb.segs {
		id := sb.segIDs[s]
		nodes, err := sb.canon.walkNodes(ctx, id)
		if err != nil {
			return fmt.Errorf("segment %q: %w", s.Raw, err)
		}
		sa := &segArcs{}
		for _, n := range nodes {
			sa.nodes = append(sa.nodes, nodeKey(n))
		}
		for _, st := range sb.canon.walks[id] {
			sa.arcs = append(sa.arcs, arcKey(st.arc))
		}
		sa.start, sa.end = sa.nodes[0], sa.nodes[len(sa.nodes)-1]
		b.segments[s] = sa
	}
	sb.b = b
	sb.net.Nodes, sb.net.Arcs = b.nodes, b.arcs
	return nil
}

// boxAround is the box reaching r metres from (lat, lon).
func boxAround(lat, lon, r float64) merge.Bounds {
	dLat := r / merge.MetresPerDeg
	dLon := dLat / math.Cos(lat*math.Pi/180)
	return merge.Bounds{MinLat: lat - dLat, MinLon: lon - dLon, MaxLat: lat + dLat, MaxLon: lon + dLon}
}

// tickM is one microdegree of latitude in metres: an end this near another
// network's node already touches it.
var tickM = merge.HaversineMetres(0, 0, 1e-6, 0)

// joinCounts is what the cross-section pass did.
type joinCounts struct {
	Cross   int // loose ends joined onto another section's node or line
	Cuts    int // other sections' lines cut at a joint
	Touched int // loose ends already on another section's node
}

// crossJoin is the joins between sections (Dave, Q-143: networks stay
// apart). Each section's merge joined its own lines; a line end it left
// loose (a node only one arc meets) that lies within merge.EndpointWarpRadiusM
// of another section's geometry joins it: onto the other section's nearest
// node in reach, else the other section's nearest line in reach is cut there
// (SplitArc, so the walks over it stay live) and the end moves onto the cut.
// Both networks then have a node at one coordinate with one height, where
// the router joins them. The order is fixed (sections in order, ends by node
// id, other sections in order, arcs by id), so a build is the same each time.
func crossJoin(ctx context.Context, sbs []*sectionBuild) (joinCounts, error) {
	var c joinCounts
	r := merge.EndpointWarpRadiusM
	for i, sb := range sbs {
		snap, err := sb.canon.Snapshot()
		if err != nil {
			return c, err
		}
		degree := map[merge.NodeID]int{}
		for _, a := range snap.Arcs {
			degree[a.StartNodeID]++
			degree[a.EndNodeID]++
		}
		nodes := slices.Clone(snap.Nodes)
		slices.SortFunc(nodes, func(x, y merge.Node) int { return int(x.ID - y.ID) })
		for _, end := range nodes {
			if degree[end.ID] != 1 {
				continue
			}
			type target struct {
				net  int
				node *merge.Node
				arc  merge.ArcID
				proj merge.CanonWalkProjection
				d    float64
			}
			var best *target
			box := boxAround(end.Lat, end.Lon, r)
			for j, other := range sbs {
				if j == i {
					continue
				}
				ns, err := other.canon.NodesInBox(ctx, box)
				if err != nil {
					return c, err
				}
				for _, n := range ns {
					d := merge.HaversineMetres(end.Lat, end.Lon, n.Lat, n.Lon)
					if d <= r && (best == nil || d < best.d) {
						best = &target{net: j, node: &n, d: d}
					}
				}
			}
			if best == nil {
				for j, other := range sbs {
					if j == i {
						continue
					}
					arcs, err := other.canon.ArcsNearPoint(ctx, box)
					if err != nil {
						return c, err
					}
					for _, a := range arcs {
						p, err := merge.ProjectProbeOntoWalk(a.Vertices, end.Lat, end.Lon)
						if err == merge.ErrWalkHasNoLength {
							return c, fmt.Errorf("%s: arc %d has no length", other.net.Name, a.ID)
						} else if err != nil {
							return c, fmt.Errorf("%s: arc %d: %w", other.net.Name, a.ID, err)
						}
						if p.DistM <= r && (best == nil || p.DistM < best.d) {
							best = &target{net: j, arc: a.ID, proj: p, d: p.DistM}
						}
					}
				}
			}
			if best == nil {
				continue
			}
			other := sbs[best.net]
			var joint merge.Node
			if best.node != nil {
				if best.d <= tickM && best.node.Lat == end.Lat && best.node.Lon == end.Lon {
					c.Touched++
					continue
				}
				n, _, err := other.canon.Node(ctx, best.node.ID)
				if err != nil {
					return c, err
				}
				joint = n
			} else {
				arc, err := other.canon.Arc(ctx, best.arc)
				if err != nil {
					return c, err
				}
				a, _, err := other.canon.Node(ctx, arc.StartNodeID)
				if err != nil {
					return c, err
				}
				z, _, err := other.canon.Node(ctx, arc.EndNodeID)
				if err != nil {
					return c, err
				}
				total := best.proj.PriorLenM + best.proj.NextLenM
				if total <= 0 {
					return c, fmt.Errorf("%s: arc %d has no length", other.net.Name, best.arc)
				}
				split := merge.SplitPolylineAtFraction(a, z, arc.Polyline, best.proj.PriorLenM/total)
				ids, err := other.canon.SplitArc(ctx, best.arc, split)
				if err != nil {
					return c, fmt.Errorf("%s: cutting arc %d for %s's end at %v,%v: %w", other.net.Name, best.arc, sb.net.Name, end.Lat, end.Lon, err)
				}
				joint, _, err = other.canon.Node(ctx, ids.Node)
				if err != nil {
					return c, err
				}
				c.Cuts++
			}
			if joint.Ele == nil {
				return c, fmt.Errorf("%s: the joint at %v,%v has no height", other.net.Name, joint.Lat, joint.Lon)
			}
			if err := sb.canon.moveNode(end.ID, joint.Lat, joint.Lon, *joint.Ele); err != nil {
				return c, fmt.Errorf("%s: moving the end at %v,%v onto %s: %w", sb.net.Name, end.Lat, end.Lon, other.net.Name, err)
			}
			c.Cross++
		}
	}
	return c, nil
}

// moveNode puts node id at (lat, lon, ele), and recomputes the stats and
// bounds of each arc that meets it. The canon has no write for it, so the
// canon is rebuilt from its snapshot; the walks stay as they are (no arc id
// changes).
func (c *walkCanon) moveNode(id merge.NodeID, lat, lon, ele float64) error {
	snap, err := c.Snapshot()
	if err != nil {
		return err
	}
	byID := map[merge.NodeID]merge.Node{}
	found := false
	for i, n := range snap.Nodes {
		if n.ID == id {
			e := ele
			snap.Nodes[i] = merge.Node{ID: id, Lat: lat, Lon: lon, Ele: &e}
			found = true
		}
		byID[snap.Nodes[i].ID] = snap.Nodes[i]
	}
	if !found {
		return fmt.Errorf("no node %d", id)
	}
	for i, a := range snap.Arcs {
		if a.StartNodeID != id && a.EndNodeID != id {
			continue
		}
		snap.Arcs[i].Stats, snap.Arcs[i].Bounds = merge.ArcWalkStatsAndBounds(byID[a.StartNodeID], byID[a.EndNodeID], a.Polyline)
	}
	mc, err := merge.NewMemCanon(snap)
	if err != nil {
		return err
	}
	c.MemCanon = mc
	return nil
}
