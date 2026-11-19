package discovery

import (
	"database/sql"
	"errors"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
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
//
// One hash, one matching row: an admin row may use a built-in's hash only
// while that built-in is switched off, and the built-in can't be switched
// back on while the admin row exists (delete it first).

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
	// SiteIcon is the site icon's picture, a data: address of at most
	// faviconReadCap bytes, saved when the fingerprint was made from a site
	// (Get icon, Recognise this icon…). "" for built-ins, CSV imports and older
	// rows: the page then shows the fingerprint's own icon. Set on add only;
	// an edit keeps it. Never in a list (the Pi Zero tenet): HasSiteIcon says
	// there is one, and GET /api/discovery/fingerprints/{hash}/site-icon
	// serves it (FingerprintSiteIcon).
	SiteIcon    string `json:"-"`
	HasSiteIcon bool   `json:"hasSiteIcon,omitempty"`
	// Source is builtin, added or imported. Add accepts added (default)
	// or imported only.
	Source string `json:"source"`
	// Enabled is false only for a switched-off built-in.
	Enabled bool `json:"enabled"`
	// CategoryNote: set by the API when Category no longer exists (it shows
	// as Other); never stored.
	CategoryNote string `json:"categoryNote,omitempty"`
}

var (
	// ErrFingerprintExists: the hash is already claimed. The concrete
	// error is a *FingerprintExistsError naming the claimant.
	ErrFingerprintExists   = errors.New("fingerprint hash already known")
	ErrFingerprintLimit    = fmt.Errorf("the Icon fingerprints list is full (%d entries)", maxFingerprints)
	ErrFingerprintNotFound = errors.New("fingerprint not found")
	ErrFingerprintBuiltin  = errors.New("built-in fingerprints cannot be edited or deleted; switch them off instead")
	// ErrFingerprintBuiltinShadowed: switching a built-in back on is refused
	// while an admin row uses its hash. The concrete error is a
	// *BuiltinShadowedError naming that row.
	ErrFingerprintBuiltinShadowed = errors.New("your own fingerprint uses this icon")
)

// BuiltinShadowedError: a built-in can't be switched back on while the
// admin's own row for the same hash exists.
type BuiltinShadowedError struct {
	Hash int32
	Own  string
}

func (e *BuiltinShadowedError) Error() string {
	return fmt.Sprintf("Your own fingerprint %q uses this icon. Delete your own one first, then turn this one back on.", e.Own)
}

func (e *BuiltinShadowedError) Is(target error) bool { return target == ErrFingerprintBuiltinShadowed }

// FingerprintExistsError carries the name of whatever already owns the hash.
type FingerprintExistsError struct {
	Hash     int32
	Claimant string
}

func (e *FingerprintExistsError) Error() string {
	msg := fmt.Sprintf("This site icon is already recognised as %s", e.Claimant)
	if strings.HasSuffix(e.Claimant, " (built-in)") {
		msg += "; turn the built-in off first to use your own"
	}
	return msg + "."
}

func (e *FingerprintExistsError) Is(target error) bool { return target == ErrFingerprintExists }

// builtinFingerprints is the built-in source; a var so tests can replace it.
var builtinFingerprints = func() map[int32]FaviconMatch { return faviconHashTable }

// SetIconExists injects the icon existence check (the API supplies a lookup
// against the icons table, matching detector icon strings to icons.id). Without it,
// any fingerprint carrying an icon is refused. A check that fails (a database or
// embedded-list read) returns an error: the save fails with ErrIconCheck, never
// reading as an unknown icon.
func (s *Store) SetIconExists(f func(string) (bool, error)) { s.iconExists = f }

// ErrIconCheck wraps a failure to check an icon (the check itself failed): a server
// error, never a refusal of the icon (Task 82 fix round 1, no silent failures).
var ErrIconCheck = errors.New("couldn't check the icon")

func (s *Store) validateFingerprint(f *Fingerprint) error {
	return validateFingerprintWith(f, s.iconExists)
}

// checkSiteIconPicture accepts "" or a base64 data:image/ address of at most
// faviconReadCap bytes (what a scan or Get icon stores), so a picture is
// never larger than a site icon HOPS reads itself.
func checkSiteIconPicture(dataURL string) error {
	if dataURL == "" {
		return nil
	}
	if !strings.HasPrefix(dataURL, "data:image/") {
		return invalid("the site icon must be a picture (a data:image/ address)")
	}
	b := dataURLBytes(dataURL)
	if len(b) == 0 {
		return invalid("the site icon's picture couldn't be read")
	}
	if len(b) > faviconReadCap {
		return invalidf("the site icon's picture is larger than %d KB", faviconReadCap/1024)
	}
	return nil
}

