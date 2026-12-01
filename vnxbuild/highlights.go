package vnxbuild

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dave/gpt/geo"
	"github.com/dave/gpt/globals"
	"github.com/dave/gpt/routedata"
	"github.com/dave/vnx/go/pkg/vnx"
)

// The record types the highlights carry. They are plain strings: the GPT
// file's own types and the app's built-in Route and Terrain.
const (
	typeRoute           = "app.viatrail.route"
	typeTerrain         = "app.viatrail.terrain"
	gptExperimentalType = "com.wikiexplora.gpt.experimental"
	gptVerificationType = "com.wikiexplora.gpt.verification"
	gptOneWayType       = "com.wikiexplora.gpt.one_way"
	// The option and variant route types (Dave, Q-592): each a UUID, as the
	// app gives a type made in its settings.
	gptOptionType  = "1ef6b4d6-2141-4b2f-b908-6661d5d450e0"
	gptVariantType = "c232d48d-8636-4c19-98c9-07f3bae4b120"
)

// routeClasses are the route record types.
var routeClasses = []string{typeRoute, gptOptionType, gptVariantType}

// terrainOf maps GPT terrain codes onto the Terrain options: the land codes
// onto the built-in five, and the water codes onto the four the GPT item's
// Terrain definition adds.
var terrainOf = map[string]string{
	"PR": "major_road",
	"MR": "minor_road",
	"TL": "trail",
	"CC": "cross_country",
	"BB": "bush_bash",
	"FJ": "fjord",
	"LK": "lake",
	"RI": "river",
	"FY": "ferry",
}

// waterTerrain is the terrains a packraft or a boat is on.
var waterTerrain = map[string]bool{"fjord": true, "lake": true, "river": true, "ferry": true}

// modeOf reads a segment code. The hiking network takes RR+RH and the
// packrafting network RR+RP for regular routes; for optional routes hiking
// takes OH and packrafting OH+OP. So RR and OH are both modes, RH hiking
// only, RP and OP packrafting only.
func modeOf(code string) string {
	switch code {
	case "RH":
		return "hiking"
	case "RP", "OP":
		return "packrafting"
	}
	return "both"
}

func verificationOf(code string) string {
	switch code {
	case "A":
		return "approximate"
	case "I":
		return "investigation"
	}
	return ""
}

// terrainOfSegment is the segment's first terrain code, mapped. A segment
// with no codes, or an unknown first code, has no terrain.
func terrainOfSegment(s *routedata.Segment) (string, bool) {
	if len(s.Terrains) == 0 {
		return "", false
	}
	t, ok := terrainOf[s.Terrains[0]]
	return t, ok
}

func rec(typ string, body map[string]any) vnx.Record {
	if body == nil {
		body = map[string]any{}
	}
	return vnx.Record{Type: typ, Body: body}
}

// highlightName is a route's highlight name: "Option 1 C", "Variant A
// (name)", "Northbound hiking alternatives 1".
func highlightName(route *routedata.Route) string {
	var dir string
	switch route.Key.Direction {
	case "N":
		dir = "northbound"
	case "S":
		dir = "southbound"
	}
	var name string
	switch {
	case route.Key.Required == globals.REGULAR:
		name = strings.TrimSpace(route.Section.Name + " " + dir)
	case route.Key.Alternatives:
		name = strings.TrimSpace(fmt.Sprintf("%s hiking alternatives %d", dir, route.Key.AlternativesIndex))
	case route.Key.Option == 0:
		name = fmt.Sprintf("variant %s%s", route.Key.Variant, route.Key.Network)
		if route.Name != "" {
			name += fmt.Sprintf(" (%s)", route.Name)
		}
	default:
		// A sub-route is "Option 1 C", so it sorts under "Option 1" (Dave,
		// Q-614).
		name = fmt.Sprintf("option %d", route.Key.Option)
		if route.Key.Variant != "" {
			name += " " + route.Key.Variant
		}
		name += route.Key.Network
		if route.Option != "" && route.Key.Variant == "" && (route.Key.Network == "" || route.Key.Network == "a") {
			name += fmt.Sprintf(" (%s)", route.Option)
		}
	}
	r, n := utf8.DecodeRuneInString(name)
	return string(unicode.ToUpper(r)) + name[n:]
}

