# chocodata-go

Official Go SDK for the [Chocodata](https://chocodata.com) web scraping API.

Methods for the endpoints most people start with, a generic `Scrape` for the rest of the catalog, context-aware cancellation, retry with backoff, and a typed error. No dependencies beyond the standard library.

```bash
go get github.com/ChocoData-com/chocodata-go
```

Go 1.21+.

## Quick start

```go
package main

import (
	"context"
	"fmt"
	"log"

	chocodata "github.com/ChocoData-com/chocodata-go"
)

func main() {
	client := chocodata.New("asa_live_YOUR_KEY")

	product, err := client.AmazonProduct(context.Background(), chocodata.Params{
		"query": "0143127748",
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(product["asin"], product["title"])
}
```

Get a key at [chocodata.com](https://chocodata.com). The free tier is 1,000 requests, one time, no card.

## Authentication

The key travels as a query parameter, which the SDK handles for you. There is no header auth: sending `Authorization: Bearer` or `X-API-Key` returns 401.

## Endpoints

Every method below was smoke-tested against production before release.

```go
ctx := context.Background()

// Ecommerce
client.AmazonProduct(ctx, chocodata.Params{"query": "0143127748"})
client.AmazonProduct(ctx, chocodata.Params{"query": "0143127748", "domain": "de"})
client.AmazonSearch(ctx, chocodata.Params{"query": "laptop"})

client.WalmartProduct(ctx, chocodata.Params{"url": "https://www.walmart.com/ip/19075520026"})
client.WalmartSearch(ctx, chocodata.Params{"query": "laptop"})

client.EbayProduct(ctx, chocodata.Params{"url": "https://www.ebay.com/itm/298520538688"})
client.EbaySearch(ctx, chocodata.Params{"query": "laptop"})

// Search engines  (note: Bing takes "q", not "query")
client.BingSearch(ctx, chocodata.Params{"q": "coffee", "count": 10})
client.BingImages(ctx, chocodata.Params{"q": "red panda", "count": 20, "safe_search": "strict"})

// Social / video
client.TiktokProfile(ctx, chocodata.Params{"username": "rotana"})
client.YoutubeVideo(ctx, chocodata.Params{"video_id": "dQw4w9WgXcQ"})
client.InstagramProfile(ctx, chocodata.Params{"username": "nasa"})
```

**Parameters are not uniform across targets, and the SDK does not pretend otherwise.** `AmazonProduct` takes `query`; `WalmartProduct` takes `url` or `id` and rejects `query`; `BingSearch` takes `q`.

## Everything else

The catalog has 499 endpoints. Anything without a dedicated method decodes into whatever you give it:

```go
var out chocodata.Result
err := client.Scrape(ctx, "reddit", "post", chocodata.Params{
	"post_id":   "627akk",
	"subreddit": "askscience",
}, &out)
```

`Scrape` unmarshals into any target, so you can decode straight into your own struct:

```go
type Product struct {
	ASIN  string  `json:"asin"`
	Title string  `json:"title"`
	Price float64 `json:"price"`
}
var p Product
err := client.Scrape(ctx, "amazon", "product", chocodata.Params{"query": "0143127748"}, &p)
```

## Errors

```go
_, err := client.TiktokProfile(ctx, chocodata.Params{"username": "a-handle-that-is-gone"})

var apiErr *chocodata.Error
if errors.As(err, &apiErr) {
	fmt.Println(apiErr.Status)    // 404
	fmt.Println(apiErr.Code)      // "item_not_found"
	fmt.Println(apiErr.Retryable) // false
	fmt.Println(apiErr.RequestID) // for support
}
```

| Status | Code | Meaning |
|---|---|---|
| 400 | `invalid_params` | A required parameter is missing or the wrong type. The body names it. |
| 401 | `INVALID_API_KEY` | Key missing, unrecognised, or revoked. |
| 402 | `INSUFFICIENT_CREDITS` | Balance exhausted. |
| 404 | `item_not_found` | The item genuinely does not exist. Not retryable. |
| 429 | `RATE_LIMITED` | Over 120 requests / 60s, or over your plan's concurrency. |
| 502 | `extraction_failed` / `target_unreachable` | Retryable; the SDK already retried. |

**You are only charged on a 2xx.** Errors cost no credits.

## Options

```go
client := chocodata.New("asa_live_YOUR_KEY",
	chocodata.WithMaxRetries(3),                                  // default 2
	chocodata.WithHTTPClient(&http.Client{Timeout: 2 * time.Minute}),
	chocodata.WithDebug(true),
)
```

Retryable failures (429, 5xx, network) are retried with exponential backoff plus jitter. The SDK trusts the server's `retryable` flag, so a 404 is never retried. Context cancellation is always honoured and never retried.

## Concurrency

Requests are 120 per key per 60 seconds, plus a per-plan concurrency ceiling.

```go
var wg sync.WaitGroup
for _, asin := range []string{"0143127748", "B09B8V1LZ3", "B0BSHF7WHW"} {
	wg.Add(1)
	go func(a string) {
		defer wg.Done()
		p, err := client.AmazonProduct(ctx, chocodata.Params{"query": a})
		if err != nil {
			log.Println(a, err)
			return
		}
		fmt.Println(p["asin"], p["title"])
	}(asin)
}
wg.Wait()
```

## License

MIT
