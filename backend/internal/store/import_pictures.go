package store

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"sort"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// The pictures an older file holds at other websites (phase 3.9 b6; tenet 10, "Copying in old pictures, once"; Ruling
// R1). They are handled as the upgrade handles them (tenet 12, one way): each is copied in once, by the upgrade's
// fetching (copyOutsideForImport), BEFORE the import's transaction, so nothing is fetched while the database is held,
// and never in a preview; the conversion then brings each copy in through the door, and removes (and lists) any it
// couldn't copy. After the dashboards are saved, the removed pictures are recorded for Settings › Database › Removed
// pictures (event "import", the file's name) with every place each was used, by the ids THE IMPORT MADE (plan:560), so
// Locate never leads to a dashboard already here from the same file. A skipped dashboard's pictures are never fetched
// and never recorded. An export of this HOPS can't hold one (its pictures are inside it, by fingerprint).

// outsideToFetch is every picture at another website the older file's dashboards not skipped would show, but those
// the file itself carries (they need no fetch). nil choices: every dashboard; choices that don't fit the file: none
// (the import refuses them).
func outsideToFetch(o *oldImport, choices []ImportChoice) (OutsideAddresses, error) {
	list, _ := o.doc["dashboards"].([]any)
	if choices != nil && len(choices) != len(list) {
		return OutsideAddresses{}, nil
	}
	var kept []any
	for i, x := range list {
		if choices == nil || choices[i].Do != ImportSkip {
			kept = append(kept, x)
		}
	}
	return outsideOfDashboards(o, kept)
}

// outsideOfDashboards is the pictures at other websites the older file's dashboards ds show, but those the file
// carries and those of the tiles the import leaves out for their address (tileLeftOutForAddress).
func outsideOfDashboards(o *oldImport, ds []any) (OutsideAddresses, error) {
	if len(ds) == 0 {
		return OutsideAddresses{}, nil
	}
	doc := configdoc.Obj{}
	for k, v := range o.doc {
		doc[k] = v
	}
	doc["dashboards"] = ds
	found, err := findOutside(doc, nil, nil, tileLeftOutForAddress)
	if err != nil {
		return OutsideAddresses{}, err
	}
	notCarried := func(list string, addrs []string) []string {
		var out []string
		for _, a := range addrs {
			if _, carried, _ := o.pics.Picture(list, a); !carried {
				out = append(out, a)
			}
		}
		return out
	}
	return OutsideAddresses{Icons: notCarried("icons", found.Icons), Backgrounds: notCarried("backgrounds", found.Backgrounds)}, nil
}

// importPics answers the conversion's pictures for an older file: those the file carries, then the copies made from
// other websites; any other isn't there (the conversion removes it and lists it, with why for an outside one).
type importPics struct {
	im   *importer
	file filePictures
}

func (p importPics) Picture(list, ref string) (OldPicture, bool, error) {
	if p.im.asked == nil {
		p.im.asked = map[string]bool{}
	}
	p.im.asked[strings.TrimSpace(ref)] = true
	if pic, ok, err := p.file.Picture(list, ref); ok || err != nil {
		return pic, ok, err
	}
	if !isOutside(ref) {
		return OldPicture{}, false, nil
	}
	c, ok := p.im.outside.copied(list, ref)
	if !ok {
		return OldPicture{NotCopied: p.im.outside.why(list, ref).Reason}, false, nil
	}
	b, err := os.ReadFile(c.path) // #nosec G304 -- HOPS's own temporary copy in its data folder
	if err == nil {
		if sum := sha256.Sum256(b); hex.EncodeToString(sum[:]) != c.sha {
			err = errors.New("it changed after HOPS copied it")
		}
	}
	if err != nil {
		return OldPicture{}, false, failure(importFailed, "reading the copy of "+trunc(shown(ref)), err)
	}
	p.im.offered[outsideKeyOf(list, strings.TrimSpace(ref))] = c
	return OldPicture{Bytes: b}, true, nil
}

func (importPics) leavesOutRefusedTiles() {}

// copiedIn adds to copied, by its outsideKeyOf key, each picture from another website that a conversion's door really
// added (ChangeOutsideCopied, never one marked reused: it was already an entry of the list). THE one rule for "Copied …
// into HOPS", the import's (recordPictures) and the start-up upgrade's (FolderConverted.removals) alike.
func copiedIn(copied map[string]bool, changes []Change) {
	for _, ch := range changes {
		if ch.Kind != ChangeOutsideCopied || ch.reused {
			continue
		}
		list := "icons"
		if isBackgroundField(ch) {
			list = "backgrounds"
		}
		copied[outsideKeyOf(list, strings.TrimSpace(textOf(ch.Old)))] = true
	}
}

// copiedInCounts is how many of copied (copiedIn's keys) are icons, and how many backgrounds.
func copiedInCounts(copied map[string]bool) (icons, backgrounds int) {
	for k := range copied {
		if list, _, _ := strings.Cut(k, "\x00"); list == "icons" {
			icons++
		} else {
			backgrounds++
		}
	}
	return icons, backgrounds
}

