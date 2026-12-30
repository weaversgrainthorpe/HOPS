package store

import (
	"context"
	"slices"
	"sort"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// How much each line of the upgrade's list matters to the reader (Ruling R29; owner, 2026-12-05, "Header + order":
// lines to look at first, then the information-only ones, each ending "Nothing to do."). Two classes, one per kind
// (and, where a kind's line differs by its reason, per reason): "look at" (the line asks something of the reader, a
// "To …" step, or is one the owner named: a folder made bigger, a built-in icon HOPS doesn't have, Discovery's scans
// cleared) and "nothing to do". A test checks every kind's words agree with its class.

// infoKinds are the kinds whose every line needs nothing from the reader.
var infoKinds = map[string]bool{
	ChangeHidden: true, ChangeLeftovers: true, ChangeRounded: true, ChangeColourWritten: true,
	ChangePictureMerged: true, ChangePictureFromData: true, ChangeOutsideCopied: true, ChangeOutsideBuiltIn: true,
	ChangeOldName: true, ChangeUnknownField: true, ChangeInnerClosed: true, ChangeScriptSignedInOnly: true,
	ChangeSettingsAtDefault: true, ChangeBuiltInKept: true, ChangeEntryMerged: true,
	ChangeNotCarried: true, ChangeNoticeDropped: true, ChangeStatusFresh: true, ChangeListPictureMerged: true,
	ChangeListOutsideCopied: true, ChangeListOutsideBuiltIn: true, ChangeListPictureFromData: true, ChangeFileNotKept: true,
	ChangeOldVersionUnusable: true, ChangeOldVersionMissing: true, ChangeOldVersionsDropped: true,
	ChangeBackupPicturesUnknown: true, ChangeBackupPictureGone: true, ChangeBackupUnchecked: true, ChangeBackupTime: true,
	ChangeFileNotCarried: true, ChangeNoticeFieldNotCarried: true, ChangeAtticListDamaged: true, ChangeNoticesDamaged: true,
	ChangeBackupPictureUnsure: true, ChangeCategoryMerged: true, ChangeOldNoticeEnded: true, ChangeCopyNotRemoved: true,
	ChangeSpaceNotGivenBack: true, ChangeBackupsCleaned: true,
}

// LookAt is true for a line the reader may want to look at: it changed something they see or use, or asks them to
// do something (its words have a "To …" step); false for a line that needs nothing from them.
func (c Change) LookAt() bool {
	if c.ShowsNow == reasonNothingUsed {
		return false // an icon or background of yours nothing used: nothing you see changed (review r30, R30-5)
	}
	switch c.Kind {
	case ChangeFolderGrown, ChangeBuiltInMissing, ChangeScansCleared:
		return true // the owner named these (2026-12-05)
	case ChangeUnknownValue:
		if c.Field == "images" && c.Place.Kind != "" && c.ShowsNow != reasonSlideshowEmpty {
			return false // a slideshow picture left blank, which it skipped: it looks as before (review 3.6c list r3, P3)
		}
		return c.Reason == "" || changeReasonWords[c.Reason] == "" // removed: "To check it"; still read as it was: nothing to do
	case ChangeFolderColourDropped:
		return true
	case ChangeAddressGiven:
		return c.Reason == reasonAddressTakenAgain || c.Reason == reasonAddressUnusable ||
			c.Reason == reasonAddressOnePart || c.Reason == reasonNoName
	case ChangeBackupNumber:
		return c.Count > 0 // keeping by age has gone: "To keep a backup"; the same number asks nothing
	case ChangeV2Setting:
		return c.Field != configdoc.V2SearchHotkey // the others changed what the reader sees, and say how (review L5)
	case ChangeSettingDropped:
		switch c.Reason {
		case reasonUnknownSetting, reasonSameNetwork:
			return false
		}
		return true
	case ChangeEntryDropped:
		if c.Reason == reasonBuiltInGone || (c.Field == "icons" && c.Reason == reasonIconUnknown) {
			return false // what used it has its own line (reviews L3, L17)
		}
		return !(c.Reason == reasonUnreadable && !detectorOrCategory(c.Field))
	case ChangeEntryFixed:
		switch c.Reason {
		case reasonDateUnreadable, reasonEmptySignature, reasonBuiltInNowYours, reasonIconColourGone:
			return false
		case reasonBuiltInGone:
			return c.Field != "user_detectors"
		case reasonNameShortened, reasonIconUnknown, reasonConfidence, reasonCategoryUnknown,
			reasonBadPort, reasonFaviconGone, reasonBaseUnknown, reasonCategoryToUploads:
			return true
		}
		return false
	case ChangeCopyUnchecked:
		// A picture file only an older backup used: HOPS and its restores never use it, so its line says "Nothing to do"
		// and is one of those (review 3.6e-h: the level agrees with the words, R29 5).
		return oldPictureKindOf(textOf(c.Old)) != "picture" || c.Reason == reasonUnsure
	case ChangeOldTableMissing:
		return c.Field != "settings_once" && c.Field != "dismissed_notices"
	case ChangeOldTableEmpty:
		return emptyTableNext[c.Field] != ""
	}
	return !infoKinds[c.Kind]
}

// detectorOrCategory: an entry of these lists can be made again, so its line says how.
func detectorOrCategory(table string) bool { return table == "user_detectors" }

// orderLines puts the lines to look at first and says how many; within each group, one order for every report, the
// upgrade's and a restore's alike (controller, 2026-12-08, fix round 30; tenet 12): the lines about the pictures
// themselves (Icons: …, Backgrounds: …) first, then the lines about no place, then the places in the order the screens
// show them (where: by dashboard, then tab, then each folder holding it, then itself), then the places no longer
// there; otherwise in the order they were found.
func orderLines(cs []Change, where placeOrder) (ordered []Change, lookAt int) {
	for _, c := range cs {
		if c.LookAt() {
			ordered = append(ordered, c)
		}
	}
	lookAt = len(ordered)
	for _, c := range cs {
		if !c.LookAt() {
			ordered = append(ordered, c)
		}
	}
	sortLines(ordered[:lookAt], where)
	sortLines(ordered[lookAt:], where)
	return ordered, lookAt
}

// sortLines orders one group of lines (orderLines), keeping the found order among equals.
func sortLines(cs []Change, where placeOrder) {
	rank := func(c Change) int {
		switch {
		case c.Place.Kind == "" && (c.Field == "icons" || c.Field == "backgrounds"):
			return 0 // the picture itself, on Settings › Icons or Backgrounds
		case c.Place.Kind == "":
			return 1
		case where.of(c) != nil:
			return 2
		}
		return 3 // a place no longer there, or never on a screen
	}
	sort.SliceStable(cs, func(i, j int) bool {
		ri, rj := rank(cs[i]), rank(cs[j])
		if ri != rj || ri != 2 {
			return ri < rj
		}
		return slices.Compare(where.of(cs[i]), where.of(cs[j])) < 0
	})
}

// placeOrder is where each dashboard, tab, tile and folder is on the screens, by its kind and id: its dashboard's
// position, its tab's, each folder's holding it (outermost first), then its own. A thing's own place comes before
// what it holds (a shorter path first).
type placeOrder map[string][]int

func (w placeOrder) of(c Change) []int {
	switch c.Place.Kind {
	case PlaceDashboard:
		return w["d\x00"+c.ID]
	case PlaceTab:
		return w["t\x00"+c.ID]
	}
	return w["i\x00"+c.ID]
}

// readPlaceOrder reads the positions of every dashboard, tab, tile and folder as they are now (placeOrder).
func readPlaceOrder(ctx context.Context, q querier) (placeOrder, error) {
	w := placeOrder{}
	type item struct {
		tab, parent string
		pos         int
	}
	tabs := map[string][2]any{}
	items := map[string]item{}
	if err := eachRow(ctx, q, `SELECT id, position FROM dashboards`, func(s scanner) error {
		var id string
		var pos int
		if err := s.Scan(&id, &pos); err != nil {
			return err
		}
		w["d\x00"+id] = []int{pos}
		return nil
	}); err != nil {
		return nil, failure(noticeReadFailed, "reading where the dashboards are", err)
	}
	if err := eachRow(ctx, q, `SELECT id, dashboard_id, position FROM tabs`, func(s scanner) error {
		var id, dash string
		var pos int
		if err := s.Scan(&id, &dash, &pos); err != nil {
			return err
		}
		tabs[id] = [2]any{dash, pos}
		return nil
	}); err != nil {
		return nil, failure(noticeReadFailed, "reading where the tabs are", err)
	}
	for id, t := range tabs {
		if d := w["d\x00"+t[0].(string)]; d != nil {
			w["t\x00"+id] = []int{d[0], t[1].(int)}
		}
	}
	if err := eachRow(ctx, q, `SELECT id, coalesce(tab_id, ''), coalesce(parent_folder_id, ''), position FROM items`,
		func(s scanner) error {
			var id string
			var it item
			if err := s.Scan(&id, &it.tab, &it.parent, &it.pos); err != nil {
				return err
			}
			items[id] = it
			return nil
		}); err != nil {
		return nil, failure(noticeReadFailed, "reading where the tiles and folders are", err)
	}
	var path func(id string, depth int) []int
	path = func(id string, depth int) []int {
		if p, ok := w["i\x00"+id]; ok {
			return p
		}
		it, ok := items[id]
		if !ok || depth > len(items) {
			return nil
		}
		var up []int
		if it.parent != "" {
			up = path(it.parent, depth+1)
		} else {
			up = w["t\x00"+it.tab]
		}
		if up == nil {
			return nil
		}
		p := append(append([]int(nil), up...), it.pos)
		w["i\x00"+id] = p
		return p
	}
	for id := range items {
		path(id, 0)
	}
	return w, nil
}
