// Package legacy supports existing structured price watches and inquiry receipts.
package legacy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/lukemuz/breeze/internal/goals"
	"github.com/lukemuz/breeze/internal/netguard"
)

var currencyCode = regexp.MustCompile("^[A-Z]{3}$")

func ValidateComparison(g goals.Goal) error {
	c := g.Comparison
	if c == nil || g.NoteID != "" || g.App != "" || g.Source != "" || g.Connector != "" || g.Worker != "" || len(g.Tools) != 1 || !g.HasTool(goals.ToolWeb) {
		return errors.New("comparisons use only the specified public sources")
	}
	for _, seller := range c.Exclude {
		if len(seller) > 300 {
			return errors.New("seller name too long")
		}
	}
	if len(c.Decision) > 96 || strings.TrimSpace(c.Variant) == "" || len(c.Variant) > 200 || c.Ceiling <= 0 || c.Ceiling > 100000000000 || !currencyCode.MatchString(c.Currency) || len(c.URLs) < 1 || len(c.URLs) > 8 || len(c.Exclude) > 40 {
		return errors.New("specify a variant, currency, positive ceiling and one to eight sources")
	}
	seen := map[string]bool{}
	for _, u := range c.URLs {
		if !netguard.ValidWebURL(u) || seen[u] {
			return errors.New("use distinct public HTTP(S) URLs without credentials")
		}
		seen[u] = true
	}
	for _, d := range []string{c.Until, c.Earliest, c.Latest} {
		if d != "" {
			if _, err := time.Parse("2006-01-02", d); err != nil {
				return errors.New("invalid comparison date")
			}
		}
	}
	if c.Earliest > c.Latest || (c.Earliest == "") != (c.Latest == "") {
		return errors.New("enter a valid departure range")
	}
	return nil
}

var ldScript = regexp.MustCompile(`(?is)<script\b[^>]*\btype\s*=\s*["']application/ld\+json["'][^>]*>(.*?)</script\s*>`)
var amount = regexp.MustCompile(`^[0-9]{1,9}(\.[0-9]{1,2})?$`)

func cents(v any) int64 {
	s := fmt.Sprint(v)
	if !amount.MatchString(s) {
		return -1
	}
	a, b, _ := strings.Cut(s, ".")
	n, _ := strconv.ParseInt(a+(b + "00")[:2], 10, 64)
	return n
}

type object = map[string]any

func field(o object, key string) string {
	s, _ := o[key].(string)
	if len(s) > 300 {
		return ""
	}
	return strings.TrimSpace(s)
}
func child(o object, key string) object { v, _ := o[key].(object); return v }
func unpack(v any) []any {
	if a, ok := v.([]any); ok {
		return a
	}
	if v == nil {
		return nil
	}
	return []any{v}
}

