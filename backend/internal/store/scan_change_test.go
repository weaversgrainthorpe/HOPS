package store

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// Phase 3.7b step b8: one change to a result of the latest scan (PATCH /api/discovery/scan/results/{id}), all or
// nothing, answered as the row now reads; and the name an Added row's tile has, as typed.

func TestAChangeToAResultIsAllOrNothingAndAnswersTheRow(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	run := startNetwork(t, db)
	id, err := AddResult(ctx, db, run, NewResult{Host: "192.168.1.10", Port: 80, URL: "http://192.168.1.10/",
		Detector: "core/plex", Confidence: "high", Name: "Plex", PageIconURL: "http://192.168.1.10/favicon.ico"})
	must(t, err)

	// Every part at once, and the answer is the row as ReadScan reads it.
	ticked, media := "ticked", "media"
	on := true
	edits := Edits{Name: "Films", Icon: PageIcon, OpenMode: "sametab", AwayURL: "https://films.example.com/",
		StatusCheck: &on, CheckTimeoutSeconds: 120, CheckMustContain: "Plex", UpCodes: []CodeRange{{200, 299}, {401, 401}},
		Edited: true}
	var checked *ShownResult
	got, err := ChangeResult(ctx, db, id, ResultChange{Choice: &ticked, Category: &media, Edits: &edits},
		func(r ShownResult) error { checked = &r; return nil })
	must(t, err)
	if got.Choice != "ticked" || got.Category != "media" || got.Edits.Name != "Films" || got.Edits.Icon != PageIcon ||
		got.Edits.CheckTimeoutSeconds != 120 || len(got.Edits.UpCodes) != 2 || !got.Edits.Edited {
		t.Fatalf("answered %+v", got)
	}
	if checked == nil || checked.Edits.Name != "Films" || checked.Edits.AwayURL != "https://films.example.com/" {
		t.Fatalf("the check was given %+v, want the row with its new edits", checked)
	}
	read, err := ReadScan(ctx, db)
	must(t, err)
	if r := read.Results[0]; r.Choice != got.Choice || r.Category != got.Category || r.Edits.Name != got.Edits.Name {
		t.Fatalf("read %+v, answered %+v", r, got)
	}

	// The check refuses: nothing of the change is kept, and its error is answered as it is.
	ignored, other := "ignored", ""
	refused := errors.New("the tile is refused")
	again := Edits{Name: "Something else"}
	if _, err := ChangeResult(ctx, db, id, ResultChange{Choice: &ignored, Category: &other, Edits: &again},
		func(ShownResult) error { return refused }); err != refused {
		t.Fatalf("a refused check: %v, want its own error", err)
	}
	// A part the store refuses (a category that isn't there): nothing else is kept either.
	gone := "yours:999"
	if _, err := ChangeResult(ctx, db, id, ResultChange{Choice: &ignored, Category: &gone}, nil); err == nil {
		t.Fatal("a category that isn't there went through")
	} else {
		var r *Refused
		if !errors.As(err, &r) {
			t.Fatalf("a category that isn't there: %v, want a refusal", err)
		}
		plainWords(t, r.Plain())
	}
	read, err = ReadScan(ctx, db)
	must(t, err)
	if r := read.Results[0]; r.Choice != "ticked" || r.Category != "media" || r.Edits.Name != "Films" {
		t.Fatalf("after refused changes: %+v", r)
	}

	// The check is only for a change with edits: ticking alone never builds the tile.
	if _, err := ChangeResult(ctx, db, id, ResultChange{Choice: &ignored},
		func(ShownResult) error { return refused }); err != nil {
		t.Fatalf("a tick: %v", err)
	}

	// A status code listed twice is refused in the store's words, never a failed write.
	twice := Edits{UpCodes: []CodeRange{{200, 200}, {200, 299}}}
	var r *Refused
	if _, err := ChangeResult(ctx, db, id, ResultChange{Edits: &twice}, nil); !errors.As(err, &r) ||
		!strings.Contains(r.Plain(), "the same code twice") {
		t.Fatalf("codes twice: %v", err)
	}

	// A result that isn't there.
	if _, err := ChangeResult(ctx, db, id+100, ResultChange{Choice: &ticked}, nil); !errors.Is(err, ErrResultGone) {
		t.Fatalf("a result not there: %v", err)
	}
}

// R3.3 Q3: a saved Edit… icon can never point into the icon library of before HOPS's new storage
// ("/icons/<file>"): it is refused in plain words and nothing is kept.
func TestAResultsEditIconCantPointIntoTheOldLibrary(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	run := startNetwork(t, db)
	id, err := AddResult(ctx, db, run, NewResult{Host: "192.168.1.10", Port: 80, URL: "http://192.168.1.10/",
		Detector: "core/plex", Confidence: "high", Name: "Plex"})
	must(t, err)
	for _, icon := range []string{"/icons/plex.png", "/icons/user-12.svg", "icons/plex.png"} {
		e := Edits{Name: "Films", Icon: icon}
		_, err := ChangeResult(ctx, db, id, ResultChange{Edits: &e}, nil)
		var r *Refused
		if !errors.As(err, &r) || !strings.Contains(r.Plain(), "isn't one HOPS has or one of yours") {
			t.Fatalf("%s: %v, want the icon refused", icon, err)
		}
		plainWords(t, r.Plain())
		if strings.Contains(r.Plain(), icon) {
			t.Errorf("%s: the words show the stored value: %q", icon, r.Plain())
		}
	}
	read, err := ReadScan(ctx, db)
	must(t, err)
	if e := read.Results[0].Edits; e.Name != "" || e.Icon != "" {
		t.Fatalf("a refused icon kept the edits: %+v", e)
	}
}

