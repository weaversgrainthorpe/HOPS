package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// What went wrong after a committed conversion is a notice the admin sees, never only a log line; a failure
// is the "can't start" page with the upgrade's own words.
func TestUpgradeOutcomeSaysEverything(t *testing.T) {
	logs := captureStartLogs(t) // a failure's technical words: in HOPS's log only (review R24-7)
	out := outcomeOf(&store.UpgradeResult{Form: "3.0-3.1", Converted: true,
		NotRecorded: errors.New("disk I/O error"), TidyNotRecorded: errors.New("database is locked")})
	if len(out.Notices) != 2 || !out.Reported {
		t.Fatalf("%+v", out)
	}
	// A start that converted nothing made no report.
	if out := outcomeOf(&store.UpgradeResult{Form: store.FormNew}); out.Reported {
		t.Fatalf("an ordinary start: %+v", out)
	}
	// Facts, worded when shown (phase 3.6c); the cause is for the log alone (fix round 25), kept with the notice.
	if w := store.Shown(out.Notices[0]); !strings.Contains(w.Words, "couldn't note what went wrong after the conversion") ||
		out.Notices[0].Detail != "disk I/O error" || strings.Contains(w.Words, "disk I/O error") {
		t.Fatalf("%+v", w)
	}
	if w := store.Shown(out.Notices[1]); !strings.Contains(w.Words, "tidies up again when it next starts") ||
		out.Notices[1].Detail != "database is locked" || strings.Contains(w.Words, "database is locked") {
		t.Fatalf("%+v", w)
	}
	// Where the safety backup is stands in the store's What, so the log's words and the can't-start page both say it (Task 9.07).
	const copyHeld = "A copy of your data from before the upgrade is in the backups folder in HOPS's data folder"
	f := &store.UpgradeFailure{Kind: store.UpgradeFailConvert, What: "The upgrade stopped. " + copyHeld, BackupHolds: true,
		Release: "3.2.0", ToDo: "Please report it", Technical: "row 4"}
	page := refusedStart("/data", "/data/hops.db", upgradeFailed(f))
	if page.Msg != f.Plain() || !strings.Contains(logs.String(), "row 4") || len(page.Steps) != 1 || !strings.Contains(page.Msg, copyHeld) {
		t.Fatalf("failure: %+v", page)
	}
	if !strings.Contains(page.Lead, copyHeld) {
		t.Fatalf("the can't-start page: %q", page.Lead)
	}
	// A rejected upgrade (the HOPS the admin had before still opens the data) asks for a report: the page gives the
	// address (owner, 2026-12-08).
	if page := refusedStart("/data", "/data/hops.db", upgradeFailed(&store.UpgradeFailure{Kind: store.UpgradeFailConvert, What: "The upgrade stopped",
		ToDo: store.UpgradeRejectedToDo})); len(page.Steps) != 2 || !strings.Contains(page.Steps[1], plainerr.IssuesAddress) {
		t.Fatalf("convert: %+v", page)
	}
	other := upgradeFailed(errors.New("boom"))
	if !strings.Contains(logs.String(), "boom") {
		t.Fatalf("other: not logged: %s", logs.String())
	}
	// The can't-start page's one data-folder sentence (review M2; tenet 12).
	if got := other.Plain(); got != "HOPS couldn't check its data before starting, so it "+
		"didn't change anything. Start HOPS again to try once more. If it happens again, check that HOPS is allowed to use "+
		"its data folder and that the disk it is on is working" {
		t.Errorf("other's words: %q", got)
	}
}

// The one-time copy's fetch names what it can: not a picture's address, a picture that isn't there, a site's
// error.
func TestFetchOutsidePicture(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/gone.png":
			w.WriteHeader(http.StatusGone)
		case "/broken.png":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			_, _ = w.Write([]byte("bytes"))
		}
	}))
	defer srv.Close()
	reason := func(addr string) string {
		err := fetchOutsidePicture(context.Background(), addr, io.Discard)
		var ff *store.FetchFailed
		if errors.As(err, &ff) {
			return ff.Reason
		}
		if err != nil {
			return "error"
		}
		return ""
	}
	for addr, want := range map[string]string{srv.URL + "/ok.png": "", srv.URL + "/gone.png": "missing",
		srv.URL + "/broken.png": "site-error", "ftp://files.example.com/x.png": "not-picture"} {
		if got := reason(addr); got != want {
			t.Errorf("%s: %q, want %q", addr, got, want)
		}
	}
}

// Review 3.12 W10: the can't-start page says what to do once, as its step: a new install that couldn't be made, and
// any other failure to check the data, put their own step there, never beside a second "Restart HOPS".
func TestTheCantStartPageSaysWhatToDoOnce(t *testing.T) {
	newInstall := &store.UpgradeFailure{Kind: store.UpgradeFailNewInstall,
		What: "HOPS couldn't make its database for a new install, so nothing was made",
		ToDo: "Start HOPS again; if it keeps happening, check that HOPS is allowed to use its data folder and that the disk it is on is working"}
	for _, c := range []struct {
		name string
		err  error
		lead string
		step string
	}{
		{"a new install", newInstall, "HOPS can't start: HOPS couldn't make its database for a new install, so nothing was made.",
			"1. Stop HOPS the way you installed it (for a service on Linux: sudo systemctl stop hops; to start that service after that, type sudo systemctl start hops). Start HOPS again; if it " +
				"keeps happening, check that HOPS is allowed to use its data folder and that the disk it is on is working."},
		{"another failure", errors.New("boom"), "HOPS can't start: HOPS couldn't check its data before starting, so it didn't change anything.",
			"1. Stop HOPS the way you installed it (for a service on Linux: sudo systemctl stop hops; to start that service after that, type sudo systemctl start hops). Start HOPS again to try " +
				"once more. If it happens again, check that HOPS is allowed to use its data folder and that the disk it is on is working."},
	} {
		page := refusedStart("/data", "/data/hops.db", upgradeFailed(c.err))
		if page.Lead != c.lead || len(page.Steps) != 1 || page.Steps[0] != c.step {
			t.Errorf("%s: %q %q", c.name, page.Lead, page.Steps)
		}
	}
}
