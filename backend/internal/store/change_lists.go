package store

// The listing's facts (phase 2.4; controller's ruling NC1, 2026-11-29): one typed row per line in
// upgrade_changes, worded when shown. Its CHECKs come from these Go lists, the one source for each.

// changeReasonKeys is every reason a listing line can carry: each file's reason keys (the reason… constants)
// and the removed-pictures reasons a picture at another website can't be copied for. TestEveryReasonIsListed
// fails for a reason constant missing here.
var changeReasonKeys = []string{
	reasonNoIconOn, reasonPictureIconShown, reasonLeftOff, reasonTitleOff, reasonNoteOpensNothing, reasonScriptRuns,
	reasonNoteShowsIcon, reasonTileSquare, reasonInnerMaxTiles, reasonShapeNoTab, reasonFolderIconHidden, reasonItemsOwnSize,
	reasonUseBehind, reasonColourNoPictures, reasonPictureOne, reasonSlideshowOwn, reasonUnknownKind, reasonColourNoFit,
	reasonNotSlideshow, reasonNoPictureChosen, reasonCheckOff, reasonPinnedOnly, reasonDroopCentre, reasonTapedOnly,
	reasonBubbleOnly, reasonStickyOnly, reasonWentWithColour, reasonGenericIcon, reasonBehind, reasonSlideGone,
	reasonSlideshowEmpty, reasonReadStopped, reasonReadOpen, reasonReadLink, reasonReadCheckOff, reasonReadCrossfade,
	reasonReadBehind, reasonReadGlobal, reasonNotAPicture, reasonUnreadable, reasonTooBig, reasonOpacityCarried,
	reasonOwnOpacityKept, reasonHasOwnColour, reasonNoAddress, reasonAddressTaken, reasonAddressTakenAgain, reasonSyslogOff,
	reasonUnknownSetting, reasonOutOfRange, reasonNoLongerUsed, reasonSameNetwork, reasonSecondAdmin, reasonNoName,
	reasonNameShortened, reasonIconUnknown, reasonBuiltInGone, reasonBuiltInNowYours, reasonColourUnreadable, reasonTooMany,
	reasonConfidence, reasonCategoryUnknown, reasonBadPort, reasonFaviconGone, reasonBaseUnknown, reasonEmptySignature,
	reasonSyslogUnusable, reasonTestBuildAddress, reasonDateUnreadable, reasonNotAFile, reasonNothingUsed, reasonNoRecord,
	reasonRecordUnreadable, reasonTimeFromFile, reasonPictureColour, reasonCategoryToUploads, reasonEmptyFile, reasonNotAddress,
	reasonZoneUnknown, reasonLeftHere, reasonDiskFull, reasonVacuumFailed, reasonCopyMissing, reasonCopyDamaged,
	reasonOldUnreadable, reasonChangedSince, reasonUnsure,
}

// ChangeReasons is changeReasonKeys and RemovalReasons, sorted and once each (upgrade_changes.reason).
func ChangeReasons() []string {
	return uniqueSorted(append(append([]string(nil), changeReasonKeys...), RemovalReasons...))
}

// PlaceKinds are where a listing line can be: the whole data (empty), a dashboard, a tab, or an item kind.
func PlaceKinds() []string {
	return uniqueSorted(append([]string{PlaceDashboard, PlaceTab}, ItemKinds...))
}

// PlaceParts are the parts of a thing a line can be about (empty: the thing itself).
var PlaceParts = []string{PartBackground, PartColourBackground}

// ValueKinds are how a line's old and new values are kept (upgrade_changes.old_kind, new_kind), each in one
// canonical, language-free form held by a CHECK: text, a number, yes/no, a most-per-page pair, a width and height
// pair, a picture kept inside the data (its size), or a group of values shown only in Details.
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
