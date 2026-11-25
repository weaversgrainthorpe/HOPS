package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Task 155: a background is always a picture kept in HOPS. Whenever a background arrives as a web
// address on another site, HOPS fetches it once, keeps its own copy in Your backgrounds (Uploads,
// named after the address) and uses that copy. There is no "Online only" background and no "Copy
// into HOPS" step.
//
// The fetch is the From address route's exactly (backgrounds_from_address.go): discovery.FetchImage
// (the shared SSRF policy, bounded redirects, no credentials, its 5-second timeout per picture), the
// background size limit, checkBackgroundPicture, and saveAddressBackground (the same picture twice
// is one background). Nothing else fetches.
//
//   - Upgrade (owner ruling 2026-11-24: "sorted at upgrade time, not runtime"): upgradeBackgroundCopy
//     runs in NewRouter, before HOPS serves a page: every web-address background in the stored
//     dashboards is copied, at most bgCopyWorkers at a time, within bgUpgradeBudget in all (one not
//     fetched by then counts as failed). Failures never stop the start. It is then marked done and
//     never runs again: nothing is copied lazily while HOPS runs. Exception (fix round 1, M8, and the
//     Task 156 rulings): it is marked done only when at least one real answer came (a copy, or a
//     site that answered, hung or doesn't exist). When every address tried met no network (a DNS
//     failure, a refused connection, no route) and the rest weren't reached in time, it runs again
//     at the next start, before serving and bounded, at up to maxNetworkDownStarts starts in all;
//     the notice says so.
//
// Lock order (fix round 2, I1): bgMu, then iconFilesMu, then a database transaction. Nothing takes
// bgMu or iconFilesMu while it holds a transaction (the pool has one connection: a transaction
// waiting on a lock whose holder needs the database would stop HOPS).
//   - Import: the imported dashboards' web-address backgrounds (only those of dashboards actually
//     imported) are copied as they arrive, before the import is saved, within copyReplyBudget (so the
//     answer always fits in the server's reply time); each one that can't be is a line in the
//     import's result, and the import still succeeds. Copies an import made are removed again if
//     that import isn't saved.
//   - Retry (only when the admin asks): POST /api/backgrounds/web-addresses, one address per
//     request (one fetch, one rate-limit token, always within the reply time), from Settings ›
//     Backgrounds and the background picker's mark.
//
// What was copied, and what couldn't be, is one admin notice after the upgrade (bgCopyNotice), and
// each that couldn't be is listed with why on Settings › Backgrounds (GET
// /api/backgrounds/web-addresses). Every dashboard a copy changes gets a new revision, so an editor
// left open on an older copy is told it changed elsewhere rather than saving the address back; a
// dashboard open in edit mode is left to its editor (its form takes the copy from Retry).
//
// The machinery (copyOutcome, copyEach, copyRecord, copyReplyBudget) is shared with icons
// (icons_web_copy.go, Task 156).

// pictureCopyLookup resolves host names for the copies (nil: the system resolver, as From address).
// The api package's tests set one that answers every name "doesn't exist", so a test never looks up
// or fetches from an outside site (sample import files name real sites); loopback IP addresses are
// dialled without a lookup.
var pictureCopyLookup netguard.LookupFunc

// bgCopyMarker is the once_markers row of the backgrounds' copy record (JSON).
const bgCopyMarker = "background-web-copy"

// bgCopyWorkers is how many addresses are fetched at once (the Pi Zero: few).
const bgCopyWorkers = 4

// bgUpgradeBudget caps the whole upgrade pass, so a start never waits longer than this for other
// sites (a variable only so a test can shorten it).
var bgUpgradeBudget = 30 * time.Second

// bgOutOfTime is why an address wasn't copied when the time allowed ran out first.
const bgOutOfTime = "HOPS stopped waiting for it: the time allowed for copying ran out"

// copyReplyCap is the most an import's copying (or one Retry) may take; copyReplyMargin is left
// for the rest of the request inside the server's reply time (owner ruling, fix round 1 I2).
const (
	copyReplyCap    = 30 * time.Second
	copyReplyMargin = 10 * time.Second
)

// limitWords is the answer when this browser has reached the one limit on fetches from other sites
// (lookupLimiter: Retry, From address and address lookups count together; follow-up, N1).
func limitWords() string {
	return fmt.Sprintf("This browser has reached HOPS's limit of %d fetches from other sites a minute (Retry, From address and address lookups count together). Wait a minute, then click Retry.", lookupPerMinute)
}

// noReplyTime is why nothing was copied when the server's reply time leaves no time to copy.
const noReplyTime = "HOPS's reply time is too short to copy it while answering: raise \"Longest time to send a reply\" in Settings › Global settings › Advanced, restart HOPS, then click Retry"

// bgCopyFailure is why one address couldn't be copied, and when.
type bgCopyFailure struct {
	Reason string    `json:"reason"`
	At     time.Time `json:"at"`
}

// copyState is one kind of picture's copy state (backgrounds, icons).
type copyState struct {
	mu      sync.Mutex // one pass (or Retry) at a time
	recMu   sync.Mutex // the record's read-change-write (a pass's, an import's)
	stateMu sync.Mutex
	running bool
	problem string // why the last pass couldn't run at all, or ""
	// unsaved: failures whose record couldn't be saved (fix round 1, M3): still shown with their
	// reason (never "hasn't tried yet") and named in the notice, until a save works.
	unsaved map[string]bgCopyFailure
}

// bgCopyState is the backgrounds' copy state.
type bgCopyState = copyState

func (s *copyState) setProblem(p string) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	s.problem = p
}

func (s *copyState) snapshot() (running bool, problem string) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return s.running, s.problem
}

func (s *copyState) setRunning(v bool) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	s.running = v
}

// keepUnsaved remembers failures whose record couldn't be saved; a nil map clears them.
func (s *copyState) keepUnsaved(f map[string]bgCopyFailure) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	if f == nil {
		s.unsaved = nil
		return
	}
	if s.unsaved == nil {
		s.unsaved = map[string]bgCopyFailure{}
	}
	for a, v := range f {
		s.unsaved[a] = v
	}
}

