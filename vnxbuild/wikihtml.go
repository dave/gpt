package vnxbuild

// The Wikiexplora section pages as the trail notes read them (#907).
//
// The plain text is exactly what Dave's GPT tool wrote (~/src/gpt routedata
// data-scrape.go, Scrape and getText, ported line for line onto
// golang.org/x/net/html): the notes units are keyed by the sha-256 of that
// text, so text that did not change keeps its reading. getText puts " [href]"
// after a link, keeps Cloudflare's "[email protected]" placeholder, adds
// nothing for <br>, and a table becomes "☞ Table removed - see web page.".
//
// In the same walk each plain line gets its markdown (richLine): links with
// their labels (made absolute), bold, italic, ~~strike~~, Cloudflare emails
// decoded, list items, hard breaks, and the table as a GFM table. A richLine
// maps the plain line's bytes onto the markdown, so the places findRefs and
// findPlace find in the plain text become location links in the markdown.
// Every element and style the converter meets is handled or is an error
// naming the page and the element.

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
)

const (
	// wikiPlainHost is getText's prefix for a relative href: the units'
	// keys hold it, so it stays http.
	wikiPlainHost = "http://www.wikiexplora.com"
	wikiWarning   = "☞"
	wikiH1        = "●"
	wikiH2        = "★"
	wikiTableLine = wikiWarning + " Table removed - see web page."
)

// wikiSymbols is getText's last step: two private-use glyphs of the wiki's
// icon font become the waypoint and route symbols.
var wikiSymbols = strings.NewReplacer("\uf0b1", "☉", "\uf08f", "⬲")

// wikiIgnoredTitles are the headings Scrape leaves out, with what is under
// them.
var wikiIgnoredTitles = map[string]bool{
	"How to a add new entry": true, "Elevation Profile": true, "Satellite Image Map": true,
	"Summary Table": true, "Alerts and Logs of Past Seasons": true, "Older information for review": true,
	"Image Gallery": true, "Images": true,
}

func wikiLevel(tag string) int {
	switch tag {
	case "h1":
		return 1
	case "h2":
		return 2
	case "h3":
		return 3
	case "h4":
		return 4
	case "h5":
		return 5
	}
	return 999
}

func wikiIsHeading(tag string) bool { return wikiLevel(tag) <= 5 }

// nextElement is goquery's Next: the next sibling that is an element.
func nextElement(n *html.Node) *html.Node {
	for c := n.NextSibling; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode {
			return c
		}
	}
	return nil
}

// parentElement is goquery's Parent: the parent, if it is an element.
func parentElement(n *html.Node) *html.Node {
	if p := n.Parent; p != nil && p.Type == html.ElementNode {
		return p
	}
	return nil
}

// wikiGetTextRaw is routedata getTextRaw: every text node, as it is.
func wikiGetTextRaw(n *html.Node) string {
	var buf bytes.Buffer
	var f func(*html.Node)
	f = func(n *html.Node) {
		if n.Type == html.TextNode {
			buf.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			f(c)
		}
	}
	f(n)
	return buf.String()
}

// wikiLinkSuffix is what getText writes after a link: " [href]", with a
// relative href made absolute, unless the href is empty, an anchor, or the
// link's own text.
func wikiLinkSuffix(n *html.Node) string {
	text := strings.TrimSpace(wikiGetTextRaw(n))
	var href string
	for _, a := range n.Attr {
		if a.Key == "href" {
			href = strings.TrimSpace(a.Val)
			break
		}
	}
	if strings.HasPrefix(href, "/") {
		href = wikiPlainHost + href
	}
	if href != "" && !strings.HasPrefix(href, "#") && href != text {
		return fmt.Sprintf(" [%s]", href)
	}
	return ""
}

