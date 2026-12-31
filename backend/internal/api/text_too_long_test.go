package api

import (
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// A text too long stops the save of the whole dashboard, so its refusal names it as the page does (a note's text is
// its Body text), with the limit, what to do and where.
func TestATextTooLongIsNamedAsThePageNamesIt(t *testing.T) {
	long := make([]rune, maxDescriptionRunes+1)
	for i := range long {
		long[i] = 'é'
	}
	for _, c := range []struct {
		kind, name, want string
	}{
		{store.KindNote, "Shopping", `The body text of the note "Shopping" is longer than 2,000 characters, the most HOPS allows; ` +
			`shorten it to 2,000 characters or fewer (click the note's pencil), then try again.`},
		{store.KindLink, "Router", `The description of the tile "Router" is longer than 2,000 characters, the most HOPS allows; ` +
			`shorten it to 2,000 characters or fewer (click the tile's pencil), then try again.`},
		{store.KindFolder, "", `The description of the folder "Untitled" is longer than 2,000 characters, the most HOPS allows; ` +
			`shorten it to 2,000 characters or fewer (click the folder's pencil), then try again.`},
	} {
		d := &store.Dashboard{ID: "d", Name: "Home", Path: "/home", Tabs: []*store.Tab{{ID: "t", Name: "Main",
			Items: []*store.Item{{ID: "i", Kind: c.kind, Name: c.name, Description: string(long)}}}}}
		ae := dashboardBounds(d, nil, store.NameInEditMode)
		if ae == nil || ae.body["error"] != c.want {
			t.Errorf("%s: %+v\nwant %s", c.kind, ae, c.want)
		}
	}
}