func (s *copyState) unsavedFailures() map[string]bgCopyFailure {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	out := map[string]bgCopyFailure{}
	for a, v := range s.unsaved {
		out[a] = v
	}
	return out
}

// isWebBackground reports whether a picture is a web address on another site.
func isWebBackground(u string) bool {
	s := strings.ToLower(strings.TrimSpace(u))
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

// nameFromBackgroundAddress names a copied background after its address: the file name without its
// extension, else the site's name (the frontend's nameFromAddress, with "Background" last).
func nameFromBackgroundAddress(raw string) string {
	name := "Background"
	if u, err := url.Parse(strings.TrimSpace(raw)); err == nil {
		base := path.Base(strings.TrimRight(u.Path, "/"))
		if dec, err := url.PathUnescape(base); err == nil {
			base = dec
		}
		if base == "." || base == "/" {
			base = ""
		}
		base = strings.TrimSpace(strings.TrimSuffix(base, path.Ext(base)))
		switch {
		case base != "":
			name = base
		case u.Hostname() != "":
			name = u.Hostname()
		}
	}
	if r := []rune(name); len(r) > maxIconNameLen {
		name = string(r[:maxIconNameLen])
	}
	return name
}

// copyOutcome is how copying one address went.
type copyOutcome struct {
	URL       string // the copy in HOPS, or "" when it failed
	Reason    string // why it failed (a short clause)
	Created   bool   // the copy was made now (not a picture that was already there)
	Unreached bool   // the network wasn't reachable (a DNS failure, a refused connection, no route)
	NotTried  bool   // never started: the time allowed ran out first (neither an answer nor "no network")
}

// fetchFailure turns a FetchImage refusal into an outcome; largest names the size limit.
func fetchFailure(err error, largest string, limit int64) copyOutcome {
	if fe, ok := discovery.IsImageFetchError(err); ok {
		if fe.TooLarge {
			return copyOutcome{Reason: fmt.Sprintf("it is larger than the largest %s (%s)", largest, formatMB(limit))}
		}
		if fe.Reason != "" {
			return copyOutcome{Reason: fe.Reason, Unreached: fe.Unreached} // NXDOMAIN: an answer ("that site's name doesn't exist")
		}
	}
	return copyOutcome{Reason: "the site didn't answer properly"}
}

// copyBackgroundIn fetches one web address the From address way and keeps it as one of Your
// backgrounds (Uploads).
func (r *Router) copyBackgroundIn(ctx context.Context, raw string) copyOutcome {
	u, err := discovery.ParseLookupURL(raw)
	if err != nil {
		return copyOutcome{Reason: "it isn't a whole web address starting with http:// or https://"}
	}
	limit := int64(r.settings.GetInt(uploadBackground.key))
	img, err := discovery.FetchImage(ctx, u, limit, pictureCopyLookup)
	if err != nil {
		return fetchFailure(err, uploadBackground.largest, limit)
	}
	ext, err := checkBackgroundPicture(img.ContentType, img.Data)
	if err != nil {
		return copyOutcome{Reason: err.Error()}
	}
	saved, created, status, words, serr := r.saveAddressBackground(img.Data, ext, nameFromBackgroundAddress(raw), uploadedBackgroundCategoryID)
	if status != 0 {
		if serr != nil {
			slog.Error("background copy: could not save the picture", "component", "backgrounds", "host", u.Hostname(), "error", serr)
		}
		return copyOutcome{Reason: "HOPS couldn't save it (" + strings.TrimSuffix(words, ".") + "; see Settings › Logs)"}
	}
	return copyOutcome{URL: saved.URL, Created: created}
}

// copyBatch is what copying several addresses did.
type copyBatch struct {
	Copied    map[string]string // address → its copy in HOPS
	Failed    map[string]string // address → why it couldn't be copied
	Created   []string          // copies made now (their HOPS addresses), for an import to undo
	Unreached int               // failures where the network wasn't reachable
	NotTried  int               // addresses never started (the time allowed ran out first)
}

// realAnswers is how many addresses got a real answer: copied, or failed for a reason that isn't
// "no network" or "not tried".
func (b copyBatch) realAnswers() int {
	return len(b.Copied) + len(b.Failed) - b.Unreached - b.NotTried
}

// copyEach copies each address (each once) with copyOne, bgCopyWorkers at a time, until ctx ends;
// one not reached in time is failed with bgOutOfTime.
func copyEach(ctx context.Context, addrs []string, copyOne func(context.Context, string) copyOutcome) copyBatch {
	b := copyBatch{Copied: map[string]string{}, Failed: map[string]string{}}
	var mu sync.Mutex
	work := make(chan string)
	var wg sync.WaitGroup
	for i := 0; i < bgCopyWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for a := range work {
				var o copyOutcome
				if ctx.Err() != nil {
					o = copyOutcome{Reason: bgOutOfTime, NotTried: true}
				} else {
					o = copyOne(ctx, a)
					if o.URL == "" && !o.Unreached && ctx.Err() != nil {
						o = copyOutcome{Reason: bgOutOfTime} // started, then the time ran out: the site was slow (an answer)
					}
				}
				mu.Lock()
				if o.URL != "" {
					b.Copied[a] = o.URL
					if o.Created {
						b.Created = append(b.Created, o.URL)
					}
				} else {
					b.Failed[a] = o.Reason
					if o.Unreached {
						b.Unreached++
					}
					if o.NotTried {
						b.NotTried++
					}
				}
				mu.Unlock()
			}
		}()
	}
	seen := map[string]bool{}
	for _, a := range addrs {
		if !seen[a] {
			seen[a] = true
			work <- a
		}
	}
	close(work)
	wg.Wait()
	return b
}

// failAll is a batch where nothing was tried, each address failed for why.
func failAll(addrs []string, why string) copyBatch {
	b := copyBatch{Copied: map[string]string{}, Failed: map[string]string{}}
	for _, a := range addrs {
		b.Failed[a] = why
	}
	return b
}

