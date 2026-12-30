package store

import "slices"

// The listing's facts (phase 2.4; controller's ruling NC1, 2026-11-29): one typed row per line in
// upgrade_changes, worded when shown. Its CHECKs come from these Go lists, the one source for each.

// ChangeKinds is every kind of listing line, in one list (batch-2 review W13): the document's (2.1), the old
// tables' (2.2), the data folder's (2.3) and the upgrade's own (2.4). upgrade_changes.kind's CHECK is made from it,
// and every kind but "folder-colour", which nothing writes any more, has words (the words test).
//
// This list and ChangeReasons are fixed since 3.2.0-rc2: a computer that ran it keeps the table's text it made then, and
// Restore refuses a backup whose text isn't the one HOPS makes (backup_shape.go), so no name is added, removed, moved or
// respelled, not even one nothing writes any more: "folder-colour" here and reasonsNoLongerWritten
// (TestTheTablesAreThoseOfRC2; owner, 2026-12-30).
var ChangeKinds = []string{
	// 2.1, the document
	ChangeHidden, ChangeLeftovers, ChangeClamped, ChangeRounded, ChangeColourWritten,
	ChangeColourDropped, "folder-colour", ChangeFolderColourDropped, ChangePictureMerged, ChangePictureMissing,
	ChangePictureUnusable, ChangePictureFromData, ChangeOutsideCopied, ChangeOutsideRemoved, ChangeOutsideBuiltIn,
	ChangeBuiltInMissing, ChangeUnknownValue, ChangeNoAddress, ChangeOldName, ChangeUnknownField, ChangeAddressGiven,
	ChangeNoDashboards, ChangeSizeSet, ChangeV2Setting, ChangeFolderGrown, ChangeInnerClosed,
	ChangeTextColourShown, ChangeScriptNoComputer, ChangeAddressHasKey, ChangeNameTooLong,
	// 2.2, the old tables
	ChangeSettingDefault, ChangeSettingsAtDefault, ChangeSettingClamped,
	ChangeSettingDropped, ChangeBackupNumber, ChangeBuiltInKept, ChangeCategoryRenamed, ChangeEntryMerged, ChangeEntryDropped,
	ChangeEntryFixed, ChangeScansCleared, ChangeNotCarried, ChangeNoticeDropped, ChangeOldTableMissing,
	ChangeOldTableEmpty, ChangeNoAdmin, ChangeStatusFresh,
	// 2.3, the data folder
	ChangeListPictureMissing, ChangeListPictureMerged, ChangeListPictureUnusable,
	ChangeListOutsideCopied, ChangeListOutsideRemoved, ChangeListOutsideBuiltIn, ChangePictureUseLost, ChangeListPictureFromData,
	ChangeFileNotKept, ChangeOldVersionUnusable, ChangeOldVersionMissing, ChangeOldVersionsDropped,
	ChangeBackupPicturesUnknown, ChangeBackupPictureGone, ChangeBackupNotRecorded, ChangeBackupTime,
	ChangeFileNotCarried, ChangeNoticeFieldNotCarried, ChangeAtticListDamaged, ChangeNoticesDamaged,
	ChangeBackupPictureUnsure, ChangeCategoryMerged, ChangeOldNoticeEnded, ChangeBackgroundsListDamaged,
	ChangeBackupUnreadable, ChangeBackupUnchecked,
	// 2.4, the upgrade
	ChangeOldFileNotRemoved, ChangeCopyUnchecked, ChangeCopyNotRemoved, ChangeSpaceNotGivenBack,
	ChangeBackupsCleaned, ChangeBackupNotCleaned,
}

