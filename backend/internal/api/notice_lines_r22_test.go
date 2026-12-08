package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Fix round 22 (owner, 2026-12-08: "lets drop the technical details - they add no value to admin"): a notice's list
// is the reader's sentences only. A line's technical side is never sent (it is in HOPS's log), so no line carries a
// Details the page would have to hide.
func TestANoticesLinesCarryNoDetails(t *testing.T) {
	for _, kind := range []string{store.UpgradeNoticeKind, "pictures-missing"} {
		n := storedNotice(store.ShownNotice{ID: 1, Kind: kind, Words: "Words", Items: []store.NoticeItem{
			{Words: "Your icon \"Mine\" has no picture file in HOPS's data folder, so it shows as missing", Detail: "Mine: abc.png"},
		}})
		if len(n.Lines) != 1 {
			t.Fatalf("%s: lines %+v", kind, n.Lines)
		}
		b, err := json.Marshal(n)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), `"detail"`) || strings.Contains(string(b), "abc.png") {
			t.Errorf("%s: a line's technical side is sent: %s", kind, b)
		}
	}
}
