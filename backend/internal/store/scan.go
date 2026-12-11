package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"strconv"
	"strings"
)

// Discovery's latest scan as rows (design §2.11; plan phase 1.7; Task 197, owner: "Latest only, until next").
// Only the latest scan or file check is kept: StartScan deletes the previous one's rows first, in the same
// transaction as the new scan row, so a failed or stopped run never leaves an older one looking current
// (R3), and Clear empties it. "Added" isn't stored: a result is Added while a tile has its address (R15).
//
// A Run names the scan a worker writes for. Every write a worker makes names its Run, and is refused
// (ErrScanReplaced) once a newer scan has started or the scan was cleared, so an old worker still running
// can never write into the new scan. Results, left-outs and the rest are written only while the scan runs
// (ErrScanFinished afterwards); warnings may still be added to a finished scan.
//
// Unwired: today's discovery store (scans and its tables) stays in use until phase 3.7. The picture of a
// page's own icon is held in memory and saved at Add (phase 3.7); only its address is stored here.

// Run names one started scan: a random token stored with it, which never repeats (also across Clear, at the
// same clock value, or with the clock stepped back: review 1, ruling 1), and its start time.
type Run struct {
	Token     int64
	StartedAt int64
}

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
	// ErrScanReplaced: a newer scan started, or the scan was cleared, so this write belongs to no scan.
	ErrScanReplaced = errors.New("this scan was replaced by a newer one or cleared, so what it found wasn't saved")
	// ErrScanFinished: the scan has ended, so it takes no more results.
	ErrScanFinished = errors.New("this scan has already ended, so it takes no more results")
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

// FileFacts are what a file check's upload read from its file (today's FileUploadNotes).
type FileFacts struct {
	Found, NotRead, NmapOther, NmapSkipped                                              int
	NmapUnreadable, CaddyUnreadable, JSONUnreadable, NPMUnreadable, CaddyNoSites        bool
	ProxyLocal, ProxyNotPaired, ProxyNoAddress, ProxyTooDeep, ProxySites, ProxyPatterns int
}

// values are the facts in fileFacts' column order.
func (f *FileFacts) values() []any {
	return []any{f.Found, f.NotRead, f.NmapOther, f.NmapSkipped, boolInt(f.NmapUnreadable), boolInt(f.CaddyUnreadable),
		boolInt(f.JSONUnreadable), boolInt(f.NPMUnreadable), boolInt(f.CaddyNoSites), f.ProxyLocal, f.ProxyNotPaired,
		f.ProxyNoAddress, f.ProxyTooDeep, f.ProxySites, f.ProxyPatterns}
}

// NewScan is a scan or file check to start.
type NewScan struct {
	Source      string // "network" or "file"
	Ranges      string // a network scan's addresses, as typed
	Intensity   string // a network scan's
	DomainTried string // a network scan's Your domain; "" when it was off
	File        *FileFacts
	At          int64 // HOPS's clock
}

