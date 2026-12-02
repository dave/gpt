package vnxbuild

// The marker rows of each network's map key (not only the line looks). One row per
// marker look a custom type's record draws on one of the network's points
// or highlights, labelled with the rule that gives that look, or the type's
// label when no rule changes the type's marker. networkMarkRows predicts the
// rows from the records and the "GPT waypoints" and "GPT lines" rules;
// Viatrail's sample checks hold them to the marks the app draws.

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/dave/vnx/go/pkg/vnx"
)

// markLook is a marker's five drawn values, comparable.
type markLook struct {
	Icon      string
	Hue       int
	Intensity string
	Darkness  string
	Outline   string
}

// A marker sample's defaults, as the app's style values spell them.
const (
	intensityNormal = "normal"
	darknessNormal  = "normal"
	outlineNone     = "none"
	outlineCircle   = "circle"
)

func (m markLook) String() string {
	return fmt.Sprintf("%s hue %d %s %s outline %s", m.Icon, m.Hue, m.Intensity, m.Darkness, m.Outline)
}

// row is m as a key row: only the keys that differ from a marker sample's
// defaults (intensity and darkness normal, outline none).
func (m markLook) row(label string) string {
	q := fmt.Sprintf("icon=%s&hue=%d", m.Icon, m.Hue)
	if m.Intensity != intensityNormal {
		q += "&intensity=" + string(m.Intensity)
	}
	if m.Darkness != darknessNormal {
		q += "&darkness=" + string(m.Darkness)
	}
	if m.Outline != outlineNone {
		q += "&outline=" + string(m.Outline)
	}
	return fmt.Sprintf("| [](viatrail-style:marker?%s) | %s |", q, label)
}

// apply lays a rule's marker entry over m: icon, hue, intensity, darkness
// and outline. Any other key, or a value of the wrong type, is an error:
// the key would draw a look the map does not.
func (m *markLook) apply(mk map[string]any) error {
	for k, v := range mk {
		var ok bool
		switch k {
		case "icon":
			m.Icon, ok = v.(string)
		case "hue":
			m.Hue, ok = v.(int)
		case "intensity":
			m.Intensity, ok = v.(string)
		case "darkness":
			m.Darkness, ok = v.(string)
		case "outline":
			m.Outline, ok = v.(string)
		default:
			return fmt.Errorf("marker key %q: the map key does not know it", k)
		}
		if !ok {
			return fmt.Errorf("marker %s %v is %T", k, v, v)
		}
	}
	return nil
}

// customType is a data type that is not a built-in (app.viatrail.*): the
// key lists only these markers.
func customType(t string) bool { return t != "" && !strings.HasPrefix(t, "app.viatrail.") }

// markRule is one rule as the key reads it: the item types it applies to,
// its conditions, and for each type it keys, the marker it writes (nil when
// it writes none: the type marker stands).
type markRule struct {
	name     string
	items    []string
	conds    []cond
	matchAny bool
	marks    map[string]map[string]any
	// secondary is the types it gives marker type secondary.
	secondary []string
	// hidden is the types it gives marker type none: no marker draws.
	hidden []string
}