// copyReplyBudget is how long copying may take while a request waits: min(copyReplyCap, the reply
// time in use − copyReplyMargin); 0 when nothing is left.
func (r *Router) copyReplyBudget() time.Duration {
	wt := time.Duration(r.settings.GetInt(settings.KeyHTTPWriteTimeoutSeconds)) * time.Second
	if v, ok := r.inUseValue(settings.KeyHTTPWriteTimeoutSeconds); ok {
		var n int
		if _, err := fmt.Sscan(v, &n); err == nil && n > 0 {
			wt = time.Duration(n) * time.Second
		}
	}
	b := min(copyReplyCap, wt-copyReplyMargin)
	if b < 0 {
		return 0
	}
	return b
}

// webBackgroundUses is every web-address background in doc, with the places that use it.
func webBackgroundUses(doc configdoc.Obj) map[string][]bgUse {
	out := map[string][]bgUse{}
	for u, uses := range backgroundUsageByURL(doc) {
		if isWebBackground(u) {
			out[u] = uses
		}
	}
	return out
}

// sortedAddrs returns m's keys in order.
func sortedAddrs[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// swapBackgroundURLs puts each copy in place of its address in one background object (its picture,
// or its slideshow's pictures). It reports whether anything changed.
func swapBackgroundURLs(raw any, copied map[string]string) bool {
	bg, ok := raw.(configdoc.Obj)
	if !ok {
		return false
	}
	changed := false
	if s, ok := bg["value"].(string); ok {
		if c, ok := copied[s]; ok {
			bg["value"], changed = c, true
		}
	}
	if imgs, ok := bg["images"].([]any); ok {
		for i, im := range imgs {
			if s, ok := im.(string); ok {
				if c, ok := copied[s]; ok {
					imgs[i], changed = c, true
				}
			}
		}
	}
	return changed
}

// swapDashboardBackgrounds puts the copies in place in one dashboard (its own, its tabs' and its
// folders' backgrounds). It reports whether anything changed.
func swapDashboardBackgrounds(d configdoc.Obj, copied map[string]string) bool {
	changed := swapBackgroundURLs(d["background"], copied)
	tabs, _ := d["tabs"].([]any)
	for _, t := range tabs {
		if tab, ok := t.(configdoc.Obj); ok && swapBackgroundURLs(tab["background"], copied) {
			changed = true
		}
	}
	configdoc.Walk(configdoc.Obj{"dashboards": []any{d}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if n["kind"] == "folder" && swapBackgroundURLs(n["background"], copied) {
			changed = true
		}
		return true
	})
	return changed
}

// bgCopyRecord is a once_markers copy record: whether the upgrade pass is done, what it copied, and
// the addresses (from it, an import or Retry) that couldn't be copied, with why. NetworkDown: the
// last pass reached nothing at all, so it isn't done and runs again at the next start (M8).
type bgCopyRecord struct {
	Done        bool      `json:"done"`
	At          time.Time `json:"at,omitempty"`
	Copied      int       `json:"copied"`
	NetworkDown bool      `json:"networkDown,omitempty"`
	// Attempts: starts at which the pass reached no network; at maxNetworkDownStarts it is marked
	// done anyway (a dead network or site never makes every start wait).
	Attempts int                      `json:"attempts,omitempty"`
	Failed   map[string]bgCopyFailure `json:"failed"`
}

// loadCopyRecord reads a copy record by its once_markers name (an empty one when there is none yet).
func loadCopyRecord(q configdoc.Querier, marker string) (bgCopyRecord, error) {
	rec := bgCopyRecord{Failed: map[string]bgCopyFailure{}}
	var raw string
	err := q.QueryRow("SELECT state FROM once_markers WHERE name = ?", marker).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return rec, nil
	}
	if err != nil {
		return rec, err
	}
	if err := json.Unmarshal([]byte(raw), &rec); err != nil {
		return bgCopyRecord{Failed: map[string]bgCopyFailure{}}, fmt.Errorf("%w: %v", errDamagedRecord, err)
	}
	if rec.Failed == nil {
		rec.Failed = map[string]bgCopyFailure{}
	}
	return rec, nil
}

func saveCopyRecord(e configdoc.Execer, marker string, rec bgCopyRecord) error {
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	_, err = e.Exec("INSERT OR REPLACE INTO once_markers (name, state, updated_at) VALUES (?, ?, "+hopstime.SQLNow+")", marker, string(b))
	return err
}

func loadBgCopyRecord(q configdoc.Querier) (bgCopyRecord, error) {
	return loadCopyRecord(q, bgCopyMarker)
}

// errDamagedRecord: the copy record isn't valid JSON (fix round 2, M2).
var errDamagedRecord = errors.New("the record of pictures HOPS couldn't copy is damaged")

// loadCopyRecordLenient is loadCopyRecord, but a damaged record is reported as damaged with an
// empty one in its place (logged at Error), so the pages still list every picture at a web address
// and the next Retry writes a sound record over it. A database error is still an error.
func loadCopyRecordLenient(q configdoc.Querier, marker string) (bgCopyRecord, bool, error) {
	rec, err := loadCopyRecord(q, marker)
	if errors.Is(err, errDamagedRecord) {
		slog.Error("picture copy: the copy record is damaged; it is replaced at the next Retry", "component", "api", "record", marker, "error", err)
		return bgCopyRecord{Failed: map[string]bgCopyFailure{}}, true, nil
	}
	return rec, false, err
}

// damagedWhy is a listed picture's reason when the record that said why was damaged.
const damagedWhy = "HOPS's record of why was damaged (Retry finds out)"

// bgCopyResult is what one pass did.
type bgCopyResult struct {
	Copied map[string]string // address → its copy in HOPS
	Failed map[string]string // address → why it couldn't be copied
	Ran    bool              // the upgrade pass ran this time (false: it had run before)
}

