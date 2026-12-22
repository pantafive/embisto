package settings_test

import (
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pantafive/embisto/internal/settings"
	"github.com/pantafive/embisto/thumbnails"
)

func environ(pairs ...string) func() []string {
	return func() []string { return pairs }
}

func TestLoadReadsTheEnvironment(t *testing.T) {
	loaded, err := settings.Load(environ(
		"EMBISTO_ADDR=:9000", "EMBISTO_METRICS_ADDR=:9100", "EMBISTO_PUBLIC_URL=https://api.example.com/", "EMBISTO_DEFAULT_ACCEPT_LANGUAGE=de-DE,de;q=0.9", "EMBISTO_IMAGE_KEY=0123456789abcdef0123456789abcdef", "EMBISTO_YOUTUBE_NOCOOKIE=true", "EMBISTO_DEBUG=true", "EMBISTO_IMAGE_PRESETS=tiny=64x64-fill,wide=960x0-fit",
		"EMBISTO_CACHE_URL=redis://cache:6379/0", "EMBISTO_CACHE_MEMORY=256 MiB", "EMBISTO_CACHE_MIN_TTL=1m", "EMBISTO_CACHE_MAX_TTL=2h", "EMBISTO_LOG_LEVEL=debug", "EMBISTO_MAX_CONCURRENT_PREVIEWS=8",
	))

	require.NoError(t, err)
	assert.Equal(t, settings.Settings{
		Addr: ":9000", MetricsAddr: ":9100", PublicURL: "https://api.example.com", DefaultAcceptLanguage: "de-DE,de;q=0.9",
		ImageKey: "0123456789abcdef0123456789abcdef", YouTubeNoCookie: true, Debug: true,
		ImagePresets: []thumbnails.Preset{
			{Name: "tiny", Box: thumbnails.Box{Width: 64, Height: 64, Mode: thumbnails.Fill}},
			{Name: "wide", Box: thumbnails.Box{Width: 960, Mode: thumbnails.Fit}},
		},
		CacheURL: "redis://cache:6379/0", CacheMemory: 256 << 20, CacheTTL: time.Hour, CacheMaxTTL: 2 * time.Hour, MaxConcurrentPreviews: 8, LogLevel: slog.LevelDebug,
	}, loaded)
}

func TestLoadDefaultsAnEmptyEnvironment(t *testing.T) {
	loaded, err := settings.Load(environ())

	require.NoError(t, err)
	assert.Equal(t, settings.Settings{
		Addr: ":8080", MetricsAddr: ":9090", DefaultAcceptLanguage: "en", ImagePresets: thumbnails.DefaultPresets, CacheMemory: 128 << 20, CacheTTL: time.Hour, CacheMaxTTL: 24 * time.Hour, MaxConcurrentPreviews: 32,
	}, loaded)
}

func TestLoadWorksOutHowLongPreviewsAreKept(t *testing.T) {
	tests := []struct {
		name        string
		environ     []string
		ttl, maxTTL time.Duration
	}{
		{"a minimum over an hour", []string{"EMBISTO_CACHE_MIN_TTL=2h"}, 2 * time.Hour, 24 * time.Hour},
		{"no cap", []string{"EMBISTO_CACHE_MIN_TTL=0", "EMBISTO_CACHE_MAX_TTL=0"}, time.Hour, -1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			loaded, err := settings.Load(environ(tt.environ...))

			require.NoError(t, err)
			assert.Equal(t, []time.Duration{tt.ttl, tt.maxTTL}, []time.Duration{loaded.CacheTTL, loaded.CacheMaxTTL})
		})
	}
}

func TestLoadRefusesWhatItCannotHonour(t *testing.T) {
	tests := []string{
		"EMBISTO_CACHE_URL=memcached://cache:11211", "EMBISTO_CACHE_MEMORY=-1", "EMBISTO_CACHE_MEMORY=lots", "EMBISTO_LOG_LEVEL=loud", "EMBISTO_DEFAULT_ACCEPT_LANGUAGE=not a language!", "EMBISTO_IMAGE_KEY=short", "EMBISTO_IMAGE_PRESETS=huge", "EMBISTO_YOUTUBE_NOCOOKIE=maybe", "EMBISTO_CACHE_MIN_TTL=soon", "EMBISTO_CACHE_MIN_TTL=48h",
		"EMBISTO_PUBLIC_URL=embisto.example.com", "EMBISTO_PUBLIC_URL=ftp://embisto.example.com", "EMBISTO_PUBLIC_URL=https://", "EMBISTO_PUBLIC_URL=https://embisto.example.com/?a=1",
		"EMBISTO_MAX_CONCURRENT_PREVIEWS=0", "EMBISTO_MAX_CONCURRENT_PREVIEWS=many",
	}
	for _, variable := range tests {
		t.Run(variable, func(t *testing.T) {
			_, err := settings.Load(environ(variable))

			require.ErrorIs(t, err, settings.ErrInvalid)
		})
	}
}
