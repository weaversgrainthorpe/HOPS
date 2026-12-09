package hopstime

import (
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
)

// DurationWords is THE words for a length of time (owner, 2026-11-28: "One shared wording"): largest
// units first, two units at most, whole units only, e.g. "40 seconds", "1 minute 5 seconds",
// "2 hours 3 minutes" (seconds dropped above an hour), "9 days 2 hours". Every server message that
// says how long something took or lasts uses it. Twin of the browser's formatDuration
// (frontend/src/lib/utils/dateTime.ts); shared cases:
// backend/internal/hopstime/testdata/duration_cases.json.
func DurationWords(d time.Duration) string {
	s := int64(0)
	if d > 0 {
		s = int64(d / time.Second)
	}
	two := func(a int64, aw string, b int64, bw string) string {
		if b == 0 {
			return countWords(a, aw)
		}
		return countWords(a, aw) + " " + countWords(b, bw)
	}
	switch {
	case s < 60:
		return countWords(s, "second")
	case s < 3600:
		return two(s/60, "minute", s%60, "second")
	case s < 86400:
		return two(s/3600, "hour", (s%3600)/60, "minute")
	default:
		return two(s/86400, "day", (s%86400)/3600, "hour")
	}
}

// countWords is a counted unit in the one number style (Ruling R30): "1 day", "1,825 days".
func countWords(n int64, word string) string {
	return counted.Words(int(n), word, word+"s")
}
