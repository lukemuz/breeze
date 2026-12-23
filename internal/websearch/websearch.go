// Package websearch looks up public web pages for models whose provider has
// no search of its own.
package websearch

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	exaURL   = "https://mcp.exa.ai/mcp?tools=web_search_exa"
	braveURL = "https://api.search.brave.com/res/v1/web/search"
	results  = 6
	maxQuery = 400
	maxBody  = 2 << 20
)

var (
	ErrLimit  = errors.New("the free search limit was reached. Try again later, or add a Brave key in Settings → Web search")
	ErrKey    = errors.New("Brave rejected the search key. Check it in Settings → Web search")
	errFailed = errors.New("web search failed")
	errQuery  = errors.New("search for something under 400 characters")
)

type Client struct {
	Transport http.RoundTripper
	// BraveKey selects Brave. Without one, searches use Exa's free service.
	BraveKey string
}

func (c Client) Search(ctx context.Context, query string) (string, error) {
	query = strings.Join(strings.Fields(query), " ")
	if query == "" || len(query) > maxQuery {
		return "", errQuery
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	search := c.exa
	if c.BraveKey != "" {
		search = c.brave
	}
	out, err := search(ctx, query)
	// Both services drop the odd request. Limits and bad keys do not recover.
	if errors.Is(err, errFailed) && ctx.Err() == nil {
		out, err = search(ctx, query)
	}
	return out, err
}

func (c Client) do(req *http.Request) (*http.Response, error) {
	client := http.Client{Transport: c.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		if ctxErr := req.Context().Err(); errors.Is(ctxErr, context.Canceled) {
			return nil, ctxErr
		}
		return nil, fmt.Errorf("%w: the service is unreachable", errFailed)
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		if res.StatusCode == http.StatusTooManyRequests {
			return nil, ErrLimit
		}
		return nil, fmt.Errorf("%w (HTTP %d)", errFailed, res.StatusCode)
	}
	return res, nil
}

// exa makes one stateless call to Exa's public MCP endpoint.
func (c Client) exa(ctx context.Context, query string) (string, error) {
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{
		"name": "web_search_exa", "arguments": map[string]any{"query": query, "objective": query, "numResults": results},
	}})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, exaURL, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	res, err := c.do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	var reply struct {
		Result struct {
			IsError bool
			Content []struct{ Type, Text string }
		}
	}
	found := false
	scan := bufio.NewScanner(io.LimitReader(res.Body, maxBody))
	scan.Buffer(nil, maxBody)
	for scan.Scan() && !found {
		line := strings.TrimSpace(strings.TrimPrefix(scan.Text(), "data:"))
		found = strings.HasPrefix(line, "{") && json.Unmarshal([]byte(line), &reply) == nil
	}
	var out []string
	for _, b := range reply.Result.Content {
		if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
			out = append(out, b.Text)
		}
	}
	text := strings.Join(out, "\n\n")
	if !found || reply.Result.IsError || text == "" {
		if strings.Contains(strings.ToLower(text), "rate limit") {
			return "", ErrLimit
		}
		return "", fmt.Errorf("%w: no usable result", errFailed)
	}
	return text, nil
}

func (c Client) brave(ctx context.Context, query string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, braveURL+"?"+url.Values{"q": {query}, "count": {"8"}, "extra_snippets": {"true"}}.Encode(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Subscription-Token", c.BraveKey)
	res, err := c.do(req)
	if err != nil {
		// Brave answers 422 for an unknown token.
		if s := err.Error(); strings.Contains(s, "401") || strings.Contains(s, "403") || strings.Contains(s, "422") {
			return "", ErrKey
		}
		if errors.Is(err, ErrLimit) {
			return "", errors.New("your Brave search limit was reached. Try again later")
		}
		return "", err
	}
	defer res.Body.Close()
	var reply struct {
		Web struct {
			Results []struct {
				Title, URL, Description, Age string
				Extra                        []string `json:"extra_snippets"`
			}
		}
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxBody)).Decode(&reply); err != nil {
		return "", fmt.Errorf("%w: no usable result", errFailed)
	}
	if len(reply.Web.Results) == 0 {
		return "No results. Try different words.", nil
	}
	plain := strings.NewReplacer("<strong>", "", "</strong>", "")
	var b strings.Builder
	for _, r := range reply.Web.Results {
		fmt.Fprintf(&b, "Title: %s\nURL: %s\n", r.Title, r.URL)
		if r.Age != "" {
			fmt.Fprintf(&b, "Published: %s\n", r.Age)
		}
		for _, s := range append([]string{r.Description}, r.Extra...) {
			b.WriteString(html.UnescapeString(plain.Replace(s)) + "\n")
		}
		b.WriteString("\n")
	}
	return strings.TrimSpace(b.String()), nil
}
