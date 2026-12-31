package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// addressKey orders machines as the lists do: an IPv4 address by its number,
// so 192.168.1.2 comes before 192.168.1.10; anything else after them (review 1, finding 11).
func addressKey(host string) uint64 {
	if ip := net.ParseIP(host).To4(); ip != nil {
		return uint64(ip[0])<<24 | uint64(ip[1])<<16 | uint64(ip[2])<<8 | uint64(ip[3])
	}
	return 1 << 32
}

// beforeByAddress is "a comes before b" by address order, then the address's text.
func beforeByAddress(a, b string) (less, same bool) {
	if ka, kb := addressKey(a), addressKey(b); ka != kb {
		return ka < kb, false
	}
	if a != b {
		return a < b, false
	}
	return false, true
}

// LatestScan is the latest scan or file check, whole, with its words (owner, item 5). It is also its wire form
// (GET /api/discovery/scan, phase 3.7b; generated into the browser's wire.ts): its lists are sent as [] when
// empty, never null, and its times as UTC ending in Z (tenet 13).
type LatestScan struct {
	Source      string `json:"source" ts:"DiscoveryScanSource"`
	Ranges      string `json:"ranges,omitempty"`
	Intensity   string `json:"intensity,omitempty" ts:"DiscoveryScanIntensity"`
	DomainTried string `json:"domainTried,omitempty"`
	State       string `json:"state" ts:"DiscoveryScanState"`
	// StartedAt, FinishedAt: HOPS's clock (milliseconds); sent as Started, Finished.
	StartedAt, FinishedAt int64         `json:"-"`
	Started               string        `json:"startedAt"`
	Finished              string        `json:"finishedAt,omitempty"` // "" while it runs
	ProgressTotal         int           `json:"progressTotal"`
	ProgressDone          int           `json:"progressDone"`
	Failure               string        `json:"failure,omitempty"`
	TimeLimitMinutes      int           `json:"timeLimitMinutes,omitempty"`
	FailureWords          string        `json:"failureWords,omitempty"` // "" unless it failed
	WarningsLost          bool          `json:"warningsLost"`
	WarningsLostWords     string        `json:"warningsLostWords,omitempty"` // "" unless WarningsLost
	File                  *ScanFile     `json:"file,omitempty"`
	Results               []ShownResult `json:"results"`
	LeftOut               []LeftOut     `json:"leftOut"`
	Gateway               *Gateway      `json:"gateway,omitempty"`
	SlowHosts             []SlowHost    `json:"slowHosts"`
	FileEntries           []FileEntry   `json:"fileEntries"`
	// FileGroupCounts is worked out from FileEntries: 0 when none; a group whose addresses couldn't all be saved
	// is absent (unknown, never 0; countFile).
	FileGroupCounts map[string]int `json:"fileGroupCounts"`
	Warnings        []Warning      `json:"warnings"`
	// OutOfTimeWords names the machines the scan ran out of time on (SlowHosts with a Stopped), in the words
	// Diagnostics uses; "" for none. The scan's page shows it with its warnings (phase 3.7b b16).
	OutOfTimeWords string `json:"outOfTimeWords,omitempty"`
	// Icons are the entries of the icons the results point at (found, and chosen in Edit…), so the page draws one of
	// yours from its address, as the detectors list does (b16); [] for none.
	Icons []PictureEntry `json:"icons"`
	// RunToken names the run this scan is (0: none): what HOPS holds in memory for it is found by it. Never sent.
	RunToken int64 `json:"-"`
}

// ScanFile is a file check's own part of the latest scan: what the upload read from the file, and the counts line.
type ScanFile struct {
	FileFacts
	// CountsWords: where the file's addresses went, in one sentence, worded from the tables' counts once the check
	// has ended (fileCountsWords; only the groups that aren't 0); "" while it runs. A group whose count isn't known is
	// "an unknown number".
	CountsWords string `json:"countsWords,omitempty"`
}

