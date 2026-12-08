package store

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
)

// Fix round 22 (owner, 2026-12-08, on the upgrade's Show the list, whose lines each had a Details block: "lets drop
// the technical details - they add no value to admin"): a line of a list of what changed is the reader's sentence
// alone, with no Details and no pointer to one. Nothing is lost: each line's technical side is written to HOPS's
// log, once, when the change is made.

// Every line the code words (one per kind and variant, and the merged forms) has no Details and never names one.
func TestListLinesHaveNoDetails(t *testing.T) {
	var groups [][]Change
	for _, l := range everyLine {
		c := l.c
		c.ID = "t-" + l.name // an inner reference, as a real line has: never in the line, never sent
		groups = append(groups, []Change{c})
	}
	for _, m := range everyMergedLine {
		groups = append(groups, m.cs)
	}
	for _, cs := range groups {
		for _, it := range alikeAsOne(cs) {
			if it.Detail != "" {
				t.Errorf("%q carries Details: %q", it.Words, it.Detail)
			}
			if strings.Contains(it.Words, "Details") {
				t.Errorf("a line points at a Details that isn't shown: %q", it.Words)
			}
		}
	}
}

// logRecords captures slog's records (as JSON) for the test.
func logRecords(t *testing.T) func() []map[string]any {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return func() []map[string]any {
		var out []map[string]any
		for _, l := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
			var r map[string]any
			if l != "" && json.Unmarshal([]byte(l), &r) == nil {
				out = append(out, r)
			}
		}
		return out
	}
}

// The upgrade writes each line of its list to HOPS's log once, with its technical side (what Details showed), when
// it makes the change: the screen drops Details, the log keeps them.
func TestEachListedLineIsLoggedWithItsDetail(t *testing.T) {
	shortBudget(t)
	records := logRecords(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v3_showcase_export.json")
	in.mustUpgrade()
	stored, err := readChanges(t.Context(), in.db)
	if err != nil {
		t.Fatal(err)
	}
	var listed []Change
	for _, cs := range stored {
		listed = append(listed, cs...)
	}
	if len(listed) == 0 {
		t.Fatal("the upgrade listed nothing: the check would pass on anything")
	}
	logged := map[string]int{}
	n := 0
	for _, r := range records() {
		if r["msg"] != listedLineLog {
			continue
		}
		n++
		if r["component"] != "upgrade" || r["list"] != upgradeListName {
			t.Errorf("logged as component %v, list %v: want upgrade, %q", r["component"], r["list"], upgradeListName)
		}
		line, _ := r["line"].(string)
		detail, _ := r["detail"].(string)
		logged[line+"\x00"+detail]++
	}
	if n != len(listed) {
		t.Errorf("%d lines logged, %d listed: each line is logged once", n, len(listed))
	}
	withDetail := 0
	for _, c := range listed {
		if c.Detail() != "" {
			withDetail++
		}
		if logged[c.Words()+"\x00"+c.Detail()] == 0 {
			t.Errorf("not in the log: %q (%q)", c.Words(), c.Detail())
		}
	}
	if withDetail == 0 {
		t.Fatal("no listed line has a technical side: the check would pass on anything")
	}
}

// A restore's list of pictures it found missing shows each icon or background by its name alone; the file's name
// (and why one couldn't be looked for) is written to HOPS's log, once, when the restore is in place.
func TestAMissingPicturesLinesFileIsLogged(t *testing.T) {
	records := logRecords(t)
	dir := t.TempDir()
	newCarryFilesIn(t, dir)
	applied, err := ApplyRestore(t.Context(), dir, "3.2.0", unreached) // logged once the restore is in place (r23)
	if err != nil || applied.Carry == nil {
		t.Fatalf("ApplyRestore: %+v, %v", applied, err)
	}
	res := applied.Carry
	if len(res.MissingPictures) != 1 {
		t.Fatalf("missing %v: the check would pass on anything", res.MissingPictures)
	}
	n := 0
	for _, r := range records() {
		// Round 30: the icon nothing used is removed with its missing picture, a line of the restore's listing in the
		// upgrade's words, logged with its technical side (the file).
		line, _ := r["line"].(string)
		if r["msg"] == listedLineLog && strings.HasPrefix(line, `Icons: your icon "Gone icon" had lost its picture`) {
			n++
			if d, _ := r["detail"].(string); !strings.Contains(d, res.MissingPictures[0]) {
				t.Errorf("logged %v, want the file %s", r["detail"], res.MissingPictures[0])
			}
		}
	}
	if n != 1 {
		t.Errorf("the missing picture's line is logged %d times, want once", n)
	}
}