// StartScan deletes the previous scan's rows, then writes the new scan as running, in one transaction: all
// of it or (an error) nothing, so the old scan is then still there, as old as it was.
func StartScan(ctx context.Context, db *sql.DB, n NewScan) (Run, error) {
	switch {
	case n.At <= 0:
		return Run{}, refusedScan(scanBadValue, "no start time")
	case n.Source == "network" && (n.Ranges == "" || !contains(ScanIntensities, n.Intensity) || n.File != nil):
		return Run{}, refusedScan(scanBadValue, "a network scan needs its range and intensity, and no file facts")
	case n.Source == "file" && (n.File == nil || n.Ranges != "" || n.Intensity != "" || n.DomainTried != ""):
		return Run{}, refusedScan(scanBadValue, "a file check needs its facts, and no range, intensity or domain")
	case n.Source != "network" && n.Source != "file":
		return Run{}, refusedScan(scanBadValue, "source "+strconv.Quote(n.Source))
	}
	token, err := newRunToken()
	if err != nil {
		return Run{}, failure(scanWriteFailed, "making the scan's run token", err)
	}
	run := Run{Token: token, StartedAt: n.At}
	err = inTxAs(ctx, db, scanWriteFailed, func(q querier) error {
		if err := clearScan(ctx, q); err != nil {
			return err
		}
		cols := []string{"id", "source", "ranges", "intensity", "domain_tried", "state", "started_at", "run_token"}
		args := []any{1, n.Source, nullText(n.Ranges), nullText(n.Intensity), nullText(n.DomainTried), "running", run.StartedAt,
			run.Token}
		if n.File != nil {
			for _, f := range fileFacts {
				cols = append(cols, f.col)
			}
			args = append(args, n.File.values()...)
		}
		marks := strings.TrimSuffix(strings.Repeat("?, ", len(cols)), ", ")
		if _, err := q.ExecContext(ctx, `INSERT INTO scan (`+strings.Join(cols, ", ")+`) VALUES (`+marks+`)`, args...); err != nil {
			return failure(scanWriteFailed, "writing the new scan", err)
		}
		return nil
	})
	return run, err
}

// ClearScan empties the latest scan (Clear on Settings › Discovery).
func ClearScan(ctx context.Context, db *sql.DB) error {
	return inTxAs(ctx, db, changeFailed, func(q querier) error { return clearScan(ctx, q) })
}

// clearScan deletes every row of the scan tables inside q, then the thin rows of built-ins only the
// results used (decision 2).
func clearScan(ctx context.Context, q querier) error {
	if _, err := deleteResults(ctx, q, `1`); err != nil {
		return err
	}
	for _, t := range []string{"scan_slow_host_ports", "scan_slow_hosts", "scan_left_out", "scan_hosts",
		"scan_gateway_ports", "scan_gateway", "scan_file_entries", "scan_warnings", "scan"} {
		if _, err := q.ExecContext(ctx, `DELETE FROM `+t); err != nil {
			return failure(scanWriteFailed, "removing the previous scan's "+t, err)
		}
	}
	return nil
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

// ScanEnd is how a scan ended.
type ScanEnd struct {
	State            string // complete, cancelled or failed
	Failure          string // a failed scan's ScanFailures kind (its technical side goes to HOPS's log where it fails)
	TimeLimitMinutes int    // a time-limit failure's limit
	At               int64
}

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

// DomainCheck is what trying a result's link on Your domain found (ruling F).
type DomainCheck struct {
	Outcome    string // one of DomainChecks
	URL        string // the link tried (its host is the name tried)
	AddressURL string // the row's link by its address
	App        string // different: what answered instead ("" = not recognised)
	Why        string // no-answer: one of DomainWhys ("" = not said)
	Target     string // redirect: where it sends visitors
	Port       int    // used-by-port: the port whose row uses the link
	Name       string // read: the name tried
	Words      string // read
}

// ResultPath is another path of a file check's row, and whether it was checked.
type ResultPath struct {
	URL     string
	Checked bool
}

// NewResult is one result to add.
type NewResult struct {
	Host, HostName string
	Port           int // 0: a passive answer with no port
	URL            string
	Detector       string // a built-in key (core/plex, passive/mdns, file/site…) or "yours:<id>"
	Confidence     string
	Category       string // a discovery category's key or "yours:<id>"; "" = Other
	Name           string
	Description    string
	Icon           string // the icon its tile gets: "" nothing, a built-in key or "yours:<id>"
	PageIconURL    string // the page's own icon's address
	HTTPStatus     int
	Server         string
	NameSource     string
	FileAddress    string
	NoSiteName     string
	PathWord       bool
	Paths          []ResultPath
	Behind         []string
	Domain         *DomainCheck
}

func checkDomain(dc *DomainCheck) error {
	if dc == nil {
		return nil
	}
	if !contains(DomainChecks, dc.Outcome) || dc.URL == "" || dc.AddressURL == "" ||
		dc.App != "" && dc.Outcome != "different" || dc.Why != "" && (dc.Outcome != "no-answer" || !contains(DomainWhys, dc.Why)) ||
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
  domain_check, domain_url, domain_address_url, domain_app, domain_why, domain_target, domain_port, category_gone)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			r.Host, nullCount(r.Port), r.URL, det, r.Confidence, cat, r.Name, nullText(r.Description), choice, icon,
			nullText(r.PageIconURL), nullCount(r.HTTPStatus), nullText(r.Server), nullText(r.NameSource), nullText(r.FileAddress),
			nullText(r.NoSiteName), boolInt(r.PathWord), nullText(dc.Outcome), nullText(dc.URL), nullText(dc.AddressURL),
			nullText(dc.App), nullText(dc.Why), nullText(dc.Target), nullCount(dc.Port), gone)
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

