// Package vnxbuild builds the Greater Patagonian Trail as a VNX file from
// GPT Master.kmz: one network per section, built with the vnx merge library,
// and the routes, terrain and other attributes as highlights over its arcs.
package vnxbuild

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/dave/gpt/globals"
	"github.com/dave/gpt/kml"
	"github.com/dave/gpt/routedata"
	"github.com/dave/vnx/go/pkg/merge"
	"github.com/dave/vnx/go/pkg/vnx"
)

// gptFolder is the file-local id of the top-level GPT folder, which holds
// every section's network.
const gptFolder = "gpt"

// Rulings are the GPT's own rulings on single routes, by name. A build of the real
// KMZ uses GPTRulings; a test of a made-up KMZ passes its own.
type Rulings struct {
	// PiecesKept are the out-and-backs kept in pieces.
	PiecesKept map[string]bool
	// KeptTails lets one route's join cut a longer tail that goes on to
	// other trail, and keeps the tail as a highlight of its own, up to the length given in metres.
	KeptTails map[string]float64
	// RegularBranches names the regular route parts that are branches, not
	// two halves of one line, by section code then direction.
	RegularBranches map[string]map[string]string
}

// GPTRulings are the rulings for GPT Master.kmz. The build fails when one
// names a route the KMZ does not have.
func GPTRulings() Rulings {
	return Rulings{
		PiecesKept:      map[string]bool{"GPT14 Option 1 B": true},
		KeptTails:       map[string]float64{"GPT36H Option 23 (Rio Salto)": 850},
		RegularBranches: map[string]map[string]string{"29P": {"N": "to GPT30P", "S": "to GPT90P"}},
	}
}

// Options are what Build needs.
type Options struct {
	Input   string   // the KMZ
	Heights *Heights // terrain heights: routedata's scan and the merge's fill
	Rulings Rulings
	// Notes builds the trail notes; nil builds none.
	Notes *NotesOptions
}

// NotesOptions are the trail notes step's: the wiki snapshot's manifest
// (its page folder is next to the KMZ) and how the readings are made.
type NotesOptions struct {
	Manifest string
	Analyse  AnalyseOptions
}

// Stats is what the build produced, for the log and the tests.
type Stats struct {
	Source     string // the KMZ's file name
	SHA256     string
	Networks   int
	Nodes      int
	Arcs       int
	SplitArcs  int            // arcs cut, by a later leg or a cross-section join
	Highlights map[string]int // by kind: route, terrain, experimental, verification, one-way
	Joins      joinCounts
	// The option and variant joins (altjoin.go).
	AltJoined                int
	AltSplit                 []string
	AltBackwards, AltCut     int
	AltPrunedArcs            int
	AltCutShared             int            // cut arcs kept because another route walks them
	UsedByArcs               map[string]int // arcs by Used by value
	AltLinked, AltOutAndBack []string
	AltDirect                []string
	AltKeptTails             []string
	AltCutParts              []string
	AltDuplicates            []string
	NamedUsed                map[string]bool
	SameWayDuplicates        []string
	// TooShort names each segment that lies within the merge's join
	// radius of one place (every point within merge.EndpointWarpRadiusM of
	// its first): too short to be a line of the network, so the build
	// leaves it out.
	TooShort        []string
	Points          int            // section points, in the networks
	Library         map[string]int // library waypoints, by KMZ folder
	LibraryRecs     map[string]int // by record type, on library waypoints
	Rules           int
	LongestRuleName string
	Cleanup         cleanupCounts
	// Notes are the placed trail notes, by where they went. PlaceErrors
	// are the notes placement could not put where their reading says: the
	// build reports them and does not fail. Placed is the notes'
	// text as placed, for checkTrailNotesOnce.
	Notes       map[string]int
	PlaceErrors []placeError
	Placed      placedText
	TrailNotes  string // the wiki snapshot and its digest
}

