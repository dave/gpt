package vnxbuild

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dave/gpt/geo"
	"github.com/dave/gpt/kml"
	"github.com/dave/vnx/go/pkg/merge"
	"github.com/dave/vnx/go/pkg/vnx"
)

// fakeHeights gives every point a height from its position, with no network.
type fakeHeights struct{ calls int }

func (f *fakeHeights) GetElevation(_ *http.Client, lat, lon float64) (float64, error) {
	f.calls++
	return 500 + (lon+72)*10000 + (lat+45)*1000, nil
}

// withZero puts a zero-length segment (two points at one place, as the KMZ
// has) between GPT01's two regular segments.
var withZero bool

// regular1 is GPT01's regular segments.
func regular1() []*kml.Placemark {
	ps := []*kml.Placemark{seg("RR-TL {a} [b]", line(-45, -72, -45, -71.99, 8))}
	if withZero {
		// One at one place, and one 12 m long run back along the line.
		ps = append(ps, seg("RR-TL-V {a} [b]", line(-45, -71.99, -45, -71.99, 1)),
			seg("RR-TL-A {a} [b]", line(-45, -71.99015, -45, -71.99, 1)))
	}
	return append(ps, seg("RR-MR {a} [b]", line(-45, -71.99, -45, -71.98, 8)))
}

// shift moves seg's lines east, for fixtureKMZ.
var shift float64

// line is n+1 points from (lat0, lon0) to (lat1, lon1).
func line(lat0, lon0, lat1, lon1 float64, n int) geo.Line {
	var l geo.Line
	for i := 0; i <= n; i++ {
		f := float64(i) / float64(n)
		l = append(l, geo.Pos{Lat: lat0 + (lat1-lat0)*f, Lon: lon0 + (lon1-lon0)*f})
	}
	return l
}

func point(name string, lat, lon float64) *kml.Placemark {
	return &kml.Placemark{Name: name, Point: &kml.Point{Coordinates: fmt.Sprintf("%v,%v,0", lon+shift, lat)}}
}

func seg(name string, l geo.Line) *kml.Placemark {
	for i := range l {
		l[i].Lon += shift
	}
	return &kml.Placemark{Name: name, LineString: &kml.LineString{Coordinates: kml.LineCoordinates(l)}}
}

// fixtureKMZ writes a made-up KMZ of two sections, moved dLon degrees east
// (routedata caches each height by position for the whole process, so a test
// that needs fresh lookups moves the KMZ):
//
//   - GPT01: a regular route of two segments running east (TL then MR), and
//     Option 1, which leaves the first segment part-way along and runs north.
//   - GPT02: a regular route that starts 4.7 m east of GPT01's option line
//     and runs east: a join between sections.
func fixtureKMZ(t *testing.T, dLon float64) string {
	t.Helper()
	shift = dLon
	defer func() { shift = 0 }()
	sec1 := "GPT01 (Alpha)"
	sec2 := "GPT02 (Beta)"
	root := kml.Root{Document: kml.Document{Folders: []*kml.Folder{{
		Name: "GPT Master",
		Folders: []*kml.Folder{
			{Name: "Tracks", Folders: []*kml.Folder{
				{Name: "Regular Tracks", Folders: []*kml.Folder{
					{Name: sec1, Placemarks: regular1()},
					{Name: sec2, Placemarks: []*kml.Placemark{
						seg("RR-TL {a} [b]", line(-44.9975, -71.99494, -44.9975, -71.985, 6)),
					}},
				}},
				{Name: "Optional Tracks", Folders: []*kml.Folder{
					{Name: sec1, Folders: []*kml.Folder{
						{Name: "Option 1 (Lake)", Folders: []*kml.Folder{
							{Name: "(Lake path)", Placemarks: []*kml.Placemark{
								seg("OH-TL {a} [b]", line(-45, -71.995, -44.995, -71.995, 5)),
							}},
						}},
					}},
				}},
			}},
			{Name: "Points", Folders: []*kml.Folder{
				{Name: "Waypoints by Section", Folders: []*kml.Folder{
					{Name: sec1, Placemarks: []*kml.Placemark{point("Camp {A} [0.4/850] (Lake)-", -45.0001, -71.995)}},
				}},
				{Name: "Resupply Locations", Placemarks: []*kml.Placemark{point("Villa Uno {01}", -45.001, -71.99)}},
			}},
		},
	}}}}
	path := filepath.Join(t.TempDir(), "fixture.kmz")
	if err := root.Save(path); err != nil {
		t.Fatal(err)
	}
	return path
}

