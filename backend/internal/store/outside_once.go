package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"hash"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/assets"
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// The one-time copy of outside pictures (tenet 10: "Copying in old pictures, once"; Task 195's rules; Task
// 199's one retry; design §5.2 step 4). Old data can hold an icon or a background at another website's
// address; HOPS tries once to copy each in, 30 seconds for each kind (backgrounds first, then icons, four at
// a time). Any it can't copy is removed and listed with every place it was used (Write and Finish).
//
// The try is recorded BEFORE anything is fetched, in a small table added to the old database
// (OutsideTriesTable), committed on its own, so a crash can't make a third try: the first try is attempt 1;
// if its result couldn't be saved (the conversion didn't commit), the next start may try once more (attempt
// 2); after that HOPS never fetches again by itself, and every outside picture is removed and listed. The
// conversion's transaction drops the table with the other old tables (phase 2.4).
//
// The fetch is the caller's (phase 2.4 gives HOPS's guarded one): a test never touches the network.

// OutsideTriesTable is the table that records the tries, in the old database.
const OutsideTriesTable = "outside_copy_tries"

// outsideBudget is the time each kind has (a variable only so a test can shorten it, with only sites that never
// answer: TestTheTimeLimitEndsWhatNeverAnswers).
var outsideBudget = 30 * time.Second

// outsideTimeUp, when set (tests only; nil in HOPS), is the test's clock in place of outsideBudget: a kind's time is up
// when it says so, given the addresses still waited on, so a test's outcome never depends on the machine's speed. It
// is asked only once no more fetches can start: every address's fetch has started (or it needed none), or every
// worker is in a fetch. Before that, which addresses got fetched would depend on how quickly the workers were given them.
var outsideTimeUp func(waiting []string) bool

// outsideWorkers is how many pictures are fetched at a time (bounded for a Pi Zero).
const outsideWorkers = 4

// Fetch fetches the picture at address within ctx, writing its bytes to w as they arrive (so no whole picture
// is held in memory, tenet 4). A failure the caller can name is a *FetchFailed; any other error counts as
// "couldn't reach it", and ctx running out as "out of time". A write to w fails once the picture is bigger
// than HOPS takes.
type Fetch func(ctx context.Context, address string, w io.Writer) error

// FetchFailed is a fetch's failure with its reason (one of RemovalReasons; any other is taken as "other",
// its words kept as the detail) and its detail.
type FetchFailed struct {
	Reason, Detail string
	// CertRefused: the site's security certificate isn't valid, or couldn't be checked: the picture is never asked for
	// over http instead (fetchOne).
	CertRefused bool
}

func (f *FetchFailed) Error() string { return f.Reason + ": " + f.Detail }

// OutsideAddresses are the outside pictures to copy, by list.
type OutsideAddresses struct{ Icons, Backgrounds []string }

func (a OutsideAddresses) count() int { return len(a.Icons) + len(a.Backgrounds) }

// outsideFail is why a picture couldn't be copied in: its reason (one of RemovalReasons), kept for the lists, and its
// detail, written to HOPS's log when it happens (logOutsideFail), never stored.
type outsideFail struct {
	Reason, Detail string
	certRefused    bool // FetchFailed.CertRefused
}

// logOutsideFail writes why the picture at address in list couldn't be copied in to HOPS's log, once, when it happens
// (fix round 28: the removed-pictures list keeps only the reason).
func logOutsideFail(list, address string, f outsideFail) {
	slog.Warn("couldn't copy a picture from another website", "component", "pictures", "list", list,
		"address", shown(address), "reason", f.Reason, "detail", f.Detail)
}

// outsideCopy is one picture copied in: a temporary file in the data folder, its fingerprint and kind.
type outsideCopy struct {
	path, sha, media string
	size             int64
}

// outsideTempPrefix starts a copy's temporary file in the data folder (HOPS's own working file: removed by
// Close, and a leftover from a stop partway is removed by the next try).
const outsideTempPrefix = ".outside-copy-"

