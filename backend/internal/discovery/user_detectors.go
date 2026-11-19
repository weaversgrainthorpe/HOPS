package discovery

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"log/slog"
	"regexp"
	"strings"
	"time"
)

// UserDetector is an admin-defined fingerprint detector stored in
// SQLite. It implements the same Detector interface as the bundled
// httpFingerprintDetector and uses the identical matching grammar; the
// only difference is where the definition lives. Loaded fresh from the
// store once per scan (Registry.SpecificForScan) so admin changes take effect
// on the next scan without a restart.
//
// User detector IDs always carry the `user/` prefix to never collide
// with bundled `core/` IDs. The slug is derived from the name at
// create time and is immutable thereafter (changing it would break
// existing scan results that reference the detector ID).
type UserDetector struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Icon          string   `json:"icon"`
	Category      string   `json:"category"`
	Description   string   `json:"description"`
	Ports         []int    `json:"ports"`
	Paths         []string `json:"paths"`
	URLPath       string   `json:"urlPath"`
	BodyContains  []string `json:"bodyContains"`
	TitleContains []string `json:"titleContains"`
	HeaderKeys    []string `json:"headerKeys"`
	// FaviconHashes are signed-int32 MurmurHash3 hashes (Shodan
	// convention) of the service's favicon. The most stable signature
	// type — favicons rarely change across versions — and matched at
	// the favicon-pass stage, AFTER body/title/header detection
	// rounds. A non-empty list satisfies the "at least one signature"
	// validation requirement on its own.
	FaviconHashes []int32 `json:"faviconHashes"`
	// FaviconIcons are the pictures of those site icons (data: addresses of
	// at most faviconReadCap bytes), keyed by icon number, so the detector
	// dialog shows pictures and never the numbers. A number without a picture
	// (older rows, a number added before pictures were kept) has no entry.
	FaviconIcons map[int32]string `json:"faviconIcons"`
	// Regexp patterns (RE2, case-insensitive) and HTTPS certificate-name
	// rules. HeaderPatterns entries are "name: regexp". CertNames are
	// case-insensitive substrings of the certificate CN / DNS SANs.
	BodyPatterns   []string `json:"bodyPatterns"`
	TitlePatterns  []string `json:"titlePatterns"`
	HeaderPatterns []string `json:"headerPatterns"`
	CertNames      []string `json:"certNames"`
	CertPatterns   []string `json:"certPatterns"`
	Confidence     string   `json:"confidence"`
	Enabled        bool     `json:"enabled"`
	CreatedAt      string   `json:"createdAt"`
	UpdatedAt      string   `json:"updatedAt"`
	CreatedBy      int      `json:"createdBy,omitempty"`
	// BaseHash records which built-in definition a customised built-in
	// was copied from. Internal bookkeeping, never sent to the UI.
	BaseHash string `json:"-"`
}

// ToDetector turns a stored UserDetector into a Detector usable by the
// orchestrator's probe pipeline. The conversion reuses the matching
// internals of httpFingerprintDetector by wrapping one with the same
// fields — so any future improvements to the bundled matcher (regex,
// case-insensitive body, etc.) automatically benefit user detectors.
//
// It returns an error when a stored pattern does not compile, so a bad
// row is reported by the caller rather than silently skipped.
func (u *UserDetector) ToDetector() (Detector, error) {
	cp, err := compilePatterns(u.BodyPatterns, u.TitlePatterns, u.HeaderPatterns, u.CertNames, u.CertPatterns)
	if err != nil {
		return nil, fmt.Errorf("detector %s: %w", u.ID, err)
	}
	return httpFingerprintDetector{
		bodyPatterns:   append([]string(nil), u.BodyPatterns...),
		titlePatterns:  append([]string(nil), u.TitlePatterns...),
		headerPatterns: append([]string(nil), u.HeaderPatterns...),
		certNames:      append([]string(nil), u.CertNames...),
		certPatterns:   append([]string(nil), u.CertPatterns...),
		patterns:       cp,
		id:             u.ID,
		name:           u.Name,
		icon:           u.Icon,
		category:       u.Category,
		description:    u.Description,
		ports:          append([]int(nil), u.Ports...),
		paths:          append([]string(nil), u.Paths...),
		urlPath:        u.URLPath,
		bodyContains:   append([]string(nil), u.BodyContains...),
		titleContains:  append([]string(nil), u.TitleContains...),
		headerKeys:     append([]string(nil), u.HeaderKeys...),
		faviconHashes:  append([]int32(nil), u.FaviconHashes...),
		confidence:     u.Confidence,
	}, nil
}

