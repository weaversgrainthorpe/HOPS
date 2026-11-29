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
	reasonZoneUnknown, reasonLeftHere, reasonDiskFull, reasonVacuumFailed,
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

// ValueKinds are how a line's old and new values are kept (upgrade_changes.old_kind, new_kind): text, a number,
// yes/no, a most-per-page or size pair as its words, or a group of values as its Details text (a value the
// words never show).
var ValueKinds = []string{valueKindText, valueKindNumber, valueKindYesNo, valueKindSize, valueKindGroup}

const (
	valueKindText   = "text"
	valueKindNumber = "number"
	valueKindYesNo  = "yes-no"
	valueKindSize   = "size"
	valueKindGroup  = "group"
)
