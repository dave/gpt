package vnxbuild

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestAnthropicProvider: the request the Messages API gets, the reply's
// text, a 429 or 529 as a RetryError with the wait the reply names, and a
// refusal or other stop as an error. A local server stands in for the API.
func TestAnthropicProvider(t *testing.T) {
	for _, c := range []struct {
		name   string
		status int
		header map[string]string
		body   string
		text   string
		wait   time.Duration // a RetryError's
		want   string        // any other error
	}{
		{name: "a reply", status: 200, body: `{"stop_reason":"end_turn","content":[{"type":"thinking","thinking":""},{"type":"text","text":"{\"notes\":[]}"}]}`, text: `{"notes":[]}`},
		{name: "429 with retry-after", status: 429, header: map[string]string{"retry-after": "12"}, body: `{"type":"error"}`, wait: 12 * time.Second},
		{name: "529 with none", status: 529, body: `{"type":"error"}`, wait: overloadedWait},
		{name: "a bad retry-after", status: 429, header: map[string]string{"retry-after": "soon"}, want: `retry-after "soon"`},
		{name: "401", status: 401, body: `{"error":"bad key"}`, want: "HTTP 401"},
		{name: "a refusal", status: 200, body: `{"stop_reason":"refusal","content":[]}`, want: `"refusal"`},
		{name: "cut off", status: 200, body: `{"stop_reason":"max_tokens","content":[{"type":"text","text":"{"}]}`, want: `"max_tokens"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("x-api-key") != "k" || r.Header.Get("anthropic-version") != anthropicVersion {
					http.Error(w, "headers", 400)
					return
				}
				var req map[string]any
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req["model"] != "m" || req["system"] != "sys" {
					http.Error(w, "body", 400)
					return
				}
				// No fallback model (house rule: no fallbacks).
				if _, ok := req["fallbacks"]; ok || r.Header.Get("anthropic-beta") != "" {
					http.Error(w, "body", 400)
					return
				}
				for k, v := range c.header {
					w.Header().Set(k, v)
				}
				w.WriteHeader(c.status)
				w.Write([]byte(c.body))
			}))
			defer srv.Close()
			p := &anthropicProvider{key: "k", model: "m", url: srv.URL, client: srv.Client()}
			text, err := p.Read(context.Background(), "sys", "unit")
			var re *RetryError
			switch {
			case c.text != "":
				if err != nil || text != c.text {
					t.Fatalf("%q, %v, want %q", text, err, c.text)
				}
			case c.wait != 0:
				if !errors.As(err, &re) || re.Wait != c.wait {
					t.Fatalf("%v, want a RetryError waiting %s", err, c.wait)
				}
			default:
				if err == nil || errors.As(err, &re) || !strings.Contains(err.Error(), c.want) {
					t.Fatalf("%v, want an error with %q", err, c.want)
				}
			}
		})
	}
}
