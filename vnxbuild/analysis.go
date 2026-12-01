package vnxbuild

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The trail notes readings, made through an AI provider with the user's own
// account (Dave, 2026-12-02) and cached one file per unit.

//go:embed prompt.md
var notesPrompt string

// Provider reads one unit: it sends the system prompt and the unit's text to
// a model and returns the model's reply.
type Provider interface {
	Name() string
	Read(ctx context.Context, system, unit string) (string, error)
}

// RetryError is a reply that says to try again later (a rate limit, an
// overloaded service), with the wait it asks for.
type RetryError struct {
	Wait time.Duration
	Err  error
}

func (e *RetryError) Error() string { return fmt.Sprintf("%v (retry after %s)", e.Err, e.Wait) }
func (e *RetryError) Unwrap() error { return e.Err }

// The error policy (#1274 I6).
const (
	// callTimeout bounds one call to the provider.
	callTimeout = 10 * time.Minute
	// maxTries is how many times a call that asks to be retried is made.
	maxTries = 3
	// maxWait is the longest wait a retry may ask for: a longer one is an
	// error, not a stall.
	maxWait = 10 * time.Minute
)

// AnalyseOptions are the notes step's options.
type AnalyseOptions struct {
	Provider Provider // the provider, or nil to open one with Open
	// Open makes the provider when there is a unit to read, so a build
	// whose readings are all cached needs no key or CLI.
	Open      func() (Provider, error)
	Analyse   bool   // read the units with no cached reading
	Reanalyse bool   // read every unit again
	CacheDir  string // one reading per unit, <key>.json
	Log       io.Writer
	sleep     func(context.Context, time.Duration) error // tests
	timeout   time.Duration                              // tests; 0 is callTimeout
}

// DefaultCacheDir is ~/.gpt-cache-YYYY-MM/notes-analysis, beside dave/gpt's
// other caches.
func DefaultCacheDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("finding the home directory for the cache: %w", err)
	}
	now := time.Now()
	return filepath.Join(home, fmt.Sprintf(".gpt-cache-%04d-%02d", now.Year(), now.Month()), "notes-analysis"), nil
}

// cachePath is a unit's reading file: the unit key (cutUnits) names it.
func cachePath(dir, key string) string { return filepath.Join(dir, key+".json") }

// readCache reads the readings of units from dir; a unit with no file has
// none (it is to be read).
func readCache(dir string, units []*notesUnit) (map[string]unitReading, error) {
	out := map[string]unitReading{}
	for _, u := range units {
		b, err := os.ReadFile(cachePath(dir, u.Key))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var r unitReading
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&r); err != nil {
			return nil, fmt.Errorf("%s: %w", cachePath(dir, u.Key), err)
		}
		if r.Key != u.Key {
			return nil, fmt.Errorf("%s holds the reading of unit %q", cachePath(dir, u.Key), r.Key)
		}
		out[u.Key] = r
	}
	return out, nil
}

// writeReading saves one reading at once, so a stopped build resumes.
func writeReading(dir string, r unitReading) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return writeFileAtomic(cachePath(dir, r.Key), append(b, '\n'))
}

// unitText is a unit as the model reads it: its header, its refs and its
// numbered paragraphs.
func unitText(u *notesUnit, per [][]textRef) string {
	var b strings.Builder
	where := u.Part
	if u.Sub != "" {
		where += " / " + u.Sub
	}
	fmt.Fprintf(&b, "=== UNIT %s | %s | %s\n", u.Key, strings.Join(u.Pages, "; "), where)
	for i, rs := range per {
		for j, r := range rs {
			desc := "a coordinate"
			if r.Point != nil {
				desc = fmt.Sprintf("track-file waypoint %q", r.Point.Raw)
			}
			fmt.Fprintf(&b, "ref %d.%d: %q = %s\n", i+1, j+1, u.Paras[i][r.Start:r.End], desc)
		}
	}
	for i, p := range u.Paras {
		fmt.Fprintf(&b, "[%d] %s\n", i+1, p)
	}
	return b.String()
}

// parseReply reads a reply as one unit's reading: exactly one JSON object
// with the reading's fields and no other.
func parseReply(key, reply string) (unitReading, error) {
	var r struct {
		Notes []noteReading `json:"notes"`
	}
	dec := json.NewDecoder(strings.NewReader(reply))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		return unitReading{}, fmt.Errorf("the reply is not the JSON object asked for: %w", err)
	}
	if dec.More() {
		return unitReading{}, fmt.Errorf("the reply has more than one JSON value")
	}
	rest, err := io.ReadAll(dec.Buffered())
	if err != nil {
		return unitReading{}, err
	}
	if strings.TrimSpace(string(rest)) != "" {
		return unitReading{}, fmt.Errorf("the reply has text after its JSON object")
	}
	return unitReading{Key: key, Notes: r.Notes}, nil
}