// OutsideCopies is what the one try did: each picture copied (a temporary file in the data folder, by list and
// address), and why each other one wasn't. Close removes the temporary files; the caller calls it once the
// conversion's transaction has ended, whatever happened.
type OutsideCopies struct {
	Attempt int // the try this was (1 or 2); 0 when nothing was fetched (none to fetch, or tried twice)
	mu      sync.Mutex
	closed  bool
	got     map[string]*outsideCopy
	failed  map[string]outsideFail
	// leftovers: temporary files an earlier stopped try left, that couldn't be removed (listed by Write).
	leftovers []string
	workers   sync.WaitGroup // every fetch still running (one that ignores its time is left behind)
}

func outsideKeyOf(list, address string) string { return list + "\x00" + address }

// copied is the picture at address in list, if it was copied.
func (o *OutsideCopies) copied(list, address string) (*outsideCopy, bool) {
	if o == nil {
		return nil, false
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	c, ok := o.got[outsideKeyOf(list, strings.TrimSpace(address))]
	return c, ok
}

// why is why the picture at address in list wasn't copied.
func (o *OutsideCopies) why(list, address string) outsideFail {
	if outsideRefused(address) {
		return refusedFail // never handed to the fetch (FindOutside leaves it out)
	}
	f := outsideFail{Reason: removalOther, Detail: "HOPS didn't try to copy it"}
	if o != nil {
		o.mu.Lock()
		defer o.mu.Unlock()
		k := outsideKeyOf(list, strings.TrimSpace(address))
		if f, ok := o.failed[k]; ok {
			return f
		}
		o.failed[k] = f
		logOutsideFail(list, address, f) // once: its line says the log has why
	}
	return f
}

// Close removes every temporary file of the copies. A file that can't be removed is named in the error (it
// is HOPS's own leftover; the next try removes it).
func (o *OutsideCopies) Close() error {
	if o == nil {
		return nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.closed = true
	var left []string
	for k, c := range o.got {
		if err := os.Remove(c.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			left = append(left, c.path)
			continue
		}
		delete(o.got, k)
	}
	if len(left) > 0 {
		sort.Strings(left)
		return fmt.Errorf("couldn't remove the copies %s", strings.Join(left, ", "))
	}
	return nil
}

// isOutside: a picture at another website, written in any way a browser reads as a web address there (http://,
// HTTPS://, //host, https:\\host, https:host, …: FetchableAddr, the one rule). Any other scheme (ftp:, javascript:)
// isn't a web address HOPS can copy a picture from: the conversion says so ("wasn't at an address HOPS can use") and
// nothing is fetched.
func isOutside(ref string) bool {
	_, ok := FetchableAddr(ref)
	return ok
}

// ownDashboardIcon is the Dashboard Icon HOPS ships that an outside address names (Task 157: used in place,
// never fetched), a //host address read as https as a browser on an https page would.
func ownDashboardIcon(address string) (string, bool) {
	if forms := fetchForms(address); len(forms) > 0 {
		return assets.DashboardIconFromAddress(forms[0])
	}
	return assets.DashboardIconFromAddress(strings.TrimSpace(address))
}

// outsideCopyFailed: the try couldn't be recorded, so nothing was fetched.
const outsideCopyFailed = "HOPS couldn't note that it is copying in the pictures your old data holds at other " +
	"websites, so it fetched nothing and changed nothing. To try again, start HOPS again; if it happens again, " +
	plainerr.DataFolderCheckAtStart

// CopyOutsideOnce copies in, once, the pictures at addrs, recording the try in db (the old database) before
// fetching anything; each copy is a temporary file in dir (the data folder). It never fetches a third time:
// after two tries every address fails, said.
func CopyOutsideOnce(ctx context.Context, db *sql.DB, dir string, addrs OutsideAddresses, fetch Fetch) (*OutsideCopies, error) {
	if strings.TrimSpace(dir) == "" {
		// Never the system's temporary folder: the copies belong in the data folder.
		return nil, failure(outsideCopyFailed, "copying pictures in", errors.New("no data folder given"))
	}
	out := &OutsideCopies{got: map[string]*outsideCopy{}, failed: map[string]outsideFail{}}
	old, _ := filepath.Glob(filepath.Join(dir, outsideTempPrefix+"*"))
	for _, p := range old {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			out.leftovers = append(out.leftovers, filepath.Base(p))
		}
	}
	if addrs.count() == 0 {
		return out, nil
	}
	tried, err := triesRecorded(ctx, db)
	if err != nil {
		return nil, err
	}
	if tried >= 2 {
		for _, l := range []struct {
			list  string
			addrs []string
		}{{"backgrounds", addrs.Backgrounds}, {"icons", addrs.Icons}} {
			for _, a := range l.addrs {
				f := outsideFail{Reason: removalOther, Detail: "HOPS tried twice before and doesn't try again by itself"}
				out.failed[outsideKeyOf(l.list, a)] = f
				logOutsideFail(l.list, a, f)
			}
		}
		return out, nil
	}
	out.Attempt = tried + 1
	if _, err := db.ExecContext(ctx, `INSERT INTO `+OutsideTriesTable+` (attempt, tried_at) VALUES (?, ?)`,
		out.Attempt, hopstime.NowMillis()); err != nil {
		return nil, failure(outsideCopyFailed, "recording the try", err)
	}
	out.fetchAll(ctx, dir, "backgrounds", addrs.Backgrounds, fetch)
	out.fetchAll(ctx, dir, "icons", addrs.Icons, fetch)
	return out, nil
}

// copyOutsideForImport copies in the pictures at addrs for an import the admin started (tenet 10: "an import you
// start"): one try, at once, with the upgrade's fetching (fetchAll: 30 seconds for each kind, four at a time), each copy
// a temporary file in dir (the data folder). An import records no tries: each import is its own one try. Another try's
// leftovers are not removed here (another import may still be using them); the upgrade's and the restore's are.
func copyOutsideForImport(ctx context.Context, dir string, addrs OutsideAddresses, fetch Fetch) *OutsideCopies {
	out := &OutsideCopies{got: map[string]*outsideCopy{}, failed: map[string]outsideFail{}}
	if addrs.count() == 0 {
		return out
	}
	out.Attempt = 1
	out.fetchAll(ctx, dir, "backgrounds", addrs.Backgrounds, fetch)
	out.fetchAll(ctx, dir, "icons", addrs.Icons, fetch)
	return out
}

// triesRecorded is how many tries db records, making its table when it has none.
func triesRecorded(ctx context.Context, db *sql.DB) (int, error) {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS `+OutsideTriesTable+` (
  attempt  INTEGER PRIMARY KEY CHECK (attempt IN (1, 2)),
  tried_at INTEGER NOT NULL
) STRICT`); err != nil {
		return 0, failure(outsideCopyFailed, "adding the table of tries", err)
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT coalesce(max(attempt), 0) FROM `+OutsideTriesTable).Scan(&n); err != nil {
		return 0, failure(outsideCopyFailed, "reading the tries", err)
	}
	return n, nil
}

