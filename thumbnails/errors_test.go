package thumbnails_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"image/color"
	"net/url"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pantafive/embisto/card"
	"github.com/pantafive/embisto/thumbnails"
)

// file is a fetcher that answers every URL with the same bytes.
type file []byte

func (f file) Fetch(context.Context, *url.URL, string) (card.Response, error) {
	return card.Response{Body: f}, nil
}

func (f file) Peek(context.Context, *url.URL, int64) (card.Response, error) {
	return card.Response{Body: f}, nil
}

// roomy are limits a small picture passes.
var roomy = thumbnails.Limits{MaxBytes: 1 << 20, MaxPixels: 100, MaxMemory: 1 << 20, Concurrency: 1, Wait: time.Second}

func process(resizer *thumbnails.Resizer) error {
	_, err := resizer.Process(context.Background(), &url.URL{Scheme: "https", Host: "example.com"}, thumbnails.Box{Width: 2, Mode: thumbnails.Fit}, thumbnails.Classic)
	return err
}

func verify(t *testing.T, path string) error {
	t.Helper()
	signature, size, source := segments(t, path)
	_, err := signer(t).Verify(signature, size, source)
	return err
}

func limited(change func(*thumbnails.Limits)) thumbnails.Limits {
	limits := roomy
	change(&limits)
	return limits
}

// refusals are the ways a request for a thumbnail is refused.
var refusals = []struct {
	name   string
	refuse func(t *testing.T) error
	is     error
	code   card.Code
	detail string
}{
	{"another signature", func(t *testing.T) error {
		t.Helper()
		return verify(t, "/i/v2-AAAA/card/AAAA")
	}, thumbnails.ErrSignature, card.CodeInvalidSignature, ""},
	{"an unknown size", func(t *testing.T) error {
		t.Helper()
		return verify(t, signer(t).Path("huge", "https://example.com/a.jpg"))
	}, thumbnails.ErrSize, card.CodeInvalidSize, `"huge"`},
	{"a side not allowed", func(t *testing.T) error {
		t.Helper()
		return verify(t, signer(t).Path("321x0-fit", "https://example.com/a.jpg"))
	}, thumbnails.ErrSize, card.CodeInvalidSize, `"321x0-fit"`},
	{"a source that is not base64url", func(t *testing.T) error {
		t.Helper()
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte("card/!"))
		return verify(t, "/i/v2-"+base64.RawURLEncoding.EncodeToString(mac.Sum(nil))+"/card/!")
	}, thumbnails.ErrSource, card.CodeInvalidURL, "illegal base64 data"},
	{"a source that is not http", func(t *testing.T) error {
		t.Helper()
		return verify(t, signer(t).Path("card", "ftp://example.com/a.jpg"))
	}, thumbnails.ErrSource, card.CodeInvalidURL, ""},
	{"no free slot", func(*testing.T) error {
		return process(thumbnails.NewResizer(file(nil), limited(func(l *thumbnails.Limits) { l.Concurrency = 0 })))
	}, thumbnails.ErrBusy, card.CodeBusy, ""},
	{"no free memory", func(t *testing.T) error {
		t.Helper()
		resizer := thumbnails.NewResizer(file(pngOf(t, 4, 4, color.White)), roomy)
		resizer.FillMemory()
		return process(resizer)
	}, thumbnails.ErrBusy, card.CodeBusy, ""},
	{"a file over the limit", func(*testing.T) error {
		return process(thumbnails.NewResizer(file(make([]byte, 11)), limited(func(l *thumbnails.Limits) { l.MaxBytes = 10 })))
	}, thumbnails.ErrTooLarge, card.CodeImageTooLarge, "over 10 bytes"},
	{"more pixels than the limit", func(t *testing.T) error {
		t.Helper()
		return process(thumbnails.NewResizer(file(pngOf(t, 20, 20, color.White)), roomy))
	}, thumbnails.ErrTooManyPixels, card.CodeTooManyPixels, "20x20"},
	{"more memory than all pictures share", func(t *testing.T) error {
		t.Helper()
		return process(thumbnails.NewResizer(file(pngOf(t, 4, 4, color.White)), limited(func(l *thumbnails.Limits) { l.MaxMemory = 1 })))
	}, thumbnails.ErrTooManyPixels, card.CodeTooManyPixels, "over the 1 all pictures share"},
	{"no picture", func(*testing.T) error {
		return process(thumbnails.NewResizer(file("<svg/>"), roomy))
	}, thumbnails.ErrUnsupported, card.CodeUnsupportedImage, ""},
	{"a picture cut short", func(t *testing.T) error {
		t.Helper()
		return process(thumbnails.NewResizer(file(pngOf(t, 4, 4, color.White)[:40]), roomy))
	}, thumbnails.ErrUnsupported, card.CodeUnsupportedImage, "unexpected EOF"},
}

func TestEveryRefusalCarriesItsCode(t *testing.T) {
	for _, tt := range refusals {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				err := tt.refuse(t)

				require.ErrorIs(t, err, tt.is)
				refused, ok := errors.AsType[*card.Error](err)
				require.True(t, ok, "no *card.Error in %v", err)
				assert.Equal(t, []any{tt.code, tt.code.Text()}, []any{refused.Code, refused.Error()})
				require.ErrorContains(t, refused.Err, tt.is.Error())
				assert.ErrorContains(t, refused.Err, tt.detail)
			})
		})
	}
}

// TestEveryRefusalIsItsCallersOwn: words a caller writes to its refusal must not reach another caller's.
func TestEveryRefusalIsItsCallersOwn(t *testing.T) {
	for _, tt := range refusals {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				first, ok := errors.AsType[*card.Error](tt.refuse(t))
				require.True(t, ok)
				second, ok := errors.AsType[*card.Error](tt.refuse(t))
				require.True(t, ok)

				first.Detail = "written by the first caller"

				assert.Empty(t, second.Detail)
			})
		})
	}
}
