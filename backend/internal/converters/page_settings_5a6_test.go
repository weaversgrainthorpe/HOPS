package converters

import (
	"strings"
	"testing"
)

// Task 5.A6: the page-wide line for settings HOPS doesn't know reads as a sentence whether or not the file also has
// settings HOPS names ("Homer's settings …", never "Homer's the settings …").
func TestPageSettingsLineReads(t *testing.T) {
	for _, c := range []struct{ name, file, want string }{
		{"only unknown", "title: X\nheader: true\nnewHomerSetting: 1\nservices:\n  - name: A\n    items:\n      - name: B\n        url: https://b.example.lan\n",
			`Not brought in: Homer's settings "header", "newHomerSetting".`},
		{"known and unknown", "title: X\nfooter: false\nheader: true\nservices:\n  - name: A\n    items:\n      - name: B\n        url: https://b.example.lan\n",
			`Not brought in: Homer's footer and the settings "header".`},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, notes, err := ConvertFromHomer([]byte(c.file))
			if err != nil {
				t.Fatal(err)
			}
			all := strings.Join(texts(notes), "\n")
			if !strings.Contains(all, c.want) || strings.Contains(all, "'s the settings") {
				t.Errorf("notes lack %q:\n%s", c.want, all)
			}
		})
	}
}