// changeReasonKeys is every reason a listing line can carry: each file's reason keys (the reason… constants)
// and the removed-pictures reasons a picture at another website can't be copied for. TestEveryReasonIsListed
// fails for a reason constant missing here.
var changeReasonKeys = []string{
	reasonNoIconToShow, reasonPictureIconShown, reasonLeftOff, reasonTitleOff, reasonNoteOpensNothing,
	reasonTileSquare, reasonShapeNoTab, reasonFolderIconHidden,
	reasonUseBehind, reasonColourNoPictures, reasonPictureOne, reasonSlideshowOwn, reasonUnknownKind, reasonColourNoFit, reasonColourFilled, reasonSeeThrough,
	reasonNotSlideshow, reasonNoPictureChosen, reasonGenericIcon, reasonBehind, reasonSlideGone,
	reasonSlideshowEmpty, reasonReadStopped, reasonReadOpen, reasonReadLink, reasonReadCheckOff, reasonReadCrossfade,
	reasonReadBehind, reasonReadGlobal, reasonNotAPicture, reasonUnreadable, reasonTooBig,
	reasonNoAddress, reasonAddressTaken, reasonAddressTakenAgain, reasonAddressUnusable, reasonAddressOnePart,
	reasonUnknownSetting, reasonSameNetwork, reasonSecondAdmin, reasonNoName,
	reasonNameShortened, reasonIconUnknown, reasonBuiltInGone, reasonBuiltInNowYours, reasonIconColourGone, reasonTooMany,
	reasonConfidence, reasonCategoryUnknown, reasonBadPort, reasonFaviconGone, reasonBaseUnknown, reasonEmptySignature,
	reasonDateUnreadable, reasonNotAFile, reasonNothingUsed, reasonNoRecord,
	reasonRecordUnreadable, reasonTimeFromFile, reasonCategoryToUploads, reasonEmptyFile, reasonNotAddress,
	reasonZoneUnknown, reasonThisStart, reasonEarlierStop, reasonDiskFull, reasonVacuumFailed, reasonCopyMissing, reasonCopyDamaged,
	reasonOldUnreadable, reasonChangedSince, reasonAppearedSince, reasonUnsure, reasonNameBuiltIn, reasonNameTwice,
	reasonNameTwiceCase,
}

// reasonsNoLongerWritten are the reasons 3.2.0-rc2 had that nothing writes any more, kept for the table's text alone
// (ChangeKinds).
var reasonsNoLongerWritten = []string{"bubble-only", "check-off", "droop-centre", "has-own-colour", "inner-folder-only",
	"items-own-size", "no-icon-on", "no-longer-used", "note-shows-icon", "opacity-carried", "pinned-only", "script-runs",
	"sticky-only", "taped-only", "went-with-colour"}

// ChangeReasons is changeReasonKeys, reasonsNoLongerWritten and RemovalReasons, sorted and once each
// (upgrade_changes.reason).
func ChangeReasons() []string {
	return uniqueSorted(slices.Concat(changeReasonKeys, reasonsNoLongerWritten, RemovalReasons))
}

// PlaceKinds are where a listing line can be: the whole data (empty), a dashboard, a tab, or an item kind.
func PlaceKinds() []string {
	return uniqueSorted(append([]string{PlaceDashboard, PlaceTab}, ItemKinds...))
}

// ShowsNowChoices are what can show in place of a removed picture (upgrade_changes.shows_now).
// reasonNothingUsed: an icon or background of yours removed with its picture that nothing used, so nothing shows
// differently (review r30, R30-5).
var ShowsNowChoices = []string{reasonGenericIcon, reasonBehind, reasonSlideGone, reasonSlideshowEmpty, reasonNothingUsed}

// PlaceParts are the parts of a thing a line can be about (empty: the thing itself).
var PlaceParts = []string{PartBackground, PartColourBackground}

// ValueKinds are how a line's old and new values are kept (upgrade_changes.old_kind, new_kind), each in one
// canonical, language-free form held by a CHECK: text, a number, yes/no, a most-per-page pair, a width and height
// pair, a picture kept inside the data (its size), or a group of values for HOPS's log only.
var ValueKinds = []string{valueKindText, valueKindNumber, valueKindYesNo, valueKindPerPage, valueKindSize,
	valueKindPictureData, valueKindGroup}

const (
	valueKindText        = "text"
	valueKindNumber      = "number"
	valueKindYesNo       = "yes-no"
	valueKindPerPage     = "per-page"
	valueKindSize        = "size"
	valueKindPictureData = "picture-data"
	valueKindGroup       = "group"
)