// detectorIDPattern matches valid detector IDs. Always
// `<namespace>/<slug>`. Namespace is one of: user (admin-created),
// core (bundled override), dns (forward-enum override). Slug is
// kebab-case 1-64 chars starting with alphanumeric.
var detectorIDPattern = regexp.MustCompile(`^(user|core|dns)/[a-z0-9][a-z0-9-]{0,63}$`)

// isOverrideID returns true if id is a bundled namespace (anything not
// starting with "user/"). Used to distinguish "edit my custom detector"
// from "customize a bundled detector" — overrides don't count toward
// the user-detector cap and the API treats their lifecycle differently.
func isOverrideID(id string) bool {
	return id != "" && !strings.HasPrefix(id, "user/")
}

// maxUserDetectors is the cap on how many user-defined detectors an
// install can hold. Only counts `user/*` detectors — overrides of
// bundled detectors are bounded by the bundled count and shouldn't
// crowd out the admin's quota for custom detectors.
const maxUserDetectors = 200

// minSignatureLen is the minimum length of a body / title / header
// signature substring. Anything shorter is so generic it'll match
// nearly every web responder ("API", "Login") and ruin scan results.
const minSignatureLen = 4

// ValidationError is returned for a detector the admin sent that is
// refused (as opposed to a storage failure). Callers test for it with
// errors.As and show its message with a 400; anything else is a 500.
type ValidationError struct{ Reason string }

func (e *ValidationError) Error() string { return e.Reason }

func invalid(reason string) error { return &ValidationError{Reason: reason} }

func invalidf(format string, args ...any) error {
	return &ValidationError{Reason: fmt.Sprintf(format, args...)}
}

// maxPatternsPerList caps each pattern / certificate-rule list.
const maxPatternsPerList = 20

// maxPatternLen caps one pattern's length.
const maxPatternLen = 200

// ValidatePattern refuses a regexp that fails to compile, matches the
// empty string (so would match everything), is shorter than
// minSignatureLen or longer than maxPatternLen. The error names why.
func ValidatePattern(p string) error {
	if len(p) > maxPatternLen {
		return invalidf("pattern %q is too long (max %d)", p, maxPatternLen)
	}
	re, err := regexp.Compile("(?i)" + p)
	if err != nil {
		return invalidf("pattern %q does not compile: %v", p, err)
	}
	if re.MatchString("") {
		return invalidf("pattern %q matches the empty string", p)
	}
	if checkPatternCost(p) != nil {
		return invalidf("pattern %q is too complex", p)
	}
	if len(p) < minSignatureLen {
		return invalidf("pattern %q is too short (min %d chars)", p, minSignatureLen)
	}
	return nil
}

func checkListSize(what string, n int) error {
	if n > maxPatternsPerList {
		return invalidf("too many %s (max %d, got %d)", what, maxPatternsPerList, n)
	}
	return nil
}

