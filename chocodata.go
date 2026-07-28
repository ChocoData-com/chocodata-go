// Package chocodata is the official Go SDK for the Chocodata web scraping API.
//
// The API is one GET per call:
//
//	https://api.chocodata.com/api/v1/{target}/{resource}?api_key=...
//
// The key travels as a QUERY PARAMETER. There is no header auth: sending
// Authorization: Bearer or X-API-Key returns 401 (verified 2026-07-28).
//
// Parameters are not uniform across targets, so this SDK exposes the endpoints
// it has verified as methods with their real parameter names, and everything
// else through Scrape. amazon.product takes "query", walmart.product takes
// "url" or "id" and rejects "query", and bing.search takes "q".
package chocodata

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// Version of this SDK, sent in the User-Agent.
	Version = "0.1.0"
	// DefaultBaseURL is the production API root.
	DefaultBaseURL = "https://api.chocodata.com/api/v1"
)

// Error is a structured API failure. Retryable is the server's own judgement,
// so a 404 is never retried while a 502 is.
type Error struct {
	Status    int
	Code      string
	Message   string
	Retryable bool
	RequestID string
}

func (e *Error) Error() string {
	return fmt.Sprintf("chocodata: %d %s: %s", e.Status, e.Code, e.Message)
}

// Params is a set of query parameters for an endpoint. Values may be string,
// int, bool, or float64; anything else is rendered with fmt.Sprint.
type Params map[string]any

// Client talks to the Chocodata API. The zero value is not usable; call New.
type Client struct {
	apiKey     string
	BaseURL    string
	HTTPClient *http.Client
	// MaxRetries applies to retryable failures only. Default 2.
	MaxRetries int
	// Debug logs each call to stderr via the Logf hook.
	Debug bool
	Logf  func(format string, args ...any)
}

// Option configures a Client.
type Option func(*Client)

// WithBaseURL overrides the API root. Mostly for testing.
func WithBaseURL(u string) Option { return func(c *Client) { c.BaseURL = strings.TrimRight(u, "/") } }

// WithHTTPClient supplies your own *http.Client, e.g. with a custom transport.
func WithHTTPClient(h *http.Client) Option { return func(c *Client) { c.HTTPClient = h } }

// WithMaxRetries sets the retry budget for retryable failures.
func WithMaxRetries(n int) Option { return func(c *Client) { c.MaxRetries = n } }

// WithDebug logs every request.
func WithDebug(on bool) Option { return func(c *Client) { c.Debug = on } }

// New returns a Client. The API key is required; get one at https://chocodata.com.
func New(apiKey string, opts ...Option) *Client {
	c := &Client{
		apiKey:     apiKey,
		BaseURL:    DefaultBaseURL,
		HTTPClient: &http.Client{Timeout: 90 * time.Second},
		MaxRetries: 2,
		Logf:       func(format string, args ...any) { fmt.Printf(format+"\n", args...) },
	}
	for _, o := range opts {
		o(c)
	}
	return c
}

func render(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case bool:
		return strconv.FormatBool(t)
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return fmt.Sprint(v)
	}
}

