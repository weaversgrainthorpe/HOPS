package store

import (
	"regexp"
	"testing"
)

// Review R27-2 (tenet 12, R4): a scan's stored cause reads as the lookup, the tile badge and syslog say it, in the one
// shared phrase (plainerr's Net… words), with no network term.
func TestNoAnswerWords_AreTheSharedPhrases(t *testing.T) {
	technical := regexp.MustCompile(`(?i)refused|reset|unreachable|dial|tcp|eof|errno|connect:|port\)|HOPS server`)
	for cause, want := range map[string]string{
		"refused":        "nothing is listening at that address",
		"unreachable":    "HOPS can't reach that address from the computer it runs on",
		"closed":         "the server cut the connection off before it answered",
		"name-not-found": "the name couldn't be found",
	} {
		got := noAnswerWords(cause)
		if got != want {
			t.Errorf("%s: %q, want %q", cause, got, want)
		}
		if technical.MatchString(got) {
			t.Errorf("%s: a network term: %q", cause, got)
		}
	}
}