// sectionBuild is one section's network while it is built.
type sectionBuild struct {
	section *routedata.Section
	net     vnx.Network
	canon   *walkCanon
	segIDs  map[*routedata.Segment]int // each segment's walk id in canon
	segs    []*routedata.Segment       // every segment, once, in route then placemark order
	b       *netBuilder                // the network as vnx keys, after convert
	routes  map[string][]int           // every piece of a route, by route code
	// cutArcs are the arcs the option joins cut off or dropped as a
	// duplicate piece: pruneUnrouted removes them. dupArcs are those of a
	// duplicate piece.
	cutArcs map[string]bool
	dupArcs map[string]bool
	// sharedCuts counts the cut arcs another route still walks.
	sharedCuts int
	// The trail notes: the section's Wikiexplora pages, the notes about the
	// section as a whole, those about one of its points and the hazards on a
	// point, by point index.
	page    []*notesPage
	placed  []*placedNote
	points  map[int][]*placedNote
	hazards map[int][]string
}

// loadKMZ reads the KMZ, its sha-256, and scans it with routedata, terrain
// heights on (a missing height is an error).
func loadKMZ(path string, h *Heights) (kml.Root, *routedata.Data, string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return kml.Root{}, nil, "", err
	}
	sum := sha256.Sum256(raw)
	root, err := kml.Load(path)
	if err != nil {
		return kml.Root{}, nil, "", fmt.Errorf("loading %s: %w", path, err)
	}
	if h == nil {
		return kml.Root{}, nil, "", fmt.Errorf("no height source")
	}
	globals.LOG = false
	globals.SrtmClient = h
	data := &routedata.Data{Sections: map[globals.SectionKey]*routedata.Section{}}
	if err := data.Scan(root, true); err != nil {
		return kml.Root{}, nil, "", fmt.Errorf("scanning %s: %w", path, err)
	}
	return root, data, hex.EncodeToString(sum[:]), nil
}

