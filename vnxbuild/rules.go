package vnxbuild

import (
	"fmt"

	"github.com/dave/vnx/go/pkg/vnx"
)

// The rule sets, as `app.viatrail.rulesets` entries (no `version`, #955; the
// rule shape of #943, style-records-spec R3): a rule is its match fields (name, item-types,
// match-any, conditions), then its action as records: "style",
// a list of the app's style records (app.viatrail.style.line, .card,
// .marker.item, .marker.data; the app's go/pkg/core/vnxbridge
// style_records.go), and "behaviour", one app.viatrail.behaviour record. The
// GPT rule set is written in the record shape directly (gptrules.go).

const rulesetsKey = "app.viatrail.rulesets"

// The app's style and behaviour record types, as plain strings.
const (
	typeStyleLine        = "app.viatrail.style.line"
	typeStyleFill        = "app.viatrail.style.fill"
	typeStyleCard        = "app.viatrail.style.card"
	typeStyleItemMarkers = "app.viatrail.style.marker.item"
	typeStyleDataMarkers = "app.viatrail.style.marker.data"
	typeBehaviour        = "app.viatrail.behaviour"
)

type cond map[string]any

// dataCond is a data condition. A data condition has no `value` (#957;
// rule-conditions-on-data spec §3.3).
func dataCond(typ, field, op string, operand any) cond {
	c := cond{"field": "data", "operator": op, "type": typ}
	if field != "" {
		c["data-field"] = field
	}
	if operand != nil {
		c["operand"] = operand
	}
	return c
}

// textCond is a text condition on name, description, text, folder, path or tag.
func textCond(field, op, value string) cond {
	return cond{"field": field, "operator": op, "value": value}
}

// styleRec is a style or behaviour record: body with its "@type". The body
// is copied, so a record never shares a map with its caller.
func styleRec(typ string, body map[string]any) map[string]any {
	r := map[string]any{vnx.TypeKey: typ}
	for k, v := range body {
		if k == vnx.TypeKey {
			panic(fmt.Sprintf("a %s body carries its own %s", typ, vnx.TypeKey))
		}
		r[k] = v
	}
	return r
}

// markersRec is a marker.item or marker.data record: a VNX record body is
// an object, so the entries go under `markers` (style-records-spec R3).
func markersRec(typ string, entries []any) map[string]any {
	return styleRec(typ, map[string]any{"markers": entries})
}

// putAction writes a rule's action into o: style, the style records in the
// app's order (line, card, marker.item, marker.data, as
// vnxbridge.RuleStyleRecords writes them), each only when it sets something,
// and behaviour, when it sets something.
func putAction(o, line, card map[string]any, itemMarkers, dataMarkers []any, behaviour map[string]any) {
	var style []any
	if len(line) > 0 {
		style = append(style, styleRec(typeStyleLine, line))
	}
	if len(card) > 0 {
		style = append(style, styleRec(typeStyleCard, card))
	}
	if len(itemMarkers) > 0 {
		style = append(style, markersRec(typeStyleItemMarkers, itemMarkers))
	}
	if len(dataMarkers) > 0 {
		style = append(style, markersRec(typeStyleDataMarkers, dataMarkers))
	}
	if len(style) > 0 {
		o["style"] = style
	}
	if len(behaviour) > 0 {
		o["behaviour"] = styleRec(typeBehaviour, behaviour)
	}
}

// ruleRecord is rule r's style record of type typ, if it has one. A style
// that is not a list of records, or two records of one type, is an error.
func ruleRecord(r map[string]any, typ string) (map[string]any, bool, error) {
	var style []any
	if v, ok := r["style"]; ok {
		if style, ok = v.([]any); !ok {
			return nil, false, fmt.Errorf("rule %q: style is %T, not a list", r["name"], v)
		}
	}
	var found map[string]any
	for i, x := range style {
		rec, ok := x.(map[string]any)
		if !ok {
			return nil, false, fmt.Errorf("rule %q: style %d is %T, not a record", r["name"], i, x)
		}
		if rec[vnx.TypeKey] != typ {
			continue
		}
		if found != nil {
			return nil, false, fmt.Errorf("rule %q: two %s records", r["name"], typ)
		}
		found = rec
	}
	return found, found != nil, nil
}
