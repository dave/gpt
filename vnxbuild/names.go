package vnxbuild

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dave/gpt/globals"
	"github.com/dave/gpt/routedata"
)

// The GPT names carry codes that make map labels long (Dave, 2026-10-08:
// "leave a lot of that junky data out of the names"). This file makes the
// short names; the codes are dropped (#889), and kept out of the notes
// (#161; cleanup.go), the marks in words go to its notes, and the elevation
// to its position. Records are still seeded by the RAW name (keywordRecords,
// recordFields), so the fixture's field values and rule hits do not move when
// a name does.

// pointNameRe is a section waypoint's name, "<tags> {<track group>}
// [<km>/<elevation>] (<local name>)" (GPT Hikers Manual 3.3.4.7). The local
// name is optional.
var pointNameRe = regexp.MustCompile(`^(.*?)\s*\{([^}]*)\}\s*\[([^/\]]*)/([^\]]*)\]\s*(?:\((.*)\))?\s*$`)

// markWords are the marks a GPT tag can end with, in plain words. "$" is a
// place that charges (the trail notes report camping fees at "Camp $"
// waypoints), "$$$" a costly one (hotels and lodges), and "?" a waypoint
// nobody has confirmed (for example "Bridge ? ... (destroyed in 2023,
// unclear if rebuilt)"). The GPT documentation does not define them.
var markWords = map[string]string{
	"$":   "costs money",
	"$$":  "costs money, mid price",
	"$$$": "costs money, high price",
	"?":   "not confirmed",
}

// sectionPointName is a section waypoint's short name ("Camp, Lake (Laguna
// Dial)"), its notes (the marks in words, or none), and its elevation in
// metres. Its track group and kilometre are dropped (#889), but a name
// without them is still an error: the source's shape has changed.
func sectionPointName(raw string) (name, notes string, ele float64, err error) {
	m := pointNameRe.FindStringSubmatch(raw)
	if m == nil {
		return "", "", 0, fmt.Errorf("section waypoint %q does not match \"<tags> {<group>} [<km>/<elevation>] (<name>)\"", raw)
	}
	tags, group, km, eleText, desc := m[1], m[2], m[3], m[4], strings.TrimSpace(m[5])
	ele, err = strconv.ParseFloat(eleText, 64)
	if err != nil {
		return "", "", 0, fmt.Errorf("section waypoint %q: elevation %q: %w", raw, eleText, err)
	}
	var names, lines []string
	for _, tag := range strings.Split(tags, ",") {
		words := strings.Fields(tag)
		var marks []string
		for len(words) > 0 && strings.Trim(words[len(words)-1], "$?") == "" {
			marks = append([]string{words[len(words)-1]}, marks...)
			words = words[:len(words)-1]
		}
		if len(words) == 0 {
			return "", "", 0, fmt.Errorf("section waypoint %q: tag %q has no word", raw, tag)
		}
		t := strings.Join(words, " ")
		for _, mk := range marks {
			w, ok := markWords[mk]
			if !ok {
				return "", "", 0, fmt.Errorf("section waypoint %q: unknown mark %q", raw, mk)
			}
			lines = append(lines, t+": "+w)
		}
		// "X" marks a junction (Dave, 2026-11-01): its Junction record says
		// so, and the name leaves it out.
		if !strings.EqualFold(t, "x") {
			names = append(names, t)
		}
	}
	name = strings.Join(names, ", ")
	switch {
	case desc != "" && name == "":
		name = desc
	case desc != "":
		name += " (" + desc + ")"
	}
	if strings.TrimSpace(group) == "" || strings.TrimSpace(km) == "" {
		return "", "", 0, fmt.Errorf("section waypoint %q has no track group or kilometre", raw)
	}
	return name, strings.Join(lines, "\n"), ele, nil
}

var (
	// importantPrefixRe is one leading code part of an Important Information
	// name: a track code ("GPT03-04", "GPT37H-01A"), with or without a colon,
	// or a direction with its colon ("Sobo:", "Nobo:", "Estbo:", "Wesbo:").
	importantPrefixRe = regexp.MustCompile(`^(?:GPT[0-9]{2}[HP]?(?:-[0-9A-Z]+)?(?:\s*:\s*|\s+)|(?:Sobo|Nobo|SOBO|NOBO|Estbo|Wesbo)\s*:\s*)`)
	trailingGroupsRe  = regexp.MustCompile(`^(.*?)\s*\{([^}]*)\}\s*$`)
)

// importantName is an Important Information note without its leading code
// part and its trailing section list: "GPT03-04 Sobo: Descent with faster
// access to water {03}" is "Descent with faster access to water". The codes
// are dropped (#889), and the direction and route go to its Note or Hazard
// (importantRecords).
func importantName(raw string) (string, error) {
	s := raw
	if m := trailingGroupsRe.FindStringSubmatch(s); m != nil {
		s = m[1]
	}
	for {
		loc := importantPrefixRe.FindStringIndex(s)
		if loc == nil {
			break
		}
		s = s[loc[1]:]
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return "", fmt.Errorf("important information %q has no text after its codes", raw)
	}
	return s, nil
}

// resupplyName is a resupply location without its section list, which is
// dropped (#889): "Cameron {60P, 61, 62}" is "Cameron". A name with no list
// is an error: the source's shape has changed.
func resupplyName(raw string) (string, error) {
	m := trailingGroupsRe.FindStringSubmatch(raw)
	if m == nil {
		return "", fmt.Errorf("resupply location %q has no {sections}", raw)
	}
	return m[1], nil
}

// geographicName takes a trailing "?" off a place name; the notes say the
// name is not confirmed.
func geographicName(raw string) (name, notes string) {
	if s, ok := strings.CutSuffix(raw, " ?"); ok {
		return s, "Name not confirmed"
	}
	return raw, ""
}

// highlightName is a route's name as the GPT tool's Gaia export gives it
// (routedata SaveGaia), without the "GPTnn " prefix the network already
// shows: "Laguna Dial", "Option 2 G", "Variant A (Seno Ventisquiero)",
// "Northbound hiking alternatives 1".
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

var wordRe = regexp.MustCompile(`\p{L}+`)
