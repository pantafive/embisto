# Changelog

All notable changes are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.4.0] - 2026-12-25

The [upgrade guide](https://github.com/pantafive/embisto/blob/v0.4.0/docs/upgrading.md) shows what to change, before and after.

### Changed

- **Breaking:** `/v1/preview` and `/i/` answer 424 when it is the page that failed, instead of 502 and 504, so a 5xx is never the page's. `card.Code.Status()`, `card.Catalogue()` and `Error.HTTPStatus()` give the same. `/iframely` and `/oembed` keep their statuses.
- **Breaking:** `EMBISTO_CACHE_TTL` (default `1h`) replaces `EMBISTO_CACHE_MIN_TTL`: how long a preview is kept when its page says nothing about caching; `0` keeps no such preview. The server does not start with the old variable set, nor with an `EMBISTO_CACHE_TTL` over `EMBISTO_CACHE_MAX_TTL`.
- **Breaking:** `card.CodeOf` gives `canceled` for a canceled context and `timeout` for an expired deadline, instead of `fetch_failed`, when the error carries no code of its own.
- **Breaking:** `card.Error.Status` is now `card.Error.PageStatus`: what the page answered, zero when it did not.
- **Breaking:** `Extract` and `Purge` of the library refuse a negative size or a malformed language as `invalid_request`, as the server does; both were ignored. The server now also refuses a malformed tag its own pattern lets through, such as `en-a`.
- **Breaking:** what `thumbnails.Signer.Verify`, `thumbnails.Resizer.Process` and `thumbnails.Cost` refuse is a `*card.Error` with its code. `errors.Is` with `thumbnails.ErrBusy` and the others works as before, `==` does not.
- **Breaking:** `Fetch` of `embisto.NewFetcher` returns the beginning of an HTML page over `Options.MaxBodySize` instead of failing with `too_large`; the new `card.Response.Truncated` says that a page was cut.
- **Breaking:** an empty `cache.Options` keeps previews as the server does: an hour when the page says nothing, 24 hours at most, and a failure for a minute.
- **Breaking:** the shared store in Redis moves from `cache` to the new package `cache/redisstore`. A program that does not use it no longer links the Redis client: the smallest one goes from 11.1 to 8.6 MB.
- **Breaking:** the cache layer takes the shared lock from its store, when the store implements `cache.Locker`.
- **Breaking:** `cache.NewMemory` takes only the budget, no clock.
- An HTML page over the 5 MiB body limit gets a card from its beginning instead of failing with `too_large`. Other text over the limit, such as JSON or XML, still fails.
- A preview beyond `EMBISTO_MAX_CONCURRENT_PREVIEWS` waits up to two seconds for a slot before it is refused as `busy`. At most four wait per slot; one more is refused at once. The slowest answer of one instance takes 7 seconds instead of 5.
- A caller whose own deadline ran out is answered `timeout` instead of 500 `internal`, or `fetch_failed` for thumbnails. A preview its caller canceled is no longer counted as an `error` card in `embisto_cards_total`, nor logged as a `poor card`.

### Removed

- **Breaking:** `cache.Options.MinTTL`, `cache.Options.Locker` and `cache.TTLMin`, and with the last the `min` source of `embisto_cache_ttl_source_total`.

### Fixed

- `EMBISTO_CACHE_MAX_TTL` alone works at any value: below five minutes, or `0` for no cap, it used to stop the server. It caps a failure too, as `cache.Options.MaxTTL` does in the library.
- Through the cache, the caller whose request failed gets the failure with its cause, so the `no preview` log line says why a fetch failed; the store still keeps no cause. Callers that waited on one shared request each get a preview of their own.
- A `max-age` or an `Age` too long to represent counts as 2^31 seconds: such a page is cached, where a `max-age` like `31536000000` used to count as zero.
- A page whose `Expires` is centuries before its `Date` and that carries an `Age` is not cached; an overflow kept it for `EMBISTO_CACHE_MAX_TTL`.
- A width or height below 0 or over 65536 pixels, stated by a page or an oEmbed answer, makes the size unknown instead of reaching the card.
- The answer to a request whose handler panicked carries `code: internal`, like every other problem.

### Security

- A response's headers are capped at 1 MiB; the standard library's 10 MiB applied before.
- `168.63.129.16`, where Azure serves its platform to every host, is refused like the link-local metadata address.
- A home page's picture address over 4096 bytes is no longer remembered.

## [0.3.3] - 2026-12-22

### Fixed

- A WebP picture is admitted for resizing by the memory its decoder holds at its peak, instead of 4 bytes a pixel: 5 when it is lossy without transparency, 13 when it is lossless or transparent, 28 when it is animated. A lossless, transparent or animated WebP too large for the memory pictures share is refused with 413 `too_many_pixels`.
- WebP pictures are decoded and encoded on the goroutine that resizes them, like the other formats; the output is the same.
- A WebP picture whose frame is larger than its header says is refused with 415 `unsupported_image`.

## [0.3.2] - 2026-12-14

### Changed

- The quickstart and the template example pull the image from Docker Hub as `pantafive/embisto:latest`; ghcr.io stays as an alternative.

### Security

- Release archives and the image are built with Go 1.27.5, which fixes six standard-library vulnerabilities reachable in 1.27.4, among them ones in `net/http` and `encoding/json`. The image build follows the `toolchain` line of `go.mod`.

## [0.3.1] - 2026-12-07

### Added

- The release image is also published on Docker Hub as `pantafive/embisto`, with the same tags as on ghcr.io.

### Changed

- Update go-redis to v9.24.1: a Redis server or proxy that announces a reply larger than 32 MiB no longer makes embisto allocate that much before the data arrives.
- Update Huma to v2.41.0, gen2brain/vpx to v0.4.1, golang.org/x/image to v0.48.0, golang.org/x/net to v0.63.0, golang.org/x/sync to v0.25.0 and golang.org/x/text to v0.44.0. The OpenAPI spec is unchanged.

### Security

- Release archives are built with Go 1.27.4, set by the `toolchain` line of `go.mod`. The v0.3.0 archives were built with Go 1.27.0 and carry standard-library vulnerabilities fixed since, among them HTTP/2 and HTTP/1 server crashes, unbounded `Range` header parsing and compromised intermediate certificates that `crypto/x509` did not distrust. The v0.3.0 image was built with Go 1.27.3 and carries one of them, GO-2026-6859.
- CI runs govulncheck on every pull request, every push to main and weekly.

## [0.3.0] - 2026-11-03

### Added

- Source-provided image alternative text in `image.alt` and `images[].alt`, extracted from Open Graph and Twitter Cards and escaped in HTML cards.

### Changed

- Update Huma to v2.40.0, golang.org/x/net to v0.62.0, and the image publishing login action to v4.7.0.

### Fixed

- Preview and home-page caches respect upstream storage restrictions; a minimum TTL no longer extends explicit origin lifetimes.
- Thumbnail validators identify encoded bytes, not source URLs, and caching follows source freshness instead of claiming immutable content. New signed paths avoid previously immutable cache entries; legacy paths remain accepted.
- Standalone provider cards also receive a favicon fallback. Favicon fallback uses the page origin even with a CDN base URL, multi-size icons use their largest declared size, and SVG URLs with query parameters rank behind raster icons.

## [0.2.0] - 2026-10-20

### Added

- `EMBISTO_MAX_CONCURRENT_PREVIEWS` (default 32) caps the previews made at once; any more get 503 `busy` with `Retry-After`. Cache hits take no slot.
- `Discovery.Timeout` limits oEmbed discovery on its own, 1 s in the defaults.
- `embisto help`, `-h` and `--help` print usage.
- Release archives carry `THIRD_PARTY_NOTICES`, the license notices of Go, every linked module and the oembed.com provider list; the image carries it with `LICENSE` in `/usr/share/doc/embisto/`.

### Changed

- **Breaking:** the purge, `DELETE /v1/preview`, is served only on the internal listener (`EMBISTO_METRICS_ADDR`, `:9090`). The API's listener answers it with 405, and its OpenAPI spec no longer lists it.
- **Breaking:** `embisto` fails on an unknown argument instead of starting the server.
- **Breaking:** `embisto sign` fails without `EMBISTO_PUBLIC_URL` instead of printing a bare path, and startup stops on an `EMBISTO_PUBLIC_URL` that is not an absolute http or https URL without a query.
- The image exposes only port 8080; the internal listener on 9090 must not be reachable from outside.
- `/healthz`, the OpenAPI document and the User-Agent report the version stamped at build time, else the module's, else `devel`, instead of a fixed 0.1.0.
- On stop, requests in flight get 24 seconds to finish instead of 10.
- A measured JPEG's width and height follow its EXIF orientation, so a photo stored sideways is reported at the size it is shown.
- The image tags `latest` and `major.minor` move only for a release, not for a pre-release such as `v0.2.0-rc.1`, which GitHub also marks as a pre-release. A release's notes are its section of this file. The main image carries the release image's OCI labels.
- `embisto pin` saves a measured picture as its width and height in `fixture.json` instead of its bytes, and a saved page keeps no attributes on `<html>`, `<head>` and `<body>`, and only `href` on `<base>`.
- The error code `invalid_options` of `/i/` is `invalid_size`, since the size is what it refuses; `card.CodeInvalidOptions` is `card.CodeInvalidSize` and `thumbnails.ErrOptions` is `thumbnails.ErrSize`.
- The OpenAPI tag of `/i/` is `Thumbnails`, no longer `Images`.
- Package `thumbs` is renamed `thumbnails`, after the feature; its `Builtin` and `NewBuiltin` are `Resizer` and `NewResizer`.
- `card.Source`'s method is `Read`, no longer `Extract`, which is `card.Extractor`'s.
- `card.Entry` is `card.CodeEntry`.
- `sites.OEmbed` is `sites.OEmbedList`, the provider for every site on the oembed.com list.
- `cache.BackendObserver` is `cache.RedisObserver`, with `RedisUp` and `RedisFailed`.
- Iframely's shapes move from `render` to the new package `iframely`: `render.Iframely` is `iframely.Renderer`, `render.IframelyOf` is `iframely.Of`, and `IframelyResponse`, `IframelyMeta`, `IframelyLink`, `IframelyMedia`, `IframelyError` and `IframelyErrorBody` drop their prefix. Their OpenAPI schema names are unchanged.

### Removed

- The `-key` flag of `scripts/iframely-compare`, since embisto takes no API key.

### Fixed

- Instagram, Facebook and LinkedIn are recognised on any subdomain, such as `de.linkedin.com` or `web.facebook.com`, so their login walls and refusals give the honest minimal card instead of an error.
- Concurrent previews of pages with several pictures whose responses carry `Cache-Control` or `Expires` no longer crash the server with a concurrent map write.
- A preview whose page arrived no longer fails with `timeout` when its oEmbed endpoint, home page, provider or a picture does not answer; the card is made from what did.
- A client that disconnects mid-preview gets 503 `canceled` instead of 500 `internal`, and the library returns the caller's context error instead of `timeout`.
- HTML entities in oEmbed titles, authors and provider names and in JSON-LD texts are decoded.
- A Content-Type with a parameter Go cannot read keeps its media type, a missing one is sniffed from the body, and `application/json+oembed` answers are read as text instead of making a bare file card.
- A byte-order mark at the start of a body is dropped, so oEmbed JSON that carries one is no longer lost.
- A listed oEmbed endpoint is also trusted without its trailing slash or with a format extension.
- Thumbnails charge a progressive JPEG's coefficients against the resizing memory limit; one without chroma subsampling near the pixel limit is now refused with 413 `too_many_pixels`.
- Thumbnails turn or mirror a JPEG as its EXIF orientation says.
- Cards list no thumbnails for AVIF, HEIC, BMP, TIFF and JPEG XL sources, whose `/i/` URLs answered 415.
- The docs' sample cards, Go snippets and OpenAPI text of `not_found` match what the code does, and the docs say that `EMBISTO_CACHE_MEMORY=0` leaves a shared cache on.

### Security

- Embed HTML from an oEmbed answer is kept only at a listed endpoint's path or beneath it at a segment boundary; a path that only starts like a listed one, or holds a dot segment or an escaped slash, is not trusted.
- Control characters and bidi controls are dropped from every card text and whitespace runs collapsed, so `format=text` and templates pass no terminal escape or forged line.
- JSON-LD blocks over 512 KiB, or past 1 MiB on one page, are skipped before parsing, so a hostile page can no longer cost over 100 MiB of memory per preview.
- moby/go-archive 0.3.3 and moby/sys/user 0.4.1, test-only dependencies, so govulncheck reports nothing the code calls.

## [0.1.0] - 2026-10-14 [YANKED]

The first release, retracted: its test data held third-party pictures.

### Added

- `GET /v1/preview` makes a card of a URL from oEmbed, Open Graph, Twitter Cards, JSON-LD and plain HTML, as JSON, plain text, a self-contained HTML card, or a template format loaded from `EMBISTO_TEMPLATES_DIR`.
- Site providers for YouTube, X, Reddit and TikTok, honest minimal cards for login walls, and every site on the oembed.com provider list.
- Iframely-compatible `/iframely` and `/oembed`.
- Thumbnails: signed, resized JPEG, PNG and WebP copies of a card's pictures, served at `/i/`.
- A cache in memory or shared through Redis-compatible servers, keeping cards as long as their origin allows, coalescing identical requests within and across instances, and purged with `DELETE /v1/preview`.
- A guarded fetcher refusing non-public addresses at connect time, with limits on size, time and memory.
- Prometheus metrics, an OpenAPI spec with a reference page, and a debug page showing how a card was made.
- The Go library behind the server: `embisto.New`, the `cache` layers, and the `card`, `sites`, `render` and `thumbs` packages.

[Unreleased]: https://github.com/pantafive/embisto/compare/v0.4.0...HEAD
[0.4.0]: https://github.com/pantafive/embisto/compare/v0.3.3...v0.4.0
[0.3.3]: https://github.com/pantafive/embisto/compare/v0.3.2...v0.3.3
[0.3.2]: https://github.com/pantafive/embisto/compare/v0.3.1...v0.3.2
[0.3.1]: https://github.com/pantafive/embisto/compare/v0.3.0...v0.3.1
[0.3.0]: https://github.com/pantafive/embisto/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/pantafive/embisto/releases/tag/v0.2.0
