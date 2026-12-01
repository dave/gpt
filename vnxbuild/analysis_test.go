package vnxbuild

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// A made-up page: two parts, a sub-part, a skipped part.
const fixturePage = `● GPT07 (Lago Made Up)
● Overview
The trail climbs to a pass.
Water at the top.
● Section Log, Alerts and Suggestions
★ Season 2025/26
GPT07/2025-12-19 to 2025-12-21/SOBO/RR/Ana and Ben
We camped by the lake.
● Links to other Resources
See the web page.
`

// TestParsePageGroupsUnits: one unit per sub-part, in page order, with the
// skipped part left out.
func TestParsePageGroupsUnits(t *testing.T) {
	p, err := parsePage("GPT07.html", fixturePage)
	if err != nil {
		t.Fatal(err)
	}
	if p.Code != "07" || p.Title != "GPT07 (Lago Made Up)" {
		t.Errorf("page %s %q", p.Code, p.Title)
	}
	var got []string
	for _, u := range p.Units {
		got = append(got, fmt.Sprintf("%s/%s:%d", u.Part, u.Sub, len(u.Paras)))
	}
	want := []string{"Overview/:2", "Section Log, Alerts and Suggestions/Season 2025/26:2"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("units %q, want %q", got, want)
	}
}

// TestCutUnitsKey: the key is sha-256 of part NUL sub NUL the paragraphs
// joined by newlines, its first 16 hex digits (the key of Viatrail's cached
// readings, #1274 I5), and a long sub-part is cut before a report header.
func TestCutUnitsKey(t *testing.T) {
	us := cutUnits("Overview", "", []string{"A.", "B."})
	sum := sha256.Sum256([]byte("Overview\x00\x00A.\nB."))
	if len(us) != 1 || us[0].Key != hex.EncodeToString(sum[:])[:16] {
		t.Fatalf("key %v, want %s", us, hex.EncodeToString(sum[:])[:16])
	}
	long := strings.Repeat("x", maxUnitChars/2)
	paras := []string{long, "GPT07/2025-12-19/SOBO/Ana", long, long}
	us = cutUnits("Log", "Season 2025/26", paras)
	if len(us) != 3 || len(us[0].Paras) != 1 || len(us[1].Paras) != 2 || us[1].Paras[0] != paras[1] {
		var n []int
		for _, u := range us {
			n = append(n, len(u.Paras))
		}
		t.Fatalf("units of %v paragraphs, want [1 2 1], the second starting at the report header", n)
	}
}

func fixtureUnit() *notesUnit {
	u := cutUnits("Overview", "", []string{"The trail climbs to a pass.", "Water at the top.", "Signed, Ana."})[0]
	u.Codes, u.Pages = []string{"07"}, []string{"GPT07 (Lago Made Up)"}
	return u
}

// TestCheckReading: every paragraph in exactly one note, known kinds and
// topics, refs that exist.
func TestCheckReading(t *testing.T) {
	u := fixtureUnit()
	note := func(kind string, p ...int) noteReading { return noteReading{Paras: p, Kind: kind} }
	for _, c := range []struct {
		name  string
		notes []noteReading
		want  string
	}{
		{"good", []noteReading{note("info", 1, 2), note("skip", 3)}, ""},
		{"a paragraph in no note", []noteReading{note("info", 1, 2)}, "paragraph 3 is in no note"},
		{"a paragraph twice", []noteReading{note("info", 1, 2), note("skip", 2, 3)}, "paragraph 2 is in two notes"},
		{"a paragraph out of range", []noteReading{note("info", 1, 2, 3, 4)}, "paragraph 4 of 3"},
		{"an unknown kind", []noteReading{note("gossip", 1, 2, 3)}, `kind "gossip"`},
		{"an unknown topic", []noteReading{{Paras: []int{1, 2, 3}, Kind: "info", Topics: []string{"cake"}}}, `topic "cake"`},
		{"an unknown ref", []noteReading{{Paras: []int{1, 2, 3}, Kind: "info", At: []string{"9.1"}}}, `ref "9.1" is not one of the unit's`},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := checkReading(unitReading{Key: u.Key, Notes: c.notes}, u, map[string]textRef{})
			if c.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("%v, want %q", err, c.want)
			}
		})
	}
}

const goodReply = `{"notes":[{"p":[1,2],"kind":"info","title":"The pass"},{"p":[3],"kind":"skip"}]}`

// fakeProvider replies from a script, one entry per call: a reply, or an
// error.
type fakeProvider struct {
	script []any
	calls  int
	asked  []string
}

func (f *fakeProvider) Name() string { return "fake" }

func (f *fakeProvider) Read(ctx context.Context, system, unit string) (string, error) {
	if system != notesPrompt {
		return "", errors.New("not the notes prompt")
	}
	f.asked = append(f.asked, unit)
	if f.calls >= len(f.script) {
		return "", fmt.Errorf("call %d: the script has %d", f.calls+1, len(f.script))
	}
	s := f.script[f.calls]
	f.calls++
	switch v := s.(type) {
	case string:
		return v, nil
	case error:
		return "", v
	case time.Duration: // block until the call times out
		<-ctx.Done()
		return "", ctx.Err()
	}
	return "", fmt.Errorf("script entry %T", s)
}