// upgradeBackgroundCopy is the upgrade's pass (NewRouter, before serving): every web-address
// background in the stored dashboards is copied into HOPS within bgUpgradeBudget, and the pass is
// marked done. A failure to run is kept for the notice and logged; it never stops the start, and the
// pass is then tried at the next start (it isn't marked done).
func (r *Router) upgradeBackgroundCopy() bgCopyResult {
	r.bgCopy.mu.Lock()
	defer r.bgCopy.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), bgUpgradeBudget)
	defer cancel()
	res, err := r.backgroundCopyLocked(ctx, nil)
	if err != nil {
		slog.Error("background copy: the upgrade pass couldn't run", "component", "backgrounds", "error", err)
		r.bgCopy.setProblem(plainFailure("When HOPS was updated it couldn't copy backgrounds from other sites into HOPS", err))
		return res
	}
	r.bgCopy.setProblem("")
	return res
}

// tryAgainBackgroundCopy is Retry: exactly the address given, failed before or not. busy is true
// (and nothing is done) while another copy is running.
func (r *Router) tryAgainBackgroundCopy(ctx context.Context, addr string) (res bgCopyResult, busy bool, err error) {
	if !r.bgCopy.mu.TryLock() {
		return res, true, nil
	}
	defer r.bgCopy.mu.Unlock()
	r.bgCopy.setRunning(true)
	defer r.bgCopy.setRunning(false)
	res, err = r.backgroundCopyLocked(ctx, []string{addr})
	return res, false, err
}

// maxNetworkDownStarts is how many starts the pass is tried at when it reaches no network at all.
const maxNetworkDownStarts = 3

// rowsQuerier is satisfied by *sql.DB and *sql.Tx.
type rowsQuerier interface {
	Query(string, ...any) (*sql.Rows, error)
}

// copyPass is one kind of picture's pass over the stored dashboards (backgrounds, icons).
type copyPass struct {
	marker    string
	state     *copyState
	what      string // "background", "icon": for the logs
	uses      func(configdoc.Obj) []string
	copyOne   func(context.Context, string) copyOutcome
	swap      func(configdoc.Obj, map[string]string) bool
	component string
	// Pictures kept outside the dashboards (icons: detectors and categories, Task 156 rulings), each
	// optional: outsideNow reads backgrounds.json's categories (takes bgMu: never inside a
	// transaction); extraAddrs is their web addresses, from the database through q (the pass's
	// transaction when it has one) and from those categories; placeOutside puts copies in place in
	// backgrounds.json before the transaction and returns those it couldn't, with why; swapExtra puts
	// them in place in the database inside it.
	outsideNow   func() ([]BackgroundCategory, error)
	extraAddrs   func(q rowsQuerier, outside []BackgroundCategory) ([]string, error)
	placeOutside func(copied map[string]string, outside []BackgroundCategory) map[string]string
	swapExtra    func(tx *sql.Tx, copied map[string]string) error
	// builtIn (icons, Task 157) is HOPS's own address for an address that is a Dashboard Icon HOPS
	// ships: such an address is put in place instead of fetched, in the same pass, at every start
	// (even once the pass is done: it needs no network, and changes nothing when there is none) and
	// on Retry. It is never counted as copied into Your icons, and a failure recorded for it goes.
	builtIn func(string) (string, bool)
}

func (r *Router) bgPass() copyPass {
	return copyPass{marker: bgCopyMarker, state: &r.bgCopy, what: "background", component: "backgrounds",
		uses:    func(d configdoc.Obj) []string { return sortedAddrs(webBackgroundUses(d)) },
		copyOne: r.copyBackgroundIn, swap: swapDashboardBackgrounds}
}

// backgroundCopyLocked copies and puts the copies in place. only nil is the upgrade pass (every
// web-address background in use, once: nothing when it is already done); only given is Retry.
func (r *Router) backgroundCopyLocked(ctx context.Context, only []string) (bgCopyResult, error) {
	return r.copyLocked(ctx, r.bgPass(), only)
}