// SetResultDomain changes a result's domain check, and its link when link isn't "": a row already Added (a tile
// has its link) keeps its link, as today. It answers whether the link changed.
func SetResultDomain(ctx context.Context, db *sql.DB, run Run, id int64, link string, dc DomainCheck) (bool, error) {
	if err := checkDomain(&dc); err != nil {
		return false, err
	}
	changed := false
	err := inRun(ctx, db, run, true, func(q querier) error {
		r, err := q.ExecContext(ctx, `UPDATE scan_results SET domain_check = ?, domain_url = ?, domain_address_url = ?,
  domain_app = ?, domain_why = ?, domain_target = ?, domain_port = ? WHERE id = ?`, dc.Outcome, dc.URL, dc.AddressURL,
			nullText(dc.App), nullText(dc.Why), nullText(dc.Target), nullCount(dc.Port), id)
		if err != nil {
			return failure(scanWriteFailed, "writing the result's domain check", err)
		}
		if n, err := r.RowsAffected(); err != nil {
			return failure(scanWriteFailed, "writing the result's domain check", err)
		} else if n == 0 {
			return ErrResultGone
		}
		if link == "" {
			return nil
		}
		r, err = q.ExecContext(ctx, `UPDATE scan_results SET url = ? WHERE id = ? AND NOT EXISTS
  (SELECT 1 FROM link_tiles WHERE url = coalesce(scan_results.edit_url, scan_results.url))`, link, id)
		if err != nil {
			return failure(scanWriteFailed, "changing the result's link", err)
		}
		n, err := r.RowsAffected()
		if err != nil {
			return failure(scanWriteFailed, "changing the result's link", err)
		}
		changed = n == 1
		return nil
	})
	return changed, err
}

// SetResultChoice ticks, ignores or clears a result.
func SetResultChoice(ctx context.Context, db *sql.DB, id int64, choice string) error {
	if !contains(ResultChoices, choice) {
		return refusedChange(scanBadValue, "choice "+strconv.Quote(choice))
	}
	return inTx(ctx, db, func(q querier) error {
		if err := notAdded(ctx, q, id); err != nil {
			return err
		}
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
	})
}

// Edits are the admin's Edit… changes to a result (today curate_overrides): empty = HOPS's suggestion.
type Edits struct {
	Name, URL, Description string
	Icon                   string // "" nothing changed, "none" No icon, a built-in key or "yours:<id>"
	Colour                 string
	Opacity, TextOpacity   *float64
	IconOpacity            *float64
	TextColour             string
	IconBacking            string
	OpenMode               string
	Size                   string
	AwayURL                string
	StatusCheck            *bool
	CheckTimeoutSeconds    int
	CheckMustContain       string
	UpCodes                [][2]int
	// Edited: the results page's Edited mark (today's "edited" override), as the page sets it.
	Edited bool
}

// PageIcon is the Edit… icon choice "the page's own icon": the result keeps it as a candidate until Add, which
// saves it through the one door (owner, 2026-11-28; phase 3.7).
const PageIcon = "page"

