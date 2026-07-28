package chocodata

import (
	"context"
	"errors"
	"os"
	"testing"
)

func client(t *testing.T) *Client {
	k := os.Getenv("CHOCODATA_API_KEY")
	if k == "" {
		t.Skip("CHOCODATA_API_KEY not set")
	}
	return New(k)
}

func TestLive(t *testing.T) {
	c := client(t)
	ctx := context.Background()

	cases := []struct {
		name string
		fn   func() (Result, error)
		key  string
	}{
		{"amazon.product", func() (Result, error) { return c.AmazonProduct(ctx, Params{"query": "0143127748"}) }, "asin"},
		{"amazon.search", func() (Result, error) { return c.AmazonSearch(ctx, Params{"query": "laptop"}) }, "products"},
		{"walmart.product", func() (Result, error) {
			return c.WalmartProduct(ctx, Params{"url": "https://www.walmart.com/ip/19075520026"})
		}, "price"},
		{"walmart.search", func() (Result, error) { return c.WalmartSearch(ctx, Params{"query": "laptop"}) }, "results"},
		{"bing.search", func() (Result, error) { return c.BingSearch(ctx, Params{"q": "coffee", "count": 5}) }, "organic_results"},
		{"bing.images", func() (Result, error) { return c.BingImages(ctx, Params{"q": "red panda", "count": 5}) }, "safe_search"},
		{"ebay.product", func() (Result, error) {
			return c.EbayProduct(ctx, Params{"url": "https://www.ebay.com/itm/298520538688"})
		}, "currency"},
		{"ebay.search", func() (Result, error) { return c.EbaySearch(ctx, Params{"query": "laptop"}) }, "results"},
		{"tiktok.profile", func() (Result, error) { return c.TiktokProfile(ctx, Params{"username": "rotana"}) }, "stats"},
		{"youtube.video", func() (Result, error) { return c.YoutubeVideo(ctx, Params{"video_id": "dQw4w9WgXcQ"}) }, "title"},
		{"instagram.profile", func() (Result, error) { return c.InstagramProfile(ctx, Params{"username": "nasa"}) }, "username"},
		{"scrape generic", func() (Result, error) {
			var r Result
			err := c.Scrape(ctx, "bing", "videos", Params{"q": "coffee"}, &r)
			return r, err
		}, ""},
	}
	for _, tc := range cases {
		r, err := tc.fn()
		if err != nil {
			t.Errorf("FAIL %s: %v", tc.name, err)
			continue
		}
		if tc.key != "" {
			if _, ok := r[tc.key]; !ok {
				t.Errorf("FAIL %s: missing key %q", tc.name, tc.key)
				continue
			}
		}
		t.Logf("PASS %s", tc.name)
	}
}

func TestTypedErrors(t *testing.T) {
	ctx := context.Background()

	bad := New("asa_live_bad", WithMaxRetries(0))
	_, err := bad.AmazonProduct(ctx, Params{"query": "0143127748"})
	var e *Error
	if !errors.As(err, &e) || e.Status != 401 {
		t.Errorf("FAIL 401: got %v", err)
	} else {
		t.Logf("PASS 401 typed error (retryable=%v)", e.Retryable)
	}

	c := client(t)
	_, err = c.TiktokProfile(ctx, Params{"username": "_magitok"})
	if !errors.As(err, &e) || e.Status != 404 || e.Retryable {
		t.Errorf("FAIL 404: got %v", err)
	} else {
		t.Logf("PASS 404 not retryable")
	}
}
