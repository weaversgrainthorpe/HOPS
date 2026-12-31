// Package words is how the helper's messages for a person write a name.
package words

import "strings"

// spaces turns what would break a sentence onto another line, or leave a gap in it, into a space.
var spaces = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ", "\v", " ", "\f", " ", "\u2028", " ", "\u2029", " ")

// Quoted is a name, or another text of the reader's, in quotes in a message, as they typed it: never with the code
// escapes Go's %q writes. It is HOPS's own plainerr.Quoted (backend/internal/plainerr/quoted.go), which another module
// can't import; both run the cases in backend/internal/plainerr/testdata/quoted_cases.json.
func Quoted(s string) string { return `"` + spaces.Replace(s) + `"` }
