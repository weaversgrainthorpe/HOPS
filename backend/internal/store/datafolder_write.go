package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// Writing the data folder into the new model (design §2.4, §2.8, §2.13, §5.2 step 6). Write runs inside
// the conversion's one transaction (WithPictures's: tx and add), after the old tables (phase 2.2) and
// before the dashboards document (phase 2.1), whose pictures Pictures answers; Finish runs last, in the same
// transaction. Every picture of yours comes in through the one door with how it came in (added_by), each
// once: identical files are one entry (the oldest in use keeps its name; the merge is listed), a file with
// the same name but other bytes is another picture (never merged). Nothing is moved or deleted here; the copy
// plan Finish gives says which old file is now which pictures/<sha256>.<ext> (phase 2.4 checks each against
// its fingerprint, then removes the old files).

// PlannedCopy is one old picture file and the picture it now is.
type PlannedCopy struct {
	From      string // the old file, in the data folder ("icons/a.png", "attic/icons/<sha256>")
	To        string // the picture's file, in the data folder ("pictures/<sha256>.png")
	SHA256    string // the fingerprint both must have: 2.4 refuses a file that doesn't
	MediaType string
	Bytes     int64
}

// removedEntry is one picture that couldn't be kept, with where it was used (the removed-pictures list).
type removedEntry struct{ pic RemovedPicture }

// listedRemoval is an icon or background of yours removed with its picture (FolderConverted.listed).
type listedRemoval struct {
	at        int    // its line in Changes
	key, name string // its removed-pictures key ("<kind>\x00<address shown>") and its name
	own       string // its own use's place (the list itself), not a use by anything else
}

// FolderConverted is what Write did, for Pictures and Finish.
type FolderConverted struct {
	Changes []Change
	ctx     context.Context
	tx      *sql.Tx
	add     *Adder
	df      *DataFolder
	outside *OutsideCopies
	refs    map[string]*Added // "<list>\x00<old address>" → the entry it now is
	builtIn map[string]string // an old icon address → the built-in icon HOPS uses for it
	// offered: old files handed to the door (or to the converter, which hands them to it), by their path in
	// the data folder. Only those whose fingerprint the door took (a picture_files row) are in the copy plan;
	// a refused one is listed where it was used.
	offered map[string]*oldFile
	// forBackups: the offered old files only a backup needed (needs), by their path: nothing else brought them in.
	forBackups map[string]bool
	// addedOutside: the lists' pictures from other websites the door really added (never one already an entry), by
	// outsideKeyOf; with the dashboards' (copiedIn), what "Copied … into HOPS" counts.
	addedOutside map[string]bool
	removed      []*removedEntry
	byAddr       map[string]*removedEntry // "<kind>\x00<address shown>"
	// listed: each icon or background of yours removed with its picture, its line in Changes and its own use (Your
	// icons/backgrounds › …), so Finish can say one nothing used as such and name it where it was used (review r30).
	listed     []listedRemoval
	bgCats     map[string]string // an old background category's id → its pointer now
	bgCatNames map[string]string // an old background category's id → its name, for a second with that id
	// Carried: the older HOPS's backup notices raised as notices (notices()), each with its old sentence as its
	// technical side, which the upgrade logs once after its commit (fix round 25: no screen shows it).
	Carried []NewNotice
}

func (r *FolderConverted) note(ch Change) { r.Changes = append(r.Changes, ch) }

