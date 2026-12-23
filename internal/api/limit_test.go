package api_test

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pantafive/embisto/card"
	"github.com/pantafive/embisto/internal/api"
)

// extractorFunc is a core of one function.
type extractorFunc func(context.Context, card.Request) (card.Result, error)

func (f extractorFunc) Extract(ctx context.Context, req card.Request) (card.Result, error) {
	return f(ctx, req)
}

func (extractorFunc) Purge(context.Context, card.Request) (int, error) {
	return 0, nil
}

// taking makes each preview in the time given.
func taking(took time.Duration) card.Extractor {
	return extractorFunc(func(context.Context, card.Request) (card.Result, error) {
		time.Sleep(took)
		return card.Result{}, nil
	})
}

// answer is how a preview ended, and how long after it was asked for.
type answer struct {
	err   error
	after time.Duration
}

// asking asks for a preview in the background; the bubble's goroutines have settled when it returns, so previews are
// asked for in the order of the calls.
func asking(ctx context.Context, previews card.Extractor) <-chan answer {
	answered := make(chan answer, 1)
	go func() {
		started := time.Now()
		_, err := previews.Extract(ctx, card.Request{})
		answered <- answer{err, time.Since(started)}
	}()
	synctest.Wait()
	return answered
}

// TestAFreedSlotGoesToThePreviewAskedForLast: under a lasting overload, a queue in order of arrival serves mostly
// clients that have left.
func TestAFreedSlotGoesToThePreviewAskedForLast(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const took = 900 * time.Millisecond
		previews := api.Limited(taking(took), 1)

		first, second, third := asking(t.Context(), previews), asking(t.Context(), previews), asking(t.Context(), previews)

		assert.Equal(t, []answer{{nil, took}, {nil, 3 * took}, {nil, 2 * took}}, []answer{<-first, <-second, <-third})
	})
}

func TestASlotGivenToAWaitingPreviewIsNotAlsoFree(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const took = 900 * time.Millisecond
		previews := api.Limited(taking(took), 1)
		first, second := asking(t.Context(), previews), asking(t.Context(), previews)
		<-first

		third := asking(t.Context(), previews)

		assert.Equal(t, []answer{{nil, 2 * took}, {nil, 2 * took}}, []answer{<-second, <-third})
	})
}

func TestAPreviewIsBusyWhenNoSlotFreesInTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		previews := api.Limited(taking(time.Minute), 1)
		first := asking(t.Context(), previews)

		second := <-asking(t.Context(), previews)

		require.EqualError(t, second.err, "too many previews are being made")
		assert.Equal(t, 2*time.Second, second.after)
		<-first
	})
}

func TestAPreviewBeyondTheQueueIsBusyAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const slots = 2
		previews := api.Limited(taking(time.Minute), slots)
		var earlier [slots + 4*slots]<-chan answer
		for i := range earlier {
			earlier[i] = asking(t.Context(), previews)
		}

		beyond := <-asking(t.Context(), previews)
		for _, each := range earlier {
			assert.NotZero(t, (<-each).after)
		}
		later := <-asking(t.Context(), previews)

		require.EqualError(t, beyond.err, "too many previews are being made")
		assert.Zero(t, beyond.after)
		assert.Equal(t, answer{nil, time.Minute}, later)
	})
}

func TestAPreviewRefusedLeavesItsPlaceInTheQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		previews := api.Limited(taking(time.Minute), 1)
		first := asking(t.Context(), previews)

		for range 2 {
			var queue [4]<-chan answer
			for i := range queue {
				queue[i] = asking(t.Context(), previews)
			}
			for _, each := range queue {
				assert.Equal(t, api.PreviewWait, (<-each).after)
			}
		}
		<-first
	})
}

// TestASlotGivenAsAWaitEndsIsNotLost: the preview being made ends the other's wait just before it frees its slot.
// Whether the slot is given before the wait has ended is up to chance, so it is tried many times.
func TestASlotGivenAsAWaitEndsIsNotLost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var leave context.CancelFunc
		previews := api.Limited(extractorFunc(func(context.Context, card.Request) (card.Result, error) {
			time.Sleep(time.Second)
			leave()
			return card.Result{}, nil
		}), 1)
		for range 100 {
			ctx, cancel := context.WithCancel(t.Context())
			leave = cancel
			first, second := asking(t.Context(), previews), asking(ctx, previews)
			<-first
			<-second

			later := <-asking(t.Context(), previews)

			require.Equal(t, answer{nil, time.Second}, later)
		}
	})
}

func TestACallerThatGivesUpEndsItsWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		previews := api.Limited(taking(time.Minute), 1)
		first := asking(t.Context(), previews)
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(time.Second, cancel)

		second := <-asking(ctx, previews)

		require.ErrorIs(t, second.err, context.Canceled)
		assert.Equal(t, time.Second, second.after)
		<-first
	})
}
