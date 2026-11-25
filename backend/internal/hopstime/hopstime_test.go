package hopstime

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// Run with TZ=Australia/Sydney (the computer's zone) and America/New_York as the HOPS zone: neither
// is UTC, and they differ, so a time shown in the computer's zone or in UTC fails.
const hopsZone = "America/New_York"

// moment is 2026-11-25 04:20:57 UTC: 23:20 the day before in New York, 15:20 in Sydney.
var moment = time.Date(2026, 11, 25, 4, 20, 57, 0, time.UTC)

func withEtc(t *testing.T, files map[string]string, link string) {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if link != "" {
		if err := os.Symlink(link, filepath.Join(dir, "localtime")); err != nil {
			t.Fatal(err)
		}
	}
	old, prev := etcDir, Current()
	etcDir = dir
	t.Cleanup(func() { etcDir = old; Restore(prev) })
}

func TestGoClockIsUTC(t *testing.T) {
	// Whatever TZ the process has, a moment HOPS makes is a UTC one (the server's zone is never used).
	if time.Local != time.UTC {
		t.Fatalf("time.Local = %v, want UTC", time.Local)
	}
	if z, _ := time.Now().Zone(); z != "UTC" {
		t.Fatalf("time.Now() is in %s, want UTC", z)
	}
}

func TestStampAndParse(t *testing.T) {
	if got := Stamp(moment.In(time.FixedZone("AEDT", 11*3600))); got != "2026-11-25T04:20:57Z" {
		t.Fatalf("Stamp = %q", got)
	}
	if Stamp(time.Time{}) != "" {
		t.Fatal("a zero moment must stamp as empty")
	}
	for in, want := range map[string]string{
		"2026-11-25 04:20:57":                       "2026-11-25T04:20:57Z", // SQLite's own, unmarked UTC
		"2026-11-25T04:20:57Z":                      "2026-11-25T04:20:57Z", // SQLNow
		"2026-11-25T15:20:57+11:00":                 "2026-11-25T04:20:57Z",
		"2026-11-25 15:20:57.5 +1100 AEDT m=+0.001": "2026-11-25T04:20:57Z", // an older HOPS's Go time, in its server's zone
		"2026-11-25 04:20:57+00:00":                 "2026-11-25T04:20:57Z",
		"not a time":                                "not a time",
	} {
		if got := SentText(in); got != want {
			t.Errorf("SentText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFileStamp(t *testing.T) {
	if got := FileStamp(moment.In(time.FixedZone("x", -5*3600))); got != "2026-11-25_04-20-57Z" {
		t.Fatalf("FileStamp = %q", got)
	}
	if p, err := time.Parse(FileStampLayout, "2026-11-25_04-20-57Z"); err != nil || !p.Equal(moment) {
		t.Fatalf("FileStampLayout doesn't read its own name back: %v %v", p, err)
	}
}

func TestSavedZoneWinsOverComputerAndUTC(t *testing.T) {
	withEtc(t, nil, "/usr/share/zoneinfo/Australia/Sydney")
	st := Apply(hopsZone)
	if !st.Saved || st.Name != hopsZone || st.Computer != "Australia/Sydney" {
		t.Fatalf("Apply = %+v", st)
	}
	if got := Clock(moment); got != "23:20" {
		t.Fatalf("Clock = %q, want 23:20 (New York), not Sydney's 15:20 or UTC's 04:20", got)
	}
	if got := Words(moment); got != "24 Nov 2026 23:20:57 EST" {
		t.Fatalf("Words = %q", got)
	}
	if st.UsesUTCByDefault() {
		t.Fatal("a saved zone never asks for one")
	}
}

func TestComputerZoneFromLink(t *testing.T) {
	for link, want := range map[string]string{
		"/usr/share/zoneinfo/Europe/London":       "Europe/London",
		"../usr/share/zoneinfo/Australia/Sydney":  "Australia/Sydney",
		"/var/db/timezone/zoneinfo/Asia/Tokyo":    "Asia/Tokyo", // macOS
		"/usr/share/zoneinfo/posix/Europe/Berlin": "Europe/Berlin",
	} {
		t.Run(want, func(t *testing.T) {
			withEtc(t, nil, link)
			st := Apply("")
			if st.Saved || st.Name != want || st.Computer != want || st.UsesUTCByDefault() {
				t.Fatalf("Apply(\"\") with %s = %+v", link, st)
			}
		})
	}
}

func TestComputerZoneFromTimezoneFile(t *testing.T) {
	// /etc/localtime a copy, not a link (Debian, Raspberry Pi OS): /etc/timezone names the zone.
	withEtc(t, map[string]string{"localtime": "TZif…", "timezone": "Europe/Dublin\n"}, "")
	if st := Apply(""); st.Name != "Europe/Dublin" || st.Computer != "Europe/Dublin" {
		t.Fatalf("Apply = %+v", st)
	}
}

func TestComputerZoneUTCOrUnreadable(t *testing.T) {
	t.Run("UTC", func(t *testing.T) {
		withEtc(t, nil, "/usr/share/zoneinfo/Etc/UTC")
		st := Apply("")
		if st.Name != "Etc/UTC" || !st.UsesUTCByDefault() {
			t.Fatalf("a computer in UTC must ask for a zone: %+v", st)
		}
	})
	t.Run("unreadable", func(t *testing.T) {
		withEtc(t, map[string]string{"timezone": "Not/AZone\n"}, "")
		st := Apply("")
		if st.Name != "UTC" || st.Computer != "" || !st.UsesUTCByDefault() {
			t.Fatalf("an unreadable computer zone must be UTC and ask: %+v", st)
		}
		if Clock(moment) != "04:20" {
			t.Fatalf("Clock = %q, want UTC", Clock(moment))
		}
	})
	t.Run("saved UTC is a choice", func(t *testing.T) {
		withEtc(t, nil, "/usr/share/zoneinfo/Etc/UTC")
		if st := Apply("UTC"); st.UsesUTCByDefault() {
			t.Fatalf("a saved UTC must not ask again: %+v", st)
		}
	})
}

func TestLoadRefusesNonNames(t *testing.T) {
	for _, bad := range []string{"", "Local", "/etc/localtime", "../../etc/passwd", `Europe\London`, "Mars/Olympus"} {
		if Valid(bad) {
			t.Errorf("Valid(%q) = true", bad)
		}
	}
	if !Valid("US/Eastern") {
		t.Error("an old alias still works when saved or detected")
	}
}

func TestZonesListLoads(t *testing.T) {
	z := Zones()
	if len(z) < 300 || !slices.IsSorted(z) || !slices.Contains(z, "Europe/London") || !slices.Contains(z, "UTC") {
		t.Fatalf("zones: %d, sorted %v", len(z), slices.IsSorted(z))
	}
	for _, n := range z {
		if !Valid(n) {
			t.Errorf("listed zone %q doesn't load (with the zone data built in)", n)
		}
	}
}