// ShownResult is a result as read: what was found, the admin's choice and edits, and whether it is Added.
type ShownResult struct {
	ID          int64        `json:"id"`
	Host        string       `json:"host"`
	HostName    string       `json:"hostName"`
	Port        int          `json:"port"` // 0: a passive answer with no port
	URL         string       `json:"url"`
	Detector    string       `json:"detector"` // a built-in key, or "yours:<id>"
	Confidence  string       `json:"confidence" ts:"DetectorConfidence"`
	Category    string       `json:"category"` // a key or "yours:<id>"; "" = Other
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Icon        string       `json:"icon"` // the icon its tile gets: "" none found, a built-in key or "yours:<id>"
	PageIconURL string       `json:"pageIconUrl"`
	HTTPCode    int          `json:"httpCode"`
	Server      string       `json:"server"`
	NameSource  string       `json:"nameSource"`
	FileAddress string       `json:"fileAddress"`
	NoSiteName  string       `json:"noSiteName"`
	PathWord    bool         `json:"pathWord"`
	Paths       []ResultPath `json:"paths"`
	Behind      []string     `json:"behind"`
	Choice      string       `json:"choice" ts:"DiscoveryResultChoice"`
	Edits       Edits        `json:"edits"`
	Domain      *DomainCheck `json:"domain,omitempty"`
	// CategoryNote: its category was deleted while the scan ran, so it is in Other (today's note); "" otherwise.
	CategoryNote string `json:"categoryNote,omitempty"`
	// NotRecognised: no app's detector recognised this result (a fallback detector's row, or a file's site no detector
	// knew), so its row offers Create detector and Diagnostics lists it (fallbackKeys, the one list). Worked out when
	// the row is read, not stored.
	NotRecognised bool `json:"notRecognised"`
	// GatewayNote: this row is on this computer's gateway and the scan checked it: the gateway's words ("Your
	// router (this computer's gateway)"); "" otherwise (labelGatewayRows).
	GatewayNote string `json:"gatewayNote,omitempty"`
	// Added: a tile has this result's own address (the one HOPS found, never one typed in Edit…), worked out now by
	// the one "same address" rule (linkkey.Key; R15). A row whose typed address is a tile's isn't Added: the browser
	// marks it Already a tile, and it can still be changed (controller, 2026-12-12).
	Added bool `json:"added"`
	// PageIconHeld: HOPS holds the picture of this row's page icon in memory from the scan, so the browser may ask
	// HOPS for it (GET /api/discovery/scan/results/{id}/page-icon); never the page icon address itself (R1). Not
	// stored: the routes fill it from the engine's memory (false after a restart, or past what HOPS holds).
	PageIconHeld bool `json:"pageIconHeld"`
	// Internet: a file check's row of an internet site: Add fetches its page icon again only from the internet
	// (never sent to the browser).
	Internet bool `json:"-"`
	// CertNotValid: a file check's row of an internet site whose security certificate isn't valid (owner ruling
	// N1, 2026-12-12), or, when the check has the warning WarnCertsNotChecked, couldn't be checked: its name is from its address and nothing came from its page; the row says so.
	CertNotValid bool `json:"certNotValid"`
}

// ReadScan reads the latest scan, whole, in one read-only transaction, so what a running scan writes in between can't
// give a mixed view; nil when there is none (never scanned, or cleared).
func ReadScan(ctx context.Context, db *sql.DB) (*LatestScan, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, readScanFailed("starting the read", err)
	}
	defer func() { _ = tx.Rollback() }() // a read: nothing to keep, and a rollback can't lose anything
	return readScan(ctx, tx)
}

