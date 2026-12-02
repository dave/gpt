package vnxbuild

import (
	"fmt"
	"sort"
	"strings"

	"github.com/dave/vnx/go/pkg/vnx"
)

// A sample rule's name says what it does: "<match> → <effect>". The match is written by hand; the
// effect is made from the rule's own style, so the name cannot drift from
// what the rule does. Every value the rule sets is listed, line, then card,
// then markers. A key, value, hue or icon this file has no word for fails the
// build: there is no fallback word.

// hueWords is the colour word for each hue the sample rules use.
var hueWords = map[int]string{0: "red", 4: "red", 30: "orange", 42: "amber", 55: "yellow", 140: "green", 210: "blue", 285: "purple", 330: "pink"}

// iconWords is the word for each icon the sample rules use.
var iconWords = map[string]string{
	"lucide:mountain-snow":       "pass",
	"lucide:waves":               "wading",
	"lucide:milestone":           "bridge",
	"lucide:cable-car":           "zipline",
	"lucide:warehouse":           "barn",
	"lucide:building":            "cabin",
	"lucide:house":               "house",
	"lucide:kayak":               "put-in",
	"lucide:life-buoy":           "rapids",
	"lucide:anchor":              "pier",
	"lucide:ship":                "ferry",
	"lucide:split":               "junction",
	"lucide:mountain":            "summit",
	"lucide:binoculars":          "binoculars",
	"lucide:landmark":            "obelisk",
	"lucide:flag":                "flag",
	"lucide:flag-triangle-right": "flag",
	"lucide:signpost":            "guidepost",
	"lucide:bus":                 "bus",
	"lucide:plane-takeoff":       "plane",
	"lucide:shield-check":        "ranger",
	"lucide:siren":               "police",
	"lucide:stamp":               "border",
	"lucide:snowflake":           "glacier",
	"lucide:bath":                "hot spring",
	"lucide:door-open":           "gate",
	"lucide:fence":               "fence",
	"lucide:droplets":            "lake",
	"lucide:circle-alert":        "warning",
	"lucide:message-circle":      "speech",
}

// defaultLineWidth is the app's default line width. A width near it (3 to 5) has
// no word; 2 or less is "thin", 6 or more "thick".
const defaultLineWidth = 4

var intensityWords = map[string]string{"pale": "pale", "normal": "", "intense": "bright"}

func hueWord(v any) (string, error) {
	h, ok := v.(int)
	if !ok {
		return "", fmt.Errorf("hue %v is not a whole number", v)
	}
	w, ok := hueWords[h]
	if !ok {
		return "", fmt.Errorf("hue %d has no colour word", h)
	}
	return w, nil
}

func intensityWord(v any) (string, error) {
	w, ok := intensityWords[fmt.Sprint(v)]
	if !ok {
		return "", fmt.Errorf("intensity %v has no word", v)
	}
	return w, nil
}

func yesNo(v any, yes, no string) (string, error) {
	switch v {
	case "yes":
		return yes, nil
	case "no":
		return no, nil
	}
	return "", fmt.Errorf("%v is not yes or no", v)
}

// phrase joins the non-empty words with spaces.
func phrase(words ...string) string {
	var out []string
	for _, w := range words {
		if w != "" {
			out = append(out, w)
		}
	}
	return strings.Join(out, " ")
}

// lineEffect is a line group in words: "bright thin red dashed line", then
// "no stripe", the casing and the name.
func lineEffect(l look) ([]string, error) {
	var intensity, width, colour, stripe string
	var err error
	for _, k := range sortedLookKeys(l) {
		v := l[k]
		switch k {
		case "hue":
			colour, err = hueWord(v)
		case "intensity":
			intensity, err = intensityWord(v)
		case "width":
			w, ok := v.(int)
			switch {
			case !ok || w < 1:
				err = fmt.Errorf("width %v", v)
			case w <= 2:
				width = "thin"
			case w >= 6:
				width = "thick"
			case w >= defaultLineWidth-1 && w <= defaultLineWidth+1:
			}
		case "stripe":
			switch v {
			case "dashes":
				stripe = "dashed"
			case "dots":
				stripe = "dotted"
			case "none":
			default:
				err = fmt.Errorf("stripe %v has no word", v)
			}
		case "casing", "show-name":
		default:
			err = fmt.Errorf("line key %q has no word", k)
		}
		if err != nil {
			return nil, err
		}
	}
	var out []string
	if p := phrase(intensity, width, colour, stripe); p != "" {
		out = append(out, p+" line")
	}
	if v, ok := l["stripe"]; ok && v == "none" {
		out = append(out, "no stripe")
	}
	if v, ok := l["casing"]; ok {
		switch v {
		case "dark", "light":
			out = append(out, fmt.Sprint(v)+" casing")
		default:
			return nil, fmt.Errorf("casing %v has no word", v)
		}
	}
	if v, ok := l["show-name"]; ok {
		w, err := yesNo(v, "name", "no name")
		if err != nil {
			return nil, fmt.Errorf("show-name: %w", err)
		}
		out = append(out, w)
	}
	return out, nil
}

