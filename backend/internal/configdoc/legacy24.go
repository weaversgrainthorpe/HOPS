package configdoc

// 3.1's 24-column layout maths, kept for the v2 converter alone (convert.go).
// The converter keeps sizing boxes exactly as 3.1 did (24 columns, reference
// cell 77 px, spans 1/2/4) and its output then goes through UpgradeLayout, so
// a 2.x export, Homer, Dashy or Heimdall import draws exactly as it did after
// 3.1's own conversion. Nothing else may use these.
const (
	legacyColumns         = 24
	legacyReferenceCellPx = 77
	// legacyLayoutVersion is the layout form 3.1 wrote and the converter
	// still produces before UpgradeLayout.
	legacyLayoutVersion = 2
	// legacyMediumSpan is the side, in cells, of 3.1's Medium tile, and legacyFolderMinHeight the height of its smallest
	// open folder of them.
	legacyMediumSpan      = 2
	legacyFolderMinHeight = 4
)

// legacyFolderHeight is the height, in 24-column cells, of 3.1's open box w cells wide with Medium contents, which holds its n
// tiles all on page 1: never below 3.1's smallest for them. A HOPS 2 group has no other contents size and no group inside
// it, and its box is always wider than 3.1's narrowest (groupWidth).
func legacyFolderHeight(n, w int) int {
	fit := (w*legacyReferenceCellPx - FolderPadPx) / (legacyMediumSpan * legacyReferenceCellPx)
	rows := max(1, (n+fit-1)/fit)
	return max(legacyFolderMinHeight, rows*legacyMediumSpan+(folderChromeYPx+legacyReferenceCellPx-1)/legacyReferenceCellPx)
}

// legacySizeKnown reports whether a v2 entry's size is one 3.1 accepted:
// small, medium or large, or missing/empty (Medium). The converter normalises
// anything else, including the 3.2 names, exactly as 3.1 did.
func legacySizeKnown(size any) bool {
	if size == nil || size == "" {
		return true
	}
	return size == "small" || size == "medium" || size == "large"
}