// outOfTime: a picture whose turn came, or whose fetch hadn't finished, when the kind's time ran out.
var outOfTime = outsideFail{Reason: removalTimeout, Detail: "HOPS's time for copying them ran out first"}

// fetchAll fetches each address of list once, four at a time, within the kind's own time. It never waits
// longer than that time: a fetch that doesn't stop is left behind, its picture counted as out of time, and its
// file removed when it ends.
func (o *OutsideCopies) fetchAll(parent context.Context, dir, list string, addrs []string, fetch Fetch) {
	if len(addrs) == 0 {
		return
	}
	clock := outsideTimeUp // read once: a fetch that doesn't stop outlives this call, and the test that set it
	var ctx context.Context
	var cancel context.CancelFunc
	if clock == nil {
		ctx, cancel = context.WithTimeout(parent, outsideBudget)
	} else {
		ctx, cancel = context.WithCancel(parent) // a test's clock (outsideTimeUp)
	}
	defer cancel()
	// For a test's clock only (all three stay empty in HOPS), under o.mu: the addresses not yet answered, those whose
	// fetch hasn't started, and how many workers are in a fetch.
	var waiting, unstarted []string
	inFetch := 0
	workers := min(outsideWorkers, len(addrs))
	timeUp := func() {
		if clock != nil && (len(unstarted) == 0 || inFetch == workers) && clock(waiting) {
			cancel()
		}
	}
	if clock != nil {
		waiting = slices.Clone(addrs)
		unstarted = slices.Clone(addrs)
	}
	work := make(chan string)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		o.workers.Add(1)
		go func() {
			defer wg.Done()
			defer o.workers.Done()
			for a := range work {
				fetchA, started := fetch, false
				if clock != nil {
					fetchA = func(ctx context.Context, address string, w io.Writer) error {
						o.mu.Lock()
						if !started { // its first form: the address's fetch has started
							started = true
							inFetch++
							unstarted = slices.DeleteFunc(unstarted, func(u string) bool { return u == a })
							timeUp()
						}
						o.mu.Unlock()
						return fetch(ctx, address, w)
					}
				}
				c, f := fetchOne(ctx, dir, list, a, fetchA)
				o.mu.Lock()
				k := outsideKeyOf(list, a)
				_, decided := o.failed[k]
				switch {
				case f != nil && !decided:
					o.failed[k] = *f
					logOutsideFail(list, a, *f)
				case f == nil && (decided || o.closed):
					_ = os.Remove(c.path) // a copy no one waits for any more: HOPS's own temporary file
				case f == nil:
					o.got[k] = c
				}
				if clock != nil { // never in HOPS
					if started {
						inFetch--
					}
					unstarted = slices.DeleteFunc(unstarted, func(u string) bool { return u == a }) // one that needed no fetch
					if i := slices.Index(waiting, a); i >= 0 {
						waiting = slices.Delete(waiting, i, i+1)
					}
					timeUp()
				}
				o.mu.Unlock()
			}
		}()
	}
	go func() {
		defer close(work)
		for _, a := range addrs {
			select {
			case work <- a:
			case <-ctx.Done():
				return
			}
		}
	}()
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, a := range addrs {
		k := outsideKeyOf(list, a)
		if _, ok := o.got[k]; !ok {
			if _, ok := o.failed[k]; !ok {
				o.failed[k] = outOfTime
				logOutsideFail(list, a, outOfTime)
			}
		}
	}
}