// copyLocked runs one pass of p (the caller holds p.state.mu). Lock order: what it needs from
// backgrounds.json (bgMu) and the icon files (iconFilesMu) is read and written before the
// transaction opens; inside it only the database is used.
func (r *Router) copyLocked(ctx context.Context, p copyPass, only []string) (bgCopyResult, error) {
	res := bgCopyResult{Copied: map[string]string{}, Failed: map[string]string{}}
	upgrade := only == nil
	before, damaged, err := loadCopyRecordLenient(r.db, p.marker)
	if err != nil {
		return res, err
	}
	if upgrade && damaged {
		return res, nil // not known whether it ran: never run it again by itself (the notice says so; Retry repairs the record)
	}
	// Done at an earlier start: never fetched again; only built-in icons are put in place (Task 157).
	builtInOnly := upgrade && before.Done
	if builtInOnly && p.builtIn == nil {
		return res, nil
	}
	doc, err := configdoc.Load(r.db)
	if err != nil {
		return res, err
	}
	var outside []BackgroundCategory
	if p.outsideNow != nil {
		if outside, err = p.outsideNow(); err != nil {
			return res, err
		}
	}
	var targets []string
	if upgrade {
		targets = p.uses(doc)
		if p.extraAddrs != nil {
			extra, err := p.extraAddrs(r.db, outside)
			if err != nil {
				return res, err
			}
			seen := map[string]bool{}
			for _, a := range targets {
				seen[a] = true
			}
			for _, a := range extra {
				if !seen[a] {
					seen[a] = true
					targets = append(targets, a)
				}
			}
		}
	} else {
		for _, a := range only {
			if isWebBackground(a) {
				targets = append(targets, a)
			}
		}
	}
	// Built-in icons (Task 157) are put in place, never fetched; the rest are fetched (unless done).
	builtIn := map[string]string{}
	var fetch []string
	for _, a := range targets {
		if p.builtIn != nil {
			if b, ok := p.builtIn(a); ok {
				builtIn[a] = b
				continue
			}
		}
		if !builtInOnly {
			fetch = append(fetch, a)
		}
	}
	if builtInOnly && len(builtIn) == 0 {
		return res, nil // done, and nothing to put in place: nothing is written
	}
	res.Ran = upgrade && !builtInOnly
	batch := copyBatch{Copied: map[string]string{}, Failed: map[string]string{}}
	if len(fetch) > 0 {
		slog.Info(p.what+" copy: copying "+p.what+"s from other sites into HOPS", "component", p.component, "count", len(fetch), "upgrade", upgrade)
		batch = copyEach(ctx, fetch, p.copyOne)
	}
	res.Copied, res.Failed = batch.Copied, batch.Failed
	for a, b := range builtIn {
		res.Copied[a] = b
	}
	// No real answer at all (every address tried met no network; the rest weren't reached in time):
	// the network isn't up yet (M8, rulings). Not marked done: the next start tries again.
	networkDown := upgrade && len(fetch) > 0 && batch.realAnswers() == 0

	// Pictures kept in files (background categories' icons) are put in place now, before the
	// transaction (lock order). One that couldn't be is recorded as failed, with why (I2).
	placeFailed := map[string]string{}
	if p.placeOutside != nil && len(res.Copied) > 0 {
		placeFailed = p.placeOutside(res.Copied, outside)
		if outside, err = p.outsideNow(); err != nil {
			return res, err
		}
	}
	// swapWith is every copy (the dashboards and the database still take it); an address that couldn't
	// be put in place everywhere counts as failed only, never as copied too (follow-up, N2).
	swapWith := res.Copied
	if len(placeFailed) > 0 {
		swapWith = make(map[string]string, len(res.Copied))
		for a, c := range res.Copied {
			swapWith[a] = c
		}
		for a := range placeFailed {
			delete(res.Copied, a)
		}
	}

	// Put the copies in place, and record what failed, in one transaction on the dashboards as they
	// are now (an edit may have been saved while the pictures were fetched).
	p.state.recMu.Lock()
	defer p.state.recMu.Unlock()
	tx, err := r.db.Begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit
	doc, err = configdoc.Load(tx)
	if err != nil {
		return res, err
	}
	rec, _, err := loadCopyRecordLenient(tx, p.marker) // a damaged record is replaced by this save
	if err != nil {
		return res, err
	}
	leased := r.leases.allLive(leaseWriter{})
	var changed []string
	dashes, _ := doc["dashboards"].([]any)
	for _, dv := range dashes {
		d, ok := dv.(configdoc.Obj)
		if !ok {
			continue
		}
		id, _ := d["id"].(string)
		if _, editing := leased[id]; editing {
			continue // left to its editor, which takes the copy itself
		}
		if p.swap(d, swapWith) {
			if rev, ok := intRevision(d["revision"]); ok {
				d["revision"] = rev + 1
			}
			changed = append(changed, dashboardLabel(d))
		}
	}
	if p.swapExtra != nil && len(swapWith) > 0 {
		if err := p.swapExtra(tx, swapWith); err != nil {
			return res, err
		}
	}
	now := time.Now().UTC()
	for a, f := range p.state.unsavedFailures() {
		if _, known := rec.Failed[a]; !known {
			rec.Failed[a] = f
		}
	}
	for a := range res.Copied {
		delete(rec.Failed, a)
	}
	for a, why := range res.Failed {
		rec.Failed[a] = bgCopyFailure{Reason: why, At: now}
	}
	for a, why := range placeFailed {
		rec.Failed[a] = bgCopyFailure{Reason: why, At: now}
		res.Failed[a] = why
	}
	inUse := map[string]bool{}
	for _, a := range p.uses(doc) {
		inUse[a] = true
	}
	if p.extraAddrs != nil {
		extra, err := p.extraAddrs(tx, outside)
		if err != nil {
			return res, err
		}
		for _, a := range extra {
			inUse[a] = true
		}
	}
	for a := range rec.Failed {
		if !inUse[a] {
			delete(rec.Failed, a) // no longer shown anywhere: nothing to copy
		} else if p.builtIn != nil {
			// A built-in icon is never fetched: never "couldn't copy" (Task 157). Only a failure to put
			// it in place in your background categories is kept (fix round 1, I1: listed and counted).
			if _, ok := p.builtIn(a); ok && !builtInPlaceFailure(rec.Failed[a].Reason) {
				delete(rec.Failed, a)
			}
		}
	}
	usedBuiltIn := 0
	for a := range res.Copied {
		if _, ok := builtIn[a]; ok {
			usedBuiltIn++
		}
	}
	if upgrade && !builtInOnly {
		rec.At = now
		rec.Copied += len(res.Copied) - usedBuiltIn // only copies made into Your icons
		if networkDown {
			rec.Attempts++
			rec.NetworkDown = true
			rec.Done = rec.Attempts >= maxNetworkDownStarts // never more than 3 starts in all
		} else {
			rec.Done, rec.NetworkDown, rec.Attempts = true, false, 0
		}
	} else if batch.realAnswers() > 0 {
		rec.NetworkDown = false // a real answer since: the network is there (the "stopped trying" words go)
	}
	if len(changed) > 0 {
		if err := configdoc.Save(tx, doc); err != nil {
			return res, err
		}
	}
	if err := saveCopyRecord(tx, p.marker, rec); err != nil {
		return res, err
	}
	if err := tx.Commit(); err != nil {
		return res, err
	}
	p.state.keepUnsaved(nil)
	if len(targets) > 0 {
		msg := p.what + " copy: done"
		if p.builtIn != nil {
			msg += fmt.Sprintf(" (%d used HOPS's built-in icon)", usedBuiltIn)
		}
		slog.Info(msg, "component", p.component, "upgrade", upgrade, "copied", len(res.Copied)-usedBuiltIn, "used_builtin", usedBuiltIn, "failed", len(res.Failed),
			"network_down", networkDown, "dashboards_changed", strings.Join(changed, ", "))
	}
	for _, a := range sortedAddrs(res.Failed) {
		slog.Warn(p.what+" copy: couldn't copy a "+p.what+" into HOPS", "component", p.component, "address", a, "reason", res.Failed[a])
	}
	return res, nil
}

// The one notice about pictures (backgrounds and icons) copied into HOPS from other sites (Task 156
// rulings: one notice for both kinds).
const (
	noticePictureCopy     = "picture-copy-failed"
	noticePictureCopyDone = "picture-copy-done"
)

// copyKind is what one kind of picture's record says, for the notice.
type copyKind struct {
	one, many, page, href string
	copied, failed        int
	netDown, gaveUp       bool
	problem               string
}

