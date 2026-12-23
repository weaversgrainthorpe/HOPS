package api

import (
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Tenet 13: one HOPS time zone. Run with TZ=Australia/Sydney: the HOPS zone used here
// (America/New_York) differs from both the process's zone and UTC, so it must win.

// applyZone sets the HOPS time zone as HOPS does at start (main.go), with the computer's zone given.
func applyZone(t *testing.T, saved, computer string) hopstime.State {
	t.Helper()
	prev := hopstime.Current()
	t.Cleanup(func() { hopstime.Restore(prev) })
	return hopstime.ApplyWith(saved, computer, "/etc/localtime")
}

func timeZoneNotices(t *testing.T, v map[string]interface{}) []map[string]interface{} {
	t.Helper()
	var out []map[string]interface{}
	for _, n := range noticesOf(t, v) {
		if id, _ := n["id"].(string); strings.HasPrefix(id, "time-zone-") {
			out = append(out, n)
		}
	}
	return out
}

func TestTimeZone_ReachesSignedOutViewers(t *testing.T) {
	router, _ := setupTestRouter(t)
	applyZone(t, "America/New_York", "Australia/Sydney")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/api/config", nil))
	var v map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if v["timeZone"] != "America/New_York" {
		t.Fatalf("signed-out config timeZone = %v, want America/New_York", v["timeZone"])
	}
}

func TestTimeZone_UTCNoticeUntilSaved(t *testing.T) {
	router, _ := setupTestRouter(t)
	c := newClient(t, router)

	applyZone(t, "", "Etc/UTC")
	ns := timeZoneNotices(t, getView(t, c))
	// Owner finding, 2026-12-09: the notice says briefly why HOPS picked that zone, and keeps its link.
	if len(ns) != 1 || ns[0]["id"] != "time-zone-utc" || ns[0]["sticky"] == true || ns[0]["text"] != "HOPS is using UTC "+
		"for dates and times, because that is the time zone of the computer it runs on. If UTC is right, click Dismiss. "+
		"If it isn't: Settings › Global settings › Time zone, choose yours and click Save." ||
		ns[0]["link"] == nil {
		t.Fatalf("computer in UTC: notices %v", ns)
	}

	applyZone(t, "", "")
	ns = timeZoneNotices(t, getView(t, c))
	if len(ns) != 1 || ns[0]["text"] != "HOPS couldn't read the time zone of the computer it runs on, so it is using UTC "+
		"for dates and times. If UTC is right, click Dismiss. If it isn't: Settings › Global settings › "+
		"Time zone, choose yours and click Save." {
		t.Fatalf("computer zone unreadable: notices %v", ns)
	}

	// A real zone from the computer: nothing to ask.
	applyZone(t, "", "Europe/London")
	if ns := timeZoneNotices(t, getView(t, c)); len(ns) != 0 {
		t.Fatalf("computer in Europe/London: notices %v", ns)
	}

	// Saved (even UTC itself): never asked again.
	applyZone(t, "UTC", "Etc/UTC")
	if ns := timeZoneNotices(t, getView(t, c)); len(ns) != 0 {
		t.Fatalf("UTC saved: notices %v", ns)
	}

	// A signed-out viewer never gets the admin's notice.
	applyZone(t, "", "Etc/UTC")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/api/config", nil))
	if strings.Contains(w.Body.String(), "time-zone-utc") {
		t.Fatal("a signed-out viewer got the time-zone notice")
	}
}

// Owner, 2026-12-23: "There appears no way of getting rid of" the notice about UTC. Dismiss hides it for good; the one
// about a saved zone HOPS doesn't know still shows.
func TestTimeZone_UTCNoticeDismissed(t *testing.T) {
	router, _ := setupTestRouter(t)
	c := newClient(t, router)
	applyZone(t, "", "Etc/UTC")
	if ns := timeZoneNotices(t, getView(t, c)); len(ns) != 1 {
		t.Fatalf("before: %v", ns)
	}
	if code, body := c.do("POST", "/api/notices/time-zone-utc/dismiss", nil); code != 200 {
		t.Fatalf("dismiss: %d %v", code, body)
	}
	for _, computer := range []string{"Etc/UTC", ""} {
		applyZone(t, "", computer)
		if ns := timeZoneNotices(t, getView(t, c)); len(ns) != 0 {
			t.Fatalf("dismissed, computer zone %q: %v", computer, ns)
		}
	}
}

func TestTimeZone_UnknownSavedZoneIsSaid(t *testing.T) {
	router, _ := setupTestRouterWithSettingsRows(t, "", nil, map[string]string{rawSettingPrefix + "time_zone": "Mars/Olympus_Mons"})
	c := newClient(t, router)
	applyZone(t, "", "Europe/London") // the load used "" (nothing usable saved), as main.go does
	ns := timeZoneNotices(t, getView(t, c))
	if len(ns) != 1 || ns[0]["id"] != "time-zone-unknown" || ns[0]["level"] != "warning" ||
		!strings.Contains(ns[0]["text"].(string), `"Mars/Olympus_Mons" isn't one this HOPS knows, so HOPS is showing dates and times in Europe/London`) {
		t.Fatalf("notices %v", ns)
	}
	code, resp := c.do("GET", "/api/settings", nil)
	if code != 200 {
		t.Fatalf("%d %v", code, resp)
	}
	row := settingRow(t, resp, settings.KeyTimeZone)
	why, _ := row["unusable"].(string)
	// The row says the saved zone can't be used (the page words it in hours; the notice above names the zone).
	if !strings.HasPrefix(why, "The saved value can't be used, so HOPS uses its default until you save this setting again.") || row["value"] != "Europe/London" {
		t.Fatalf("time zone row: unusable %q, value %v", why, row["value"])
	}
}

func settingRow(t *testing.T, resp map[string]interface{}, key string) map[string]interface{} {
	t.Helper()
	for _, s := range resp["settings"].([]interface{}) {
		if m := s.(map[string]interface{}); m["key"] == key {
			return m
		}
	}
	t.Fatalf("no %s row", key)
	return nil
}

func TestTimeZone_SettingsRowAndSave(t *testing.T) {
	router, _ := setupTestRouter(t)
	c := newClient(t, router)
	applyZone(t, "", "Australia/Sydney")

	_, resp := c.do("GET", "/api/settings", nil)
	row := settingRow(t, resp, settings.KeyTimeZone)
	zones, _ := row["zones"].([]interface{})
	if row["type"] != "time_zone" || row["value"] != "Australia/Sydney" || row["default"] != "Australia/Sydney" ||
		row["fromComputer"] != true || row["computerUnread"] != nil || len(zones) < 300 {
		t.Fatalf("time zone row before a save: %v (zones %d)", row, len(zones))
	}

	if code, resp := c.do("PUT", "/api/settings/"+settings.KeyTimeZone, map[string]string{"value": "Mars/Olympus_Mons"}); code != 400 ||
		resp["error"] != `"Time zone": HOPS doesn't know that time zone. Choose yours under the Time zone row: click it on the map, or choose it in the drop-down.` {
		t.Fatalf("an unknown zone: %d %v", code, resp)
	}
	if code, resp := c.do("PUT", "/api/settings/"+settings.KeyTimeZone, map[string]string{"value": "America/New_York"}); code != 200 {
		t.Fatalf("save: %d %v", code, resp)
	}
	applyZone(t, "America/New_York", "Australia/Sydney") // main.go's subscription
	_, resp = c.do("GET", "/api/settings", nil)
	row = settingRow(t, resp, settings.KeyTimeZone)
	if row["value"] != "America/New_York" || row["fromComputer"] != nil {
		t.Fatalf("time zone row after a save: %v", row)
	}
}

// A notice that names a moment carries the moment itself as UTC with a Z, whatever the HOPS time zone, and marks
// where it goes: the page says it in the HOPS time zone (dateTime.ts), never the server's words (review R1, round 3).
func TestTimeZone_NoticeMomentsInHOPSZone(t *testing.T) {
	applyZone(t, "America/New_York", "Australia/Sydney")
	at := time.Date(2026, 11, 25, 4, 20, 57, 0, time.UTC)
	n := withMoment(notice{ID: "x", Text: "since " + store.MomentMark}, at)
	if n.At != "2026-11-25T04:20:57Z" || n.AtText != store.MomentMark || n.Text != "since "+store.MomentMark {
		t.Fatalf("notice moment: %+v", n)
	}
	if got := leaseClock(at); got != "23:20" {
		t.Fatalf("leaseClock = %q, want the HOPS zone's 23:20", got)
	}
}

// F2: Reset to default saves "" (nothing chosen): HOPS follows the computer again, and the row says so.
func TestTimeZone_SavingNothingFollowsTheComputerAgain(t *testing.T) {
	r, router, _ := setupTestRouterInDir(t, t.TempDir())
	db := settingsDBOf(t, r)
	c := newClient(t, router)
	if code, resp := c.do("PUT", "/api/settings/"+settings.KeyTimeZone, map[string]string{"value": "America/New_York"}); code != 200 {
		t.Fatalf("save: %d %v", code, resp)
	}
	if code, resp := c.do("PUT", "/api/settings/"+settings.KeyTimeZone, map[string]string{"value": ""}); code != 200 {
		t.Fatalf("follow the computer: %d %v", code, resp)
	}
	var stored sql.NullString
	if err := db.QueryRow(`SELECT time_zone FROM settings`).Scan(&stored); err != nil || stored.Valid {
		t.Fatalf("stored %q (%v), want nothing chosen", stored.String, err)
	}
	applyZone(t, "", "Australia/Sydney") // main.go's subscription, with what was saved
	_, resp := c.do("GET", "/api/settings", nil)
	row := settingRow(t, resp, settings.KeyTimeZone)
	if row["value"] != "Australia/Sydney" || row["fromComputer"] != true || row["default"] != "Australia/Sydney" {
		t.Fatalf("row after following the computer: %v", row)
	}
}