// UploadCheck gives each picture the older file brings in (one it carries, or a copy made from another website for
// it) exactly an upload's checks (upload_checks.go). A picture the file carries is checked against the type its
// address claims; a copy made from another website is judged by its bytes alone, as the upgrade judges the copies it
// makes (its door reads the bytes, tenet 12): a site's ".jpg" address often serves a PNG or a WebP.
func (p importPics) UploadCheck(list, ref string, b []byte) ([]byte, error) {
	claim := claimedType(ref)
	if _, copied := p.im.offered[outsideKeyOf(list, strings.TrimSpace(ref))]; copied {
		claim = ""
	}
	return asUploaded(list, claim, b)
}

// madeID is the id the import gave a dashboard, tab, folder or tile of the file, and the name of the dashboard it is
// on here; "" when the file used the old id twice (no place is named by it, rather than a wrong one).
type madeID struct{ id, dashboard string }

// noteMade records the ids the import gave d's things (old, the file's, in order: the dashboard's, its tabs', its
// items'), now that d holds its final ones.
func (im *importer) noteMade(old []string, d *Dashboard) {
	now := []string{d.ID}
	for _, t := range d.Tabs {
		now = append(now, t.ID)
	}
	d.Walk(func(_ *Tab, _ []*Item, it *Item) { now = append(now, it.ID) })
	for i, o := range old {
		if o == "" || i >= len(now) {
			continue
		}
		if _, twice := im.made[o]; twice {
			im.made[o] = madeID{}
			continue
		}
		im.made[o] = madeID{id: now[i], dashboard: d.Name}
	}
}

// idsOf is d's ids in noteMade's order.
func idsOf(d *Dashboard) []string {
	out := []string{d.ID}
	for _, t := range d.Tabs {
		if t != nil {
			out = append(out, t.ID)
		}
	}
	d.Walk(func(_ *Tab, _ []*Item, it *Item) { out = append(out, it.ID) })
	return out
}

// recordPictures records what the conversion's lines say it removed (each picture once, with every place it was used,
// by the ids the import made), with how many outside pictures it really added to the library, and raises the notice, as the upgrade's
// Finish does; nothing removed writes no record (RecordRemoval's rule).
func (im *importer) recordPictures(changes []Change) error {
	name := strings.TrimSpace(im.opts.FileName)
	if name == "" {
		name = importUnnamedFile // the record always names the file (the table's rule)
	}
	rem := Removal{At: im.now, Event: "import", FileName: name}
	at := map[string]int{}
	for _, ch := range changes {
		kind, list, addr, use, ok := removedUseOf(ch)
		if !ok {
			continue
		}
		if m, made := im.made[ch.ID]; ch.ID != "" && made {
			use.DashboardID, use.TabID, use.ItemID = idWhere(use.DashboardID, m.id), idWhere(use.TabID, m.id), idWhere(use.ItemID, m.id)
			if m.dashboard != "" {
				use.Dashboard = m.dashboard
			}
		} else {
			use.DashboardID, use.TabID, use.ItemID = "", "", "" // never an id the import didn't make
		}
		reason := removalMissing
		switch ch.Kind {
		case ChangeOutsideRemoved:
			reason = im.outside.why(list, addr).Reason
		case ChangePictureUnusable:
			reason = unusableRemoval(ch.Reason)
		}
		k := kind + "\x00" + shown(addr)
		i, seen := at[k]
		if !seen {
			i = len(rem.Pictures)
			at[k] = i
			rem.Pictures = append(rem.Pictures, RemovedPicture{Kind: kind, Address: shown(addr), Reason: reason})
		}
		if use.Place != "" {
			rem.Pictures[i].Uses = append(rem.Pictures[i].Uses, use)
		}
	}
	sort.SliceStable(rem.Pictures, func(i, j int) bool { return rem.Pictures[i].Kind < rem.Pictures[j].Kind })
	// Copied in: each picture from another website the door really added (never one already in the list), once,
	// among what the import brings in.
	copied := map[string]bool{}
	copiedIn(copied, changes)
	rem.CopiedIcons, rem.CopiedBackgrounds = copiedInCounts(copied)
	if len(rem.Pictures) == 0 && rem.CopiedIcons+rem.CopiedBackgrounds == 0 {
		return nil
	}
	id, err := RecordRemoval(im.ctx, im.q, rem)
	if err != nil {
		return err
	}
	rem.ID = id
	im.out.Removal = &rem
	if id != 0 {
		return raiseNotice(im.ctx, im.q, NewNotice{Kind: ImportPicturesRemovedKind, Subject: name, At: im.now})
	}
	return nil
}

// importUnnamedFile names, in the removed-pictures record, a file the import wasn't given a name for.
const importUnnamedFile = "a file with no name"

// idWhere is made when the use names a thing (had), else "".
func idWhere(had, made string) string {
	if had == "" {
		return ""
	}
	return made
}
