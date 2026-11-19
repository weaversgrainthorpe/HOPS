package discovery

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"strings"
)

// Bulk CSV import/export of the admin Icon fingerprints.
//
// Header (exact): hash,name,category,icon. Every data line is accounted for in
// the report as added, skipped (already known, naming the owner) or refused
// (with the reason). Blank lines are not data lines: they are excluded from
// the totals and counted separately. The report is built from the outcome of
// each line's own atomic insert, so it describes exactly what was committed.

const (
	// FingerprintCSVHeader is the only accepted header line.
	FingerprintCSVHeader = "hash,name,category,icon"
	// MaxImportBytes and MaxImportLines bound one import file.
	MaxImportBytes = 1 << 20
	MaxImportLines = 5000
)

// ImportFileError means the whole file was refused and nothing was imported.
type ImportFileError struct {
	Reason string
	// TooLarge marks the over-size case (HTTP 413).
	TooLarge bool
}

func (e *ImportFileError) Error() string { return e.Reason }

// ImportLine is the outcome of one data line. Line is the file line number
// (the header is line 1).
type ImportLine struct {
	Line   int    `json:"line"`
	Status string `json:"status"` // added | skipped | refused
	Hash   string `json:"hash"`
	Detail string `json:"detail"`
	// FiledUnderOther: added under Other because its category isn't on this
	// HOPS (Detail names it). Shown however the report is filtered.
	FiledUnderOther bool `json:"filedUnderOther,omitempty"`
}

// ImportReport accounts for every non-blank data line.
type ImportReport struct {
	Added      int          `json:"added"`
	Skipped    int          `json:"skipped"`
	Refused    int          `json:"refused"`
	BlankLines int          `json:"blankLines"`
	Lines      []ImportLine `json:"lines"`
	// StoreErrors counts lines that failed because of a database error (not
	// a problem with the line). They are also counted as refused.
	StoreErrors int `json:"storeErrors"`
	// FiledUnderOther counts added lines whose category this HOPS doesn't
	// have: they were added under Other (never silently: each line says so,
	// and the page keeps a summary line for them).
	FiledUnderOther int `json:"filedUnderOther"`
	firstStoreErr   error
}

// Summary is the one-line totals, always stating the blank lines ignored.
func (r ImportReport) Summary() string {
	s := fmt.Sprintf("%d added, %d skipped, %d refused; blank lines ignored: %d", r.Added, r.Skipped, r.Refused, r.BlankLines)
	if r.FiledUnderOther > 0 {
		s += "; " + FiledUnderOtherSentence(r.FiledUnderOther)
	}
	return s
}

// FiledUnderOtherSentence: the summary line for lines added under Other.
func FiledUnderOtherSentence(n int) string {
	if n == 1 {
		return "1 line was added under Other: its category isn't on this HOPS (see Detail)"
	}
	return fmt.Sprintf("%d lines were added under Other: their category isn't on this HOPS (see Detail)", n)
}

func (r *ImportReport) add(line int, status, hash, detail string) {
	switch status {
	case "added":
		r.Added++
	case "skipped":
		r.Skipped++
	default:
		r.Refused++
	}
	r.Lines = append(r.Lines, ImportLine{Line: line, Status: status, Hash: hash, Detail: detail})
}

// spreadsheet formula guard: cells starting with one of these are prefixed
// with an apostrophe on export and unprefixed on import, so a round trip is
// exact but a spreadsheet never evaluates a stored name.
func csvGuardNeeded(s string) bool {
	return s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0]))
}

// csvPrefixNeeded also covers a cell that already starts with the guard
// apostrophe before a formula character, so the unguard step can tell a
// guarded cell from a genuine leading apostrophe.
func csvPrefixNeeded(s string) bool {
	return csvGuardNeeded(s) || (len(s) > 1 && s[0] == '\'' && csvGuardNeeded(s[1:]))
}

func csvGuard(s string) string {
	if csvPrefixNeeded(s) {
		return "'" + s
	}
	return s
}

func csvUnguard(s string) string {
	if len(s) > 1 && s[0] == '\'' && csvPrefixNeeded(s[1:]) {
		return s[1:]
	}
	return s
}

func countLines(b []byte) int {
	n := bytes.Count(b, []byte{'\n'})
	if len(b) > 0 && b[len(b)-1] != '\n' {
		n++
	}
	return n
}

