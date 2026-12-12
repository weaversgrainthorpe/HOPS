package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Detectors as rows (design §2.11; plan phase 1.7). A built-in detector is read from the running HOPS; the
// database holds a thin row for one that a result points at (decision 2) or that you switched off without
// changing it (its key, Off: review F1 (a), owner 2026-12-12 "off really means off"), the whole of one you changed with
// the built-in it came from and that built-in's fingerprint (decision 9: "Stored whole, marked"), and yours.
// Their ports and their nine rule lists are rows (today eleven JSON columns).
//
// Wired since phase 3.7b (b12): Settings › Discovery › Detectors and every scan read and write detectors here; the
// old user_detectors table is read only when old data is upgraded (oldtables). Checking a detector's patterns and signatures (discovery's ValidateDetector) stays the caller's job; this file keeps
// what the database holds right.
//
// Keep rule: yours are capped at maxDetectorsOfYours; changed built-ins are bounded by HOPS's own list; a
// thin row goes when nothing uses it and it is on.

// maxDetectorsOfYours: the most detectors of yours an install holds: today's cap, written once.
const maxDetectorsOfYours = discovery.MaxUserDetectors

// ErrNoDetector: no detector of yours has that id, or the built-in isn't changed.
var ErrNoDetector = errors.New("that detector isn't there any more, or isn't changed; reload the page")

const detectorReadFailed = "couldn't read the detectors. Reload the page; if it keeps happening, restart HOPS from " +
	"Settings › Global settings"

// Detector is scanfacts': one detector's definition (Confidence one of Confidences).
type Detector = scanfacts.Detector

// YoursDetectorRef is the pointer to detector id of yours, as results name it.
func YoursDetectorRef(id int64) string { return scanfacts.YoursRef(id) }

var (
	builtInDetectorsOnce sync.Once
	builtInDetectors     map[string]string // key → fingerprint
	builtInDetectorOrder []string
)

func loadBuiltInDetectors() {
	builtInDetectorsOnce.Do(func() {
		builtInDetectors = map[string]string{}
		for _, d := range discovery.NewRegistry(nil).BundledSpecific() {
			builtInDetectors[d.ID()] = discovery.BundledHash(d)
			builtInDetectorOrder = append(builtInDetectorOrder, d.ID())
		}
	})
}

// builtInDetectorKeys are the keys of the built-in detectors a changed copy can be made of, in HOPS's order.
func builtInDetectorKeys() []string {
	loadBuiltInDetectors()
	return append([]string(nil), builtInDetectorOrder...)
}

// builtInDetectorFingerprint is the built-in key's fingerprint now (discovery.BundledHash), and whether this
// HOPS has it.
func builtInDetectorFingerprint(key string) (string, bool) {
	loadBuiltInDetectors()
	fp, ok := builtInDetectors[key]
	return fp, ok && fp != ""
}

// The detector refusals.
const (
	detectorNoName = "it needs a name. Type one, then try again"
	// detectorBadPort: the browser's dialog says it in the same words (detectorRefusal, the twin of
	// discovery.CheckDefinition and of this rule); shared cases: backend/internal/api/testdata/detector_save_rules.json.
	detectorBadPort       = "each port in Ports must be a number from 1 to 65535, listed only once. Change Ports, then save"
	detectorBadRule       = "one of the things to match a site by is empty, or of a kind this HOPS doesn't know. Reload the page, make your changes again, then save"
	detectorBadConfidence = "its confidence isn't one HOPS knows. Choose High or Medium in Confidence, then save"
	detectorBuiltInGone   = "HOPS has no built-in detector of that name any more. Reload the page"
	// detectorNothingToMatch: switching on a detector with no rule to match a site by.
	detectorNothingToMatch = "it has nothing to match a site by, so it can't be turned on. Click Edit… on its row, " +
		"add something to match, tick On and save"
)

