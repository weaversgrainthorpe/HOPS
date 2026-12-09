package api

import (
	"context"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// Task 156's icon copy, kept for Task 195's one-time pass (outside_pass.go): an icon picture at an
// outside address is fetched the icon From address way (icons_found.go: discovery.FetchImage, the icon
// size limit, saveFoundPicture's checks, the 128×128 re-encode, one icon for the same picture twice)
// into Your icons (Uploads, named after the first place that uses it, else its address). The fetch
// never holds iconFilesMu.

// nameFromIconAddress names a copied icon after its address ("Icon" last).
func nameFromIconAddress(raw string) string {
	if n := nameFromBackgroundAddress(raw); n != "Background" {
		return n
	}
	return "Icon"
}

// copyIconIn fetches one web address the icon From address way and keeps it in Your icons (Uploads), named name
// (outsideFound.copyName), or after its address when name is "".
func (r *Router) copyIconIn(ctx context.Context, raw, name string) copyOutcome {
	u, err := discovery.ParseLookupURL(raw)
	if err != nil {
		return copyOutcome{Kind: whyNotPicture, Reason: whyNotAddress}
	}
	limit := int64(r.settings.Int(uploadIcon.key))
	img, err := discovery.FetchImage(ctx, u, limit, pictureCopyLookup)
	if err != nil {
		return fetchFailure(err, uploadIcon.largest, limit)
	}
	// The store waits for iconFilesMu only as long as the time allowed (fix round 2, M3: an import's
	// save can hold it), so a Retry always answers within its reply time.
	if !lockWithin(ctx, &r.iconFilesMu) {
		return copyOutcome{Kind: whyTimeout, Reason: whyOutOfTime}
	}
	if name == "" {
		name = nameFromIconAddress(raw)
	}
	saved, err := r.saveFoundPictureLocked(img.ContentType, img.Data, name, pictureSubject, addressIconPrefix, database.UploadsCategoryID)
	r.iconFilesMu.Unlock()
	if err != nil {
		return copyOutcome{Kind: whyNotPicture, Reason: "That address isn't a picture HOPS can use as an icon: " + strings.TrimSuffix(err.Error(), ".")}
	}
	return copyOutcome{URL: saved.URL, Created: saved.Created}
}

// lockWithin takes mu, waiting no longer than ctx allows; false when it ran out first.
func lockWithin(ctx context.Context, mu *sync.Mutex) bool {
	for {
		if mu.TryLock() {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// removeCreatedIcons removes the icons a pass or an import made when its write didn't happen (row and
// file): only those it created. It returns the copies that stayed (Task 195 F3).
func (r *Router) removeCreatedIcons(urls []string) (left []string) {
	if len(urls) == 0 {
		return nil
	}
	r.iconFilesMu.Lock()
	defer r.iconFilesMu.Unlock()
	for _, u := range urls {
		if _, err := r.db.Exec("DELETE FROM icons WHERE image_url = ? AND is_preset = 0", u); err != nil {
			slog.Error("pictures: couldn't remove an icon just copied in; it stays in Your icons › Uploads", "component", "pictures", "icon", u, "error", err)
			left = append(left, u)
			continue
		}
		p := filepath.Join(r.config.DataDir, "icons", filepath.Base(strings.TrimPrefix(u, "/icons/")))
		if err := removeFile(p); err != nil {
			// The file stays: HOPS adds it back to Your icons › Uploads at its next start (adoptOrphanIcons).
			slog.Error("pictures: couldn't remove an icon file just copied in; it comes back in Your icons › Uploads", "component", "pictures", "path", p, "error", err)
			left = append(left, u)
		} else {
			slog.Info("pictures: removed an icon just copied in (nothing was saved)", "component", "pictures", "path", p)
		}
	}
	return left
}