// readScan is ReadScan in the caller's transaction.
func readScan(ctx context.Context, q querier) (*LatestScan, error) {
	s := &LatestScan{}
	var ranges, intensity, domain, failure sql.NullString
	var finished, limit, token sql.NullInt64
	var lost int
	f := make([]sql.NullInt64, len(fileFacts))
	targets := []any{&s.Source, &ranges, &intensity, &domain, &s.State, &s.StartedAt, &finished, &s.ProgressTotal,
		&s.ProgressDone, &failure, &limit, &lost, &token}
	var cols []string
	for i, ff := range fileFacts {
		targets = append(targets, &f[i])
		cols = append(cols, ff.col)
	}
	err := q.QueryRowContext(ctx, `SELECT source, ranges, intensity, domain_tried, state, started_at, finished_at,
  progress_total, progress_done, failure, time_limit_minutes, warnings_lost, run_token, `+strings.Join(cols, ", ")+
		` FROM scan WHERE id = 1`).Scan(targets...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, readScanFailed("reading the scan", err)
	}
	s.Ranges, s.Intensity, s.DomainTried = ranges.String, intensity.String, domain.String
	s.FinishedAt, s.Failure, s.TimeLimitMinutes, s.RunToken = finished.Int64, failure.String, int(limit.Int64), token.Int64
	s.Started = hopstime.Stamp(time.UnixMilli(s.StartedAt))
	if finished.Valid {
		s.Finished = hopstime.Stamp(time.UnixMilli(s.FinishedAt))
	}
	if s.Failure != "" {
		s.FailureWords = scanFailureWords(s.Failure, s.Source, s.TimeLimitMinutes)
	}
	if s.WarningsLost = lost == 1; s.WarningsLost {
		s.WarningsLostWords = WarningsLostWords
	}
	if s.Source == "file" {
		n := func(i int) int { return int(f[i].Int64) }
		b := func(i int) bool { return f[i].Int64 == 1 }
		s.File = &ScanFile{FileFacts: FileFacts{Found: n(0), NotRead: n(1), NmapOther: n(2), NmapSkipped: n(3), NmapUnread: b(4),
			CaddyUnread: b(5), JSONUnread: b(6), NPMUnread: b(7), CaddyNoSites: b(8),
			ProxyNotPaired: n(9), ProxyNoAddress: n(10), ProxyTooDeep: n(11), ProxySites: n(12), ProxyPatterns: n(13)}}
	}
	for _, step := range []struct {
		what string
		fn   func(context.Context, querier, *LatestScan) error
	}{{"the results", readResults}, {"the addresses left out", readLeftOut},
		{"the gateway", readGateway}, {"the slow machines", readSlowHosts}, {"the file's addresses", readFileEntries},
		{"the warnings", readWarnings}, {"the results' icons", readResultIconEntries}} {
		if err := step.fn(ctx, q, s); err != nil {
			return nil, readScanFailed("reading "+step.what, err)
		}
	}
	s.labelGatewayRows()
	s.nameOutOfTime()
	s.countFile(s.Warnings)
	s.emptyListsAsLists()
	return s, nil
}

// nameOutOfTime words the machines the scan ran out of time on (a slow machine whose ports only stopped answering
// ran out of no time), in address order.
func (s *LatestScan) nameOutOfTime() {
	var hosts []string
	for _, h := range s.SlowHosts {
		if h.Stopped != "" {
			hosts = append(hosts, h.Host)
		}
	}
	s.OutOfTimeWords = discovery.OutOfTimeWarning(hosts)
}

// readResultIconEntries is the entry of every icon a result points at, found or chosen in Edit… (as
// readDetectorIconEntries reads the detectors'), a built-in app icon's with its address (FillBuiltInAddresses, as
// the dashboards' read gives it).
func readResultIconEntries(ctx context.Context, q querier, s *LatestScan) error {
	err := eachRow(ctx, q, `SELECT ic.id, ic.builtin_key, ic.name, pf.sha256, pf.media_type
FROM icons ic LEFT JOIN picture_files pf ON pf.sha256 = ic.picture_sha256
WHERE ic.id IN (SELECT icon_id FROM scan_results WHERE icon_id IS NOT NULL
  UNION SELECT edit_icon_id FROM scan_results WHERE edit_icon_id IS NOT NULL) ORDER BY ic.id`, func(sc scanner) error {
		var id int64
		var key, name, sha, media sql.NullString
		if err := sc.Scan(&id, &key, &name, &sha, &media); err != nil {
			return err
		}
		e := PictureEntry{Ref: pictureRef(key, id), Name: name.String}
		if sha.Valid {
			e.Address = picturesAddress(sha.String, media.String)
		}
		s.Icons = append(s.Icons, e)
		return nil
	})
	if err != nil {
		return err
	}
	return FillBuiltInAddresses(s.Icons, nil)
}

// gatewayChecked are the gateway's states in which the scan checked it (or was to, and stopped first): only then
// is it this scan's gateway row. A skipped (not-home) or not-found (never-scans) gateway carries its address only
// so its words can name it, and an excluded one was left out by the range (phase 3.7a, a5).
var gatewayChecked = []string{discovery.GatewayNotChecked, discovery.GatewayChecked, discovery.GatewayStopped,
	discovery.GatewayOutOfTime}

