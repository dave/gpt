package vnxbuild

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// The trail notes name places four ways. Each becomes a location link,
// `[text](geo:lat,lon)` (the notes feature's markdown; Dave, 2026-10-31: links
// go to locations, never to library items, so a deleted item breaks no link):
//
//   - a waypoint's own designation, "Bridge {10-01A} [9.0/1137]": the
//     waypoint with that track group, kilometre and elevation;
//   - a kilometre and elevation alone, "[14.5/1297]", "(0.1/951)", "at
//     32.1/1296": the one waypoint of the page's sections with both;
//   - a tag word and a kilometre, "Camp 107.6", "the puesto at km 14.5": the
//     one waypoint of the page's sections at that kilometre with that tag;
//   - decimal degrees, "-37.78871, -71.22362";
//   - degrees and minutes, "S 37° 45.301, W 71° 17.029", with or without
//     seconds.
//
// A designation whose waypoint is no longer in the track files is left as
// text.

// refPoint is a section waypoint a note can name.
type refPoint struct {
	Code     string // the section code
	Index    int    // the point's index in its section's network
	Raw      string
	Lat, Lon float64
}

type placeIndex struct {
	byDesignation map[string][]*refPoint // "10-01A|9.0|1137"
	byKmEle       map[string][]*refPoint // "10|14.5|1297": section code, km, elevation
	byKm          map[string][]*refPoint // "10|14.5": section code, km
}

func newPlaceIndex() *placeIndex {
	return &placeIndex{byDesignation: map[string][]*refPoint{}, byKmEle: map[string][]*refPoint{}, byKm: map[string][]*refPoint{}}
}

func (x *placeIndex) add(p *refPoint) {
	m := pointNameRe.FindStringSubmatch(p.Raw)
	if m == nil {
		return
	}
	group, km, ele := strings.ToUpper(strings.TrimSpace(m[2])), strings.TrimSpace(m[3]), strings.TrimSpace(m[4])
	k := group + "|" + km + "|" + ele
	x.byDesignation[k] = append(x.byDesignation[k], p)
	kms := []string{km}
	if a, _, ok := strings.Cut(km, "+"); ok {
		kms = append(kms, a) // "149.4+0.2": the hiking and packrafting kilometres
	}
	for _, k := range kms {
		k2 := p.Code + "|" + k + "|" + ele
		x.byKmEle[k2] = append(x.byKmEle[k2], p)
		k3 := p.Code + "|" + k
		x.byKm[k3] = append(x.byKm[k3], p)
	}
}

// one is the place a list of waypoints names: the first, when they all stand
// within 100 m of it (two tags of one place are two waypoints), else none.
func one(ps []*refPoint) *refPoint {
	if len(ps) == 0 {
		return nil
	}
	for _, p := range ps[1:] {
		if haversine(ps[0].Lat, ps[0].Lon, p.Lat, p.Lon) > 100 {
			return nil
		}
	}
	return ps[0]
}

type textRef struct {
	Start, End int    // byte span in the paragraph
	Text       string // the span's text (set by unitRefs)
	Point      *refPoint
	Lat, Lon   float64
}

var (
	designationRe = regexp.MustCompile(`\{\s*([0-9]{1,2}[HPhp]?(?:-[0-9A-Za-z]+)?)\s*\}\s*[\[(]\s*([0-9]+\.[0-9])\s*/\s*([0-9]{1,4})\s*[\])]`)
	kmEleRe       = regexp.MustCompile(`[\[(]?\b([0-9]{1,3}\.[0-9])\s*/\s*([0-9]{2,4})\b[\])]?`)
	decimalRe     = regexp.MustCompile(`(-?[0-9]{2}\.[0-9]{3,})\s*°?\s*([NS])?\s*[,;/ ]\s*(-?[0-9]{2,3}\.[0-9]{3,})\s*°?\s*([EW])?`)
	tagKmRe       = regexp.MustCompile(`(?i)\b(camp|water|pass|ford|bridge|puesto|settler|refuge|lodging|shop|settlement|gate|lake|port|summit|trailhead|x)\s+(?:at\s+)?(?:km\s*)?([0-9]{1,3}\.[0-9])\b`)
	dmRe          = regexp.MustCompile(dmCoord("NS", "2") + `\s*[,;]?\s*` + dmCoord("EW", "2,3"))
)

// dmCoord is one degrees-and-minutes coordinate, its groups the hemisphere,
// degrees, decimal minutes or whole minutes, and seconds. Decimal minutes
// take no seconds, and seconds need their mark: "W 71°41.7178' 100m" is not
// 100 seconds (GPT23).
func dmCoord(hemis, degDigits string) string {
	return `([` + hemis + `])\s*([0-9]{` + degDigits + `})\s*°\s*` +
		`(?:([0-9]{1,2}[.,][0-9]+)\s*['’′]?|([0-9]{1,2})(?:\s*['’′])?(?:\s*([0-9]{1,2}(?:[.,][0-9]+)?)\s*(?:"|”|″|''))?)`
}

// inPatagonia is the box every GPT location is in.
func inPatagonia(lat, lon float64) bool {
	return lat > -56 && lat < -30 && lon > -77 && lon < -63
}