// fetchOne fetches one picture into a temporary file in dir and checks it is one HOPS can keep in list. A
// //host address is tried as https, then as http, in the same try, unless the site's certificate was refused. Every
// failure removes its file.
func fetchOne(ctx context.Context, dir, list, address string, fetch Fetch) (*outsideCopy, *outsideFail) {
	if outsideRefused(address) {
		f := refusedFail // FindOutside leaves these out; never handed to fetch, whoever asks
		return nil, &f
	}
	tries := fetchForms(address)
	if len(tries) == 0 {
		return nil, &outsideFail{Reason: removalNotPicture, Detail: "not a web address HOPS can copy a picture from"}
	}
	var last *outsideFail
	for _, a := range tries {
		if ctx.Err() != nil {
			f := outOfTime
			return nil, &f
		}
		c, f := fetchInto(ctx, dir, list, a, fetch)
		if f == nil {
			return c, nil
		}
		if f.certRefused {
			return nil, f // never over http then: someone in between could answer that
		}
		last = f
	}
	return nil, last
}

// outsideMaxForTest, when above 0, is the largest copy a test allows (0 in HOPS: the upload limit).
var outsideMaxForTest int64

// errTooBig: the picture went past what HOPS takes.
var errTooBig = errors.New("bigger than HOPS takes")