// wikiGetText is routedata getText on one node.
func wikiGetText(n *html.Node) string {
	var buf bytes.Buffer
	var f func(*html.Node)
	f = func(n *html.Node) {
		if n.Type == html.TextNode {
			buf.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			f(c)
		}
		if n.Data == "a" {
			buf.WriteString(wikiLinkSuffix(n))
		}
	}
	f(n)
	return wikiSymbols.Replace(buf.String())
}

func findHeadlines(n *html.Node, out *[]*html.Node) {
	if n.Type == html.ElementNode && hasClass(n, "mw-headline") {
		*out = append(*out, n)
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		findHeadlines(c, out)
	}
}

// scrapeBlock is one thing Scrape writes: a heading, a removed section, or a
// part of a section (a table or any other element).
type scrapeBlock struct {
	sym, title string     // a heading: "●" or "★" and its title
	removed    bool       // "☞ Section removed - see web page."
	node       *html.Node // a part of a section
}

// wikiScrape is routedata Scrape's walk: every block it writes, in order.
func wikiScrape(doc *html.Node) []scrapeBlock {
	var out []scrapeBlock
	var headlines []*html.Node
	findHeadlines(doc, &headlines)
	ignored := map[*html.Node]bool{}
	for _, sel := range headlines {
		skip := false
		for c := sel; c != nil; c = parentElement(c) {
			if ignored[c] {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		title := strings.TrimSpace(wikiGetText(sel))
		hp := parentElement(sel)
		sym := wikiH2
		if wikiLevel(hp.Data) == 1 {
			sym = wikiH1
		}
		if wikiIgnoredTitles[title] {
			count := 0
			for nx := nextElement(hp); nx != nil && wikiLevel(nx.Data) > wikiLevel(hp.Data); nx = nextElement(nx) {
				ignored[nx] = true
				count++
			}
			if count > 0 && title != "How to a add new entry" {
				out = append(out, scrapeBlock{sym: sym, title: title}, scrapeBlock{removed: true})
			}
			continue
		}
		var section []*html.Node
		for nx := nextElement(hp); nx != nil && !wikiIsHeading(nx.Data); nx = nextElement(nx) {
			t := strings.TrimSpace(wikiGetText(nx))
			if t == "To be issued." || t == "Not applicable." {
				continue
			}
			section = append(section, nx)
		}
		has := false
		for nx := nextElement(hp); nx != nil && wikiLevel(nx.Data) > wikiLevel(hp.Data); nx = nextElement(nx) {
			if wikiIsHeading(nx.Data) {
				continue
			}
			c := strings.TrimSpace(wikiGetText(nx))
			if c != "" && c != "To be issued." && c != "Not applicable." {
				has = true
				break
			}
		}
		if has {
			out = append(out, scrapeBlock{sym: sym, title: title, node: hp})
			for _, p := range section {
				out = append(out, scrapeBlock{node: p})
			}
		}
	}
	return out
}

// wikiPage is one section page converted.
type wikiPage struct {
	Code  string
	Title string // "GPT01 (Cerro Purgatorio)"
	// Text is the page as the GPT tool wrote it, headed "● <title>":
	// parsePage cuts it into units.
	Text  string
	Lines []wikiLine // every non-empty line under a heading, in order
}

// wikiLine is one line of Text that is not a heading: a paragraph to
// parsePage, unless it is in a part parsePage skips or is the "☞ Section
// removed" line.
type wikiLine struct {
	Part, Sub string
	Plain     string    // trimmed, as parsePage keeps it
	Rich      *richLine // nil on the "☞ Section removed" line
}

// wikiPageTitle is the page's title, from its first heading.
func wikiPageTitle(page []byte) (string, error) {
	doc, err := html.Parse(bytes.NewReader(page))
	if err != nil {
		return "", err
	}
	var find func(n *html.Node) *html.Node
	find = func(n *html.Node) *html.Node {
		if n.Type == html.ElementNode && hasClass(n, "mw-page-title-main") {
			return n
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if f := find(c); f != nil {
				return f
			}
		}
		return nil
	}
	t := find(doc)
	if t == nil {
		return "", fmt.Errorf("the page has no mw-page-title-main heading")
	}
	return strings.TrimSpace(wikiGetTextRaw(t)), nil
}

// convertWikiPage converts one section page.
func convertWikiPage(code, title string, page []byte) (*wikiPage, error) {
	doc, err := html.Parse(bytes.NewReader(page))
	if err != nil {
		return nil, fmt.Errorf("GPT%s: %w", code, err)
	}
	name := "GPT" + code
	blocks := wikiScrape(doc)

	// A part written under one heading can hold a heading whose own parts
	// Scrape writes again (GPT06's Overview is a div holding "Routes"
	// and its paragraphs). Those nodes are marked, so their lines in the
	// outer part are known to be shown again.
	again := map[*html.Node]bool{}
	for _, b := range blocks {
		if b.node != nil {
			again[b.node] = true
		}
	}

	var text strings.Builder
	text.WriteString(wikiH1 + " " + title + "\n\n")
	wp := &wikiPage{Code: code, Title: title}
	part, sub := "", ""
	for _, b := range blocks {
		switch {
		case b.removed:
			text.WriteString(wikiWarning + " Section removed - see web page.\n\n")
			wp.Lines = append(wp.Lines, wikiLine{Part: part, Sub: sub, Plain: wikiWarning + " Section removed - see web page."})
		case b.title != "":
			text.WriteString(b.sym + " " + b.title + "\n\n")
			if b.sym == wikiH1 {
				part, sub = b.title, ""
			} else {
				sub = b.title
			}
		case b.node.Data == "table":
			text.WriteString(wikiTableLine + "\n\n")
			md, err := tableMarkdown(name, b.node)
			if err != nil {
				return nil, err
			}
			wp.Lines = append(wp.Lines, wikiLine{Part: part, Sub: sub, Plain: wikiTableLine,
				Rich: &richLine{plain: wikiTableLine, subs: []richSub{{0, len(wikiTableLine), md}}}})
		default:
			plain := wikiGetText(b.node)
			str := strings.TrimSpace(plain)
			if str == "" {
				continue
			}
			text.WriteString(str + "\n\n")
			rt := &richText{page: name, again: again, root: b.node}
			if err := rt.walk(b.node); err != nil {
				return nil, err
			}
			if got := rt.plain.String(); got != plain {
				return nil, fmt.Errorf("%s: the markdown walk's text of <%s> is not getText's", name, b.node.Data)
			}
			lines, err := rt.lines()
			if err != nil {
				return nil, err
			}
			for _, l := range lines {
				wp.Lines = append(wp.Lines, wikiLine{Part: part, Sub: sub, Plain: l.plain, Rich: l})
			}
		}
	}
	wp.Text = text.String()
	return wp, nil
}

// markKind is what a span of a rich text looks like in markdown.
type markKind int

const (
	markBold markKind = iota
	markItalic
	markStrike
	markLink // a link with its label, to href
	markGeo  // a location link findRefs or findPlace made
)

type richMark struct {
	kind       markKind
	start, end int
	href       string
}

// richSub is a span of plain text with other markdown in its place: "" for
// getText's " [href]", the decoded email for Cloudflare's placeholder, the
// GFM table for the table line.
type richSub struct {
	start, end int
	md         string
}

// richInsert is markdown with no plain text: a list item's "- " (start, at
// the start of its line; inside, within a line) or a hard break (inside
// only).
type richInsert struct {
	pos           int
	start, inside string
}

// richText is a node's plain text, as getText writes it, with its markdown.
type richText struct {
	page    string
	root    *html.Node
	again   map[*html.Node]bool // nodes written again under their own heading
	plain   strings.Builder
	marks   []richMark
	subs    []richSub
	inserts []richInsert
	agains  [][2]int // plain spans of nodes written again
	lists   []listLevel
}

type listLevel struct {
	ordered bool
	n       int
}

// wikiStyleProps are the inline style properties the pages use. None has a
// markdown form (a highlight, a colour, a layout box), so each is dropped;
// any other property is an error.
var wikiStyleProps = map[string]bool{
	"background-color": true, "color": true, "overflow": true, "width": true, "height": true,
	"display": true, "border-collapse": true,
}

// wikiPlainTags are the elements whose text is kept with no markdown of
// their own: block boxes (a line break in the text is the paragraph break)
// and styles markdown has no form for (big, underline, a highlight span).
var wikiPlainTags = map[string]bool{
	"p": true, "div": true, "span": true, "big": true, "small": true, "u": true, "center": true,
	"dl": true, "dd": true, "dt": true, "pre": true, "figure": true, "figcaption": true,
	"img": true, "hr": true, "font": true,
}

// wikiLinkClasses are the classes of the links the pages use.
var wikiLinkClasses = map[string]bool{
	"": true, "__cf_email__": true, "external free": true, "external text": true,
	"external autonumber": true, "internal": true, "mw-file-description": true,
	"mw-redirect": true, "new": true, "image": true, // "image": an older MediaWiki's photo link
}

func (r *richText) errf(n *html.Node, format string, a ...any) error {
	return fmt.Errorf("%s: <%s class=%q>: %s", r.page, n.Data, attr(n, "class"), fmt.Sprintf(format, a...))
}

func (r *richText) checkStyle(n *html.Node) error {
	for _, decl := range strings.Split(attr(n, "style"), ";") {
		if strings.TrimSpace(decl) == "" {
			continue
		}
		prop, _, ok := strings.Cut(decl, ":")
		if !ok || !wikiStyleProps[strings.ToLower(strings.TrimSpace(prop))] {
			return r.errf(n, "style %q has no markdown form this converter knows", decl)
		}
	}
	return nil
}

// walk writes n's text as getText does, and its markdown beside it.
func (r *richText) walk(n *html.Node) error {
	switch n.Type {
	case html.TextNode:
		r.plain.WriteString(wikiSymbols.Replace(n.Data))
		return nil
	case html.CommentNode:
		return nil
	case html.ElementNode:
	default:
		return fmt.Errorf("%s: node type %d", r.page, n.Type)
	}
	if err := r.checkStyle(n); err != nil {
		return err
	}
	if attr(n, "data-cfemail") != "" && n.Data != "a" {
		return r.errf(n, "a Cloudflare email outside a link")
	}
	start := r.plain.Len()
	inAgain := n != r.root && r.again[n]
	var mark *richMark
	switch tag := n.Data; {
	case tag == "b" || tag == "strong":
		mark = &richMark{kind: markBold}
	case tag == "i" || tag == "em":
		mark = &richMark{kind: markItalic}
	case tag == "s" || tag == "strike" || tag == "del":
		mark = &richMark{kind: markStrike}
	case wikiIsHeading(tag) || tag == "h6":
		// A heading inside a part (GPT06's Overview div, GPT40's big):
		// bold, on its own line as the page has it.
		mark = &richMark{kind: markBold}
	case tag == "ul" || tag == "ol":
		r.lists = append(r.lists, listLevel{ordered: tag == "ol"})
	case tag == "li":
		if len(r.lists) == 0 {
			return r.errf(n, "a list item outside a list")
		}
		lv := &r.lists[len(r.lists)-1]
		lv.n++
		prefix := strings.Repeat("  ", len(r.lists)-1) + "- "
		if lv.ordered {
			prefix = strings.Repeat("   ", len(r.lists)-1) + strconv.Itoa(lv.n) + ". "
		}
		r.inserts = append(r.inserts, richInsert{pos: start, start: prefix, inside: "\n" + prefix})
	case tag == "br":
		r.inserts = append(r.inserts, richInsert{pos: start, inside: "\\\n"})
	case tag == "a":
		if !wikiLinkClasses[attr(n, "class")] {
			return r.errf(n, "a link class this converter does not know")
		}
	case tag == "table":
		return r.errf(n, "a table inside a part: only a part that is a table becomes a GFM table")
	case wikiPlainTags[tag]:
	default:
		return r.errf(n, "an element this converter does not know")
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if err := r.walk(c); err != nil {
			return err
		}
	}
	end := r.plain.Len()
	switch n.Data {
	case "ul", "ol":
		r.lists = r.lists[:len(r.lists)-1]
	case "a":
		suffix := wikiLinkSuffix(n)
		r.plain.WriteString(suffix)
		if err := r.link(n, start, end, suffix); err != nil {
			return err
		}
	}
	if mark != nil {
		mark.start, mark.end = start, end
		r.marks = append(r.marks, *mark)
	}
	if inAgain {
		r.agains = append(r.agains, [2]int{start, r.plain.Len()})
	}
	return nil
}

// link adds a link's markdown: its label linked to its href (made absolute),
// a Cloudflare email decoded, a photo link labelled "photo".
func (r *richText) link(n *html.Node, start, end int, suffix string) error {
	after := end + len(suffix)
	if attr(n, "class") == "__cf_email__" {
		email, err := decodeCFEmail(attr(n, "data-cfemail"))
		if err != nil {
			return r.errf(n, "%v", err)
		}
		r.subs = append(r.subs, richSub{start, after, escapeMarkdownText(email, false)})
		return nil
	}
	href := strings.TrimSpace(attr(n, "href"))
	if href == "" || strings.HasPrefix(href, "#") {
		if suffix != "" {
			return r.errf(n, "getText wrote %q for a link this converter does not link", suffix)
		}
		return nil
	}
	md, err := markdownHref(href)
	if err != nil {
		return r.errf(n, "%v", err)
	}
	label := r.plain.String()[start:end]
	if strings.TrimSpace(label) == "" {
		// A link with no text is a photo: an <img> in its link, or an
		// older page's "enlarge" link, to the file's page.
		if !strings.HasPrefix(href, "/Archivo:") && !strings.HasPrefix(href, "/File:") {
			return r.errf(n, "a link with no text to %q, not a file page", href)
		}
		r.subs = append(r.subs, richSub{end, after, " [photo](" + md + ")"})
		return nil
	}
	r.marks = append(r.marks, richMark{kind: markLink, start: start, end: end, href: md})
	if suffix != "" {
		r.subs = append(r.subs, richSub{end, after, ""})
	}
	return nil
}

// markdownHref is a link's href for markdown: absolute (https on the wiki),
// in angle brackets when it holds a space or a parenthesis.
func markdownHref(href string) (string, error) {
	switch {
	case strings.HasPrefix(href, "//"):
		href = "https:" + href
	case strings.HasPrefix(href, "/"):
		href = wikiBase + href
	}
	if strings.ContainsAny(href, "<>\n") {
		return "", fmt.Errorf("href %q cannot be a markdown link", href)
	}
	if strings.ContainsAny(href, " ()") {
		return "<" + href + ">", nil
	}
	return href, nil
}

// decodeCFEmail decodes Cloudflare's email protection: hex bytes, the first
// the key the others are XORed with, giving UTF-8.
func decodeCFEmail(enc string) (string, error) {
	b, err := hex.DecodeString(enc)
	if err != nil || len(b) < 2 {
		return "", fmt.Errorf("data-cfemail %q is not Cloudflare's hex", enc)
	}
	out := make([]byte, len(b)-1)
	for i := range out {
		out[i] = b[i+1] ^ b[0]
	}
	if !utf8.Valid(out) {
		return "", fmt.Errorf("data-cfemail %q decodes to invalid UTF-8", enc)
	}
	return string(out), nil
}

// lines cuts the rich text into its trimmed, non-empty lines, as parsePage
// does to the plain text.
func (r *richText) lines() ([]*richLine, error) {
	plain := r.plain.String()
	var out []*richLine
	for rawStart := 0; rawStart <= len(plain); {
		rawEnd := strings.IndexByte(plain[rawStart:], '\n')
		if rawEnd < 0 {
			rawEnd = len(plain)
		} else {
			rawEnd += rawStart
		}
		s := rawStart + len(plain[rawStart:rawEnd]) - len(strings.TrimLeftFunc(plain[rawStart:rawEnd], unicode.IsSpace))
		e := rawStart + len(strings.TrimRightFunc(plain[rawStart:rawEnd], unicode.IsSpace))
		if s < e {
			l, err := r.line(rawStart, rawEnd, s, e)
			if err != nil {
				return nil, err
			}
			out = append(out, l)
		}
		rawStart = rawEnd + 1
	}
	return out, nil
}

func (r *richText) line(rawStart, rawEnd, s, e int) (*richLine, error) {
	plain := r.plain.String()
	l := &richLine{plain: plain[s:e]}
	for _, m := range r.marks {
		ms, me := max(m.start, s), min(m.end, e)
		if m.kind != markLink {
			// Emphasis never starts or ends at a space: "**Transport: **"
			// is not bold in markdown.
			for ms < me && unicode.IsSpace(rune(plain[ms])) {
				ms++
			}
			for me > ms && unicode.IsSpace(rune(plain[me-1])) {
				me--
			}
		}
		if ms < me {
			l.marks = append(l.marks, richMark{kind: m.kind, start: ms - s, end: me - s, href: m.href})
		}
	}
	for _, sb := range r.subs {
		if sb.start < e && sb.end > s {
			l.subs = append(l.subs, richSub{max(sb.start, s) - s, min(sb.end, e) - s, sb.md})
		}
	}
	for _, in := range r.inserts {
		if in.pos < rawStart || in.pos > rawEnd {
			continue
		}
		switch {
		case in.pos <= s:
			if in.start != "" {
				l.inserts = append(l.inserts, richInsert{pos: 0, start: in.start})
			}
		case in.pos < e:
			l.inserts = append(l.inserts, richInsert{pos: in.pos - s, inside: in.inside})
		}
	}
	// A line is shown again when all its text is in nodes Scrape writes
	// again; a line partly so is an error, since its own text would be lost
	// or repeated.
	shown, other := false, false
	for i, c := range plain[s:e] {
		if unicode.IsSpace(c) {
			continue
		}
		in := false
		for _, a := range r.agains {
			if s+i >= a[0] && s+i < a[1] {
				in = true
				break
			}
		}
		if in {
			shown = true
		} else {
			other = true
		}
	}
	if shown && other {
		return nil, fmt.Errorf("%s: line %q is partly in a part the page shows again", r.page, l.plain)
	}
	l.again = shown
	sort.SliceStable(l.subs, func(i, j int) bool { return l.subs[i].start < l.subs[j].start })
	return l, nil
}

// richLine is one plain line with its markdown.
type richLine struct {
	plain   string
	marks   []richMark
	subs    []richSub
	inserts []richInsert
	// again: the page shows this line again under its own heading (the
	// outer part holds a copy of an inner part).
	again bool
}

// markdown is the line as markdown, with each geo ref (byte spans in the
// plain line) a location link. A ref that overlaps a link or text the
// markdown replaces (" [href]", an email) is not linked: unlinked counts
// them.
func (l *richLine) markdown(geo []textRef) (md string, unlinked int, err error) {
	marks := append([]richMark(nil), l.marks...)
	for _, g := range geo {
		if g.Start < 0 || g.End > len(l.plain) || g.Start >= g.End {
			return "", 0, fmt.Errorf("location link %d..%d is outside the line %q", g.Start, g.End, l.plain)
		}
		clash := false
		for _, m := range l.marks {
			if m.kind == markLink && g.Start < m.end && g.End > m.start {
				clash = true
			}
		}
		for _, sb := range l.subs {
			if g.Start < sb.end && g.End > sb.start {
				clash = true
			}
		}
		if clash {
			unlinked++
			continue
		}
		marks = append(marks, richMark{kind: markGeo, start: g.Start, end: g.End, href: fmt.Sprintf("geo:%.5f,%.5f", g.Lat, g.Lon)})
	}
	sort.SliceStable(marks, func(i, j int) bool {
		if marks[i].start != marks[j].start {
			return marks[i].start < marks[j].start
		}
		return marks[i].end > marks[j].end
	})
	var b strings.Builder
	for _, in := range l.inserts {
		if in.pos == 0 && in.start != "" {
			b.WriteString(in.start)
		}
	}
	urls := urlRe.FindAllStringIndex(l.plain, -1)
	inURL := func(i int) bool {
		for _, u := range urls {
			if i >= u[0] && i < u[1] {
				return true
			}
		}
		return false
	}
	var stack []richMark
	closeTo := func(i int) {
		low := -1
		for j, m := range stack {
			if m.end <= i {
				low = j
				break
			}
		}
		if low < 0 {
			return
		}
		for j := len(stack) - 1; j >= low; j-- {
			b.WriteString(closer(stack[j]))
		}
		keep := []richMark{}
		for _, m := range stack[low:] {
			if m.end > i {
				keep = append(keep, m)
			}
		}
		stack = stack[:low]
		for _, m := range keep {
			b.WriteString(opener(m))
			stack = append(stack, m)
		}
	}
	mi, si := 0, 0
	for i := 0; i <= len(l.plain); {
		closeTo(i)
		if i == len(l.plain) {
			break
		}
		for _, in := range l.inserts {
			if in.pos == i && in.pos > 0 {
				b.WriteString(in.inside)
			}
		}
		for mi < len(marks) && marks[mi].start <= i {
			if marks[mi].start == i {
				b.WriteString(opener(marks[mi]))
				stack = append(stack, marks[mi])
			}
			mi++
		}
		if si < len(l.subs) && l.subs[si].start <= i {
			sb := l.subs[si]
			si++
			if sb.start == i {
				b.WriteString(sb.md)
				i = sb.end
				continue
			}
		}
		c, size := utf8.DecodeRuneInString(l.plain[i:])
		if inURL(i) {
			b.WriteString(l.plain[i : i+size])
		} else {
			b.WriteString(escapeMarkdownRune(l.plain, i, c, i == 0))
		}
		i += size
	}
	return b.String(), unlinked, nil
}

var urlRe = regexp.MustCompile(`https?://[^\s\]]+`)

func opener(m richMark) string {
	switch m.kind {
	case markBold:
		return "**"
	case markItalic:
		return "*"
	case markStrike:
		return "~~"
	}
	return "["
}

func closer(m richMark) string {
	switch m.kind {
	case markBold:
		return "**"
	case markItalic:
		return "*"
	case markStrike:
		return "~~"
	}
	return "](" + m.href + ")"
}

// escapeMarkdownRune is one rune of plain text as markdown text. At the
// start of the line it also escapes what would start a block: a heading, a
// quote, a "+" list, a thematic break. "- " and "1. " stay: a line that
// starts so is a list item (#907).
func escapeMarkdownRune(s string, i int, c rune, lineStart bool) string {
	if lineStart {
		switch c {
		case '#', '>', '+', '=':
			return `\` + string(c)
		case '-':
			if strings.Trim(s, "- ") == "" {
				return `\-`
			}
		}
	}
	switch c {
	case '\\', '*', '`', '[', ']', '<', '~':
		return `\` + string(c)
	case '_':
		prev, _ := utf8.DecodeLastRuneInString(s[:i])
		next, _ := utf8.DecodeRuneInString(s[i+1:])
		if isWordRune(prev) && isWordRune(next) {
			return "_"
		}
		return `\_`
	}
	return string(c)
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// escapeMarkdownText escapes a whole string as inline markdown text.
func escapeMarkdownText(s string, lineStart bool) string {
	var b strings.Builder
	for i, c := range s {
		b.WriteString(escapeMarkdownRune(s, i, c, lineStart && i == 0))
	}
	return b.String()
}

// tableMarkdown is a table as GFM: its caption, then its rows, the first
// the header.
func tableMarkdown(page string, t *html.Node) (string, error) {
	var caption string
	var rows [][]string
	// GFM has no spans: a cell spanning columns is followed by empty
	// cells, and one spanning rows leaves the cells below it empty.
	down := map[int]int{} // by column, how many more rows a cell above covers
	span := func(td *html.Node, key string) (int, error) {
		v := attr(td, key)
		if v == "" {
			return 1, nil
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return 0, fmt.Errorf("%s: %s %q", page, key, v)
		}
		return n, nil
	}
	var walkRows func(n *html.Node) error
	cell := func(c *html.Node) (string, error) {
		r := &richText{page: page, root: c}
		for ch := c.FirstChild; ch != nil; ch = ch.NextSibling {
			if err := r.walk(ch); err != nil {
				return "", err
			}
		}
		lines, err := r.lines()
		if err != nil {
			return "", err
		}
		var parts []string
		for _, l := range lines {
			md, _, err := l.markdown(nil)
			if err != nil {
				return "", err
			}
			parts = append(parts, md)
		}
		// A pipe ends a GFM cell; in a paragraph it is text.
		return strings.ReplaceAll(strings.Join(parts, " "), "|", `\|`), nil
	}
	walkRows = func(n *html.Node) error {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				if c.Type == html.TextNode && strings.TrimSpace(c.Data) != "" {
					return fmt.Errorf("%s: text %q outside a table cell", page, c.Data)
				}
				continue
			}
			switch c.Data {
			case "caption":
				md, err := cell(c)
				if err != nil {
					return err
				}
				caption = md
			case "tbody", "thead", "tfoot":
				if err := walkRows(c); err != nil {
					return err
				}
			case "tr":
				var row []string
				// fill leaves the cells a cell above spans down into empty.
				fill := func() {
					for down[len(row)] > 0 {
						down[len(row)]--
						row = append(row, "")
					}
				}
				for td := c.FirstChild; td != nil; td = td.NextSibling {
					if td.Type != html.ElementNode {
						continue
					}
					if td.Data != "td" && td.Data != "th" {
						return fmt.Errorf("%s: <%s> in a table row", page, td.Data)
					}
					fill()
					md, err := cell(td)
					if err != nil {
						return err
					}
					cols, err := span(td, "colspan")
					if err != nil {
						return err
					}
					rowsDown, err := span(td, "rowspan")
					if err != nil {
						return err
					}
					for k := 0; k < cols; k++ {
						if k > 0 {
							md = ""
						}
						down[len(row)] = rowsDown - 1
						row = append(row, md)
					}
				}
				fill()
				rows = append(rows, row)
			default:
				return fmt.Errorf("%s: <%s> in a table", page, c.Data)
			}
		}
		return nil
	}
	if err := walkRows(t); err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return "", fmt.Errorf("%s: a table with no rows", page)
	}
	cols := 0
	for _, r := range rows {
		cols = max(cols, len(r))
	}
	var b strings.Builder
	if caption != "" {
		b.WriteString(caption + "\n\n")
	}
	for i, r := range rows {
		for len(r) < cols {
			r = append(r, "")
		}
		b.WriteString("| " + strings.Join(r, " | ") + " |\n")
		if i == 0 {
			b.WriteString("|" + strings.Repeat(" --- |", cols) + "\n")
		}
	}
	return strings.TrimSuffix(b.String(), "\n"), nil
}