func refusedDetector(what, detail string) *Refused {
	return &Refused{What: "couldn't save the detector, nothing was changed: " + what, Technical: detail}
}

func tooManyDetectors() string {
	return "you have " + counted.Words(maxDetectorsOfYours, "detector", "detectors") +
		" of your own, the most HOPS keeps. Delete one you no longer need first"
}

// checkDetector refuses a definition the database would refuse, in plain words, before anything is written.
func checkDetector(d Detector) error {
	if strings.TrimSpace(d.Name) == "" {
		return refusedDetector(detectorNoName, "no name")
	}
	if !contains(Confidences, d.Confidence) {
		return refusedDetector(detectorBadConfidence, "confidence "+strconv.Quote(d.Confidence))
	}
	seen := map[int]bool{}
	for _, p := range d.Ports {
		if p < 1 || p > 65535 || seen[p] {
			return refusedDetector(detectorBadPort, "port "+strconv.Itoa(p))
		}
		seen[p] = true
	}
	for kind, values := range d.Rules {
		if !contains(DetectorRuleKinds, kind) {
			return refusedDetector(detectorBadRule, "rule kind "+strconv.Quote(kind))
		}
		for _, v := range values {
			if v == "" {
				return refusedDetector(detectorBadRule, "an empty "+kind)
			}
		}
	}
	return nil
}

// SaveDetector adds a detector of yours (d.ID 0) or replaces the definition of one (d.ID), whole, in one
// transaction; at is HOPS's clock. It answers the detector's id.
func SaveDetector(ctx context.Context, db *sql.DB, d Detector, at int64) (int64, error) {
	if err := checkDetector(d); err != nil {
		return 0, err
	}
	var id int64
	err := inTx(ctx, db, func(q querier) error {
		if d.ID == 0 {
			var n int
			if err := q.QueryRowContext(ctx, `SELECT count(*) FROM detectors WHERE builtin_key IS NULL`).Scan(&n); err != nil {
				return failure(changeFailed, "counting your detectors", err)
			}
			if n >= maxDetectorsOfYours {
				return refusedDetector(tooManyDetectors(), strconv.Itoa(n)+" of yours")
			}
			r, err := q.ExecContext(ctx, `INSERT INTO detectors (changed, created_at, updated_at, name, confidence)
VALUES (1, ?, ?, ?, ?)`, at, at, d.Name, d.Confidence)
			if err != nil {
				return failure(changeFailed, "adding the detector", err)
			}
			if id, err = r.LastInsertId(); err != nil {
				return failure(changeFailed, "reading the new detector's number", err)
			}
		} else {
			var one int
			err := q.QueryRowContext(ctx, `SELECT 1 FROM detectors WHERE id = ? AND builtin_key IS NULL`, d.ID).Scan(&one)
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNoDetector
			}
			if err != nil {
				return failure(changeFailed, "finding the detector", err)
			}
			id = d.ID
		}
		return writeDefinition(ctx, q, id, d, "", at)
	})
	return id, err
}

