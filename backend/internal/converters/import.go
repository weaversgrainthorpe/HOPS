package converters

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Import is how a file comes in (phase 3.9 b4): a Homer, Dashy or Heimdall file is first made into the HOPS 2
// dashboards it holds, by its converter here (with the notes of what it couldn't carry); a HOPS file, of this HOPS or
// an older one, goes as it is. Either way store.ImportFile, the one door, converts and saves it. A file HOPS doesn't
// know is refused with what HOPS reads (FormatError); one over the import's limits says so (ErrImportTooLarge).
func Import(ctx context.Context, db *sql.DB, pics *store.Pictures, data []byte) (*store.Imported, []Note, error) {
	f, err := ReadImport(data)
	if err != nil {
		return nil, nil, err
	}
	format, err := f.Format()
	if err != nil {
		return nil, nil, err
	}
	var doc []byte
	var notes []Note
	switch format {
	case "hops":
		doc = data
	case "hops-v3":
		if doc, err = envelopeJSON(f, data); err != nil {
			return nil, nil, err
		}
	case "homer":
		doc, notes, err = f.Homer()
	case "dashy":
		doc, notes, err = f.Dashy()
	case "heimdall":
		doc, notes, err = ConvertFromHeimdall(data)
	case "heimdall-sqlite":
		doc, notes, err = ConvertFromHeimdallSQLite(data)
	default:
		return nil, nil, formatProblem(data)
	}
	if err != nil {
		return nil, nil, err
	}
	im, err := store.ImportFile(ctx, db, pics, doc)
	if err != nil {
		return nil, nil, err
	}
	return im, notes, nil
}

// envelopeJSON is a 3.x export as JSON: as it is, or (an export saved as YAML) its one YAML read written as JSON.
func envelopeJSON(f *ImportFile, data []byte) ([]byte, error) {
	if json.Valid(data) {
		return data, nil
	}
	var m map[string]any
	if err := f.decode(&m); err != nil {
		return nil, fmt.Errorf("reading the HOPS export: %w", err)
	}
	return json.Marshal(m)
}
