package vnxbuild

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/dave/gpt/kml"
	"github.com/dave/gpt/routedata"
	"github.com/dave/vnx/go/pkg/vnx"
)

// bareTags are the tags whose record shows as a row with the tag's own word
// and nothing else: a point named by these alone would repeat its card rows,
// so it has no name (lead ruling 2026-10-08). Each tag type's own word is one
// too ("Gate", "Hot spring": tagTypeWords, #1092).
var bareTags = func() map[string]bool {
	m := map[string]bool{"x": true, "water": true, "settlement": true, "pass": true, "camp": true, "shop": true}
	for w := range tagTypeWords() {
		m[w] = true
	}
	return m
}()

// sectionPoint is a section waypoint with its short name, its notes (the
// marks in words) and its records. Its track group and kilometre are dropped
// (#889).
func sectionPoint(w routedata.Waypoint, c *cleanupCounts) (vnx.Point, error) {
	name, notes, ele, err := sectionPointName(w.Name)
	if err != nil {
		return vnx.Point{}, err
	}
	recs, err := sectionRecords(w.Name)
	if err != nil {
		return vnx.Point{}, err
	}
	if m := pointNameRe.FindStringSubmatch(w.Name); m != nil && strings.TrimSpace(m[5]) == "" {
		bare := true
		for _, tag := range strings.Split(m[1], ",") {
			// A tag's marks ("Camp ?", "Camp $") are its notes, not its
			// word: "Camp ?" is as bare as "Camp".
			if t := strings.ToLower(strings.TrimRight(tag, " $?")); !bareTags[strings.TrimSpace(t)] {
				bare = false
			}
		}
		if bare {
			name = ""
		}
	}
	return vnx.Point{
		Name: name,
		At:   vnx.Position{Lon: w.Lon, Lat: w.Lat, Ele: &ele},
		Data: c.ownNotes(notes, recs),
	}, nil
}

type library struct {
	folders   []vnx.Folder
	waypoints []*vnx.Point
	towns     map[string]*libraryTown // resupply towns by normalised name
	names     []*libraryName          // every place name the notes can link
}

type libraryTown struct {
	w      *vnx.Point
	placed []*placedNote
}

type libraryName struct {
	key      string // normalised
	lat, lon float64
}

// libraryWaypoints reads the KMZ's Points folders other than "Waypoints by
// Section", which routedata does not keep:
//
//   - Resupply Locations: the towns, as library waypoints with a Settlement
//     record, in "Resupply towns".
//   - Geographic Designations: place names, as plain library waypoints in
//     "Place names", hidden at first: there are 2,512 of them.
//   - Regular Start / End Points: a point "Start of GPT10" or "End of GPT10"
//     in that section's network.
//   - Important Information: a point in the first section it names, with a
//     Hazard or a Note (importantRecords).
//   - Optional Start / End Points are left out: the route highlights start
//     and end there already.
func libraryWaypoints(root kml.Root, secs map[string]*sectionBuild, h *Heights, st *Stats) (*library, error) {
	folders := root.Document.Folders
	if len(folders) == 1 && folders[0].Name == "GPT Master" {
		folders = folders[0].Folders
	}
	var points *kml.Folder
	for _, f := range folders {
		if f.Name == "Points" {
			points = f
		}
	}
	if points == nil {
		return nil, fmt.Errorf("the KMZ has no Points folder")
	}
	lib := &library{towns: map[string]*libraryTown{}}
	townsID, namesID := gptFolder+"/resupply-towns", gptFolder+"/place-names"
	lib.folders = []vnx.Folder{
		{ID: townsID, Name: "Resupply towns", Parent: gptFolder},
		{ID: namesID, Name: "Place names", Parent: gptFolder, Hidden: true},
	}
	for _, f := range points.Folders {
		if f.Name == "Waypoints by Section" {
			continue
		}
		if len(f.Folders) > 0 {
			return nil, fmt.Errorf("points folder %q has sub-folders, which this tool does not expect", f.Name)
		}
		for _, p := range f.Placemarks {
			if p.Point == nil {
				return nil, fmt.Errorf("placemark %q in %q is not a point", p.Name, f.Name)
			}
			pos := p.Point.Pos()
			// The KMZ's own altitudes are not kept: every height is SRTM's.
			ele, err := h.GetElevation(nil, pos.Lat, pos.Lon)
			if err != nil {
				return nil, fmt.Errorf("points folder %q, placemark %q: %w", f.Name, p.Name, err)
			}
			at := vnx.Position{Lon: pos.Lon, Lat: pos.Lat, Ele: &ele}
			st.Library[f.Name]++
			switch f.Name {
			case "Resupply Locations":
				name, err := resupplyName(p.Name)
				if err != nil {
					return nil, err
				}
				w := &vnx.Point{Folder: townsID, Name: name, At: at,
					Data: []vnx.Record{rec(typeSettlement, nil)}}
				lib.waypoints = append(lib.waypoints, w)
				lib.towns[normName(name)] = &libraryTown{w: w}
				lib.names = append(lib.names, &libraryName{key: normName(name), lat: pos.Lat, lon: pos.Lon})
				st.LibraryRecs[typeSettlement]++
			case "Geographic Designations":
				name, notes := geographicName(p.Name)
				lib.waypoints = append(lib.waypoints, &vnx.Point{Folder: namesID, Name: name, At: at, Data: st.Cleanup.ownNotes(notes, nil)})
				lib.names = append(lib.names, &libraryName{key: normName(name), lat: pos.Lat, lon: pos.Lon})
			case "Regular Start / End Points":
				m := startEndRe.FindStringSubmatch(p.Name)
				if m == nil {
					return nil, fmt.Errorf("regular start/end point %q does not read \"GPTnn [hiking|packrafting] start|end\"", p.Name)
				}
				sb, ok := secs[m[1]]
				if !ok {
					return nil, fmt.Errorf("regular start/end point %q: no section %s", p.Name, m[1])
				}
				name := map[string]string{"start": "Start", "end": "End"}[m[4]] + " of GPT" + m[1]
				if d := map[string]string{"N": "northbound", "S": "southbound"}[m[2]]; d != "" {
					name += " " + d
				}
				if m[3] != "" {
					name += ", " + m[3] + " route"
				}
				sb.net.Points = append(sb.net.Points, vnx.Point{Name: name, At: at,
					Data: []vnx.Record{rec(gptTrailheadType, nil)}})
			case "Important Information":
				name, err := importantName(p.Name)
				if err != nil {
					return nil, err
				}
				sb := importantSection(p.Name, pos.Lat, pos.Lon, secs)
				if sb == nil {
					return nil, fmt.Errorf("important information %q names no section the KMZ has", p.Name)
				}
				sb.net.Points = append(sb.net.Points, vnx.Point{Name: name, At: at, Data: importantRecords(p.Name, name)})
			case "Optional Start / End Points":
			default:
				return nil, fmt.Errorf("points folder %q is not one this tool knows", f.Name)
			}
		}
	}
	return lib, nil
}

// startEndRe reads a regular start or end point: "GPT10 start", "GPT16
// hiking end", "GPT22N packrafting start" (the northbound page of GPT22).
var startEndRe = regexp.MustCompile(`^GPT([0-9]{2}[HP]?)([NS]?) (?:(hiking|packrafting) )?(start|end)$`)

func slug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
				b.WriteByte('-')
			}
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}