func emptyRulings() Rulings {
	return Rulings{PiecesKept: map[string]bool{}, KeptTails: map[string]float64{}, RegularBranches: map[string]map[string]string{}}
}

// The made-up KMZ builds end to end with the heights faked, and the file it writes
// reads back.
func TestBuildFixtureKMZ(t *testing.T) {
	src := &fakeHeights{}
	path := fixtureKMZ(t, 0)
	doc, st, err := Build(context.Background(), Options{Input: path, Heights: NewHeights(src), Rulings: emptyRulings()})
	if err != nil {
		t.Fatal(err)
	}
	if src.calls == 0 {
		t.Error("the height source was never asked for a height")
	}
	if st.Networks != 2 || len(doc.Networks) != 2 {
		t.Fatalf("%d networks, want 2", st.Networks)
	}
	if len(st.SHA256) != 64 {
		t.Errorf("sha-256 %q", st.SHA256)
	}
	if st.Source != "fixture.kmz" {
		t.Errorf("source %q, want fixture.kmz", st.Source)
	}
	// The file carries no application key of the builder's own: only the
	// data types, the rule sets and the Display options value.
	for _, k := range doc.AppKeys {
		if k.Key != datatypesKey && k.Key != rulesetsKey && k.Key != valuesKey {
			t.Errorf("app key %q, want only %s, %s and %s", k.Key, datatypesKey, rulesetsKey, valuesKey)
		}
	}
	if _, ok := doc.GetAppKey(valuesKey); !ok {
		t.Errorf("no %s key", valuesKey)
	}
	// GPT01: the option's start cut the first segment, so the regular route
	// walks three arcs; the option walks its own one (or two, if the
	// cross-section join cut it).
	n1 := doc.Networks[0]
	routes := 0
	for _, h := range n1.Highlights {
		if slices.ContainsFunc(h.Data, func(r vnx.Record) bool { return slices.Contains(routeClasses, r.Type) }) {
			routes++
		}
		if _, err := vnx.WalkLegs(n1.Nodes, n1.Arcs, h.Walk); err != nil {
			t.Errorf("%s: highlight %q: %v", n1.Name, h.Name, err)
		}
	}
	if routes != 2 {
		t.Errorf("GPT01 has %d route highlights, want 2 (the regular route and Option 1)", routes)
	}
	if st.Highlights["terrain"] < 2 {
		t.Errorf("%d terrain highlights, want at least 2", st.Highlights["terrain"])
	}
	for _, n := range doc.Networks {
		for k, v := range n.Nodes {
			if v.Ele == nil {
				t.Errorf("%s: node %s has no height", n.Name, k)
			}
		}
	}
	// The section point, the library town, the data types, the rule
	// sets and each network's map key.
	if len(n1.Points) != 1 || n1.Points[0].Name != "Camp (Lake)" {
		t.Errorf("GPT01 points %+v, want the one camp", n1.Points)
	} else if !slices.ContainsFunc(n1.Points[0].Data, func(r vnx.Record) bool { return r.Type == typeCamp }) {
		t.Errorf("the camp's records %v have no Camp", n1.Points[0].Data)
	}
	if len(doc.Points) != 1 || doc.Points[0].Name != "Villa Uno" || doc.Points[0].At.Ele == nil {
		t.Errorf("library points %+v, want Villa Uno with a height", doc.Points)
	}
	for _, k := range []string{datatypesKey, rulesetsKey} {
		if _, ok := doc.GetAppKey(k); !ok {
			t.Errorf("no %s app key", k)
		}
	}
	for _, n := range doc.Networks {
		notes := noteTexts(n.Data)
		if len(notes) != 1 || !strings.HasPrefix(notes[0], "| | |\n|---|---|\n| [](viatrail-style:line?") {
			t.Errorf("%s: notes %q, want the map key", n.Name, notes)
		}
	}
	out := filepath.Join(t.TempDir(), "gpt.vnx")
	if err := Write(out, doc); err != nil {
		t.Fatal(err)
	}
	b, err := vnx.Encode(doc)
	if err != nil {
		t.Fatal(err)
	}
	back, _, err := vnx.Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Networks) != 2 {
		t.Errorf("read back %d networks, want 2", len(back.Networks))
	}
}