// walkHighlights is the last step of a section's network, after the
// cross-section pass and convert: the highlights, which walk the merged arcs.
func (sb *sectionBuild) walkHighlights(st *Stats, rl Rulings) error {
	section, b, all := sb.section, sb.b, sb.segs
	n := &sb.net

	// A highlight carries a name and records, never notes or style (#161;
	// the highlight lane's data-only model, #172). Only a route highlight
	// has a name: the Route type has no name field, so the name is the
	// highlight's own (#895).
	routes := map[string][]int{}
	var runsErr error
	add := func(kind, name string, steps []step, recs ...vnx.Record) {
		n.Highlights = append(n.Highlights, vnx.Highlight{Name: name, Walk: b.walk(steps), Data: recs})
		st.Highlights[kind]++
	}
	runsOf := func(segs []*routedata.Segment, key func(*routedata.Segment) (string, bool)) [][]step {
		runs, err := b.runs(segs, key)
		if err != nil && runsErr == nil {
			runsErr = fmt.Errorf("%s: %w", section.FolderName(), err)
		}
		return runs
	}

	// The regular route (Dave, Q-592): one Route per mode, each walking its
	// whole line, hiking RR+RH and packrafting RR+RP (regularRoutes). A
	// section whose two lines are one has one Route, mode both. A line that
	// is not one walk is an error.
	regs, err := regularRoutes(section, rl)
	if err != nil {
		return err
	}
	for _, r := range regs {
		runs, err := b.runs(r.segs, func(*routedata.Segment) (string, bool) { return "line", true })
		if err != nil {
			return fmt.Errorf("%s: %s: %w", section.FolderName(), r.name, err)
		}
		if len(runs) != 1 {
			return fmt.Errorf("%s: %s: its line is %d walks, not one: it has a gap", section.FolderName(), r.name, len(runs))
		}
		// The codes a note names the regular route by: "RR" every regular
		// Route, "RH" and "RP" each Route that walks a segment of that code.
		routes["RR"] = append(routes["RR"], len(n.Highlights))
		for _, c := range []string{"RH", "RP"} {
			if slices.ContainsFunc(r.segs, func(s *routedata.Segment) bool { return s.Code == c }) {
				routes[c] = append(routes[c], len(n.Highlights))
			}
		}
		add("route", r.name, runs[0], rec(typeRoute, map[string]any{"mode": r.mode}))
	}

	// Each option and variant (Dave, Q-630): one highlight when its segments
	// are one walk over the arcs, its mode packrafting if any segment is
	// packrafting-only (OP), else both; else, as before, one highlight per
	// run of one segment code, each with that code's mode, and the build
	// reports it (AltSplit) with its gaps. An Option is "01" and its
	// sub-routes ("01C", Dave Q-614), a Variant a regular route's lettered
	// variant ("A"). The hiking alternatives are not routes of their own: the
	// GPT tool makes them from the regular route's hiking-only (RH)
	// segments, which the regular Routes already walk (#161).
	for _, rk := range section.RouteKeys {
		route := section.Routes[rk]
		if rk.Alternatives || rk.Required == globals.REGULAR {
			continue
		}
		typ, err := altRouteType(rk)
		if err != nil {
			return fmt.Errorf("%s: %w", section.FolderName(), err)
		}
		name, rc := highlightName(route), routeCode(rk)
		mode := "both"
		for _, s := range route.All {
			if s.Code != "OH" && s.Code != "OP" {
				return fmt.Errorf("%s: %s has a %s segment: an option or variant is OH or OP", section.FolderName(), name, s.Code)
			}
			if s.Code == "OP" {
				mode = "packrafting"
			}
		}
		whole := runsOf(route.All, func(*routedata.Segment) (string, bool) { return "line", true })
		byCode := runsOf(route.All, func(s *routedata.Segment) (string, bool) { return s.Code, true })
		if len(whole) == 1 {
			if len(byCode) > 1 {
				st.AltJoined++
			}
			routes[rc] = append(routes[rc], len(n.Highlights))
			add("route", name, whole[0], rec(typ, map[string]any{"mode": mode}))
			continue
		}
		if len(whole) > 1 {
			o := joinOpts{routed: map[string]bool{}, regular: map[string]bool{}, stubM: maxStubM}
			for _, h := range n.Highlights {
				isRoute := slices.ContainsFunc(h.Data, func(r vnx.Record) bool { return slices.Contains(routeClasses, r.Type) })
				isRegular := slices.ContainsFunc(h.Data, func(r vnx.Record) bool { return r.Type == typeRoute })
				for _, p := range h.Walk {
					o.routed[p.Arc] = o.routed[p.Arc] || isRoute
					o.regular[p.Arc] = o.regular[p.Arc] || isRegular
				}
			}
			key := "GPT" + section.Key.Code() + " " + name
			// Every out-and-back is one walk (Dave, Q-637), but those Dave
			// keeps in pieces (Q-645).
			o.outAndBack = !rl.PiecesKept[key]
			if rl.PiecesKept[key] {
				st.useNamed(key)
			}
			if m, ok := rl.KeptTails[key]; ok {
				o.stubM, o.keepCut = m, true
				st.useNamed(key)
			}
			// A piece that is an earlier piece again, point for point
			// (GPT22 Option 13 holds its 15.7 km twice), is dropped: the
			// KMZ has the line twice, nobody walks it twice.
			if kept := dropDuplicatePieces(whole); len(kept) < len(whole) {
				for _, p := range whole {
					if !slices.ContainsFunc(kept, func(k []step) bool { return &k[0] == &p[0] }) {
						w := b.arcWalkOf(p)
						sb.markCut(w, o.routed)
						if sb.dupArcs == nil {
							sb.dupArcs = map[string]bool{}
						}
						for _, a := range w.arcs {
							sb.dupArcs[a] = true
						}
					}
				}
				st.AltDuplicates = append(st.AltDuplicates, fmt.Sprintf("%s: %d of %d pieces are another piece again", "GPT"+section.Key.Code()+" "+name, len(whole)-len(kept), len(whole)))
				whole = kept
			}
			jr := joinResult{ok: true}
			if len(whole) > 1 {
				jr = b.joinPieces(whole, o)
			} else {
				jr.w = b.arcWalkOf(whole[0])
			}
			if jr.ok {
				if jr.backwards {
					st.AltBackwards++
				}
				if jr.cut {
					st.AltCut++
				}
				var how []string
				if jr.backwards {
					how = append(how, "a piece read backwards")
				}
				if jr.cut {
					how = append(how, "a stub or overlap cut")
				}
				if len(jr.links) == 0 && !jr.outAndBack {
					if len(how) == 0 {
						how = []string{"its pieces as they are"}
					}
					st.AltDirect = append(st.AltDirect, fmt.Sprintf("%s: %d pieces, %s", key, len(whole), strings.Join(how, ", ")))
				}
				if len(jr.links) > 0 {
					var ms []string
					for _, m := range jr.links {
						ms = append(ms, fmt.Sprintf("%.0f m", m))
					}
					st.AltLinked = append(st.AltLinked, fmt.Sprintf("%s: %d pieces (%.0f m), regular-route links %s", key, len(whole), jr.pieceM, strings.Join(ms, ", ")))
				}
				if jr.outAndBack {
					st.AltOutAndBack = append(st.AltOutAndBack, key)
				}
				routes[rc] = append(routes[rc], len(n.Highlights))
				n.Highlights = append(n.Highlights, vnx.Highlight{Name: name, Walk: jr.w.passes(),
					Data: []vnx.Record{rec(typ, map[string]any{"mode": mode})}})
				st.Highlights["route"]++
				if !o.keepCut {
					for _, part := range jr.cutParts {
						if sb.markCut(part, o.routed) {
							st.AltCutParts = append(st.AltCutParts, fmt.Sprintf("%s: %.0f m", key, b.lenM(part.arcs)))
						}
					}
				}
				if o.keepCut {
					for _, part := range jr.cutParts {
						routes[rc] = append(routes[rc], len(n.Highlights))
						n.Highlights = append(n.Highlights, vnx.Highlight{Name: name, Walk: part.passes(),
							Data: []vnx.Record{rec(typ, map[string]any{"mode": mode})}})
						st.Highlights["route"]++
						st.AltKeptTails = append(st.AltKeptTails, fmt.Sprintf("%s: %.0f m", key, b.lenM(part.arcs)))
					}
				}
				continue
			}
			outAndBack := jr.outAndBack
			// Between each piece and the next: the nearest two of their
			// ends. Within globals.DELTA they meet, but not end to end (a
			// branch, or a piece that turns back): else it is a gap.
			var gaps []string
			for i := 1; i < len(whole); i++ {
				d := math.Inf(1)
				for _, p := range []geo.Pos{stepsStart(whole[i-1]), stepsEnd(whole[i-1])} {
					for _, q := range []geo.Pos{stepsStart(whole[i]), stepsEnd(whole[i])} {
						d = min(d, p.Distance(q))
					}
				}
				if d <= globals.DELTA {
					gaps = append(gaps, "meets the next piece, but not end to end")
				} else {
					gaps = append(gaps, fmt.Sprintf("a gap of %.1f km", d))
				}
			}
			why := strings.Join(gaps, "; ")
			if jr.notObvious != "" {
				why += "; no obvious regular-route link: " + jr.notObvious
			}
			if outAndBack {
				why = "they make one walk only as an out-and-back, and Dave keeps this one in pieces (Q-645)"
			}
			st.AltSplit = append(st.AltSplit, fmt.Sprintf("GPT%s %s: %d pieces: %s",
				section.Key.Code(), name, len(whole), why))
		}
		for _, run := range byCode {
			routes[rc] = append(routes[rc], len(n.Highlights))
			add("route", name, run, rec(typ, map[string]any{"mode": modeOf(run[0].seg.Code)}))
		}
	}

	// The terrain, experimental and verification highlights have no
	// Route (Dave, 2026-10-07): the trail's name is on its route highlights.
	// Twins stay apart: a route and its terrain are separate highlights even
	// where their walks are the same (Dave, 2026-11-02: "you might want to
	// change the terrain independently").
	for _, run := range runsOf(all, terrainOfSegment) {
		t, _ := terrainOfSegment(run[0].seg)
		add("terrain", "", run, rec(typeTerrain, map[string]any{"terrain": t}))
	}

	experimental := func(s *routedata.Segment) (string, bool) { return "exp", s.Experimental }
	for _, run := range runsOf(all, experimental) {
		add("experimental", "", run, rec(gptExperimentalType, nil))
	}

	verification := func(s *routedata.Segment) (string, bool) {
		v := verificationOf(s.Verification)
		return v, v != ""
	}
	for _, run := range runsOf(all, verification) {
		v := verificationOf(run[0].seg.Verification)
		add("verification", "", run, rec(gptVerificationType, map[string]any{"status": v}))
	}

	// One-way water stretches (Dave, Q-615): a water segment the KMZ marks
	// one-way (Directional 1: downstream) is a One-way highlight, which a
	// rule marks on the map. Information only: routing does not read it,
	// and the retired app.viatrail.routing record is not written (spec 37
	// §8, spec 43).
	oneWay := func(s *routedata.Segment) (string, bool) {
		t, _ := terrainOfSegment(s)
		return "one-way", s.Directional == "1" && waterTerrain[t]
	}
	for _, run := range runsOf(all, oneWay) {
		add("one-way", "", run, rec(gptOneWayType, nil))
	}

	if runsErr != nil {
		return runsErr
	}

	sb.routes = routes
	return nil
}