// cardEffect is a card record in words: card, importance.
func cardEffect(l look) ([]string, error) {
	for k := range l {
		if k != "show-card" && k != "importance" {
			return nil, fmt.Errorf("card key %q has no word", k)
		}
	}
	var out []string
	if v, ok := l["show-card"]; ok {
		w, err := yesNo(v, "card", "no card")
		if err != nil {
			return nil, fmt.Errorf("show-card: %w", err)
		}
		out = append(out, w)
	}
	if v, ok := l["importance"]; ok {
		n, isInt := v.(int)
		if !isInt {
			return nil, fmt.Errorf("importance %v is not a whole number", v)
		}
		// Signed, as a boost is: 0 is the default.
		imp := fmt.Sprintf("%+d", n)
		if n == 0 {
			imp = "0"
		}
		out = append(out, "importance "+imp)
	}
	return out, nil
}

// markEffect is one mark in words: "pale blue wading icon", "+2 boost", or
// "no marker". data is whether it is a marker.data entry: one with no icon
// keeps its type's icon (the type marker layer), so it is named by
// what it changes, "bright marker" or "pale marker". An item mark with no
// icon, and a shown data mark that changes nothing, are errors.
func markEffect(m map[string]any, data bool) ([]string, error) {
	var intensity, colour, icon string
	var boost []string
	hidden, secondary := false, false
	var err error
	for _, k := range sortedLookKeys(m) {
		v := m[k]
		switch k {
		case "hue":
			colour, err = hueWord(v)
		case "intensity":
			intensity, err = intensityWord(v)
		case "icon":
			w, ok := iconWords[fmt.Sprint(v)]
			if !ok {
				err = fmt.Errorf("icon %v has no word", v)
			}
			icon = w
		case "outline":
			if v != "circle" {
				err = fmt.Errorf("outline %v has no word", v)
			}
		case "marker-type":
			switch v {
			case "primary":
			case "secondary":
				secondary = true
			case "none":
				hidden = true
			default:
				err = fmt.Errorf("marker-type %v", v)
			}
		case "boost":
			n, ok := v.(int)
			if !ok {
				err = fmt.Errorf("boost %v is not a whole number", v)
			}
			boost = []string{fmt.Sprintf("%+d boost", n)}
		default:
			err = fmt.Errorf("mark key %q has no word", k)
		}
		if err != nil {
			return nil, err
		}
	}
	if hidden {
		return append([]string{"no marker"}, boost...), nil
	}
	if icon == "" {
		if !data {
			return nil, fmt.Errorf("a shown mark with no icon")
		}
		sec := ""
		if secondary {
			sec = "secondary"
		}
		if intensity == "" && colour == "" && sec == "" && boost == nil {
			return nil, fmt.Errorf("a shown data mark that changes nothing")
		}
		return append([]string{phrase(intensity, colour, sec, "marker")}, boost...), nil
	}
	if secondary {
		icon += " secondary"
	}
	return append([]string{phrase(intensity, colour, icon, "icon")}, boost...), nil
}

// ruleEffect is a rule's action in words: its style records in the order
// line, card, marker.item, marker.data (the app's order). A behaviour, a record of another type, a
// second record of one type, or a record that is not an object with its
// "@type" has no word and is an error.
func ruleEffect(r map[string]any) (string, error) {
	var out []string
	if x, ok := r["behaviour"]; ok {
		w, err := behaviourEffect(x)
		if err != nil {
			return "", err
		}
		out = append(out, w...)
	}
	recs := map[string]look{}
	if x, ok := r["style"]; ok {
		style, ok := x.([]any)
		if !ok {
			return "", fmt.Errorf("style is a %T, not a list", x)
		}
		for _, y := range style {
			rec, ok := y.(map[string]any)
			if !ok {
				return "", fmt.Errorf("a style record is a %T, not an object", y)
			}
			typ, err := required(rec, vnx.TypeKey, "a style record", asString)
			if err != nil {
				return "", err
			}
			switch typ {
			case typeStyleLine, typeStyleCard, typeStyleItemMarkers, typeStyleDataMarkers:
			default:
				return "", fmt.Errorf("style record %q has no word", typ)
			}
			if _, dup := recs[typ]; dup {
				return "", fmt.Errorf("two %s records", typ)
			}
			body := look{}
			for k, v := range rec {
				if k != vnx.TypeKey {
					body[k] = v
				}
			}
			recs[typ] = body
		}
	}
	if l, ok := recs[typeStyleLine]; ok {
		w, err := lineEffect(l)
		if err != nil {
			return "", err
		}
		out = append(out, w...)
	}
	if l, ok := recs[typeStyleCard]; ok {
		w, err := cardEffect(l)
		if err != nil {
			return "", err
		}
		out = append(out, w...)
	}
	for _, typ := range []string{typeStyleItemMarkers, typeStyleDataMarkers} {
		body, ok := recs[typ]
		if !ok {
			continue
		}
		w, err := markersEffect(typ, body)
		if err != nil {
			return "", fmt.Errorf("%s: %w", typ, err)
		}
		out = append(out, w...)
	}
	if len(out) == 0 {
		return "", fmt.Errorf("the rule sets nothing")
	}
	return strings.Join(out, ", "), nil
}

