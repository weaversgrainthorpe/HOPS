package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"log/slog"
	"strconv"
	"strings"
	"sync"
)

// Discovery's latest scan as rows (design §2.11; plan phase 1.7; Task 197, owner: "Latest only, until next").
// Only the latest scan or file check is kept: StartScan deletes the previous one's rows first, in a write of
// their own before the new scan runs, so a failed, stopped or unstarted run never leaves an older one looking
// current (R3), and Clear empties it. "Added" isn't stored: a result is Added while a tile has its address (R15).
//
// A Run names the scan a worker writes for. Every write a worker makes names its Run, and is refused
// (ErrScanReplaced) once a newer scan has started or the scan was cleared, so an old worker still running
// can never write into the new scan. Results, left-outs and the rest are written only while the scan runs
// (ErrScanFinished afterwards); warnings may still be added to a finished scan.
//
// The scan engine writes here through ScanSink (phase 3.7a, part by part); the routes read today's discovery
// store until phase 3.7b. The picture of a page's own icon is held in memory and saved at Add (phase 3.7b);
// only its address is stored here.

// Run is scanfacts'.
type Run = scanfacts.Run

// newRunToken is a random token, never 0.
func newRunToken() (int64, error) {
	var b [8]byte
	for {
		if _, err := rand.Read(b[:]); err != nil {
			return 0, err
		}
		if t := int64(binary.BigEndian.Uint64(b[:]) >> 1); t != 0 {
			return t, nil
		}
	}
}

var (
	// ErrScanReplaced, ErrScanFinished: scanfacts' (the engine tells them apart).
	ErrScanReplaced = scanfacts.ErrScanReplaced
	ErrScanFinished = scanfacts.ErrScanFinished
	// ErrResultGone: the result isn't in the latest scan any more (a new scan or Clear replaced it).
	ErrResultGone = errors.New("that result isn't in the latest scan any more; reload the page")
)

const (
	scanWriteFailed = "couldn't save what the scan found. Try the scan again; if it keeps happening, restart HOPS from " +
		"Settings › Global settings"
	scanReadFailed = "couldn't read the latest scan. Reload the page; if it keeps happening, restart HOPS from " +
		"Settings › Global settings"
)

func refusedScan(what, detail string) *Refused {
	return &Refused{What: "couldn't save what the scan found, nothing was changed: " + what, Technical: detail}
}

const scanBadValue = "it holds a value HOPS doesn't know. This is a fault in HOPS: restart HOPS from Settings › Global " +
	"settings, and if it keeps happening, please report it" + plainerr.ReportWithLogs

// FileFacts is scanfacts'.
type FileFacts = scanfacts.FileFacts

// fileFactValues are f's facts in fileFacts' column order.
func fileFactValues(f *FileFacts) []any {
	return []any{f.Found, f.NotRead, f.NmapOther, f.NmapSkipped, boolInt(f.NmapUnread), boolInt(f.CaddyUnread),
		boolInt(f.JSONUnread), boolInt(f.NPMUnread), boolInt(f.CaddyNoSites), f.ProxyLocal, f.ProxyNotPaired,
		f.ProxyNoAddress, f.ProxyTooDeep, f.ProxySites, f.ProxyPatterns}
}

// NewScan is scanfacts'.
type NewScan = scanfacts.NewScan

// StartScan starts the new scan in two writes, so a failed start never leaves an older scan looking current
// (R3, the stale-data rule):
//  1. the previous scan's rows are deleted, and the new scan is put in their place as one that failed to start
//     (FailNotStarted), all in one write;
//  2. the new scan is then marked running, with its file's facts.
//
// If the first write fails, nothing changed (the previous scan is still there, as old as it was) and the
// start answers its error, marked scanfacts.ErrNothingChanged; if the second fails, the tables hold no
// results, only a scan that failed to start. Either way the scan doesn't run.
func StartScan(ctx context.Context, db *sql.DB, n NewScan) (Run, error) {
	switch {
	case n.At <= 0:
		return Run{}, nothingChanged(refusedScan(scanBadValue, "no start time"))
	case n.Source == "network" && (n.Ranges == "" || !contains(ScanIntensities, n.Intensity) || n.File != nil):
		return Run{}, nothingChanged(refusedScan(scanBadValue, "a network scan needs its range and intensity, and no file facts"))
	case n.Source == "file" && (n.File == nil || n.Ranges != "" || n.Intensity != "" || n.DomainTried != ""):
		return Run{}, nothingChanged(refusedScan(scanBadValue, "a file check needs its facts, and no range, intensity or domain"))
	case n.Source != "network" && n.Source != "file":
		return Run{}, nothingChanged(refusedScan(scanBadValue, "source "+strconv.Quote(n.Source)))
	}
	token, err := newRunToken()
	if err != nil {
		return Run{}, nothingChanged(failure(scanWriteFailed, "making the scan's run token", err))
	}
	run := Run{Token: token, StartedAt: n.At}
	var hadNames bool
	err = inTxAs(ctx, db, scanWriteFailed, func(q querier) error {
		var err error
		if hadNames, err = clearScan(ctx, q); err != nil {
			return err
		}
		cols := []string{"id", "source", "ranges", "intensity", "domain_tried", "state", "started_at", "finished_at",
			"failure", "run_token"}
		args := []any{1, n.Source, nullText(n.Ranges), nullText(n.Intensity), nullText(n.DomainTried), "failed", run.StartedAt,
			run.StartedAt, scanfacts.FailNotStarted, run.Token}
		if n.File != nil {
			// The file's facts are written with the start (step 2): a value the database refuses then leaves
			// this scan failed to start, never the previous one standing.
			for _, f := range fileFacts {
				cols = append(cols, f.col)
				args = append(args, 0)
			}
		}
		marks := strings.TrimSuffix(strings.Repeat("?, ", len(cols)), ", ")
		if _, err := q.ExecContext(ctx, `INSERT INTO scan (`+strings.Join(cols, ", ")+`) VALUES (`+marks+`)`, args...); err != nil {
			return failure(scanWriteFailed, "removing the previous scan", err)
		}
		return nil
	})
	if err != nil {
		return Run{}, nothingChanged(err)
	}
	emptyJournalOfNames(ctx, db, hadNames)
	err = inTxAs(ctx, db, scanWriteFailed, func(q querier) error {
		sets := "state = 'running', finished_at = NULL, failure = NULL"
		var args []any
		if n.File != nil {
			for _, f := range fileFacts {
				sets += ", " + f.col + " = ?"
			}
			args = append(args, fileFactValues(n.File)...)
		}
		r, err := q.ExecContext(ctx, `UPDATE scan SET `+sets+` WHERE id = 1 AND run_token = ?`, append(args, run.Token)...)
		if err != nil {
			return failure(scanWriteFailed, "writing the new scan", err)
		}
		if got, err := r.RowsAffected(); err != nil || got != 1 {
			return failure(scanWriteFailed, "writing the new scan", fmt.Errorf("%d rows changed (%v)", got, err))
		}
		return nil
	})
	if err != nil {
		return Run{}, err
	}
	return run, nil
}

