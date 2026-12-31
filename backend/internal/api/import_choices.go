package api

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/converters"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// importExpects is what Import reads, said after what the file given to it is.
const importExpects = " Import reads a dashboard export (one dashboard or Export all) or a Homer, Dashy or Heimdall file."

// isHOPSBackup is what Import says of a HOPS backup, whichever form it is in (the .zip Download makes, or its database).
const isHOPSBackup = "this file is a HOPS backup (the whole app), not a dashboard export. Restore it in Settings › Backups." + importExpects

// notADashboardFile names a file that is plainly something else (a backup),
// so the refusal says what it is and what was expected. "" when it is not
// recognised here (format detection then decides).
// A SQLite file is not refused here: it may be Heimdall's database, and its reader says whether it
// is a HOPS backup (heimdallDatabaseProblem).
func notADashboardFile(data []byte) string {
	const expected = importExpects
	switch {
	case bytes.HasPrefix(data, []byte{0x1f, 0x8b}):
		return "this file is a compressed archive, such as a HOPS backup download, not a dashboard export. Restore a backup in Settings › Backups." + expected
	case store.IsBackupArchive(data):
		return isHOPSBackup
	case bytes.HasPrefix(data, []byte("PK\x03\x04")):
		return "this file is a zip archive, not a dashboard export." + expected
	}
	return ""
}

// importSummary is what an import did, for the result the admin sees.
type importSummary struct {
	Added    []string        `json:"added"`
	Replaced []string        `json:"replaced"`
	Renamed  []importRenamed `json:"renamed"`
	Skipped  []string        `json:"skipped"`
	// addedAt and renamedAt are each added (or kept-both) dashboard's address note, for the sentence only.
	addedAt, renamedAt []string
}

// add records a dashboard added as name, with its address note.
func (s *importSummary) add(name, at string) {
	s.Added, s.addedAt = append(s.Added, name), append(s.addedAt, at)
}

// keep records a dashboard kept beside one of the same name: from its name in the file, to its name now.
func (s *importSummary) keep(from, to, at string) {
	s.Renamed, s.renamedAt = append(s.Renamed, importRenamed{From: from, To: to}), append(s.renamedAt, at)
}

type importRenamed struct {
	From string `json:"from"`
	To   string `json:"to"`
}

func newImportSummary() importSummary {
	return importSummary{Added: []string{}, Replaced: []string{}, Renamed: []importRenamed{}, Skipped: []string{}}
}

// line is the summary in one sentence, each part counted as the lead without choices is ("added 2 dashboards, "Home",
// "Work""; review 3.6c list r11, R11-12).
func (s importSummary) line() string {
	var parts []string
	dashboards := func(n int) string { return counted.Words(n, "dashboard", "dashboards") }
	if len(s.Added) > 0 {
		parts = append(parts, fmt.Sprintf("added %s, %s", dashboards(len(s.Added)), strings.Join(quotedAt(s.Added, s.addedAt), ", ")))
	}
	if len(s.Replaced) > 0 {
		parts = append(parts, fmt.Sprintf("replaced %s, %s", dashboards(len(s.Replaced)), strings.Join(quoted(s.Replaced), ", ")))
	}
	for i, r := range s.Renamed {
		at := ""
		if i < len(s.renamedAt) {
			at = s.renamedAt[i]
		}
		parts = append(parts, fmt.Sprintf("kept both, the new one is %s%s", plainerr.Quoted(r.To), at))
	}
	if len(s.Skipped) > 0 {
		parts = append(parts, fmt.Sprintf("skipped %s, %s", dashboards(len(s.Skipped)), strings.Join(quoted(s.Skipped), ", ")))
	}
	if len(parts) == 0 {
		return "Nothing was imported"
	}
	line := strings.Join(parts, "; ")
	return strings.ToUpper(line[:1]) + line[1:]
}

// quoted is each name in quotes (plainerr.Quoted).
func quoted(ss []string) []string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = plainerr.Quoted(s)
	}
	return out
}

// heimdallDatabaseProblem says why a SQLite file couldn't be read as Heimdall's database. A database over the import's
// limits is refused by tooBigRefusal before this, with the ending for that limit (review 3.6c list r17, R17-1).
func heimdallDatabaseProblem(err error) string {
	const expected = importExpects
	var fe *converters.FormatError
	var unknownColumn *converters.UnknownColumnError
	switch {
	case errors.As(err, &fe):
		return fe.Error()
	case errors.Is(err, converters.ErrHOPSDatabase):
		return isHOPSBackup
	case errors.Is(err, converters.ErrNotHeimdallDatabase):
		return "this file is a database, but not Heimdall's app.sqlite (it has no Heimdall apps in it), so there is nothing HOPS can import from it. A HOPS backup is restored in Settings › Backups." + expected
	case errors.As(err, &unknownColumn):
		// Read as hostile all the same, but a newer Heimdall may have added it: copying the file again can't help.
		return fmt.Sprintf("this file looks like Heimdall's app.sqlite, but HOPS won't read it: its %s table has a column HOPS "+
			"doesn't know (%s), perhaps from a newer Heimdall than HOPS knows. Import Heimdall's list of apps instead: signed "+
			"in to Heimdall, open http://<your-heimdall>/api/item and save the page as a .json file, then import that file.",
			unknownColumn.Table, plainerr.Quoted(unknownColumn.Column))
	case errors.Is(err, converters.ErrUnsafeDatabase):
		why := strings.TrimPrefix(err.Error(), converters.ErrUnsafeDatabase.Error()+": ")
		return "this file looks like Heimdall's app.sqlite, but HOPS won't read it: " + why + ". A database Heimdall made never has that. Stop Heimdall, copy app.sqlite again and import the copy."
	case errors.Is(err, converters.ErrDamagedDatabase):
		return "this database file is damaged or incomplete, so HOPS can't read it. If it is Heimdall's app.sqlite, stop Heimdall, copy the file again and import the copy. A HOPS backup is restored in Settings › Backups, not imported here."
	}
	slog.Warn("couldn't read a database file given to import", "component", "import", "error", err)
	return "HOPS couldn't read this database file. Check that it is Heimdall's app.sqlite, copied whole, then give it to HOPS again."
}