// TestAnalyseThroughAFakeProvider: the error policy (#1274 I6), the cache
// and -analyse.
func TestAnalyseThroughAFakeProvider(t *testing.T) {
	for _, c := range []struct {
		name   string
		script []any
		want   string // "" for success
		calls  int
		waits  []time.Duration
	}{
		{name: "good", script: []any{goodReply}, calls: 1},
		{name: "bad then good", script: []any{`{"notes":[{"p":[1],"kind":"info"}]}`, goodReply}, calls: 2},
		{name: "not JSON then good", script: []any{"Here you go: " + goodReply, goodReply}, calls: 2},
		{name: "bad twice", script: []any{`{"notes":[]}`, `{"notes":[]}`}, want: "failed its check twice", calls: 2},
		{name: "429 then good", script: []any{&RetryError{Wait: 7 * time.Second, Err: errors.New("HTTP 429")}, goodReply},
			calls: 2, waits: []time.Duration{7 * time.Second}},
		{name: "429 three times", script: []any{&RetryError{Wait: time.Second, Err: errors.New("HTTP 429")},
			&RetryError{Wait: time.Second, Err: errors.New("HTTP 429")}, &RetryError{Wait: time.Second, Err: errors.New("HTTP 429")}},
			want: "3 tries", calls: 3, waits: []time.Duration{time.Second, time.Second}},
		{name: "timeout", script: []any{time.Duration(0)}, want: "no reply within", calls: 1},
		{name: "another error", script: []any{errors.New("HTTP 401")}, want: "HTTP 401", calls: 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			u := fixtureUnit()
			f := &fakeProvider{script: c.script}
			var waits []time.Duration
			o := AnalyseOptions{Provider: f, Analyse: true, CacheDir: t.TempDir(), timeout: 50 * time.Millisecond,
				sleep: func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }}
			got, err := analyse(context.Background(), o, []*notesUnit{u}, newPlaceIndex())
			if f.calls != c.calls {
				t.Errorf("%d calls, want %d", f.calls, c.calls)
			}
			if fmt.Sprint(waits) != fmt.Sprint(c.waits) {
				t.Errorf("waits %v, want %v", waits, c.waits)
			}
			if c.want != "" {
				if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), u.Key) {
					t.Fatalf("%v, want an error naming unit %s with %q", err, u.Key, c.want)
				}
				if _, err := os.Stat(cachePath(o.CacheDir, u.Key)); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("a failed reading was cached: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(got[u.Key].Notes) != 2 {
				t.Fatalf("reading %+v", got[u.Key])
			}
			if c.calls == 2 && c.waits == nil && !strings.Contains(f.asked[1], "was refused") {
				t.Errorf("the second ask does not say why the first was refused:\n%s", f.asked[1])
			}
			// The reading is cached: a second build reads nothing.
			f2 := &fakeProvider{}
			o.Provider = f2
			if _, err := analyse(context.Background(), o, []*notesUnit{u}, newPlaceIndex()); err != nil || f2.calls != 0 {
				t.Errorf("a cached rerun: %v, %d calls", err, f2.calls)
			}
			// -reanalyse reads it again.
			f3 := &fakeProvider{script: []any{goodReply}}
			o.Provider, o.Reanalyse = f3, true
			if _, err := analyse(context.Background(), o, []*notesUnit{u}, newPlaceIndex()); err != nil || f3.calls != 1 {
				t.Errorf("-reanalyse: %v, %d calls", err, f3.calls)
			}
		})
	}
}

// TestAnalyseOffNeedsEveryReading: with -analyse=false a unit with no
// reading stops the build, which says to run with -analyse; the provider is
// never opened.
func TestAnalyseOffNeedsEveryReading(t *testing.T) {
	u := fixtureUnit()
	opened := false
	o := AnalyseOptions{Analyse: false, CacheDir: t.TempDir(), Open: func() (Provider, error) { opened = true; return nil, errors.New("no") }}
	_, err := analyse(context.Background(), o, []*notesUnit{u}, newPlaceIndex())
	if err == nil || !strings.Contains(err.Error(), "run with -analyse") {
		t.Fatalf("%v, want run with -analyse", err)
	}
	if opened {
		t.Error("the provider was opened")
	}
}

// TestAnalyseResumes: each good reading is saved at once, so a build that
// stops on the second unit keeps the first.
func TestAnalyseResumes(t *testing.T) {
	a := fixtureUnit()
	b := cutUnits("Transport", "", []string{"A bus.", "A boat.", "A taxi."})[0]
	b.Codes, b.Pages = a.Codes, a.Pages
	units := []*notesUnit{a, b}
	if a.Key > b.Key {
		units = []*notesUnit{b, a}
	}
	dir := t.TempDir()
	f := &fakeProvider{script: []any{goodReply, errors.New("HTTP 500")}}
	o := AnalyseOptions{Provider: f, Analyse: true, CacheDir: dir}
	if _, err := analyse(context.Background(), o, units, newPlaceIndex()); err == nil {
		t.Fatal("want the second unit's error")
	}
	cache, err := readCache(dir, units)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cache[units[0].Key]; !ok || len(cache) != 1 {
		t.Fatalf("cache %v, want the first unit only", cache)
	}
	f = &fakeProvider{script: []any{goodReply}}
	o.Provider = f
	if _, err := analyse(context.Background(), o, units, newPlaceIndex()); err != nil || f.calls != 1 {
		t.Fatalf("resume: %v, %d calls, want 1", err, f.calls)
	}
}

// TestNewProviderChecksTheKey: -ai anthropic with no ANTHROPIC_API_KEY is an
// error before any call; an unknown provider is an error.
func TestNewProviderChecksTheKey(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "")
	if _, err := NewProvider("anthropic", ""); err == nil || !strings.Contains(err.Error(), "ANTHROPIC_API_KEY") {
		t.Errorf("%v, want the key named", err)
	}
	if _, err := NewProvider("gemini", ""); err == nil {
		t.Error("an unknown provider is no error")
	}
}
