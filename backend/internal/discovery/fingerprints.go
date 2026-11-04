package discovery

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// Icon fingerprints: favicon hash -> suggested name / category / icon.
// Three sources merge into one lookup: the built-in table (favicon_table.go,
// read-only), switch-off overrides for built-ins (favicon_builtin_off) and
// admin rows (favicon_fingerprints, source added|imported).
//
// Switching a built-in off hides it from the scan's favicon fallback only;
// a detector's own faviconHashes are matched first and never consult this.

const maxFingerprints = 5000

// MaxFingerprints is the list limit, for the API to report.
const MaxFingerprints = maxFingerprints

const (
	maxFingerprintName = 100
	maxFingerprintHint = 200
)

// Fingerprint is one row of the Icon fingerprints list.
type Fingerprint struct {
	Hash     int32  `json:"hash"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Icon     string `json:"icon"`
	Hint     string `json:"hint"`
	// Source is builtin, added or imported. Add accepts added (default)
	// or imported only.
	Source string `json:"source"`
	// Enabled is false only for a switched-off built-in.
	Enabled bool `json:"enabled"`
}

var (
	// ErrFingerprintExists: the hash is already claimed. The concrete
	// error is a *FingerprintExistsError naming the claimant.
	ErrFingerprintExists   = errors.New("fingerprint hash already known")
	ErrFingerprintLimit    = fmt.Errorf("the Icon fingerprints list is full (%d entries)", maxFingerprints)
	ErrFingerprintNotFound = errors.New("fingerprint not found")
	ErrFingerprintBuiltin  = errors.New("built-in fingerprints cannot be edited or deleted; switch them off instead")
)

// FingerprintExistsError carries the name of whatever already owns the hash.
type FingerprintExistsError struct {
	Hash     int32
	Claimant string
}

func (e *FingerprintExistsError) Error() string {
	return fmt.Sprintf("hash %d is already known as %s", e.Hash, e.Claimant)
}

func (e *FingerprintExistsError) Is(target error) bool { return target == ErrFingerprintExists }

// builtinFingerprints is the built-in source; a var so tests can replace it.
var builtinFingerprints = func() map[int32]FaviconMatch { return faviconHashTable }

// SetIconExists injects the icon existence check (the API supplies a lookup
// against the icons table, matching detector icon strings to icons.id). Without it,
// any fingerprint carrying an icon is refused.
func (s *Store) SetIconExists(f func(string) bool) { s.iconExists = f }

func (s *Store) validateFingerprint(f *Fingerprint) error {
	return validateFingerprintWith(f, s.iconExists)
}

// validateFingerprintWith validates and normalises f using the given icon check.
func validateFingerprintWith(f *Fingerprint, iconExists func(string) bool) error {
	f.Name = strings.TrimSpace(f.Name)
	if f.Name == "" {
		return invalid("name is required")
	}
	if utf8.RuneCountInString(f.Name) > maxFingerprintName {
		return invalidf("name is too long (max %d characters)", maxFingerprintName)
	}
	if utf8.RuneCountInString(f.Hint) > maxFingerprintHint {
		return invalidf("hint is too long (max %d characters)", maxFingerprintHint)
	}
	if !IsValidCategory(f.Category) {
		return invalidf("unknown category %q", f.Category)
	}
	if f.Icon != "" {
		if iconExists == nil {
			return invalid("icon check not configured; cannot verify the icon")
		}
		if !iconExists(f.Icon) {
			return invalidf("unknown icon %q", f.Icon)
		}
	}
	return nil
}

// ListFingerprints returns built-ins then admin rows, each by name.
func (s *Store) ListFingerprints() ([]Fingerprint, error) {
	off, err := s.builtinOffSet()
	if err != nil {
		return nil, err
	}
	var out []Fingerprint
	for h, m := range builtinFingerprints() {
		out = append(out, Fingerprint{Hash: h, Name: m.Name, Category: orOther(m.Category),
			Icon: m.Icon, Hint: m.Desc, Source: "builtin", Enabled: !off[h]})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Hash < out[j].Hash
	})
	rows, err := s.db.Query(`SELECT hash, name, category, icon, hint, source FROM favicon_fingerprints ORDER BY name, hash`)
	if err != nil {
		return nil, fmt.Errorf("list fingerprints: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var f Fingerprint
		if err := rows.Scan(&f.Hash, &f.Name, &f.Category, &f.Icon, &f.Hint, &f.Source); err != nil {
			return nil, fmt.Errorf("read fingerprint row: %w", err)
		}
		f.Enabled = true
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list fingerprints: %w", err)
	}
	return out, nil
}

func orOther(c string) string {
	if c == "" {
		return CategoryOther
	}
	return c
}

func (s *Store) builtinOffSet() (map[int32]bool, error) {
	rows, err := s.db.Query(`SELECT hash FROM favicon_builtin_off`)
	if err != nil {
		return nil, fmt.Errorf("read switched-off fingerprints: %w", err)
	}
	defer rows.Close()
	off := map[int32]bool{}
	for rows.Next() {
		var h int32
		if err := rows.Scan(&h); err != nil {
			return nil, fmt.Errorf("read switched-off fingerprints: %w", err)
		}
		off[h] = true
	}
	return off, rows.Err()
}

func (s *Store) getAdminFingerprint(h int32) (Fingerprint, bool, error) {
	f := Fingerprint{Hash: h, Enabled: true}
	err := s.db.QueryRow(`SELECT name, category, icon, hint, source FROM favicon_fingerprints WHERE hash = ?`, h).
		Scan(&f.Name, &f.Category, &f.Icon, &f.Hint, &f.Source)
	if errors.Is(err, sql.ErrNoRows) {
		return Fingerprint{}, false, nil
	}
	if err != nil {
		return Fingerprint{}, false, fmt.Errorf("read fingerprint: %w", err)
	}
	return f, true, nil
}

// LookupFingerprint: admin row first, then the built-in unless switched off.
func (s *Store) LookupFingerprint(h int32) (Fingerprint, bool, error) {
	if f, ok, err := s.getAdminFingerprint(h); err != nil || ok {
		return f, ok, err
	}
	m, ok := builtinFingerprints()[h]
	if !ok {
		return Fingerprint{}, false, nil
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM favicon_builtin_off WHERE hash = ?`, h).Scan(&n); err != nil {
		return Fingerprint{}, false, fmt.Errorf("read switched-off fingerprints: %w", err)
	}
	if n > 0 {
		return Fingerprint{}, false, nil
	}
	return Fingerprint{Hash: h, Name: m.Name, Category: orOther(m.Category), Icon: m.Icon,
		Hint: m.Desc, Source: "builtin", Enabled: true}, true, nil
}