// nothingChanged marks err as a start that failed before anything changed (scanfacts.ErrNothingChanged), its
// words and kind kept.
func nothingChanged(err error) error { return startNothingChanged{err} }

type startNothingChanged struct{ err error }

func (e startNothingChanged) Error() string   { return e.err.Error() }
func (e startNothingChanged) Unwrap() []error { return []error{e.err, scanfacts.ErrNothingChanged} }

// ClearScan empties the latest scan (Clear on Settings › Discovery).
func ClearScan(ctx context.Context, db *sql.DB) error {
	var hadNames bool
	err := inTxAs(ctx, db, changeFailed, func(q querier) error {
		var err error
		hadNames, err = clearScan(ctx, q)
		return err
	})
	if err == nil {
		emptyJournalOfNames(ctx, db, hadNames)
	}
	return err
}

// clearScan deletes every row of the scan tables inside q, then the thin rows of built-ins only the
// results used (decision 2). It answers whether a file check's addresses were among them (emptyJournalOfNames).
func clearScan(ctx context.Context, q querier) (bool, error) {
	if _, err := deleteResults(ctx, q, `1`); err != nil {
		return false, err
	}
	hadNames := false
	for _, t := range []string{"scan_slow_host_ports", "scan_slow_hosts", "scan_left_out", "scan_hosts",
		"scan_gateway_ports", "scan_gateway", "scan_file_entries", "scan_warnings", "scan"} {
		r, err := q.ExecContext(ctx, `DELETE FROM `+t)
		if err != nil {
			return false, failure(scanWriteFailed, "removing the previous scan's "+t, err)
		}
		if t == "scan_file_entries" {
			n, _ := r.RowsAffected()
			hadNames = n > 0
		}
	}
	return hadNames, nil
}

// emptyJournalOfNames empties the write-ahead log once a file check's addresses (public sites' names among
// them) were deleted (Task 142): secure_delete overwrites them in the database, and the checkpoint moves that
// into the database and truncates the log, so no copy of them stays readable on disk. A checkpoint that can't
// (something still reading the database) is never left at that: db is marked (namesLeftOnDisk), Settings ›
// Discovery says so (NamesLeftOnDiskWords), and the next clear or start tries again, names of its own or not.
// A restart empties the log too (closing the database checkpoints it), which is why the mark is kept in memory.
func emptyJournalOfNames(ctx context.Context, db *sql.DB, hadNames bool) {
	if _, left := namesLeftOnDisk.Load(db); !hadNames && !left {
		return
	}
	var busy, logPages, done int
	if err := db.QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &logPages, &done); err != nil || busy != 0 {
		slog.Warn("discovery: couldn't empty the journal after deleting a file check's addresses",
			"component", "discovery", "busy", busy, "error", err)
		namesLeftOnDisk.Store(db, true)
		return
	}
	namesLeftOnDisk.Delete(db)
}

// namesLeftOnDisk holds each database whose write-ahead log may still hold a deleted file check's addresses
// (emptyJournalOfNames).
var namesLeftOnDisk sync.Map // *sql.DB -> true

// NamesLeftOnDiskWords says, for Settings › Discovery, that a deleted file check's addresses may still be readable
// in HOPS's database files on this computer and what to do, or "" when they are not.
func NamesLeftOnDiskWords(db *sql.DB) string {
	if _, left := namesLeftOnDisk.Load(db); !left {
		return ""
	}
	return namesLeftOnDiskText
}

// deleteResults deletes the results where (with args), with their lists, and the thin rows of the built-ins
// (detectors, icons, categories) that only they used. It answers how many went.
func deleteResults(ctx context.Context, q querier, where string, args ...any) (int, error) {
	var icons, cats, dets []int64
	if err := eachRow(ctx, q, `SELECT DISTINCT kind, id FROM (
  SELECT 'icon' AS kind, icon_id AS id FROM scan_results WHERE (`+where+`) AND icon_id IS NOT NULL
  UNION SELECT 'icon', edit_icon_id FROM scan_results WHERE (`+where+`) AND edit_icon_id IS NOT NULL
  UNION SELECT 'category', category_id FROM scan_results WHERE (`+where+`) AND category_id IS NOT NULL
  UNION SELECT 'detector', detector_id FROM scan_results WHERE (`+where+`))`, func(s scanner) error {
		var kind string
		var id int64
		if err := s.Scan(&kind, &id); err != nil {
			return err
		}
		switch kind {
		case "icon":
			icons = append(icons, id)
		case "category":
			cats = append(cats, id)
		default:
			dets = append(dets, id)
		}
		return nil
	}, append(append(append(append([]any(nil), args...), args...), args...), args...)...); err != nil {
		return 0, failure(changeFailed, "reading what the results use", err)
	}
	r, err := q.ExecContext(ctx, `DELETE FROM scan_results WHERE `+where, args...)
	if err != nil {
		return 0, failure(changeFailed, "removing the results", err)
	}
	n, err := r.RowsAffected()
	if err != nil {
		return 0, failure(changeFailed, "counting the results removed", err)
	}
	if err := sweepThin(ctx, q, "icons", icons...); err != nil {
		return 0, failure(changeFailed, "removing an icon nothing uses", err)
	}
	if err := sweepThin(ctx, q, DiscoveryCategories, cats...); err != nil {
		return 0, failure(changeFailed, "removing a category nothing uses", err)
	}
	for _, id := range dets {
		if _, err := q.ExecContext(ctx, `DELETE FROM detectors WHERE `+unusedThinDetector, id); err != nil {
			return 0, failure(changeFailed, "removing a built-in detector's row nothing uses", err)
		}
	}
	return int(n), nil
}

