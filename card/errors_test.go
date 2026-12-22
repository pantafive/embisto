package card_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/pantafive/embisto/card"
)

// TestCodeOf: no error once read as fetch_failed, so a test of a failure passed on a success.
func TestCodeOf(t *testing.T) {
	assert.Equal(t, []card.Code{"", card.CodeTimeout, card.CodeFetchFailed},
		[]card.Code{card.CodeOf(nil), card.CodeOf(errors.Join(errors.New("wrapped"), &card.Error{Code: card.CodeTimeout})), card.CodeOf(errors.New("plain"))})
}

// TestCodeOfAContextError: a caller's own cancellation and deadline once read as fetch_failed, a failure of the page.
func TestCodeOfAContextError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want card.Code
	}{
		{"canceled", context.Canceled, card.CodeCanceled},
		{"canceled, wrapped", fmt.Errorf("previewing: %w", context.Canceled), card.CodeCanceled},
		{"canceled, inside a coded error", &card.Error{Code: card.CodeInternal, Err: context.Canceled}, card.CodeInternal},
		{"deadline", context.DeadlineExceeded, card.CodeTimeout},
		{"deadline, wrapped", fmt.Errorf("previewing: %w", context.DeadlineExceeded), card.CodeTimeout},
		{"deadline, inside a coded error", &card.Error{Code: card.CodeBlockedURL, Err: context.DeadlineExceeded}, card.CodeBlockedURL},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, card.CodeOf(tt.err))
		})
	}
}
