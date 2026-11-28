package store

// checkLayout checks the layout rules the database can't hold (design §2.3). Phase 1.3c fills it.
func checkLayout(d *Dashboard, c *checker) {}

// sizeSpan is a size's square, in grid cells; empty is Medium. A copy of configdoc's sizeSpans (phase
// 1.3c; configdoc goes in phase 3.12).
func sizeSpan(size string) (int, bool) {
	if size == "" {
		size = "medium"
	}
	s, ok := map[string]int{"small": 2, "smallplus": 3, "medium": 4, "mediumplus": 6, "large": 8}[size]
	return s, ok
}