// ValidateUserDetector returns an error if the detector wouldn't be
// safe / useful to persist. Run before CreateDetector / UpdateDetector.
// The same rules apply server-side (here) and client-side (the form
// validates before submitting) — keep them in sync.
func ValidateUserDetector(d *UserDetector) error {
	if d == nil {
		return invalid("nil detector")
	}
	if !detectorIDPattern.MatchString(d.ID) {
		return invalidf("invalid id %q: must match <namespace>/<slug>", d.ID)
	}
	if strings.TrimSpace(d.Name) == "" {
		return invalid("name is required")
	}
	if len(d.Name) > 200 {
		return invalid("name too long (max 200)")
	}
	// Whether the category exists (built-in or yours) is checked by the
	// Store on save (checkCategory): your own categories live in the database.
	if len(d.Ports) == 0 {
		return invalid("at least one port is required")
	}
	for _, p := range d.Ports {
		if p < 1 || p > 65535 {
			return invalidf("port %d out of range (1-65535)", p)
		}
	}
	for _, path := range d.Paths {
		if !strings.HasPrefix(path, "/") {
			return invalidf("path %q must start with /", path)
		}
		if strings.Contains(path, "..") {
			return invalidf("path %q must not contain '..'", path)
		}
	}
	if d.URLPath != "" && !strings.HasPrefix(d.URLPath, "/") {
		return invalidf("urlPath %q must start with /", d.URLPath)
	}
	// At least one signature category must be set. Titles can be
	// slightly shorter because they're matched case-insensitively
	// against the <title> element rather than the whole body.
	totalSigs := 0
	for _, s := range d.BodyContains {
		if len(s) < minSignatureLen {
			return invalidf("body signature %q is too short (min %d chars)", s, minSignatureLen)
		}
		totalSigs++
	}
	for _, s := range d.TitleContains {
		if len(s) < 3 {
			return invalidf("title signature %q is too short (min 3 chars)", s)
		}
		totalSigs++
	}
	for _, k := range d.HeaderKeys {
		if k == "" {
			return invalid("header key cannot be empty")
		}
		totalSigs++
	}
	for _, l := range []struct {
		what string
		v    []string
	}{
		{"body patterns", d.BodyPatterns}, {"title patterns", d.TitlePatterns},
		{"header patterns", d.HeaderPatterns}, {"certificate names", d.CertNames},
		{"certificate patterns", d.CertPatterns},
	} {
		if err := checkListSize(l.what, len(l.v)); err != nil {
			return err
		}
	}
	for _, p := range d.BodyPatterns {
		if err := ValidatePattern(p); err != nil {
			return fmt.Errorf("body %w", err)
		}
		totalSigs++
	}
	for _, p := range d.TitlePatterns {
		if err := ValidatePattern(p); err != nil {
			return fmt.Errorf("title %w", err)
		}
		totalSigs++
	}
	for _, h := range d.HeaderPatterns {
		key, expr, ok := strings.Cut(h, ":")
		if !ok || strings.TrimSpace(key) == "" || strings.TrimSpace(expr) == "" {
			return invalidf("header pattern %q must be \"name: regexp\" (use header keys to match on presence alone)", h)
		}
		if err := ValidatePattern(strings.TrimSpace(expr)); err != nil {
			return fmt.Errorf("header %w", err)
		}
		totalSigs++
	}
	for _, n := range d.CertNames {
		if len(n) > maxPatternLen {
			return invalidf("certificate name %q is too long (max %d)", n, maxPatternLen)
		}
		if len(strings.TrimSpace(n)) < minSignatureLen {
			return invalidf("certificate name %q is too short (min %d chars)", n, minSignatureLen)
		}
		totalSigs++
	}
	for _, p := range d.CertPatterns {
		if err := ValidatePattern(p); err != nil {
			return fmt.Errorf("certificate %w", err)
		}
		totalSigs++
	}
	totalSigs += len(d.FaviconHashes)
	if len(d.FaviconHashes) > 100 {
		return invalidf("too many site icons (max 100, got %d)", len(d.FaviconHashes))
	}
	for _, pic := range d.FaviconIcons {
		if err := checkSiteIconPicture(pic); err != nil {
			return err
		}
	}
	if totalSigs == 0 {
		return invalid("at least one body / title / header / site icon / pattern / certificate name signature is required")
	}
	switch d.Confidence {
	case "", "high", "medium":
		// ok; "" defaults to medium downstream
	default:
		return invalidf("confidence must be 'high' or 'medium', got %q", d.Confidence)
	}
	return nil
}