// notAdded refuses a result that isn't there (ErrResultGone) or is already a tile (a tile has its address):
// an Added result is read-only, as today's promoted rows, so it can't be changed or ticked into a second tile.
func notAdded(ctx context.Context, q querier, id int64) error {
	var added int
	err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM link_tiles t WHERE t.url = coalesce(r.edit_url, r.url))
FROM scan_results r WHERE r.id = ?`, id).Scan(&added)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrResultGone
	}
	if err != nil {
		return failure(changeFailed, "finding the result", err)
	}
	if added == 1 {
		return refusedChange("that result is already a tile on a dashboard, so it can't be changed here any more. "+
			"Change the tile instead", "result is Added")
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
	})
}

func editsRefused(e Edits) error {
	for _, o := range []*float64{e.Opacity, e.TextOpacity, e.IconOpacity} {
		if o != nil && (*o < 0 || *o > 1) {
			return refusedChange("an opacity is from 0 to 1. Move its slider, then try again", fmt.Sprint(*o))
		}
	}
	switch {
	case e.Name != "" && strings.TrimSpace(e.Name) == "":
		return refusedChange(detectorNoName, "a blank name")
	case e.TextColour != "" && !contains(TextColours, e.TextColour), e.OpenMode != "" && !contains(OpenModes, e.OpenMode),
		e.Size != "" && !contains(Sizes, e.Size):
		return refusedChange(scanBadValue, fmt.Sprintf("edits %+v", e))
	case e.CheckTimeoutSeconds < 0 || e.CheckTimeoutSeconds > configdoc.MaxTileTimeoutSeconds:
		return refusedChange(fmt.Sprintf("the check's wait is from 1 to %d seconds", configdoc.MaxTileTimeoutSeconds),
			strconv.Itoa(e.CheckTimeoutSeconds))
	}
	for _, c := range e.UpCodes {
		if c[0] < 100 || c[1] > 599 || c[0] > c[1] {
			return refusedChange("each status code range runs from low to high, within 100 to 599", fmt.Sprint(c))
		}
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
				id, c[0], c[1]); err != nil {
				return failure(changeFailed, "writing the result's status codes", err)
			}
		}
		if old.Valid {
			if err := sweepThin(ctx, q, "icons", old.Int64); err != nil {
				return failure(changeFailed, "removing an icon nothing uses", err)
			}
		}
		return nil
	})
}

// LeftOut is an address that answered but isn't listed, with why.
type LeftOut struct {
	Host, HostName string
	Port           int
	Path           string
	Reason         string // one of LeftOutReasons
	HTTPCode       int    // status
	Target         string // the redirects
	TargetPort     int    // a redirect to the same machine
	FetchFailure   string // unfinished, redirect-dead
	Words          string // read
}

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

// Gateway is what the scan did with this computer's gateway.
type Gateway struct {
	Address, Name, Kind, State, Problem string
	InRange                             *bool // nil where the state doesn't check it
	Ports                               []int // that answered, in the order tried
	ProblemWords                        string
}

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

// SlowHost is a machine the scan ran out of time on, or whose ports stopped answering.
type SlowHost struct {
	Host, HostName string
	Stopped        string // checks, ports, or "" (it didn't run out of time)
	Ports          []int  // the ports that stopped answering
}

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

// FileEntry is an address of a file check that didn't become a row, in its group, with why.
type FileEntry struct {
	Group        string // one of FileGroups
	Address      string // "" only when a backup left it out (read)
	Reason       string
	HTTPCode     int
	Target       string
	FetchFailure string
	NoAnswer     string
	Name         string
	Link         string
	NoSiteName   string
	Words        string // read
}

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

// Warning is one of the scan's warnings, as a fact.
type Warning struct {
	Kind         string
	Subject      string
	Count, Total int
	Detail       string // a cause its words name, in brackets (warningWordsIn)
	Known        bool   // read: a kind HOPS names
	Words        string // read
}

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