// inRun runs fn in one transaction for run: refused when a newer scan started or the scan was cleared
// (ErrScanReplaced) and, when running is true, when the scan has ended (ErrScanFinished).
func inRun(ctx context.Context, db *sql.DB, run Run, running bool, fn func(q querier) error) error {
	return inTxAs(ctx, db, scanWriteFailed, func(q querier) error {
		var state string
		err := q.QueryRowContext(ctx, `SELECT state FROM scan WHERE run_token = ?`, run.Token).Scan(&state)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrScanReplaced
		}
		if err != nil {
			return failure(scanWriteFailed, "reading the scan", err)
		}
		if running && state != "running" {
			return ErrScanFinished
		}
		return fn(q)
	})
}

// SetScanProgress writes how far the scan has got.
func SetScanProgress(ctx context.Context, db *sql.DB, run Run, done, total int) error {
	if done < 0 || done > total {
		return refusedScan(scanBadValue, fmt.Sprintf("progress %d of %d", done, total))
	}
	return inRun(ctx, db, run, true, func(q querier) error {
		_, err := q.ExecContext(ctx, `UPDATE scan SET progress_done = ?, progress_total = ? WHERE id = 1`, done, total)
		if err != nil {
			return failure(scanWriteFailed, "writing the scan's progress", err)
		}
		return nil
	})
}

// ScanEnd is scanfacts'.
type ScanEnd = scanfacts.ScanEnd

// FinishScan writes the scan's end, only while it is still running: a scan that ended meanwhile is never
// overwritten (it answers false then).
func FinishScan(ctx context.Context, db *sql.DB, run Run, e ScanEnd) (bool, error) {
	ok := (e.State == "complete" || e.State == "cancelled") && e.Failure == "" ||
		e.State == "failed" && contains(ScanFailures, e.Failure)
	if !ok || (e.Failure == "time-limit") != (e.TimeLimitMinutes > 0) || e.At <= 0 {
		return false, refusedScan(scanBadValue, fmt.Sprintf("end %+v", e))
	}
	changed := false
	err := inRun(ctx, db, run, false, func(q querier) error {
		r, err := q.ExecContext(ctx, `UPDATE scan SET state = ?, finished_at = ?, failure = ?,
  time_limit_minutes = ? WHERE id = 1 AND state = 'running'`, e.State, e.At, nullText(e.Failure),
			nullCount(e.TimeLimitMinutes))
		if err != nil {
			return failure(scanWriteFailed, "writing the scan's end", err)
		}
		n, err := r.RowsAffected()
		if err != nil {
			return failure(scanWriteFailed, "writing the scan's end", err)
		}
		changed = n == 1
		return nil
	})
	return changed, err
}

// FailUnfinished marks the latest scan failed with kind (restarted, stopped) when it is still running and
// nothing works on it any more (a restart, a worker that stopped). It answers whether it did.
func FailUnfinished(ctx context.Context, db *sql.DB, kind string, at int64) (bool, error) {
	if kind != "restarted" && kind != "stopped" || at <= 0 {
		return false, refusedScan(scanBadValue, "failing an unfinished scan with "+strconv.Quote(kind))
	}
	r, err := db.ExecContext(ctx, `UPDATE scan SET state = 'failed', finished_at = ?, failure = ? WHERE id = 1 AND state = 'running'`,
		at, kind)
	if err != nil {
		return false, failure(scanWriteFailed, "marking the unfinished scan failed", err)
	}
	n, err := r.RowsAffected()
	if err != nil {
		return false, failure(scanWriteFailed, "marking the unfinished scan failed", err)
	}
	return n == 1, nil
}

// ScanUnfinished answers whether the latest scan is still running. A read: nothing is written, so a busy
// database never fails a check that had nothing to settle (review 3.7a R1).
func ScanUnfinished(ctx context.Context, db *sql.DB) (bool, error) {
	var running bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM scan WHERE id = 1 AND state = 'running')`).Scan(&running); err != nil {
		return false, readScanFailed("checking whether the latest scan still runs", err)
	}
	return running, nil
}

// nullCount is n, or empty for 0 (none).
func nullCount(n int) any {
	if n == 0 {
		return nil
	}
	return n
}

// MarkWarningsLost records that one of the scan's warnings couldn't be saved (ruling G).
func MarkWarningsLost(ctx context.Context, db *sql.DB, run Run) error {
	return inRun(ctx, db, run, false, func(q querier) error {
		if _, err := q.ExecContext(ctx, `UPDATE scan SET warnings_lost = 1 WHERE id = 1`); err != nil {
			return failure(scanWriteFailed, "marking the scan's warnings as not all saved", err)
		}
		return nil
	})
}

// putHost adds the machine once; its name is kept from the first write that knows one.
func putHost(ctx context.Context, q querier, address, name string) error {
	if address == "" {
		return refusedScan(scanBadValue, "no address")
	}
	_, err := q.ExecContext(ctx, `INSERT INTO scan_hosts (address, name) VALUES (?, ?)