// SaveChangedBuiltIn stores your changed copy of the built-in detector key, whole (decision 9). The first save
// stamps the built-in's fingerprint now; saving the copy again keeps the fingerprint it had, so a copy that is
// out of date stays out of date (editing an unrelated field is not a review of the built-in's change: today's
// rule, review 1 finding 3) until Keep mine (KeepChangedBuiltIn) or Reset. A thin row the built-in already has (a
// result points at it) becomes the copy, so the results keep pointing at it. It answers the row's id.
//
// A definition that is HOPS's own apart from On (Edit… with only On ticked or unticked, or your copy put back as
// HOPS has it) is no copy (re-check G1): any copy goes and the built-in is switched as Turn on / Turn off does, a
// thin Off row or none; it answers the thin row's id, or 0 when there is no row.
func SaveChangedBuiltIn(ctx context.Context, db *sql.DB, key string, d Detector, at int64) (int64, error) {
	fp, ok := builtInDetectorFingerprint(key)
	if !ok {
		return 0, refusedDetector(detectorBuiltInGone, "no built-in "+trunc(key))
	}
	if err := checkDetector(d); err != nil {
		return 0, err
	}
	var id int64
	err := inTx(ctx, db, func(q querier) error {
		if sameAsBuiltIn(key, d) {
			return switchOnlyBuiltIn(ctx, q, key, d.Enabled, at, &id)
		}
		var stamped sql.NullString
		var changed bool
		err := q.QueryRowContext(ctx, `SELECT id, based_on_fingerprint, changed FROM detectors WHERE builtin_key = ?`, key).Scan(&id, &stamped, &changed)
		if err == nil && changed {
			fp = stamped.String // already changed: keep what it was changed from ("": its origin isn't known)
		}
		switch {
		case errors.Is(err, sql.ErrNoRows):
			r, err := q.ExecContext(ctx, `INSERT INTO detectors (builtin_key, changed, name, confidence, based_on_fingerprint,
  created_at, updated_at) VALUES (?, 1, ?, ?, ?, ?, ?)`, key, d.Name, d.Confidence, fp, at, at)
			if err != nil {
				return failure(changeFailed, "adding your copy of the built-in detector", err)
			}
			if id, err = r.LastInsertId(); err != nil {
				return failure(changeFailed, "reading the new detector's number", err)
			}
		case err != nil:
			return failure(changeFailed, "finding the built-in detector's row", err)
		}
		return writeDefinition(ctx, q, id, d, fp, at)
	})
	return id, err
}

// writeDefinition writes d's definition onto row id, with its ports and rules replaced (in their order);
// basedOn is a changed built-in's fingerprint ("" for yours). Thin rows of icons and categories it no longer
// uses go.
func writeDefinition(ctx context.Context, q querier, id int64, d Detector, basedOn string, at int64) error {
	var oldIcon, oldCat sql.NullInt64
	if err := q.QueryRowContext(ctx, `SELECT icon_id, category_id FROM detectors WHERE id = ?`, id).Scan(&oldIcon, &oldCat); err != nil {
		return failure(changeFailed, "reading the detector", err)
	}
	choice, iconID, err := categoryIcon(ctx, q, d.Icon)
	if err != nil {
		var r *Refused
		if errors.As(err, &r) {
			return refusedDetector(categoryIconGone, r.Technical)
		}
		return err
	}
	var catID any
	if d.Category != "" {
		cat, ok, err := resolveCategory(ctx, q, DiscoveryCategories, d.Category)
		if err != nil {
			return failure(changeFailed, "finding the detector's category", err)
		}
		if !ok {
			return refusedDetector(pictureNoCategory, "no category "+trunc(d.Category))
		}
		catID = cat
	}
	if _, err := q.ExecContext(ctx, `UPDATE detectors SET changed = 1, name = ?, description = ?, icon_choice = ?, icon_id = ?,
  category_id = ?, url_path = ?, confidence = ?, enabled = ?, based_on_fingerprint = ?, updated_at = ? WHERE id = ?`,
		d.Name, nullText(d.Description), choice, iconID, catID, nullText(d.URLPath), d.Confidence, boolInt(d.Enabled),
		nullText(basedOn), at, id); err != nil {
		return failure(changeFailed, "writing the detector", err)
	}
	if err := replaceDetectorLists(ctx, q, id, d.Ports, d.Rules); err != nil {
		return err
	}
	if oldIcon.Valid {
		if err := sweepThin(ctx, q, "icons", oldIcon.Int64); err != nil {
			return failure(changeFailed, "removing an icon nothing uses", err)
		}
	}
	if oldCat.Valid {
		if err := sweepThin(ctx, q, DiscoveryCategories, oldCat.Int64); err != nil {
			return failure(changeFailed, "removing a category nothing uses", err)
		}
	}
	return nil
}