// gptMarkRules is every GPT rule that keys a custom type's marker, in rule
// order: a rule with a marker.data entry for the type, or a rule with no
// marker.data record whose conditions are all on one type with a type
// marker (typeMark writing nothing: its name still labels the look).
func gptMarkRules() ([]markRule, error) {
	lines, waypoints, _, err := gptRuleSets()
	if err != nil {
		return nil, err
	}
	var out []markRule
	for i, r := range append(lines, waypoints...) {
		what := fmt.Sprintf("rule %d", i+1)
		m, err := asMap(r, what)
		if err != nil {
			return nil, err
		}
		full, err := required(m, "name", what, asString)
		if err != nil {
			return nil, err
		}
		what = fmt.Sprintf("rule %q", full)
		// A rule's name is "<match> → <effect>" (nameRules): the key shows
		// the match.
		name, _, _ := strings.Cut(full, " → ")
		mr := markRule{name: name, marks: map[string]map[string]any{}}
		if mr.matchAny, err = optional(m, "match-any", what, asBool); err != nil {
			return nil, err
		}
		items, err := required(m, "item-types", what, asList)
		if err != nil {
			return nil, err
		}
		for _, it := range items {
			s, err := asString(it, what+" item type")
			if err != nil {
				return nil, err
			}
			mr.items = append(mr.items, s)
		}
		conds, err := optional(m, "conditions", what, asList)
		if err != nil {
			return nil, err
		}
		for _, c := range conds {
			cm, err := asMap(c, what+" condition")
			if err != nil {
				return nil, err
			}
			mr.conds = append(mr.conds, cond(cm))
		}
		hasData := false
		style, err := optional(m, "style", what, asList)
		if err != nil {
			return nil, err
		}
		for _, x := range style {
			rec, err := asMap(x, what+" style record")
			if err != nil {
				return nil, err
			}
			if rec[vnx.TypeKey] != typeStyleDataMarkers {
				continue
			}
			hasData = true
			entries, err := required(rec, "markers", what+" "+typeStyleDataMarkers, asList)
			if err != nil {
				return nil, err
			}
			for _, e := range entries {
				em, err := asMap(e, what+" marker entry")
				if err != nil {
					return nil, err
				}
				typ, err := required(em, "type", what+" marker entry", asString)
				if err != nil {
					return nil, err
				}
				mk, err := optional(em, "marker", what+" marker entry", asMap)
				if err != nil {
					return nil, err
				}
				mr.marks[typ] = mk
				switch em["marker-type"] {
				case "secondary":
					mr.secondary = append(mr.secondary, typ)
				case "none":
					mr.hidden = append(mr.hidden, typ)
				}
			}
		}
		if !hasData && len(mr.conds) > 0 {
			// A text condition has no type: such a rule keys no type marker.
			typ, err := optional(map[string]any(mr.conds[0]), "type", what+" condition", asString)
			if err != nil {
				return nil, err
			}
			_, marked := gptTypeMarkers[typ]
			same := marked
			for _, c := range mr.conds {
				same = same && c["type"] == typ
			}
			if same && slices.Contains(mr.items, "waypoint") {
				mr.marks[typ] = nil
			}
		}
		if len(mr.marks) > 0 {
			out = append(out, mr)
		}
	}
	return out, nil
}

// matches is whether r's conditions hold on an item of kind item with
// records recs. Only the data operators the GPT rules use are known; any
// other is an error, not a guess.
func (r markRule) matches(item string, recs []vnx.Record) (bool, error) {
	if !slices.Contains(r.items, item) {
		return false, nil
	}
	if len(r.conds) == 0 {
		return true, nil
	}
	for _, c := range r.conds {
		ok, err := condHolds(c, recs)
		if err != nil {
			return false, fmt.Errorf("rule %q: %w", r.name, err)
		}
		if ok && r.matchAny {
			return true, nil
		}
		if !ok && !r.matchAny {
			return false, nil
		}
	}
	return !r.matchAny, nil
}

func condHolds(c cond, recs []vnx.Record) (bool, error) {
	if c["field"] != "data" {
		return false, fmt.Errorf("condition on %v: the map key reads data conditions only", c["field"])
	}
	typ, err := required(map[string]any(c), "type", "data condition", asString)
	if err != nil {
		return false, err
	}
	// A condition on the record as a whole ("present") has no data field.
	field, err := optional(map[string]any(c), "data-field", "data condition", asString)
	if err != nil {
		return false, err
	}
	op, err := required(map[string]any(c), "operator", "data condition", asString)
	if err != nil {
		return false, err
	}
	for _, r := range recs {
		if r.Type != typ {
			continue
		}
		v := r.Body[field]
		switch op {
		case "present":
			return true, nil
		case "is":
			if v == c["operand"] {
				return true, nil
			}
		case "one_of":
			operands, err := required(map[string]any(c), "operand", "one_of condition", asList)
			if err != nil {
				return false, err
			}
			for _, o := range operands {
				if v == o {
					return true, nil
				}
			}
		case "is_true":
			if v == true {
				return true, nil
			}
		default:
			return false, fmt.Errorf("data operator %q: the map key does not know it", op)
		}
	}
	return false, nil
}