// SlugifyDetectorName turns a display name into a kebab-case slug
// suitable for the user/<slug> ID. Removes characters outside
// [a-z0-9-], collapses runs of dashes, trims leading/trailing dashes,
// and ensures non-empty output (falls back to a timestamp suffix).
func SlugifyDetectorName(name string) string {
	var b strings.Builder
	b.Grow(len(name))
	lastDash := true
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastDash = false
		case r == '-' || r == ' ' || r == '_' || r == '.':
			if !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		s = fmt.Sprintf("detector-%d", time.Now().Unix())
	}
	if len(s) > 64 {
		s = s[:64]
		s = strings.Trim(s, "-")
	}
	return s
}

// userDetectorColumns is the SELECT list scanUserDetector expects.
const userDetectorColumns = `id, name, icon, category, description, ports, paths, url_path,
		       body_contains, title_contains, header_keys, favicon_hashes,
		       confidence, enabled, created_at, updated_at, COALESCE(created_by, 0),
		       body_patterns, title_patterns, header_patterns, cert_names, cert_patterns,
		       base_hash, favicon_icons`

// trimCertNames strips stray whitespace so stored and compiled names
// match what validation checked.
func trimCertNames(in []string) []string {
	if in == nil {
		return nil
	}
	out := make([]string, len(in))
	for i, n := range in {
		out[i] = strings.TrimSpace(n)
	}
	return out
}

// marshalList encodes a list column. A nil slice stores as "[]" so the
// column never holds "null"; a marshal failure is returned, not hidden.
func marshalList(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	if string(b) == "null" {
		return "[]", nil
	}
	return string(b), nil
}

// marshalPatternLists encodes the five 3.2 list columns in column order.
func marshalPatternLists(d *UserDetector) ([5]string, error) {
	var out [5]string
	for i, v := range [][]string{d.BodyPatterns, d.TitlePatterns, d.HeaderPatterns, d.CertNames, d.CertPatterns} {
		str, err := marshalList(v)
		if err != nil {
			return out, fmt.Errorf("encode detector lists: %w", err)
		}
		out[i] = str
	}
	return out, nil
}

// marshalFaviconIcons encodes the pictures of the detector's site icons,
// keeping only those of numbers still in FaviconHashes (a removed site icon
// takes its picture with it). Never "null".
func marshalFaviconIcons(d *UserDetector) (string, error) {
	keep := make(map[int32]string, len(d.FaviconIcons))
	for _, h := range d.FaviconHashes {
		if pic, ok := d.FaviconIcons[h]; ok && pic != "" {
			keep[h] = pic
		}
	}
	d.FaviconIcons = keep
	b, err := json.Marshal(keep)
	if err != nil {
		return "", fmt.Errorf("encode the site icon pictures: %w", err)
	}
	return string(b), nil
}

// DetectorProblem names a stored detector row that could not be read, so
// the admin can see (and delete) it instead of the row vanishing.
type DetectorProblem struct {
	ID string `json:"id"`
	// Name is the detector's name when that much of the row could be read;
	// the page names it by this, never by the id.
	Name   string `json:"name,omitempty"`
	Reason string `json:"reason"`
}

// --- Store methods --------------------------------------------------------

