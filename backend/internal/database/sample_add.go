package database

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/sampleplace"
)

// The 3.2 sample dashboards (owner, 2026-11-20): a fresh install starts with them, and the first
// start of 3.2 on data that already has a config adds them ONCE, beside what is there. This one-time
// add is the single allowed exception to "no v3→v3 migration code": it only adds dashboards; it
// never changes or removes one.
//
// It is remembered in once_markers (the table signout.go uses for its one-time 3.2 step): the row
// sampleAddedMarker is written, in the same transaction as the dashboards and the notice, when they
// are added, and a fresh install writes it when it seeds them. While the row is there nothing is
// added again, so a sample the admin deleted never comes back. If adding fails nothing is written
// (no row either), the caller shows the reason, and the next start tries again.
const sampleAddedMarker = "sample-3.2-added"

// SampleAddedNoticeID is the armed_notices id of the one-time notice that says the sample was added.
const SampleAddedNoticeID = "sample-3-2-added"

// sampleAddedText is the old storage's notice that the Sample was added: the same sentence as the new storage's.
func sampleAddedText(added []sampleplace.AddedDashboard) string {
	return "HOPS added " + sampleplace.SampleAddedWords(added, "") + "."
}

// SampleAdd is what AddSampleOnce did.
type SampleAdd struct {
	// Added is true when this start added the sample dashboards.
	Added bool
	// Names are the added dashboards' names, as stored (e.g. "Sample 3.2", or "Sample 3.2 (2)" when you already had
	// a dashboard of that name or at its address).
	Names []string
}

// AddSampleOnce adds the sample dashboards to the stored config once (see sampleAddedMarker). Run it
// at start, after the stored config is in this build's form. Nothing is done when it was done
// before. An error means nothing was written: the caller shows it, and the next start tries again.
func AddSampleOnce(db *sql.DB) (SampleAdd, error) {
	return addOrSettled(db, func() (SampleAdd, error) { return addSampleOnceTx(db) })
}

// addOrSettled runs try. If it fails but the marker is there now, another HOPS start on the same
// data (two at once: the loser's write fails as busy) added the sample meanwhile: that is not a
// failure, so nothing is reported (never a false warning). Otherwise its error stands.
func addOrSettled(db *sql.DB, try func() (SampleAdd, error)) (SampleAdd, error) {
	res, err := try()
	if err == nil {
		return res, nil
	}
	var state string
	if db.QueryRow("SELECT state FROM once_markers WHERE name = ?", sampleAddedMarker).Scan(&state) == nil {
		return SampleAdd{}, nil
	}
	return SampleAdd{}, err
}

func addSampleOnceTx(db *sql.DB) (SampleAdd, error) {
	tx, err := db.Begin()
	if err != nil {
		return SampleAdd{}, fmt.Errorf("couldn't start: %w", err)
	}
	defer tx.Rollback() // #nosec G104 -- no-op after Commit; on an error path the primary error is returned
	var state string
	switch err := tx.QueryRow("SELECT state FROM once_markers WHERE name = ?", sampleAddedMarker).Scan(&state); {
	case err == nil:
		return SampleAdd{}, nil // added before (or a fresh install): never again
	case !errors.Is(err, sql.ErrNoRows):
		return SampleAdd{}, fmt.Errorf("couldn't read whether it was added before: %w", err)
	}
	doc, err := configdoc.Load(tx)
	if err != nil {
		return SampleAdd{}, fmt.Errorf("couldn't read your dashboards: %w", err)
	}
	had, _ := doc["dashboards"].([]any)
	before := len(had)
	names, err := AddSampleDashboards(doc)
	if err != nil {
		return SampleAdd{}, err
	}
	sample, err := sampleplace.SampleDoc()
	if err != nil {
		return SampleAdd{}, err
	}
	all, _ := doc["dashboards"].([]any)
	shipped, _ := sample["dashboards"].([]any)
	var added []sampleplace.AddedDashboard
	for i, x := range all[before:] { // addSampleDashboards appended them in the Sample's order
		d, _ := x.(configdoc.Obj)
		var usual string
		if i < len(shipped) {
			s, _ := shipped[i].(configdoc.Obj)
			usual, _ = s["name"].(string)
		}
		admin, _ := d["adminOnly"].(bool)
		added = append(added, sampleplace.AddedDashboard{Name: names[i], Usual: usual, AdminOnly: admin})
	}
	if err := configdoc.Save(tx, doc); err != nil {
		return SampleAdd{}, fmt.Errorf("couldn't save the dashboards: %w", err)
	}
	if _, err := tx.Exec("INSERT OR REPLACE INTO once_markers (name, state, updated_at) VALUES (?, 'done', "+hopstime.SQLNow+")", sampleAddedMarker); err != nil {
		return SampleAdd{}, fmt.Errorf("couldn't record that it was added: %w", err)
	}
	if _, err := tx.Exec("INSERT OR REPLACE INTO armed_notices (id, text) VALUES (?, ?)", SampleAddedNoticeID, sampleAddedText(added)); err != nil {
		return SampleAdd{}, fmt.Errorf("couldn't save its notice: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return SampleAdd{}, fmt.Errorf("couldn't save the dashboards: %w", err)
	}
	return SampleAdd{Added: true, Names: names}, nil
}

// markSampleAdded records, in a fresh install's seeding or a factory reset, that the sample is there.
func markSampleAdded(e configdoc.Execer) error {
	_, err := e.Exec("INSERT OR REPLACE INTO once_markers (name, state, updated_at) VALUES (?, 'done', "+hopstime.SQLNow+")", sampleAddedMarker)
	return err
}

// AddSampleDashboards appends the built-in sample's dashboards to doc as the one-time add does
// (addSampleDashboards) and returns their names. Nothing is saved.
func AddSampleDashboards(doc configdoc.Obj) ([]string, error) {
	sample, err := sampleplace.SampleDoc()
	if err != nil {
		return nil, err
	}
	return addSampleDashboards(doc, sample)
}

// addSampleDashboards appends a copy of every dashboard of sample to doc, after its own, and
// returns their names. Nothing in doc is changed but its dashboards list growing; the names, addresses and
// ids are placed by PlaceSample (the one rule, which the new storage's one-time add uses too), and their
// revisions are raised past doc's highest.
//
// The result is verified as a save is (ids unique across the document, each dashboard well-formed).
func addSampleDashboards(doc, sample configdoc.Obj) ([]string, error) {
	have, _ := doc["dashboards"].([]any)
	taken := sampleplace.NewSampleTaken()
	for _, x := range have {
		d, _ := x.(configdoc.Obj)
		n, _ := d["name"].(string)
		p, _ := d["path"].(string)
		taken.AddDashboard(n, p)
		if o, ok := d["order"].(float64); ok && o > taken.Order {
			taken.Order = o
		}
	}
	sampleplace.CollectIDs(configdoc.Obj{"dashboards": have}, taken.IDs)
	floor := configdoc.HighestRevision(doc)
	added, out, err := sampleplace.PlaceSample(sample, taken)
	if err != nil {
		return nil, err
	}
	configdoc.RaiseRevisions(configdoc.Obj{"dashboards": added}, floor)
	doc["dashboards"] = append(have, added...)
	if err := configdoc.VerifyIDs(doc); err != nil {
		return nil, fmt.Errorf("the dashboards would not fit: %w", err)
	}
	for _, x := range added {
		if err := configdoc.VerifyDashboard(x.(configdoc.Obj)); err != nil {
			return nil, err
		}
	}
	return out, nil
}