// DecodeSiteIcon is a stored site icon picture's type and bytes (for serving
// it); ok is false for anything that isn't a base64 data:image/ address.
func DecodeSiteIcon(dataURL string) (contentType string, data []byte, ok bool) {
	rest, isData := strings.CutPrefix(dataURL, "data:")
	meta, _, _ := strings.Cut(rest, ",")
	ct := strings.TrimSuffix(meta, ";base64")
	if !isData || !strings.HasPrefix(ct, "image/") {
		return "", nil, false
	}
	b := dataURLBytes(dataURL)
	if len(b) == 0 {
		return "", nil, false
	}
	return ct, b, true
}

// UnknownIconWords is the refusal for an icon HOPS can't draw (an icon id, a
// name that isn't one, a picture that isn't in the library). The API matches it.
const UnknownIconWords = "isn't an icon HOPS can draw: use an icon name such as mdi:server, or choose one with Edit icon beside Icon"

// validateFingerprintWith validates and normalises f using the given icon check.
func validateFingerprintWith(f *Fingerprint, iconExists func(string) (bool, error)) error {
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
	if strings.TrimSpace(f.Category) == "" {
		return invalid("category is required")
	}
	if err := checkSiteIconPicture(f.SiteIcon); err != nil {
		return err
	}
	// Whether it exists (built-in or yours) is checked on save (checkCategory).
	if f.Icon != "" {
		if iconExists == nil {
			return invalid("icon check not configured; cannot verify the icon")
		}
		ok, err := iconExists(f.Icon)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrIconCheck, err)
		}
		if !ok {
			return invalidf("%q %s", f.Icon, UnknownIconWords)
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
	rows, err := s.db.Query(`SELECT hash, name, category, icon, hint, source, site_icon != '' FROM favicon_fingerprints ORDER BY name, hash`)
	if err != nil {
		return nil, fmt.Errorf("list fingerprints: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var f Fingerprint
		if err := rows.Scan(&f.Hash, &f.Name, &f.Category, &f.Icon, &f.Hint, &f.Source, &f.HasSiteIcon); err != nil {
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
	err := s.db.QueryRow(`SELECT name, category, icon, hint, source, site_icon != '' FROM favicon_fingerprints WHERE hash = ?`, h).
		Scan(&f.Name, &f.Category, &f.Icon, &f.Hint, &f.Source, &f.HasSiteIcon)
	if errors.Is(err, sql.ErrNoRows) {
		return Fingerprint{}, false, nil
	}
	if err != nil {
		return Fingerprint{}, false, fmt.Errorf("read fingerprint: %w", err)
	}
	return f, true, nil
}

// FingerprintSiteIcon is the stored picture of your own fingerprint's site
// icon (a data: address); found is false when there is no such fingerprint
// or it has no picture.
func (s *Store) FingerprintSiteIcon(h int32) (string, bool, error) {
	var pic string
	err := s.db.QueryRow(`SELECT site_icon FROM favicon_fingerprints WHERE hash = ?`, h).Scan(&pic)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read the fingerprint's site icon: %w", err)
	}
	return pic, pic != "", nil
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
	return s.addFingerprint(f, claimedBy, s.iconExists, -1)
}

// addFingerprint stores f. With planned >= 0 it is a dry run (the import's preview): every check is
// made, nothing is written, and the entry limit counts the `planned` lines the preview would add before
// this one.
func (s *Store) addFingerprint(f Fingerprint, claimedBy func(int32) string, iconExists func(string) (bool, error), planned int) error {
	if f.Source == "" {
		f.Source = "added"
	}
	if f.Source != "added" && f.Source != "imported" {
		return invalidf("source must be added or imported, got %q", f.Source)
	}
	if err := validateFingerprintWith(&f, iconExists); err != nil {
		return err
	}
	s.catMu.RLock()
	defer s.catMu.RUnlock()
	if err := s.checkCategory(f.Category); err != nil {
		return err
	}
	m, isBuiltin := builtinFingerprints()[f.Hash]
	if isBuiltin {
		off, err := s.builtinIsOff(f.Hash)
		if err != nil {
			return err
		}
		if !off {
			// Only a switched-off built-in's hash can take an admin row.
			return &FingerprintExistsError{Hash: f.Hash, Claimant: m.Name + " (built-in)"}
		}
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
	if planned >= 0 {
		var n int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM favicon_fingerprints`).Scan(&n); err != nil {
			return fmt.Errorf("count fingerprints: %w", err)
		}
		if n+planned >= maxFingerprints {
			return ErrFingerprintLimit
		}
		return nil
	}
	now := time.Now().UTC().Format(time.RFC3339)
	// For a built-in's hash the insert also requires it to be switched off
	// still, in the same statement: a racing Switch on never leaves two
	// rows matching one hash.
	builtinFlag := 0
	if isBuiltin {
		builtinFlag = 1
	}
	res, err := s.db.Exec(`INSERT INTO favicon_fingerprints (hash, name, category, icon, hint, source, site_icon, created_at, updated_at)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, ? WHERE (SELECT COUNT(*) FROM favicon_fingerprints) < ?
		AND (? = 0 OR EXISTS (SELECT 1 FROM favicon_builtin_off WHERE hash = ?))`,
		f.Hash, f.Name, f.Category, f.Icon, f.Hint, f.Source, f.SiteIcon, now, now, maxFingerprints, builtinFlag, f.Hash)
	if err != nil {
		// A racing add of the same hash: name the winner.
		if ex, ok, gerr := s.getAdminFingerprint(f.Hash); gerr == nil && ok {
			return &FingerprintExistsError{Hash: f.Hash, Claimant: ex.Name}
		}
		return fmt.Errorf("add fingerprint: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if isBuiltin {
			if off, err := s.builtinIsOff(f.Hash); err != nil {
				return err
			} else if !off {
				return &FingerprintExistsError{Hash: f.Hash, Claimant: m.Name + " (built-in)"}
			}
		}
		return ErrFingerprintLimit
	}
	return nil
}

func (s *Store) builtinIsOff(h int32) (bool, error) {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM favicon_builtin_off WHERE hash = ?`, h).Scan(&n); err != nil {
		return false, fmt.Errorf("read switched-off fingerprints: %w", err)
	}
	return n > 0, nil
}

// refuseBuiltinOnly is ErrFingerprintBuiltin when h is a built-in's hash with
// no admin row of the admin's own (that would be the row to edit or delete).
func (s *Store) refuseBuiltinOnly(h int32) error {
	if _, ok := builtinFingerprints()[h]; !ok {
		return nil
	}
	if _, own, err := s.getAdminFingerprint(h); err != nil {
		return err
	} else if !own {
		return ErrFingerprintBuiltin
	}
	return nil
}

// UpdateFingerprint edits name, category, icon and hint of an admin row
// (also one that uses a switched-off built-in's hash).
func (s *Store) UpdateFingerprint(f Fingerprint) error {
	if err := s.refuseBuiltinOnly(f.Hash); err != nil {
		return err
	}
	if err := s.validateFingerprint(&f); err != nil {
		return err
	}
	s.catMu.RLock()
	defer s.catMu.RUnlock()
	if err := s.checkCategory(f.Category); err != nil {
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

// DeleteFingerprint removes an admin row; built-ins are refused (an admin
// row on a switched-off built-in's hash is deleted, the built-in stays).
func (s *Store) DeleteFingerprint(h int32) error {
	if err := s.refuseBuiltinOnly(h); err != nil {
		return err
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

// SetBuiltinOff switches a built-in entry off or back on. Switching on is
// refused (*BuiltinShadowedError) while an admin row uses the same hash.
func (s *Store) SetBuiltinOff(h int32, off bool) error {
	if _, ok := builtinFingerprints()[h]; !ok {
		return ErrFingerprintNotFound
	}
	if off {
		if _, err := s.db.Exec(`INSERT OR IGNORE INTO favicon_builtin_off (hash, off_at) VALUES (?, ?)`, h, time.Now().UTC().Format(time.RFC3339)); err != nil {
			return fmt.Errorf("switch built-in fingerprint: %w", err)
		}
		return nil
	}
	// One statement, so a racing add can't slip an admin row in between.
	if _, err := s.db.Exec(`DELETE FROM favicon_builtin_off WHERE hash = ?
		AND NOT EXISTS (SELECT 1 FROM favicon_fingerprints WHERE hash = ?)`, h, h); err != nil {
		return fmt.Errorf("switch built-in fingerprint: %w", err)
	}
	own, found, err := s.getAdminFingerprint(h)
	if err != nil {
		return err
	}
	if found {
		return &BuiltinShadowedError{Hash: h, Own: own.Name}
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
		slog.Warn("discovery: couldn't read the icon fingerprints", "component", "discovery", "error", err)
		o.addWarning(scanID, "Icon matching was skipped for this scan: HOPS couldn't read its fingerprints ("+plainerr.Reason(err)+").")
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
