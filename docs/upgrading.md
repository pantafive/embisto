# Upgrading

What to change in a client, in a server's settings and alerts, and in Go code when you move to a new minor version of embisto.

## From 0.3 to 0.4

What is marked **works on 0.3 too** can change before the upgrade.

### HTTP

A failed page changes its status, not its `code`:

```text
GET /v1/preview?url=https://example.com/post      the page answers 503

0.3   502 Bad Gateway
      {"title":"Bad Gateway","status":502,"detail":"the page could not be fetched","code":"fetch_failed"}

0.4   424 Failed Dependency
      {"title":"Failed Dependency","status":424,"detail":"the page could not be fetched","code":"fetch_failed"}
```

| Request | 0.3 | 0.4 |
|---|---|---|
| The page cannot be fetched, `fetch_failed` | 502 | 424 |
| The page is too slow, `timeout` | 504 | 424 |
| JSON or XML over 5 MiB, `too_large` | 502 | 424 |
| HTML over 5 MiB | `too_large`, 502 | 200 with a card |
| A preview beyond `EMBISTO_MAX_CONCURRENT_PREVIEWS` | 503 `busy` at once | a card, or 503 `busy` after two seconds; at once when four already wait per slot |
| `lang=en-a`, malformed | 200 | 400 `invalid_request` |

`/i/` answers `fetch_failed` and `timeout` with 424 too. `/iframely` and `/oembed` keep the statuses of a failed page.

In a client, decide by `code`, which **works on 0.3 too**:

```javascript
// before
if (response.status === 502 || response.status === 504) showPlainLink();

// after
const preview = await response.json();
if (["fetch_failed", "timeout", "too_large"].includes(preview.code)) showPlainLink();
```

- An HTTP library that repeats 502 and 504 by itself no longer repeats these. Ask again for `fetch_failed` and `timeout`, once `Cache-Control` has run out.
- Give a preview more than 7 seconds: up to two for a slot and five to make it.

### Server settings and metrics

```sh
# 0.3
EMBISTO_CACHE_MIN_TTL=2h

# 0.4
EMBISTO_CACHE_TTL=2h
```

- An `EMBISTO_CACHE_MIN_TTL` of an hour or less did nothing. Remove it: renamed, it would shorten the hour that a page saying nothing about caching is kept.
- For no cap, `EMBISTO_CACHE_MAX_TTL=0` is enough; 0.3 also needed `EMBISTO_CACHE_MIN_TTL=0`.
- In `embisto_http_requests_total`, a page that fails on `/v1/preview` or `/i/` counts as `status="424"` instead of `"502"` and `"504"`. An alert on 502 and 504 no longer sees it, not even when every page fails because the server has lost its network. Alert on `status=~"424|502|504"`, which **works on 0.3 too**.
- `embisto_cache_ttl_source_total{source="min"}` is now `source="default"`.

### Go library: what no longer builds

The cache in memory; the options of 0.3 here are the defaults of 0.4:

```go
// 0.3
previews := cache.New(core, cache.NewMemory(64<<20, nil), cache.Options{
	TTL: time.Hour, MaxTTL: 24 * time.Hour, FailureTTL: time.Minute,
})

// 0.4
previews := cache.New(core, cache.NewMemory(64<<20), cache.Options{})
```

The cache in Redis:

```go
// 0.3
shared, err := cache.NewRedis(url, cache.RedisOptions{Log: log})
// …
previews := cache.New(core, shared, cache.Options{
	TTL: time.Hour, MaxTTL: 24 * time.Hour, FailureTTL: time.Minute, Locker: shared,
})

// 0.4
shared, err := redisstore.New(url, redisstore.Options{Log: log})
// …
previews := cache.New(core, shared, cache.Options{})
```

The status of a failure:

```go
var failed *card.Error
if errors.As(err, &failed) {
	// 0.3
	log.Println("the page answered", failed.Status)
	// 0.4
	log.Println("the page answered", failed.PageStatus)

	// the status to answer with; works on 0.3 too
	w.WriteHeader(failed.HTTPStatus())
}
```

| 0.3 | 0.4 |
|---|---|
| `cache.Options{TTL: a, MinTTL: b}` | `cache.Options{TTL: max(a, b)}` |
| `cache.Redis`, `cache.RedisObserver` | `redisstore.Store`, `redisstore.Observer` |
| `cache.TTLMin` | `cache.TTLDefault` |

### Go library: what builds and does something else

Codes and statuses:

```go
card.CodeOf(context.Canceled)         // 0.3: fetch_failed   0.4: canceled
card.CodeOf(context.DeadlineExceeded) // 0.3: fetch_failed   0.4: timeout
card.CodeFetchFailed.Status()         // 0.3: 502            0.4: 424
```

A zero in `cache.Options`:

```go
// before: nothing of a page that says nothing, no failures, no cap
cache.Options{}

// after: the same; works on 0.3 too
cache.Options{TTL: -1, FailureTTL: -1, MaxTTL: -1}
```

A language that is not one tag, which 0.3 ignored and 0.4 refuses as `invalid_request` for every page:

```go
// before
options := card.Options{Language: "de-DE,de;q=0.9"}

// after; works on 0.3 too
var options card.Options
tags, _, err := language.ParseAcceptLanguage(header) // golang.org/x/text/language
// "*", which fetch in Node sends by itself, parses as "mul"
if err == nil && len(tags) > 0 && tags[0].String() != "mul" {
	options.Language = tags[0].String()
}
```

Of a locale such as `en_US.UTF-8` or `de_DE@euro`, pass the part before the dot or the `@`, and nothing for `C` or `POSIX`. A negative `MaxWidth` or `MaxHeight` is refused too: pass zero for none.

A refused thumbnail:

```go
// before
if err == thumbnails.ErrBusy {

// after; works on 0.3 too
if errors.Is(err, thumbnails.ErrBusy) {
```

`card.CodeOf` of such an error is now its own code, such as `busy` or `image_too_large`, where it was `fetch_failed`. Its text is the catalogue's; the details are in what it wraps.

| 0.3 | 0.4 |
|---|---|
| HTML over `embisto.Options.MaxBodySize` failed with `too_large` | `Extract` makes a card from its beginning. `Fetch` of `embisto.NewFetcher` returns that beginning without an error: check `Response.Truncated` |
| `FailureTTL` over `MaxTTL` kept a failure for `FailureTTL` | `MaxTTL` caps it |
| A store in Redis without `Options.Locker` made a preview per instance | The layer takes the store's lock, and waits up to a minute when the instance that holds it dies; `LockTTL` sets how long |
| A store of your own that wraps a shared one | Give it a `Lock` that calls the shared store's, else each instance makes its own preview |