func replaceDetectorLists(ctx context.Context, q querier, id int64, ports []int, rules map[string][]string) error {
	for _, t := range []string{"detector_ports", "detector_rules"} {
		if _, err := q.ExecContext(ctx, `DELETE FROM `+t+` WHERE detector_id = ?`, id); err != nil {
			return failure(changeFailed, "replacing the detector's lists", err)
		}
	}
	for _, p := range ports {
		if _, err := q.ExecContext(ctx, `INSERT INTO detector_ports (detector_id, port) VALUES (?, ?)`, id, p); err != nil {
			return failure(changeFailed, "writing the detector's ports", err)
		}
	}
	for _, kind := range DetectorRuleKinds {
		for i, v := range rules[kind] {
			if _, err := q.ExecContext(ctx, `INSERT INTO detector_rules (detector_id, kind, position, value) VALUES (?, ?, ?, ?)`,
				id, kind, i, v); err != nil {
				return failure(changeFailed, "writing the detector's signatures", err)
			}
		}
	}
	return nil
}

// unusedThinDetector is the condition "row id is an unchanged built-in's thin row that is on and nothing points
// at": one switched off stays, since it is what keeps it off.
const unusedThinDetector = `id = ?1 AND builtin_key IS NOT NULL AND changed = 0 AND enabled = 1 AND
  NOT EXISTS (SELECT 1 FROM scan_results WHERE detector_id = ?1)`

// ResetBuiltIn throws away your copy of the built-in detector key: the built-in is used again, On or Off as your
// copy was (controller, re-check 2026-12-12: "off really means off"). Its row stays as a thin row while it is Off or
// a result points at it, and goes otherwise.
func ResetBuiltIn(ctx context.Context, db *sql.DB, key string) error {
	return inTx(ctx, db, func(q querier) error { return resetBuiltIn(ctx, q, key) })
}

// ResetAllBuiltIns throws away every built-in you changed (Reset all), each kept On or Off as it was, in one
// transaction, and answers how many.
func ResetAllBuiltIns(ctx context.Context, db *sql.DB) (int, error) {
	n := 0
	err := inTx(ctx, db, func(q querier) error {
		var keys []string
		if err := eachRow(ctx, q, `SELECT builtin_key FROM detectors WHERE builtin_key IS NOT NULL AND changed = 1 ORDER BY id`,
			func(s scanner) error {
				var k string
				if err := s.Scan(&k); err != nil {
					return err
				}
				keys = append(keys, k)
				return nil
			}); err != nil {
			return failure(changeFailed, "finding the built-ins you changed", err)
		}
		for _, k := range keys {
			if err := resetBuiltIn(ctx, q, k); err != nil {
				return err
			}
		}
		n = len(keys)
		return nil
	})
	return n, err
}

// KeepChangedBuiltIn is Keep mine: your copy of the built-in key is marked as made from the built-in as it is
// now, so it is no longer out of date.
func KeepChangedBuiltIn(ctx context.Context, db *sql.DB, key string, at int64) error {
	fp, ok := builtInDetectorFingerprint(key)
	if !ok {
		return refusedDetector(detectorBuiltInGone, "no built-in "+trunc(key))
	}
	return inTx(ctx, db, func(q querier) error {
		r, err := q.ExecContext(ctx, `UPDATE detectors SET based_on_fingerprint = ?, updated_at = ? WHERE builtin_key = ? AND changed = 1`,
			fp, at, key)
		if err != nil {
			return failure(changeFailed, "keeping your copy of the built-in detector", err)
		}
		if n, err := r.RowsAffected(); err != nil {
			return failure(changeFailed, "keeping your copy of the built-in detector", err)
		} else if n == 0 {
			return ErrNoDetector
		}
		return nil
	})
}

