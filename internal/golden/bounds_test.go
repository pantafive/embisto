package golden_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"unicode"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pantafive/embisto"
	"github.com/pantafive/embisto/cache"
	"github.com/pantafive/embisto/card"
	"github.com/pantafive/embisto/render"
)

// hostile serves one page for every URL, and no picture.
type hostile struct {
	page []byte
}

func (h hostile) Fetch(ctx context.Context, target *url.URL, _ string) (card.Response, error) {
	if err := ctx.Err(); err != nil {
		return card.Response{}, err
	}
	return card.Response{URL: target, MediaType: "text/html", Body: h.page}, nil
}

func (hostile) Peek(context.Context, *url.URL, int64) (card.Response, error) {
	return card.Response{}, &card.Error{Code: card.CodeFetchFailed, Err: errors.New("no picture")}
}

// leaving serves a page, and gives up on the preview, as a client that disconnects, once its oEmbed is asked.
type leaving struct {
	cancel context.CancelFunc
}

func (l leaving) Fetch(ctx context.Context, target *url.URL, _ string) (card.Response, error) {
	if target.Path == "/oembed" {
		l.cancel()
		<-ctx.Done()
		return card.Response{}, ctx.Err()
	}
	page := `<title>A post</title><link rel="alternate" type="application/json+oembed" href="/oembed">`
	return card.Response{URL: target, MediaType: "text/html", Body: []byte(page)}, nil
}

func (leaving) Peek(ctx context.Context, _ *url.URL, _ int64) (card.Response, error) {
	return card.Response{}, ctx.Err()
}

// TestACallerThatGivesUpGetsItsCancellationNotATimeout: the caller's cancellation was answered as timeout.
func TestACallerThatGivesUpGetsItsCancellationNotATimeout(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	opts := embisto.Defaults()
	opts.Fetcher, opts.HomePages = leaving{cancel: cancel}, nil

	_, err := embisto.New(opts).Extract(ctx, card.Request{URL: "https://example.com/post"})

	require.ErrorIs(t, err, context.Canceled)
	_, isCoded := errors.AsType[*card.Error](err)
	assert.False(t, isCoded)
}

// stated is a source that gives everything a card can carry a size for, in one size.
type stated struct {
	width, height int
}

func (s stated) Read(context.Context, card.Input) (card.Facts, error) {
	return card.Facts{
		Source: "stated",
		Icons:  []card.Image{{URL: "https://example.com/icon.png", Width: s.width, Height: s.height}},
		Images: []card.Image{{URL: "https://example.com/image.png", Width: s.width, Height: s.height}},
		Videos: []card.Video{{URL: "https://example.com/video.mp4", Type: "video/mp4", Width: s.width, Height: s.height}},
		Embed:  card.Embed{HTML: "<b>embed</b>", Width: s.width, Height: s.height},
		Links:  []card.Link{{Href: "https://example.com/file.pdf", Type: "application/pdf", Media: card.Media{Width: s.width, Height: s.height, AspectRatio: 1}}},
	}, nil
}

// TestASizeNoPictureHasIsUnknown: whatever width and height a page stated went into the card.
func TestASizeNoPictureHasIsUnknown(t *testing.T) {
	tests := []struct {
		name          string
		width, height int
		isKept        bool
	}{
		{"the largest", 65536, 65536, true},
		{"too wide", 65537, 600, false},
		{"too high", 600, 65537, false},
		{"negative", 600, -1, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := embisto.Defaults()
			opts.Fetcher, opts.HomePages, opts.Sources = hostile{page: []byte(`<title>A post</title>`)}, nil, []card.Source{stated{tt.width, tt.height}}
			want, media := [2]int{}, card.Media{}
			if tt.isKept {
				want, media = [2]int{tt.width, tt.height}, card.Media{Width: tt.width, Height: tt.height, AspectRatio: 1}
			}

			result, err := embisto.New(opts).Extract(context.Background(), card.Request{URL: "https://example.com/post"})

			require.NoError(t, err)
			got := result.Preview
			assert.Equal(t, [][2]int{want, want, want, want}, [][2]int{
				{got.Icon.Width, got.Icon.Height}, {got.Image.Width, got.Image.Height}, {got.Video.Width, got.Video.Height}, {got.Embed.Width, got.Embed.Height},
			})
			file := slices.IndexFunc(got.Links, func(link card.Link) bool { return link.Type == "application/pdf" })
			require.GreaterOrEqual(t, file, 0)
			assert.Equal(t, media, got.Links[file].Media)
		})
	}
}

// TestACallerThatGivesUpIsNoPoorCard: a card its caller left was counted as an error and logged as poor, though
// nothing was wrong with its page.
func TestACallerThatGivesUpIsNoPoorCard(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var logged strings.Builder
	observer := &recorder{}
	opts := embisto.Defaults()
	opts.Fetcher, opts.HomePages, opts.Observer = leaving{cancel: cancel}, nil, observer
	opts.Log = slog.New(slog.NewTextHandler(&logged, nil))

	_, err := embisto.New(opts).Extract(ctx, card.Request{URL: "https://example.com/post"})

	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, []string{"fetched page ok", "fetched oembed canceled"}, observer.events)
	assert.NotContains(t, logged.String(), "poor card")
}