// An Added result is read-only, and its refusal names its tile as typed in Edit… (else HOPS's name, else its
// address), with the address it has; SetResultDomain's answer names it the same way.
func TestAnAddedResultIsNamedAsItsTile(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	run := startNetwork(t, db)
	add := func(host, name string) int64 {
		id, err := AddResult(ctx, db, run, NewResult{Host: host, Port: 443, URL: "https://" + host + ".example.lan/",
			Detector: "core/plex", Confidence: "high", Name: name,
			Domain: &DomainCheck{Outcome: "same", URL: "https://" + host + ".example.lan/", AddressURL: "http://" + host + "/"}})
		must(t, err)
		return id
	}
	typed, named, bare := add("pi", "Pi-hole"), add("nas", "NAS"), add("cam", "Camera")
	must(t, SetResultEdits(ctx, db, typed, Edits{Name: "Shelf Pi", URL: "https://pi.example.lan/admin/"}))
	mustExec(t, db, `UPDATE scan_results SET name = '' WHERE id = ?`, bare)
	mustExec(t, db, `INSERT INTO dashboards (id, name, path, position, revision) VALUES ('d1', 'Home', '/home', 0, 1);
INSERT INTO tabs (id, dashboard_id, position, name) VALUES ('t1', 'd1', 0, 'Main');
INSERT INTO items (id, kind, tab_id, position, x, y, name) VALUES ('l1', 'link', 't1', 0, 0, 0, 'a'), ('l2', 'link', 't1', 1, 6, 0, 'b'),
  ('l3', 'link', 't1', 2, 12, 0, 'c');
INSERT INTO link_tiles (item_id, url) VALUES ('l1', 'https://pi.example.lan/admin/'), ('l2', 'https://nas.example.lan/'),
  ('l3', 'https://cam.example.lan/');`)
	for _, c := range []struct {
		id         int64
		host, want string
		address    string
	}{{typed, "pi", "Shelf Pi", "https://pi.example.lan/admin/"}, {named, "nas", "NAS", "https://nas.example.lan/"},
		{bare, "cam", "cam", "https://cam.example.lan/"}} {
		ticked := "ticked"
		_, err := ChangeResult(ctx, db, c.id, ResultChange{Choice: &ticked}, nil)
		var a *ResultAdded
		if !errors.As(err, &a) || a.Name != c.want || a.URL != c.address {
			t.Errorf("%s: %v (%+v), want Added named %q at %s", c.host, err, a, c.want, c.address)
		} else {
			plainWords(t, a.Plain())
		}
		dc := DomainCheck{Outcome: "shared", URL: "https://" + c.host + ".example.lan/", AddressURL: "http://" + c.host + "/"}
		changed, tile, err := SetResultDomain(ctx, db, run, c.id, "http://"+c.host+"/", dc)
		must(t, err)
		if changed || tile != c.want {
			t.Errorf("%s: domain answer changed %v, tile %q; want left as it is, named %q", c.host, changed, tile, c.want)
		}
	}
}

// N7 (review 3.7b): a change reads its one row (twice, inside its write), never the whole scan, and that row is
// exactly the row ReadScan reads: its child rows, Edit…'s changes and the gateway's words included; a row not there
// is ErrResultGone.
func TestReadResultIsTheRowReadScanReads(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	run := startNetwork(t, db)
	first := fillScan(t, db, run)
	gwRow, err := AddResult(ctx, db, run, NewResult{Host: "192.168.1.1", Port: 80, URL: "http://192.168.1.1/",
		Detector: "core/plex", Confidence: "high", Name: "Router", Paths: []ResultPath{{URL: "http://192.168.1.1/admin"}},
		Behind: []string{"192.168.1.1:8443"}})
	must(t, err)
	bare, err := AddResult(ctx, db, run, NewResult{Host: "192.168.1.12", Port: 80, URL: "http://192.168.1.12/",
		Detector: "core/plex", Confidence: "high", Name: "Bare"})
	must(t, err)
	all, err := ReadScan(ctx, db)
	must(t, err)
	if len(all.Results) != 3 {
		t.Fatalf("the scan holds %d results, want 3", len(all.Results))
	}
	for _, want := range all.Results {
		got, err := readResult(ctx, db, want.ID)
		must(t, err)
		if !reflect.DeepEqual(*got, want) {
			t.Errorf("result %d:\n got %+v\nwant %+v", want.ID, *got, want)
		}
	}
	if r, _ := readResult(ctx, db, gwRow); r == nil || r.GatewayNote == "" || len(r.Paths) != 1 || len(r.Behind) != 1 {
		t.Errorf("the gateway's row: %+v", r)
	}
	if r, _ := readResult(ctx, db, first); r == nil || len(r.Edits.UpCodes) != 1 {
		t.Errorf("the edited row: %+v", r)
	}
	if r, _ := readResult(ctx, db, bare); r == nil || r.Paths == nil || r.Behind == nil || r.Edits.UpCodes == nil {
		t.Errorf("a row with no child rows has its lists as lists: %+v", r)
	}
	if _, err := readResult(ctx, db, bare+100); !errors.Is(err, ErrResultGone) {
		t.Errorf("a row not there: %v, want ErrResultGone", err)
	}
}
