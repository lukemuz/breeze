package engine

import (
	"fmt"
	"github.com/lukemuz/breeze/internal/goals"
	"net/http"
	"strings"
	"testing"
)

type prices map[string]string

func (p prices) RoundTrip(r *http.Request) (*http.Response, error) {
	body := p[r.URL.Path]
	if body == "" {
		return response{503, "down"}.RoundTrip(r)
	}
	return response{200, body}.RoundTrip(r)
}
func TestDeliveredPriceWatch(t *testing.T) {
	e := newTestEngine(t)
	offer := func(shipping string) string {
		return `{"seller":"Outlet","variant":"blue","stock":"in","price":"480","currency":"USD","shipping":` + shipping + "}"
	}
	site := prices{"/over": offer("40"), "/unknown": offer("null"), "/ok": `<html><script type="application/ld+json">{"@type":"Product","sku":"blue","offers":{"seller":{"name":"Shop"},"availability":"https://schema.org/InStock","priceCurrency":"USD","price":"490.00","shippingDetails":{"shippingRate":{"currency":"USD","value":5}}}}</script></html>`}
	e.WebTransport = site
	g := runGoal(t, e, goals.Goal{Objective: "Watch", Tools: []string{"web"}, Profile: "compare", Comparison: &goals.Comparison{Variant: "blue", Currency: "USD", Ceiling: 50000, URLs: []string{"https://example.org/over", "https://example.org/unknown", "https://example.org/ok"}}})
	r := g.LastRun
	if len(r.Offers) != 3 || r.Offers[0].Assessment != "over budget" || r.Offers[1].Assessment != "unknown delivery" || r.Offers[2].Total() != 49500 || !r.Surfaced || !strings.Contains(r.Summary, "495.00") {
		t.Fatalf("%+v", r)
	}
	site["/ok"] += "<div>new marketing</div>"
	g = runGoal(t, e, g)
	if g.LastRun.Surfaced {
		t.Fatal("copy triggered alert")
	}
	checked := g.LastRun.Offers[2].Checked
	delete(site, "/ok")
	g = runGoal(t, e, g)
	stale := g.LastRun.Offers[2]
	if stale.Total() != 49500 || stale.Error == "" || !stale.Checked.Equal(checked) || g.LastRun.Surfaced {
		t.Fatal(stale)
	}
	e.WebTransport = prices{}
	g = runGoal(t, e, g)
	if g.LastRun.Outcome != goals.OutcomeError || g.LastRun.Offers[2].Total() != 49500 {
		t.Fatal(g.LastRun)
	}
	count := 0
	for _, item := range e.Inbox.Active() {
		if item.GoalID == g.ID {
			count++
		}
	}
	if count != 1 {
		t.Fatal(e.Inbox.Active())
	}
}
func TestFareWatch(t *testing.T) {
	e := newTestEngine(t)
	site := prices{}
	e.WebTransport = site
	feed := func(price int, day int) string {
		return fmt.Sprintf(`{"seller":"Example","variant":"A-B","stock":"in","price":%d,"currency":"USD","fees":"25","depart":"2099-06-12T12:00:00-04:00","arrive":"2099-06-12T16:00:00-04:00","baggage":"1 bag","cancel_by":"2099-06-%02dT10:00:00Z"}`, price, day)
	}
	site["/trip"] = feed(200, 5)
	g := runGoal(t, e, goals.Goal{Objective: "Compare flights", Tools: []string{"web"}, Profile: "compare", Comparison: &goals.Comparison{Variant: "A-B", Currency: "USD", Ceiling: 30000, URLs: []string{"https://example.org/trip"}, Earliest: "2099-06-10", Latest: "2099-06-14"}})
	if !g.LastRun.Surfaced || g.LastRun.Offers[0].Total() != 22500 {
		t.Fatal(g.LastRun)
	}
	for _, v := range []string{feed(200, 4), feed(250, 4)} {
		site["/trip"] = v
		g = runGoal(t, e, g)
		if !g.LastRun.Surfaced || !strings.Contains(g.LastRun.Summary, "changed") {
			t.Fatal(g.LastRun)
		}
		g = runGoal(t, e, g)
		if g.LastRun.Surfaced {
			t.Fatal("duplicate")
		}
	}
}
