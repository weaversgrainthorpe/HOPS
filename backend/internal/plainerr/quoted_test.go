package plainerr

import "testing"

// A name in a message reads as the person typed it: in quotes, never as code (Task 9.02, A02-5).
func TestQuotedShowsANameAsItWasTyped(t *testing.T) {
	for name, want := range map[string]string{
		"Home":                              `"Home"`,
		`Dad's "Big" 👨‍👩‍👧`:                 `"Dad's "Big" 👨‍👩‍👧"`,
		`a\b`:                               `"a\b"`,
		"My\u00a0Lab":                       "\"My\u00a0Lab\"",
		"Café ☕":                            `"Café ☕"`,
		"one\ttwo\r\nthree\nfour\u2028five": `"one two three four five"`,
		"":                                  `""`,
	} {
		if got := Quoted(name); got != want {
			t.Errorf("Quoted(%q) = %s, want %s", name, got, want)
		}
	}
}
