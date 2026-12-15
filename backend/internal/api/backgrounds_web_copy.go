package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// The fetching Discovery's Add uses for a page's own icon (discovery_scan_add.go): one address is fetched the From
// address way (discovery.FetchImage: the shared SSRF policy, bounded redirects, no credentials, 5 seconds a picture),
// within the size limit, a few at a time within the reply's time. Nothing here fetches by itself.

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
	whyByCheck    = "by-check"    // an older list: removed with the old Check database's Remove them (no longer in HOPS)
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
