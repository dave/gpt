package vnxbuild

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// The trail notes are the Wikiexplora section pages, from the snapshot
// wiki-refresh downloaded (wikirefresh.go), one page per section code (the
// H and P sections are pages of their own). wikihtml.go turns each page into
// the text this repo's gpt tool writes (routedata data-scrape.go): a page is headed
// "● GPT10 (Laguna El Barco)"; "●" starts a part ("● Section Log, Alerts
// and Suggestions") and "★" a sub-part ("★ Season 2025/26"). Each line of
// text is one paragraph, and each has its markdown beside it.
//
// The notes are cut into units, one per sub-part, and a long sub-part into
// several at paragraph breaks. A unit is keyed by the sha-256 of its text, so
// a unit that two pages share (the H and P pages of a section, the northbound
// and southbound GPT22 pages) is read once, and the reading by Claude is
// cached by key (notesanalysis.go). The text is the GPT tool's byte for byte,
// so a unit whose text did not change keeps its reading.

// maxUnitChars is the most text one unit holds, unless a single paragraph is
// longer.
const maxUnitChars = 8000

type notesPage struct {
	File     string // the snapshot file, "GPT10.html"
	Code     string // the section code, "10", "17P"
	Title    string // "GPT10 (Laguna El Barco)"
	Date     string // the snapshot's date, yyyy-mm-dd
	Revision int    // the page's revision in the snapshot
	Units    []*notesUnit
}

type notesUnit struct {
	Key   string
	Part  string // "Section Log, Alerts and Suggestions"
	Sub   string // "Season 2025/26", or ""
	Paras []string
	Rich  []*richLine // each paragraph's markdown, beside Paras
	Date  string      // the snapshot's date, yyyy-mm-dd
	Codes []string    // every section whose pages hold this unit
	Pages []string    // and those pages' titles
}

// skippedParts hold nothing for a reader of the map: boilerplate, links and
// removed images.
var skippedParts = map[string]bool{
	"Full information":         true,
	"Links to other Resources": true,
	"Images":                   true,
}

var pageCodeRe = regexp.MustCompile(`^GPT([0-9]{2}[HP]?) `)

// loadNotes reads every page of the snapshot that manifest pins (its folder
// is in kmzDir) and returns the snapshot, the pages, and the units keyed and
// merged across pages, in key order.
func loadNotes(manifest, kmzDir string) (*wikiSnapshot, []*notesPage, []*notesUnit, error) {
	snap, bodies, err := loadWikiSnapshot(manifest, kmzDir)
	if err != nil {
		return nil, nil, nil, err
	}
	byKey := map[string]*notesUnit{}
	var pages []*notesPage
	for _, sp := range snap.Pages {
		body := bodies[sp.Code]
		title, err := wikiPageTitle(body)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("%s: %w", sp.File, err)
		}
		wp, err := convertWikiPage(sp.Code, title, body)
		if err != nil {
			return nil, nil, nil, err
		}
		p, err := parsePage(sp.File, wp.Text)
		if err != nil {
			return nil, nil, nil, err
		}
		if p.Code != sp.Code {
			return nil, nil, nil, fmt.Errorf("%s: title %q names section %s, the manifest %s", sp.File, title, p.Code, sp.Code)
		}
		p.Revision, p.Date = sp.Revision, snap.Date
		if err := richUnits(sp.File, wp, p.Units); err != nil {
			return nil, nil, nil, err
		}
		for i, u := range p.Units {
			if have, ok := byKey[u.Key]; ok {
				if err := sameRich(have, u); err != nil {
					return nil, nil, nil, fmt.Errorf("%s: unit %s: %w", sp.File, u.Key, err)
				}
				p.Units[i] = have
				u = have
			} else {
				byKey[u.Key] = u
			}
			u.Date = snap.Date
			u.Codes = addUnique(u.Codes, p.Code)
			u.Pages = addUnique(u.Pages, p.Title)
		}
		pages = append(pages, p)
	}
	units := make([]*notesUnit, 0, len(byKey))
	for _, u := range byKey {
		sort.Strings(u.Codes)
		sort.Strings(u.Pages)
		units = append(units, u)
	}
	sort.Slice(units, func(i, j int) bool { return units[i].Key < units[j].Key })
	return snap, pages, units, nil
}