// gptTypeLabels is each GPT type's English label, from the datatype entry.
// A type with no label is left out (networkMarkRows fails on its marker).
func gptTypeLabels() (map[string]string, error) {
	out := map[string]string{}
	types, err := required(gptDatatypeEntry(gptFolder), "types", "the GPT data type entry", asList)
	if err != nil {
		return nil, err
	}
	for i, t := range types {
		what := fmt.Sprintf("data type %d", i+1)
		m, err := asMap(t, what)
		if err != nil {
			return nil, err
		}
		id, err := required(m, "datatype", what, asString)
		if err != nil {
			return nil, err
		}
		l, err := optional(m, "label", "data type "+id, asMap)
		if err != nil {
			return nil, err
		}
		if l == nil {
			continue
		}
		if out[id], err = required(l, "en", "data type "+id+" label", asString); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// networkMarkRows is the marker rows of n's key: for each record of a type
// with a type marker on n's points and highlights, the type marker
// (outline circle, intensity and darkness normal), changed by each rule in
// order that matches the item and keys the type; one row per look, its
// labels (the last matching rule's name, else the type's label) joined, in
// order of first rule (type-marker looks after, by label).
func networkMarkRows(n *vnx.Network) ([]string, error) {
	rules, err := gptMarkRules()
	if err != nil {
		return nil, err
	}
	labels, err := gptTypeLabels()
	if err != nil {
		return nil, err
	}
	// The map draws an item's primary marks, or with none its first mark
	// in record order. A record of a type a rule makes
	// secondary, or a note or photo, draws a secondary mark; route and
	// terrain draw none; any other record (a hazard too) a primary one. The check
	// holds this prediction to the resolved marks.
	secondary := map[string]bool{typeNote: true, "app.viatrail.photo": true}
	for _, mr := range rules {
		for _, t := range mr.secondary {
			secondary[t] = true
		}
	}
	noMark := map[string]bool{typeRoute: true, typeTerrain: true}
	// shown is the records whose marks the map draws.
	shown := func(recs []vnx.Record) []vnx.Record {
		var primary []vnx.Record
		var first *vnx.Record
		for i, r := range recs {
			if noMark[r.Type] {
				continue
			}
			if !secondary[r.Type] {
				primary = append(primary, r)
			} else if first == nil {
				first = &recs[i]
			}
		}
		if len(primary) > 0 || first == nil {
			return primary
		}
		return []vnx.Record{*first}
	}
	type keyed struct {
		order  int
		labels []string
		orders map[string]int // each label's order
	}
	looks := map[markLook]*keyed{}
	add := func(item string, recs []vnx.Record) error {
		seen := map[string]bool{}
		for _, r := range shown(recs) {
			tm, ok := gptTypeMarkers[r.Type]
			if !ok || seen[r.Type] {
				continue
			}
			seen[r.Type] = true
			l := markLook{tm.icon, tm.hue, intensityNormal, darknessNormal, outlineCircle}
			label, order := labels[r.Type], len(rules)
			hidden := false
			if label == "" {
				return fmt.Errorf("type %s has no label", r.Type)
			}
			for i, mr := range rules {
				mk, keys := mr.marks[r.Type]
				if !keys {
					continue
				}
				ok, err := mr.matches(item, recs)
				if err != nil {
					return err
				}
				if !ok {
					continue
				}
				if err := l.apply(mk); err != nil {
					return fmt.Errorf("rule %q, type %s: %w", mr.name, r.Type, err)
				}
				label, order = mr.name, i
				hidden = slices.Contains(mr.hidden, r.Type)
			}
			// A rule that gives the type marker type none hides its
			// marker: nothing draws, so the key has no row for it.
			if hidden {
				continue
			}
			k := looks[l]
			if k == nil {
				k = &keyed{order: order, orders: map[string]int{}}
				looks[l] = k
			}
			k.order = min(k.order, order)
			if !slices.Contains(k.labels, label) {
				k.labels = append(k.labels, label)
				k.orders[label] = order
				sort.SliceStable(k.labels, func(i, j int) bool { return k.orders[k.labels[i]] < k.orders[k.labels[j]] })
			}
		}
		return nil
	}
	for _, p := range n.Points {
		if err := add("waypoint", p.Data); err != nil {
			return nil, fmt.Errorf("network %q point %q: %w", n.Name, p.Name, err)
		}
	}
	for _, h := range n.Highlights {
		if err := add("highlight", h.Data); err != nil {
			return nil, fmt.Errorf("network %q highlight %q: %w", n.Name, h.Name, err)
		}
	}
	ls := make([]markLook, 0, len(looks))
	for l := range looks {
		ls = append(ls, l)
	}
	sort.Slice(ls, func(i, j int) bool {
		a, b := looks[ls[i]], looks[ls[j]]
		if a.order != b.order {
			return a.order < b.order
		}
		if ja, jb := joinLabels(a.labels), joinLabels(b.labels); ja != jb {
			return ja < jb
		}
		return ls[i].String() < ls[j].String()
	})
	rows := make([]string, len(ls))
	for i, l := range ls {
		rows[i] = l.row(joinLabels(looks[l].labels))
	}
	return rows, nil
}

// joinLabels is "A", "A or b", "A, b or c": a label after the first in
// lower case.
func joinLabels(ls []string) string {
	out := slices.Clone(ls)
	for i := 1; i < len(out); i++ {
		out[i] = strings.ToLower(out[i][:1]) + out[i][1:]
	}
	if len(out) == 1 {
		return out[0]
	}
	return strings.Join(out[:len(out)-1], ", ") + " or " + out[len(out)-1]
}
