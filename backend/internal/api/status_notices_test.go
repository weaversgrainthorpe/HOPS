package api

import (
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/status"
)

// The saving and paused notices' words in full: how much it matters (the status dots), what it means for them, and
// what to do and where.
const (
	statusSaveFailedWant = "Status dots may be out of date: since {when} HOPS couldn't save its status checks, so " +
		"tiles keep showing their earlier results; HOPS tries again at every check and this notice goes once a save " +
		"works, but if it stays, restart HOPS from Settings › Global settings, and " + plainerr.IfItKeepsHappening + "."
	statusPausedWant = "Status dots aren't being updated: since {when} HOPS couldn't read your dashboards to check " +
		"their tiles, so the dots keep their last results; HOPS tries again at every check and this notice goes once " +
		"it can read them, but if it stays, restart HOPS from Settings › Global settings, and " +
		plainerr.IfItKeepsHappening + "."
)

func TestStatusNotices(t *testing.T) {
	t0 := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	five := 5 * time.Minute
	cases := []struct {
		name string
		h    status.Health
		now  time.Time
		want []string // the notice ids, then a phrase each must contain
	}{
		{"all well", status.Health{Took: time.Minute, Interval: five, Total: 10, Done: 10}, t0, nil},
		{"a long pass in progress", status.Health{Running: true, Started: t0, Total: 1129, Done: 412, Interval: five}, t0.Add(12 * time.Minute),
			[]string{"status-checks-behind", "Checking 1,129 tiles has taken 12 minutes so far (412 done), longer than the check interval (5 minutes)"}},
		{"the last pass was slow", status.Health{Took: 22 * time.Minute, Total: 1129, Done: 1129, Interval: five}, t0,
			[]string{"status-checks-behind", "took 22 minutes for 1,129 tiles"}},
		// One shared wording for lengths of time (owner, 2026-11-28): largest units first, never rounded up.
		{"a slow pass said in the shared words", status.Health{Took: 6*time.Minute + 30*time.Second, Total: 40, Done: 40, Interval: five}, t0,
			[]string{"status-checks-behind", "took 6 minutes 30 seconds for 40 tiles"}},
		{"saving failed", status.Health{SaveError: "database is locked", SaveErrorAt: t0, Took: time.Second, Interval: five}, t0,
			[]string{"status-save-failed", statusSaveFailedWant}},
		{"the dashboards couldn't be read (Task 162 M3)", status.Health{LoadError: "the database is locked", LoadErrorAt: t0, Took: time.Second, Interval: five}, t0,
			[]string{"status-checks-paused", statusPausedWant}},
	}
	for _, c := range cases {
		r := &Router{}
		if got := r.statusNotices(c.now); got != nil {
			t.Fatalf("%s: notices without a checker: %v", c.name, got)
		}
		h := c.h
		r.SetStatusHealth(func() status.Health { return h })
		got := r.statusNotices(c.now)
		if len(c.want) == 0 {
			if len(got) != 0 {
				t.Errorf("%s: unexpected notices %v", c.name, got)
			}
			continue
		}
		if len(got) != 1 || got[0].ID != c.want[0] || !strings.Contains(got[0].Text, c.want[1]) || !got[0].Sticky || got[0].Level != "warning" {
			t.Errorf("%s: got %+v", c.name, got)
		}
		// Batch-3 review (phase 3.10 b4b): the saving and paused notices are one sentence of their own, from the
		// reader's side; the store's sentence and the raw cause go only to the log.
		if len(got) == 1 && (c.h.SaveError != "" || c.h.LoadError != "") {
			if got[0].Text != c.want[1] {
				t.Errorf("%s: text %q, want %q", c.name, got[0].Text, c.want[1])
			}
			if strings.Contains(got[0].Text, "locked") || strings.Count(got[0].Text, ". ") > 0 {
				t.Errorf("%s: the text carries the cause or more than one sentence: %q", c.name, got[0].Text)
			}
		}
	}
}

// Task 162 Q3: while the startup migration has failed, "Status checks are paused" is not added
// (the migration failure is already shown and explains it).
func TestStatusNotices_PausedHiddenWhileMigrationFailed(t *testing.T) {
	t0 := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	h := status.Health{LoadError: "the stored dashboards can't be read", LoadErrorAt: t0, Took: time.Second, Interval: 5 * time.Minute}
	r := &Router{}
	r.SetStatusHealth(func() status.Health { return h })
	if got := r.statusNotices(t0); len(got) != 1 || got[0].ID != "status-checks-paused" {
		t.Fatalf("migration fine: got %+v", got)
	}
	r.migration.Failed = true
	for _, n := range r.statusNotices(t0) {
		if n.ID == "status-checks-paused" {
			t.Fatalf("migration failed: the paused notice must stay away: %+v", n)
		}
	}
}