// richUnits gives each unit's paragraphs their markdown. The page's
// paragraphs, in page order, are its lines outside the parts parsePage skips,
// less the "☞ Section removed" line; they must be the units' paragraphs, in
// order, one for one.
func richUnits(file string, wp *wikiPage, units []*notesUnit) error {
	var lines []wikiLine
	for _, l := range wp.Lines {
		if !skippedParts[l.Part] && !strings.HasPrefix(l.Plain, wikiWarning+" Section removed") {
			lines = append(lines, l)
		}
	}
	i := 0
	for _, u := range units {
		u.Rich = make([]*richLine, len(u.Paras))
		for j, para := range u.Paras {
			if i >= len(lines) {
				return fmt.Errorf("%s: unit %s paragraph %d has no line of the page", file, u.Key, j+1)
			}
			l := lines[i]
			i++
			if l.Plain != para || l.Part != u.Part || l.Sub != u.Sub || l.Rich == nil {
				return fmt.Errorf("%s: unit %s paragraph %d is %q (%s / %s), the page's line %q (%s / %s)",
					file, u.Key, j+1, para, u.Part, u.Sub, l.Plain, l.Part, l.Sub)
			}
			u.Rich[j] = l.Rich
		}
	}
	if i != len(lines) {
		return fmt.Errorf("%s: the page has %d paragraph lines, its units %d", file, len(lines), i)
	}
	return nil
}

// sameRich checks that two pages' copies of a unit have the same markdown:
// the unit is read and placed once.
func sameRich(a, b *notesUnit) error {
	for i := range a.Rich {
		ma, _, err := a.Rich[i].markdown(nil)
		if err != nil {
			return err
		}
		mb, _, err := b.Rich[i].markdown(nil)
		if err != nil {
			return err
		}
		if ma != mb || a.Rich[i].again != b.Rich[i].again {
			return fmt.Errorf("paragraph %d has the same text on two pages but other markdown: %q and %q", i+1, ma, mb)
		}
	}
	return nil
}

func addUnique(xs []string, x string) []string {
	for _, v := range xs {
		if v == x {
			return xs
		}
	}
	return append(xs, x)
}

func parsePage(file, text string) (*notesPage, error) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "● ") {
		return nil, fmt.Errorf("%s: the first line is not a \"● GPTnn\" title", file)
	}
	title := strings.TrimSpace(strings.TrimPrefix(lines[0], "● "))
	m := pageCodeRe.FindStringSubmatch(title)
	if m == nil {
		return nil, fmt.Errorf("%s: title %q has no section code", file, title)
	}
	p := &notesPage{File: file, Code: m[1], Title: title}
	part, sub := "", ""
	var paras []string
	flush := func() {
		if part != "" && !skippedParts[part] && len(paras) > 0 {
			p.Units = append(p.Units, cutUnits(part, sub, paras)...)
		}
		paras = nil
	}
	for _, l := range lines[1:] {
		l = strings.TrimSpace(l)
		switch {
		case l == "":
		case strings.HasPrefix(l, "● "):
			flush()
			part, sub = strings.TrimSpace(strings.TrimPrefix(l, "● ")), ""
		case strings.HasPrefix(l, "★ "):
			flush()
			sub = strings.TrimSpace(strings.TrimPrefix(l, "★ "))
		case part == "":
			return nil, fmt.Errorf("%s: text %q before the first part", file, l)
		case strings.HasPrefix(l, "☞ Section removed"):
		default:
			paras = append(paras, l)
		}
	}
	flush()
	return p, nil
}

// cutUnits cuts one sub-part's paragraphs into units of at most maxUnitChars,
// at paragraph breaks. It cuts before the last paragraph that looks like a
// trip report's header (reportHeaderRe), so a report is rarely split from its
// date and authors.
func cutUnits(part, sub string, paras []string) []*notesUnit {
	var out []*notesUnit
	emit := func(cur []string) {
		h := sha256.New()
		fmt.Fprintf(h, "%s\x00%s\x00%s", part, sub, strings.Join(cur, "\n"))
		out = append(out, &notesUnit{Key: hex.EncodeToString(h.Sum(nil))[:16], Part: part, Sub: sub, Paras: cur})
	}
	var cur []string
	n := 0
	for _, para := range paras {
		if n > 0 && n+len(para) > maxUnitChars {
			cut := len(cur)
			for i := len(cur) - 1; i > 0; i-- {
				if isReportHeader(cur[i]) {
					cut = i
					break
				}
			}
			emit(cur[:cut])
			cur = append([]string(nil), cur[cut:]...)
			n = 0
			for _, c := range cur {
				n += len(c) + 1
			}
		}
		cur = append(cur, para)
		n += len(para) + 1
	}
	if len(cur) > 0 {
		emit(cur)
	}
	return out
}

// reportHeaderRe finds a year in a short paragraph: a trip report starts
// "GPT10/2025-12-19 to 2025-12-21/SOBO/RR/Denis and Robert" or
// "2025.13.12 to 2025.14.12 / 2 days / Hiking / SOBO".
var reportHeaderRe = regexp.MustCompile(`20[12][0-9]`)

func isReportHeader(para string) bool {
	return len(para) < 220 && reportHeaderRe.MatchString(para) &&
		(strings.Contains(para, "/") || strings.Contains(strings.ToUpper(para), "BO"))
}
