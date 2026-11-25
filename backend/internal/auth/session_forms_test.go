package auth

import (
	"sort"
	"testing"
	"time"
)

// Task 170 (F6): sessions stored in every form HOPS has written are compared as moments, never as text:
// an older build's driver text in its server's zone (with Go's monotonic "m=" reading), the driver's
// own offset form, SQLite's unmarked UTC, and RFC 3339 with a Z, side by side. Nobody is signed out
// early, nobody is kept late. Run under TZ=Australia/Sydney.
func TestSessionTimesInEveryStoredForm(t *testing.T) {
	db := setupTestDB(t)
	svc := NewService(db)
	now := time.Date(2026, 11, 25, 4, 20, 0, 0, time.UTC)
	svc.SetClock(func() time.Time { return now })
	svc.SetIdleLimit(func() time.Duration { return 2 * time.Hour })

	sydney := time.FixedZone("AEDT", 11*3600)
	newYork := time.FixedZone("EST", -5*3600)
	forms := map[string]func(time.Time) string{
		"Sydney t.String with m=": func(x time.Time) string {
			return x.In(sydney).Format("2006-01-02 15:04:05.999999999 -0700 MST") + " m=+12.345"
		},
		"New York driver offset": func(x time.Time) string { return x.In(newYork).Format("2006-01-02 15:04:05.999999999-07:00") },
		"SQLite unmarked UTC":    func(x time.Time) string { return x.UTC().Format("2006-01-02 15:04:05") },
		"RFC 3339 with a Z":      func(x time.Time) string { return x.UTC().Format(time.RFC3339Nano) },
	}
	type row struct {
		token          string
		expires, used  time.Time
		keep, inOthers bool
	}
	var rows []row
	for name, form := range forms {
		rows = append(rows,
			// Valid for 3 more hours, used 30 minutes ago: kept, and counted as another sign-in.
			row{name + " live", now.Add(3 * time.Hour), now.Add(-30 * time.Minute), true, true},
			// Expired 10 minutes ago: in Sydney's or New York's text it would compare wrongly as text.
			row{name + " expired", now.Add(-10 * time.Minute), now.Add(-20 * time.Minute), false, false},
			// Valid, but unused for 3 hours (over the 2-hour idle limit): gone.
			row{name + " idle", now.Add(5 * time.Hour), now.Add(-3 * time.Hour), false, false},
		)
		for _, r := range rows[len(rows)-3:] {
			if _, err := db.Exec("INSERT INTO sessions (id, user_id, expires_at, last_used_at, token_hashed) VALUES (?, 1, ?, ?, 1)",
				HashSessionToken(r.token), form(r.expires), form(r.used)); err != nil {
				t.Fatal(err)
			}
		}
	}

	others, err := svc.OtherSignIns("not-a-session")
	if err != nil {
		t.Fatal(err)
	}
	var wantOthers []time.Time
	for _, r := range rows {
		if r.inOthers {
			wantOthers = append(wantOthers, r.used.Truncate(time.Second))
		}
	}
	if len(others) != len(wantOthers) {
		t.Fatalf("OtherSignIns = %v, want %d live sign-ins", others, len(wantOthers))
	}
	if !sort.SliceIsSorted(others, func(i, j int) bool { return others[i].After(others[j]) }) {
		t.Fatalf("OtherSignIns not most recent first: %v", others)
	}
	for _, o := range others {
		if !o.Truncate(time.Second).Equal(now.Add(-30*time.Minute)) || o.Location() != time.UTC {
			t.Fatalf("OtherSignIns time %v, want %v in UTC", o, now.Add(-30*time.Minute))
		}
	}

	if err := svc.CleanupExpiredSessions(); err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		var n int
		if err := db.QueryRow("SELECT COUNT(*) FROM sessions WHERE id = ?", HashSessionToken(r.token)).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if (n == 1) != r.keep {
			t.Errorf("%s: kept=%v after cleanup, want %v", r.token, n == 1, r.keep)
		}
		if r.keep {
			if _, err := svc.ValidateSession(r.token); err != nil {
				t.Errorf("%s: a live session was refused: %v", r.token, err)
			}
		}
	}
}
