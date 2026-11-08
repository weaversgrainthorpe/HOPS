package api

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// Every file in <data>/icons is one of the user's icons: it has an icons row,
// so it is listed in Settings › Icons and the picker's "My uploads", with
// "where used" and the in-use protection on delete. Uploads write the row
// with the file (handleUploadIcon). Files that arrived without one are
// adopted here: those uploaded by HOPS 3.1 and earlier without a category
// (and HOPS 2's), those an import restores from an export, and those a
// backup restore installs. Adoption runs at every start (so the upgrade
// from 3.1 and a restore are covered) and after an import. It never
// deletes or changes a file, and is idempotent: a file with a row is left
// alone. A file it can't adopt is a sticky admin notice naming it and why.

// adoptState holds the files the last adoption couldn't add, file → reason.
type adoptState struct {
	mu     sync.Mutex
	failed map[string]string
}

func (s *adoptState) set(failed map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failed = failed
}

func (s *adoptState) any() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.failed) > 0
}

func (s *adoptState) list() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.failed))
	for f, why := range s.failed {
		out = append(out, fmt.Sprintf("%s (%s)", f, why))
	}
	sort.Strings(out)
	return out
}

// adoptSkip reports files in <data>/icons that are not icons and are dealt
// with elsewhere: a leftover of an interrupted delete (*.deleting, swept by
// sweepIconLeftovers) or of an interrupted install (.install-*.tmp, swept at
// start by database.SweepStaleTempFiles).
func adoptSkip(name string) bool {
	return strings.HasSuffix(name, ".deleting") || (strings.HasPrefix(name, ".install-") && strings.HasSuffix(name, ".tmp"))
}

// adoptedName is the name an adopted icon gets: the first tile or folder
// that uses it (in document order), else the first tab or dashboard, else
// the file's own (hash) name.
func adoptedName(uses []iconUse, stem string) string {
	pick := func(ok func(iconUse) bool) string {
		for _, u := range uses {
			if !ok(u) {
				continue
			}
			n := strings.TrimSpace(u.Name)
			if utf8.RuneCountInString(n) > maxIconNameLen {
				n = string([]rune(n)[:maxIconNameLen])
			}
			if clean, err := cleanDisplayName(n, "The icon"); err == nil {
				return clean
			}
		}
		return ""
	}
	if n := pick(func(u iconUse) bool { return u.Kind == "tile" || u.Kind == "folder" }); n != "" {
		return n
	}
	if n := pick(func(iconUse) bool { return true }); n != "" {
		return n
	}
	return stem
}

// adoptOrphanIcons adds every icon file that has no icons row to the
// built-in Uploads category, and records what it couldn't add (shown by
// iconAdoptNotice). It returns how many it added.
func (r *Router) adoptOrphanIcons() int {
	r.iconFilesMu.Lock()
	defer r.iconFilesMu.Unlock()
	added, failed := r.adoptOrphanIconsLocked()
	r.iconAdopt.set(failed)
	return added
}