// labelGatewayRows puts the gateway's words on its rows, in the results and the addresses left out, when the
// scan checked it (gatewayChecked); never on any other row.
func (s *LatestScan) labelGatewayRows() {
	g := s.Gateway
	if g == nil || g.Address == "" || !contains(gatewayChecked, g.State) {
		return
	}
	note := discovery.GatewayRowNote(g.Kind)
	for i := range s.Results {
		if s.Results[i].Host == g.Address {
			s.Results[i].GatewayNote = note
		}
	}
	for i := range s.LeftOut {
		if s.LeftOut[i].Host == g.Address {
			s.LeftOut[i].GatewayNote = note
		}
	}
}

// TakeUnsaved is ws worded as this scan's own warnings are (a file check's as a check's); none for none. For the
// warnings the tables couldn't take, which HOPS holds in memory: they count as the scan's own (a file check whose
// addresses couldn't be saved knows no group's count, countFile).
func (s *LatestScan) TakeUnsaved(ws []Warning) []Warning {
	if len(ws) == 0 {
		return nil
	}
	c := s.wordsContext()
	out := make([]Warning, len(ws))
	for i, w := range ws {
		w.Words, w.Known = warningWordsIn(w, c)
		out[i] = w
	}
	s.countFile(out)
	return out
}

// countFile words a file check's counts line, once it has ended. If ws says some of the file's addresses couldn't
// be saved, no group counted from them is known (each absent, "an unknown number"). The addresses not read keep their count: it is the upload's own (readFileEntries), not the saved
// addresses'.
func (s *LatestScan) countFile(ws []Warning) {
	if s.File == nil {
		return
	}
	if slices.ContainsFunc(ws, func(w Warning) bool { return w.Kind == scanfacts.WarnFileEntriesNotSaved }) {
		for g := range s.FileGroupCounts {
			if g != discovery.FileGroupNotRead {
				delete(s.FileGroupCounts, g)
			}
		}
	}
	if s.State == discovery.StateRunning {
		return
	}
	rows := 0
	for _, r := range s.Results {
		if !r.PathWord {
			rows++
		}
	}
	limited := 0
	for _, e := range s.FileEntries {
		if e.Reason == scanfacts.FileAddressLimit {
			limited++
		}
	}
	s.File.CountsWords = fileCountsWords(s.File.Found, rows, s.FileGroupCounts, limited)
}

// emptyListsAsLists makes every list s sends an empty list rather than none, so the wire never says null for
// "there are none".
func (s *LatestScan) emptyListsAsLists() {
	s.Results = orEmpty(s.Results)
	s.LeftOut = orEmpty(s.LeftOut)
	s.SlowHosts = orEmpty(s.SlowHosts)
	s.Icons = orEmpty(s.Icons)
	s.FileEntries = orEmpty(s.FileEntries)
	s.Warnings = orEmpty(s.Warnings)
	for i := range s.Results {
		r := &s.Results[i]
		r.Paths, r.Behind, r.Edits.UpCodes = orEmpty(r.Paths), orEmpty(r.Behind), orEmpty(r.Edits.UpCodes)
	}
	if s.Gateway != nil {
		s.Gateway.Ports = orEmpty(s.Gateway.Ports)
	}
	for i := range s.SlowHosts {
		s.SlowHosts[i].Ports = orEmpty(s.SlowHosts[i].Ports)
	}
}

// orEmpty is l, or an empty list when it is none.
func orEmpty[T any](l []T) []T {
	if l == nil {
		return []T{}
	}
	return l
}

func readScanFailed(step string, err error) error { return failure(scanReadFailed, step, err) }

func readResults(ctx context.Context, q querier, s *LatestScan) error {
	return readResultsOf(ctx, q, s, 0)
}

