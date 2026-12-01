package vnxbuild

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A trail note paragraph is often on two pages (#976): copied whole, under
// another part, with a prefix ("Overview: ", "Day 5 "), or as a whole note
// of short lines ("Camped at -35.64057, -70.78693."). Dave ruled on
// 2026-11-18: "Notes should never be duplicated in the GPT file". The first
// page's copy is placed; a later copy is left out (noteMarkdown, dedupe).
//
// A paragraph is compared by its markdown, normalised (normText): the
// scraped plain text hides every email behind one placeholder, so two
// paragraphs that differ only by an email have the same plain text (GPT77,
// Termas de Porcelana). Its sentences of contentChars or more are its
// content; a paragraph with none is short: a heading, a rating, a signature,
// a day label ("Day 1:", "Water:", "Difficulty 3/5", "- 2023 / Anna &
// Christopher"). Different notes share short lines, so a short paragraph is
// never left out on its own.

// contentChars is the length from which a sentence is content: long enough
// that two notes share it only when one copies the other.
const contentChars = 60

// copyExtraChars is how much text may surround a placed paragraph in a later
// one that is still its copy: "Overview: ", "Day 5 ".
const copyExtraChars = 40

// endChars is how many characters of each end of a content sentence index
// it: a copy with a prefix or a suffix keeps the other end.
const endChars = 50

var listMarkerRe = regexp.MustCompile(`^\s*(?:[-+*]|[0-9]+[.)])\s+`)

// normText is a paragraph's markdown as compared: link targets removed and
// their text kept, except an email target (mailto, or an address), which
// stays in the text; emphasis, escapes and list markers removed; spaces
// collapsed. It reads the markdown left to right, an escape first, so an
// escaped bracket ("\\[24.7 km\\]") is text and never starts a link: a
// regex that let it start one joined it to the next real link and garbled
// both (#976: 300 placed sentences "in the notes 0 times").
func normText(md string) string {
	var words []string
	for _, line := range strings.Split(md, "\n") {
		line = listMarkerRe.ReplaceAllString(line, "")
		var out []byte
		var open []int // where each unclosed "[" is in out
		for i := 0; i < len(line); i++ {
			c := line[i]
			switch {
			case c == '\\' && i+1 < len(line):
				i++
				out = append(out, line[i])
			case c == '*':
			case c == '~' && i+1 < len(line) && line[i+1] == '~':
				i++
			case c == '[':
				open = append(open, len(out))
				out = append(out, '[')
			case c == ']' && len(open) > 0 && i+1 < len(line) && line[i+1] == '(':
				end, ok := linkTargetEnd(line, i+1)
				if !ok {
					out = append(out, ']')
					continue
				}
				target := line[i+2 : end]
				start := open[len(open)-1]
				open = open[:len(open)-1]
				text := string(out[start+1:])
				out = append(out[:start], text...)
				addr := strings.TrimPrefix(target, "mailto:")
				if (addr != target || strings.Contains(target, "@") && !strings.Contains(target, "://")) && !strings.Contains(text, addr) {
					out = append(out, ' ')
					out = append(out, addr...)
				}
				i = end
			default:
				out = append(out, c)
			}
		}
		words = append(words, strings.Fields(string(out))...)
	}
	return strings.Join(words, " ")
}

// linkTargetEnd is the index of the ")" that closes the link target opening
// at line[open], which is "(": a target may hold balanced parentheses and
// escapes, and no space.
func linkTargetEnd(line string, open int) (int, bool) {
	depth := 0
	for i := open; i < len(line); i++ {
		switch c := line[i]; {
		case c == '\\':
			i++
		case c == ' ':
			return 0, false
		case c == '(':
			depth++
		case c == ')':
			depth--
			if depth == 0 {
				return i, true
			}
		}
	}
	return 0, false
}

// abbreviations end with a full stop that ends no sentence: "RR+OH (var.
// 02, 02B)", "Op. 4". A cut there made two different trip headers (GPT18,
// GPT24H) share a 60-character "sentence".
var abbreviations = map[string]bool{
	"var": true, "op": true, "opt": true, "approx": true, "aprox": true, "ca": true,
	"km": true, "no": true, "nr": true, "st": true, "mt": true, "vs": true, "eg": true, "ie": true,
}

// abbreviationAt says whether the "." at s[i] ends an abbreviation.
func abbreviationAt(s string, i int) bool {
	if s[i] != '.' {
		return false
	}
	j := i
	for j > 0 && (s[j-1] >= 'a' && s[j-1] <= 'z' || s[j-1] >= 'A' && s[j-1] <= 'Z' || s[j-1] == '.') {
		j--
	}
	return abbreviations[strings.ToLower(strings.ReplaceAll(s[j:i], ".", ""))]
}

// sentences cuts normalised text after each ".", "!" or "?" that a space
// follows, but not after an abbreviation.
func sentences(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s)-1; i++ {
		if (s[i] == '.' || s[i] == '!' || s[i] == '?') && s[i+1] == ' ' && !abbreviationAt(s, i) {
			out = append(out, s[start:i+1])
			start = i + 2
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// contentOf is the content sentences of normalised text.
func contentOf(norm string) []string {
	var out []string
	for _, s := range sentences(norm) {
		if utf8.RuneCountInString(s) >= contentChars {
			out = append(out, s)
		}
	}
	return out
}

// paraSource is a paragraph's markdown as dedupe and the document check see
// it: its normalised text, each blank-line chunk normalised and joined by a
// space, and its content sentences, found per chunk (a note's text is cut
// at blank lines in the check too).
func paraSource(md string) (norm string, content []string) {
	var norms []string
	for _, chunk := range strings.Split(md, "\n\n") {
		n := normText(chunk)
		if n == "" {
			continue
		}
		norms = append(norms, n)
		content = append(content, contentOf(n)...)
	}
	return strings.Join(norms, " "), content
}

// sentenceEnds is the keys a content sentence is indexed by: its first and
// its last endChars characters.
func sentenceEnds(s string) [2]string {
	r := []rune(s)
	n := min(endChars, len(r))
	return [2]string{"h:" + string(r[:n]), "t:" + string(r[len(r)-n:])}
}

// dedupe is what is placed so far, for finding copies.
type dedupe struct {
	sentences  map[string]bool  // every placed content sentence
	byEnd      map[string][]int // a content sentence's ends → placed paragraphs
	paras      []string         // placed long paragraphs, normalised
	text       strings.Builder  // every placed paragraph, normalised, one per line
	shortNotes map[string]bool  // the whole text of each placed note of short paragraphs only
}

func newDedupe() *dedupe {
	return &dedupe{sentences: map[string]bool{}, byEnd: map[string][]int{}, shortNotes: map[string]bool{}}
}

// isWholeCopy says whether a long paragraph (one with content sentences)
// is a copy of a placed one as a whole: it is inside a placed paragraph, or
// it holds one with less than copyExtraChars around it that ends no
// sentence ("Overview: ", "Day 5 "; a short sentence such as "They were
// open Saturday." is a fact of its own, so trim keeps it). The placed
// paragraphs compared are those that share a content sentence's start or
// end with it. A paragraph whose content sentences are placed but which is
// no whole copy is trimmed instead (trim): it may hold a short fact of its
// own.
func (d *dedupe) isWholeCopy(norm string, content []string) bool {
	n := utf8.RuneCountInString(norm)
	seen := map[int]bool{}
	for _, s := range content {
		for _, k := range sentenceEnds(s) {
			for _, i := range d.byEnd[k] {
				if seen[i] {
					continue
				}
				seen[i] = true
				q := d.paras[i]
				if strings.Contains(q, norm) {
					return true
				}
				if strings.Contains(norm, q) && n-utf8.RuneCountInString(q) < copyExtraChars &&
					!strings.ContainsAny(strings.Replace(norm, q, "", 1), ".!?") {
					return true
				}
			}
		}
	}
	return false
}

// mdSentence is one sentence of a paragraph's markdown, and whether it
// starts a line.
type mdSentence struct {
	md        string
	lineStart bool
}

// mdSentences cuts a paragraph's markdown into sentences where its
// normalised text is cut (sentences): after ".", "!" or "?" with only
// emphasis closers before the next space. It never cuts inside a link's text
// or target, or inside emphasis ("**… / Op. A, E …**"): a cut there would
// leave a "**" with no partner.
func mdSentences(md string) []mdSentence {
	var out []mdSentence
	start, lineStart := 0, true
	depth, target := 0, 0
	var bold, italic, strike bool
	// marks toggles the emphasis md[a:b] opens or closes.
	marks := func(a, b int, bold, italic, strike *bool) {
		for x := a; x < b; x++ {
			switch {
			case md[x] == '*' && x+1 < b && md[x+1] == '*':
				*bold = !*bold
				x++
			case md[x] == '*':
				*italic = !*italic
			case md[x] == '~' && x+1 < b && md[x+1] == '~':
				*strike = !*strike
				x++
			}
		}
	}
	for i := 0; i < len(md); i++ {
		c := md[i]
		switch {
		case c == '\\':
			i++
			continue
		case target > 0:
			if c == '(' {
				target++
			} else if c == ')' {
				target--
			}
			continue
		case c == '[':
			depth++
			continue
		case c == ']':
			if depth > 0 {
				depth--
			}
			if i+1 < len(md) && md[i+1] == '(' {
				target = 1
				i++
			}
			continue
		case c == '*' || c == '~':
			j := i
			for j < len(md) && md[j] == c {
				j++
			}
			marks(i, j, &bold, &italic, &strike)
			i = j - 1
			continue
		}
		if depth > 0 || (c != '.' && c != '!' && c != '?') || abbreviationAt(md, i) {
			continue
		}
		j := i + 1
		for j < len(md) && (md[j] == '*' || md[j] == '~') {
			j++
		}
		if j >= len(md) || (md[j] != ' ' && md[j] != '\n') {
			continue
		}
		b, it, st := bold, italic, strike
		marks(i+1, j, &b, &it, &st)
		if b || it || st {
			continue
		}
		bold, italic, strike = b, it, st
		out = append(out, mdSentence{md[start:j], lineStart})
		k := j
		nl := false
		for k < len(md) && (md[k] == ' ' || md[k] == '\n') {
			nl = nl || md[k] == '\n'
			k++
		}
		start, lineStart, i = k, nl, k-1
	}
	if start < len(md) {
		out = append(out, mdSentence{md[start:], lineStart})
	}
	return out
}

// normSentence is one markdown sentence normalised as part of its
// paragraph: a list marker counts only at the start of a line.
func normSentence(s mdSentence) string {
	if s.lineStart {
		return normText(s.md)
	}
	return strings.TrimPrefix(normText("x "+s.md), "x ")
}

// trim is a paragraph's markdown without its sentences in removed (by
// their normalised text), the others in order, joined by a space; and how
// many it removed. Links and emails in the kept sentences stay as they are.
func trim(md string, removed map[string]bool) (string, int) {
	var kept []string
	n := 0
	for _, s := range mdSentences(md) {
		if removed[normSentence(s)] {
			n++
			continue
		}
		kept = append(kept, strings.TrimSpace(s.md))
	}
	return strings.Join(kept, " "), n
}

// placedSentences is the sentences of md (mdSentences, by normalised text)
// that are placed already: each content sentence in it is placed, and each
// other sentence in it is in placed text, so leaving it out loses nothing.
// noteMarkdown chooses them once, and trims the paragraph by them when it
// writes it, so the paragraph's own sentences, placed since, stay.
func (d *dedupe) placedSentences(md string) map[string]bool {
	out := map[string]bool{}
	for _, s := range mdSentences(md) {
		norm := normSentence(s)
		content := contentOf(norm)
		all := len(content) > 0
		for _, part := range sentences(norm) {
			if utf8.RuneCountInString(part) >= contentChars {
				all = all && d.sentences[part]
			} else {
				all = all && d.hasText(part)
			}
		}
		if all {
			out[norm] = true
		}
	}
	return out
}

// residuePlaced says whether what is left of a trimmed paragraph goes: it is
// empty or punctuation, or each of its sentences is in placed text already.
func (d *dedupe) residuePlaced(norm string) bool {
	if !strings.ContainsFunc(norm, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
		return true
	}
	for _, s := range sentences(norm) {
		if !d.hasText(s) {
			return false
		}
	}
	return true
}

// hasText says whether a short paragraph is in placed text.
func (d *dedupe) hasText(norm string) bool {
	return strings.Contains(d.text.String(), norm)
}

// add records a placed paragraph. noteMarkdown records each paragraph it
// keeps as it goes, so a later paragraph of the same note that repeats it
// is trimmed too (GPT08's "New gate and landowner" tells its gate story in
// two paragraphs).
func (d *dedupe) add(p paraSrc) {
	d.text.WriteString(p.norm)
	d.text.WriteByte('\n')
	if len(p.content) == 0 {
		return
	}
	i := len(d.paras)
	d.paras = append(d.paras, p.norm)
	for _, s := range p.content {
		d.sentences[s] = true
		for _, k := range sentenceEnds(s) {
			d.byEnd[k] = append(d.byEnd[k], i)
		}
	}
}

// placedText is what the document check looks for, by source: every
// content sentence placed, and each note of short paragraphs only, as its
// header and paragraphs (normalised chunks).
type placedText struct {
	Sentences  []string
	ShortNotes [][]string // each note's paragraph chunks, normalised
	Headers    []string   // every placed note's header, normalised
}