// capWriter writes to a file, fingerprinting and keeping the first bytes, and refuses to go past max.
type capWriter struct {
	f    *os.File
	h    hash.Hash
	head capped
	n    int64
	max  int64
}

func (w *capWriter) Write(p []byte) (int, error) {
	if w.n+int64(len(p)) > w.max {
		return 0, errTooBig
	}
	if _, err := w.f.Write(p); err != nil {
		return 0, err
	}
	w.h.Write(p)
	_, _ = w.head.Write(p) // capped never fails
	w.n += int64(len(p))
	return len(p), nil
}

func fetchInto(ctx context.Context, dir, list, address string, fetch Fetch) (*outsideCopy, *outsideFail) {
	f, err := os.CreateTemp(dir, outsideTempPrefix+"*")
	if err != nil {
		return nil, &outsideFail{Reason: removalSave, Detail: err.Error()}
	}
	max := int64(maxDataPicture(list))
	if outsideMaxForTest > 0 {
		max = outsideMaxForTest
	}
	w := &capWriter{f: f, h: sha256.New(), head: capped{&bytes.Buffer{}, sniffBytes}, max: max}
	fail := func(of outsideFail) (*outsideCopy, *outsideFail) {
		_ = f.Close()           // already failing; the reason returned says why
		_ = os.Remove(f.Name()) // HOPS's own temporary file; a leftover is removed by the next try
		return nil, &of
	}
	err = fetch(ctx, address, w)
	var ff *FetchFailed
	switch {
	case errors.Is(err, errTooBig):
		return fail(outsideFail{Reason: removalTooBig, Detail: fmt.Sprintf("more than %d bytes", w.max)})
	case errors.As(err, &ff) && contains(RemovalReasons, ff.Reason):
		return fail(outsideFail{Reason: ff.Reason, Detail: ff.Detail, certRefused: ff.CertRefused})
	case errors.As(err, &ff):
		return fail(outsideFail{Reason: removalOther, Detail: strings.TrimSpace(ff.Reason + " " + ff.Detail)})
	case err != nil && (errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil):
		return fail(outsideFail{Reason: removalTimeout, Detail: err.Error()})
	case err != nil:
		return fail(outsideFail{Reason: removalUnreached, Detail: err.Error()})
	}
	if err := f.Close(); err != nil {
		return fail(outsideFail{Reason: removalSave, Detail: err.Error()})
	}
	media := ""
	if w.n > 0 {
		media = pictureKind(w.head.b.Bytes())
	}
	allowed := PictureMediaTypes
	if list == "icons" {
		allowed = imagesOnly(PictureMediaTypes)
	}
	if !contains(allowed, media) {
		_ = os.Remove(f.Name()) // HOPS's own temporary file; a leftover is removed by the next try
		return nil, &outsideFail{Reason: removalNotPicture, Detail: "kind " + orNone(media)}
	}
	return &outsideCopy{path: f.Name(), sha: hex.EncodeToString(w.h.Sum(nil)), media: media, size: w.n}, nil
}

// FindOutside is every outside picture the old data holds and the conversion will ask for: in the
// dashboards document (the pictures the converter brings in: a tile's, tab's or folder's own picture shown,
// a background's picture or slideshow), your icons (old) and the backgrounds list (df). One of HOPS's own
// Dashboard Icons written as an address isn't fetched (HOPS uses its own, Task 157).
func FindOutside(doc configdoc.Obj, old *OldConverted, df *DataFolder) (OutsideAddresses, error) {
	return findOutside(doc, old, df, nil)
}