// Build builds the GPT document from the KMZ.
func Build(ctx context.Context, o Options) (*vnx.Document, *Stats, error) {
	root, data, sum, err := loadKMZ(o.Input, o.Heights)
	if err != nil {
		return nil, nil, err
	}
	st := &Stats{Source: filepath.Base(o.Input), SHA256: sum, Highlights: map[string]int{},
		Library: map[string]int{}, LibraryRecs: map[string]int{}, Notes: map[string]int{}, UsedByArcs: map[string]int{}}
	if err := checkBranches(data, o.Rulings); err != nil {
		return nil, nil, err
	}
	st.TooShort = dropTooShort(data)
	// Every section's segments, merged; then the joins between sections;
	// then every section's highlights, which walk the merged arcs.
	var sbs []*sectionBuild
	for _, key := range data.Keys {
		sb, err := addSection(ctx, data.Sections[key], o.Heights, st)
		if err != nil {
			return nil, nil, err
		}
		sbs = append(sbs, sb)
	}
	if st.Joins, err = crossJoin(ctx, sbs); err != nil {
		return nil, nil, fmt.Errorf("the joins between sections: %w", err)
	}
	doc := &vnx.Document{Folders: []vnx.Folder{{ID: gptFolder, Name: "Greater Patagonian Trail"}}}
	secs := map[string]*sectionBuild{}
	for _, sb := range sbs {
		if err := sb.convert(ctx); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", sb.net.Name, err)
		}
		if err := sb.walkHighlights(st, o.Rulings); err != nil {
			return nil, nil, err
		}
		for _, w := range sb.section.Waypoints {
			p, err := sectionPoint(w, &st.Cleanup)
			if err != nil {
				return nil, nil, fmt.Errorf("%s: %w", sb.net.Name, err)
			}
			sb.net.Points = append(sb.net.Points, p)
		}
		secs[sb.section.Key.Code()] = sb
	}
	lib, err := libraryWaypoints(root, secs, o.Heights, st)
	if err != nil {
		return nil, nil, err
	}
	if o.Notes != nil {
		if err := buildNotes(ctx, o, data, secs, lib, st); err != nil {
			return nil, nil, err
		}
	}
	for _, sb := range sbs {
		pruned, err := sb.pruneUnrouted()
		if err != nil {
			return nil, nil, err
		}
		st.AltPrunedArcs += pruned
		st.AltCutShared += sb.sharedCuts
		if err := sb.addUsedBy(st); err != nil {
			return nil, nil, err
		}
		st.SplitArcs += sb.canon.splits
		// The map key is the top of the network's note, before the
		// Wikiexplora link and the trail notes.
		key, err := networkMapKey(&sb.net)
		if err != nil {
			return nil, nil, err
		}
		note := key
		if o.Notes != nil {
			notes, err := sb.notes()
			if err != nil {
				return nil, nil, err
			}
			note = mapKeyNote(notes, key)
		}
		sb.net.Data = withNote(note, sb.net.Data)
		doc.Networks = append(doc.Networks, sb.net)
		st.Nodes += len(sb.net.Nodes)
		st.Arcs += len(sb.net.Arcs)
		st.Points += len(sb.net.Points)
	}
	doc.Folders = append(doc.Folders, lib.folders...)
	for _, w := range lib.waypoints {
		doc.Points = append(doc.Points, *w)
	}
	if err := doc.SetAppKey(valuesKey, []any{displayValueEntry(gptFolder)}); err != nil {
		return nil, nil, err
	}
	if err := doc.SetAppKey(datatypesKey, []any{gptDatatypeEntry(gptFolder)}); err != nil {
		return nil, nil, err
	}
	lines, waypoints, longest, err := gptRuleSets()
	if err != nil {
		return nil, nil, err
	}
	st.Rules, st.LongestRuleName = len(lines)+len(waypoints), longest
	if err := doc.SetAppKey(rulesetsKey, []any{
		gptRulesetEntry(gptLinesSet, lines),
		gptRulesetEntry(gptWaypointsSet, waypoints),
	}); err != nil {
		return nil, nil, err
	}
	st.Cleanup.Highlights = countHighlights(doc)
	if o.Notes != nil {
		// Every content sentence of the notes is on the document once.
		if _, err := checkTrailNotesOnce(doc, st.Placed); err != nil {
			return nil, nil, fmt.Errorf("the trail notes: %w", err)
		}
	}
	st.Networks = len(doc.Networks)
	if err := checkNamedRoutes(st.NamedUsed, o.Rulings); err != nil {
		return nil, nil, err
	}
	// The KMZ and the wiki snapshot are named in Stats (Source, SHA256,
	// TrailNotes), not in the file: an application key no app reads would
	// show as an import diagnostic to whoever imports it.
	return doc, st, nil
}

// addSection merges every regular and optional segment of a section, once,
// into its own canon.
func addSection(ctx context.Context, section *routedata.Section, h *Heights, st *Stats) (*sectionBuild, error) {
	c, err := newWalkCanon()
	if err != nil {
		return nil, err
	}
	sb := &sectionBuild{section: section, canon: c, segIDs: map[*routedata.Segment]int{},
		points: map[int][]*placedNote{}, hazards: map[int][]string{},
		net: vnx.Network{Folder: gptFolder, Name: section.FolderName()}}
	// Report each segment a route has twice the same way round (the same
	// points in the same order): a line the KMZ holds twice, not a way back.
	for _, rk := range section.RouteKeys {
		seen := map[string]bool{}
		for _, s := range section.Routes[rk].All {
			var b strings.Builder
			for _, p := range s.Line {
				fmt.Fprintf(&b, "%v,%v;", p.Lat, p.Lon)
			}
			k := b.String()
			if seen[k] {
				st.SameWayDuplicates = append(st.SameWayDuplicates, fmt.Sprintf("GPT%s %s: a %s segment of %d points", section.Key.Code(), highlightName(section.Routes[rk]), s.Code, len(s.Line)))
			}
			seen[k] = true
		}
	}
	for _, rk := range section.RouteKeys {
		for _, s := range section.Routes[rk].All {
			if err := sb.addSegment(ctx, s, h.Fill); err != nil {
				return nil, fmt.Errorf("%s: %w", section.FolderName(), err)
			}
		}
	}
	return sb, nil
}

