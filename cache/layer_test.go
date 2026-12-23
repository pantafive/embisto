package cache_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pantafive/embisto"
	"github.com/pantafive/embisto/cache"
	"github.com/pantafive/embisto/card"
)

// counted answers every request after release closes, counting the requests that reached it. Its origin says the
// card may be kept ten minutes.
type counted struct {
	calls   atomic.Int32
	purges  atomic.Int32
	release chan struct{}
	err     error
}

func (c *counted) Extract(_ context.Context, req card.Request) (card.Result, error) {
	c.calls.Add(1)
	<-c.release
	if c.err != nil {
		return card.Result{}, c.err
	}
	return card.Result{Preview: card.Preview{URL: req.URL, Type: card.TypeLink, Title: "cached"}, Freshness: card.Freshness{MaxAge: 10 * time.Minute, Known: true}}, nil
}

func (c *counted) Purge(context.Context, card.Request) (int, error) {
	c.purges.Add(1)
	return 0, nil
}

func released(err error) *counted {
	c := &counted{release: make(chan struct{}), err: err}
	close(c.release)
	return c
}

var now = time.Date(2026, 10, 13, 12, 0, 0, 0, time.UTC)

// options are the defaults, at a time that stands still.
var options = cache.Options{Now: func() time.Time { return now }}

func memory() *cache.Memory {
	return cache.NewMemory(1 << 20)
}

// recorder hears what a layer does.
type recorder struct {
	mu     sync.Mutex
	events []string
}

func (r *recorder) LookedUp(result string)  { r.add("looked up " + result) }
func (r *recorder) Coalesced(scope string)  { r.add("coalesced " + scope) }
func (r *recorder) Locked(outcome string)   { r.add("locked " + outcome) }
func (r *recorder) TTLChosen(source string) { r.add("ttl " + source) }

func (r *recorder) add(event string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, event)
}

func TestLayerServesARepeatedRequestFromTheStore(t *testing.T) {
	next := released(nil)
	previews := cache.New(next, memory(), options)
	req := card.Request{URL: "https://example.com"}
	_, err := previews.Extract(context.Background(), req)
	require.NoError(t, err)

	result, err := previews.Extract(context.Background(), req)

	require.NoError(t, err)
	assert.Equal(t, []any{card.Preview{URL: req.URL, Type: card.TypeLink, Title: "cached"}, now.Add(10 * time.Minute), int32(1)},
		[]any{result.Preview, result.Expires, next.calls.Load()})
}

func TestLayerServesARepeatedFailureWithItsExpiry(t *testing.T) {
	next := released(&card.Error{Code: card.CodeTimeout, Err: errors.New("slow")})
	previews := cache.New(next, memory(), options)
	req := card.Request{URL: "https://example.com"}
	_, err := previews.Extract(context.Background(), req)
	require.Error(t, err)

	result, err := previews.Extract(context.Background(), req)

	assert.Equal(t, []any{card.CodeTimeout, "the page did not answer in time", now.Add(time.Minute), int32(1)},
		[]any{card.CodeOf(err), err.Error(), result.Expires, next.calls.Load()})
}

// A page that answered 410 stays a 410 from the store too; its code alone would make it a 404.
func TestLayerKeepsWhatThePageAnswered(t *testing.T) {
	previews := cache.New(released(&card.Error{Code: card.CodeNotFound, PageStatus: http.StatusGone}), memory(), options)
	req := card.Request{URL: "https://example.com"}
	var made, kept *card.Error

	_, err := previews.Extract(context.Background(), req)
	require.ErrorAs(t, err, &made)
	_, err = previews.Extract(context.Background(), req)
	require.ErrorAs(t, err, &kept)

	assert.Equal(t, []int{http.StatusGone, http.StatusGone}, []int{made.HTTPStatus(), kept.HTTPStatus()})
}

// The caller whose request failed once got the failure without its cause, so a log said fetch_failed and not why. The
// store still keeps no cause: it can name addresses.
func TestLayerTellsTheCauseOfAFailureOnlyToTheCallerThatMetIt(t *testing.T) {
	cause := errors.New("connection refused")
	previews := cache.New(released(&card.Error{Code: card.CodeFetchFailed, Err: cause}), memory(), options)
	req := card.Request{URL: "https://example.com"}

	made, met := previews.Extract(context.Background(), req)
	_, again := previews.Extract(context.Background(), req)

	require.ErrorIs(t, met, cause)
	require.NotErrorIs(t, again, cause)
	assert.Equal(t, []any{now.Add(time.Minute), card.CodeFetchFailed}, []any{made.Expires, card.CodeOf(again)})
}

