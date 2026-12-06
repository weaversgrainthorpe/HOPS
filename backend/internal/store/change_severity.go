package store

import "github.com/weaversgrainthorpe/HOPS/internal/configdoc"

// How much each line of the upgrade's list matters to the reader (Ruling R29; owner, 2026-12-05, "Header + order":
// lines to look at first, then the information-only ones, each ending "Nothing to do."). Two classes, one per kind
// (and, where a kind's line differs by its reason, per reason): "look at" (the line asks something of the reader, a
// "To …" step, or is one the owner named: a folder made bigger, a built-in icon HOPS doesn't have, Discovery's scans
// cleared) and "nothing to do". A test checks every kind's words agree with its class.

// infoKinds are the kinds whose every line needs nothing from the reader.
var infoKinds = map[string]bool{
	ChangeHidden: true, ChangeLeftovers: true, ChangeRounded: true, ChangeColourWritten: true, ChangeFolderColour: true,
	ChangePictureMerged: true, ChangePictureFromData: true, ChangeOutsideCopied: true, ChangeOutsideBuiltIn: true,
	ChangeOldName: true, ChangeUnknownField: true, ChangeRenamed: true, ChangeInnerClosed: true,
	ChangeTextColourCleared: true, ChangeSettingsAtDefault: true, ChangeBuiltInKept: true, ChangeEntryMerged: true,
	ChangeNotCarried: true, ChangeNoticeDropped: true, ChangeStatusFresh: true, ChangeListPictureMerged: true,
	ChangeListOutsideCopied: true, ChangeListOutsideBuiltIn: true, ChangeListPictureFromData: true, ChangeFileNotKept: true,
	ChangeOldVersionUnusable: true, ChangeOldVersionMissing: true, ChangeOldVersionsDropped: true,
	ChangeBackupPicturesUnknown: true, ChangeBackupPictureGone: true, ChangeBackupUnchecked: true, ChangeBackupTime: true,
	ChangeFileNotCarried: true, ChangeNoticeFieldNotCarried: true, ChangeAtticListDamaged: true, ChangeNoticesDamaged: true,
	ChangeBackupPictureUnsure: true, ChangeCategoryMerged: true, ChangeOldNoticeEnded: true, ChangeCopyNotRemoved: true,
	ChangeSpaceNotGivenBack: true,
}

// LookAt is true for a line the reader may want to look at: it changed something they see or use, or asks them to
// do something (its words have a "To …" step); false for a line that needs nothing from them.
func (c Change) LookAt() bool {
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
		return c.Reason == reasonAddressTakenAgain
	case ChangeBackupNumber:
		// Brought up to the least (Old < New) asks nothing (review L11).
		return c.Reason == reasonUnreadable || c.Count > 0 || numberOf(c.Old) > numberOf(c.New)
	case ChangeV2Setting:
		return c.Field != configdoc.V2SearchHotkey // the others changed what the reader sees, and say how (review L5)
	case ChangeSettingDropped:
		switch c.Reason {
		case reasonTestBuildAddress, reasonSyslogOff, reasonUnknownSetting, reasonSameNetwork:
			return false
		}
		return true
	case ChangeEntryDropped:
		if c.Reason == reasonBuiltInGone || (c.Field == "icons" && c.Reason == reasonIconUnknown) {
			return false // what used it has its own line (reviews L3, L17)
		}
		return c.Field != "server_secrets" && !(c.Reason == reasonUnreadable && !detectorOrCategory(c.Field))
	case ChangeEntryFixed:
		switch c.Reason {
		case reasonDateUnreadable, reasonEmptySignature, reasonBuiltInNowYours, reasonPictureColour:
			return false
		case reasonBuiltInGone:
			return c.Field != "user_detectors"
		case reasonNameShortened, reasonIconUnknown, reasonColourUnreadable, reasonConfidence, reasonCategoryUnknown,
			reasonBadPort, reasonFaviconGone, reasonBaseUnknown, reasonCategoryToUploads:
			return true
		}
		return false
	case ChangeOldTableMissing:
		return c.Field != "server_secrets" && c.Field != "settings_once" && c.Field != "dismissed_notices"
	case ChangeOldTableEmpty:
		return emptyTableNext[c.Field] != ""
	}
	return !infoKinds[c.Kind]
}

// detectorOrCategory: an entry of these lists can be made again, so its line says how.
func detectorOrCategory(table string) bool { return table == "user_detectors" }

// orderLines puts the lines to look at first, each group in the order the upgrade found them, and says how many.
func orderLines(cs []Change) (ordered []Change, lookAt int) {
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
	return ordered, lookAt
}