// AddFingerprint validates and stores an admin row. claimedBy returns the
// name of a detector that already declares the hash ("" if none).
func (s *Store) AddFingerprint(f Fingerprint, claimedBy func(int32) string) error {
	return s.addFingerprint(f, claimedBy, s.iconExists)
}

func (s *Store) addFingerprint(f Fingerprint, claimedBy func(int32) string, iconExists func(string) bool) error {
	if f.Source == "" {
		f.Source = "added"
	}
	if f.Source != "added" && f.Source != "imported" {
		return invalidf("source must be added or imported, got %q", f.Source)
	}
	if err := validateFingerprintWith(&f, iconExists); err != nil {
		return err
	}
	if m, ok := builtinFingerprints()[f.Hash]; ok {
		return &FingerprintExistsError{Hash: f.Hash, Claimant: m.Name + " (built-in)"}
	}
	if ex, ok, err := s.getAdminFingerprint(f.Hash); err != nil {
		return err
	} else if ok {
		return &FingerprintExistsError{Hash: f.Hash, Claimant: ex.Name}
	}
	if claimedBy != nil {
		if name := claimedBy(f.Hash); name != "" {
			return &FingerprintExistsError{Hash: f.Hash, Claimant: name + " (detector)"}
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.Exec(`INSERT INTO favicon_fingerprints (hash, name, category, icon, hint, source, created_at, updated_at)
		SELECT ?, ?, ?, ?, ?, ?, ?, ? WHERE (SELECT COUNT(*) FROM favicon_fingerprints) < ?`,
		f.Hash, f.Name, f.Category, f.Icon, f.Hint, f.Source, now, now, maxFingerprints)
	if err != nil {
		// A racing add of the same hash: name the winner.
		if ex, ok, gerr := s.getAdminFingerprint(f.Hash); gerr == nil && ok {
			return &FingerprintExistsError{Hash: f.Hash, Claimant: ex.Name}
		}
		return fmt.Errorf("add fingerprint: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrFingerprintLimit
	}
	return nil
}

// UpdateFingerprint edits name, category, icon and hint of an admin row.
func (s *Store) UpdateFingerprint(f Fingerprint) error {
	if _, ok := builtinFingerprints()[f.Hash]; ok {
		return ErrFingerprintBuiltin
	}
	if err := s.validateFingerprint(&f); err != nil {
		return err
	}
	res, err := s.db.Exec(`UPDATE favicon_fingerprints SET name = ?, category = ?, icon = ?, hint = ?, updated_at = ? WHERE hash = ?`,
		f.Name, f.Category, f.Icon, f.Hint, time.Now().UTC().Format(time.RFC3339), f.Hash)
	if err != nil {
		return fmt.Errorf("update fingerprint: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrFingerprintNotFound
	}
	return nil
}

// DeleteFingerprint removes an admin row; built-ins are refused.
func (s *Store) DeleteFingerprint(h int32) error {
	if _, ok := builtinFingerprints()[h]; ok {
		return ErrFingerprintBuiltin
	}
	res, err := s.db.Exec(`DELETE FROM favicon_fingerprints WHERE hash = ?`, h)
	if err != nil {
		return fmt.Errorf("delete fingerprint: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrFingerprintNotFound
	}
	return nil
}

// SetBuiltinOff switches a built-in entry off or back on.
func (s *Store) SetBuiltinOff(h int32, off bool) error {
	if _, ok := builtinFingerprints()[h]; !ok {
		return ErrFingerprintNotFound
	}
	var err error
	if off {
		_, err = s.db.Exec(`INSERT OR IGNORE INTO favicon_builtin_off (hash, off_at) VALUES (?, ?)`, h, time.Now().UTC().Format(time.RFC3339))
	} else {
		_, err = s.db.Exec(`DELETE FROM favicon_builtin_off WHERE hash = ?`, h)
	}
	if err != nil {
		return fmt.Errorf("switch built-in fingerprint: %w", err)
	}
	return nil
}

// FaviconClaimant returns a lookup from hash to the name of the detector
// (bundled or user) that declares it. The detector set is loaded ONCE, when
// this is called, and the lookup is a plain map read: build one per request
// (an import calls it for every CSV line). Load problems are logged here only
// because the scan path reports them as scan warnings.
func (r *Registry) FaviconClaimant() func(int32) string {
	m := r.faviconClaims()
	return func(h int32) string { return m[h].name }
}

// FaviconClaimantDetector returns the id and name of the detector (bundled or
// user) that declares the hash, or two empty strings. One detector load per
// call: for a single lookup per request.
func (r *Registry) FaviconClaimantDetector(h int32) (id, name string) {
	c := r.faviconClaims()[h]
	return c.id, c.name
}

type faviconClaim struct{ id, name string }

// faviconClaims loads the detector set once and maps each declared favicon
// hash to its first (in scan order) claimant.
func (r *Registry) faviconClaims() map[int32]faviconClaim {
	dets, warns := r.SpecificForScan()
	for _, w := range warns {
		slog.Warn("discovery: detector load problem while checking a favicon hash", "component", "discovery", "warning", w)
	}
	m := map[int32]faviconClaim{}
	for _, d := range dets {
		hp, ok := d.(httpFingerprintDetector)
		if !ok {
			continue
		}
		for _, h := range hp.faviconHashes {
			if _, dup := m[h]; !dup {
				m[h] = faviconClaim{id: d.ID(), name: d.Name()}
			}
		}
	}
	return m
}

// loadFingerprintsForScan reads the enabled fingerprints once per scan into
// a hash lookup. On a store error it records a visible scan warning and
// returns nil: the favicon fallback is then skipped for the whole scan.
func (o *Orchestrator) loadFingerprintsForScan(scanID string) map[int32]Fingerprint {
	list, err := o.store.ListFingerprints()
	if err != nil {
		o.addWarning(scanID, "Icon fingerprints could not be read: "+err.Error()+". Icon matching was skipped for this scan.")
		return nil
	}
	m := make(map[int32]Fingerprint, len(list))
	for _, f := range list {
		if !f.Enabled {
			continue
		}
		if _, dup := m[f.Hash]; dup && f.Source == "builtin" {
			continue // admin row wins over a built-in
		}
		m[f.Hash] = f
	}
	return m
}

// emitFaviconFingerprint persists a core/favicon result when hash is in fps.
// Reports whether a result was stored (the caller then claims the port).
func (o *Orchestrator) emitFaviconFingerprint(scanID, host, hostname string, port int, tlsOn bool, hash int32, dataURL string, fps map[int32]Fingerprint) bool {
	match, found := fps[hash]
	if !found {
		return false
	}
	scheme := "http"
	if tlsOn {
		scheme = "https"
	}
	desc := match.Hint
	if desc == "" {
		desc = match.Name + " (favicon match)"
	}
	r := &Result{
		ID:            newID(),
		ScanID:        scanID,
		Host:          host,
		Hostname:      hostname,
		Port:          port,
		DetectorID:    "core/favicon",
		Confidence:    ConfidenceMedium,
		Category:      orOther(match.Category),
		SuggestedName: match.Name,
		SuggestedIcon: match.Icon,
		SuggestedURL:  constructURL(scheme, host, port),
		SuggestedDesc: desc,
		RawFingerprint: map[string]interface{}{
			"detector":         "core/favicon",
			"favicon_mmh3":     hash,
			"favicon_data_url": dataURL,
			"method":           "favicon-hash",
		},
		CurateState: CuratePending,
	}
	if err := o.store.InsertResult(r); err != nil {
		slog.Error("discovery: failed to persist favicon-hash result",
			"component", "discovery", "scan_id", scanID,
			"host", host, "port", port, "error", err)
		return false
	}
	return true
}