// ImportFingerprintsCSV imports admin fingerprints from CSV. An error is a
// whole-file refusal (*ImportFileError): nothing was imported. claimedBy and
// iconExists are as for AddFingerprint (iconExists lowercase-matches icons).
func (s *Store) ImportFingerprintsCSV(r io.Reader, claimedBy func(int32) string, iconExists func(string) (bool, error)) (ImportReport, error) {
	return s.importFingerprintsCSV(r, claimedBy, iconExists, false)
}

// PreviewFingerprintsCSV is the import's dry run (the page's preview step, Task 74 D11): the same
// report, line by line, as ImportFingerprintsCSV would give, with nothing stored.
func (s *Store) PreviewFingerprintsCSV(r io.Reader, claimedBy func(int32) string, iconExists func(string) (bool, error)) (ImportReport, error) {
	return s.importFingerprintsCSV(r, claimedBy, iconExists, true)
}

func (s *Store) importFingerprintsCSV(r io.Reader, claimedBy func(int32) string, iconExists func(string) (bool, error), dry bool) (ImportReport, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxImportBytes+1))
	if err != nil {
		return ImportReport{}, fmt.Errorf("read import file: %w", err)
	}
	if len(data) > MaxImportBytes {
		return ImportReport{}, &ImportFileError{Reason: fmt.Sprintf("The file is larger than the %d MB limit; nothing was imported.", MaxImportBytes>>20), TooLarge: true}
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	total := countLines(data)
	if total-1 > MaxImportLines { // header excluded
		return ImportReport{}, &ImportFileError{Reason: fmt.Sprintf("The file has more than %d lines; nothing was imported. Split it into smaller files.", MaxImportLines)}
	}
	badHeader := func(found string) error {
		return &ImportFileError{Reason: fmt.Sprintf("The first line must be the header %q (found %q); nothing was imported.", FingerprintCSVHeader, found)}
	}

	cr := csv.NewReader(bytes.NewReader(data))
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = false
	// Skip leading blank lines? No: the header must be line 1.
	head, err := cr.Read()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return ImportReport{}, badHeader("")
		}
		return ImportReport{}, badHeader(string(firstLine(data)))
	}
	for i := range head {
		head[i] = strings.TrimSpace(head[i])
	}
	if strings.Join(head, ",") != FingerprintCSVHeader {
		return ImportReport{}, badHeader(strings.Join(head, ","))
	}

	var rep ImportReport
	consumed := 1 + bytes.Count(data[:cr.InputOffset()], []byte{'\n'}) // next unread line
	addedAt := map[int32]int{}
	for {
		rec, rerr := cr.Read()
		if errors.Is(rerr, io.EOF) {
			break
		}
		var line int
		var pe *csv.ParseError
		if errors.As(rerr, &pe) {
			line = pe.StartLine
		} else if rerr != nil {
			return rep, fmt.Errorf("read import file: %w", rerr)
		} else {
			line, _ = cr.FieldPos(0)
		}
		rep.BlankLines += line - consumed
		consumed = 1 + bytes.Count(data[:cr.InputOffset()], []byte{'\n'})
		if rerr != nil {
			msg := rerr.Error()
			if pe != nil && pe.Err != nil {
				msg = pe.Err.Error()
			}
			rep.add(line, "refused", "", "could not read this line: "+msg)
			continue
		}
		if len(rec) == 1 && strings.TrimSpace(rec[0]) == "" {
			rep.BlankLines++
			continue
		}
		s.importOne(&rep, line, rec, addedAt, claimedBy, iconExists, dry)
	}
	if tail := total - (consumed - 1); tail > 0 {
		rep.BlankLines += tail
	}
	if rep.StoreErrors > 0 {
		slog.Error("discovery: fingerprint import could not store lines", "component", "discovery", "count", rep.StoreErrors, "first_error", rep.firstStoreErr)
	}
	return rep, nil
}

func firstLine(b []byte) []byte {
	if i := bytes.IndexByte(b, '\n'); i >= 0 {
		b = b[:i]
	}
	return bytes.TrimRight(b, "\r")
}

