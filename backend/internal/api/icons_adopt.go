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
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// Every file in <data>/icons is one of the user's icons: it has an icons row,
// so it is listed in Settings › Icons and the picker's "My uploads", with
// "where used" and the in-use protection on delete. Uploads write the row
// with the file (handleUploadIcon). Files that arrived without one are
// adopted here: those uploaded by HOPS 3.1 and earlier without a category
// (and HOPS 2's), those an import restores from an export, and those a
// backup restore installs (including icons uploaded after an older backup
// that was then restored: they stay, and join Uploads). Adoption runs at
// every start (so the upgrade from 3.1 and a restore are covered) and after
// an import. It never deletes or changes a file, and is idempotent: a file
// with a row is left alone. A file it can't adopt is a sticky admin notice
// naming it and why; a folder or library it can't read is one too.

// adoptState is what the last adoption couldn't do.
type adoptState struct {
	mu sync.Mutex
	// failed: icon files it couldn't add, file name → reason.
	failed map[string]string
	// folder: why the icons folder, the icon library or the dashboards
	// couldn't be read ("" when they could): nothing was added.
	folder string
	// sig: the folder's and the failed files' state when it last ran; a
	// retry is skipped while it is unchanged (the Pi Zero: no rescan on
	// every page load for a file nobody fixed).
	sig string
}

func (s *adoptState) set(failed map[string]string, folder, sig string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failed, s.folder, s.sig = failed, folder, sig
}

func (s *adoptState) any() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.failed) > 0 || s.folder != ""
}

func (s *adoptState) snapshot() (files []string, names []string, folder, sig string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for f, why := range s.failed {
		files = append(files, fmt.Sprintf("%s (%s)", f, why))
		names = append(names, f)
	}
	sort.Strings(files)
	sort.Strings(names)
	return files, names, s.folder, s.sig
}

// adoptSkip reports files in <data>/icons that are not icons and are dealt
// with elsewhere: a leftover of an interrupted delete (*.deleting, swept by
// sweepIconLeftovers) or of an interrupted install (.install-*.tmp, swept at
// start by database.SweepStaleTempFiles).
func adoptSkip(name string) bool {
	return strings.HasSuffix(name, ".deleting") || (strings.HasPrefix(name, ".install-") && strings.HasSuffix(name, ".tmp"))
}

// osMetadataFile reports files an operating system or file share leaves in
// any folder (.DS_Store, AppleDouble "._x", Thumbs.db, desktop.ini, any
// hidden dot-file): never icons, never offered as one (an uploaded or
// imported icon's name never starts with a dot).
func osMetadataFile(name string) bool {
	l := strings.ToLower(name)
	return strings.HasPrefix(name, ".") || l == "thumbs.db" || l == "desktop.ini"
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
// iconAdoptNotice). It returns the files it added.
func (r *Router) adoptOrphanIcons() []string {
	r.iconFilesMu.Lock()
	defer r.iconFilesMu.Unlock()
	return r.adoptAndRecordLocked()
}

// adoptAndRecordLocked is adoptOrphanIcons with iconFilesMu already held.
func (r *Router) adoptAndRecordLocked() []string {
	added, failed, folder := r.adoptOrphanIconsLocked()
	names := make([]string, 0, len(failed))
	for f := range failed {
		names = append(names, f)
	}
	r.iconAdopt.set(failed, folder, r.adoptSig(names))
	return added
}

// adoptSig is the icons folder's modification time and, for each failed
// file, its mode, size and modification time (or why it can't be read): what
// changes when the user fixes or removes the file.
func (r *Router) adoptSig(failed []string) string {
	dir := filepath.Join(r.config.DataDir, "icons")
	var b strings.Builder
	if fi, err := os.Stat(dir); err == nil {
		fmt.Fprintf(&b, "%d", fi.ModTime().UnixNano())
	} else {
		b.WriteString(err.Error())
	}
	sort.Strings(failed)
	for _, f := range failed {
		if fi, err := os.Lstat(filepath.Join(dir, f)); err == nil {
			fmt.Fprintf(&b, "|%s:%v:%d:%d", f, fi.Mode(), fi.Size(), fi.ModTime().UnixNano())
		} else {
			fmt.Fprintf(&b, "|%s:%v", f, err)
		}
	}
	return b.String()
}

func (r *Router) adoptOrphanIconsLocked() ([]string, map[string]string, string) {
	failed := map[string]string{}
	dir := filepath.Join(r.config.DataDir, "icons")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, failed, "" // nothing uploaded yet
	}
	if err != nil {
		slog.Error("icons: could not read the icons folder to add its files to the library", "component", "icons", "dir", dir, "error", err)
		return nil, failed, "the folder can't be read: " + plainOr(err, plainerr.LogsHaveReason)
	}

	// The image URLs and ids that already have a row.
	libraryErr := func(err error) ([]string, map[string]string, string) {
		slog.Error("icons: could not read the icon library to add files to it", "component", "icons", "error", err)
		return nil, failed, "HOPS couldn't read Your icons: " + plainOr(err, plainerr.LogsHaveReason)
	}
	have := map[string]bool{}
	ids := map[string]bool{}
	rows, err := r.db.Query(`SELECT id, COALESCE(image_url, '') FROM icons`)
	if err != nil {
		return libraryErr(err)
	}
	for rows.Next() {
		var id, img string
		if err := rows.Scan(&id, &img); err != nil {
			_ = rows.Close() // the Scan error is the one reported
			return libraryErr(err)
		}
		ids[id] = true
		if img != "" {
			have[img] = true
		}
	}
	rerr := rows.Err()
	if cerr := rows.Close(); rerr == nil && cerr != nil {
		rerr = cerr
	}
	if rerr != nil {
		return libraryErr(rerr)
	}

	var orphans []os.DirEntry
	for _, e := range entries {
		name := e.Name()
		if adoptSkip(name) || have["/icons/"+name] {
			continue
		}
		if osMetadataFile(name) {
			slog.Debug("icons: not an icon (a file the system or a file share keeps)", "component", "icons", "file", name)
			continue
		}
		orphans = append(orphans, e)
	}
	if len(orphans) == 0 {
		return nil, failed, ""
	}

	// Name each one after a place that uses it: the layout must be readable,
	// or nothing is adopted now (the notice says why; it is tried again).
	doc, err := configdoc.Load(r.db)
	if err != nil {
		slog.Error("icons: could not read the dashboards to name icon files being added to the library", "component", "icons", "error", err)
		return nil, failed, fmt.Sprintf("the dashboards can't be read to name %s: %v", counted.Words(len(orphans), "icon file", "icon files"), err)
	}
	usage := iconUsageByURL(doc)

	var added []string
	for _, e := range orphans {
		name := e.Name()
		url := "/icons/" + name
		notIcon := ""
		switch {
		case !e.Type().IsRegular():
			notIcon = "not a plain file"
		case !database.ValidImageName(name) || !database.AllowedImageExt("icons", strings.ToLower(filepath.Ext(name))):
			notIcon = "not an icon file name HOPS uses (PNG, JPEG, GIF, WebP or SVG)"
		}
		if notIcon != "" {
			// Not an icon: a notice only when a dashboard uses it as one
			// (then its picture is broken); otherwise logged.
			if len(usage[url]) > 0 {
				failed[name] = notIcon
			} else {
				slog.Warn("icons: a file in the icons folder is not an icon; left alone", "component", "icons", "file", name, "reason", notIcon)
			}
			continue
		}
		if err := readable(filepath.Join(dir, name)); err != nil {
			why := errEmptyIconFile.Error()
			if !errors.Is(err, errEmptyIconFile) {
				logRaw("icons: an icon file can't be read", err, "file", name)
				why = plainOr(err, plainerr.LogsHaveReason)
			}
			failed[name] = "it can't be read: " + why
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
			failed[name] = "HOPS can't make a name for it from its file name; rename the file"
			continue
		}
		iconName := adoptedName(usage[url], stem)
		if _, err := r.db.Exec(
			"INSERT INTO icons (id, name, icon, category_id, image_url, is_preset) VALUES (?, ?, '', ?, ?, 0)",
			id, iconName, database.UploadsCategoryID, url,
		); err != nil {
			logRaw("icons: an icon file couldn't be added", err, "file", name)
			failed[name] = "it couldn't be added to Your icons: " + plainOr(err, plainerr.LogsHaveReason)
			continue
		}
		ids[id] = true
		added = append(added, name)
		slog.Info("icons: added an uploaded icon file to the library (Uploads)", "component", "icons", "file", name, "id", id, "name", iconName, "used", len(usage[url]))
	}
	for f, why := range failed {
		slog.Warn("icons: could not add an icon file to the library", "component", "icons", "file", f, "reason", why)
	}
	if len(added) > 0 {
		slog.Info("icons: added uploaded icon files that had no library entry to Uploads", "component", "icons", "added", len(added), "failed", len(failed))
	}
	return added, failed, ""
}