func resetBuiltIn(ctx context.Context, q querier, key string) error {
	{
		var id int64
		var icon, cat sql.NullInt64
		err := q.QueryRowContext(ctx, `SELECT id, icon_id, category_id FROM detectors WHERE builtin_key = ? AND changed = 1`, key).
			Scan(&id, &icon, &cat)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoDetector
		}
		if err != nil {
			return failure(changeFailed, "finding your copy of the built-in detector", err)
		}
		if err := replaceDetectorLists(ctx, q, id, nil, nil); err != nil {
			return err
		}
		if _, err := q.ExecContext(ctx, `UPDATE detectors SET changed = 0, name = NULL, description = NULL, icon_choice = NULL,
  icon_id = NULL, category_id = NULL, url_path = NULL, confidence = NULL, based_on_fingerprint = NULL WHERE id = ?`, id); err != nil {
			return failure(changeFailed, "throwing away your copy of the built-in detector", err)
		}
		if _, err := q.ExecContext(ctx, `DELETE FROM detectors WHERE `+unusedThinDetector, id); err != nil {
			return failure(changeFailed, "removing a built-in detector's row nothing uses", err)
		}
		if icon.Valid {
			if err := sweepThin(ctx, q, "icons", icon.Int64); err != nil {
				return failure(changeFailed, "removing an icon nothing uses", err)
			}
		}
		if cat.Valid {
			if err := sweepThin(ctx, q, DiscoveryCategories, cat.Int64); err != nil {
				return failure(changeFailed, "removing a category nothing uses", err)
			}
		}
		return nil
	}
}

func resultsWord(n int) string { return counted.Words(n, "result", "results") }

// DeleteDetector deletes the detector of yours id. Results of the latest scan that came from it are refused
// (the admin is asked first, RESTRICT) unless alsoResults, when they go with it, in the same transaction. It
// answers how many results went.
func DeleteDetector(ctx context.Context, db *sql.DB, id int64, alsoResults bool) (int, error) {
	removed := 0
	err := inTx(ctx, db, func(q querier) error {
		var icon, cat sql.NullInt64
		err := q.QueryRowContext(ctx, `SELECT icon_id, category_id FROM detectors WHERE id = ? AND builtin_key IS NULL`, id).
			Scan(&icon, &cat)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoDetector
		}
		if err != nil {
			return failure(changeFailed, "finding the detector", err)
		}
		var n int
		if err := q.QueryRowContext(ctx, `SELECT count(*) FROM scan_results WHERE detector_id = ?`, id).Scan(&n); err != nil {
			return failure(changeFailed, "counting the detector's results", err)
		}
		if n > 0 && !alsoResults {
			return refusedChange("the latest scan has "+resultsWord(n)+" from it. Delete it with its results, or "+
				"clear the scan on Settings › Discovery first", strconv.Itoa(n)+" results")
		}
		if n > 0 {
			hit, err := deleteResults(ctx, q, `detector_id = ?`, id)
			if err != nil {
				return err
			}
			removed = hit
		}
		if _, err := q.ExecContext(ctx, `DELETE FROM detectors WHERE id = ?`, id); err != nil {
			return failure(changeFailed, "deleting the detector", err)
		}
		if icon.Valid {
			if err := sweepThin(ctx, q, "icons", icon.Int64); err != nil {
				return failure(changeFailed, "removing an icon nothing uses", err)
			}
		}
		if cat.Valid {
			if err := sweepThin(ctx, q, DiscoveryCategories, cat.Int64); err != nil {
				return failure(changeFailed, "removing a category nothing uses", err)
			}
		}
		return nil
	})
	return removed, err
}

// SetDetectorEnabled switches a definition (yours, or a built-in you changed) on or off. A changed built-in
// that is off isn't run at all, nor is HOPS's own definition of it (owner 2026-12-12, "off really means off"). A
// built-in you never changed has no definition of yours to switch by its number (ErrNoDetector): it is switched
// by its key (SwitchBuiltIn).
func SetDetectorEnabled(ctx context.Context, db *sql.DB, id int64, on bool, at int64) error {
	return inTx(ctx, db, func(q querier) error { return setDetectorEnabled(ctx, q, id, on, at) })
}

