package target_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pantafive/embisto/card"
	"github.com/pantafive/embisto/internal/target"
)

func TestParseTakesAURLWithoutASchemeAsHTTPS(t *testing.T) {
	tests := []struct {
		raw, want string
		code      card.Code
	}{
		{"example.com/post", "https://example.com/post", ""},
		{"example.com/share?u=https://other.test/a", "https://example.com/share?u=https://other.test/a", ""},
		{"example.com:8443/post", "https://example.com:8443/post", ""},
		{"HTTP://Example.com/Post#top", "http://example.com/Post", ""},
		{"gopher://example.com/", "", card.CodeInvalidURL},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			parsed, err := target.Parse(tt.raw)

			got := ""
			if parsed != nil {
				got = parsed.String()
			}
			assert.Equal(t, []any{tt.want, tt.code}, []any{got, card.CodeOf(err)})
		})
	}
}

func TestReadTakesAWholeRequest(t *testing.T) {
	tests := []struct {
		name     string
		options  card.Options
		language string
		refusal  string
	}{
		{"no options", card.Options{}, "", ""},
		{"sizes", card.Options{MaxWidth: 640, MaxHeight: 480}, "", ""},
		{"a negative width", card.Options{MaxWidth: -1}, "", "max_width is negative"},
		{"a negative height", card.Options{MaxHeight: -1}, "", "max_height is negative"},
		{"a language written differently", card.Options{Language: "PT_br"}, "pt-BR", ""},
		{"an unknown language", card.Options{Language: "zz"}, "", ""},
		{"an unknown language and region", card.Options{Language: "xx-YY"}, "", ""},
		{"a malformed language", card.Options{Language: "not a language"}, "", "language is not a well-formed BCP 47 tag"},
		{"a whole Accept-Language header", card.Options{Language: "de-DE,de;q=0.9"}, "", "language is not a well-formed BCP 47 tag"},
		{"a locale with its encoding", card.Options{Language: "en_US.UTF-8"}, "", "language is not a well-formed BCP 47 tag"},
		{"a malformed language after an unknown one", card.Options{Language: "zz-!"}, "", "language is not a well-formed BCP 47 tag"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parsed, language, err := target.Read(card.Request{URL: "Example.com/post", Options: tt.options})

			if tt.refusal != "" {
				require.Error(t, err)
				assert.Equal(t, []any{card.CodeInvalidRequest, tt.refusal}, []any{card.CodeOf(err), err.Error()})
				return
			}
			require.NoError(t, err)
			assert.Equal(t, []string{"https://example.com/post", tt.language}, []string{parsed.String(), language})
		})
	}
}