// readResultsOf reads the results into s: every one, or only result only (> 0) with its child rows (readResult: a
// change to one row reads that row, not the whole scan; review 3.7b N7).
func readResultsOf(ctx context.Context, q querier, s *LatestScan, only int64) error {
	at := map[int64]int{}
	loadBuiltInNames() // fallbackKeys, for NotRecognised
	// Added: a tile has the row's own address (never one typed in Edit…), by the one rule (linkkey.Key).
	tiles, err := tileLinkKeys(ctx, q)
	if err != nil {
		return err
	}
	where, child, args := "", "", []any{}
	if only > 0 {
		where, child, args = "WHERE r.id = ?\n", "WHERE result_id = ? ", []any{only}
	}
	err = eachRow(ctx, q, `SELECT r.id, r.host, coalesce(h.name, ''), coalesce(r.port, 0), r.url, coalesce(d.builtin_key, ''),
  d.id, r.confidence, coalesce(c.builtin_key, ''), r.category_id, r.name, coalesce(r.description, ''),
  coalesce(r.icon_choice, ''), coalesce(ic.builtin_key, ''), r.icon_id, coalesce(r.page_icon_url, ''),
  coalesce(r.http_code, 0), coalesce(r.server, ''), coalesce(r.name_source, ''), coalesce(r.file_address, ''),
  coalesce(r.no_site_name, ''), r.path_word, r.internet, r.cert_not_valid, r.choice,
  coalesce(r.edit_name, ''), coalesce(r.edit_url, ''), r.edit_description, coalesce(r.edit_icon_choice, ''),
  coalesce(ei.builtin_key, ''), r.edit_icon_id, coalesce(r.edit_colour, ''), r.edit_opacity, r.edit_text_opacity,
  r.edit_icon_opacity, coalesce(r.edit_text_colour, ''), coalesce(r.edit_icon_backing, ''), coalesce(r.edit_open_mode, ''),
  coalesce(r.edit_size, ''), coalesce(r.edit_away_url, ''), r.edit_status_check, coalesce(r.edit_check_timeout_seconds, 0),
  coalesce(r.edit_check_must_contain, ''),
  coalesce(r.domain_check, ''), coalesce(r.domain_url, ''), coalesce(r.domain_address_url, ''), coalesce(r.domain_app, ''),
  coalesce(r.domain_error_code, 0), coalesce(r.domain_why, ''), coalesce(r.domain_target, ''), coalesce(r.domain_port, 0),
  r.edited, r.category_gone
FROM scan_results r JOIN scan_hosts h ON h.address = r.host JOIN detectors d ON d.id = r.detector_id
  LEFT JOIN discovery_categories c ON c.id = r.category_id LEFT JOIN icons ic ON ic.id = r.icon_id
  LEFT JOIN icons ei ON ei.id = r.edit_icon_id
`+where+`ORDER BY r.id`, func(sc scanner) error {
		var r ShownResult
		var detKey, catKey, iconChoice, iconKey, editChoice, editKey string
		var detID int64
		var catID, iconID, editIconID, status sql.NullInt64
		var pathWord, internet, certNotValid, added, edited, gone int
		var dc DomainCheck
		e := &r.Edits
		if err := sc.Scan(&r.ID, &r.Host, &r.HostName, &r.Port, &r.URL, &detKey, &detID, &r.Confidence, &catKey, &catID,
			&r.Name, &r.Description, &iconChoice, &iconKey, &iconID, &r.PageIconURL, &r.HTTPCode, &r.Server, &r.NameSource,
			&r.FileAddress, &r.NoSiteName, &pathWord, &internet, &certNotValid, &r.Choice,
			&e.Name, &e.URL, &e.Description, &editChoice, &editKey, &editIconID, &e.Colour, &e.Opacity, &e.TextOpacity,
			&e.IconOpacity, &e.TextColour, &e.IconBacking, &e.OpenMode, &e.Size, &e.AwayURL, &status, &e.CheckTimeoutSeconds,
			&e.CheckMustContain,
			&dc.Outcome, &dc.URL, &dc.AddressURL, &dc.App, &dc.ErrorCode, &dc.Why, &dc.Target, &dc.Port, &edited, &gone); err != nil {
			return err
		}
		if isTileAddress(tiles, r.URL) {
			added = 1
		}
		r.Detector = detKey
		if detKey == "" {
			r.Detector = YoursDetectorRef(detID)
		}
		r.NotRecognised = fallbackKeys[r.Detector]
		if catID.Valid {
			r.Category = pointerOf("icon", catKey, catID)
		}
		r.Icon = pointerOf(iconChoice, iconKey, iconID)
		e.Icon = pointerOf(editChoice, editKey, editIconID)
		if editChoice == PageIcon {
			e.Icon = PageIcon
		}
		if status.Valid {
			on := status.Int64 == 1
			e.StatusCheck = &on
		}
		r.PathWord, r.Added, e.Edited, r.Internet = pathWord == 1, added == 1, edited == 1, internet == 1
		r.CertNotValid = certNotValid == 1
		if gone == 1 {
			r.CategoryNote = discovery.CategoryNote("")
		}
		if dc.Outcome != "" {
			dc.Name = domainName(dc.URL)
			current := r.URL
			if e.URL != "" {
				current = e.URL
			}
			dc.Words = domainWords(dc, current)
			r.Domain = &dc
		}
		at[r.ID] = len(s.Results)
		s.Results = append(s.Results, r)
		return nil
	}, args...)
	if err != nil {
		return err
	}
	if err := eachRow(ctx, q, `SELECT result_id, url FROM scan_result_paths `+child+`ORDER BY result_id, position`, func(sc scanner) error {
		var id int64
		var p ResultPath
		if err := sc.Scan(&id, &p.URL); err != nil {
			return err
		}
		return appendTo(at, id, "path", func(i int) { s.Results[i].Paths = append(s.Results[i].Paths, p) })
	}, args...); err != nil {
		return err
	}
	if err := eachRow(ctx, q, `SELECT result_id, address FROM scan_result_behind `+child+`ORDER BY result_id, position`, func(sc scanner) error {
		var id int64
		var a string
		if err := sc.Scan(&id, &a); err != nil {
			return err
		}
		return appendTo(at, id, "address behind", func(i int) { s.Results[i].Behind = append(s.Results[i].Behind, a) })
	}, args...); err != nil {
		return err
	}
	return eachRow(ctx, q, `SELECT result_id, from_code, to_code FROM scan_result_up_codes `+child+`ORDER BY result_id, from_code`, func(sc scanner) error {
		var id int64
		var c [2]int
		if err := sc.Scan(&id, &c[0], &c[1]); err != nil {
			return err
		}
		return appendTo(at, id, "status code range", func(i int) {
			s.Results[i].Edits.UpCodes = append(s.Results[i].Edits.UpCodes, CodeRange{From: c[0], To: c[1]})
		})
	}, args...)
}

