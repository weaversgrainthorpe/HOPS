package converters

import (
	"errors"
	"strings"
	"testing"
)

// Task 5.A6: a Homer or Dashy file kept by hand can hold a value of the wrong kind (a list where one text goes,
// Dashy's tags written as one word). HOPS can't place it, so the file is refused, but the refusal names the line as the
// file has it, says what is wrong with it in plain words, and what to do (R29), as an unreadable line is named
// (formatProblem). Never "it may be damaged", which sends the admin looking for the wrong thing.
func TestWrongKindOfValueNamesTheLine(t *testing.T) {
	for _, c := range []struct {
		name string
		file string
		conv func([]byte) ([]byte, []Note, error)
		want []string
	}{
		{"a Homer subtitle written as a list", "title: Lab\r\nservices:\r\n  - name: Apps\r\n    items:\r\n      - name: Plex\r\n        subtitle: [a, b]\r\n        url: https://plex.example.lan\r\n",
			ConvertFromHomer, []string{"line 6", "`subtitle: [a, b]`", "a list", "config.yml", "for example `subtitle: a`", "import it again"}},
		{"Dashy tags written as one word, twice", "\xef\xbb\xbfsections:\n  - name: Apps\n    items:\n      - title: Plex\n        url: https://plex.example.lan\n        tags: media\n      - title: Sonarr\n        url: https://sonarr.example.lan\n        tags: tv\n",
			ConvertFromDashy, []string{"line 6", "`tags: media`", "a list", "and 1 more line like it", "conf.yml", "for example `tags: [media]`", "import it again"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, _, err := c.conv([]byte(c.file))
			var fe *FormatError
			if !errors.As(err, &fe) || fe.Problem != ProblemUnreadable {
				t.Fatalf("refused with %v, want a FormatError naming the line", err)
			}
			for _, w := range c.want {
				if !strings.Contains(fe.Error(), w) {
					t.Errorf("the refusal lacks %q:\n%s", w, fe.Error())
				}
			}
			for _, bad := range []string{"!!", "unmarshal", "[]string", "damaged"} {
				if strings.Contains(fe.Error(), bad) {
					t.Errorf("the refusal says %q, the reader's words:\n%s", bad, fe.Error())
				}
			}
		})
	}
}
