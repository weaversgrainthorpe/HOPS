package plainerr

import "strings"

// spaces turns what would break a sentence onto another line, or leave a gap in it, into a space.
var spaces = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ", "\v", " ", "\f", " ", "\u2028", " ", "\u2029", " ")

// Quoted is a name of the reader's, or another text of theirs, in quotes in a message: `"Home"`. It reads as they
// typed it, with only a line break or a tab said as a space; never with code escapes, which Go's %q writes for a
// quote, a backslash, a no-break space and the joiners inside an emoji. (%q stays for what only the log holds.)
func Quoted(s string) string { return `"` + spaces.Replace(s) + `"` }
