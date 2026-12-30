package api

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The import's words name the true place, dashboard and tile (whole-code check, area 04).

// An icon that can't come in, on a tab or note with an icon background or icon opacity: its line says those went too
// (A04-1), whatever the reason, and only then.
func TestImportLostIconLineSaysItsLookWentToo(t *testing.T) {
	const went = " A tab or note that used it also lost any icon background or icon opacity it had: choose that again when you choose its icon."
	for what, m := range map[string]store.ImportMissing{
		"not in the file": {List: "icons", Name: "Plex", Uses: 1},
		"refused":         {List: "icons", Name: "Plex", Uses: 1, Refusal: "it isn't a picture HOPS can read"},
		"a newer HOPS's":  {List: "icons", Name: "Plex", Uses: 1, Key: "mdi:new"},
	} {
		without, _ := importMissingLines([]store.ImportMissing{m})
		m.LookLost = true
		with, _ := importMissingLines([]store.ImportMissing{m})
		if len(with) != 1 || len(without) != 1 || with[0] != without[0]+went || strings.Contains(without[0], "icon background") {
			t.Errorf("%s: %q, and with its look lost %q", what, without, with)
		}
	}
}