// CreateDetector persists a new user detector. Caller is expected to
// have already populated d.ID, d.CreatedAt, d.UpdatedAt — typically by
// generating the ID from the name and stamping timestamps in the
// handler. Validates before INSERT.
func (s *Store) CreateDetector(d *UserDetector) error {
	if err := ValidateUserDetector(d); err != nil {
		return err
	}
	s.catMu.RLock()
	defer s.catMu.RUnlock()
	if d.Category != "" {
		if err := s.checkCategory(d.Category); err != nil {
			return err
		}
	}
	d.CertNames = trimCertNames(d.CertNames)
	// Cap protection: refuse to create if we're already at the limit.
	// Only counts `user/*` rows — overrides of bundled detectors don't
	// crowd out the admin's quota.
	if !isOverrideID(d.ID) {
		var count int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM user_detectors WHERE id LIKE 'user/%'`).Scan(&count); err != nil {
			return fmt.Errorf("count user_detectors: %w", err)
		}
		if count >= maxUserDetectors {
			return invalidf("user detector cap reached (%d) — delete an existing one before adding more", maxUserDetectors)
		}
	}
	now := d.CreatedAt
	if now == "" {
		now = time.Now().UTC().Format(time.RFC3339)
	}
	d.UpdatedAt = now
	ports, _ := json.Marshal(d.Ports)
	paths, _ := json.Marshal(d.Paths)
	body, _ := json.Marshal(d.BodyContains)
	title, _ := json.Marshal(d.TitleContains)
	headers, _ := json.Marshal(d.HeaderKeys)
	favicons, _ := json.Marshal(d.FaviconHashes)
	lists, err := marshalPatternLists(d)
	if err != nil {
		return err
	}
	icons, err := marshalFaviconIcons(d)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`
		INSERT INTO user_detectors
		(id, name, icon, category, description, ports, paths, url_path,
		 body_contains, title_contains, header_keys, favicon_hashes,
		 confidence, enabled, created_at, updated_at, created_by,
		 body_patterns, title_patterns, header_patterns, cert_names, cert_patterns, base_hash, favicon_icons)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		d.ID, d.Name, d.Icon, d.Category, d.Description,
		string(ports), string(paths), d.URLPath,
		string(body), string(title), string(headers), string(favicons),
		d.Confidence, boolToInt(d.Enabled),
		now, now, nullableInt(d.CreatedBy),
		lists[0], lists[1], lists[2], lists[3], lists[4], d.BaseHash, icons)
	if err != nil {
		return fmt.Errorf("insert user_detector: %w", err)
	}
	return nil
}

// GetDetector loads a single user detector by ID. Returns
// sql.ErrNoRows if not found, and an error naming the reason when the
// stored row is damaged.
func (s *Store) GetDetector(id string) (*UserDetector, error) {
	row := s.db.QueryRow(`
		SELECT `+userDetectorColumns+`
		FROM user_detectors WHERE id = ?
	`, id)
	d, err := scanUserDetector(row.Scan)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		return nil, fmt.Errorf("detector %q is damaged: %w", id, err)
	}
	return d, nil
}

// ListDetectors returns every readable user detector, ordered by name,
// plus a problem for each stored row that could not be read. A damaged
// row never hides the rest of the list and is never dropped silently.
// Use
// LoadUserDetectorsForScan when you want them as ready-to-run Detectors
// (which filters out disabled ones).
func (s *Store) ListDetectors() ([]*UserDetector, []DetectorProblem, error) {
	rows, err := s.db.Query(`
		SELECT ` + userDetectorColumns + `
		FROM user_detectors ORDER BY name COLLATE NOCASE
	`)
	if err != nil {
		return nil, nil, fmt.Errorf("list user_detectors: %w", err)
	}
	defer rows.Close()
	var out []*UserDetector
	var problems []DetectorProblem
	for rows.Next() {
		d, err := scanUserDetector(rows.Scan)
		if err != nil {
			id, name := "(unreadable row)", ""
			if d != nil && d.ID != "" {
				id = d.ID
			}
			if d != nil {
				name = d.Name
			}
			problems = append(problems, DetectorProblem{ID: id, Name: name, Reason: err.Error()})
			continue
		}
		out = append(out, d)
	}
	return out, problems, rows.Err()
}

