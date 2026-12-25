package websearch

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type trip func(*http.Request) (*http.Response, error)

func (f trip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func answer(status int, body string, check func(*http.Request)) trip {
	return func(r *http.Request) (*http.Response, error) {
		if check != nil {
			check(r)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	}
}

func TestExa(t *testing.T) {
	for _, body := range []string{
		"event: message\ndata: {\"result\":{\"content\":[{\"type\":\"text\",\"text\":\"Title: Go\\nURL: https://go.dev\"}]}}\n\n",
		`{"result":{"content":[{"type":"text","text":"Title: Go\nURL: https://go.dev"}]}}`,
	} {
		c := Client{Transport: answer(200, body, func(r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			if r.URL.Host != "mcp.exa.ai" || !strings.Contains(string(raw), `"query":"go release"`) {
				t.Errorf("request %s %s", r.URL, raw)
			}
		})}
		if got, err := c.Search(t.Context(), " go  release "); err != nil || !strings.Contains(got, "https://go.dev") {
			t.Fatal(got, err)
		}
	}
	if _, err := (Client{Transport: answer(429, "", nil)}).Search(t.Context(), "go"); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
	for _, body := range []string{"", "nope", `{"error":{"message":"x"}}`, `{"result":{"isError":true,"content":[{"type":"text","text":"bad"}]}}`} {
		if got, err := (Client{Transport: answer(200, body, nil)}).Search(t.Context(), "go"); err == nil {
			t.Fatalf("accepted %q as %q", body, got)
		}
	}
}

func TestBrave(t *testing.T) {
	c := Client{BraveKey: "k", Transport: answer(200, `{"web":{"results":[{"title":"Go","url":"https://go.dev","description":"The <strong>Go</strong> &amp; tools","age":"May 1","extra_snippets":["More"]}]}}`, func(r *http.Request) {
		if r.URL.Host != "api.search.brave.com" || r.Header.Get("X-Subscription-Token") != "k" || r.URL.Query().Get("q") != "go" {
			t.Errorf("request %s", r.URL)
		}
	})}
	got, err := c.Search(t.Context(), "go")
	if err != nil || got != "Title: Go\nURL: https://go.dev\nPublished: May 1\nThe Go & tools\nMore" {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := (Client{BraveKey: "k", Transport: answer(422, "", nil)}).Search(t.Context(), "go"); !errors.Is(err, ErrKey) {
		t.Fatal(err)
	}
}

func TestQueryLimits(t *testing.T) {
	c := Client{Transport: answer(200, "", func(*http.Request) { t.Error("sent") })}
	for _, q := range []string{" ", strings.Repeat("x", maxQuery+1)} {
		if _, err := c.Search(t.Context(), q); err == nil {
			t.Error("accepted", len(q))
		}
	}
}

func TestSearchRetriesOnce(t *testing.T) {
	good := `{"result":{"content":[{"type":"text","text":"found"}]}}`
	for _, c := range []struct {
		status, calls int
		ok            bool
	}{{502, 2, true}, {429, 1, false}} {
		calls := 0
		first := answer(c.status, "", nil)
		then := answer(200, good, nil)
		got, err := (Client{Transport: trip(func(r *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				return first.RoundTrip(r)
			}
			return then.RoundTrip(r)
		})}).Search(t.Context(), "go")
		if calls != c.calls || (err == nil) != c.ok || c.ok && got != "found" {
			t.Fatal(c.status, calls, got, err)
		}
	}
}