// appendTo adds a child row to its result; a child of a result that isn't there is damage, never dropped quietly.
func appendTo(at map[int64]int, id int64, what string, add func(i int)) error {
	i, ok := at[id]
	if !ok {
		return fmt.Errorf("a %s of result %d, which isn't there", what, id)
	}
	add(i)
	return nil
}

func readLeftOut(ctx context.Context, q querier, s *LatestScan) error {
	err := eachRow(ctx, q, `SELECT l.host, coalesce(h.name, ''), l.port, l.path, l.reason, coalesce(l.http_code, 0),
  coalesce(l.target, ''), coalesce(l.target_port, 0), coalesce(l.fetch_failure, '')
FROM scan_left_out l JOIN scan_hosts h ON h.address = l.host ORDER BY l.host, l.port, l.path`, func(sc scanner) error {
		var l LeftOut
		if err := sc.Scan(&l.Host, &l.HostName, &l.Port, &l.Path, &l.Reason, &l.HTTPCode, &l.Target, &l.TargetPort,
			&l.FetchFailure); err != nil {
			return err
		}
		l.Words = leftOutWords(l)
		s.LeftOut = append(s.LeftOut, l)
		return nil
	})
	if err != nil {
		return err
	}
	sort.SliceStable(s.LeftOut, func(i, j int) bool {
		a, b := s.LeftOut[i], s.LeftOut[j]
		if less, same := beforeByAddress(a.Host, b.Host); !same {
			return less
		}
		if a.Port != b.Port {
			return a.Port < b.Port
		}
		return a.Path < b.Path
	})
	return nil
}