// A height that is not a number stops the build, naming the point.
func TestBuildFailsOnMissingHeight(t *testing.T) {
	path := fixtureKMZ(t, 0.5)
	_, _, err := Build(context.Background(), Options{Input: path, Heights: NewHeights(nanHeights{}), Rulings: emptyRulings()})
	if err == nil || !strings.Contains(err.Error(), "the height at") {
		t.Fatalf("err %v, want an error naming the point", err)
	}
}

type nanHeights struct{}

func (nanHeights) GetElevation(*http.Client, float64, float64) (float64, error) {
	return math.NaN(), nil
}

// A cross-section join: GPT02's loose start lies 4.7 m from GPT01's option
// line, so GPT01's line is cut there and GPT02's start moves onto the cut:
// both networks have a node at one coordinate, with one height.
func TestCrossSectionJoinSharesOneNode(t *testing.T) {
	doc, st, err := Build(context.Background(), Options{Input: fixtureKMZ(t, 0), Heights: NewHeights(&fakeHeights{}), Rulings: emptyRulings()})
	if err != nil {
		t.Fatal(err)
	}
	if st.Joins.Cross != 1 || st.Joins.Cuts != 1 {
		t.Fatalf("joins %+v, want one cross-section join that cut one line", st.Joins)
	}
	n1, n2 := doc.Networks[0], doc.Networks[1]
	// GPT02's start: the west end of its one regular arc chain.
	var start vnx.Vertex
	west := math.Inf(1)
	for _, v := range n2.Nodes {
		if v.Lon < west {
			start, west = v, v.Lon
		}
	}
	if math.Abs(start.Lon-(-71.995)) > 1e-7 {
		t.Errorf("GPT02's start is at lon %v, want it moved onto GPT01's line at -71.995", start.Lon)
	}
	var joint []string
	for k, v := range n1.Nodes {
		if v.Lat == start.Lat && v.Lon == start.Lon {
			joint = append(joint, k)
		}
	}
	if len(joint) != 1 {
		t.Fatalf("GPT01 has %d nodes at GPT02's start %v,%v, want 1", len(joint), start.Lat, start.Lon)
	}
	if e := n1.Nodes[joint[0]].Ele; e == nil || start.Ele == nil || *e != *start.Ele {
		t.Errorf("heights %v and %v, want one", e, start.Ele)
	}
	degree := 0
	for _, a := range n1.Arcs {
		if a.From == joint[0] || a.To == joint[0] {
			degree++
		}
	}
	if degree != 2 {
		t.Errorf("GPT01's joint meets %d arcs, want 2 (the option line cut in two)", degree)
	}
}