// kindForNotice reads one kind's record: m is the failures still in use (uses), problems are said.
func (r *Router) kindForNotice(stored configdoc.Obj, marker string, state *copyState, uses func(configdoc.Obj) []string, k copyKind) copyKind {
	if _, problem := state.snapshot(); problem != "" {
		k.problem = problem + ". HOPS tries again when it next starts. " + checkDataFolder
	}
	rec, damaged, err := loadCopyRecordLenient(r.db, marker)
	if err != nil {
		slog.Error("picture copy: couldn't read its record", "component", "api", "record", marker, "error", err)
		k.problem = plainFailure("HOPS couldn't read which "+k.many+" it couldn't copy into HOPS", err) + ". " + checkDataFolder + " Then reload the page."
		return k
	}
	if damaged {
		k.problem = "HOPS's record of which " + k.many + " it couldn't copy into HOPS was damaged, so it can't say why. " + k.page +
			" still lists every one still at a web address; Retry on one makes a new record."
		return k
	}
	for a, f := range state.unsavedFailures() {
		if _, ok := rec.Failed[a]; !ok {
			rec.Failed[a] = f
		}
	}
	if stored != nil {
		inUse := map[string]bool{}
		for _, a := range uses(stored) {
			inUse[a] = true
		}
		for a := range rec.Failed {
			if inUse[a] {
				k.failed++
			}
		}
	}
	k.copied = rec.Copied
	k.netDown = rec.NetworkDown && !rec.Done
	k.gaveUp = rec.NetworkDown && rec.Done
	return k
}

// pictureCopyNotice is the one admin notice for pictures copied into HOPS from other sites (the Task
// 154 start-up notice pattern): after the upgrade, what it copied (information, dismissible); a
// sticky warning while any picture still in use couldn't be copied, with the counts by kind and
// links to Settings › Backgrounds and Settings › Icons (it goes once each is copied or changed); a
// pass that reached no network (tried again at the next start, at most 3) or couldn't run, and a
// record that can't be read, are said.
func (r *Router) pictureCopyNotice(stored configdoc.Obj) (notice, bool) {
	kinds := []copyKind{
		r.kindForNotice(stored, bgCopyMarker, &r.bgCopy, func(d configdoc.Obj) []string { return sortedAddrs(webBackgroundUses(d)) },
			copyKind{one: "background", many: "backgrounds", page: "Settings › Backgrounds", href: "/settings/backgrounds"}),
		r.kindForNotice(stored, iconCopyMarker, &r.iconCopy, r.webIconAddrs,
			copyKind{one: "icon", many: "icons", page: "Settings › Icons", href: "/settings/icons"}),
	}
	var problems []string
	var links []noticeLink
	copied, failed := 0, 0
	netDown, gaveUp := false, false
	var failedParts, copiedParts []string
	for _, k := range kinds {
		if k.problem != "" {
			problems = append(problems, k.problem)
		}
		copied += k.copied
		failed += k.failed
		if k.failed > 0 {
			netDown = netDown || k.netDown
			gaveUp = gaveUp || k.gaveUp
			failedParts = append(failedParts, fmt.Sprintf("%s: %d, see %s", k.many, k.failed, k.page))
			links = append(links, noticeLink{Href: k.href, Label: k.page})
		}
		if k.copied > 0 {
			copiedParts = append(copiedParts, fmt.Sprintf("%s: %d", k.many, k.copied))
		}
	}
	if len(problems) > 0 {
		if len(links) == 0 {
			for _, k := range kinds {
				if k.problem != "" {
					links = append(links, noticeLink{Href: k.href, Label: k.page})
				}
			}
		}
		return r.pictureNotice(noticePictureCopy, true, strings.Join(problems, " ")+" Until then an icon shows HOPS's generic icon and a background shows only the colour behind it: HOPS never loads a picture from another site.", links), true
	}
	if failed > 0 {
		detail := "(" + strings.Join(failedParts, "; ") + ")"
		// Never loaded from those sites (Task 166): what shows in their place, by the kinds that failed.
		var instead []string
		for _, k := range kinds {
			if k.failed > 0 {
				instead = append(instead, map[string]string{"icons": "an icon shows HOPS's generic icon", "backgrounds": "a background shows only the colour behind it"}[k.many])
			}
		}
		until := fmt.Sprintf("Until then %s: HOPS never loads a picture from another site.", strings.Join(instead, " and "))
		var text string
		switch {
		case netDown:
			text = fmt.Sprintf("When HOPS was updated it couldn't reach the network, so it couldn't copy %s from other sites into HOPS %s. It tries again when it next starts (at up to %d starts in all), or use Retry there. %s",
				countOf(failed, "picture", "pictures"), detail, maxNetworkDownStarts, until)
		case gaveUp:
			text = fmt.Sprintf("When HOPS was updated it couldn't reach the network at %d starts, so it has stopped trying by itself: %s couldn't be copied into HOPS %s. Use Retry there once the network is up. %s",
				maxNetworkDownStarts, countOf(failed, "picture", "pictures"), detail, until)
		default:
			lead := ""
			if copied > 0 {
				lead = fmt.Sprintf("Copied %s into HOPS from other sites when HOPS was updated; ", countOf(copied, "picture", "pictures"))
			}
			text = capitalize(fmt.Sprintf("%s%s couldn't be copied %s, each with why and Retry. %s", lead, countOf(failed, "picture", "pictures"), detail, until))
		}
		return r.pictureNotice(noticePictureCopy, true, text, links), true
	}
	if copied > 0 {
		var done []noticeLink
		var yours []string
		for _, k := range kinds {
			if k.copied > 0 {
				done = append(done, noticeLink{Href: k.href, Label: k.page})
				yours = append(yours, "Your "+k.many)
			}
		}
		return r.pictureNotice(noticePictureCopyDone, false, fmt.Sprintf("Copied %s into HOPS from other sites when HOPS was updated (%s): they are in %s (Uploads) and now show with no internet.",
			countOf(copied, "picture", "pictures"), strings.Join(copiedParts, "; "), strings.Join(yours, " and ")), done), true
	}
	return notice{}, false
}