func readGateway(ctx context.Context, q querier, s *LatestScan) error {
	var g Gateway
	var address, name, kind, problem sql.NullString
	var inRange sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT address, name, kind, state, problem, in_range FROM scan_gateway WHERE id = 1`).
		Scan(&address, &name, &kind, &g.State, &problem, &inRange)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	g.Address, g.Name, g.Kind, g.Problem = address.String, name.String, kind.String, problem.String
	if inRange.Valid {
		on := inRange.Int64 == 1
		g.InRange = &on
	}
	if g.Problem != "" {
		g.ProblemWords = gatewayProblemWords(g.Problem, g.Address)
	}
	if err := eachRow(ctx, q, `SELECT port FROM scan_gateway_ports ORDER BY position`, func(sc scanner) error {
		var p int
		if err := sc.Scan(&p); err != nil {
			return err
		}
		g.Ports = append(g.Ports, p)
		return nil
	}); err != nil {
		return err
	}
	s.Gateway = &g
	return nil
}

func readSlowHosts(ctx context.Context, q querier, s *LatestScan) error {
	at := map[string]int{}
	if err := eachRow(ctx, q, `SELECT sh.host, coalesce(h.name, ''), coalesce(sh.stopped, '') FROM scan_slow_hosts sh
  JOIN scan_hosts h ON h.address = sh.host ORDER BY sh.host`, func(sc scanner) error {
		var h SlowHost
		if err := sc.Scan(&h.Host, &h.HostName, &h.Stopped); err != nil {
			return err
		}
		at[h.Host] = len(s.SlowHosts)
		s.SlowHosts = append(s.SlowHosts, h)
		return nil
	}); err != nil {
		return err
	}
	if err := eachRow(ctx, q, `SELECT host, port FROM scan_slow_host_ports ORDER BY host, port`, func(sc scanner) error {
		var host string
		var p int
		if err := sc.Scan(&host, &p); err != nil {
			return err
		}
		i, ok := at[host]
		if !ok {
			return fmt.Errorf("a stopped port of %s, which isn't a slow machine", host)
		}
		s.SlowHosts[i].Ports = append(s.SlowHosts[i].Ports, p)
		return nil
	}); err != nil {
		return err
	}
	sort.SliceStable(s.SlowHosts, func(i, j int) bool {
		less, _ := beforeByAddress(s.SlowHosts[i].Host, s.SlowHosts[j].Host)
		return less
	})
	return nil
}

func readFileEntries(ctx context.Context, q querier, s *LatestScan) error {
	s.FileGroupCounts = map[string]int{}
	for _, g := range FileGroups {
		s.FileGroupCounts[g] = 0
	}
	// The addresses left out for a possible user name or password have a row each, all named alike: they are listed as
	// one line, with their number. unnamed is its place, counted from 1.
	unnamed, leftOut := 0, 0
	if err := eachRow(ctx, q, `SELECT file_group, coalesce(address, ''), coalesce(reason, ''), coalesce(http_code, 0),
  coalesce(target, ''), coalesce(fetch_failure, ''), coalesce(no_answer, ''), coalesce(name, ''), coalesce(link, ''),
  coalesce(no_site_name, '') FROM scan_file_entries ORDER BY position`, func(sc scanner) error {
		var e FileEntry
		if err := sc.Scan(&e.Group, &e.Address, &e.Reason, &e.HTTPCode, &e.Target, &e.FetchFailure, &e.NoAnswer, &e.Name,
			&e.Link, &e.NoSiteName); err != nil {
			return err
		}
		s.FileGroupCounts[e.Group]++
		if e.Address == discovery.UnnamedAddress && e.Reason == scanfacts.FileFavouriteUnreadable {
			if leftOut++; unnamed > 0 {
				return nil
			}
			unnamed = len(s.FileEntries) + 1
		} else {
			e.Words = fileEntryWords(e)
		}
		s.FileEntries = append(s.FileEntries, e)
		return nil
	}); err != nil {
		return err
	}
	if unnamed > 0 {
		e := &s.FileEntries[unnamed-1]
		e.Words = discovery.LeftOutWords(leftOut)
		if leftOut > 1 {
			e.Address = counted.Words(leftOut, "address", "addresses")
		}
	}
	// The addresses not read are listed by host name, once each and at most 1,000 of them; how many there were
	// is the upload's own count.
	if s.File != nil {
		s.FileGroupCounts[discovery.FileGroupNotRead] = s.File.NotRead
	}
	return nil
}

// wordsContext is what s's warnings' words need beyond their own values: its noun.
func (s *LatestScan) wordsContext() warningContext {
	if s.File != nil {
		return warningContext{noun: "check"}
	}
	return warningContext{noun: "scan"}
}

func readWarnings(ctx context.Context, q querier, s *LatestScan) error {
	c := s.wordsContext()
	return eachRow(ctx, q, `SELECT kind, coalesce(subject, ''), coalesce(count, 0), coalesce(total, 0), coalesce(detail, '')
FROM scan_warnings ORDER BY position`, func(sc scanner) error {
		var w Warning
		if err := sc.Scan(&w.Kind, &w.Subject, &w.Count, &w.Total, &w.Detail); err != nil {
			return err
		}
		w.Words, w.Known = warningWordsIn(w, c)
		s.Warnings = append(s.Warnings, w)
		return nil
	})
}

// ScanAnswer is GET /api/discovery/scan's answer (phase 3.7b, the wire): the latest scan, read whole.
type ScanAnswer struct {
	// Scan: null when no scan has been run (never, or it was cleared). A read that failed is never sent as null:
	// the route answers its can't-load refusal instead.
	Scan *LatestScan `json:"scan"`
	// Live: what this HOPS is doing on it right now; only while it works on it.
	Live *ScanLive `json:"live,omitempty"`
	// UnsavedWarnings: the scan's warnings the tables couldn't take, held in memory while HOPS runs.
	UnsavedWarnings []Warning `json:"unsavedWarnings,omitempty"`
	// Problems: HOPS couldn't check or mark whether the scan has stopped, or couldn't mark the scans a restart
	// interrupted: each in words.
	Problems []string `json:"problems,omitempty"`
}

// FileCheckAnswer is POST /api/discovery/scan/file's answer (phase 3.7b, the wire): what the upload read from the
// file, and the check it started as the latest scan.
type FileCheckAnswer struct {
	Upload FileFacts `json:"upload"`
	// Scan: the check, read whole as GET /api/discovery/scan reads it; absent when the file had nothing to check,
	// or when the check started but couldn't be read back (Messages then says so).
	Scan *LatestScan `json:"scan,omitempty"`
	// Messages: what the page says as it is when there is no check to show: nothing found in the file, a JSON file
	// that couldn't be read, or a check that started but couldn't be read back. A started check says the file's
	// problems on its own page, as its warnings.
	Messages []string `json:"messages,omitempty"`
}

// ScanStartAnswer is POST /api/discovery/scan's answer (phase 3.7b, the wire): the scan it started, as the latest
// scan.
type ScanStartAnswer struct {
	// Scan: the scan, read whole as GET /api/discovery/scan reads it; absent only when it started but couldn't be
	// read back (Messages then says so).
	Scan *LatestScan `json:"scan,omitempty"`
	// DomainNotRemembered: the scan runs with its domain, but HOPS couldn't remember it for the next New scan form.
	DomainNotRemembered string `json:"domainNotRemembered,omitempty"`
	// Messages: what the page says as it is when there is no scan to show (it started but couldn't be read back).
	Messages []string `json:"messages,omitempty"`
}

// ScanCancelAnswer is POST /api/discovery/scan/cancel's answer (phase 3.7b, the wire): what really happened, so
// the page never says "cancelled" when nothing was. Result: "cancelling" (HOPS is stopping it), "finished" (it had
// already ended: nothing to cancel) or "stopped" (nothing was working on it, so it is marked as failed). Message:
// the words to show, for finished and stopped.
type ScanCancelAnswer struct {
	Result  string `json:"result"`
	Message string `json:"message,omitempty"`
}

// ScanCleared is DELETE /api/discovery/scan's answer (Clear, phase 3.7b, the wire): the latest scan is gone, so a
// read of it now answers no scan.
type ScanCleared struct {
	Cleared bool `json:"cleared"`
}

// ResultAnswer is PATCH /api/discovery/scan/results/{id}'s answer (phase 3.7b, the wire): the result as it now
// reads, as in GET /api/discovery/scan.
type ResultAnswer struct {
	Result ShownResult `json:"result"`
}

// ScanLive is what HOPS is doing on the running scan, from memory (never stored).
type ScanLive struct {
	// Phase: the step it is on, in words ("" between steps).
	Phase string `json:"phase"`
	// ProgressOf: what the progress counts while a file check runs: "names", then "addresses" ("" otherwise).
	ProgressOf string `json:"progressOf"`
	// RecentHosts: the addresses it is looking at now, newest first.
	RecentHosts []string `json:"recentHosts"`
}