// illustrated is an extractor whose previews have pictures, made once release closes.
type illustrated struct {
	counted
}

func (i *illustrated) Extract(ctx context.Context, req card.Request) (card.Result, error) {
	result, err := i.counted.Extract(ctx, req)
	result.Preview.Images = []card.Image{{URL: "original"}}
	return result, err
}

// Callers waiting on one request once got the same lists, so one that changed its pictures changed everyone's.
func TestLayerGivesEveryCallerOfASharedRequestAPreviewOfItsOwn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		next := &illustrated{counted{release: make(chan struct{})}}
		previews := cache.New(next, memory(), options)
		results := make([]card.Result, 2)
		errs := make([]error, 2)
		var callers sync.WaitGroup
		for i := range results {
			callers.Go(func() {
				results[i], errs[i] = previews.Extract(context.Background(), card.Request{URL: "https://example.com"})
			})
		}
		synctest.Wait() // both wait on the one request
		close(next.release)
		callers.Wait()
		require.Equal(t, []error{nil, nil}, errs)

		results[0].Preview.Images[0].URL = "changed"

		assert.Equal(t, []any{"original", int32(1)}, []any{results[1].Preview.Images[0].URL, next.calls.Load()})
	})
}

// Callers waiting on one request that failed once got the same error, so one that wrote to its detail changed what the
// others read.
func TestLayerGivesEveryCallerOfASharedFailureAnErrorOfItsOwn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cause := errors.New("connection refused")
		next := &counted{release: make(chan struct{}), err: &card.Error{Code: card.CodeFetchFailed, Err: cause}}
		previews := cache.New(next, memory(), options)
		errs := make([]error, 2)
		var callers sync.WaitGroup
		for i := range errs {
			callers.Go(func() {
				_, errs[i] = previews.Extract(context.Background(), card.Request{URL: "https://example.com"})
			})
		}
		synctest.Wait() // both wait on the one request
		close(next.release)
		callers.Wait()
		require.ErrorIs(t, errs[0], cause)
		require.ErrorIs(t, errs[1], cause)
		changed, isCoded := errors.AsType[*card.Error](errs[0])
		require.True(t, isCoded)

		changed.Detail = "changed"

		assert.Equal(t, []any{card.CodeFetchFailed.Text(), int32(1)}, []any{errs[1].Error(), next.calls.Load()})
	})
}

// holding is a store that has the same entry under every key.
type holding struct {
	*cache.Memory

	entry string
}

func (h holding) Get(context.Context, string) ([]byte, bool, error) {
	return []byte(h.entry), true, nil
}

// TestLayerReadsAFailureKeptByAnOlderVersion: instances of 0.3 and of this version may share a store.
func TestLayerReadsAFailureKeptByAnOlderVersion(t *testing.T) {
	store := holding{memory(), `{"freshness":{"max_age":0,"known":false},"made":"2026-10-13T12:00:00Z","code":"not_found","status":410,"expires_at":"2026-10-13T12:01:00Z"}`}

	_, err := cache.New(released(nil), store, options).Extract(t.Context(), card.Request{URL: "https://example.com"})

	var failed *card.Error
	require.ErrorAs(t, err, &failed)
	assert.Equal(t, []any{card.CodeNotFound, http.StatusGone, http.StatusGone}, []any{failed.Code, failed.PageStatus, failed.HTTPStatus()})
}

// shared is a store two instances use, with one lock between them.
type shared struct {
	*cache.Memory

	lock sync.Mutex
}

func (s *shared) Lock(context.Context, string, time.Duration) (func(context.Context) error, bool, error) {
	if !s.lock.TryLock() {
		return nil, false, nil
	}
	return func(context.Context) error {
		s.lock.Unlock()
		return nil
	}, true, nil
}

func TestInstancesMakeOnePreviewBetweenThemWhenTheirStoreLocks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		next, store := &counted{release: make(chan struct{})}, &shared{Memory: memory()}
		titles := make([]string, 2)
		errs := make([]error, 2)
		var instances sync.WaitGroup
		for i := range titles {
			previews := cache.New(next, store, cache.Options{})
			instances.Go(func() {
				var result card.Result
				result, errs[i] = previews.Extract(context.Background(), card.Request{URL: "https://example.com"})
				titles[i] = result.Preview.Title
			})
		}
		synctest.Wait() // both missed: one makes the preview, the other waits for it
		close(next.release)
		instances.Wait()

		require.Equal(t, []error{nil, nil}, errs)
		assert.Equal(t, []any{[]string{"cached", "cached"}, int32(1)}, []any{titles, next.calls.Load()})
	})
}