// routeCode is how the notes name an option or variant: "01" Option 1,
// "01C" its Variant C, "A" Variant A of the regular route. The regular route
// and the hiking alternatives have none.
func routeCode(k routedata.RouteKey) string {
	switch {
	case k.Required == globals.REGULAR || k.Alternatives:
		return ""
	case k.Option > 0:
		return fmt.Sprintf("%02d%s", k.Option, k.Variant)
	}
	return k.Variant
}

// routeRecords are a test route highlight's records, by segment code: a
// Route for a regular code (RR, RH, RP), else an Option, each with the mode
// its definition adds. The GPT rates no route, so it has no rating. The
// route's name is the highlight's (#895).
func routeRecords(code string) []vnx.Record {
	typ := typeRoute
	if !strings.HasPrefix(code, "R") {
		typ = gptOptionType
	}
	return []vnx.Record{rec(typ, map[string]any{"mode": modeOf(code)})}
}

// stepsStart and stepsEnd are where a walk of steps begins and ends.
func stepsStart(steps []step) geo.Pos {
	if s := steps[0]; s.forward {
		return s.seg.Line.Start()
	}
	return steps[0].seg.Line.End()
}

func stepsEnd(steps []step) geo.Pos {
	if s := steps[len(steps)-1]; s.forward {
		return s.seg.Line.End()
	}
	return steps[len(steps)-1].seg.Line.Start()
}