ON CONFLICT (address) DO UPDATE SET name = coalesce(scan_hosts.name, excluded.name)`, address, nullText(name))
	if err != nil {
		return failure(scanWriteFailed, "writing the machine "+trunc(address), err)
	}
	return nil
}

// DomainCheck is scanfacts'.
type DomainCheck = scanfacts.DomainCheck

// ResultPath is scanfacts'.
type ResultPath = scanfacts.ResultPath

// NewResult is scanfacts'.
type NewResult = scanfacts.NewResult

func checkDomain(dc *DomainCheck) error {
	if dc == nil {
		return nil
	}
	if !contains(DomainChecks, dc.Outcome) || dc.URL == "" || dc.AddressURL == "" ||
		dc.App != "" && dc.Outcome != "different" ||
		dc.ErrorCode != 0 && (dc.Outcome != "different" || dc.App != "" || dc.ErrorCode < 400 || dc.ErrorCode > 999) || dc.Why != "" && (dc.Outcome != "no-answer" || !contains(DomainWhys, dc.Why)) ||
		dc.Target != "" && dc.Outcome != "redirect" || (dc.Port != 0) != (dc.Outcome == "used-by-port") {
		return refusedScan(scanBadValue, fmt.Sprintf("domain check %+v", *dc))
	}
	return nil
}

// AddResult adds one result to the running scan, with its lists, in one transaction. It answers its id.
func AddResult(ctx context.Context, db *sql.DB, run Run, r NewResult) (int64, error) {
	if r.Detector == "" || r.URL == "" || !contains(Confidences, r.Confidence) ||
		r.NameSource != "" && !contains(NameSources, r.NameSource) || r.Port < 0 || r.Port > 65535 {
		return 0, refusedScan(scanBadValue, fmt.Sprintf("result %q from %q", r.URL, r.Detector))
	}
	if err := checkDomain(r.Domain); err != nil {
		return 0, err
	}
	var id int64
	err := inRun(ctx, db, run, true, func(q querier) error {
		if err := putHost(ctx, q, r.Host, r.HostName); err != nil {
			return err
		}
		det, ok, err := detectorRow(ctx, q, r.Detector, run.StartedAt)
		if err != nil {
			return failure(scanWriteFailed, "finding the result's detector", err)
		}
		if !ok {
			return refusedScan("its detector isn't there any more. Scan again", "detector "+trunc(r.Detector))
		}
		var cat any
		gone := 0
		if r.Category != "" {
			c, ok, err := resolveCategory(ctx, q, DiscoveryCategories, r.Category)
			if err != nil {
				return failure(scanWriteFailed, "finding the result's category", err)
			}
			if ok {
				cat = c
			} else {
				// Deleted while the scan ran: kept, in Other, with today's note (review 1, ruling 13).
				gone = 1
			}
		}
		choice, icon, err := resultIcon(ctx, q, r.Icon)
		if err != nil {
			return err
		}
		dc := r.Domain
		if dc == nil {
			dc = &DomainCheck{}
		}
		res, err := q.ExecContext(ctx, `INSERT INTO scan_results (host, port, url, detector_id, confidence, category_id, name,
  description, icon_choice, icon_id, page_icon_url, http_code, server, name_source, file_address, no_site_name, path_word,
  domain_check, domain_url, domain_address_url, domain_app, domain_error_code, domain_why, domain_target, domain_port,
  category_gone)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			r.Host, nullCount(r.Port), r.URL, det, r.Confidence, cat, r.Name, nullText(r.Description), choice, icon,
			nullText(r.PageIconURL), nullCount(r.HTTPCode), nullText(r.Server), nullText(r.NameSource), nullText(r.FileAddress),
			nullText(r.NoSiteName), boolInt(r.PathWord), nullText(dc.Outcome), nullText(dc.URL), nullText(dc.AddressURL),
			nullText(dc.App), nullCount(dc.ErrorCode), nullText(dc.Why), nullText(dc.Target), nullCount(dc.Port), gone)
		if err != nil {
			return failure(scanWriteFailed, "writing the result "+trunc(r.URL), err)
		}
		if id, err = res.LastInsertId(); err != nil {
			return failure(scanWriteFailed, "reading the new result's number", err)
		}
		for i, p := range r.Paths {
			if _, err := q.ExecContext(ctx, `INSERT INTO scan_result_paths (result_id, position, url, checked) VALUES (?, ?, ?, ?)`,
				id, i, p.URL, boolInt(p.Checked)); err != nil {
				return failure(scanWriteFailed, "writing the result's other paths", err)
			}
		}
		for i, b := range r.Behind {
			if _, err := q.ExecContext(ctx, `INSERT INTO scan_result_behind (result_id, position, address) VALUES (?, ?, ?)`,
				id, i, b); err != nil {
				return failure(scanWriteFailed, "writing the addresses behind the result", err)
			}
		}
		return nil
	})
	return id, err
}

// resultIcon is a result's icon choice and row for icon ("" nothing chosen, "none", a built-in key or
// "yours:<id>"), adding a built-in's thin row on first use.
func resultIcon(ctx context.Context, q querier, icon string) (any, any, error) {
	choice, id, err := categoryIcon(ctx, q, icon)
	var r *Refused
	if errors.As(err, &r) {
		return nil, nil, refusedScan(categoryIconGone, r.Technical)
	}
	return choice, id, err
}