func TestLayerKeepsAPreviewAsLongAsItsOriginAllows(t *testing.T) {
	tests := []struct {
		name      string
		freshness card.Freshness
		want      time.Duration
	}{
		{"what the origin says", card.Freshness{MaxAge: 10 * time.Minute, Known: true}, 10 * time.Minute},
		{"what the origin says, however short", card.Freshness{Known: true, MaxAge: time.Second}, time.Second},
		{"no longer than the maximum", card.Freshness{MaxAge: 1000 * time.Hour, Known: true}, 24 * time.Hour},
		{"the default when it says nothing", card.Freshness{}, time.Hour},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			previews := cache.New(said(tt.freshness), memory(), options)

			result, err := previews.Extract(context.Background(), card.Request{URL: "https://example.com/post"})

			require.NoError(t, err)
			assert.Equal(t, now.Add(tt.want), result.Expires)
		})
	}
}

// said is an extractor whose origin said the freshness.
type said card.Freshness

func (s said) Extract(_ context.Context, req card.Request) (card.Result, error) {
	return card.Result{Preview: card.Preview{URL: req.URL, Title: "said"}, Freshness: card.Freshness(s)}, nil
}

func (said) Purge(context.Context, card.Request) (int, error) {
	return 0, nil
}

func TestLayerTreatsAnEntryPastItsExpiryAsStale(t *testing.T) {
	clock := now
	opts := options
	opts.Now = func() time.Time { return clock }
	observer := &recorder{}
	opts.Observer = observer
	previews := cache.New(released(nil), cache.NewMemory(1<<20), opts)
	req := card.Request{URL: "https://example.com/post"}
	_, err := previews.Extract(context.Background(), req)
	require.NoError(t, err)
	clock = clock.Add(10*time.Minute + time.Second)
	observer.events = nil

	_, err = previews.Extract(context.Background(), req)

	require.NoError(t, err)
	assert.Equal(t, []string{"looked up stale", "ttl origin"}, observer.events)
}

func TestPurgeDropsEveryVariantOfAURLOrJustOne(t *testing.T) {
	next := released(nil)
	previews := cache.New(next, memory(), options)
	german := card.Request{URL: "https://example.com/post", Options: card.Options{Language: "de"}}
	for _, req := range []card.Request{{URL: "https://example.com/post"}, german, {URL: "example.com/post", Options: card.Options{Language: "fr"}}} {
		_, err := previews.Extract(context.Background(), req)
		require.NoError(t, err)
	}

	one, err := previews.Purge(context.Background(), card.Request{URL: "https://example.com/post", Options: card.Options{Language: "DE"}})
	require.NoError(t, err)
	rest, err := previews.Purge(context.Background(), card.Request{URL: "https://example.com/post#top"})
	require.NoError(t, err)
	none, err := previews.Purge(context.Background(), card.Request{URL: "https://example.com/post"})

	require.NoError(t, err)
	assert.Equal(t, []int{1, 2, 0, 3}, []int{one, rest, none, int(next.purges.Load())})
}

func TestTheCoreAndTheLayerRefuseAMalformedRequestAlike(t *testing.T) {
	extractors := map[string]card.Extractor{
		"core":  embisto.New(embisto.Defaults()),
		"layer": cache.New(released(nil), memory(), options),
	}
	for name, extractor := range extractors {
		for _, malformed := range []card.Options{{MaxWidth: -1}, {MaxHeight: -1}, {Language: "not a language"}} {
			t.Run(fmt.Sprintf("%s %+v", name, malformed), func(t *testing.T) {
				// An address the core refuses to fetch, so that nothing leaves the machine.
				req := card.Request{URL: "http://127.0.0.1/", Options: malformed}

				_, extracted := extractor.Extract(t.Context(), req)
				_, purged := extractor.Purge(t.Context(), req)

				assert.Equal(t, []card.Code{card.CodeInvalidRequest, card.CodeInvalidRequest},
					[]card.Code{card.CodeOf(extracted), card.CodeOf(purged)})
			})
		}
	}
}