func (r *Router) adoptOrphanIconsLocked() (int, map[string]string) {
	failed := map[string]string{}
	dir := filepath.Join(r.config.DataDir, "icons")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return 0, failed // nothing uploaded yet
	}
	if err != nil {
		slog.Error("icons: could not read the icons folder to add its files to the library", "component", "icons", "dir", dir, "error", err)
		failed[dir] = "the folder can't be read: " + err.Error()
		return 0, failed
	}

	// The image URLs and ids that already have a row.
	have := map[string]bool{}
	ids := map[string]bool{}
	rows, err := r.db.Query(`SELECT id, COALESCE(image_url, '') FROM icons`)
	if err != nil {
		slog.Error("icons: could not read the icon library to add files to it", "component", "icons", "error", err)
		failed[dir] = "the icon library can't be read: " + err.Error()
		return 0, failed
	}
	for rows.Next() {
		var id, img string
		if err := rows.Scan(&id, &img); err != nil {
			rows.Close()
			failed[dir] = "the icon library can't be read: " + err.Error()
			return 0, failed
		}
		ids[id] = true
		if img != "" {
			have[img] = true
		}
	}
	rerr := rows.Err()
	rows.Close()
	if rerr != nil {
		failed[dir] = "the icon library can't be read: " + rerr.Error()
		return 0, failed
	}

	var orphans []os.DirEntry
	for _, e := range entries {
		name := e.Name()
		if adoptSkip(name) || have["/icons/"+name] {
			continue
		}
		orphans = append(orphans, e)
	}
	if len(orphans) == 0 {
		return 0, failed
	}

	// Name each one after a place that uses it: the layout must be readable,
	// or nothing is adopted now (the notice says why; it is tried again).
	doc, err := configdoc.Load(r.db)
	if err != nil {
		slog.Error("icons: could not read the dashboards to name icon files being added to the library", "component", "icons", "error", err)
		for _, e := range orphans {
			failed[e.Name()] = "the dashboards can't be read to see where it is used: " + err.Error()
		}
		return 0, failed
	}
	usage := iconUsageByURL(doc)

	added := 0
	for _, e := range orphans {
		name := e.Name()
		if !e.Type().IsRegular() {
			failed[name] = "not a plain file"
			continue
		}
		if !database.ValidImageName(name) || !database.AllowedImageExt("icons", strings.ToLower(filepath.Ext(name))) {
			failed[name] = "not an icon file name HOPS uses (PNG, JPEG, GIF, WebP or SVG)"
			continue
		}
		if err := readable(filepath.Join(dir, name)); err != nil {
			failed[name] = "it can't be read: " + err.Error()
			continue
		}
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		id := stem
		if !iconIDPattern.MatchString(id) || reservedIconIDs[id] {
			id = "upload-" + stem
		}
		base := id
		for i := 2; ids[id]; i++ {
			id = fmt.Sprintf("%s-%d", base, i)
		}
		if !iconIDPattern.MatchString(id) {
			failed[name] = "no usable icon id can be made from its name"
			continue
		}
		url := "/icons/" + name
		iconName := adoptedName(usage[url], stem)
		if _, err := r.db.Exec(
			"INSERT INTO icons (id, name, icon, category_id, image_url, is_preset) VALUES (?, ?, '', ?, ?, 0)",
			id, iconName, database.UploadsCategoryID, url,
		); err != nil {
			failed[name] = "it couldn't be added to the library: " + err.Error()
			continue
		}
		ids[id] = true
		added++
		slog.Info("icons: added an uploaded icon file to the library (Uploads)", "component", "icons", "file", name, "id", id, "name", iconName, "used", len(usage[url]))
	}
	for f, why := range failed {
		slog.Warn("icons: could not add an icon file to the library", "component", "icons", "file", f, "reason", why)
	}
	if added > 0 {
		slog.Info("icons: added uploaded icon files that had no library entry to Uploads", "component", "icons", "added", added, "failed", len(failed))
	}
	return added, failed
}

// readable opens the file and reads its first byte (an empty file is not an image).
func readable(path string) error {
	f, err := os.Open(path) // #nosec G304 -- path is a validated name under the data dir's icons folder
	if err != nil {
		return err
	}
	defer f.Close()
	var b [1]byte
	if _, err := f.Read(b[:]); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("the file is empty")
		}
		return err
	}
	return nil
}

// iconAdoptNotice is the sticky admin notice for icon files that couldn't be
// added to the library. While any remain, each load tries again.
func (r *Router) iconAdoptNotice() (notice, bool) {
	if !r.iconAdopt.any() {
		return notice{}, false
	}
	r.adoptOrphanIcons()
	left := r.iconAdopt.list()
	if len(left) == 0 {
		return notice{}, false
	}
	return notice{
		ID: "icon-adopt-failed",
		Text: fmt.Sprintf("HOPS couldn't add %d icon file%s in %s to your icons (Settings › Icons): %s. "+
			"Tiles that use %s still show it, but it can't be found, reused or managed there. "+
			"Fix the cause (or remove the file by hand if nothing uses it); HOPS tries again each time this page loads.",
			len(left), plural(len(left)), filepath.Join(r.config.DataDir, "icons"), strings.Join(left, ", "),
			map[bool]string{true: "it", false: "them"}[len(left) == 1]),
		Level:  "warning",
		Sticky: true,
		Link:   &noticeLink{Href: "/settings/icons", Label: "Settings › Icons"},
	}, true
}
