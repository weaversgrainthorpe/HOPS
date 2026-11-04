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
)

// legacySpans is 3.1's side, in cells, of each size.
var legacySpans = map[string]int{"small": 1, "medium": 2, "large": 4}

func legacySizeOf(size any) string {
	if s, _ := size.(string); s == "small" || s == "large" {
		return s
	}
	return "medium"
}

func legacyCeilCells(px int) int {
	return (px + legacyReferenceCellPx - 1) / legacyReferenceCellPx
}

// legacyFolderMinCells is 3.1's FolderMinCells: Small 2×3, Medium 3×4, Large 5×6.
func legacyFolderMinCells(contentSize any) (w, h int) {
	span := legacySpans[legacySizeOf(contentSize)]
	return span + legacyCeilCells(FolderPadPx), span + legacyCeilCells(folderChromeYPx+PageBarPx)
}

// legacyFolderMinCellsOf is legacyFolderMinCells at the folder's largest
// contents size (3.1's FolderMinCellsOf).
func legacyFolderMinCellsOf(folder Obj) (w, h int) {
	best := legacySizeOf(folder["contentSize"])
	var walk func(f Obj)
	walk = func(f Obj) {
		content, _ := f["content"].(Obj)
		kids, _ := content["children"].([]any)
		for _, k := range kids {
			sub, _ := k.(Obj)
			if sub == nil || sub["kind"] != "folder" {
				continue
			}
			if s := legacySizeOf(sub["contentSize"]); legacySpans[s] > legacySpans[best] {
				best = s
			}
			walk(sub)
		}
	}
	walk(folder)
	return legacyFolderMinCells(best)
}

// legacyFolderBoxFor is 3.1's FolderBoxFor: the open box, in 24-column cells,
// of folder holding its n items all on page 1.
func legacyFolderBoxFor(folder Obj, n, w int) (int, int) {
	span := legacySpans[legacySizeOf(folder["contentSize"])]
	mw, mh := legacyFolderMinCellsOf(folder)
	w = min(legacyColumns, max(w, mw))
	fit := max(1, (w*legacyReferenceCellPx-FolderPadPx)/(span*legacyReferenceCellPx))
	rows := max(1, (n+fit-1)/fit)
	h := rows*span + legacyCeilCells(folderChromeYPx)
	return w, max(h, mh)
}

// legacySizeKnown reports whether a v2 entry's size is one 3.1 accepted:
// small, medium or large, or missing/empty (Medium). The converter normalises
// anything else, including the 3.2 names, exactly as 3.1 did.
func legacySizeKnown(size any) bool {
	if size == nil || size == "" {
		return true
	}
	s, _ := size.(string)
	_, ok := legacySpans[s]
	return ok
}