// findRefs is every place a paragraph names, in order, without overlaps.
// codes are the sections whose pages hold it.
func (x *placeIndex) findRefs(para string, codes []string) ([]textRef, error) {
	var out []textRef
	taken := func(s, e int) bool {
		for _, r := range out {
			if s < r.End && e > r.Start {
				return true
			}
		}
		return false
	}
	for _, m := range designationRe.FindAllStringSubmatchIndex(para, -1) {
		group := strings.ToUpper(para[m[2]:m[3]])
		if p := one(x.byDesignation[group+"|"+para[m[4]:m[5]]+"|"+para[m[6]:m[7]]]); p != nil {
			out = append(out, textRef{Start: m[0], End: m[1], Point: p, Lat: p.Lat, Lon: p.Lon})
		}
	}
	for _, m := range dmRe.FindAllStringSubmatchIndex(para, -1) {
		if taken(m[0], m[1]) {
			continue
		}
		g := func(i int) string {
			if m[2*i] < 0 {
				return ""
			}
			return strings.ReplaceAll(para[m[2*i]:m[2*i+1]], ",", ".")
		}
		lat, err := dms(g(2), g(3)+g(4), g(5))
		if err != nil {
			return nil, err
		}
		lon, err := dms(g(7), g(8)+g(9), g(10))
		if err != nil {
			return nil, err
		}
		if g(1) == "S" {
			lat = -lat
		}
		if g(6) == "W" {
			lon = -lon
		}
		if inPatagonia(lat, lon) {
			out = append(out, textRef{Start: m[0], End: trimEnd(para, m[0], m[1]), Lat: lat, Lon: lon})
		}
	}
	for _, m := range decimalRe.FindAllStringSubmatchIndex(para, -1) {
		if taken(m[0], m[1]) {
			continue
		}
		lat, err := strconv.ParseFloat(para[m[2]:m[3]], 64)
		if err != nil {
			return nil, err
		}
		lon, err := strconv.ParseFloat(para[m[6]:m[7]], 64)
		if err != nil {
			return nil, err
		}
		if m[4] >= 0 && para[m[4]:m[5]] == "S" || lat > 0 {
			lat = -math.Abs(lat)
		}
		if m[8] >= 0 && para[m[8]:m[9]] == "W" || lon > 0 {
			lon = -math.Abs(lon)
		}
		if inPatagonia(lat, lon) {
			out = append(out, textRef{Start: m[0], End: trimEnd(para, m[0], m[1]), Lat: lat, Lon: lon})
		}
	}
	for _, m := range kmEleRe.FindAllStringSubmatchIndex(para, -1) {
		if taken(m[0], m[1]) {
			continue
		}
		var hits []*refPoint
		for _, c := range codes {
			hits = append(hits, x.byKmEle[c+"|"+para[m[2]:m[3]]+"|"+para[m[4]:m[5]]]...)
		}
		if p := one(hits); p != nil {
			out = append(out, textRef{Start: m[0], End: m[1], Point: p, Lat: p.Lat, Lon: p.Lon})
		}
	}
	for _, m := range tagKmRe.FindAllStringSubmatchIndex(para, -1) {
		if taken(m[0], m[1]) || strings.HasPrefix(strings.TrimLeft(para[m[1]:], " "), "/") {
			continue
		}
		word := strings.ToLower(para[m[2]:m[3]])
		var hits []*refPoint
		for _, c := range codes {
			for _, p := range x.byKm[c+"|"+para[m[4]:m[5]]] {
				if hasTag(p.Raw, word) {
					hits = append(hits, p)
				}
			}
		}
		if p := one(hits); p != nil {
			out = append(out, textRef{Start: m[0], End: m[1], Point: p, Lat: p.Lat, Lon: p.Lon})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out, nil
}

// hasTag reports whether a waypoint's designation holds a tag word.
func hasTag(raw, word string) bool {
	m := pointNameRe.FindStringSubmatch(raw)
	if m == nil {
		return false
	}
	for _, w := range wordRe.FindAllString(strings.ToLower(m[1]), -1) {
		if w == word {
			return true
		}
	}
	return false
}

func trimEnd(s string, start, end int) int {
	for end > start && strings.ContainsRune(" ,;", rune(s[end-1])) {
		end--
	}
	return end
}

// dms is degrees, minutes and seconds in degrees. Minutes and seconds may be
// empty (none written).
func dms(d, m, s string) (float64, error) {
	var v [3]float64
	for i, f := range []string{d, m, s} {
		if f == "" && i > 0 {
			continue
		}
		x, err := strconv.ParseFloat(f, 64)
		if err != nil {
			return 0, fmt.Errorf("degrees, minutes and seconds %q %q %q: %w", d, m, s, err)
		}
		v[i] = x
	}
	return v[0] + v[1]/60 + v[2]/3600, nil
}

func haversine(lat1, lon1, lat2, lon2 float64) float64 {
	const r = 6371000.0
	p1, p2 := lat1*math.Pi/180, lat2*math.Pi/180
	dp, dl := p2-p1, (lon2-lon1)*math.Pi/180
	a := math.Sin(dp/2)*math.Sin(dp/2) + math.Cos(p1)*math.Cos(p2)*math.Sin(dl/2)*math.Sin(dl/2)
	return 2 * r * math.Asin(math.Sqrt(a))
}