// altRouteType is an option's or variant's type: Option for "01" and its
// sub-routes ("01C"; Dave, Q-614), Variant for a regular route's lettered
// variant ("A").
func altRouteType(k routedata.RouteKey) (string, error) {
	switch {
	case k.Option > 0:
		return gptOptionType, nil
	case k.Variant != "":
		return gptVariantType, nil
	}
	return "", fmt.Errorf("route %+v is neither an option nor a variant", k)
}

// useNamed records that a piecesKept or keptTails key named a route.
func (st *Stats) useNamed(key string) {
	if st.NamedUsed == nil {
		st.NamedUsed = map[string]bool{}
	}
	st.NamedUsed[key] = true
}

// markCut records part's arcs as cut off (sb.cutArcs), but none another
// route walks already (routed), and says whether it recorded any.
func (sb *sectionBuild) markCut(part arcWalk, routed map[string]bool) bool {
	if sb.cutArcs == nil {
		sb.cutArcs = map[string]bool{}
	}
	any := false
	for _, a := range part.arcs {
		if !routed[a] {
			sb.cutArcs[a], any = true, true
		}
	}
	return any
}

// checkNamedRoutes fails unless every piecesKept and keptTails key named a
// route the build made: a key that matches nothing (a renamed route) would
// drop a ruling of Dave's in silence.
func checkNamedRoutes(used map[string]bool, rl Rulings) error {
	var missing []string
	for _, m := range []map[string]bool{rl.PiecesKept, keys(rl.KeptTails)} {
		for k := range m {
			if !used[k] {
				missing = append(missing, k)
			}
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return fmt.Errorf("piecesKept or keptTails name %d route(s) the build has none of, or that are not in pieces: %q", len(missing), missing)
	}
	return nil
}

func keys(m map[string]float64) map[string]bool {
	out := map[string]bool{}
	for k := range m {
		out[k] = true
	}
	return out
}

// dropDuplicatePieces is pieces without each piece whose line, all its
// points in the same order, is an earlier piece's. A piece that is an
// earlier one the other way round is the way back of an out-and-back
// (GPT14 Option 1 B), and stays.
func dropDuplicatePieces(pieces [][]step) [][]step {
	line := func(p []step) []geo.Pos {
		var pts []geo.Pos
		for _, st := range p {
			l := slices.Clone(st.seg.Line)
			if !st.forward {
				slices.Reverse(l)
			}
			if len(pts) > 0 {
				l = l[1:]
			}
			pts = append(pts, l...)
		}
		return pts
	}
	same := func(a, b []geo.Pos) bool {
		if len(a) != len(b) {
			return false
		}
		eq := func(r []geo.Pos) bool {
			for i := range a {
				if a[i].Lat != r[i].Lat || a[i].Lon != r[i].Lon {
					return false
				}
			}
			return true
		}
		return eq(b)
	}
	var kept [][]step
	var lines [][]geo.Pos
	for _, p := range pieces {
		l := line(p)
		if slices.ContainsFunc(lines, func(k []geo.Pos) bool { return same(k, l) }) {
			continue
		}
		kept = append(kept, p)
		lines = append(lines, l)
	}
	return kept
}

// regularRoute is one regular Route: its name, mode and segments in walk
// order.
type regularRoute struct {
	name, mode string
	segs       []*routedata.Segment
}

// checkBranches fails unless each regularBranches part ends where the
// section its name gives starts or passes: within globals.DELTA of a point
// of one of that section's segments.
func checkBranches(data *routedata.Data, rl Rulings) error {
	byCode := map[string]*routedata.Section{}
	for k, s := range data.Sections {
		byCode[k.Code()] = s
	}
	for code, names := range rl.RegularBranches {
		sec, ok := byCode[code]
		if !ok {
			return fmt.Errorf("RegularBranches names GPT%s, which the KMZ does not have", code)
		}
		for _, rk := range sec.RouteKeys {
			if rk.Required != globals.REGULAR {
				continue
			}
			name, ok := names[rk.Direction]
			if !ok {
				return fmt.Errorf("GPT%s: regularBranches has no name for its %q part", code, rk.Direction)
			}
			to, ok := byCode[strings.TrimPrefix(name, "to GPT")]
			if !ok {
				return fmt.Errorf("GPT%s: branch %q names no section", code, name)
			}
			// Each mode's line must end on that section.
			modes := 0
			for _, m := range globals.MODES {
				md := sec.Routes[rk].Modes[m]
				if md == nil || len(md.Segments) == 0 {
					continue
				}
				modes++
				end := md.Segments[len(md.Segments)-1].Line.End()
				touches := false
				for _, trk := range to.RouteKeys {
					for _, sg := range to.Routes[trk].All {
						if near, _ := sg.Line.IsClose(end, globals.DELTA); near {
							touches = true
						}
					}
				}
				if !touches {
					return fmt.Errorf("GPT%s: branch %q's mode %d line does not end on that section", code, name, m)
				}
			}
			if modes == 0 {
				return fmt.Errorf("GPT%s: branch %q has no line", code, name)
			}
		}
	}
	return nil
}

// regularRoutes is a section's regular Routes (Dave, Q-592): per mode, the
// line routedata gives that mode (hiking RR+RH, packrafting RR+RP, the
// hiking alternatives already in the hiking line); one Route, mode both,
// where the two lines are the same segments, else one per mode that has a
// line, named "GPTnn hiking" and "GPTnn packrafting". A section whose
// regular route is two parts (RouteKey.Direction N and S, which start at
// one place) joins them into one walk, the N part reversed, unless
// regularBranches names them: then each part is a Route of its own.
func regularRoutes(section *routedata.Section, rl Rulings) ([]regularRoute, error) {
	code := section.Key.Code()
	base := "GPT" + code
	var parts []*routedata.Route
	for _, rk := range section.RouteKeys {
		if rk.Required == globals.REGULAR {
			parts = append(parts, section.Routes[rk])
		}
	}
	modeSegs := func(r *routedata.Route, m globals.ModeType) []*routedata.Segment {
		if md := r.Modes[m]; md != nil {
			return md.Segments
		}
		return nil
	}
	type line struct {
		name string
		segs [2][]*routedata.Segment // by mode
	}
	var lines []line
	switch len(parts) {
	case 0:
		return nil, fmt.Errorf("GPT%s has no regular route", code)
	case 1:
		lines = []line{{base, [2][]*routedata.Segment{modeSegs(parts[0], globals.HIKE), modeSegs(parts[0], globals.RAFT)}}}
	case 2:
		var n, s *routedata.Route
		for _, p := range parts {
			switch p.Key.Direction {
			case "N":
				n = p
			case "S":
				s = p
			}
		}
		if n == nil || s == nil {
			return nil, fmt.Errorf("GPT%s has two regular routes that are not a northbound and a southbound part", code)
		}
		if names, ok := rl.RegularBranches[code]; ok {
			for _, p := range []*routedata.Route{n, s} {
				lines = append(lines, line{base + " " + names[p.Key.Direction],
					[2][]*routedata.Segment{modeSegs(p, globals.HIKE), modeSegs(p, globals.RAFT)}})
			}
			break
		}
		var l line
		l.name = base
		for m := range 2 {
			ns, ss := modeSegs(n, globals.ModeType(m)), modeSegs(s, globals.ModeType(m))
			for i := len(ns) - 1; i >= 0; i-- {
				l.segs[m] = append(l.segs[m], ns[i])
			}
			l.segs[m] = append(l.segs[m], ss...)
		}
		lines = []line{l}
	default:
		return nil, fmt.Errorf("GPT%s has %d regular routes", code, len(parts))
	}
	if _, ok := rl.RegularBranches[code]; ok && len(parts) != 2 {
		return nil, fmt.Errorf("GPT%s is in regularBranches but has %d regular routes", code, len(parts))
	}
	var out []regularRoute
	for _, l := range lines {
		h, p := l.segs[globals.HIKE], l.segs[globals.RAFT]
		switch {
		case len(h) > 0 && slices.Equal(h, p):
			out = append(out, regularRoute{l.name, "both", h})
		default:
			if len(h) > 0 {
				out = append(out, regularRoute{l.name + " hiking", "hiking", h})
			}
			if len(p) > 0 {
				out = append(out, regularRoute{l.name + " packrafting", "packrafting", p})
			}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("GPT%s: its regular route has no segments", code)
	}
	return out, nil
}