// findOutside is FindOutside, but the pictures of the tiles leaveOut says aren't brought in (nil: none), which are
// never fetched.
func findOutside(doc configdoc.Obj, old *OldConverted, df *DataFolder, leaveOut func(configdoc.Obj) bool) (OutsideAddresses, error) {
	icons, bgs := map[string]bool{}, map[string]bool{}
	addIcon := func(s string) {
		s = strings.TrimSpace(s)
		if isOutside(s) && !outsideRefused(s) {
			if _, builtIn := ownDashboardIcon(s); !builtIn {
				icons[s] = true
			}
		}
	}
	addBg := func(s string) {
		if s = strings.TrimSpace(s); isOutside(s) && !outsideRefused(s) {
			bgs[s] = true
		}
	}
	if doc != nil {
		clone, err := cloneDoc(doc)
		if err != nil {
			return OutsideAddresses{}, err
		}
		current, _, err := CurrentForm(clone)
		if err != nil {
			return OutsideAddresses{}, err
		}
		outsideInDocument(current, addIcon, addBg, leaveOut)
	}
	if old != nil {
		for _, p := range old.YourIconPictures {
			addIcon(p.Address)
		}
		for _, u := range old.PictureUses {
			addIcon(u.Address)
		}
	}
	if df != nil && df.bgList != nil {
		for _, c := range df.bgList.Categories {
			addIcon(c.Icon)
		}
		for _, e := range df.bgList.Images {
			addBg(e.URL)
		}
	}
	return OutsideAddresses{Icons: sortedKeys(icons), Backgrounds: sortedKeys(bgs)}, nil
}

// cloneDoc is a copy of doc, so reading it changes nothing of the caller's.
func cloneDoc(doc configdoc.Obj) (configdoc.Obj, error) {
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, failure(convertFailed, "reading the dashboards", err)
	}
	var out configdoc.Obj
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, failure(convertFailed, "reading the dashboards", err)
	}
	return out, nil
}

// outsideInDocument walks the current (3.2) form as the converter reads its pictures: a picture icon
// (iconUrl) unless nothing shows it (a tile's No icon; a folder's icon its closed picture and hidden title
// don't show), and a background's picture or slideshow unless it uses what's behind: configdoc.IconHidden and
// configdoc.BackgroundHidden, the one rule the import's picture lines read too. A tile leaveOut says isn't brought in
// (nil: none) shows nothing.
func outsideInDocument(doc configdoc.Obj, addIcon, addBg func(string), leaveOut func(configdoc.Obj) bool) {
	background := func(o configdoc.Obj) {
		b, _ := o["background"].(configdoc.Obj)
		if b == nil {
			return
		}
		if configdoc.BackgroundHidden(b) {
			return
		}
		switch b["type"] {
		case "image":
			s, _ := b["value"].(string)
			addBg(s)
		case "slideshow":
			l, _ := b["images"].([]any)
			for _, im := range l {
				s, _ := im.(string)
				addBg(s)
			}
		}
	}
	icon := func(o configdoc.Obj, tile bool) {
		if configdoc.IconHidden(o, tile) {
			return
		}
		s, _ := o["iconUrl"].(string)
		addIcon(s)
	}
	dashes, _ := doc["dashboards"].([]any)
	for _, d := range dashes {
		dash, _ := d.(configdoc.Obj)
		if dash == nil {
			continue
		}
		background(dash)
		tabs, _ := dash["tabs"].([]any)
		for _, t := range tabs {
			if tab, _ := t.(configdoc.Obj); tab != nil {
				icon(tab, false)
				background(tab)
			}
		}
	}
	configdoc.Walk(doc, func(_, _ configdoc.Obj, _ []configdoc.Obj, node configdoc.Obj) bool {
		if leaveOut != nil && leaveOut(node) {
			return true
		}
		icon(node, node["kind"] != "folder" && node["type"] != "note")
		if node["kind"] == "folder" {
			background(node)
		}
		return true
	})
}
