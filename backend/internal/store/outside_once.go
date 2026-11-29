package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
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

// outsideBudget is the time each kind has (a variable only so tests can shorten it).
var outsideBudget = 30 * time.Second

// outsideWorkers is how many pictures are fetched at a time (bounded for a Pi Zero).
const outsideWorkers = 4

// Fetch fetches the picture at address, within ctx. A failure the caller can name is a *FetchFailed; any
// other error counts as "couldn't reach it", and ctx running out as "out of time".
type Fetch func(ctx context.Context, address string) ([]byte, error)

// FetchFailed is a fetch's failure with its reason (one of RemovalReasons) and its detail.
type FetchFailed struct{ Reason, Detail string }

func (f *FetchFailed) Error() string { return f.Reason + ": " + f.Detail }

// OutsideAddresses are the outside pictures to copy, by list.
type OutsideAddresses struct{ Icons, Backgrounds []string }

func (a OutsideAddresses) count() int { return len(a.Icons) + len(a.Backgrounds) }

// outsideFail is why a picture couldn't be copied in.
type outsideFail struct{ Reason, Detail string }

// OutsideCopies is what the one try did: the bytes of each picture copied, by list and address, and why
// each other one wasn't.
type OutsideCopies struct {
	Attempt int // the try this was (1 or 2); 0 when nothing was fetched (none to fetch, or tried twice)
	got     map[string][]byte
	failed  map[string]outsideFail
}

func outsideKeyOf(list, address string) string { return list + "\x00" + address }

// copied is the bytes of the picture at address in list, if it was copied.
func (o *OutsideCopies) copied(list, address string) ([]byte, bool) {
	if o == nil {
		return nil, false
	}
	b, ok := o.got[outsideKeyOf(list, strings.TrimSpace(address))]
	return b, ok
}

// why is why the picture at address in list wasn't copied.
func (o *OutsideCopies) why(list, address string) outsideFail {
	if o != nil {
		if f, ok := o.failed[outsideKeyOf(list, strings.TrimSpace(address))]; ok {
			return f
		}
	}
	return outsideFail{Reason: "other", Detail: "HOPS didn't try to copy it"}
}

// isOutside: a picture at another website (http:// or https://), as the converter reads one.
func isOutside(ref string) bool {
	l := strings.ToLower(strings.TrimSpace(ref))
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://")
}

// outsideCopyFailed: the try couldn't be recorded, so nothing was fetched.
const outsideCopyFailed = "HOPS couldn't note that it is copying in the pictures your old data holds at other " +
	"websites, so it fetched nothing and changed nothing. Open Details to see why, then restart HOPS from Settings › " +
	"Global settings to try again"

// CopyOutsideOnce copies in, once, the pictures at addrs, recording the try in db (the old database) before
// fetching anything. It never fetches a third time: after two tries every address fails, said.
func CopyOutsideOnce(ctx context.Context, db *sql.DB, addrs OutsideAddresses, fetch Fetch) (*OutsideCopies, error) {
	out := &OutsideCopies{got: map[string][]byte{}, failed: map[string]outsideFail{}}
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
				out.failed[outsideKeyOf(l.list, a)] = outsideFail{Reason: "other",
					Detail: "HOPS tried twice before and doesn't try again by itself"}
			}
		}
		return out, nil
	}
	out.Attempt = tried + 1
	if _, err := db.ExecContext(ctx, `INSERT INTO `+OutsideTriesTable+` (attempt, tried_at) VALUES (?, ?)`,
		out.Attempt, hopstime.NowMillis()); err != nil {
		return nil, failure(outsideCopyFailed, "recording the try", err)
	}
	out.fetchAll(ctx, "backgrounds", addrs.Backgrounds, fetch)
	out.fetchAll(ctx, "icons", addrs.Icons, fetch)
	return out, nil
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

// fetchAll fetches each address of list once, four at a time, within the kind's own time.
func (o *OutsideCopies) fetchAll(parent context.Context, list string, addrs []string, fetch Fetch) {
	if len(addrs) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(parent, outsideBudget)
	defer cancel()
	var mu sync.Mutex
	work := make(chan string)
	var wg sync.WaitGroup
	for range min(outsideWorkers, len(addrs)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for a := range work {
				b, f := fetchOne(ctx, list, a, fetch)
				mu.Lock()
				if f != nil {
					o.failed[outsideKeyOf(list, a)] = *f
				} else {
					o.got[outsideKeyOf(list, a)] = b
				}
				mu.Unlock()
			}
		}()
	}
	for _, a := range addrs {
		work <- a
	}
	close(work)
	wg.Wait()
}

// fetchOne fetches one picture and checks it is one HOPS can keep in list.
func fetchOne(ctx context.Context, list, address string, fetch Fetch) ([]byte, *outsideFail) {
	if ctx.Err() != nil {
		return nil, &outsideFail{Reason: "timeout", Detail: "HOPS's time for copying them ran out first"}
	}
	b, err := fetch(ctx, address)
	var ff *FetchFailed
	switch {
	case errors.As(err, &ff):
		return nil, &outsideFail{Reason: ff.Reason, Detail: ff.Detail}
	case err != nil && (errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil):
		return nil, &outsideFail{Reason: "timeout", Detail: err.Error()}
	case err != nil:
		return nil, &outsideFail{Reason: "unreached", Detail: err.Error()}
	case len(b) > maxDataPicture(list):
		return nil, &outsideFail{Reason: "too-big", Detail: fmt.Sprintf("%d bytes", len(b))}
	}
	media := pictureKind(b)
	allowed := PictureMediaTypes
	if list == "icons" {
		allowed = imagesOnly(PictureMediaTypes)
	}
	if !contains(allowed, media) {
		return nil, &outsideFail{Reason: "not-picture", Detail: "kind " + orNone(media)}
	}
	return b, nil
}

// FindOutside is every outside picture the old data holds and the conversion will ask for: in the
// dashboards document (the pictures the converter brings in: a tile's, tab's or folder's own picture shown,
// a background's picture or slideshow), your icons (old) and the backgrounds list (df). One of HOPS's own
// Dashboard Icons written as an address isn't fetched (HOPS uses its own, Task 157).
func FindOutside(doc configdoc.Obj, old *OldConverted, df *DataFolder) (OutsideAddresses, error) {
	icons, bgs := map[string]bool{}, map[string]bool{}
	addIcon := func(s string) {
		s = strings.TrimSpace(s)
		if isOutside(s) {
			if _, builtIn := assets.DashboardIconFromAddress(s); !builtIn {
				icons[s] = true
			}
		}
	}
	addBg := func(s string) {
		if s = strings.TrimSpace(s); isOutside(s) {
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
		outsideInDocument(current, addIcon, addBg)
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
// don't show), and a background's picture or slideshow unless it uses what's behind.
func outsideInDocument(doc configdoc.Obj, addIcon, addBg func(string)) {
	background := func(o configdoc.Obj) {
		b, _ := o["background"].(configdoc.Obj)
		if b == nil {
			return
		}
		if in, has := b["inherit"]; has && in != nil && in != false {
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
		if tile && o["noIcon"] == true {
			return
		}
		if o["kind"] == "folder" && o["showTitle"] == false && o["minimisedIcon"] != "own" {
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
		icon(node, node["kind"] != "folder" && node["type"] != "note")
		if node["kind"] == "folder" {
			background(node)
		}
		return true
	})
}