// SetResultDomain changes a result's domain check. With a link (not ""), the link and the check change together
// and only when the row isn't Added (a tile has its link): an Added row keeps its link and its check, as today,
// and the caller then writes what it should say on its own. It answers whether the link changed, and, for an
// Added row left as it is, the name its tile was given (tileNameSQL: the name typed in Edit…, else HOPS's, else its
// address), so a warning about that tile names it as the admin knows it (phase 3.7b).
func SetResultDomain(ctx context.Context, db *sql.DB, run Run, id int64, link string, dc DomainCheck) (bool, string, error) {
	if err := checkDomain(&dc); err != nil {
		return false, "", err
	}
	changed, tile := false, ""
	err := inRun(ctx, db, run, true, func(q querier) error {
		sets := `domain_check = ?, domain_url = ?, domain_address_url = ?, domain_app = ?, domain_error_code = ?,
  domain_why = ?, domain_target = ?, domain_port = ?`
		args := []any{dc.Outcome, dc.URL, dc.AddressURL, nullText(dc.App), nullCount(dc.ErrorCode), nullText(dc.Why),
			nullText(dc.Target), nullCount(dc.Port)}
		where := `id = ?`
		if link != "" {
			sets = `url = ?, ` + sets
			args = append([]any{link}, args...)
			where += ` AND NOT EXISTS (SELECT 1 FROM link_tiles WHERE url = coalesce(scan_results.edit_url, scan_results.url))`
		}
		r, err := q.ExecContext(ctx, `UPDATE scan_results SET `+sets+` WHERE `+where, append(args, id)...)
		if err != nil {
			return failure(scanWriteFailed, "writing the result's domain check", err)
		}
		n, err := r.RowsAffected()
		if err != nil {
			return failure(scanWriteFailed, "writing the result's domain check", err)
		}
		if n == 1 {
			changed = link != ""
			return nil
		}
		err = q.QueryRowContext(ctx, `SELECT `+tileNameSQL+` FROM scan_results WHERE id = ?`, id).Scan(&tile)
		if errors.Is(err, sql.ErrNoRows) || err == nil && link == "" {
			return ErrResultGone
		}
		if err != nil {
			return failure(scanWriteFailed, "finding the result", err)
		}
		return nil // Added: left as it is
	})
	return changed, tile, err
}

// tileNameSQL is, in a query of scan_results, the name a result's tile gets: the name typed in Edit…, else HOPS's
// suggestion, else its address (as Add names it).
const tileNameSQL = `coalesce(edit_name, nullif(name, ''), host)`

// SetResultChoice ticks, ignores or clears a result.
func SetResultChoice(ctx context.Context, db *sql.DB, id int64, choice string) error {
	if !contains(ResultChoices, choice) {
		return refusedChange(scanBadValue, "choice "+strconv.Quote(choice))
	}
	return inTx(ctx, db, func(q querier) error {
		if err := notAdded(ctx, q, id); err != nil {
			return err
		}
		return setChoice(ctx, q, id, choice)
	})
}

func setChoice(ctx context.Context, q querier, id int64, choice string) error {
	r, err := q.ExecContext(ctx, `UPDATE scan_results SET choice = ? WHERE id = ?`, choice, id)
	if err != nil {
		return failure(changeFailed, "writing the choice", err)
	}
	if n, err := r.RowsAffected(); err != nil {
		return failure(changeFailed, "writing the choice", err)
	} else if n == 0 {
		return ErrResultGone
	}
	return nil
}

// Edits are the admin's Edit… changes to a result (today curate_overrides): empty = HOPS's suggestion.
// It is sent and taken whole (PATCH /api/discovery/scan/results/{id}, phase 3.7b): "" or none is HOPS's own.
type Edits struct {
	Name        string   `json:"name"`
	URL         string   `json:"url"`
	Description string   `json:"description"`
	Icon        string   `json:"icon"` // "" nothing changed, "none" No icon, a built-in key, "yours:<id>" or PageIcon
	Colour      string   `json:"colour"`
	Opacity     *float64 `json:"opacity,omitempty"`
	TextOpacity *float64 `json:"textOpacity,omitempty"`
	IconOpacity *float64 `json:"iconOpacity,omitempty"`
	TextColour  string   `json:"textColour"`
	IconBacking string   `json:"iconBacking"`
	OpenMode    string   `json:"openMode,omitempty" ts:"OpenMode"`
	Size        string   `json:"size,omitempty" ts:"ItemSize"`
	AwayURL     string   `json:"awayUrl"`
	StatusCheck *bool    `json:"statusCheck,omitempty"`
	// CheckTimeoutSeconds: 0 is the tile's default wait.
	CheckTimeoutSeconds int    `json:"checkTimeoutSeconds"`
	CheckMustContain    string `json:"checkMustContain"`
	// UpCodes: the codes that count as up, in the tile's own shape (tenet 12); none = the default codes.
	UpCodes []CodeRange `json:"upCodes"`
	// Edited: the results page's Edited mark (today's "edited" override), as the page sets it.
	Edited bool `json:"edited"`
}

// PageIcon is the Edit… icon choice "the page's own icon": the result keeps it as a candidate until Add, which
// saves it through the one door (owner, 2026-11-28; phase 3.7).
const PageIcon = "page"

// ResultAdded: the result is already a tile (a tile has its address), so it is read-only, as today's promoted rows:
// it can't be changed, or ticked into a second tile. Name and URL are its tile's (tileNameSQL, and its address).
type ResultAdded struct {
	Name, URL string
}

func (e *ResultAdded) Plain() string {
	return ChangeRefusedLead + "that result is already a tile on a dashboard, so it can't be changed here any more. " +
		"Change the tile instead"
}
func (e *ResultAdded) Detail() string { return "result is Added: " + trunc(e.URL) }
func (e *ResultAdded) Error() string  { return e.Plain() }