// UpdateDetector overwrites the editable fields of an existing user
// detector. ID, created_at, and created_by are immutable. Validates
// before UPDATE. Returns sql.ErrNoRows if the ID doesn't exist.
func (s *Store) UpdateDetector(d *UserDetector) error {
	if err := ValidateUserDetector(d); err != nil {
		return err
	}
	s.catMu.RLock()
	defer s.catMu.RUnlock()
	if d.Category != "" {
		if err := s.checkCategory(d.Category); err != nil {
			return err
		}
	}
	d.CertNames = trimCertNames(d.CertNames)
	now := time.Now().UTC().Format(time.RFC3339)
	ports, _ := json.Marshal(d.Ports)
	paths, _ := json.Marshal(d.Paths)
	body, _ := json.Marshal(d.BodyContains)
	title, _ := json.Marshal(d.TitleContains)
	headers, _ := json.Marshal(d.HeaderKeys)
	favicons, _ := json.Marshal(d.FaviconHashes)
	lists, err := marshalPatternLists(d)
	if err != nil {
		return err
	}
	icons, err := marshalFaviconIcons(d)
	if err != nil {
		return err
	}
	res, err := s.db.Exec(`
		UPDATE user_detectors SET
		  name = ?, icon = ?, category = ?, description = ?,
		  ports = ?, paths = ?, url_path = ?,
		  body_contains = ?, title_contains = ?, header_keys = ?,
		  favicon_hashes = ?, confidence = ?, enabled = ?, updated_at = ?,
		  body_patterns = ?, title_patterns = ?, header_patterns = ?,
		  cert_names = ?, cert_patterns = ?, favicon_icons = ?
		WHERE id = ?
	`,
		d.Name, d.Icon, d.Category, d.Description,
		string(ports), string(paths), d.URLPath,
		string(body), string(title), string(headers), string(favicons),
		d.Confidence, boolToInt(d.Enabled), now,
		lists[0], lists[1], lists[2], lists[3], lists[4], icons,
		d.ID)
	if err != nil {
		return fmt.Errorf("update user_detector: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	d.UpdatedAt = now
	return nil
}

// SetBaseHash records which built-in definition an override is based on.
// Called when the admin saves an override or chooses Keep mine.
func (s *Store) SetBaseHash(id, hash string) error {
	res, err := s.db.Exec(`UPDATE user_detectors SET base_hash = ? WHERE id = ?`, hash, id)
	if err != nil {
		return fmt.Errorf("record detector base: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// StampLegacyOverrideBases gives every override row with no recorded
// base the hash of the definition it was made against (base maps id to
// that hash; see Hashes310). An id with no entry stays unstamped, so it
// reports stale. User detectors and already-stamped rows are never
// touched. A failed stamp leaves the row empty (stale) and is returned;
// the next start retries.
func (s *Store) StampLegacyOverrideBases(base map[string]string) error {
	rows, err := s.db.Query(`SELECT id FROM user_detectors WHERE base_hash = '' AND id NOT LIKE 'user/%'`)
	if err != nil {
		return fmt.Errorf("find unstamped overrides: %w", err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close() // #nosec G104 -- read-only query; primary error returned
			return fmt.Errorf("read unstamped override: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close() // #nosec G104 -- read-only query; primary error returned
		return fmt.Errorf("find unstamped overrides: %w", err)
	}
	rows.Close() // #nosec G104 -- read-only query; connection released before the writes below
	var failed []string
	for _, id := range ids {
		h := base[id]
		if h == "" {
			continue
		}
		if _, err := s.db.Exec(`UPDATE user_detectors SET base_hash = ? WHERE id = ? AND base_hash = ''`, h, id); err != nil {
			failed = append(failed, fmt.Sprintf("%s: %v", id, err))
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("could not record the built-in each customised detector is based on (they stay flagged): %s", strings.Join(failed, "; "))
	}
	return nil
}

// DeleteDetector removes a user detector. Existing scan results that
// reference its ID are left intact — they still display correctly,
// they just can't be re-matched if you re-scan.
func (s *Store) DeleteDetector(id string) error {
	res, err := s.db.Exec(`DELETE FROM user_detectors WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete user_detector: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// ResetAllOverrides deletes every override row (i.e. every row whose
// ID doesn't start with `user/`). Returns the number of rows removed.
// User-defined detectors are left untouched.
func (s *Store) ResetAllOverrides() (int, error) {
	res, err := s.db.Exec(`DELETE FROM user_detectors WHERE id NOT LIKE 'user/%'`)
	if err != nil {
		return 0, fmt.Errorf("reset overrides: %w", err)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// LoadUserDetectorsForScan returns the enabled user detectors converted
// to Detectors ready for the probe pipeline, plus human-readable
// warnings. Disabled detectors are skipped at the SQL level so a scan
// never wastes work matching them. A row that cannot be read, decoded or
// compiled is skipped with a warning naming it, and a query failure
// yields a single warning: nothing is dropped silently, so the caller
// must surface the warnings to the user.
func (s *Store) LoadUserDetectorsForScan() (dets []Detector, warnings []string) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	rows, err := s.db.Query(`SELECT ` + userDetectorColumns + ` FROM user_detectors WHERE enabled = 1`)
	if err != nil {
		slog.Warn("discovery: couldn't load your detectors", "component", "discovery", "error", err)
		return nil, []string{"Your detectors weren't used in this scan: HOPS couldn't read them (" + plainerr.Reason(err) + ")."}
	}
	defer rows.Close()
	for rows.Next() {
		d, err := scanUserDetector(rows.Scan)
		if err != nil {
			name := "one of your detectors"
			if d != nil && d.Name != "" {
				name = fmt.Sprintf("Your detector %q", d.Name)
			}
			slog.Warn("discovery: a detector couldn't be read", "component", "discovery", "error", err)
			warnings = append(warnings, capitalizeFirst(name)+" was skipped: HOPS couldn't read it. Fix it in Settings › Discovery › Detectors.")
			continue
		}
		det, err := d.ToDetector()
		if err != nil {
			slog.Warn("discovery: a detector's patterns can't be used", "component", "discovery", "detector", d.ID, "error", err)
			warnings = append(warnings, fmt.Sprintf("Your detector %q was skipped: one of its patterns can't be used. Fix it in Settings › Discovery › Detectors.", d.Name))
			continue
		}
		dets = append(dets, det)
	}
	if err := rows.Err(); err != nil {
		slog.Warn("discovery: couldn't load all your detectors", "component", "discovery", "error", err)
		warnings = append(warnings, "Some of your detectors weren't used in this scan: HOPS couldn't read them all ("+plainerr.Reason(err)+").")
	}
	return dets, warnings
}

// capitalizeFirst upper-cases a warning's first letter.
func capitalizeFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// scanUserDetector decodes one row into a UserDetector. Takes the row's
// Scan method as a callback so it can be used for both QueryRow and
// rows.Next() loops. On a JSON decode failure it returns the partly
// filled detector (ID set) together with the error so callers can name it.
func scanUserDetector(scan func(dest ...any) error) (*UserDetector, error) {
	var (
		d                                                                   UserDetector
		portsRaw, pathsRaw, bodyRaw, titleRaw, headersRaw, faviconHashesRaw string
		bodyPatRaw, titlePatRaw, headerPatRaw, certNamesRaw, certPatRaw     string
		faviconIconsRaw                                                     string
		enabled                                                             int
	)
	if err := scan(
		&d.ID, &d.Name, &d.Icon, &d.Category, &d.Description,
		&portsRaw, &pathsRaw, &d.URLPath,
		&bodyRaw, &titleRaw, &headersRaw, &faviconHashesRaw,
		&d.Confidence, &enabled,
		&d.CreatedAt, &d.UpdatedAt, &d.CreatedBy,
		&bodyPatRaw, &titlePatRaw, &headerPatRaw, &certNamesRaw, &certPatRaw,
		&d.BaseHash, &faviconIconsRaw,
	); err != nil {
		return &d, err
	}
	for _, f := range []struct {
		col  string
		raw  string
		dest any
	}{
		{"ports", portsRaw, &d.Ports}, {"paths", pathsRaw, &d.Paths},
		{"body_contains", bodyRaw, &d.BodyContains}, {"title_contains", titleRaw, &d.TitleContains},
		{"header_keys", headersRaw, &d.HeaderKeys}, {"favicon_hashes", faviconHashesRaw, &d.FaviconHashes},
		{"body_patterns", bodyPatRaw, &d.BodyPatterns}, {"title_patterns", titlePatRaw, &d.TitlePatterns},
		{"header_patterns", headerPatRaw, &d.HeaderPatterns}, {"cert_names", certNamesRaw, &d.CertNames},
		{"cert_patterns", certPatRaw, &d.CertPatterns}, {"favicon_icons", faviconIconsRaw, &d.FaviconIcons},
	} {
		if err := json.Unmarshal([]byte(f.raw), f.dest); err != nil {
			return &d, fmt.Errorf("column %s is not valid JSON: %w", f.col, err)
		}
	}
	d.Enabled = enabled != 0
	return &d, nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
