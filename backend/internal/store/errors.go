package store

import (
	"errors"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"strings"
)

// The store's errors (R2, R4): each has a plain part, written for the admin, and a technical part,
// kept apart so a screen never shows the technical part by mistake. The screen shows Plain(); Detail()
// goes behind Details or into the log. Error() is for logs and tests only.
//
//   - *Refusal: the dashboard breaks a rule (the model's or the database's); nothing was changed.
//   - *StaleError: another save came first; nothing was changed.
//   - *Failure: anything else that went wrong (the database couldn't be read or written); nothing was
//     changed. It wraps the cause.
//   - ErrNoDashboard: there is no such dashboard (a *Failure wraps it when a save finds it gone).

// ErrNoDashboard: no dashboard has that id.
var ErrNoDashboard = errors.New("that dashboard isn't there; it may have been deleted")

// Problem is one reason a dashboard is refused: which thing, and which rule, in plain words, and the
// technical detail apart.
type Problem struct {
	Where  string // e.g. the tile "Plex" on the "Home" tab
	Rule   string // e.g. its size isn't one HOPS knows; choose another
	Detail string // e.g. items.size: one of small, smallplus, medium, mediumplus, large
	// item and tab: the tile or folder (by id) the problem is about, else the tab; "" for the dashboard itself. Check
	// database places its finding there (dashboard › tab › folders); a refusal's words already name it.
	item, tab string
}

// Refusal is a dashboard the model or the database refused, with every reason found.
type Refusal struct {
	Problems []Problem
	// start opens the plain words when the refusal is a change's of several dashboards (SaveDashboards); empty:
	// one dashboard's save (refusedStart).
	start string
	// whole: the plain words in full, when the refusal has its own (addressRefused: as the save has always said it).
	whole string
	// end closes the plain words with what to do, when the reasons' own steps aren't all of it (a Duplicate's: fix
	// the dashboard duplicated, then duplicate it again).
	end string
}

// refusedStart opens every refusal's plain words.
const refusedStart = "couldn't save the dashboard, nothing was changed: "

// Plain is the refusal for the admin: each thing and its rule.
func (r *Refusal) Plain() string {
	if r.whole != "" {
		return r.whole
	}
	parts := make([]string, len(r.Problems))
	for i, p := range r.Problems {
		parts[i] = p.Rule // no Where: the start already names it (a Duplicate's dashboard)
		if p.Where != "" {
			parts[i] = p.Where + ": " + p.Rule
		}
	}
	start := r.start
	if start == "" {
		start = refusedStart
	}
	return start + strings.Join(parts, "; ") + r.end
}

// Detail is the technical side of each reason, for Details and the log.
func (r *Refusal) Detail() string {
	var parts []string
	for _, p := range r.Problems {
		if p.Detail != "" {
			parts = append(parts, p.Detail)
		}
	}
	return strings.Join(parts, "; ")
}

// Error is the plain part only, so the database's own words can't leak through it.
func (r *Refusal) Error() string { return r.Plain() }

// Failure is something that went wrong that isn't a rule: reading or writing the database failed.
type Failure struct {
	What      string // plain: what couldn't be done and what to do
	Technical string // which step, and the cause's own words: Detail()
	Err       error
}

// errFaultInHOPS marks a failure whose cause is a fault in HOPS's own code, not the disk, the data folder or anything
// the admin did (review 3.6e fixes G5): its words never send the admin to the data folder.
var errFaultInHOPS = errors.New("a fault in HOPS")

// faultInHOPS is the one way a fault in HOPS is said (as on Settings and every save's refusal).
const faultInHOPS = plainerr.FaultInHOPS

// failure is a Failure for what (plain), at step (technical), caused by err.
func failure(what, step string, err error) *Failure {
	d := step
	if err != nil {
		d += ": " + err.Error()
	}
	// The data folder's what-to-do says the room advice only when the cause is a full disk (dispatch 3.6e item 6).
	return &Failure{What: plainerr.RoomWhenFull(what, err), Technical: d, Err: err}
}

// The plain words of the two failures.
const (
	saveFailed = "couldn't save the dashboard, nothing was changed. Try again; if it keeps happening, restart HOPS " +
		"from Settings › Global settings"
	// builtInListsFailed: HOPS couldn't read its own built-in icons, so it couldn't check a save's icons.
	builtInListsFailed = "couldn't save the dashboard, nothing was changed: HOPS couldn't read its own built-in icons " +
		"to check them. Restart HOPS from Settings › Global settings; if it keeps happening, reinstall this release"
	readFailed = "couldn't read the dashboard. Reload the page; if it keeps happening, restart HOPS from " +
		"Settings › Global settings"
)

// Plain is the failure for the admin; Error is the same plain words only, like a Refusal's and a
// StaleError's, so the cause's own text can't reach a screen through it; Detail has the technical part.
func (f *Failure) Plain() string  { return f.What }
func (f *Failure) Error() string  { return f.What }
func (f *Failure) Detail() string { return f.Technical }
func (f *Failure) Unwrap() error  { return f.Err }

// Plain words and detail of a stale save.
func (e *StaleError) Plain() string {
	return refusedStart + "another save came first. Reload the page to get the latest, then make your changes again"
}
