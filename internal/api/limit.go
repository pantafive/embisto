package api

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/pantafive/embisto/card"
)

const (
	// PreviewWait is how long a preview waits for a slot before it is refused.
	PreviewWait = 2 * time.Second
	// waitingPerSlot is how many previews may wait for each slot, so that a burst cannot pile up requests.
	waitingPerSlot = 4
)

// errBusy is a preview refused because no slot was free in time, or as many as may were waiting. It carries no code, so
// no cache keeps it.
var errBusy = errors.New("too many previews are being made")

// busyDetail is what a client is told of a preview refused as busy; the catalogue's words for busy are of pictures.
const busyDetail = "too many previews are being made; try again shortly"

// limited makes at most as many previews at once as it has slots: each preview being made holds its page, so the slots
// bound the memory they take. The rest wait for one, and a slot that frees goes to the preview asked for last. Its
// client is the likeliest to be there still: under a lasting overload, a queue in order of arrival gives every slot to
// a preview that has waited its longest, and clients leave before they are answered.
type limited struct {
	next card.Extractor
	// places is how many previews may wait.
	places int

	// mu guards the fields below. A preview waits on a channel of its own, closed when it is given a slot.
	mu      sync.Mutex
	free    int
	waiting []chan struct{}
}

// Limited makes at most n previews at once. It goes inside the cache, so a preview served from it takes no slot, and
// identical requests coalesced by it take one.
func Limited(next card.Extractor, n int) card.Extractor {
	return &limited{next: next, places: n * waitingPerSlot, free: n}
}

func (l *limited) Extract(ctx context.Context, req card.Request) (card.Result, error) {
	if err := l.take(ctx); err != nil {
		return card.Result{}, err
	}
	defer l.release()
	return l.next.Extract(ctx, req) //nolint:wrapcheck // the layer inside's own failure
}

func (l *limited) Purge(ctx context.Context, req card.Request) (int, error) {
	return l.next.Purge(ctx, req) //nolint:wrapcheck // the layer inside's own failure
}

// take takes a slot, waiting for one up to PreviewWait.
func (l *limited) take(ctx context.Context) error {
	l.mu.Lock()
	if l.free > 0 {
		l.free--
		l.mu.Unlock()
		return nil
	}
	if len(l.waiting) == l.places {
		l.mu.Unlock()
		return errBusy
	}
	given := make(chan struct{})
	l.waiting = append(l.waiting, given)
	l.mu.Unlock()
	timed, cancel := context.WithTimeout(ctx, PreviewWait)
	defer cancel()
	select {
	case <-given:
		return nil
	case <-timed.Done():
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	at := slices.Index(l.waiting, given)
	if at < 0 {
		// A slot was given as the wait ended: refused now, the preview would never free it.
		return nil
	}
	l.waiting = slices.Delete(l.waiting, at, at+1)
	if ctx.Err() != nil {
		return ctx.Err() //nolint:wrapcheck // the caller's own cancellation
	}
	return errBusy
}

// release gives the slot to the preview asked for last, or frees it when none waits.
func (l *limited) release() {
	l.mu.Lock()
	defer l.mu.Unlock()
	last := len(l.waiting) - 1
	if last < 0 {
		l.free++
		return
	}
	close(l.waiting[last])
	l.waiting = l.waiting[:last]
}