// pictureNotice builds the notice: a sticky warning, or dismissible information; its first link is
// Link (older pages show that one), and all of them are Links.
func (r *Router) pictureNotice(id string, warning bool, text string, links []noticeLink) notice {
	n := notice{ID: id, Text: text, Links: links}
	if len(links) > 0 {
		l := links[0]
		n.Link = &l
	}
	if warning {
		n.Level, n.Sticky = "warning", true
	}
	return n
}

// webAddressRow is one web-address background in use, for Settings › Backgrounds.
type webAddressRow struct {
	URL string `json:"url"`
	// Shown: the address masked when it holds a password or key (never quoted, Task 166); URL is for Retry.
	Shown  string  `json:"shown,omitempty"`
	Reason string  `json:"reason,omitempty"` // why the last copy failed; "" when not tried yet
	At     string  `json:"at,omitempty"`
	Uses   []bgUse `json:"uses"`
}

// copyFailuresNow is the record's failures plus any not saved yet (for the lists).
// A damaged record is listed as empty, each address's reason then damagedWhy (damaged true).
func (r *Router) copyFailuresNow(marker string, state *copyState) (bgCopyRecord, bool, error) {
	rec, damaged, err := loadCopyRecordLenient(r.db, marker)
	if err != nil {
		return rec, false, err
	}
	for a, f := range state.unsavedFailures() {
		if _, ok := rec.Failed[a]; !ok {
			rec.Failed[a] = f
		}
	}
	return rec, damaged, nil
}

// tryAgainBody reads Retry's {"url": "…"}: one address per request (fix round 1, I2/M7).
func tryAgainBody(w http.ResponseWriter, req *http.Request) (string, bool) {
	var body struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, 16<<10)).Decode(&body); err != nil || strings.TrimSpace(body.URL) == "" {
		writeDevRefusal(w, "The request needs a JSON body: {\"url\": \"https://…\"} (one address per request)", http.StatusBadRequest)
		return "", false
	}
	return strings.TrimSpace(body.URL), true
}