// readable opens the file and reads its first byte (an empty file is not an image).
// errEmptyIconFile is readable's plain refusal for an empty file.
var errEmptyIconFile = errors.New("the file is empty")

func readable(path string) error {
	f, err := os.Open(path) // #nosec G304 -- path is a validated name under the data dir's icons folder
	if err != nil {
		return err
	}
	defer f.Close()
	var b [1]byte
	if _, err := f.Read(b[:]); err != nil {
		if errors.Is(err, io.EOF) {
			return errEmptyIconFile
		}
		return err
	}
	return nil
}

// iconsFolderWords is the icons folder as a reader is told it: the place in words, as the Old files list says it
// (store old_files.go); the server's path is for HOPS's log only (review M3, R29).
const iconsFolderWords = "the folder icons in HOPS's data folder"

// iconAdoptNotice is the sticky admin notice for icon files that couldn't be
// added to the library, or a folder or library that couldn't be read. A load
// tries again when something changed: always after a folder or library
// problem; for failed files, when the folder or one of them changed.
func (r *Router) iconAdoptNotice() (notice, bool) {
	if !r.iconAdopt.any() {
		return notice{}, false
	}
	_, names, folder, sig := r.iconAdopt.snapshot()
	if folder != "" || r.adoptSig(names) != sig {
		r.adoptOrphanIcons()
	}
	files, _, folder, _ := r.iconAdopt.snapshot()
	link := &noticeLink{Href: "/settings/icons", Label: "Settings › Icons"}
	if folder != "" {
		return notice{
			ID: "icon-adopt-failed",
			Text: "HOPS couldn't look in " + iconsFolderWords + " for icon files to add to Settings › Icons: " + folder +
				". Some of your icons may be missing from that list. " + checkDataFolder + " HOPS tries again each time this page loads.",
			Level: "warning", Sticky: true, Link: link,
		}, true
	}
	if len(files) == 0 {
		return notice{}, false
	}
	return notice{
		ID: "icon-adopt-failed",
		Text: fmt.Sprintf("HOPS couldn't add %s in %s to Settings › Icons: %s. "+
			"Tiles that use %s may show no icon. %s HOPS tries again when the files change.",
			counted.Words(len(files), "icon file", "icon files"), iconsFolderWords, strings.Join(files, ", "),
			map[bool]string{true: "it", false: "them"}[len(files) == 1], checkDataFolder),
		Level:  "warning",
		Sticky: true,
		Link:   link,
	}, true
}