// panicky is an extractor with a bug, as a layer of a library user's own may have.
type panicky struct{}

func (panicky) Extract(context.Context, card.Request) (card.Result, error) {
	panic("a layer's bug")
}

func (panicky) Purge(context.Context, card.Request) (int, error) {
	return 0, nil
}

func TestLayerTurnsAPanicIntoThatPreviewsFailure(t *testing.T) {
	previews := cache.New(panicky{}, memory(), options)
	req := card.Request{URL: "https://example.com"}

	_, first := previews.Extract(context.Background(), req)
	_, again := previews.Extract(context.Background(), req)

	assert.Equal(t, []card.Code{card.CodeInternal, card.CodeInternal}, []card.Code{card.CodeOf(first), card.CodeOf(again)})
}

func TestStackedLayersKeepAPreviewNoLongerThanItsOriginAllows(t *testing.T) {
	clock := now
	opts := options
	opts.Now = func() time.Time { return clock }
	next := released(nil)
	inner := cache.New(next, cache.NewMemory(1<<20), opts)
	outer := cache.New(inner, cache.NewMemory(1<<20), opts)
	req := card.Request{URL: "https://example.com/post"}

	made, err := outer.Extract(context.Background(), req)
	require.NoError(t, err)
	clock = clock.Add(4 * time.Minute)
	// A second outer layer, empty, meets the inner one's entry four minutes old.
	later, err := cache.New(inner, cache.NewMemory(1<<20), opts).Extract(context.Background(), req)
	require.NoError(t, err)
	purged, err := outer.Purge(context.Background(), req)

	require.NoError(t, err)
	assert.Equal(t, []any{now.Add(10 * time.Minute), 6 * time.Minute, now.Add(10 * time.Minute), 2, int32(1)},
		[]any{made.Expires, later.Freshness.MaxAge, later.Expires, purged, next.calls.Load()})
}

// homeSite serves a post and a home page, counting the times its home page is read.
func homeSite(t *testing.T, homes *atomic.Int32) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/" {
			homes.Add(1)
			_, _ = io.WriteString(w, `<meta name="description" content="Everything about everything.">`)
			return
		}
		_, _ = io.WriteString(w, `<title>A post</title><meta name="description" content="Everything about everything.">`)
	}))
	t.Cleanup(server.Close)
	return server
}

func TestPurgeReachesWhatTheCoreRemembersOfTheSite(t *testing.T) {
	var homes atomic.Int32
	site := homeSite(t, &homes)
	core := embisto.Defaults()
	core.AllowedNetworks = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}
	previews := cache.New(embisto.New(core), memory(), options)
	req := card.Request{URL: site.URL + "/post"}
	_, err := previews.Extract(context.Background(), req)
	require.NoError(t, err)

	purged, err := previews.Purge(context.Background(), req)
	require.NoError(t, err)
	_, err = previews.Extract(context.Background(), req)

	require.NoError(t, err)
	assert.Equal(t, []any{2, int32(2)}, []any{purged, homes.Load()})
}

func TestLayerKeepsByTheOptionsGiven(t *testing.T) {
	tests := []struct {
		name string
		opts cache.Options
		next card.Extractor
		want time.Time
	}{
		{"a maximum below the default", cache.Options{MaxTTL: 30 * time.Minute}, said(card.Freshness{}), now.Add(30 * time.Minute)},
		{"no maximum", cache.Options{MaxTTL: -1}, said(card.Freshness{MaxAge: 1000 * time.Hour, Known: true}), now.Add(1000 * time.Hour)},
		{"no preview whose origin says nothing", cache.Options{TTL: -1}, said(card.Freshness{}), time.Time{}},
		{"a failure over the maximum", cache.Options{MaxTTL: 10 * time.Second}, released(&card.Error{Code: card.CodeTimeout}), now.Add(10 * time.Second)},
		{"a failure without a maximum", cache.Options{MaxTTL: -1}, released(&card.Error{Code: card.CodeTimeout}), now.Add(time.Minute)},
		{"no failure", cache.Options{FailureTTL: -1}, released(&card.Error{Code: card.CodeTimeout}), time.Time{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.opts.Now = options.Now
			previews := cache.New(tt.next, memory(), tt.opts)

			result, _ := previews.Extract(context.Background(), card.Request{URL: "https://example.com/post"})

			assert.Equal(t, tt.want, result.Expires)
		})
	}
}