// Only accept an unambiguous seller quote. Unstructured prose, aggregate
// low prices and missing costs are never treated as purchasable offers.
func parseOffer(b []byte, variant string) (goals.Offer, error) {
	var items []goals.Offer
	for _, row := range structuredRows(b) {
		p, _ := row.(object)
		if p == nil {
			continue
		}
		offers := unpack(p["offers"])
		if len(offers) == 0 && p["price"] != nil {
			offers = []any{p}
		}
		for _, raw := range offers {
			a, _ := raw.(object)
			if a == nil || a["price"] == nil || field(a, "@type") == "AggregateOffer" {
				continue
			}
			o := goals.Offer{Variant: field(p, "variant"), Seller: field(a, "seller"), Price: cents(a["price"]), Currency: field(a, "priceCurrency"), Extras: cents(a["shipping"]), Stock: "unknown", Depart: field(a, "depart"), Arrive: field(a, "arrive"), CancelBy: field(a, "cancel_by"), Baggage: field(a, "baggage")}
			if v := field(a, "sku"); v != "" {
				o.Variant = v
			}
			if o.Variant == "" {
				o.Variant = field(p, "sku")
			}
			if o.Variant == "" {
				o.Variant = field(p, "name")
			}
			if o.Seller == "" {
				o.Seller = field(child(a, "seller"), "name")
			}
			if o.Currency == "" {
				o.Currency = field(a, "currency")
			}
			if o.Depart != "" {
				o.Extras = cents(a["fees"])
			} else if a["shippingDetails"] != nil {
				o.Extras = -1
				details := unpack(a["shippingDetails"])
				if len(details) == 1 {
					d, _ := details[0].(object)
					rate := child(d, "shippingRate")
					if field(rate, "currency") == o.Currency && d["doesNotShip"] != true && d["shippingDestination"] == nil {
						o.Extras = cents(rate["value"])
					}
				}
			}
			stock := field(a, "availability")
			if stock == "" {
				stock = field(a, "stock")
			}
			switch strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(stock, "https://schema.org/"), "http://schema.org/")) {
			case "in", "instock":
				o.Stock = "in"
			case "out", "outofstock", "soldout":
				o.Stock = "out"
			}
			if _, err := time.Parse(time.RFC3339, o.CancelBy); err != nil {
				o.CancelBy = ""
			}
			items = append(items, o)
		}
	}
	if len(items) == 1 {
		return items[0], nil
	}
	var matches []goals.Offer
	for _, o := range items {
		if strings.EqualFold(o.Variant, variant) {
			matches = append(matches, o)
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	return goals.Offer{}, errors.New("could not identify a single structured offer for this variant")
}

func structuredRows(b []byte) []any {
	docs := [][]byte{bytes.TrimSpace(b)}
	if bytes.HasPrefix(docs[0], []byte("<")) {
		docs = nil
		for _, m := range ldScript.FindAllSubmatch(b, 32) {
			docs = append(docs, m[1])
		}
	}
	var all []any
	for _, doc := range docs {
		if !json.Valid(doc) {
			continue
		}
		var value any
		dec := json.NewDecoder(bytes.NewReader(doc))
		dec.UseNumber()
		if dec.Decode(&value) != nil {
			continue
		}
		rows := unpack(value)
		if root, ok := value.(object); ok && root["@graph"] != nil {
			rows = unpack(root["@graph"])
		}
		all = append(all, rows...)
	}
	return all
}

func readSource(ctx context.Context, transport http.RoundTripper, u string) ([]byte, error) {
	client := http.Client{Transport: transport, Timeout: 12 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d · supply a direct offer URL", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, (1<<20)+1))
	if err != nil || len(b) > 1<<20 {
		return nil, errors.New("incomplete offer or response over 1 MiB")
	}
	return b, nil
}
func fetchOffer(ctx context.Context, transport http.RoundTripper, u, variant string) (goals.Offer, error) {
	b, err := readSource(ctx, transport, u)
	if err != nil {
		return goals.Offer{}, err
	}
	return parseOffer(b, variant)
}
func assessment(c *goals.Comparison, o goals.Offer, now time.Time) string {
	if o.Seller == "" || o.Variant == "" || o.Currency == "" {
		return "missing seller, variant or currency"
	}
	if !strings.EqualFold(o.Variant, c.Variant) {
		return "different variant"
	}
	for _, s := range c.Exclude {
		if strings.EqualFold(o.Seller, strings.TrimSpace(s)) {
			return "excluded seller"
		}
	}
	if o.Currency != c.Currency {
		return "different currency"
	}
	if o.Stock == "out" {
		return "unavailable"
	}
	if o.Stock != "in" {
		return "unknown stock"
	}
	if o.Price <= 0 {
		return "unknown price"
	}
	if c.Earliest == "" && o.Depart != "" {
		return "select a travel window for this fare"
	}
	if c.Earliest != "" {
		d, err := time.Parse(time.RFC3339, o.Depart)
		a, errA := time.Parse(time.RFC3339, o.Arrive)
		if err != nil || errA != nil || !a.After(d) {
			return "unverified travel times"
		}
		date := d.Format("2006-01-02")
		if date < c.Earliest || date > c.Latest || !d.After(now) {
			return "outside travel window"
		}
		if o.Extras < 0 {
			return "unknown fees"
		}
		if o.Baggage == "" {
			return "unknown baggage terms"
		}
	} else if o.Extras < 0 {
		return "unknown delivery"
	}
	if o.Total() > c.Ceiling {
		return "over budget"
	}
	return "within budget"
}

func RunComparison(ctx context.Context, transport http.RoundTripper, g goals.Goal, now time.Time) (goals.RunOutput, error) {
	c := g.Comparison
	out := goals.RunOutput{}
	if c.Until != "" && now.Local().Format("2006-01-02") > c.Until {
		out.Report = goals.Report{Outcome: goals.OutcomeDone, Summary: "Watch ended. Check history for the last observed quotes."}
		return out, nil
	}
	previous := map[string]goals.Offer{}
	if g.LastRun != nil {
		for _, o := range g.LastRun.Offers {
			previous[o.URL] = o
		}
	}
	failed, matched := 0, 0
	var changes []string
	for _, u := range c.URLs {
		old := previous[u]
		o, err := fetchOffer(ctx, transport, u, c.Variant)
		ev := goals.Evidence{URL: u}
		if err != nil {
			failed++
			o = old
			if o.Checked.IsZero() {
				o.Price = -1
				o.Extras = -1
				o.Stock = "unknown"
			}
			o.Error = fmt.Sprintf("%.300s", strings.Join(strings.Fields(err.Error()), " "))
			ev.Error = o.Error
		} else {
			o.Assessment = assessment(c, o, now)
			data, _ := json.Marshal(o)
			ev.Digest = goals.SummaryHash(string(data))
			ev.Preview = fmt.Sprintf("%s · %s · %s", o.Variant, o.Seller, o.Assessment)
			o.Checked = time.Now().UTC()
			qualifies := o.Assessment == "within budget"
			if qualifies {
				matched++
			}
			notice := ""
			if c.Earliest != "" && !old.Checked.IsZero() && old.Assessment != "excluded seller" && o.Assessment != "excluded seller" {
				notice = changedFare(old, o)
			}
			if notice != "" {
				changes = append(changes, notice)
			} else if qualifies && (old.Assessment != "within budget" || o.Total() < old.Total() || o.Seller != old.Seller) {
				changes = append(changes, fmt.Sprintf("%s · %s %d.%02d including costs. Review the source before deciding.", o.Seller, o.Currency, o.Total()/100, o.Total()%100))
			} else if old.Assessment == "within budget" && !qualifies {
				changes = append(changes, fmt.Sprintf("%s no longer qualifies · %s.", old.Seller, o.Assessment))
			}
		}
		o.URL = u
		out.Offers = append(out.Offers, o)
		out.Evidence = append(out.Evidence, ev)
		out.ToolCalls = append(out.ToolCalls, "quote")
	}
	if failed == len(c.URLs) {
		return out, errors.New("all sources failed. Check the comparison for stale offers")
	}
	out.Report = goals.Report{Outcome: goals.OutcomeNothingNew, Summary: fmt.Sprintf("%d within budget · %d unchecked · %d sources", matched, failed, len(c.URLs))}
	if len(changes) > 0 {
		out.Report.Outcome = goals.OutcomeProgress
		out.Report.Summary = strings.Join(changes, "\n\n")
	}
	if c.Once {
		out.Report.Outcome = goals.OutcomeDone
	}
	return out, nil
}

func changedFare(old, current goals.Offer) string {
	var lines []string
	value := func(o goals.Offer) string {
		if o.Total() < 0 {
			return "unknown"
		}
		return fmt.Sprintf("%s %d.%02d", o.Currency, o.Total()/100, o.Total()%100)
	}
	change := func(label, before, after string) {
		if after == before {
			return
		}
		if before == "" {
			before = "unknown"
		}
		if after == "" {
			after = "unknown"
		}
		lines = append(lines, label+" "+before+" → "+after)
	}
	change("Total", value(old), value(current))
	change("Cancellation deadline", old.CancelBy, current.CancelBy)
	change("Departure", old.Depart, current.Depart)
	change("Arrival", old.Arrive, current.Arrive)
	change("Baggage", old.Baggage, current.Baggage)
	change("Availability", old.Stock, current.Stock)
	change("Seller", old.Seller, current.Seller)
	change("Route", old.Variant, current.Variant)
	if len(lines) == 0 {
		return ""
	}
	next := "Review affected plans and follow-ups before committing."
	if current.Assessment != "within budget" {
		next = "Hold this option and compare alternatives."
	} else if old.CancelBy != current.CancelBy {
		next = "Review your cancellation reminder before making a decision."
	}
	return fmt.Sprintf("%s itinerary changed · %s. %s. %s", current.Seller, strings.Join(lines, " · "), current.Assessment, next)
}