func setDetectorEnabled(ctx context.Context, q querier, id int64, on bool, at int64) error {
	var one int
	err := q.QueryRowContext(ctx, `SELECT 1 FROM detectors WHERE id = ? AND changed = 1`, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoDetector
	}
	if err != nil {
		return failure(changeFailed, "finding the detector", err)
	}
	if on {
		// One with no rule left to match a site by (its only rule was its site icons) stays off until it has one.
		var rules int
		if err := q.QueryRowContext(ctx, `SELECT count(*) FROM detector_rules WHERE detector_id = ? AND kind <> ?`, id,
			scanfacts.RulePath).Scan(&rules); err != nil {
			return failure(changeFailed, "reading the detector's signatures", err)
		}
		if rules == 0 {
			return refusedChange(detectorNothingToMatch, "no rule")
		}
	}
	if _, err := q.ExecContext(ctx, `UPDATE detectors SET enabled = ?, updated_at = ? WHERE id = ?`, boolInt(on), at, id); err != nil {
		return failure(changeFailed, "switching the detector", err)
	}
	return nil
}

// SwitchBuiltIn switches the built-in detector key on or off, as Turn on and Turn off do for one of yours (owner
// 2026-12-12, "off really means off"). Your copy of it, if you changed it, is switched as it is. One you haven't
// changed is switched off as a thin row, its key and Off, never a copy of HOPS's definition (review F1 (a)): it
// isn't "Customised", Reset all doesn't count it, and it keeps following HOPS's own definition. Switched on again it
// is left exactly as a built-in nobody touched: its thin row goes, or stays on while a result points at it.
func SwitchBuiltIn(ctx context.Context, db *sql.DB, key string, on bool, at int64) error {
	return inTx(ctx, db, func(q querier) error { return switchBuiltIn(ctx, q, key, on, at) })
}

func switchBuiltIn(ctx context.Context, q querier, key string, on bool, at int64) error {
	{
		var id int64
		var changed bool
		err := q.QueryRowContext(ctx, `SELECT id, changed FROM detectors WHERE builtin_key = ?`, key).Scan(&id, &changed)
		switch {
		case err == nil && changed:
			return setDetectorEnabled(ctx, q, id, on, at)
		case err != nil && !errors.Is(err, sql.ErrNoRows):
			return failure(changeFailed, "finding the built-in detector's row", err)
		}
		if _, ok := builtInDetectorFingerprint(key); !ok {
			return refusedDetector(detectorBuiltInGone, "no built-in "+trunc(key))
		}
		if errors.Is(err, sql.ErrNoRows) {
			if on {
				return nil // on already, as HOPS has it
			}
			if _, err := q.ExecContext(ctx, `INSERT INTO detectors (builtin_key, enabled, created_at, updated_at) VALUES (?, 0, ?, ?)`,
				key, at, at); err != nil {
				return failure(changeFailed, "switching the built-in detector off", err)
			}
			return nil
		}
		if _, err := q.ExecContext(ctx, `UPDATE detectors SET enabled = ?, updated_at = ? WHERE id = ?`, boolInt(on), at, id); err != nil {
			return failure(changeFailed, "switching the built-in detector", err)
		}
		if _, err := q.ExecContext(ctx, `DELETE FROM detectors WHERE `+unusedThinDetector, id); err != nil {
			return failure(changeFailed, "removing a built-in detector's row nothing uses", err)
		}
		return nil
	}
}

