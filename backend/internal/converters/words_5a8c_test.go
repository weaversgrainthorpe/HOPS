package converters

import (
	"strings"
	"testing"
)

// Task 5.A8c (U9): a file that isn't a dashboard file is refused in the reader's words, never the parser's ("a single
// value", "top level"): what the file looks like, what HOPS looked for, and the rest as before.
func TestARefusedFileIsSaidInTheReadersWords(t *testing.T) {
	for _, c := range []struct {
		name string
		data string
		want string
	}{
		{"a shopping list", "milk\neggs\nbread\n",
			"HOPS read the file, but it looks like plain text, not a dashboard file HOPS knows. It looked for " + lookedFor + "."},
		{"one number", "42\n",
			"HOPS read the file, but it holds only a number, not a dashboard file HOPS knows. It looked for " + lookedFor + "."},
		{"recipes", `{"recipes": [{"name": "Soup"}]}`,
			`HOPS read the file, but it isn't a dashboard file HOPS knows. It looked for ` + lookedFor + `. This file has "recipes" instead.`},
		{"two settings", "colour: red\nsize: 3\n",
			`HOPS read the file, but it isn't a dashboard file HOPS knows. It looked for ` + lookedFor + `. This file has "colour" and "size" instead.`},
	} {
		_, err := DetectFormat([]byte(c.data))
		r := refusal(t, err)
		if r != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, r, c.want)
		}
		for _, w := range []string{"single value", "top level"} {
			if strings.Contains(r, w) {
				t.Errorf("%s: the parser's words %q: %q", c.name, w, r)
			}
		}
	}
}
