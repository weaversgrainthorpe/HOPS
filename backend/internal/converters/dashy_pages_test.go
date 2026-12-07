package converters

import (
	"strings"
	"testing"
)

// Review 3.6c list r4, R4-4: the line for the other Dashy pages a file links counts them in words that agree with
// the count (never "page(s)"), from the reader's side ("this file", not "this config").
func TestTheOtherDashyPagesAreCountedInWords(t *testing.T) {
	const sections = "sections:\n  - name: Apps\n    items:\n      - title: Router\n        url: http://192.168.1.1\n"
	for _, c := range []struct {
		pages string
		want  string
	}{
		{"pages:\n  - name: Media\n    path: media.yml\n", `This file links 1 other Dashy page, which is in a file of its own: ` +
			`"Media". To bring it in, import that file too.`},
		{"pages:\n  - name: Media\n    path: media.yml\n  - name: Work\n    path: work.yml\n", `This file links 2 other ` +
			`Dashy pages, each in a file of its own: "Media", "Work". To bring them in, import each of those files too.`},
	} {
		_, notes, err := ConvertFromDashy([]byte("pageInfo:\n  title: Home\n" + c.pages + sections))
		if err != nil {
			t.Fatal(err)
		}
		if got := noteWith(t, notes, "This file links"); got != c.want {
			t.Errorf("got\n%s\nwant\n%s", got, c.want)
		}
		if strings.Contains(strings.Join(texts(notes), "\n"), "(s)") {
			t.Errorf("a note says \"(s)\":\n%s", strings.Join(texts(notes), "\n"))
		}
	}
}