// switchOnlyBuiltIn is a save of the built-in key that changes nothing but On (sameAsBuiltIn): your copy of it, if
// any, goes, then it is switched on or off as Turn on / Turn off does. *id is its thin
// row's id, or 0 when it has none.
func switchOnlyBuiltIn(ctx context.Context, q querier, key string, on bool, at int64, id *int64) error {
	var changed bool
	err := q.QueryRowContext(ctx, `SELECT changed FROM detectors WHERE builtin_key = ?`, key).Scan(&changed)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return failure(changeFailed, "finding the built-in detector's row", err)
	}
	if err == nil && changed {
		if err := resetBuiltIn(ctx, q, key); err != nil {
			return err
		}
	}
	if err := switchBuiltIn(ctx, q, key, on, at); err != nil {
		return err
	}
	*id = 0
	err = q.QueryRowContext(ctx, `SELECT id FROM detectors WHERE builtin_key = ?`, key).Scan(id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return failure(changeFailed, "finding the built-in detector's row", err)
	}
	return nil
}

// sameAsBuiltIn: d is HOPS's own definition of the built-in key apart from On, compared as Edit… sends a definition
// (definitionShape).
func sameAsBuiltIn(key string, d Detector) bool {
	for _, b := range discovery.BuiltInDefinitions() {
		if b.BuiltinKey == key {
			return reflect.DeepEqual(definitionShape(b), definitionShape(d))
		}
	}
	return false
}

// definitionShape is d's definition without On, as Edit… sends it and the server keeps it: text trimmed, each rule
// line trimmed and blank ones left out, header names in small letters (DetectorEditModal's rulesNow), the confidence
// medium when none is given (DetectorSave.Definition), the ports in order (they are stored in order).
func definitionShape(d Detector) Detector {
	conf := strings.TrimSpace(d.Confidence)
	if conf == "" {
		conf = "medium"
	}
	ports := append([]int{}, d.Ports...)
	sort.Ints(ports)
	rules := map[string][]string{}
	for _, kind := range DetectorRuleKinds {
		var lines []string
		for _, l := range d.Rules[kind] {
			if l = strings.TrimSpace(l); l != "" {
				if kind == scanfacts.RuleHeaderKey {
					l = strings.ToLower(l)
				}
				lines = append(lines, l)
			}
		}
		if len(lines) > 0 {
			rules[kind] = lines
		}
	}
	return Detector{Name: strings.TrimSpace(d.Name), Description: strings.TrimSpace(d.Description),
		Icon: strings.TrimSpace(d.Icon), Category: strings.TrimSpace(d.Category), URLPath: strings.TrimSpace(d.URLPath),
		Confidence: conf, Ports: ports, Rules: rules}
}