// handleBackgroundWebAddresses: /api/backgrounds/web-addresses (admin).
//
//   - GET lists every background in use that is still a web address, with why it couldn't be
//     copied (when tried) and where it is used; "running" and "problem" say whether a copy is
//     running and why the last pass couldn't run.
//   - POST {"url": "…"} is Retry for one address: it is fetched and copied now, within the
//     server's reply time, and put in place in every dashboard not open in edit mode;
//     {"copied": {address: copy}, "failed": {address: why}} says how it went.
func (r *Router) handleBackgroundWebAddresses(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case http.MethodGet:
		doc, err := configdoc.Load(r.db)
		if err != nil {
			slog.Error("background web addresses: could not read the dashboards", "component", "backgrounds", "error", err)
			writeJSONError(w, plainFailure("Couldn't read the dashboards to find backgrounds that are web addresses", err), http.StatusInternalServerError)
			return
		}
		rec, damaged, err := r.copyFailuresNow(bgCopyMarker, &r.bgCopy)
		if err != nil {
			slog.Error("background web addresses: could not read the copy record", "component", "backgrounds", "error", err)
			writeJSONError(w, plainFailure("Couldn't read which backgrounds HOPS couldn't copy", err), http.StatusInternalServerError)
			return
		}
		uses := webBackgroundUses(doc)
		rows := []webAddressRow{}
		for _, a := range sortedAddrs(uses) {
			row := webAddressRow{URL: a, Uses: uses[a]}
			if m := configdoc.MaskURLSecrets(a); m != a {
				row.Shown = m
			}
			if f, ok := rec.Failed[a]; ok {
				row.Reason, row.At = f.Reason, f.At.Format(time.RFC3339)
			} else if damaged {
				row.Reason = damagedWhy
			}
			rows = append(rows, row)
		}
		running, problem := r.bgCopy.snapshot()
		resp := map[string]any{"fetchedAt": time.Now().UTC().Format(time.RFC3339), "addresses": rows, "running": running}
		if problem != "" {
			resp["problem"] = problem
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, resp)
	case http.MethodPost:
		addr, ok := tryAgainBody(w, req)
		if !ok {
			return
		}
		if !r.lookupLimiter.Allow(r.clientIP(req)) {
			writeJSONError(w, limitWords(), http.StatusTooManyRequests)
			return
		}
		budget := r.copyReplyBudget()
		if budget == 0 {
			writeJSON(w, map[string]any{"copied": map[string]string{}, "failed": map[string]string{addr: noReplyTime}})
			return
		}
		ctx, cancel := context.WithTimeout(req.Context(), budget)
		defer cancel()
		res, busy, err := r.tryAgainBackgroundCopy(ctx, addr)
		if busy {
			writeJSONError(w, "HOPS is already copying backgrounds into HOPS. Wait a moment, then click Retry.", http.StatusTooManyRequests)
			return
		}
		if err != nil {
			slog.Error("background web addresses: Retry failed", "component", "backgrounds", "error", err)
			writeJSONError(w, plainFailure("Couldn't copy the background into HOPS", err)+". See Settings › Logs.", http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]any{"copied": res.Copied, "failed": res.Failed})
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// importCopy is what an import's copying did, for its result and its undo.
type importCopy struct {
	lines   []string
	failed  map[string]string
	created []string // copies made by this import (removed again if the import isn't saved)
	builtIn int      // icons that used HOPS's own Dashboard Icon instead (Task 157)
}

// importCopyLines are the result's lines for what couldn't be copied: kind is "Background" or
// "Icon", page where Retry is; bounded (20 lines, 5 names of 80 runes, address 100).
func importCopyLines(kind, page, morePlural string, failed map[string]string, names func(string) []string) []string {
	const maxLines = 20
	var lines []string
	for i, a := range sortedAddrs(failed) {
		if i == maxLines {
			lines = append(lines, fmt.Sprintf("And %s from other sites couldn't be copied into HOPS: %s lists every one, with why and Retry.",
				countOf(len(failed)-maxLines, "more "+strings.ToLower(kind), "more "+morePlural), page))
			break
		}
		var quoted []string
		seen := map[string]bool{}
		for _, n := range names(a) {
			n = strings.TrimSpace(n)
			if n == "" {
				n = "(no name)"
			}
			if !seen[n] {
				seen[n] = true
				quoted = append(quoted, fmt.Sprintf("%q", trunc(n, 80)))
			}
		}
		if len(quoted) > 5 {
			quoted = append(quoted[:5], fmt.Sprintf("%d more", len(quoted)-5))
		}
		// Never loaded from that site (Task 166): an icon shows HOPS's generic icon, a background none.
		instead := "only the colour behind it"
		if kind == "Icon" {
			instead = "HOPS's generic icon"
		}
		lines = append(lines, fmt.Sprintf("%s for %s (%s): couldn't copy it into HOPS (%s). It shows %s until a copy works; Retry on %s.",
			kind, joinNames(quoted), trunc(configdoc.MaskURLSecrets(a), 100), failed[a], instead, page))
	}
	return lines
}

// importedBackgroundCopies copies the web-address backgrounds of the dashboards being imported (only
// those: never a skipped one's) into HOPS before the import is saved, within budget, and puts the
// copies in place. A budget of 0 copies nothing and fails each with noReplyTime.
func (r *Router) importedBackgroundCopies(ctx context.Context, imported []configdoc.Obj, budget time.Duration) importCopy {
	dashes := make([]any, len(imported))
	for i, d := range imported {
		dashes[i] = d
	}
	uses := webBackgroundUses(configdoc.Obj{"dashboards": dashes})
	if len(uses) == 0 {
		return importCopy{}
	}
	var b copyBatch
	if budget <= 0 {
		b = failAll(sortedAddrs(uses), noReplyTime)
	} else {
		ctx, cancel := context.WithTimeout(ctx, budget)
		defer cancel()
		b = copyEach(ctx, sortedAddrs(uses), r.copyBackgroundIn)
	}
	for _, d := range imported {
		swapDashboardBackgrounds(d, b.Copied)
	}
	lines := importCopyLines("Background", "Settings › Backgrounds", "backgrounds", b.Failed, func(a string) []string {
		var n []string
		for _, u := range uses[a] {
			n = append(n, u.Name)
		}
		return n
	})
	return importCopy{lines: lines, failed: b.Failed, created: b.Created}
}

// joinNames is "a", "a and b", "a, b and c".
func joinNames(n []string) string {
	switch len(n) {
	case 0:
		return ""
	case 1:
		return n[0]
	}
	return strings.Join(n[:len(n)-1], ", ") + " and " + n[len(n)-1]
}

// recordImportedFailures remembers, once an import is saved, the pictures it couldn't copy, so the
// notice, the Settings page and the editor's mark say why (the upgrade pass is done once and never
// fetches them again; only Retry does). A record that can't be saved is logged at Error and the
// failures are kept in memory (shown with their reasons, and counted by the notice) until a save
// works.
func (r *Router) recordImportedFailures(marker string, state *copyState, failed map[string]string) {
	if len(failed) == 0 {
		return
	}
	state.recMu.Lock()
	defer state.recMu.Unlock()
	now := time.Now().UTC()
	add := map[string]bgCopyFailure{}
	for a, why := range failed {
		add[a] = bgCopyFailure{Reason: why, At: now}
	}
	rec, err := loadCopyRecord(r.db, marker)
	if err == nil {
		for a, f := range add {
			rec.Failed[a] = f
		}
		err = saveCopyRecord(r.db, marker, rec)
	}
	if err != nil {
		slog.Error("import: couldn't save which pictures it couldn't copy into HOPS; they are kept in memory until a save works", "component", "import", "record", marker, "error", err)
		state.keepUnsaved(add)
	}
}

// recordImportedCopyFailures is recordImportedFailures for backgrounds.
func (r *Router) recordImportedCopyFailures(failed map[string]string) {
	r.recordImportedFailures(bgCopyMarker, &r.bgCopy, failed)
}

// removeCreatedBackgrounds removes the copies a failed import made (its record and its file). A copy
// that was already one of Your backgrounds is never in the list (created is false for it).
func (r *Router) removeCreatedBackgrounds(urls []string) {
	if len(urls) == 0 {
		return
	}
	r.bgMu.Lock()
	defer r.bgMu.Unlock()
	data, err := r.loadBackgroundData()
	if err != nil {
		slog.Warn("import: couldn't remove the backgrounds it copied in (the import wasn't saved); they stay in Your backgrounds › Uploads", "component", "import", "error", err)
		return
	}
	gone := map[string]bool{}
	for _, u := range urls {
		gone[u] = true
	}
	kept := data.Images[:0]
	for _, im := range data.Images {
		if gone[im.URL] {
			continue
		}
		kept = append(kept, im)
	}
	data.Images = kept
	if err := r.saveBackgroundData(data); err != nil {
		slog.Warn("import: couldn't remove the backgrounds it copied in (the import wasn't saved); they stay in Your backgrounds › Uploads", "component", "import", "error", err)
		return
	}
	for u := range gone {
		name := strings.TrimPrefix(u, "/backgrounds/")
		p := filepath.Join(r.config.DataDir, "backgrounds", filepath.Base(name))
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) { // #nosec G304 -- a name HOPS made (addr-<hash>.<ext>)
			slog.Warn("import: couldn't remove a background file it copied in", "component", "import", "path", p, "error", err)
		} else {
			slog.Info("import: removed a background it copied in (the import wasn't saved)", "component", "import", "path", p)
		}
	}
}

// importCopyCounts is how many pictures of each kind the preview says will be copied in.
func importCopyCounts(imported []configdoc.Obj) (backgrounds, icons int) {
	dashes := make([]any, len(imported))
	for i, d := range imported {
		dashes[i] = d
	}
	doc := configdoc.Obj{"dashboards": dashes}
	// A Dashboard Icon HOPS ships is never copied in: the import uses HOPS's own (Task 157).
	return len(webBackgroundUses(doc)), len(dropBuiltInIcons(webIconUses(doc)))
}