// A later leg that cuts an earlier walk's arc keeps that walk on live arcs:
// the two halves take the arc's place, in the walk's direction, and the walk
// still runs from the same node to the same node.
func TestSplitKeepsEarlierWalkOnLiveArcs(t *testing.T) {
	ctx := context.Background()
	c, err := newWalkCanon()
	if err != nil {
		t.Fatal(err)
	}
	ele := func(pts []merge.Point) []merge.Point {
		for i := range pts {
			e := 100.0
			pts[i].Ele = &e
		}
		return pts
	}
	first := ele([]merge.Point{{Lat: -45, Lon: -72}, {Lat: -45, Lon: -71.995}, {Lat: -45, Lon: -71.99}})
	res, err := merge.AddLeg(ctx, c, first, merge.LegOptions{FillElevation: merge.NoFill})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.keep(0, res.Pieces); err != nil {
		t.Fatal(err)
	}
	// The same line the other way round, as a second walk.
	back := []merge.LegArcRef{{Arc: res.Pieces[0].Arc, Direction: merge.DirReverse}}
	if err := c.keep(1, back); err != nil {
		t.Fatal(err)
	}
	before0, err := c.walkNodes(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	// A spur that leaves the line part-way along cuts its arc.
	spur := ele([]merge.Point{{Lat: -45, Lon: -71.9925}, {Lat: -44.995, Lon: -71.9925}})
	if _, err := merge.AddLeg(ctx, c, spur, merge.LegOptions{FillElevation: merge.NoFill}); err != nil {
		t.Fatal(err)
	}
	if c.splits == 0 {
		t.Fatal("the spur cut no arc")
	}
	for id := range 2 {
		nodes, err := c.walkNodes(ctx, id)
		if err != nil {
			t.Fatalf("walk %d: %v", id, err)
		}
		if len(c.walks[id]) < 2 {
			t.Errorf("walk %d has %d arcs, want the two halves", id, len(c.walks[id]))
		}
		want := slices.Clone(before0)
		want = []merge.NodeID{want[0], want[len(want)-1]}
		if id == 1 {
			want[0], want[1] = want[1], want[0]
		}
		if got := []merge.NodeID{nodes[0], nodes[len(nodes)-1]}; !slices.Equal(got, want) {
			t.Errorf("walk %d runs %v, want %v", id, got, want)
		}
	}
}

func noteTexts(recs []vnx.Record) []string {
	var out []string
	for _, r := range recs {
		if r.Type == typeNote {
			s, _ := r.Body["text"].(string)
			out = append(out, s)
		}
	}
	return out
}

// TestTooShortSegmentIsLeftOut: a segment with every point at one place, or
// one within the join radius of its first, is no line: the build leaves it
// out, names it, and the regular route is still one walk.
func TestTooShortSegmentIsLeftOut(t *testing.T) {
	withZero = true
	defer func() { withZero = false }()
	_, st, err := Build(context.Background(), Options{Input: fixtureKMZ(t, 1.5), Heights: NewHeights(&fakeHeights{}), Rulings: emptyRulings()})
	if err != nil {
		t.Fatal(err)
	}
	if len(st.TooShort) != 2 || !strings.Contains(st.TooShort[0], "RR-TL-V") || !strings.Contains(st.TooShort[1], "RR-TL-A") {
		t.Fatalf("too-short segments %q, want the two", st.TooShort)
	}
}

// TestPointHeight: a point with no height (a place the notes made) takes the
// height at its position; one with a height keeps it.
func TestPointHeight(t *testing.T) {
	h := NewHeights(&fakeHeights{})
	p := vnx.Point{Name: "Camp by the lake", At: vnx.Position{Lat: -45, Lon: -72}}
	if err := pointHeight(&p, h); err != nil || p.At.Ele == nil || *p.At.Ele != 500 {
		t.Fatalf("height %v, %v, want 500", p.At.Ele, err)
	}
	e := 12.0
	q := vnx.Point{At: vnx.Position{Lat: -45, Lon: -72, Ele: &e}}
	if err := pointHeight(&q, h); err != nil || *q.At.Ele != 12 {
		t.Fatalf("a point with a height: %v, %v", *q.At.Ele, err)
	}
}

// TestACutArcAnotherRouteWalksStays: the merge shares arcs where lines
// overlap, so an overlap an option join cut off its own walk (a2) can be
// an arc another route walks. That arc is trail, not a stub: it stays, and
// is counted. A cut arc no route walks (a3) still goes.
func TestACutArcAnotherRouteWalksStays(t *testing.T) {
	e := 100.0
	v := func(lat float64) vnx.Vertex { return vnx.Vertex{Lon: -72, Lat: lat, Ele: &e} }
	pass := func(arc, from, to string) []vnx.Pass {
		return []vnx.Pass{{Arc: arc, From: &vnx.Endpoint{Node: from}, To: &vnx.Endpoint{Node: to}}}
	}
	sb := &sectionBuild{
		net: vnx.Network{Name: "GPT99 test",
			Nodes: map[string]vnx.Vertex{"n1": v(-45), "n2": v(-45.01), "n3": v(-45.02), "n4": v(-45.03)},
			Arcs:  map[string]vnx.Arc{"a1": {From: "n1", To: "n2"}, "a2": {From: "n2", To: "n3"}, "a3": {From: "n3", To: "n4"}},
			Highlights: []vnx.Highlight{
				// The option, joined: its walk lost the overlap a2 and the stub a3.
				{Name: "Option 1", Walk: pass("a1", "n1", "n2"), Data: []vnx.Record{rec(gptOptionType, map[string]any{"mode": "both"})}},
				// Another route over the shared arc a2.
				{Name: "Option 2", Walk: pass("a2", "n2", "n3"), Data: []vnx.Record{rec(gptOptionType, map[string]any{"mode": "both"})}},
			}},
		cutArcs: map[string]bool{"a2": true, "a3": true},
	}
	dropped, err := sb.pruneUnrouted()
	if err != nil {
		t.Fatal(err)
	}
	if dropped != 1 || sb.sharedCuts != 1 {
		t.Errorf("dropped %d, shared %d, want 1 and 1", dropped, sb.sharedCuts)
	}
	if _, ok := sb.net.Arcs["a2"]; !ok {
		t.Error("the shared arc a2 was dropped")
	}
	if _, ok := sb.net.Arcs["a3"]; ok {
		t.Error("the stub a3 stayed")
	}
	if _, ok := sb.net.Nodes["n4"]; ok {
		t.Error("the stub's end node n4 stayed")
	}
}