// TestAPageOverTheLimitGetsACardFromItsBeginning: no page names its charset, and the first kilobyte, which is sniffed
// for one, is ASCII alone; so a page left with half a character would show in the title as windows-1252.
func TestAPageOverTheLimitGetsACardFromItsBeginning(t *testing.T) {
	const limit = 4 << 10
	head := strings.Repeat("<!-- padding -->", 100)
	tests := []struct {
		name, mediaType, whole, cut string
		want                        card.Preview
	}{
		// An odd number of bytes comes before the two-byte characters, so the limit falls inside one.
		{"cut inside a character", "text/html", `<title>Café</title><p>`, strings.Repeat("é", limit), card.Preview{Title: "Café"}},
		{
			"cut inside a tag", "application/xhtml+xml", `<title>Café</title>`,
			`<meta name="description" content="1 > 0` + strings.Repeat(" ", limit) + `">`,
			card.Preview{Title: "Café"},
		},
		{
			"cut inside a JSON-LD block", "text/html", `<title>Café</title><script type="application/ld+json">{"@type":"Article","author":"Zoë"}</script>`,
			`<script type="application/ld+json">{"@type":"Article","headline":"Lost","description":"` + strings.Repeat("<b>é</b>", limit) + `"}</script>`,
			card.Preview{Title: "Café", Author: "Zoë"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", tt.mediaType)
				_, _ = io.WriteString(w, head+tt.whole+tt.cut)
			}))
			t.Cleanup(site.Close)
			opts := embisto.Defaults()
			opts.MaxBodySize, opts.AllowedNetworks = limit, []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}
			opts.HomePages, opts.Enrichers = nil, []card.Enricher{}

			result, err := embisto.New(opts).Extract(context.Background(), card.Request{URL: site.URL + "/post"})

			require.NoError(t, err)
			got := result.Preview
			assert.Equal(t, tt.want, card.Preview{Title: got.Title, Description: got.Description, Author: got.Author})
		})
	}
}

// stalled serves nothing until the request's context ends.
type stalled struct{}

func (stalled) Fetch(ctx context.Context, _ *url.URL, _ string) (card.Response, error) {
	<-ctx.Done()
	return card.Response{}, ctx.Err()
}

func (stalled) Peek(ctx context.Context, _ *url.URL, _ int64) (card.Response, error) {
	return card.Response{}, ctx.Err()
}

// TestACallersExpiredDeadlineIsATimeout: a library caller whose own deadline ran out read it as fetch_failed.
func TestACallersExpiredDeadlineIsATimeout(t *testing.T) {
	opts := embisto.Defaults()
	opts.Fetcher, opts.HomePages = stalled{}, nil
	core := embisto.New(opts)
	tests := []struct {
		name     string
		previews card.Extractor
	}{
		{"from the core", core},
		{"through the cache", cache.New(core, cache.NewMemory(1<<20, nil), cache.Options{TTL: time.Hour, FailureTTL: time.Minute})},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				defer cancel()

				_, err := tt.previews.Extract(ctx, card.Request{URL: "https://example.com/post"})

				require.ErrorIs(t, err, context.DeadlineExceeded)
				assert.Equal(t, card.CodeTimeout, card.CodeOf(err))
				time.Sleep(opts.Timeout) // the cache's request outlives its caller's; the bubble waits for it
			})
		})
	}
}

// TestATextCardPrintsNoControlCharacter: a page's or an oEmbed answer's escapes reached format=text, made for
// terminals, as they came: a clipboard write, a cleared screen, a line that seemed to be the card's URL.
func TestATextCardPrintsNoControlCharacter(t *testing.T) {
	tests := []struct {
		name    string
		fetcher card.Fetcher
	}{
		{"from Open Graph", hostile{page: []byte(`<meta property="og:title" content="Hi&#x1b;]52;c;cHduZWQ=&#x07;&#x1b;[2J&#x202e;txt.exe"><meta property="og:description" content="A line&#x0d;forged&#x2066;">`)}},
		{"from oEmbed", replayOf(t, "control-characters")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := embisto.Defaults()
			opts.Fetcher, opts.HomePages = tt.fetcher, nil

			result, err := embisto.New(opts).Extract(context.Background(), card.Request{URL: "https://example.com/post"})
			require.NoError(t, err)
			var text strings.Builder
			require.NoError(t, render.Text{}.Render(&text, result.Preview))

			lines := strings.Split(strings.TrimSuffix(text.String(), "\n"), "\n")
			assert.Len(t, lines, 3)
			assert.Equal(t, "https://example.com/post", lines[len(lines)-1])
			assert.Equal(t, -1, strings.IndexFunc(text.String(), func(r rune) bool {
				return r != '\n' && unicode.IsControl(r) || r == '\u202e' || r == '\u2066'
			}), text.String())
		})
	}
}
