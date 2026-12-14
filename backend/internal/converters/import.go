package converters

import (
	"bytes"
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
//
// format is the kind of file it was (Format's names: "homer", "dashy", "heimdall", "heimdall-sqlite", "hops-v3",
// "hops"), for the result's words.
func Import(ctx context.Context, db *sql.DB, pics *store.Pictures, data []byte, opts store.ImportOptions) (im *store.Imported, notes []Note, format string, err error) {
	doc, notes, format, err := hopsFile(data)
	if err != nil {
		return nil, nil, "", err
	}
	if im, err = store.ImportFile(ctx, db, pics, doc, opts); err != nil {
		return nil, nil, "", err
	}
	return im, notes, format, nil
}

// Preview is what Import would do with data, from the file and the dashboards here, changing nothing
// (store.ImportFilePreview): each dashboard's match here, for the admin's choices; and the converter's notes.
// format: as Import's. noFetch: the import will contact no other website (store.ImportFilePreview).
func Preview(ctx context.Context, db *sql.DB, data []byte, noFetch bool) (p *store.ImportPreview, notes []Note, format string, err error) {
	doc, notes, format, err := hopsFile(data)
	if err != nil {
		return nil, nil, "", err
	}
	if p, err = store.ImportFilePreview(ctx, db, doc, noFetch); err != nil {
		return nil, nil, "", err
	}
	return p, notes, format, nil
}

// hopsFile is data as a file store.ImportFile reads: a HOPS file as it is, another app's as the HOPS 2 dashboards it
// holds, with the notes of what its converter couldn't carry.
func hopsFile(data []byte) ([]byte, []Note, string, error) {
	f, err := ReadImport(data)
	if err != nil {
		return nil, nil, "", err
	}
	format, err := f.Format()
	if err != nil {
		return nil, nil, "", err
	}
	var doc []byte
	var notes []Note
	switch format {
	case "hops":
		doc = data
	case "hops-v3":
		if doc, err = envelopeJSON(f, data); err != nil {
			return nil, nil, "", err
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
		return nil, nil, "", formatProblem(data)
	}
	if err != nil {
		return nil, nil, "", &UnreadableError{Format: format, Err: err}
	}
	return doc, notes, format, nil
}

// UnreadableError is a file of a kind Import knows (Format, as ImportFile.Format names it) that its reader couldn't
// read: damaged, or not that app's file. It wraps the reader's error, so a FormatError, ErrImportTooLarge or a
// database's reason (ErrHOPSDatabase…) is still found through it.
type UnreadableError struct {
	Format string
	Err    error
}

func (e *UnreadableError) Error() string {
	return "reading the " + e.Format + " file: " + e.Err.Error()
}
func (e *UnreadableError) Unwrap() error { return e.Err }

// envelopeJSON is a 3.x export as JSON: as it is, or (an export saved as YAML) its one YAML read written as JSON.
func envelopeJSON(f *ImportFile, data []byte) ([]byte, error) {
	if json.Valid(data) {
		return data, nil
	}
	var m map[string]any
	if err := f.decode(&m); err != nil {
		return nil, fmt.Errorf("reading the HOPS export: %w", err)
	}
	// Written as it reads, never HTML-escaped: escaping makes each '<', '>' and '&' six characters, so a file of them
	// would cost six times its size at every read that follows (review I8).
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(m); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