// notAdded refuses a result that isn't there (ErrResultGone) or is already a tile (*ResultAdded).
func notAdded(ctx context.Context, q querier, id int64) error {
	var added int
	var name, address string
	err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM link_tiles t WHERE t.url = coalesce(r.edit_url, r.url)),
  `+tileNameSQL+`, coalesce(edit_url, url) FROM scan_results r WHERE r.id = ?`, id).Scan(&added, &name, &address)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrResultGone
	}
	if err != nil {
		return failure(changeFailed, "finding the result", err)
	}
	if added == 1 {
		return &ResultAdded{Name: name, URL: address}
	}
	return nil
}

// SetResultCategory moves a result to category (a key or "yours:<id>"; "" = Other). A result already a tile
// is read-only (notAdded).
func SetResultCategory(ctx context.Context, db *sql.DB, id int64, category string) error {
	return inTx(ctx, db, func(q querier) error {
		if err := notAdded(ctx, q, id); err != nil {
			return err
		}
		return setCategory(ctx, q, id, category)
	})
}

func setCategory(ctx context.Context, q querier, id int64, category string) error {
	var old sql.NullInt64
	if err := q.QueryRowContext(ctx, `SELECT category_id FROM scan_results WHERE id = ?`, id).Scan(&old); err != nil {
		return failure(changeFailed, "finding the result", err)
	}
	var cat any
	if category != "" {
		c, ok, err := resolveCategory(ctx, q, DiscoveryCategories, category)
		if err != nil {
			return failure(changeFailed, "finding the category", err)
		}
		if !ok {
			return refusedChange(categoryGone, "no category "+trunc(category))
		}
		cat = c
	}
	if _, err := q.ExecContext(ctx, `UPDATE scan_results SET category_id = ?, category_gone = 0 WHERE id = ?`, cat, id); err != nil {
		return failure(changeFailed, "changing the result's category", err)
	}
	if old.Valid {
		if err := sweepThin(ctx, q, DiscoveryCategories, old.Int64); err != nil {
			return failure(changeFailed, "removing a category nothing uses", err)
		}
	}
	return nil
}

func editsRefused(e Edits) error {
	// The tile's own rules, in the words a dashboard save says them (colRefusal, one wording; tenet 12).
	for _, o := range []struct {
		column string
		value  *float64
	}{{"opacity", e.Opacity}, {"text_opacity", e.TextOpacity}, {"icon_opacity", e.IconOpacity}} {
		if rule, detail := colRefusal("items", o.column, o.value); rule != "" {
			return refusedChange(rule+". Move its slider, then try again", detail)
		}
	}
	if e.CheckTimeoutSeconds != 0 {
		if rule, detail := colRefusal("link_tiles", "check_timeout_seconds", &e.CheckTimeoutSeconds); rule != "" {
			return refusedChange(rule, detail)
		}
	}
	switch {
	case e.Name != "" && strings.TrimSpace(e.Name) == "":
		return refusedChange(detectorNoName, "a blank name")
	case e.TextColour != "" && !contains(TextColours, e.TextColour), e.OpenMode != "" && !contains(OpenModes, e.OpenMode),
		e.Size != "" && !contains(Sizes, e.Size):
		return refusedChange(scanBadValue, fmt.Sprintf("edits %+v", e))
	}
	from := map[int]bool{}
	for _, c := range e.UpCodes {
		if c.From < 100 || c.To > 599 || c.From > c.To {
			return refusedChange("each status code range runs from low to high, within 100 to 599", fmt.Sprint(c))
		}
		if from[c.From] {
			return refusedChange("the status codes list the same code twice. Remove one, then try again", fmt.Sprint(c))
		}
		from[c.From] = true
	}
	return nil
}

// SetResultEdits replaces a result's Edit… changes, whole, in one transaction.
func SetResultEdits(ctx context.Context, db *sql.DB, id int64, e Edits) error {
	if err := editsRefused(e); err != nil {
		return err
	}
	return inTx(ctx, db, func(q querier) error {
		if err := notAdded(ctx, q, id); err != nil {
			return err
		}
		return setEdits(ctx, q, id, e)
	})
}

func setEdits(ctx context.Context, q querier, id int64, e Edits) error {
	var old sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT edit_icon_id FROM scan_results WHERE id = ?`, id).Scan(&old)
	if err != nil {
		return failure(changeFailed, "finding the result", err)
	}
	var choice, icon any
	if e.Icon == PageIcon {
		var page sql.NullString
		if err := q.QueryRowContext(ctx, `SELECT page_icon_url FROM scan_results WHERE id = ?`, id).Scan(&page); err != nil {
			return failure(changeFailed, "finding the result's page icon", err)
		}
		if !page.Valid {
			return refusedChange("this page has no icon of its own. Choose another icon", "no page icon")
		}
		choice = PageIcon
	} else if choice, icon, err = categoryIcon(ctx, q, e.Icon); err != nil {
		return err
	}
	var status any
	if e.StatusCheck != nil {
		status = boolInt(*e.StatusCheck)
	}
	if _, err := q.ExecContext(ctx, `UPDATE scan_results SET edit_name = ?, edit_url = ?, edit_description = ?,
  edit_icon_choice = ?, edit_icon_id = ?, edit_colour = ?, edit_opacity = ?, edit_text_opacity = ?, edit_icon_opacity = ?,
  edit_text_colour = ?, edit_icon_backing = ?, edit_open_mode = ?, edit_size = ?, edit_away_url = ?, edit_status_check = ?,
  edit_check_timeout_seconds = ?, edit_check_must_contain = ?, edited = ? WHERE id = ?`,
		nullText(e.Name), nullText(e.URL), nullText(e.Description), choice, icon, nullText(e.Colour), e.Opacity,
		e.TextOpacity, e.IconOpacity, nullText(e.TextColour), nullText(e.IconBacking), nullText(e.OpenMode),
		nullText(e.Size), nullText(e.AwayURL), status, nullCount(e.CheckTimeoutSeconds), nullText(e.CheckMustContain), boolInt(e.Edited), id); err != nil {
		return failure(changeFailed, "writing the result's changes", err)
	}
	if _, err := q.ExecContext(ctx, `DELETE FROM scan_result_up_codes WHERE result_id = ?`, id); err != nil {
		return failure(changeFailed, "replacing the result's status codes", err)
	}
	for _, c := range e.UpCodes {
		if _, err := q.ExecContext(ctx, `INSERT INTO scan_result_up_codes (result_id, from_code, to_code) VALUES (?, ?, ?)`,
			id, c.From, c.To); err != nil {
			return failure(changeFailed, "writing the result's status codes", err)
		}
	}
	if old.Valid {
		if err := sweepThin(ctx, q, "icons", old.Int64); err != nil {
			return failure(changeFailed, "removing an icon nothing uses", err)
		}
	}
	return nil
}

