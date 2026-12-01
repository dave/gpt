package vnxbuild

import (
	"fmt"
	"math"
	"regexp"
	"strings"

	"github.com/dave/vnx/go/pkg/merge"
	"github.com/dave/vnx/go/pkg/vnx"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
	"unicode"
)

// The KMZ's Important Information points are the author's notes on the map:
// "GPT03-02 Sobo: Option 2 avoids fording lower Rio Claro {03}". Each one is a
// point in the first section its braces name, named by its text without its
// codes (importantName). A warning gets a Hazard, any other note a Note. The
// record says who it is for, the direction and the route, so it never
// repeats the point's name.

// importantHazardRe finds a warning: a danger, an obstacle, or a place where
// a hiker is not welcome. Read by Claude against all 176 notes (2026-10-31).
var importantHazardRe = regexp.MustCompile(`(?i)danger|mortal|conflict|right.of.way|not permitted|permit|illegal|aggressive|agressive|extortion|avoid!|do not|not cross|no entry|locked|destroyed|damaged|overgrown|closed|not fordable|clamber|clamper|crampling|scrambl|exposed|tidal|military|unsafe|caution|windy|snow bridge|life-threatening|exit only|not safe|escorted|marihuana|mahriuana`)

var importantRouteRe = regexp.MustCompile(`^GPT([0-9]{2}[HP]?)(?:-([0-9]{2})?([A-Z]{0,2}))?`)

var importantDirs = map[string]string{
	"sobo": "Southbound", "nobo": "Northbound", "estbo": "Eastbound", "wesbo": "Westbound",
}

var importantDirRe = regexp.MustCompile(`(?i)\b(sobo|nobo|estbo|wesbo)\b\s*:`)

func importantRecords(raw, name string) []vnx.Record {
	var who []string
	if m := importantDirRe.FindStringSubmatch(raw); m != nil {
		who = append(who, importantDirs[strings.ToLower(m[1])])
	}
	if m := importantRouteRe.FindStringSubmatch(raw); m != nil {
		r := "GPT" + m[1]
		switch {
		case m[2] != "" && m[3] != "":
			r += " Option " + strings.TrimLeft(m[2], "0") + ", Variant " + m[3]
		case m[2] != "":
			r += " Option " + strings.TrimLeft(m[2], "0")
		case m[3] != "":
			r += " Variant " + m[3]
		default:
			r += " regular route"
		}
		who = append(who, r)
	}
	text := "Both directions"
	if len(who) > 0 {
		text = strings.Join(who, ", ")
	}
	typ := typeNote
	if importantHazardRe.MatchString(raw) {
		typ = typeHazard
	}
	return []vnx.Record{rec(typ, map[string]any{mainField(typ): text})}
}

// importantSection is the section an Important Information point belongs to:
// the first its braces name ("{09, 10}"), else the one with the nearest point.
func importantSection(raw string, lat, lon float64, secs map[string]*sectionBuild) *sectionBuild {
	if m := trailingGroupsRe.FindStringSubmatch(raw); m != nil {
		first := strings.TrimSpace(strings.Split(m[2], ",")[0])
		if len(first) > 0 && first[0] >= '0' && first[0] <= '9' {
			if len(first) == 1 || first[1] < '0' || first[1] > '9' {
				first = "0" + first
			}
			if sb, ok := secs[strings.ToUpper(first)]; ok {
				return sb
			}
		}
	}
	var best *sectionBuild
	bestD := math.Inf(1)
	for _, sb := range secs {
		for _, p := range sb.net.Points {
			if d := merge.HaversineMetres(lat, lon, p.At.Lat, p.At.Lon); d < bestD {
				best, bestD = sb, d
			}
		}
	}
	return best
}

// normName is a place name for matching: lower case, without accents, and
// with single spaces.
func normName(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	out, _, err := transform.String(t, s)
	if err != nil {
		panic(fmt.Sprintf("normalising %q: %v", s, err))
	}
	return strings.Join(strings.Fields(strings.ToLower(out)), " ")
}
