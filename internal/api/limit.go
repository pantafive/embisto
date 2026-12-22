package api

import (
	"context"
	"errors"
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
// bound the memory they take. The rest wait for one, first come, first served: a slot that frees goes to the send
// blocked on the channel the longest.
type limited struct {
	next    card.Extractor
	slots   chan struct{}
	waiting chan struct{}
}

// Limited makes at most n previews at once. It goes inside the cache, so a preview served from it takes no slot, and
// identical requests coalesced by it take one.
func Limited(next card.Extractor, n int) card.Extractor {
	return &limited{next: next, slots: make(chan struct{}, n), waiting: make(chan struct{}, n*waitingPerSlot)}
}

func (l *limited) Extract(ctx context.Context, req card.Request) (card.Result, error) {
	if err := l.take(ctx); err != nil {
		return card.Result{}, err
	}
	defer func() { <-l.slots }()
	return l.next.Extract(ctx, req) //nolint:wrapcheck // the layer inside's own failure
}

func (l *limited) Purge(ctx context.Context, req card.Request) (int, error) {
	return l.next.Purge(ctx, req) //nolint:wrapcheck // the layer inside's own failure
}

// take takes a slot, waiting for one up to PreviewWait.
func (l *limited) take(ctx context.Context) error {
	select {
	case l.slots <- struct{}{}:
		return nil
	default:
	}
	select {
	case l.waiting <- struct{}{}:
		defer func() { <-l.waiting }()
	default:
		return errBusy
	}
	timed, cancel := context.WithTimeout(ctx, PreviewWait)
	defer cancel()
	select {
	case l.slots <- struct{}{}:
		return nil
	case <-timed.Done():
		if ctx.Err() != nil {
			return ctx.Err() //nolint:wrapcheck // the caller's own cancellation
		}
		return errBusy
	}
}
