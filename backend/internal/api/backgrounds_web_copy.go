package api

import (
	"context"
	"database/sql"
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

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// The fetching shared by the one-time copy of outside pictures (Task 195, outside_pass.go) and its
// import: one address is fetched the From address way (discovery.FetchImage: the shared SSRF policy,
// bounded redirects, no credentials, 5 seconds a picture), within the size limit, and kept as one of
// Your backgrounds or Your icons (Uploads). Nothing here fetches by itself: only the pass calls it.

// pictureCopyLookup resolves host names for the copies (nil: the system resolver, as From address).
// The api package's tests set one that answers every name "doesn't exist", so a test never looks up
// or fetches from an outside site (sample import files name real sites); loopback IP addresses are
// dialled without a lookup.
var pictureCopyLookup netguard.LookupFunc

// bgCopyWorkers is how many addresses are fetched at once (the Pi Zero: few).
const bgCopyWorkers = 4

// whyOutOfTime is why a picture wasn't copied when the time allowed ran out first.
const whyOutOfTime = "Ran out of time: HOPS stopped waiting before it could copy this picture"

// copyReplyCap is the most an import's copying (or one Retry) may take; copyReplyMargin is left
// for the rest of the request inside the server's reply time (owner ruling, fix round 1 I2).
const (
	copyReplyCap    = 30 * time.Second
	copyReplyMargin = 10 * time.Second
)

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

// Why a picture couldn't be copied, by kind (the list's "why", and the tests'). The words are each
// outcome's Reason, in plain words for the admin (Task 195: "couldn't reach" ≠ "the site said it
// isn't there" ≠ "not a picture" ≠ "ran out of time").
const (
	whyMissing    = "missing"     // the site answered 404 or 410
	whySiteError  = "site-error"  // the site answered with another error
	whyNotPicture = "not-picture" // the answer, or the address itself, isn't a picture HOPS can use
	whyTooBig     = "too-big"     // bigger than the upload limit
	whyUnreached  = "unreached"   // no network, a refused connection, no route
	whyTimeout    = "timeout"     // the time allowed ran out
	whySave       = "save"        // HOPS couldn't save its copy
	whyByCheck    = "by-check"    // found by Check database and removed with Remove them
	whyRefused    = "refused"     // an address HOPS never connects to (store: refused before any fetch)
	whyOther      = "other"       // anything else the fetch said (an address HOPS refuses, a name that doesn't exist)
)

// whyNotAddress is why an outside picture written so that it isn't a web address at all is removed.
const whyNotAddress = "That address isn't a picture: it isn't a web address HOPS can copy a picture from"

// copyOutcome is how copying one address went.
type copyOutcome struct {
	URL     string // the copy in HOPS, or "" when it failed
	Kind    string // why it failed (why*)
	Reason  string // why it failed, in plain words
	Created bool   // the copy was made now (not a picture that was already there)
}

// fetchFailure turns a FetchImage refusal into an outcome; largest names the size limit.
func fetchFailure(err error, largest string, limit int64) copyOutcome {
	if fe, ok := discovery.IsImageFetchError(err); ok {
		switch {
		case fe.TooLarge:
			return copyOutcome{Kind: whyTooBig, Reason: fmt.Sprintf("It is bigger than the largest %s (%s)", largest, formatMB(limit))}
		case fe.Status == http.StatusNotFound || fe.Status == http.StatusGone:
			return copyOutcome{Kind: whyMissing, Reason: "The site said this picture isn't there"}
		case fe.Status != 0:
			// The code goes in the log only, never in the words (R4).
			slog.Warn("picture copy: the site answered with an error instead of the picture", "component", "pictures", "status", fe.Status, "reason", fe.Reason)
			return copyOutcome{Kind: whySiteError, Reason: "The site answered with an error instead of the picture"}
		case fe.NotPicture:
			return copyOutcome{Kind: whyNotPicture, Reason: "That address isn't a picture: " + fe.Reason}
		case fe.Unreached:
			return copyOutcome{Kind: whyUnreached, Reason: "Couldn't reach the site: " + fe.Reason}
		case fe.Reason != "":
			return copyOutcome{Kind: whyOther, Reason: capitalize(fe.Reason)}
		}
	}
	return copyOutcome{Kind: whyOther, Reason: "The site didn't answer properly"}
}

// copyBackgroundIn fetches one web address the From address way and keeps it as one of Your
// backgrounds (Uploads).
func (r *Router) copyBackgroundIn(ctx context.Context, raw string) copyOutcome {
	u, err := discovery.ParseLookupURL(raw)
	if err != nil {
		return copyOutcome{Kind: whyNotPicture, Reason: whyNotAddress}
	}
	limit := int64(r.settings.Int(uploadBackground.key))
	img, err := discovery.FetchImage(ctx, u, limit, pictureCopyLookup)
	if err != nil {
		return fetchFailure(err, uploadBackground.largest, limit)
	}
	ext, err := checkBackgroundPicture(img.ContentType, img.Data)
	if err != nil {
		return copyOutcome{Kind: whyNotPicture, Reason: "That address isn't a picture HOPS can use as a background: " + strings.TrimSuffix(err.Error(), ".")}
	}
	saved, created, status, words, serr := r.saveAddressBackground(img.Data, ext, nameFromBackgroundAddress(raw), uploadedBackgroundCategoryID)
	if status != 0 {
		if serr != nil {
			slog.Error("background copy: could not save the picture", "component", "backgrounds", "host", u.Hostname(), "error", serr)
		}
		return copyOutcome{Kind: whySave, Reason: "HOPS couldn't save its copy (" + strings.TrimSuffix(words, ".") + "; " + plainerr.LogsHaveReason + ")"}
	}
	return copyOutcome{URL: saved.URL, Created: created}
}

// copyBatch is what copying several addresses did.
type copyBatch struct {
	Copied  map[string]string      // address → its copy in HOPS
	Failed  map[string]copyOutcome // address → why it couldn't be copied
	Created []string               // copies made now (their HOPS addresses), for a failed write to undo
}

// copyEach copies each address (each once) with copyOne, bgCopyWorkers at a time, until ctx ends;
// one not reached in time, or started and stopped by the time running out, is failed with
// whyOutOfTime.
func copyEach(ctx context.Context, addrs []string, copyOne func(context.Context, string) copyOutcome) copyBatch {
	b := copyBatch{Copied: map[string]string{}, Failed: map[string]copyOutcome{}}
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
					o = copyOutcome{Kind: whyTimeout, Reason: whyOutOfTime}
				} else {
					o = copyOne(ctx, a)
					if o.URL == "" && o.Kind != whyUnreached && ctx.Err() != nil {
						o = copyOutcome{Kind: whyTimeout, Reason: whyOutOfTime} // started, then the time ran out: the site was slow
					}
				}
				mu.Lock()
				if o.URL != "" {
					b.Copied[a] = o.URL
					if o.Created {
						b.Created = append(b.Created, o.URL)
					}
				} else {
					b.Failed[a] = o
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

// copyReplyBudget is how long copying may take while a request waits: min(copyReplyCap, the reply
// time in use − copyReplyMargin); 0 when nothing is left.
func (r *Router) copyReplyBudget() time.Duration {
	wt := time.Duration(r.settings.Int(settings.KeyHTTPWriteTimeoutSeconds)) * time.Second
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

// sortedAddrs returns m's keys in order.
func sortedAddrs[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// rowsQuerier is satisfied by *sql.DB and *sql.Tx.
type rowsQuerier interface {
	Query(string, ...any) (*sql.Rows, error)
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

// undoCopyHook is a test seam: when set, its error stands for a copy's file that couldn't be removed.
// Nil in the product.
var undoCopyHook func(path string) error

// removeFile removes a copy's file HOPS made (#nosec: a name HOPS made, addr-<hash>.<ext>).
func removeFile(p string) error {
	if undoCopyHook != nil {
		if err := undoCopyHook(p); err != nil {
			return err
		}
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) { // #nosec G304 -- a name HOPS made (addr-<hash>.<ext>)
		return err
	}
	return nil
}

// removeCreatedBackgrounds removes the copies a pass or an import made when its write didn't happen
// (their record and their file). A copy that was already one of Your backgrounds is never in the list
// (created is false for it). It returns the copies that stayed (Task 195 F3: said, never only logged).
func (r *Router) removeCreatedBackgrounds(urls []string) (left []string) {
	if len(urls) == 0 {
		return nil
	}
	r.bgMu.Lock()
	defer r.bgMu.Unlock()
	data, err := r.loadBackgroundData()
	if err != nil {
		slog.Error("pictures: couldn't remove the backgrounds just copied in (nothing was saved); they stay in Your backgrounds › Uploads", "component", "pictures", "error", err)
		return urls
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
		slog.Error("pictures: couldn't remove the backgrounds just copied in (nothing was saved); they stay in Your backgrounds › Uploads", "component", "pictures", "error", err)
		return urls
	}
	for _, u := range urls {
		p := filepath.Join(r.config.DataDir, "backgrounds", filepath.Base(strings.TrimPrefix(u, "/backgrounds/")))
		if err := removeFile(p); err != nil {
			slog.Error("pictures: couldn't remove a background file just copied in; it stays in Your backgrounds", "component", "pictures", "path", p, "error", err)
			left = append(left, u)
		} else {
			slog.Info("pictures: removed a background just copied in (nothing was saved)", "component", "pictures", "path", p)
		}
	}
	return left
}

// saveAddressBackground stores a checked picture (ext from checkBackgroundPicture) as one of Your
// backgrounds named name in category, unless the same picture already is one (then that one, created
// false), in the old code's backgrounds.json: the old one-time copy's store step (copyBackgroundIn), which goes
// with that copy (phase 3.12 b5). A refusal is a status, its words and (for a server fault) the error.
func (r *Router) saveAddressBackground(data []byte, ext, name, category string) (BackgroundImage, bool, int, string, error) {
	id := addressBackgroundPrefix + pictureHash(data)

	dir := filepath.Join(r.config.DataDir, "backgrounds")
	if err := os.MkdirAll(dir, 0755); err != nil { // #nosec G301 -- data dir for non-secret files (icons, backgrounds); HOPS is the only service user, accepted in triage
		return BackgroundImage{}, false, http.StatusInternalServerError, "Couldn't save the background", err
	}

	// One step under bgMu: "already one of Your backgrounds" and the store, so two identical Adds
	// (a double click, two tabs) give one record and one file, and a refused Add never removes a
	// file another Add recorded.
	r.bgMu.Lock()
	defer r.bgMu.Unlock()
	existing, lerr := r.loadBackgroundData()
	if lerr != nil {
		slog.Error("background from address: could not read the backgrounds list", "component", "backgrounds", "error", lerr)
		return BackgroundImage{}, false, http.StatusInternalServerError, plainFailure("Couldn't read Settings › Backgrounds", lerr), nil
	}
	for _, im := range existing.Images {
		if im.ID == id {
			return im, false, 0, "", nil // the same picture: that one, not a copy
		}
	}
	saved, status, words, err := r.storeBackgroundLocked(dir, id, id+ext, data, name, category)
	if status != 0 {
		return BackgroundImage{}, false, status, words, err
	}
	return saved, true, 0, "", nil
}
