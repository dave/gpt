package vnxbuild

import "github.com/dave/vnx/go/pkg/vnx"

// The pieces of the build that a checker of its output needs to make its own
// test documents: the GPT data types and rule sets as the build writes them,
// a network's map key, and a section waypoint's records. Viatrail's sample
// checks use them.

// Names of the two GPT rule sets.
const (
	LinesSet     = gptLinesSet
	WaypointsSet = gptWaypointsSet
)

// Folder is the id of the top-level GPT folder the build writes.
const Folder = gptFolder

// DataTypes is the GPT `app.viatrail.datatypes` entry, scoped to folder.
func DataTypes(folder string) map[string]any { return gptDatatypeEntry(folder) }

// RuleSets is the rules of the "GPT lines" and "GPT waypoints" sets, each
// named, and the longest name.
func RuleSets() (lines, waypoints []any, longest string, err error) { return gptRuleSets() }

// RuleSetEntry is one `app.viatrail.rulesets` entry holding rules.
func RuleSetEntry(name string, rules []any) map[string]any { return gptRulesetEntry(name, rules) }

// NetworkMapKey is the map key table of the looks n's arcs draw.
func NetworkMapKey(n *vnx.Network) (string, error) { return networkMapKey(n) }

// MapKeyNote is notes with the map key first.
func MapKeyNote(notes, key string) string { return mapKeyNote(notes, key) }

// SectionRecords is a section waypoint's records, from its name in the KMZ.
func SectionRecords(raw string) ([]vnx.Record, error) { return sectionRecords(raw) }