// ReadDetectors is every definition: yours and the built-ins you changed, oldest first, each with its lists and,
// for a changed built-in, whether it is out of date; and each built-in you switched off without changing it (a
// thin row: its key, Off, Changed false, no definition: HOPS's own is used). A thin row that is on is HOPS's own
// and isn't read.
func ReadDetectors(ctx context.Context, q querier) ([]Detector, error) {
	var out []Detector
	at := map[int64]int{}
	err := eachRow(ctx, q, `SELECT d.id, coalesce(d.builtin_key, ''), coalesce(d.name, ''), coalesce(d.description, ''),
  coalesce(d.icon_choice, ''), coalesce(ic.builtin_key, ''), d.icon_id, coalesce(c.builtin_key, ''), d.category_id,
  coalesce(d.url_path, ''), coalesce(d.confidence, ''), d.enabled, d.changed, coalesce(d.based_on_fingerprint, ''),
  d.created_at, d.updated_at
FROM detectors d LEFT JOIN icons ic ON ic.id = d.icon_id LEFT JOIN discovery_categories c ON c.id = d.category_id
WHERE d.changed = 1 OR d.enabled = 0 ORDER BY d.created_at, d.id`, func(s scanner) error {
		var d Detector
		var iconChoice, iconKey, catKey string
		var iconID, catID sql.NullInt64
		var enabled, changed int
		if err := s.Scan(&d.ID, &d.BuiltinKey, &d.Name, &d.Description, &iconChoice, &iconKey, &iconID, &catKey, &catID,
			&d.URLPath, &d.Confidence, &enabled, &changed, &d.BasedOn, &d.CreatedAt, &d.UpdatedAt); err != nil {
			return err
		}
		d.Changed, d.Enabled = changed == 1, enabled == 1
		if !d.Changed { // a built-in switched off, never changed: its key alone, Off (the schema keeps it so)
			out = append(out, d)
			return nil
		}
		d.Icon = pointerOf(iconChoice, iconKey, iconID)
		if catID.Valid {
			d.Category = pointerOf("icon", catKey, catID)
		}
		if d.BuiltinKey != "" {
			fp, ok := builtInDetectorFingerprint(d.BuiltinKey)
			d.Unknown = !ok
			d.OutOfDate = !ok || fp != d.BasedOn
		}
		at[d.ID] = len(out)
		out = append(out, d)
		return nil
	})
	if err != nil {
		return nil, failure(detectorReadFailed, "reading the detectors", err)
	}
	if err := eachRow(ctx, q, `SELECT detector_id, port FROM detector_ports ORDER BY detector_id, port`, func(s scanner) error {
		var id int64
		var p int
		if err := s.Scan(&id, &p); err != nil {
			return err
		}
		i, ok := at[id]
		if !ok {
			return fmt.Errorf("a port of detector %d, which isn't one with a definition", id) // damage, never skipped quietly
		}
		out[i].Ports = append(out[i].Ports, p)
		return nil
	}); err != nil {
		return nil, failure(detectorReadFailed, "reading the detectors' ports", err)
	}
	if err := eachRow(ctx, q, `SELECT detector_id, kind, value FROM detector_rules ORDER BY detector_id, kind, position`,
		func(s scanner) error {
			var id int64
			var kind, v string
			if err := s.Scan(&id, &kind, &v); err != nil {
				return err
			}
			i, ok := at[id]
			if !ok {
				return fmt.Errorf("a signature of detector %d, which isn't one with a definition", id)
			}
			if out[i].Rules == nil {
				out[i].Rules = map[string][]string{}
			}
			out[i].Rules[kind] = append(out[i].Rules[kind], v)
			return nil
		}); err != nil {
		return nil, failure(detectorReadFailed, "reading the detectors' signatures", err)
	}
	return out, nil
}

// pointerOf is a stored icon or category reference as the wire names it: "" nothing, "none", the built-in's
// key, or "yours:<id>".
func pointerOf(choice, key string, id sql.NullInt64) string {
	switch {
	case choice == "":
		return ""
	case choice == "none":
		return "none"
	case key != "":
		return key
	case id.Valid:
		return yoursPrefix + strconv.FormatInt(id.Int64, 10)
	}
	return ""
}

// detectorRow is the row id for a result's detector ref: "yours:<id>" (it must be there), or a built-in key
// (its thin row is added on first use, decision 2; HOPS's own code names it, as the orchestrator does).
func detectorRow(ctx context.Context, q querier, ref string, at int64) (int64, bool, error) {
	var id int64
	if mine, ok := parseYours(ref); ok {
		err := q.QueryRowContext(ctx, `SELECT id FROM detectors WHERE id = ? AND builtin_key IS NULL`, mine).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, false, nil
		}
		return id, err == nil, err
	}
	if !strings.Contains(ref, "/") {
		return 0, false, nil
	}
	err := q.QueryRowContext(ctx, `SELECT id FROM detectors WHERE builtin_key = ?`, ref).Scan(&id)
	if err == nil {
		return id, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, false, err
	}
	r, err := q.ExecContext(ctx, `INSERT INTO detectors (builtin_key, created_at, updated_at) VALUES (?, ?, ?)`, ref, at, at)
	if err != nil {
		return 0, false, err
	}
	id, err = r.LastInsertId()
	return id, err == nil, err
}
