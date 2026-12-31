package configdoc

// Test helpers over the converter's one entry point, MigrateV2WithLayout: the shapes the tests read.

func migrateV2Doc(v2 Obj) (Obj, error) {
	doc, _, _, _, err := MigrateV2WithLayout(v2)
	return doc, err
}

func migrateV2Renaming(v2 Obj) (Obj, []Rename, error) {
	doc, renames, _, _, err := MigrateV2WithLayout(v2)
	return doc, renames, err
}

func migrateV2Full(v2 Obj) (Obj, []Rename, []SizeChange, error) {
	doc, renames, sizes, _, err := MigrateV2WithLayout(v2)
	return doc, renames, sizes, err
}

// convertOneV2 converts one v2 dashboard as the converter does inside a document, and returns it with its size
// report.
func convertOneV2(d Obj) (Obj, []SizeChange, error) {
	doc, _, sizes, _, err := MigrateV2WithLayout(Obj{"dashboards": []any{d}})
	if err != nil {
		return nil, nil, err
	}
	return doc["dashboards"].([]any)[0].(Obj), sizes, nil
}

func convertDashboardV2(d Obj) (Obj, error) {
	nd, _, err := convertOneV2(d)
	return nd, err
}

func verifyMigration(v2, v3 Obj, renames []Rename) error {
	return VerifyMigrationFull(v2, v3, renames, nil)
}

// findTile is the tile with the given id and its dashboard.
func findTile(doc Obj, id string) (dash Obj, tile Obj, ok bool) {
	Walk(doc, func(d, _ Obj, _ []Obj, n Obj) bool {
		if n["kind"] == "tile" && n["id"] == id {
			dash, tile, ok = d, n, true
			return false
		}
		return true
	})
	return
}

// Verify proves v3 is a faithful conversion of v2 with no ids renamed: VerifyMigrationFull with an
// empty rename list, so a v3 document that kept a duplicate id still fails.
func Verify(v2, v3 Obj) error { return VerifyMigrationFull(v2, v3, nil, nil) }

// verifyOne is VerifyIDs of a document that holds d alone.
func verifyOne(d Obj) error {
	return VerifyIDs(Obj{"schemaVersion": SchemaVersion, "dashboards": []any{d}})
}