// Write writes doc as a VNX file at path. A data type that uses phrases is
// refused.
func Write(path string, doc *vnx.Document) error {
	b, err := vnx.Encode(doc)
	if err != nil {
		return fmt.Errorf("encoding %s: %w", path, err)
	}
	if _, err := checkNoTypePhrases(b); err != nil {
		return err
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		return err
	}
	return nil
}

// buildNotes reads the wiki snapshot, makes or loads a reading of every unit,
// and places the notes on the sections, their points and the towns.
func buildNotes(ctx context.Context, o Options, data *routedata.Data, secs map[string]*sectionBuild, lib *library, st *Stats) error {
	manifest, err := os.ReadFile(o.Notes.Manifest)
	if err != nil {
		return fmt.Errorf("the wiki snapshot manifest: %w", err)
	}
	snap, pages, units, err := loadNotes(o.Notes.Manifest, filepath.Dir(o.Input))
	if err != nil {
		return err
	}
	sum := sha256.Sum256(manifest)
	st.TrailNotes = fmt.Sprintf("Wikiexplora snapshot %s, %s sha-256 %x", snap.Date, filepath.Base(o.Notes.Manifest), sum)
	x := sectionPlaces(data)
	cache, err := analyse(ctx, o.Notes.Analyse, units, x)
	if err != nil {
		return err
	}
	if err := placeNotes(pages, units, cache, x, secs, lib, st); err != nil {
		return err
	}
	// The points the notes made (a place a hiker located) have no height
	// yet: each takes the terrain height there, as every other point did.
	for _, sb := range secs {
		for i := range sb.net.Points {
			if err := pointHeight(&sb.net.Points[i], o.Heights); err != nil {
				return fmt.Errorf("%s: %w", sb.net.Name, err)
			}
		}
	}
	for _, w := range lib.waypoints {
		if err := pointHeight(w, o.Heights); err != nil {
			return err
		}
	}
	return nil
}

// pointHeight gives p the height at its position when it has none.
func pointHeight(p *vnx.Point, h *Heights) error {
	if p.At.Ele != nil {
		return nil
	}
	e, err := h.GetElevation(nil, p.At.Lat, p.At.Lon)
	if err != nil {
		return fmt.Errorf("point %q: %w", p.Name, err)
	}
	p.At.Ele = &e
	return nil
}

// tooShort reports whether every point of s lies within the merge's join
// radius of its first point.
func tooShort(s *routedata.Segment) bool {
	if len(s.Line) == 0 {
		return false
	}
	a := s.Line[0]
	for _, p := range s.Line[1:] {
		if merge.HaversineMetres(a.Lat, a.Lon, p.Lat, p.Lon) > merge.EndpointWarpRadiusM {
			return false
		}
	}
	return true
}

// dropTooShort takes every too-short segment out of each route's segments
// and mode lines, and names each one. The KMZ has a few (two points at one
// place, or 12 m apart): merged, such a segment is an arc whose two ends the
// merge cannot fold into one node, a stub no walk of its route can pass.
func dropTooShort(data *routedata.Data) []string {
	var out []string
	keep := func(segs []*routedata.Segment) []*routedata.Segment {
		var k []*routedata.Segment
		for _, s := range segs {
			if !tooShort(s) {
				k = append(k, s)
			}
		}
		return k
	}
	for _, key := range data.Keys {
		sec := data.Sections[key]
		seen := map[*routedata.Segment]bool{}
		for _, rk := range sec.RouteKeys {
			r := sec.Routes[rk]
			for _, s := range r.All {
				if tooShort(s) && !seen[s] {
					seen[s] = true
					out = append(out, fmt.Sprintf("GPT%s %q", key.Code(), s.Raw))
				}
			}
			r.All = keep(r.All)
			for _, md := range r.Modes {
				md.Segments = keep(md.Segments)
			}
		}
	}
	return out
}
