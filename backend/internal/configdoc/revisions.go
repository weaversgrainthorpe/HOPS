package configdoc

// Revisions across a restore or a factory reset.
//
// A dashboard's revision is what an editor's save is checked against
// (exact equality). A restore or a factory reset puts back dashboards whose
// revisions are older numbers, so an editor still open somewhere whose base
// revision happens to equal a put-back one could save over it unnoticed (the
// "restore ABA" case). So the revisions a restore or reset puts back are
// raised past the highest revision any dashboard had before it: every
// revision an editor can hold is then lower than the stored one, and its save
// is refused as "changed somewhere else".

// HighestRevision is the highest dashboard revision in doc (0 when none).
func HighestRevision(doc Obj) int {
	high := 0
	ds, _ := doc["dashboards"].([]any)
	for _, d := range ds {
		if m, ok := d.(Obj); ok {
			if n, ok := revisionOf(m); ok && n > high {
				high = n
			}
		}
	}
	return high
}

// RaiseRevisions sets every dashboard's revision in doc to at least floor+1,
// in place, and returns how many it changed. A revision already above floor
// is kept (no editor can hold it).
func RaiseRevisions(doc Obj, floor int) int {
	changed := 0
	ds, _ := doc["dashboards"].([]any)
	for _, d := range ds {
		m, ok := d.(Obj)
		if !ok {
			continue
		}
		if n, ok := revisionOf(m); ok && n > floor {
			continue
		}
		m["revision"] = floor + 1
		changed++
	}
	return changed
}

// revisionOf reads a dashboard's revision as decoded JSON (float64) or as
// set in Go (int).
func revisionOf(d Obj) (int, bool) {
	switch v := d["revision"].(type) {
	case float64:
		if v == float64(int(v)) {
			return int(v), true
		}
	case int:
		return v, true
	}
	return 0, false
}