// markersEffect is a marker.item or marker.data record in words, one
// mark per entry in type order. An entry is {type, marker}; a marker.data
// entry may also carry marker-type and boost.
func markersEffect(typ string, body look) ([]string, error) {
	for k := range body {
		if k != "markers" {
			return nil, fmt.Errorf("key %q has no word", k)
		}
	}
	list, ok := body["markers"].([]any)
	if !ok {
		return nil, fmt.Errorf("markers is a %T, not a list", body["markers"])
	}
	byType := map[string]map[string]any{}
	for _, x := range list {
		e, ok := x.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("an entry is a %T, not an object", x)
		}
		t, ok := e["type"].(string)
		if !ok || t == "" {
			return nil, fmt.Errorf("an entry with no type")
		}
		if _, dup := byType[t]; dup {
			return nil, fmt.Errorf("two entries for %q", t)
		}
		mark := map[string]any{}
		for k, v := range e {
			switch {
			case k == "type":
			case k == "marker":
				m, ok := v.(map[string]any)
				if !ok {
					return nil, fmt.Errorf("%q: marker is a %T, not an object", t, v)
				}
				for mk, mv := range m {
					if mk == "marker-type" || mk == "boost" {
						return nil, fmt.Errorf("%q: marker key %q has no word", t, mk)
					}
					mark[mk] = mv
				}
			case (k == "marker-type" || k == "boost") && typ == typeStyleDataMarkers:
				mark[k] = v
			default:
				return nil, fmt.Errorf("%q: entry key %q has no word", t, k)
			}
		}
		byType[t] = mark
	}
	var out []string
	for _, t := range sortedLookKeys(byType) {
		w, err := markEffect(byType[t], typ == typeStyleDataMarkers)
		if err != nil {
			return nil, fmt.Errorf("%q: %w", t, err)
		}
		out = append(out, w...)
	}
	return out, nil
}

func sortedLookKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// nameRules gives each rule its name, "<match> → <effect>", from the match
// phrase in its "name" and its style, and refuses a duplicate. It returns
// the longest name.
func nameRules(rules []any) (string, error) {
	seen := map[string]bool{}
	longest := ""
	for _, x := range rules {
		r, err := asMap(x, "a rule")
		if err != nil {
			return "", err
		}
		match, err := required(r, "name", "a rule", asString)
		if err != nil {
			return "", err
		}
		effect, err := ruleEffect(r)
		if err != nil {
			return "", fmt.Errorf("rule %q: %w", match, err)
		}
		name := match + " → " + effect
		if seen[name] {
			return "", fmt.Errorf("two rules are named %q", name)
		}
		seen[name] = true
		r["name"] = name
		if len([]rune(name)) > len([]rune(longest)) {
			longest = name
		}
	}
	return longest, nil
}

// behaviourEffect is a rule's behaviour record in words: only close is used.
func behaviourEffect(x any) ([]string, error) {
	rec, err := asMap(x, "the behaviour")
	if err != nil {
		return nil, err
	}
	if t, err := required(rec, vnx.TypeKey, "the behaviour", asString); err != nil {
		return nil, err
	} else if t != typeBehaviour {
		return nil, fmt.Errorf("the behaviour record is %q, want %s", t, typeBehaviour)
	}
	var out []string
	for k, v := range rec {
		if k == vnx.TypeKey {
			continue
		}
		if k != "close" {
			return nil, fmt.Errorf("behaviour key %q has no word", k)
		}
		w, err := yesNo(v, "close", "open")
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("the behaviour sets nothing")
	}
	return out, nil
}