// Write brings the data folder's pictures and lists in, inside tx through add: your icons (old's
// YourIconPictures, phase 2.2) and what points at them (old.PictureUses), the background categories and
// backgrounds list, the pictures in the backgrounds folder a release showed though the list didn't name
// them, and the backup notices. outside is what CopyOutsideOnce copied (nil: nothing was).
func (df *DataFolder) Write(ctx context.Context, tx *sql.Tx, add *Adder, old *OldConverted, outside *OutsideCopies) (*FolderConverted, error) {
	r := &FolderConverted{ctx: ctx, tx: tx, add: add, df: df, outside: outside, refs: map[string]*Added{},
		builtIn: map[string]string{}, offered: map[string]*oldFile{}, forBackups: map[string]bool{}, addedOutside: map[string]bool{},
		byAddr: map[string]*removedEntry{}, bgCats: map[string]string{}, bgCatNames: map[string]string{}}
	r.Changes = append(r.Changes, df.changes...)
	if outside != nil {
		for _, n := range outside.leftovers {
			r.note(Change{Kind: ChangeCopyNotRemoved, Old: n, Reason: reasonEarlierStop})
		}
	}
	if old == nil {
		old = &OldConverted{}
	}
	for _, p := range old.YourIconPictures {
		if err := r.yourIcon(p); err != nil {
			return nil, err
		}
	}
	for _, u := range old.PictureUses {
		if err := r.pictureUse(u); err != nil {
			return nil, err
		}
	}
	steps := []func() error{r.backgroundCategories, r.backgroundsList, r.backgroundsFound, r.notices}
	for _, step := range steps {
		if err := step(); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// ---- bringing one picture in -----------------------------------------------------------------------

// fromFolder is the old file an address names in the data folder ("/icons/a.png", "/backgrounds/b.jpg"),
// or nil; named is false when the address isn't one of the data folder's.
func (df *DataFolder) fromFolder(address string) (f *oldFile, named bool) {
	rel, ok := oldFolderFile(address)
	if !ok {
		return nil, false
	}
	dir, name, _ := strings.Cut(rel, "/")
	if dir == oldIconsDir {
		return df.icons[name], true
	}
	return df.bgFiles[name], true
}

// refKey names the picture at address in list once, however the old data wrote it: a picture of HOPS's own
// folder without its ?… or #… ending (as a browser fetched it), an outside one as written.
func refKey(list, address string) string {
	a := strings.TrimSpace(address)
	if !isOutside(a) {
		a = pathOf(a)
	}
	return list + "\x00" + a
}

// shown is an address as the listing keeps it: with any password or key taken out (R17).
func shown(address string) string { return configdoc.MaskURLSecrets(strings.TrimSpace(address)) }

// unusable is why a picture HOPS couldn't use can't be kept, its removal reason from the one mapping.
func unusable(changeReason string) *unkept {
	return &unkept{change: changeReason, removal: unusableRemoval(changeReason)}
}

// unkept is why a picture can't be kept: the reason its line gives (a change reason; "" for a file that
// wasn't there), and the removed-pictures list's reason (one of RemovalReasons). Its technical side, when it has one,
// is written to HOPS's log where it is found (fix round 28: the list keeps no detail column).
type unkept struct{ change, removal string }

// picture is one picture to bring in: its bytes (from the old folder or the one-time copy) and the old file
// they came from, or why it can't be kept.
func (r *FolderConverted) picture(list, address string) (b []byte, f *oldFile, u *unkept, err error) {
	if isDataAddress(address) {
		// A picture kept inside the old data (a detector's own; owner, 2026-12-05, line 3): its bytes, a Windows icon
		// as a PNG of its largest picture (the door takes no icons).
		b, ok, tooBig := dataPicture(address, maxDataPicture(list))
		switch {
		case tooBig:
			return nil, nil, unusable(reasonTooBig), nil
		case !ok:
			return nil, nil, unusable(reasonUnreadable), nil
		}
		if http.DetectContentType(b) == "image/x-icon" {
			if b, ok = icoToPNG(b); !ok {
				return nil, nil, unusable(reasonUnreadable), nil
			}
		}
		return b, nil, nil, nil
	}
	if isOutside(address) {
		c, ok := r.outside.copied(list, address)
		if !ok {
			why := r.outside.why(list, address)
			return nil, nil, &unkept{removal: why.Reason}, nil
		}
		b, err := os.ReadFile(c.path) // #nosec G304 -- HOPS's own temporary copy in its data folder
		if err == nil {
			if sum := sha256.Sum256(b); hex.EncodeToString(sum[:]) != c.sha {
				err = errors.New("it changed after HOPS copied it")
			}
		}
		if err != nil {
			return nil, nil, nil, failure(dataFolderUnreadable, "reading the copy of "+trunc(shown(address)), err)
		}
		return b, nil, nil, nil
	}
	f, named := r.df.fromFolder(address)
	switch {
	case !named:
		return nil, nil, unusable(reasonNotAddress), nil
	case f == nil:
		return nil, nil, &unkept{removal: removalMissing}, nil
	case f.size == 0:
		r.offered[f.rel] = f
		return nil, f, unusable(reasonEmptyFile), nil
	case f.media == "":
		r.offered[f.rel] = f
		return nil, f, unusable(reasonNotAPicture), nil
	}
	b, err = readBytes(f)
	if err == nil {
		r.offered[f.rel] = f
	}
	return b, f, nil, err
}

// remove adds a picture that couldn't be kept to the removed-pictures list (once per address), with a use.
func (r *FolderConverted) remove(kind, address, reason string, use RemovedUse) {
	k := r.removedKey(kind, address)
	addr := k[len(kind)+1:]
	e := r.byAddr[k]
	if e == nil {
		e = &removedEntry{pic: RemovedPicture{Kind: kind, Address: addr, Reason: reason}}
		r.byAddr[k] = e
		r.removed = append(r.removed, e)
	}
	if use.Place != "" {
		e.pic.Uses = append(e.pic.Uses, use)
	}
}

// removedKey is a removed picture's key in byAddr: its kind and its address as shown (a data-folder file by its path).
func (r *FolderConverted) removedKey(kind, address string) string {
	addr := shown(address)
	if f, named := r.df.fromFolder(address); named && f != nil {
		addr = f.rel
	}
	return kind + "\x00" + addr
}

// bring brings the picture at address into list through the door, as name in category, at most once per
// address (a second entry for the same address uses the first). It answers the entry, or nil and why it
// couldn't be kept (listed by the caller). What it brings is in the copy plan only once the door has taken it
// (Finish asks the database).
func (r *FolderConverted) bring(list, address, name, category, addedBy string) (*Added, *unkept, error) {
	key := refKey(list, address)
	if a, ok := r.refs[key]; ok {
		return a, nil, nil
	}
	b, _, u, err := r.picture(list, address)
	if err != nil || u != nil {
		return nil, u, err
	}
	if b, err = (folderPictures{r}).UploadCheck(list, address, b); err != nil {
		slog.Warn("a picture couldn't be kept: HOPS's check of pictures refused it", "component", "pictures", "list", list,
			"address", shown(address), "detail", err.Error())
		return nil, &unkept{change: reasonNotAPicture, removal: removalNotPicture}, nil
	}
	if strings.TrimSpace(name) == "" {
		base := path.Base(pathOf(address))
		name = strings.TrimSuffix(base, path.Ext(base))
	}
	in := NewPicture{Bytes: b, Name: TidyName(name, "Picture"), Category: category, AddedBy: addedBy}
	var a *Added
	if list == "icons" {
		a, err = r.add.Icon(in)
	} else {
		a, err = r.add.Background(in)
	}
	var refused *Refused
	if errors.As(err, &refused) {
		slog.Warn("a picture couldn't be kept: HOPS's check of pictures refused it", "component", "pictures", "list", list,
			"address", shown(address), "detail", refused.Technical)
		return nil, &unkept{change: reasonNotAPicture, removal: removalNotPicture}, nil
	}
	if err != nil {
		return nil, nil, err
	}
	r.refs[key] = a
	if isOutside(address) && !a.Reused {
		r.addedOutside[outsideKeyOf(list, strings.TrimSpace(address))] = true
	}
	return a, nil, nil
}

// categoryOr is category when list's category table has it, else "" (the list's Uploads), listed.
func (r *FolderConverted) categoryOr(table, category, field, name string) (string, error) {
	if category == "" {
		return "", nil
	}
	if _, ok, err := resolveCategory(r.ctx, r.tx, table, category); err != nil {
		return "", writeFailed("finding the category of "+trunc(name), err)
	} else if !ok {
		r.note(Change{Kind: ChangeEntryFixed, Field: field, Old: name, Reason: reasonCategoryToUploads})
		return "", nil
	}
	return category, nil
}

// ---- your icons ------------------------------------------------------------------------------------

func (r *FolderConverted) yourIcon(p OldIconPicture) error {
	addr := strings.TrimSpace(p.Address)
	use := RemovedUse{Place: "Your icons › " + quotedText(nameOr(p.Name))}
	if isOutside(addr) {
		if file, ok := ownDashboardIcon(addr); ok {
			r.builtIn[addr] = appPrefix + file
			r.note(Change{Kind: ChangeListOutsideBuiltIn, Field: "icons", Old: p.Name, New: shown(addr)})
			return nil
		}
	}
	cat, err := r.categoryOr(IconCategories, p.Category, "icons", p.Name)
	if err != nil {
		return err
	}
	origin := originOf(addr)
	_, again := r.refs[refKey("icons", addr)]
	a, u, err := r.bring("icons", addr, p.Name, cat, origin)
	if err != nil {
		return err
	}
	if a == nil {
		r.listRemoved("icons", "icon", addr, p.Name, u, use)
		return nil
	}
	if a.Reused || again {
		r.note(Change{Kind: ChangeListPictureMerged, Field: "icons", Old: p.Name, New: a.Name})
	}
	if isOutside(addr) {
		r.note(Change{Kind: ChangeListOutsideCopied, Field: "icons", Old: p.Name, New: shown(addr)})
	}
	if p.Colour != "" {
		r.note(Change{Kind: ChangeEntryFixed, Field: "icons", Old: p.Name, Reason: reasonIconColourGone})
	}
	return nil
}

// listRemoved lists an entry of list that couldn't be kept, and adds it to the removed-pictures list.
func (r *FolderConverted) listRemoved(list, kind, addr, name string, u *unkept, use RemovedUse) {
	switch {
	case isOutside(addr) && u.change == "":
		r.note(Change{Kind: ChangeListOutsideRemoved, Field: list, Old: name, New: shown(addr), Reason: u.removal})
	case u.removal == removalMissing:
		r.note(Change{Kind: ChangeListPictureMissing, Field: list, Old: name, New: shown(addr)})
	default:
		r.note(Change{Kind: ChangeListPictureUnusable, Field: list, Old: name, New: shown(addr), Reason: u.change})
	}
	r.listed = append(r.listed, listedRemoval{at: len(r.Changes) - 1, key: r.removedKey(kind, addr), name: name, own: use.Place})
	r.remove(kind, addr, u.removal, use)
}

// iconFor is the icon an old icon address now is: an entry brought in (bringing one in if a row of yours
// points at a picture no icon of yours named), or a built-in; or nil and why it couldn't be kept.
func (r *FolderConverted) iconFor(addr string) (string, *unkept, error) {
	addr = strings.TrimSpace(addr)
	if b, ok := r.builtIn[addr]; ok {
		return b, nil, nil
	}
	if isOutside(addr) {
		if file, ok := ownDashboardIcon(addr); ok {
			return appPrefix + file, nil, nil
		}
	}
	a, u, err := r.bring("icons", addr, "", "", originOf(addr))
	if err != nil || a == nil {
		return "", u, err
	}
	return a.Ref, nil, nil
}

// pictureUse points a row (an icon category's or a detector's icon, phase 2.2) at its picture's icon; one
// whose picture couldn't be kept shows HOPS's plain icon, listed.
func (r *FolderConverted) pictureUse(u OldPictureUse) error {
	return r.pointAt(u.Table, u.RowID, u.Address)
}

// useWords names a row that uses a picture, for the removed-pictures list: `the detector "My box"`.
var useWords = map[string]string{IconCategories: "the icon category", BackgroundCategories: "the background category",
	"detectors": "the detector"}

func (r *FolderConverted) pointAt(table string, id int64, addr string) error {
	var name sql.NullString
	if err := r.tx.QueryRowContext(r.ctx, `SELECT coalesce(name, builtin_key) FROM `+table+` WHERE id = ?`, id).Scan(&name); err != nil {
		return writeFailed("reading the name of a row that used a picture", err)
	}
	var ptr string
	var u *unkept
	var err error
	if isDataAddress(addr) {
		// Its own picture, kept inside the old data: one of your uploaded icons, named after it (owner, 2026-12-05).
		var a *Added
		if a, u, err = r.bring("icons", addr, name.String, "", originOf(addr)); a != nil {
			ptr = a.Ref
			r.note(Change{Kind: ChangeListPictureFromData, Field: table, Old: name.String, New: a.Name})
		}
	} else {
		ptr, u, err = r.iconFor(addr)
	}
	if err != nil {
		return err
	}
	if ptr == "" {
		if isDataAddress(addr) {
			// A picture kept inside the data was never at an address (as the dashboards' own: removals): its mark only.
			r.note(Change{Kind: ChangePictureUseLost, Field: table, Old: name.String, New: fact(addr), Reason: u.change})
			return nil
		}
		r.note(Change{Kind: ChangePictureUseLost, Field: table, Old: name.String, New: shown(addr), Reason: u.change})
		r.remove("icon", addr, u.removal, RemovedUse{Place: rowUseWords(table, name.String), RowTable: table, RowID: id})
		return nil
	}
	choice, iconID, err := categoryIcon(r.ctx, r.tx, ptr)
	if err != nil {
		return err
	}
	if _, err := r.tx.ExecContext(r.ctx, `UPDATE `+table+` SET icon_choice = ?, icon_id = ? WHERE id = ?`, choice, iconID, id); err != nil {
		return writeFailed("pointing a row at its icon", err)
	}
	return nil
}

// ---- backgrounds -----------------------------------------------------------------------------------

// releasedBackgroundCategorySeeds: the built-in background categories as every release wrote them into
// backgrounds.json (git show <tag>:backend/internal/api/handlers.go, defaultCategories, v2.0.0 to v3.1.0):
// one that is still exactly so is HOPS's own, read from HOPS (no row).
var releasedBackgroundCategorySeeds = map[string]releasedSeed{
	"smarthome": {names: []string{"Smart Home", "Smart home"}},
	"uploaded":  {names: []string{"Uploaded"}, icons: []string{"mdi:folder-image"}},
}

func (r *FolderConverted) backgroundCategories() error {
	if r.df.bgList == nil {
		return nil
	}
	pos := 0
	for _, c := range r.df.bgList.Categories {
		id, name, icon := strings.TrimSpace(c.ID), strings.TrimSpace(c.Name), strings.TrimSpace(c.Icon)
		if _, seen := r.bgCats[id]; seen {
			r.note(Change{Kind: ChangeCategoryMerged, Old: name, New: r.bgCatNames[id]})
			continue
		}
		r.bgCatNames[id] = name
		if b, ok := BuiltInCategory(BackgroundCategories, id); ok && name == "" {
			r.bgCatNames[id] = b.Name
		}
		if b, ok := BuiltInCategory(BackgroundCategories, id); ok {
			if err := r.cats().builtIn(BackgroundCategories, b, name, icon, releasedBackgroundCategorySeeds[b.Key]); err != nil {
				return err
			}
			r.bgCats[id] = id
			continue
		}
		rowID, err := r.cats().yours(BackgroundCategories, name, icon, pos)
		if err != nil {
			return err
		}
		if rowID != 0 {
			pos++
			r.bgCats[id] = YoursRef(rowID)
		}
	}
	return nil
}

// cats is the one category conversion (categories_convert.go), a picture pointed at once it is brought in.
func (r *FolderConverted) cats() catConv {
	return catConv{ctx: r.ctx, q: r.tx, note: r.note, picture: r.pointAt}
}

// backgroundsList brings in every entry of the backgrounds list, in its order (the oldest first).
func (r *FolderConverted) backgroundsList() error {
	if r.df.bgList == nil {
		return nil
	}
	// An older HOPS's list can hold one built-in file in several entries (3.1's catalogue listed some under several
	// names; its gallery showed each address once): one entry gone with one name is one fact, so one line (review
	// 3.6c list r3, P8); another name for it is an entry of its own, named on its own line.
	gone := map[[2]string]bool{}
	for _, e := range r.df.bgList.Images {
		addr, name := strings.TrimSpace(e.URL), strings.TrimSpace(e.Name)
		if f, ok := strings.CutPrefix(addr, "/presets/"); ok {
			if _, known := BuiltInBackground(presetPrefix + f); !known && !gone[[2]string{addr, name}] {
				gone[[2]string{addr, name}] = true
				r.note(Change{Kind: ChangeEntryDropped, Field: "backgrounds", Old: name, Reason: reasonBuiltInGone})
			}
			continue // a built-in is read from HOPS: nothing to keep
		}
		cat := ""
		switch c := strings.TrimSpace(e.Category); {
		case c == "":
		case r.bgCats[c] != "":
			cat = r.bgCats[c]
		default:
			if _, ok := BuiltInCategory(BackgroundCategories, c); ok {
				cat = c
			} else {
				r.note(Change{Kind: ChangeEntryFixed, Field: "backgrounds", Old: name, Reason: reasonCategoryToUploads})
			}
		}
		if err := r.oneBackground(addr, name, cat); err != nil {
			return err
		}
	}
	return nil
}

func (r *FolderConverted) oneBackground(addr, name, cat string) error {
	_, again := r.refs[refKey("backgrounds", addr)] // the same file listed twice: one entry, listed as a merge
	a, u, err := r.bring("backgrounds", addr, name, cat, originOf(addr))
	if err != nil {
		return err
	}
	if a == nil {
		r.listRemoved("backgrounds", "background", addr, name, u, RemovedUse{Place: "Your backgrounds › " + quotedText(nameOr(name))})
		return nil
	}
	if a.Reused || again {
		r.note(Change{Kind: ChangeListPictureMerged, Field: "backgrounds", Old: name, New: a.Name})
	}
	if isOutside(addr) {
		r.note(Change{Kind: ChangeListOutsideCopied, Field: "backgrounds", Old: name, New: shown(addr)})
	}
	return nil
}

// releasedFoundExts: the files in the backgrounds folder a release showed though the list didn't name them,
// as "Uploaded Image N" in Uploaded (v3.1.0 handlers.go, handleListBackgrounds).
var releasedFoundExts = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true}

// backgroundsFound brings in the pictures in the backgrounds folder that the list doesn't name, with the
// names a release showed them by, so Your backgrounds holds what it held.
func (r *FolderConverted) backgroundsFound() error {
	listed := map[string]bool{}
	if r.df.bgList != nil {
		for _, e := range r.df.bgList.Images {
			listed[strings.TrimSpace(e.URL)] = true
		}
	}
	n := 0
	for _, name := range sortedKeys(r.df.bgFiles) {
		addr := "/" + oldBackgroundsDir + "/" + name
		if listed[addr] || !releasedFoundExts[strings.ToLower(path.Ext(name))] {
			continue
		}
		n++
		if f := r.df.bgFiles[name]; f.media == "" || f.size == 0 {
			continue // not a picture: Finish lists it as not kept
		}
		if err := r.oneBackground(addr, "Uploaded Image "+strconv.Itoa(n), ""); err != nil {
			return err
		}
	}
	return nil
}

// ---- notices --------------------------------------------------------------------------------------

// notices carries the backup notices still showing (backups/.notices.json) as notices; the two whose
// subject is gone (a rotation limit HOPS no longer has, the attic's list) are listed in words of their own, the
// old sentence only in HOPS's log (logListed).
func (r *FolderConverted) notices() error {
	n := r.df.notices
	if n == nil {
		return nil
	}
	now := hopstime.NowMillis()
	// Each keeps the moment it happened (not the upgrade's: review S3), and no other moment (an older HOPS didn't
	// keep when the backup it restored was made); its old sentence is the Detail, logged after the commit (Carried).
	raise := func(p *oldProblem, kind, subject string) error {
		if p == nil {
			return nil
		}
		at := now
		if !p.At.IsZero() && p.At.UnixMilli() > 0 {
			at = p.At.UnixMilli()
		}
		n := NewNotice{Kind: kind, Subject: subject, At: at, Detail: p.Reason}
		if err := raiseNotice(r.ctx, r.tx, n); err != nil {
			return err
		}
		r.Carried = append(r.Carried, n)
		return nil
	}
	if err := raise(n.Restore, "restore-failed", causeOlderHOPS); err != nil {
		return err
	}
	if n.Recovered != nil {
		subject := ""
		if strings.Contains(n.Recovered.Reason, "undone") {
			subject = "undone"
		}
		if err := raise(n.Recovered, "restore-recovered", subject); err != nil {
			return err
		}
	}
	if err := raise(n.Images, "pictures-missing", "restore"); err != nil {
		return err
	}
	if n.Ceiling != nil {
		r.note(Change{Kind: ChangeOldNoticeEnded, Field: noticeCeiling, Old: n.Ceiling.Reason})
	}
	if n.Index != nil {
		r.note(Change{Kind: ChangeOldNoticeEnded, Field: noticeIndex, Old: n.Index.Reason})
	}
	return nil
}

// ---- the dashboards' pictures ----------------------------------------------------------------------

// Pictures answers the dashboards document's pictures (phase 2.1's OldPictures): an entry already brought in
// is pointed at as it is; a picture in the old folder or copied from another website is handed over to come
// in through the door; anything else isn't there (the converter removes it and lists it).
func (r *FolderConverted) Pictures() OldPictures { return folderPictures{r} }

type folderPictures struct{ r *FolderConverted }

func (p folderPictures) Picture(list, ref string) (OldPicture, bool, error) {
	r := p.r
	addr := strings.TrimSpace(ref)
	if a, ok := r.refs[refKey(list, addr)]; ok {
		return OldPicture{Ref: a.Ref, Name: a.Name}, true, nil
	}
	b, _, u, err := r.picture(list, addr)
	switch {
	case err != nil:
		return OldPicture{}, false, err
	case u != nil && u.change != "":
		// Found, but not a picture HOPS can use: the converter lists it with this reason, worded as in the lists.
		return OldPicture{Unusable: u.change}, true, nil
	case u != nil:
		// Not there (or not copied in): the converter removes it and lists it, with why for an outside one.
		return OldPicture{NotCopied: u.removal}, false, nil
	}
	return OldPicture{Bytes: b}, true, nil
}

// UploadCheck gives a copy made from another website exactly the import's checks (importPics.UploadCheck: an upload's,
// judged by its bytes alone, never its address's ending), so a damaged picture is removed and listed, never kept as if
// it were good (phase 3.9 b14). A picture of HOPS's own data (the old folder's, or one kept inside the data) keeps its
// bytes.
func (p folderPictures) UploadCheck(list, ref string, b []byte) ([]byte, error) {
	if !isOutside(ref) {
		return b, nil
	}
	return asUploaded(list, "", b)
}

// ---- finishing ------------------------------------------------------------------------------------

// Finish, after the dashboards document is converted (its changes in docChanges), writes the backups and
// the pictures they need, lists the old files nothing kept, writes the removed-pictures list for event (one
// of RemovalEvents) with every place each picture was used (and its notice), and answers the copy plan.
func (r *FolderConverted) Finish(event string, docChanges []Change, now int64) ([]PlannedCopy, error) {
	if err := r.backups(); err != nil {
		return nil, err
	}
	if !r.df.restored { // a restored backup's pictures are HOPS's own files, not an old folder left behind
		if err := r.unusedFiles(); err != nil {
			return nil, err
		}
	}
	if err := r.removals(event, docChanges, now); err != nil {
		return nil, err
	}
	var plan []PlannedCopy
	for _, rel := range sortedKeys(r.offered) {
		f := r.offered[rel]
		ok, err := r.hasRow(`picture_files WHERE sha256 = ?`, f.sha)
		if err != nil {
			return nil, err
		}
		if ok {
			plan = append(plan, PlannedCopy{From: f.rel, To: "pictures/" + fileName(f.sha, f.media), SHA256: f.sha,
				MediaType: f.media, Bytes: f.size})
		}
	}
	return plan, nil
}

// hasRow: the query (a table and its WHERE) finds a row.
func (r *FolderConverted) hasRow(query string, args ...any) (bool, error) {
	var n int
	if err := r.tx.QueryRowContext(r.ctx, `SELECT count(*) FROM `+query, args...).Scan(&n); err != nil {
		return false, writeFailed("checking what the door took", err)
	}
	return n > 0, nil
}

// orphanIconName is the name in Uploads of an icon file of an older release that no list named and nothing used: the
// name HOPS 3.1 gave an upload with no name, "Uploaded icon", when the file's name is the random code 3.0 and 3.1 gave
// every upload (32 hex digits, which the reader never saw as a name: wording round W7); else "" (its file's name).
func orphanIconName(rel string) string {
	base := path.Base(rel)
	if randomUploadName.MatchString(strings.TrimSuffix(base, path.Ext(base))) {
		return "Uploaded icon"
	}
	return ""
}

var randomUploadName = regexp.MustCompile(`^[0-9a-f]{32}$`)

// unusedFiles brings in, or lists as not kept, the files in the old icons and backgrounds folders that nothing
// brought in. A picture in the old icons folder that no list named and nothing used is one of yours HOPS 3.1 kept
// with no entry in its icons list (an icon uploaded without a category, as its picker's "Add icon › Upload image"
// did, and as HOPS 2 and imports left them; 3.1 added each to Uploads at its next start): it is added to your icons'
// Uploads under its file's name, with no line (controller ruling 2026-12-15: orphan 3.1 icon files go to Uploads at
// the upgrade, as 3.1 itself did). Any other file nothing used is listed as not kept.
func (r *FolderConverted) unusedFiles() error {
	for _, d := range []struct {
		dir   string
		files map[string]*oldFile
	}{{oldIconsDir, r.df.icons}, {oldBackgroundsDir, r.df.bgFiles}} {
		for _, name := range sortedKeys(d.files) {
			f := d.files[name]
			if _, offered := r.offered[f.rel]; offered && !(d.dir == oldIconsDir && r.forBackups[f.rel]) {
				continue // in the plan, or listed where it was used (an icon file only a backup needed is still one of yours)
			}
			reason := reasonNothingUsed
			if f.media == "" || f.size == 0 {
				reason = reasonNotAPicture
			} else if d.dir == oldIconsDir {
				a, u, err := r.bring("icons", "/"+f.rel, orphanIconName(f.rel), "", AddedByUpload)
				if err != nil {
					return err
				}
				if a != nil {
					continue
				}
				if reason = reasonNotAPicture; u != nil && u.change != "" {
					reason = u.change
				}
			}
			r.note(Change{Kind: ChangeFileNotKept, Field: d.dir, Old: name, Reason: reason})
		}
	}
	return nil
}

// backups writes each backup's row, pinned as its release kept it (a backup HOPS took by itself rotated; any
// other was kept), and the pictures it needs: the versions its record names, from the pictures in use, the
// ones that came with it, or the attic; a name whose version the record couldn't tell keeps every version HOPS
// has of it; a backup with no record HOPS can read keeps every picture there is (the attic, the pictures folders,
// the ones that came with it).
func (r *FolderConverted) backups() error {
	type idBackup struct {
		id, set int64
		b       *oldBackup
	}
	var unknown []idBackup
	versionsKept := map[string]bool{}
	for _, b := range r.df.backups {
		if b.size == 0 {
			r.note(Change{Kind: ChangeBackupNotRecorded, Old: b.name, Reason: reasonEmptyFile, Count: len(b.staged)})
			continue
		}
		if b.content == "" && !r.df.restored {
			return writeFailed("recording the backup "+trunc(b.name), errors.New("its content wasn't read before the upgrade"))
		}
		// Each backup gets a picture set of its own here; the sets that turn out to hold the same pictures are made one at
		// the end (mergeSamePictureSets), so old backups of the same pictures record them once too.
		res, err := r.tx.ExecContext(r.ctx, `INSERT INTO backup_picture_sets DEFAULT VALUES`)
		if err != nil {
			return writeFailed("recording the backup "+trunc(b.name), err)
		}
		set, err := res.LastInsertId()
		if err != nil {
			return writeFailed("reading the new picture set's number", err)
		}
		res, err = r.tx.ExecContext(r.ctx, `INSERT INTO backups (file_name, made_at, added_at, reason, upgrade_to, pinned,
  made_without_check, bytes, content_sha256, damaged_at, damage_detail, picture_set_id) VALUES (?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?)`,
			b.name, b.madeAt, nullMoment(b.addedAt), b.reason, nullText(b.upgradeTo), boolInt(b.pinned), b.size, b.content,
			nullMoment(b.damagedAt), nullText(b.damaged), set)
		if err != nil {
			return writeFailed("recording the backup "+trunc(b.name), err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return writeFailed("reading the new backup's number", err)
		}
		if b.timeFrom != "" {
			r.note(Change{Kind: ChangeBackupTime, Old: b.name, Reason: b.timeFrom, At: b.madeAt})
		}
		if b.damaged != "" {
			r.note(Change{Kind: ChangeBackupUnreadable, Old: b.name, Cause: b.damaged, At: b.madeAt})
		}
		if b.unchecked != "" {
			r.note(Change{Kind: ChangeBackupUnchecked, Old: b.name, Cause: b.unchecked, At: b.madeAt})
		}
		if b.record == nil {
			if b.recordWhy != "" {
				r.note(Change{Kind: ChangeBackupPicturesUnknown, Old: b.name, Reason: b.recordWhy, At: b.madeAt})
			}
			unknown = append(unknown, idBackup{id, set, b})
			continue
		}
		// Which picture each name was, for restoring or downloading this backup (no names are written into its file; S9):
		// the same names its content print was taken with (upgrade_backups.go).
		for _, n := range recordNames(b.record) {
			if _, err := r.tx.ExecContext(r.ctx, `INSERT INTO backup_picture_names (backup_id, path, picture_sha256) VALUES (?, ?, ?)`,
				id, n.path, n.sha); err != nil {
				return writeFailed("recording which picture each name of a backup was", err)
			}
		}
		for _, key := range sortedKeys(b.record) {
			h := b.record[key]
			ok, err := r.needs(set, h, r.df.versionFor(b, key, h))
			if err != nil {
				return err
			}
			if !ok {
				_, name, _ := strings.Cut(key, "/")
				r.note(Change{Kind: ChangeBackupPictureGone, Old: b.name, New: name, At: b.madeAt})
				continue
			}
			versionsKept[h] = true
		}
		for _, key := range b.unresolved {
			kept := 0
			for _, f := range r.df.versionsOf(b, key) {
				ok, err := r.needs(set, f.sha, f)
				if err != nil {
					return err
				}
				if ok {
					kept++
					versionsKept[f.sha] = true
				}
			}
			_, name, _ := strings.Cut(key, "/")
			if kept == 0 {
				r.note(Change{Kind: ChangeBackupPictureGone, Old: b.name, New: name, At: b.madeAt})
				continue
			}
			r.note(Change{Kind: ChangeBackupPictureUnsure, Old: b.name, New: name, Count: kept, At: b.madeAt})
		}
	}
	if len(unknown) > 0 {
		var all []*oldFile
		for _, k := range sortedKeys(r.df.attic) {
			all = append(all, r.df.attic[k])
		}
		for _, m := range []map[string]*oldFile{r.df.icons, r.df.bgFiles} {
			for _, k := range sortedKeys(m) {
				all = append(all, m[k])
			}
		}
		for _, u := range unknown {
			files := append([]*oldFile(nil), all...)
			for _, k := range sortedKeys(u.b.staged) {
				files = append(files, u.b.staged[k])
			}
			for _, f := range files {
				ok, err := r.needs(u.set, f.sha, f)
				if err != nil {
					return err
				}
				if ok {
					versionsKept[f.sha] = true
				}
			}
			if _, err := r.tx.ExecContext(r.ctx, `INSERT OR IGNORE INTO backup_set_pictures (set_id, picture_sha256)
SELECT ?, sha256 FROM picture_files`, u.set); err != nil {
				return writeFailed("recording the pictures a backup may need", err)
			}
		}
	}
	if err := mergeSamePictureSets(r.ctx, r.tx); err != nil {
		return writeFailed("recording the pictures the backups need", err)
	}
	dropped := 0
	for _, k := range sortedKeys(r.df.attic) {
		if !versionsKept[r.df.attic[k].sha] {
			dropped++
		}
	}
	if dropped > 0 {
		r.note(Change{Kind: ChangeOldVersionsDropped, Count: dropped})
	}
	return nil
}

// needs records that the backup whose picture set is set needs the picture h, bringing f in (as a picture only a
// backup needs) when it isn't a picture already. false: the picture isn't anywhere HOPS can use it.
func (r *FolderConverted) needs(set int64, h string, f *oldFile) (bool, error) {
	var n int
	if err := r.tx.QueryRowContext(r.ctx, `SELECT count(*) FROM picture_files WHERE sha256 = ?`, h).Scan(&n); err != nil {
		return false, writeFailed("looking for a picture a backup needs", err)
	}
	if n == 0 {
		if f == nil || f.media == "" || f.size == 0 {
			return false, nil
		}
		b, err := readBytes(f)
		if err != nil {
			return false, err
		}
		if _, was := r.offered[f.rel]; !was {
			r.forBackups[f.rel] = true
		}
		r.offered[f.rel] = f
		if _, err := r.add.Kept(b); err != nil {
			var refused *Refused
			if errors.As(err, &refused) {
				return false, nil
			}
			return false, err
		}
	}
	if _, err := r.tx.ExecContext(r.ctx, `INSERT OR IGNORE INTO backup_set_pictures (set_id, picture_sha256) VALUES (?, ?)`, set, h); err != nil {
		return false, writeFailed("recording a picture a backup needs", err)
	}
	return true, nil
}

// removals writes the removed-pictures list for event: the data folder's own, and the dashboards' (each
// removed outside or missing picture, with every place it was used), and its notice.
func (r *FolderConverted) removals(event string, docChanges []Change, now int64) error {
	yours := map[string]string{} // a removed picture's key → the name of your icon or background it was
	for _, l := range r.listed {
		if _, ok := yours[l.key]; !ok {
			yours[l.key] = l.name
		}
	}
	for i := range docChanges {
		ch := docChanges[i]
		kind, list, addr, use, ok := removedUseOf(ch)
		if !ok {
			continue
		}
		if name := yours[r.removedKey(kind, addr)]; ch.Kind == ChangePictureMissing && name != "" && textOf(ch.New) == "" {
			docChanges[i].New = name // which of yours it used (review r30, R30-6)
		}
		switch ch.Kind {
		case ChangeOutsideRemoved:
			r.remove(kind, addr, r.outside.why(list, addr).Reason, use)
		case ChangePictureMissing:
			r.remove(kind, addr, removalMissing, use)
		case ChangePictureUnusable:
			r.remove(kind, addr, unusableRemoval(ch.Reason), use)
		}
	}
	// Copied in: as the import counts it (copiedIn), each picture from another website the door really added, once.
	copied := map[string]bool{}
	for k := range r.addedOutside {
		copied[k] = true
	}
	copiedIn(copied, docChanges)
	icons, backgrounds := copiedInCounts(copied)
	// An icon or background of yours that nothing else used: nothing you see changed (review r30, R30-5).
	for _, l := range r.listed {
		used := false
		if e := r.byAddr[l.key]; e != nil {
			for _, u := range e.pic.Uses {
				used = used || u.Place != l.own
			}
		}
		if !used {
			r.Changes[l.at].ShowsNow = reasonNothingUsed
		}
	}
	rem := Removal{At: now, Event: event, CopiedIcons: icons, CopiedBackgrounds: backgrounds}
	for _, e := range r.removed {
		rem.Pictures = append(rem.Pictures, e.pic)
	}
	sort.SliceStable(rem.Pictures, func(i, j int) bool { return rem.Pictures[i].Kind < rem.Pictures[j].Kind })
	id, err := RecordRemoval(r.ctx, r.tx, rem)
	if err != nil {
		return err
	}
	if id != 0 {
		return raiseNotice(r.ctx, r.tx, NewNotice{Kind: "pictures-removed", Subject: event, At: now})
	}
	return nil
}

// removedUseOf is, for a conversion's line ch that removed a picture (outside, missing or unusable), its kind and
// list, its address, and where it was used, with the thing's own id (ch.ID, kept through the upgrade), so the list can
// Locate it while it is still there (owner, 2026-12-10). ok is false for any other line, and for a picture kept
// inside the data (named after what used it, not by an address).
func removedUseOf(ch Change) (kind, list, addr string, use RemovedUse, ok bool) {
	switch ch.Kind {
	case ChangeOutsideRemoved, ChangePictureMissing, ChangePictureUnusable:
	default:
		return "", "", "", RemovedUse{}, false
	}
	addr = textOf(ch.Old)
	if addr == "" || isDataAddress(addr) {
		return "", "", "", RemovedUse{}, false
	}
	kind, list = "icon", "icons"
	if ch.Field == "value" || ch.Field == "images" {
		kind, list = "background", "backgrounds"
	}
	use = RemovedUse{Dashboard: ch.Place.Dashboard, Place: placeText(ch.Place)}
	switch ch.Place.Kind {
	case PlaceDashboard:
		use.DashboardID = ch.ID
	case PlaceTab:
		use.TabID = ch.ID
	case "":
	default:
		use.ItemID = ch.ID
	}
	return kind, list, addr, use, true
}

// placeText is where a thing is, made from its names at the time: `tab "Home" › folder "Apps" › tile "Plex"`.
func placeText(p Place) string {
	parts := []string{"the dashboard"}
	if p.Tab != "" {
		parts = nil
		parts = append(parts, "tab "+quotedText(p.Tab))
	}
	if p.Folder != "" {
		parts = append(parts, "folder "+quotedText(p.Folder))
	}
	switch p.Kind {
	case "", PlaceDashboard, PlaceTab:
	default:
		parts = append(parts, kindWord(p.Kind)+" "+quotedText(nameOr(p.Name)))
	}
	if p.Part == PartBackground || p.Part == PartColourBackground {
		parts = append(parts, "background")
	}
	return strings.Join(parts, " › ")
}
