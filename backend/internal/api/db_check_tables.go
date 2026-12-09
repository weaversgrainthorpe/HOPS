package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The database check on the new tables (phase 3.6d): Settings › Database's Check database, the check at every
// start, and the quick check again after a change while problems are on record, all through the one runner of the
// store's database (store.DatabaseChecks). The answer keeps the page's shape (database.CheckStatus).

// dbChecks is the database check of the new tables (nil before SetStore).
func (r *Router) dbChecks() *store.DatabaseChecks {
	if r.backups == nil {
		return nil
	}
	return r.backups.Checks()
}

// healthUnreadText: the database's record of damage couldn't be read, so the page can't say whether it is damaged.
const healthUnreadText = "HOPS couldn't read its record of whether its database was found damaged, so Settings › " +
	"Database can't show the check. Reload the page; if it keeps happening, restart HOPS from Settings › Global settings."

// handleDatabaseCheckTables serves /api/backups/check: GET is the last check and the one running now; POST starts
// Check database (the full check, with every backup's file), unless a check is already running, which the answer
// says.
func (r *Router) handleDatabaseCheckTables(w http.ResponseWriter, req *http.Request) {
	c := r.dbChecks()
	if c == nil {
		writeJSONError(w, "HOPS has no database to check. Restart HOPS from Settings › Global settings.", http.StatusServiceUnavailable)
		return
	}
	switch req.Method {
	case http.MethodGet:
		st, err := c.Status(req.Context())
		if err != nil {
			logRaw("database check: couldn't read the database's health", err)
			writeJSONError(w, healthUnreadText, http.StatusInternalServerError)
			return
		}
		writeJSON(w, st)
	case http.MethodPost:
		started, _ := c.Start(true, database.CheckByButton)
		st, err := c.Status(req.Context())
		if err != nil {
			logRaw("database check: couldn't read the database's health", err)
			writeJSONError(w, healthUnreadText, http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]interface{}{"started": started, "status": st})
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// startTablesCheck runs the check at start on the new tables: the quick check, or the full one while damage only
// the full check can see is on record (a quick one would pass and say nothing). It waits up to startCheckWait, then
// carries on while HOPS serves; its notice comes when it is done. An upgrade at start that failed leaves nothing in
// this version's form, so the check says that, part by part.
func (r *Router) startTablesCheck() <-chan struct{} {
	c := r.dbChecks()
	if c == nil {
		return nil
	}
	c.SetNotUpgraded(r.upgrade.Failed)
	_, done := c.Start(c.StartNeedsFull(context.Background()), database.CheckAtStart)
	return done
}

// waitStartCheck waits for the start check up to startCheckWait (the rule: no more than ~2 s on a Pi Zero).
func waitStartCheck(done <-chan struct{}) {
	if done == nil {
		return
	}
	select {
	case <-done:
	case <-time.After(startCheckWait):
		slog.Info("the database check started with HOPS is still running; HOPS starts serving meanwhile", "component", "backup")
	}
}

// reportOrWaitStartCheck: when this start made a report (it upgraded the data, or applied a restore), the check at
// start is waited for to its end and what it found is lines of that report (R29-4: never a notice of its own beside
// it), and its notices then leave that result to the report; otherwise the check is waited for up to startCheckWait,
// and its notices say what it found. A report the lines couldn't be added to leaves them to the notices (never
// lost).
func (r *Router) reportOrWaitStartCheck(done <-chan struct{}) {
	if done == nil {
		return
	}
	if !r.thisStartReported() {
		waitStartCheck(done)
		return
	}
	<-done
	last := r.dbChecks().Last()
	if last == nil || last.Trigger != database.CheckAtStart {
		return
	}
	ok, err := store.ReportStartCheck(context.Background(), r.storeDB, store.StartCheckItems(*last))
	if err != nil {
		logRaw("reports: couldn't add what the check at start found to this start's report; its notices say it", err)
		return
	}
	if ok {
		r.reportedCheckAt = last.CheckedAt
	}
}

// thisStartReported: a report has no file yet, so it is this start's (writeReports writes it next).
func (r *Router) thisStartReported() bool {
	stored, err := store.ListNotices(context.Background(), r.storeDB)
	if err != nil {
		logRaw("reports: couldn't read the notices to find this start's report", err) // the page says notices are unreadable
		return false
	}
	for _, n := range stored {
		if n.Report && n.ReportFile == "" {
			return true
		}
	}
	return false
}

// recheckTablesAfterChange starts the quick check again after a change to the tables went ahead, while the last
// check found problems in your saved data: the change may have put the last one right, and its notice then goes. It
// never holds up the change's answer (review 3.6d D4): the check runs in the background, one at a time (the runner's
// own rule), and says what it finds as every check does (its notices, Settings › Database, Settings › Backups),
// including that it couldn't check. A check already running may have read the data before the change, so the quick
// check starts again once that one ends.
func (r *Router) recheckTablesAfterChange() {
	c := r.dbChecks()
	if c == nil || !c.HasDataProblems() {
		return
	}
	if started, done := c.Start(false, database.CheckAfterSave); !started {
		go func() {
			<-done
			c.Start(false, database.CheckAfterSave)
		}()
	}
}

// healthProblems are what the database check on the new tables has on record, as the problems Settings › Backups
// and the notices have always shown, in their kinds: the damage (the database's health, or found and not
// recorded), the problems in your saved data, and what the latest check couldn't check. While the database is
// damaged, the problems in your saved data are not said apart (the red notice says the check's list is on
// Settings › Database, and that HOPS makes no new backups). unread: the database's health couldn't be read, so
// whether it is damaged can't be said (its own notice; never "not damaged").
func (r *Router) healthProblems(ctx context.Context) (ps []store.BackupProblem, unread bool) {
	c := r.dbChecks()
	if c == nil {
		return nil, false
	}
	st, err := c.Status(ctx)
	if err != nil {
		logRaw("notices: couldn't read the database's health", err)
		unread = true
	}
	f := c.Facts()
	if d := st.Damaged; d != nil {
		ps = append(ps, store.BackupProblem{Kind: database.ProblemDatabaseDamaged, At: d.Since, Reason: d.Reason})
	} else if f.Problems > 0 && !unread && !f.ProblemsAt.Equal(r.reportedCheckAt) {
		ps = append(ps, store.BackupProblem{Kind: database.ProblemDatabaseProblems, Trigger: f.ProblemsTrigger,
			At: hopstime.Stamp(f.ProblemsAt), Count: f.Problems, Reason: counted.Words(f.Problems, "problem", "problems")})
	}
	if len(f.Unchecked) > 0 && !f.UncheckedAt.Equal(r.reportedCheckAt) { // this start's report says it, or a notice does
		ps = append(ps, store.BackupProblem{Kind: database.ProblemDatabaseUnchecked, Trigger: f.UncheckedTrigger,
			At: hopstime.Stamp(f.UncheckedAt), Reason: strings.Join(f.Unchecked, "; "), FileUnchecked: f.FileUnchecked})
	}
	return ps, unread
}

// healthUnreadNotice is said while the database's health can't be read (never "not damaged").
func healthUnreadNotice() notice {
	return notice{ID: "database-health-unread", Level: "warning", Sticky: true, Link: databasePageLink,
		Text: "HOPS couldn't read its record of whether its database was found damaged, so it can't say whether it is. " +
			"Reload the page; if it keeps happening, restart HOPS from Settings › Global settings."}
}