// ResultChange is one change to a result of the latest scan (PATCH /api/discovery/scan/results/{id}): each part
// only when given (nil: left as it is).
type ResultChange struct {
	Choice   *string // none, ticked or ignored
	Category *string // a key or "yours:<id>"; "" = Other
	Edits    *Edits  // the Edit… changes, whole
}

// ChangeResult makes change to result id, all or nothing, in one transaction, and answers the result as it now
// is (read as ReadScan reads it). A result that isn't there is ErrResultGone; one already a tile is refused
// (*ResultAdded). When the change has edits, check is first given the result as it would be with them (the tile
// Add would make from it is checked there, so a refusal is in the tile's words); its error is answered as it is,
// and nothing is kept. A change to the latest scan's working list only: it makes no backup first (owner,
// 2026-12-11, D1 "a").
func ChangeResult(ctx context.Context, db *sql.DB, id int64, change ResultChange, check func(ShownResult) error) (*ShownResult, error) {
	if change.Choice != nil && !contains(ResultChoices, *change.Choice) {
		return nil, refusedChange(scanBadValue, "choice "+strconv.Quote(*change.Choice))
	}
	var shown *ShownResult
	err := inTx(ctx, db, func(q querier) error {
		if err := notAdded(ctx, q, id); err != nil {
			return err
		}
		if change.Edits != nil && check != nil {
			row, err := readResult(ctx, q, id)
			if err != nil {
				return err
			}
			row.Edits = *change.Edits
			if err := check(*row); err != nil {
				return err
			}
		}
		if change.Choice != nil {
			if err := setChoice(ctx, q, id, *change.Choice); err != nil {
				return err
			}
		}
		if change.Category != nil {
			if err := setCategory(ctx, q, id, *change.Category); err != nil {
				return err
			}
		}
		if change.Edits != nil {
			if err := editsRefused(*change.Edits); err != nil {
				return err
			}
			if err := setEdits(ctx, q, id, *change.Edits); err != nil {
				return err
			}
		}
		var err error
		shown, err = readResult(ctx, q, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return shown, nil
}

// readResult is result id as ReadScan reads it, or ErrResultGone. It reads that row only (with its child rows and
// the gateway, whose words a row may carry), never the whole scan: a PATCH reads it twice inside its write
// transaction, and a scan may hold hundreds of results (review 3.7b N7, Pi Zero).
func readResult(ctx context.Context, q querier, id int64) (*ShownResult, error) {
	s := &LatestScan{}
	if err := readResultsOf(ctx, q, s, id); err != nil {
		return nil, readScanFailed("reading the result", err)
	}
	if len(s.Results) == 0 {
		return nil, ErrResultGone
	}
	if err := readGateway(ctx, q, s); err != nil {
		return nil, readScanFailed("reading the gateway", err)
	}
	s.labelGatewayRows()
	s.emptyListsAsLists()
	return &s.Results[0], nil
}

// LeftOut is scanfacts'.
type LeftOut = scanfacts.LeftOut

// AddLeftOut records an address the running scan left out.
func AddLeftOut(ctx context.Context, db *sql.DB, run Run, l LeftOut) error {
	if !contains(LeftOutReasons, l.Reason) || (l.Reason == "status") != (l.HTTPCode != 0) ||
		contains(redirectReasons, l.Reason) != (l.Target != "") || contains(sameHostReasons, l.Reason) != (l.TargetPort != 0) ||
		contains(fetchFailureReasons, l.Reason) != contains(FetchFailures, l.FetchFailure) ||
		!contains(fetchFailureReasons, l.Reason) && l.FetchFailure != "" {
		return refusedScan(scanBadValue, fmt.Sprintf("left out %+v", l))
	}
	return inRun(ctx, db, run, true, func(q querier) error {
		if err := putHost(ctx, q, l.Host, l.HostName); err != nil {
			return err
		}
		if _, err := q.ExecContext(ctx, `INSERT INTO scan_left_out (host, port, path, reason, http_code, target, target_port,
  fetch_failure) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, l.Host, l.Port, l.Path, l.Reason, nullCount(l.HTTPCode), nullText(l.Target),
			nullCount(l.TargetPort), nullText(l.FetchFailure)); err != nil {
			return failure(scanWriteFailed, "writing an address left out", err)
		}
		return nil
	})
}

// Gateway is scanfacts'.
type Gateway = scanfacts.Gateway

// SetGateway records (or replaces) the scan's gateway and its ports.
func SetGateway(ctx context.Context, db *sql.DB, run Run, g Gateway) error {
	if !contains(GatewayStates, g.State) || g.Kind != "" && !contains(GatewayKinds, g.Kind) ||
		(g.State == "not-found" || g.State == "skipped") != contains(GatewayProblems, g.Problem) ||
		g.Problem != "" && !contains(GatewayProblems, g.Problem) {
		return refusedScan(scanBadValue, fmt.Sprintf("gateway %+v", g))
	}
	return inRun(ctx, db, run, true, func(q querier) error {
		var inRange any
		if g.InRange != nil {
			inRange = boolInt(*g.InRange)
		}
		if _, err := q.ExecContext(ctx, `INSERT OR REPLACE INTO scan_gateway (id, address, name, kind, state, problem, in_range)
VALUES (1, ?, ?, ?, ?, ?, ?)`, nullText(g.Address), nullText(g.Name), nullText(g.Kind), g.State, nullText(g.Problem), inRange); err != nil {
			return failure(scanWriteFailed, "writing the gateway", err)
		}
		if _, err := q.ExecContext(ctx, `DELETE FROM scan_gateway_ports`); err != nil {
			return failure(scanWriteFailed, "replacing the gateway's ports", err)
		}
		for i, p := range g.Ports {
			if _, err := q.ExecContext(ctx, `INSERT INTO scan_gateway_ports (position, port) VALUES (?, ?)`, i, p); err != nil {
				return failure(scanWriteFailed, "writing the gateway's ports", err)
			}
		}
		return nil
	})
}

// SlowHost is scanfacts'.
type SlowHost = scanfacts.SlowHost

// SetSlowHost records (or replaces) one slow machine. One that didn't run out of time has at least one
// port that stopped (ruling E).
func SetSlowHost(ctx context.Context, db *sql.DB, run Run, h SlowHost) error {
	if h.Stopped != "" && !contains(SlowHostStops, h.Stopped) || h.Stopped == "" && len(h.Ports) == 0 {
		return refusedScan(scanBadValue, fmt.Sprintf("slow machine %+v", h))
	}
	return inRun(ctx, db, run, true, func(q querier) error {
		if err := putHost(ctx, q, h.Host, h.HostName); err != nil {
			return err
		}
		if _, err := q.ExecContext(ctx, `INSERT OR REPLACE INTO scan_slow_hosts (host, stopped) VALUES (?, ?)`, h.Host,
			nullText(h.Stopped)); err != nil {
			return failure(scanWriteFailed, "writing a slow machine", err)
		}
		if _, err := q.ExecContext(ctx, `DELETE FROM scan_slow_host_ports WHERE host = ?`, h.Host); err != nil {
			return failure(scanWriteFailed, "replacing a slow machine's ports", err)
		}
		for _, p := range h.Ports {
			if _, err := q.ExecContext(ctx, `INSERT INTO scan_slow_host_ports (host, port) VALUES (?, ?)`, h.Host, p); err != nil {
				return failure(scanWriteFailed, "writing a slow machine's ports", err)
			}
		}
		return nil
	})
}

// FileEntry is scanfacts'.
type FileEntry = scanfacts.FileEntry

func fileEntryOK(e FileEntry) bool {
	var reasons []string
	grouped := false
	for _, g := range fileGroupReasons {
		if g.group == e.Group {
			reasons, grouped = g.reasons, true
		}
	}
	return contains(FileGroups, e.Group) && e.Address != "" &&
		(grouped && contains(reasons, e.Reason) || !grouped && e.Reason == "") &&
		(e.Reason == "status") == (e.HTTPCode != 0) && contains(fileTargetReasons, e.Reason) == (e.Target != "") &&
		(e.Reason == "unfinished") == (e.FetchFailure != "") && (e.FetchFailure == "" || contains(FetchFailures, e.FetchFailure)) &&
		(e.Group == "no-answer" || e.Reason == "redirect-no-answer") == contains(NoAnswerCauses, e.NoAnswer) &&
		(e.NoAnswer == "" || contains(NoAnswerCauses, e.NoAnswer)) &&
		(e.Group == "behind") == (e.Name != "") && (e.Reason == "other-path") == (e.Link != "")
}

// AddFileEntries adds entries after those already kept, all or nothing.
func AddFileEntries(ctx context.Context, db *sql.DB, run Run, entries []FileEntry) error {
	for i, e := range entries {
		if !fileEntryOK(e) {
			return refusedScan(scanBadValue, fmt.Sprintf("file entry %d %+v", i, e))
		}
	}
	return inRun(ctx, db, run, true, func(q querier) error {
		var next int
		if err := q.QueryRowContext(ctx, `SELECT coalesce(max(position) + 1, 0) FROM scan_file_entries`).Scan(&next); err != nil {
			return failure(scanWriteFailed, "reading the file's entries", err)
		}
		for i, e := range entries {
			if _, err := q.ExecContext(ctx, `INSERT INTO scan_file_entries (position, file_group, address, reason, http_code, target,
  fetch_failure, no_answer, name, link, no_site_name) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, next+i, e.Group, e.Address,
				nullText(e.Reason), nullCount(e.HTTPCode), nullText(e.Target), nullText(e.FetchFailure), nullText(e.NoAnswer),
				nullText(e.Name), nullText(e.Link), nullText(e.NoSiteName)); err != nil {
				return failure(scanWriteFailed, "writing the file's entries", err)
			}
		}
		return nil
	})
}

// Warning is scanfacts'.
type Warning = scanfacts.Warning

// AddWarning adds a warning to the scan (also to a finished one), once: the same warning again is not added.
// It answers whether it was added.
func AddWarning(ctx context.Context, db *sql.DB, run Run, w Warning) (bool, error) {
	if _, ok := warningKinds[w.Kind]; !ok || w.Count < 0 || w.Total < 0 {
		return false, refusedScan(scanBadValue, "warning kind "+strconv.Quote(w.Kind))
	}
	added := false
	err := inRun(ctx, db, run, false, func(q querier) error {
		var n int
		if err := q.QueryRowContext(ctx, `SELECT count(*) FROM scan_warnings WHERE kind = ? AND subject IS ? AND count IS ?
  AND total IS ? AND detail IS ?`, w.Kind, nullText(w.Subject), nullCount(w.Count), nullCount(w.Total), nullText(w.Detail)).Scan(&n); err != nil {
			return failure(scanWriteFailed, "reading the scan's warnings", err)
		}
		if n > 0 {
			return nil
		}
		if _, err := q.ExecContext(ctx, `INSERT INTO scan_warnings (position, kind, subject, count, total, detail)
VALUES ((SELECT coalesce(max(position) + 1, 0) FROM scan_warnings), ?, ?, ?, ?, ?)`, w.Kind, nullText(w.Subject),
			nullCount(w.Count), nullCount(w.Total), nullText(w.Detail)); err != nil {
			return failure(scanWriteFailed, "writing the scan's warning", err)
		}
		added = true
		return nil
	})
	return added, err
}