func (s *Store) importOne(rep *ImportReport, line int, rec []string, addedAt map[int32]int, claimedBy func(int32) string, iconExists func(string) (bool, error), dry bool) {
	raw := strings.TrimSpace(rec[0])
	if len(rec) != 4 {
		kind := "missing column(s)"
		if len(rec) > 4 {
			kind = "extra column(s)"
		}
		rep.add(line, "refused", raw, fmt.Sprintf("%s: expected 4 columns (%s), found %d", kind, FingerprintCSVHeader, len(rec)))
		return
	}
	n, err := strconv.ParseInt(raw, 10, 32)
	if err != nil {
		if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
			rep.add(line, "refused", raw, "hash is outside the signed 32-bit range (-2147483648 to 2147483647)")
		} else {
			rep.add(line, "refused", raw, "hash must be a whole number")
		}
		return
	}
	f := Fingerprint{
		Hash:     int32(n),
		Name:     csvUnguard(strings.TrimSpace(rec[1])),
		Category: strings.TrimSpace(rec[2]),
		Icon:     NormaliseIcon(csvUnguard(strings.TrimSpace(rec[3]))),
		Source:   "imported",
	}
	hash := strconv.FormatInt(n, 10)
	// A category this HOPS doesn't have (an old file, another HOPS's own
	// category) files the line under Other, and the line's report says so:
	// never re-filed silently.
	note := ""
	if f.Category != "" {
		known, err := s.CategoryKnown(f.Category)
		if err != nil {
			rep.StoreErrors++
			if rep.firstStoreErr == nil {
				rep.firstStoreErr = err
			}
			rep.add(line, "refused", hash, importReason(err))
			return
		}
		if !known {
			note = fmt.Sprintf(" (filed under Other: there is no category %q)", f.Category)
			f.Category = CategoryOther
		}
	}
	probe := f
	if err := validateFingerprintWith(&probe, iconExists); err != nil {
		// A check that failed (not a bad icon) is a store error: counted and logged, never a quiet refusal.
		var ve *ValidationError
		if !errors.As(err, &ve) {
			rep.StoreErrors++
			if rep.firstStoreErr == nil {
				rep.firstStoreErr = err
			}
		}
		rep.add(line, "refused", hash, importReason(err))
		return
	}
	if prev, ok := addedAt[f.Hash]; ok {
		rep.add(line, "skipped", hash, fmt.Sprintf("duplicate of line %d", prev))
		return
	}
	planned := -1
	if dry {
		planned = rep.Added
	}
	err = s.addFingerprint(f, claimedBy, iconExists, planned)
	var ex *FingerprintExistsError
	switch {
	case err == nil:
		addedAt[f.Hash] = line
		rep.add(line, "added", hash, f.Name+note)
		if note != "" {
			rep.FiledUnderOther++
			rep.Lines[len(rep.Lines)-1].FiledUnderOther = true
		}
	case errors.As(err, &ex):
		rep.add(line, "skipped", hash, existsDetail(ex))
	case errors.Is(err, ErrFingerprintLimit):
		rep.add(line, "refused", hash, fmt.Sprintf("entry limit reached (%d)", maxFingerprints))
	default:
		var ve *ValidationError
		if !errors.As(err, &ve) {
			rep.StoreErrors++
			if rep.firstStoreErr == nil {
				rep.firstStoreErr = err
			}
		}
		rep.add(line, "refused", hash, importReason(err))
	}
}

func importReason(err error) string {
	var ve *ValidationError
	if errors.As(err, &ve) {
		return ve.Reason
	}
	return "could not be stored: " + err.Error()
}

func existsDetail(ex *FingerprintExistsError) string {
	switch {
	case strings.HasSuffix(ex.Claimant, " (built-in)"):
		return "already a built-in fingerprint: " + strings.TrimSuffix(ex.Claimant, " (built-in)") + " (switch it off first to use your own)"
	case strings.HasSuffix(ex.Claimant, " (detector)"):
		return "already claimed by the detector " + strings.TrimSuffix(ex.Claimant, " (detector)")
	}
	return "already in your list as " + ex.Claimant + " (admin entry)"
}

// ExportFingerprintsCSV writes the admin rows (never built-ins) as CSV with
// the import header, so the file imports back unchanged.
func (s *Store) ExportFingerprintsCSV(w io.Writer) error {
	rows, err := s.db.Query(`SELECT hash, name, category, icon FROM favicon_fingerprints ORDER BY name, hash`)
	if err != nil {
		return fmt.Errorf("export fingerprints: %w", err)
	}
	defer rows.Close()
	cw := csv.NewWriter(w)
	if err := cw.Write(strings.Split(FingerprintCSVHeader, ",")); err != nil {
		return fmt.Errorf("export fingerprints: %w", err)
	}
	for rows.Next() {
		var h int32
		var name, cat, icon string
		if err := rows.Scan(&h, &name, &cat, &icon); err != nil {
			return fmt.Errorf("export fingerprints: %w", err)
		}
		if err := cw.Write([]string{strconv.FormatInt(int64(h), 10), csvGuard(name), cat, csvGuard(icon)}); err != nil {
			return fmt.Errorf("export fingerprints: %w", err)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("export fingerprints: %w", err)
	}
	cw.Flush()
	return cw.Error()
}
