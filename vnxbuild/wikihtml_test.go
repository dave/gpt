package vnxbuild

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// cfEmail is s as Cloudflare's email protection writes it: a key byte, then
// each byte of s xor the key, in hex.
func cfEmail(s string, key byte) string {
	b := []byte{key}
	for _, c := range []byte(s) {
		b = append(b, c^key)
	}
	return hex.EncodeToString(b)
}

// madeUpPage is a small made-up section page with the elements the
// converter meets on the wiki: a labelled external link, a wiki link, a
// protected email, a bulleted and a numbered list, and a table part.
func madeUpPage() string {
	return `<div id="mw-content-text">
<h1><span class="mw-headline">Overview</span></h1>
<p>The route crosses the pass. <a class="external text" href="https://www.facebook.com/groups/gptrail">Pictures</a> of the approach.</p>
<p>See also <a href="/GPT02" title="GPT02">GPT02</a></p>
<p>At KM 16.5 on the road, <a href="/cdn-cgi/l/email-protection" class="__cf_email__" data-cfemail="` + cfEmail("RR-PR-V@01-6.9", 0x42) + `">[email&#160;protected]</a>+4.3 &amp; 700 metres on.</p>
<h1><span class="mw-headline">Section Log, Alerts and Suggestions</span></h1>
<h2><span class="mw-headline">Season 2025/26</span></h2>
<ul><li><b>GPT01 | 2025-11-28 to 2025-11-29</b> Ana walked it.</li></ul>
<ol><li>Contact the ranger first.</li></ol>
<h1><span class="mw-headline">Summary</span></h1>
<table><tr><th>GPT99: Test</th><th>Hiking</th></tr><tr><td>Total</td><td><b>12.5 km</b></td></tr></table>
</div>`
}

func convertMadeUp(t *testing.T) *wikiPage {
	t.Helper()
	wp, err := convertWikiPage("99", "GPT99 (Test)", []byte(madeUpPage()))
	if err != nil {
		t.Fatal(err)
	}
	return wp
}

// TestPlainTextKeepsTheToolsKeys: the plain text is the GPT tool's, byte for
// byte (getText: " [href]" after a link, Cloudflare's placeholder kept), so
// a unit's key, the sha-256 of that text, is the key its reading was made
// under. The expected text here is written out by getText's rules.
func TestPlainTextKeepsTheToolsKeys(t *testing.T) {
	wp := convertMadeUp(t)
	p, err := parsePage("GPT99", wp.Text)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"The route crosses the pass. Pictures [https://www.facebook.com/groups/gptrail] of the approach.",
		"See also GPT02 [http://www.wikiexplora.com/GPT02]",
		"At KM 16.5 on the road, [email\u00a0protected] [http://www.wikiexplora.com/cdn-cgi/l/email-protection]+4.3 & 700 metres on.",
	}
	if len(p.Units) == 0 || strings.Join(p.Units[0].Paras, "\n") != strings.Join(want, "\n") {
		t.Fatalf("Overview paragraphs\n%q\nwant\n%q", p.Units[0].Paras, want)
	}
	h := sha256.Sum256([]byte("Overview\x00\x00" + strings.Join(want, "\n")))
	if k := hex.EncodeToString(h[:])[:16]; p.Units[0].Key != k {
		t.Errorf("key %s, want %s", p.Units[0].Key, k)
	}
}

// lineMD is the markdown of the first line whose plain text holds sub.
func lineMD(t *testing.T, wp *wikiPage, sub string) (wikiLine, string) {
	t.Helper()
	for _, l := range wp.Lines {
		if l.Rich != nil && strings.Contains(l.Plain, sub) {
			md, _, err := l.Rich.markdown(nil)
			if err != nil {
				t.Fatal(err)
			}
			return l, md
		}
	}
	t.Fatalf("GPT%s has no line holding %q", wp.Code, sub)
	return wikiLine{}, ""
}

