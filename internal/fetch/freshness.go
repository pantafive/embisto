package fetch

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/pantafive/embisto/card"
)

// uncacheable are the directives under which a shared cache keeps nothing.
var uncacheable = []string{"no-store", "no-cache", "private"}

// freshnessOf is how long an origin lets a response be kept, as a shared cache reads it from the headers: s-maxage
// before max-age, since embisto is a shared cache; otherwise Expires against the response's own Date, never the local
// clock, so a skewed clock changes nothing; Age taken off either. An Expires that is not a date means already expired.
func freshnessOf(header http.Header) card.Freshness {
	directives := directivesOf(header.Values("Cache-Control"))
	for _, name := range uncacheable {
		if _, ok := directives[name]; ok {
			return card.Freshness{Known: true}
		}
	}
	maxAge, ok := seconds(directives, "s-maxage")
	if !ok {
		maxAge, ok = seconds(directives, "max-age")
	}
	if !ok {
		maxAge, ok = expires(header)
	}
	if !ok {
		return card.Freshness{}
	}
	maxAge -= duration(strings.TrimSpace(header.Get("Age")))
	return card.Freshness{MaxAge: max(0, maxAge), Known: true}
}

func directivesOf(values []string) map[string]string {
	directives := map[string]string{}
	for _, value := range values {
		for directive := range strings.SplitSeq(value, ",") {
			name, argument, _ := strings.Cut(strings.TrimSpace(directive), "=")
			directives[strings.ToLower(strings.TrimSpace(name))] = strings.Trim(strings.TrimSpace(argument), `"`)
		}
	}
	return directives
}

func seconds(directives map[string]string, name string) (time.Duration, bool) {
	raw, ok := directives[name]
	return duration(raw), ok
}

// maxSeconds stands for any longer time, as RFC 9111, section 1.2.2, has it; a time.Duration holds it.
const maxSeconds = 1 << 31

// duration reads a number of seconds, at most maxSeconds; zero for a negative or an unreadable one.
func duration(raw string) time.Duration {
	// Out of range, n is the nearest int64.
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) || n < 0 {
		return 0
	}
	return time.Duration(min(n, maxSeconds)) * time.Second
}

// expires is Expires minus Date, never less than zero; false when either is missing, true and zero when Expires is not
// a date.
func expires(header http.Header) (time.Duration, bool) {
	raw := header.Get("Expires")
	if raw == "" {
		return 0, false
	}
	at, err := http.ParseTime(raw)
	if err != nil {
		return 0, true
	}
	date, err := http.ParseTime(header.Get("Date"))
	if err != nil {
		return 0, false
	}
	return max(0, at.Sub(date)), true
}