// call is one provider call under the retry policy: a reply that asks to be
// retried waits as it says, up to maxTries calls; any other error, or a
// timeout, stops at once.
func (o AnalyseOptions) call(ctx context.Context, system, unit string) (string, error) {
	sleep := o.sleep
	if sleep == nil {
		sleep = sleepCtx
	}
	timeout := o.timeout
	if timeout == 0 {
		timeout = callTimeout
	}
	for try := 1; ; try++ {
		cctx, cancel := context.WithTimeout(ctx, timeout)
		reply, err := o.Provider.Read(cctx, system, unit)
		timedOut := errors.Is(cctx.Err(), context.DeadlineExceeded)
		cancel()
		if err == nil {
			return reply, nil
		}
		if timedOut {
			return "", fmt.Errorf("%s: no reply within %s: %w", o.Provider.Name(), timeout, err)
		}
		var re *RetryError
		if !errors.As(err, &re) {
			return "", fmt.Errorf("%s: %w", o.Provider.Name(), err)
		}
		if try == maxTries {
			return "", fmt.Errorf("%s: %d tries: %w", o.Provider.Name(), maxTries, err)
		}
		if re.Wait > maxWait {
			return "", fmt.Errorf("%s asks to wait %s, more than %s: %w", o.Provider.Name(), re.Wait, maxWait, err)
		}
		if err := sleep(ctx, re.Wait); err != nil {
			return "", err
		}
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// readUnit reads one unit: a reading that fails its check is asked for once
// more, with the reason; a second failure stops the build.
func (o AnalyseOptions) readUnit(ctx context.Context, u *notesUnit, x *placeIndex) (unitReading, error) {
	refs, per, err := unitRefs(x, u)
	if err != nil {
		return unitReading{}, err
	}
	text := unitText(u, per)
	var last error
	for attempt := 1; attempt <= 2; attempt++ {
		ask := text
		if last != nil {
			ask += fmt.Sprintf("\nYour last reply for this unit was refused: %v. Reply again, following the rules.\n", last)
		}
		reply, err := o.call(ctx, notesPrompt, ask)
		if err != nil {
			return unitReading{}, err
		}
		r, err := parseReply(u.Key, reply)
		if err == nil {
			r = withRefTexts(r, refs)
			err = checkReading(r, u, refs)
		}
		if err == nil {
			return r, nil
		}
		last = err
	}
	return unitReading{}, fmt.Errorf("the reading failed its check twice: %w", last)
}

// analyse returns a checked reading for every unit: from the cache, or read
// through the provider and saved at once. Without Analyse, a unit with no
// reading stops the build.
func analyse(ctx context.Context, o AnalyseOptions, units []*notesUnit, x *placeIndex) (map[string]unitReading, error) {
	if o.CacheDir == "" {
		return nil, fmt.Errorf("no notes cache directory")
	}
	cache, err := readCache(o.CacheDir, units)
	if err != nil {
		return nil, err
	}
	// A unit is read when it has no reading, when its cached reading no
	// longer fits it as this build finds its refs, or with Reanalyse.
	var todo []*notesUnit
	var why []string
	for _, u := range units {
		r, ok := cache[u.Key]
		switch {
		case o.Reanalyse:
			todo = append(todo, u)
		case !ok:
			todo = append(todo, u)
			why = append(why, fmt.Sprintf("unit %s (%s): no reading", u.Key, strings.Join(u.Pages, "; ")))
		default:
			refs, _, err := unitRefs(x, u)
			if err != nil {
				return nil, err
			}
			if err := checkReading(r, u, refs); err != nil {
				todo = append(todo, u)
				why = append(why, fmt.Sprintf("unit %s (%s): %v", u.Key, strings.Join(u.Pages, "; "), err))
			}
		}
	}
	if len(todo) > 0 && !o.Analyse && !o.Reanalyse {
		return nil, fmt.Errorf("%d of %d trail notes units have no reading that fits in %s: run with -analyse:\n  %s",
			len(todo), len(units), o.CacheDir, strings.Join(why, "\n  "))
	}
	if len(todo) > 0 {
		if o.Provider == nil && o.Open != nil {
			if o.Provider, err = o.Open(); err != nil {
				return nil, err
			}
		}
		if o.Provider == nil {
			return nil, fmt.Errorf("%d trail notes units to read, and no AI provider", len(todo))
		}
		if err := os.MkdirAll(o.CacheDir, 0o755); err != nil {
			return nil, err
		}
		if o.Log != nil {
			fmt.Fprintf(o.Log, "reading %d of %d trail notes units through %s\n", len(todo), len(units), o.Provider.Name())
		}
	}
	for i, u := range todo {
		r, err := o.readUnit(ctx, u, x)
		if err != nil {
			return nil, fmt.Errorf("trail notes unit %s (%s): %w", u.Key, strings.Join(u.Pages, "; "), err)
		}
		if err := writeReading(o.CacheDir, r); err != nil {
			return nil, err
		}
		cache[u.Key] = r
		if o.Log != nil {
			fmt.Fprintf(o.Log, "  %d/%d %s\n", i+1, len(todo), u.Key)
		}
	}
	return cache, nil
}