func TestMarkdownBlocks(t *testing.T) {
	wp := convertMadeUp(t)
	t.Run("link label", func(t *testing.T) {
		_, md := lineMD(t, wp, "The route crosses the pass.")
		if !strings.Contains(md, "[Pictures](https://www.facebook.com/groups/gptrail)") || strings.Contains(md, " [https://www.facebook.com") {
			t.Errorf("markdown %q: want the label linked, no getText href", md)
		}
	})
	t.Run("wiki link made absolute", func(t *testing.T) {
		l, md := lineMD(t, wp, "See also GPT02")
		if l.Plain != "See also GPT02 [http://www.wikiexplora.com/GPT02]" || md != "See also [GPT02](https://www.wikiexplora.com/GPT02)" {
			t.Errorf("plain %q, markdown %q", l.Plain, md)
		}
	})
	t.Run("email decoded", func(t *testing.T) {
		l, md := lineMD(t, wp, "At KM 16.5 on the road,")
		if !strings.Contains(l.Plain, "[email\u00a0protected] [http://www.wikiexplora.com/cdn-cgi/l/email-protection]+4.3") {
			t.Errorf("plain %q: want getText's placeholder", l.Plain)
		}
		if !strings.Contains(md, "At KM 16.5 on the road, RR-PR-V@01-6.9+4.3 & 700 metres") {
			t.Errorf("markdown %q: want the decoded RR-PR-V@01-6.9+4.3", md)
		}
	})
	t.Run("list item", func(t *testing.T) {
		_, md := lineMD(t, wp, "2025-11-28 to 2025-11-29")
		if !strings.HasPrefix(md, "- **GPT01 \\| 2025-11-28") && !strings.HasPrefix(md, "- **GPT01 | 2025-11-28") {
			t.Errorf("markdown %q: want a bold list item", md)
		}
		_, md = lineMD(t, wp, "Contact the ranger first")
		if !strings.HasPrefix(md, "1. Contact the ranger first") {
			t.Errorf("markdown %q: a numbered item stays a list item", md)
		}
	})
	t.Run("table", func(t *testing.T) {
		doc, err := html.Parse(bytes.NewReader([]byte(madeUpPage())))
		if err != nil {
			t.Fatal(err)
		}
		var table *html.Node
		var find func(n *html.Node)
		find = func(n *html.Node) {
			if table == nil && n.Type == html.ElementNode && n.Data == "table" {
				table = n
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				find(c)
			}
		}
		find(doc)
		md, err := tableMarkdown("GPT99", table)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"| GPT99: Test | Hiking |\n| --- | --- |\n", "| Total | **12.5 km** |"} {
			if !strings.Contains(md, want) {
				t.Errorf("table markdown lacks %q:\n%s", want, md)
			}
		}
	})
	t.Run("an unknown element is an error", func(t *testing.T) {
		page := `<div id="mw-content-text"><h1><span class="mw-headline">Overview</span></h1><p>a <marquee>b</marquee></p></div>`
		_, err := convertWikiPage("99", "GPT99 x", []byte(page))
		if err == nil || !strings.Contains(err.Error(), "GPT99: <marquee") {
			t.Fatalf("err %v, want one naming GPT99 and <marquee>", err)
		}
	})
	t.Run("an unknown style is an error", func(t *testing.T) {
		page := `<div id="mw-content-text"><h1><span class="mw-headline">Overview</span></h1><p>a <span style="font-weight:bold">b</span></p></div>`
		_, err := convertWikiPage("99", "GPT99 x", []byte(page))
		if err == nil || !strings.Contains(err.Error(), `style "font-weight:bold"`) {
			t.Fatalf("err %v, want one naming the style", err)
		}
	})
}

// TestRichLineGeoLinks: a place found in the plain text becomes a location
// link in the markdown, inside bold; one inside a wiki link or getText's
// " [href]" is not linked, and is counted.
func TestRichLineGeoLinks(t *testing.T) {
	page := `<div id="mw-content-text"><h1><span class="mw-headline">Overview</span></h1>` +
		`<p><b>Camp at [0.6/2646] here</b> and <a href="/GPT02">GPT02 at -33.86167 -70.42479</a> ok</p></div>`
	wp, err := convertWikiPage("99", "GPT99 x", []byte(page))
	if err != nil {
		t.Fatal(err)
	}
	l := wp.Lines[0]
	at := func(s string) textRef {
		i := strings.Index(l.Plain, s)
		return textRef{Start: i, End: i + len(s), Lat: -33.5, Lon: -70.25}
	}
	md, unlinked, err := l.Rich.markdown([]textRef{at("[0.6/2646]"), at("-33.86167 -70.42479"), at("www.wikiexplora")})
	if err != nil {
		t.Fatal(err)
	}
	want := `**Camp at [\[0.6/2646\]](geo:-33.50000,-70.25000) here** and [GPT02 at -33.86167 -70.42479](https://www.wikiexplora.com/GPT02) ok`
	if md != want || unlinked != 2 {
		t.Errorf("markdown\n %q, %d unlinked\nwant\n %q, 2 unlinked", md, unlinked, want)
	}
}
