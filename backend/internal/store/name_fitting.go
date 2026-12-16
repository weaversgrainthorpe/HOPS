package store

import (
	"strings"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/sampleplace"
)

// NameFitting is made(own), the name HOPS makes from own (the original's part of it) for a new dashboard, kept within
// MaxDashboardNameRunes: when it is longer, own loses letters from its end (never what made adds, such as "(Copy 2)"
// or "(2)"), and made is asked again, until the name fits. The one rule for it (tenet 12): Duplicate's copy name, Save
// as a new dashboard's numbered name, and an import's Add and Keep both (placeFitting) all take it.
func NameFitting(own string, made func(own string) string) string {
	c := made(own)
	for {
		over := utf8.RuneCountInString(c) - MaxDashboardNameRunes
		if over <= 0 {
			return c
		}
		base := []rune(own)
		keep := max(len(base)-over, 1)
		if keep >= len(base) {
			return c // nothing of own left to take: what made adds is itself too long (never so for HOPS's endings)
		}
		own = strings.TrimRight(string(base[:keep]), " \t")
		c = made(own)
	}
}

// placeFitting is taken.Place for a dashboard of a file called name at path (the clash rule), with its name kept within
// MaxDashboardNameRunes by NameFitting when the rule numbers it: the file's part loses letters from its end, never the
// number, which the name and the address share. A name the rule leaves as it is stays as it is.
func placeFitting(taken *sampleplace.SampleTaken, name, path string) (string, string, error) {
	n, p, err := taken.Free(name, path)
	// A name already longer than a save allows (an older file's, kept whole and listed, b14) keeps every letter: only the
	// number is added, and the line about its length still asks for a shorter one.
	if err == nil && n != name && utf8.RuneCountInString(name) <= MaxDashboardNameRunes {
		n = NameFitting(name, func(own string) string {
			var m string
			m, p, err = taken.FreeNumbered(own, path)
			return m
		})
	}
	if err != nil {
		return "", "", err
	}
	taken.AddDashboard(n, p)
	return n, p, nil
}