// Scrape calls any endpoint in the catalog and decodes the JSON into out,
// which is typically *map[string]any or a struct you define. This is the same
// code path the typed helpers use.
func (c *Client) Scrape(ctx context.Context, target, resource string, params Params, out any) error {
	u, err := url.Parse(fmt.Sprintf("%s/%s/%s", c.BaseURL, target, resource))
	if err != nil {
		return err
	}
	q := u.Query()
	q.Set("api_key", c.apiKey)
	for k, v := range params {
		if v == nil {
			continue
		}
		q.Set(k, render(v))
	}
	u.RawQuery = q.Encode()

	var last error
	for attempt := 0; attempt <= c.MaxRetries; attempt++ {
		if attempt > 0 {
			// Exponential backoff with jitter so parallel callers do not retry
			// in lockstep.
			d := time.Duration(math.Min(8000, 500*math.Pow(2, float64(attempt-1)))) * time.Millisecond
			d += time.Duration(rand.Intn(250)) * time.Millisecond
			if c.Debug {
				c.Logf("[chocodata] retry %d in %s", attempt, d)
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(d):
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return err
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "chocodata-go/"+Version)

		started := time.Now()
		res, err := c.HTTPClient.Do(req)
		if err != nil {
			// Context cancellation is the caller's decision, never retried.
			if ctx.Err() != nil {
				return ctx.Err()
			}
			last = &Error{Status: 0, Code: "network_error", Message: err.Error(), Retryable: true}
			if attempt < c.MaxRetries {
				continue
			}
			return last
		}

		body, readErr := io.ReadAll(res.Body)
		res.Body.Close()
		if c.Debug {
			c.Logf("[chocodata] %d %s/%s %s", res.StatusCode, target, resource, time.Since(started))
		}
		if readErr != nil {
			last = &Error{Status: res.StatusCode, Code: "read_error", Message: readErr.Error(), Retryable: true}
			if attempt < c.MaxRetries {
				continue
			}
			return last
		}

		if res.StatusCode >= 200 && res.StatusCode < 300 {
			if out == nil {
				return nil
			}
			return json.Unmarshal(body, out)
		}

		apiErr := parseError(res, body)
		last = apiErr
		if apiErr.Retryable && attempt < c.MaxRetries {
			continue
		}
		return apiErr
	}
	return last
}

func parseError(res *http.Response, body []byte) *Error {
	var envelope struct {
		Error     any    `json:"error"`
		Message   string `json:"message"`
		Retryable *bool  `json:"retryable"`
	}
	_ = json.Unmarshal(body, &envelope)

	code := fmt.Sprintf("http_%d", res.StatusCode)
	msg := envelope.Message
	switch e := envelope.Error.(type) {
	case string:
		code = e
	case map[string]any:
		if s, ok := e["code"].(string); ok {
			code = s
		}
		if msg == "" {
			if s, ok := e["message"].(string); ok {
				msg = s
			}
		}
	}
	if msg == "" {
		msg = fmt.Sprintf("request failed with %d", res.StatusCode)
	}
	// Trust the server's own flag; fall back to the status class.
	retryable := res.StatusCode == 429 || res.StatusCode >= 500
	if envelope.Retryable != nil {
		retryable = *envelope.Retryable
	}
	return &Error{
		Status:    res.StatusCode,
		Code:      code,
		Message:   msg,
		Retryable: retryable,
		RequestID: res.Header.Get("X-Request-Id"),
	}
}

// Result is the default decode target: the raw JSON object.
type Result map[string]any

func (c *Client) call(ctx context.Context, target, resource string, p Params) (Result, error) {
	var out Result
	if err := c.Scrape(ctx, target, resource, p, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// --- Verified endpoints. Each was smoke-tested against production. ---

// AmazonProduct fetches one product. Pass "query" (ASIN/ISBN) or "url",
// optionally "domain" to pick the marketplace (prices localise to it).
func (c *Client) AmazonProduct(ctx context.Context, p Params) (Result, error) {
	return c.call(ctx, "amazon", "product", p)
}

// AmazonSearch runs a search. Requires "query".
func (c *Client) AmazonSearch(ctx context.Context, p Params) (Result, error) {
	return c.call(ctx, "amazon", "search", p)
}

// WalmartProduct fetches one item. Pass "url" or "id"; it does not accept "query".
func (c *Client) WalmartProduct(ctx context.Context, p Params) (Result, error) {
	return c.call(ctx, "walmart", "product", p)
}

// WalmartSearch runs a search. Requires "query".
func (c *Client) WalmartSearch(ctx context.Context, p Params) (Result, error) {
	return c.call(ctx, "walmart", "search", p)
}

// BingSearch returns web results. The parameter is "q", not "query".
func (c *Client) BingSearch(ctx context.Context, p Params) (Result, error) {
	return c.call(ctx, "bing", "search", p)
}

// BingImages returns image results. Requires "q". safe_search "strict" (the
// default) also drops rows Bing flagged explicit and reports filtered_count.
func (c *Client) BingImages(ctx context.Context, p Params) (Result, error) {
	return c.call(ctx, "bing", "images", p)
}

// EbayProduct fetches one listing by "url" or "id". Returns an ISO currency
// plus currency_symbol, so listings are comparable across marketplaces.
func (c *Client) EbayProduct(ctx context.Context, p Params) (Result, error) {
	return c.call(ctx, "ebay", "product", p)
}

// EbaySearch runs a search. Requires "query".
func (c *Client) EbaySearch(ctx context.Context, p Params) (Result, error) {
	return c.call(ctx, "ebay", "search", p)
}

// TiktokProfile fetches a public profile by "username" or "url". A handle that
// no longer resolves returns a 404 item_not_found.
func (c *Client) TiktokProfile(ctx context.Context, p Params) (Result, error) {
	return c.call(ctx, "tiktok", "profile", p)
}

// YoutubeVideo fetches one video by "video_id" or "url".
func (c *Client) YoutubeVideo(ctx context.Context, p Params) (Result, error) {
	return c.call(ctx, "youtube", "video", p)
}

// InstagramProfile fetches a public profile. Requires "username".
func (c *Client) InstagramProfile(ctx context.Context, p Params) (Result, error) {
	return c.call(ctx, "instagram", "profile", p)
}
