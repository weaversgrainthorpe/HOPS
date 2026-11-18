package discovery

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Your own discovery categories (Settings › Discovery › Detectors, "Your
// categories"), stored in discovery_categories beside the built-in ones in
// categories.go. The rules match the Icons and Backgrounds categories:
//   - a name is unique ignoring case, and can't be a built-in's display name;
//   - built-ins are locked (no rename, no new icon, no delete);
//   - a category in use is deleted only when the caller says where its uses
//     go (moveTo); then every detector, fingerprint and scan result in it
//     moves there in one transaction. Never silently.

// MaxCategories bounds your own categories.
const MaxCategories = 200

var (
	ErrCategoryNotFound = errors.New("That category no longer exists. Reload the page.")
	ErrCategoryBuiltin  = errors.New("Built-in categories can't be renamed, given another icon or deleted.")
	ErrCategoryLimit    = fmt.Errorf("You have %d categories, the most HOPS keeps. Delete one first.", MaxCategories)
)

// CategoryNameError: the name can't be used (taken, a built-in's name).
type CategoryNameError struct{ Reason string }

func (e *CategoryNameError) Error() string { return e.Reason }

// CategoryUses is how many detectors, icon fingerprints and scan results use
// a category. Results counts every scan's results (what a delete moves);
// LatestResults only the newest scan's (what the page shows).
type CategoryUses struct {
	Detectors     int `json:"detectors"`
	Fingerprints  int `json:"fingerprints"`
	Results       int `json:"results"`
	LatestResults int `json:"latestResults"`
}

// Total is every use a delete would have to move.
func (u CategoryUses) Total() int { return u.Detectors + u.Fingerprints + u.Results }

// CategoryInUseError: the category is used, and no moveTo was given.
type CategoryInUseError struct {
	Name string
	Uses CategoryUses
}

func (e *CategoryInUseError) Error() string {
	return fmt.Sprintf("%q is used by %s. Choose where they go, then delete it.", e.Name, DescribeUses(e.Uses))
}

// DescribeUses: "2 detectors, 1 icon fingerprint and 3 scan results" (only the non-zero ones).
func DescribeUses(u CategoryUses) string {
	var parts []string
	add := func(n int, one, many string) {
		if n == 1 {
			parts = append(parts, "1 "+one)
		} else if n > 1 {
			parts = append(parts, fmt.Sprintf("%d %s", n, many))
		}
	}
	add(u.Detectors, "detector", "detectors")
	add(u.Fingerprints, "icon fingerprint", "icon fingerprints")
	add(u.Results, "scan result", "scan results")
	switch len(parts) {
	case 0:
		return "nothing"
	case 1:
		return parts[0]
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}

// UserCategoryIcon is the one icon every category of your own shows (owner ruling, Task 74): as Your icon
// categories and Your background categories, a Discovery category of your own has no icon to choose. A
// stored icon (from before) is kept in the row but no longer shown. Built-in categories keep their own.
const UserCategoryIcon = "mdi:folder"

// userCategories reads your own categories, by name ignoring case.
func (s *Store) userCategories(q interface {
	Query(string, ...any) (*sql.Rows, error)
}) ([]CategoryInfo, error) {
	rows, err := q.Query(`SELECT slug, name, icon, created_at FROM discovery_categories`)
	if err != nil {
		return nil, fmt.Errorf("read your categories: %w", err)
	}
	defer rows.Close()
	var out []CategoryInfo
	for rows.Next() {
		var c CategoryInfo
		var created sql.NullString
		if err := rows.Scan(&c.Slug, &c.DisplayName, &c.Icon, &created); err != nil {
			return nil, fmt.Errorf("read your categories: %w", err)
		}
		c.CreatedAt = created.String
		c.Icon = UserCategoryIcon
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read your categories: %w", err)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].DisplayName), strings.ToLower(out[j].DisplayName)
		if a != b {
			return a < b
		}
		return out[i].Slug < out[j].Slug
	})
	return out, nil
}

// Categories is the merged list: the built-ins (locked), then yours by name.
func (s *Store) Categories() ([]CategoryInfo, error) {
	mine, err := s.userCategories(s.db)
	if err != nil {
		return nil, err
	}
	return append(BuiltinCategories(), mine...), nil
}

// CategoryKnown: slug is a built-in category or one of yours.
func (s *Store) CategoryKnown(slug string) (bool, error) {
	if IsBuiltinCategory(slug) {
		return true, nil
	}
	if slug == "" {
		return false, nil
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM discovery_categories WHERE slug = ?`, slug).Scan(&n); err != nil {
		return false, fmt.Errorf("read your categories: %w", err)
	}
	return n > 0, nil
}

// checkCategory is the save-time check for a detector's, fingerprint's or
// result's category: a ValidationError naming it when it isn't known.
func (s *Store) checkCategory(slug string) error {
	ok, err := s.CategoryKnown(slug)
	if err != nil {
		return err
	}
	if !ok {
		return invalidf("unknown category %q (it may have been deleted; reload the page)", slug)
	}
	return nil
}

// ResolveCategory gives the category a stored slug files under, from the
// merged list: itself when known, else Other with a note saying why. A
// stored slug is never rewritten here: the note is shown on the row.
func ResolveCategory(slug string, list []CategoryInfo) (CategoryInfo, string) {
	if slug == "" {
		slug = CategoryOther
	}
	for _, c := range list {
		if c.Slug == slug {
			return c, ""
		}
	}
	return BuiltinCategoryInfo(CategoryOther), CategoryNote(slug)
}

// CategoryNote is the note on a row whose category no longer exists.
func CategoryNote(slug string) string {
	// Names nothing: the slug is an id the user never saw.
	return "Its category no longer exists, so it is in Other. Choose another to keep it."
}

// categoryNameProblem: why name can't be used by the category exceptSlug
// ("" for a new one), checked against the built-ins and yours.
func categoryNameProblem(mine []CategoryInfo, name, exceptSlug string) error {
	for _, c := range categoryCatalogue {
		if strings.EqualFold(c.DisplayName, name) {
			return &CategoryNameError{Reason: fmt.Sprintf("%q is the name of a built-in category. Choose another name.", c.DisplayName)}
		}
	}
	for _, c := range mine {
		if c.Slug != exceptSlug && strings.EqualFold(strings.TrimSpace(c.DisplayName), name) {
			return &CategoryNameError{Reason: fmt.Sprintf("There is already a category called %q.", c.DisplayName)}
		}
	}
	return nil
}

// CleanCategoryName trims a name and checks its shape: 1–100 characters,
// valid text, no control characters.
func CleanCategoryName(name string) (string, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return "", &CategoryNameError{Reason: "The category name can't be empty."}
	case !utf8.ValidString(name):
		return "", &CategoryNameError{Reason: "The category name is not valid text."}
	case len([]rune(name)) > 100:
		return "", &CategoryNameError{Reason: "The category name is too long (at most 100 characters)."}
	}
	for _, c := range name {
		if unicode.IsControl(c) {
			return "", &CategoryNameError{Reason: "The category name can't contain control characters."}
		}
	}
	return name, nil
}

// categorySlugFor makes a stable slug from a name: lower-case letters,
// digits and dashes, never a built-in's slug or one already taken.
func categorySlugFor(name string, taken func(string) bool) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		if b.Len() >= 48 {
			break
		}
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			dash = false
		case b.Len() > 0 && !dash:
			b.WriteByte('-')
			dash = true
		}
	}
	base := strings.Trim(b.String(), "-")
	if base == "" {
		base = "category"
	}
	slug := base
	for i := 2; IsBuiltinCategory(slug) || taken(slug); i++ {
		slug = fmt.Sprintf("%s-%d", base, i)
	}
	return slug
}

// CreateCategory adds one of your categories; icon is checked by the caller.
func (s *Store) CreateCategory(name, icon string) (CategoryInfo, error) {
	if icon == "" {
		icon = UserCategoryIcon
	}
	name, err := CleanCategoryName(name)
	if err != nil {
		return CategoryInfo{}, err
	}
	s.catMu.Lock()
	defer s.catMu.Unlock()
	mine, err := s.userCategories(s.db)
	if err != nil {
		return CategoryInfo{}, err
	}
	if len(mine) >= MaxCategories {
		return CategoryInfo{}, ErrCategoryLimit
	}
	if err := categoryNameProblem(mine, name, ""); err != nil {
		return CategoryInfo{}, err
	}
	slugs := map[string]bool{}
	for _, c := range mine {
		slugs[c.Slug] = true
	}
	c := CategoryInfo{
		Slug:        categorySlugFor(name, func(s string) bool { return slugs[s] }),
		DisplayName: name,
		Icon:        icon,
		CreatedAt:   time.Now().UTC().Format(time.RFC3339),
	}
	if _, err := s.db.Exec(`INSERT INTO discovery_categories (slug, name, icon, created_at) VALUES (?, ?, ?, ?)`,
		c.Slug, c.DisplayName, c.Icon, c.CreatedAt); err != nil {
		return CategoryInfo{}, fmt.Errorf("add the category: %w", err)
	}
	c.Icon = UserCategoryIcon
	return c, nil
}

// UpdateCategory renames one of your categories and/or gives it another
// icon (nil leaves that field as it is).
func (s *Store) UpdateCategory(slug string, name, icon *string) (CategoryInfo, error) {
	if IsBuiltinCategory(slug) {
		return CategoryInfo{}, ErrCategoryBuiltin
	}
	s.catMu.Lock()
	defer s.catMu.Unlock()
	mine, err := s.userCategories(s.db)
	if err != nil {
		return CategoryInfo{}, err
	}
	var cur *CategoryInfo
	for i := range mine {
		if mine[i].Slug == slug {
			cur = &mine[i]
		}
	}
	if cur == nil {
		return CategoryInfo{}, ErrCategoryNotFound
	}
	if name != nil {
		n, err := CleanCategoryName(*name)
		if err != nil {
			return CategoryInfo{}, err
		}
		if err := categoryNameProblem(mine, n, slug); err != nil {
			return CategoryInfo{}, err
		}
		cur.DisplayName = n
	}
	// The stored icon changes only when one is sent (an old client); it is never shown (UserCategoryIcon).
	q, args := `UPDATE discovery_categories SET name = ? WHERE slug = ?`, []any{cur.DisplayName, slug}
	if icon != nil {
		q, args = `UPDATE discovery_categories SET name = ?, icon = ? WHERE slug = ?`, []any{cur.DisplayName, *icon, slug}
	}
	res, err := s.db.Exec(q, args...)
	if err != nil {
		return CategoryInfo{}, fmt.Errorf("save the category: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return CategoryInfo{}, ErrCategoryNotFound
	}
	return *cur, nil
}

// CategoryUsage counts the uses of every category: stored detectors (your
// own and changed built-ins) plus the built-in detectors given (builtinDets,
// slug -> count, from the registry, for those not changed), fingerprints
// (built-in and yours) and scan results.
func (s *Store) CategoryUsage(builtinDets map[string]int) (map[string]CategoryUses, error) {
	out := map[string]CategoryUses{}
	bump := func(slug string, f func(*CategoryUses)) {
		u := out[slug]
		f(&u)
		out[slug] = u
	}
	for slug, n := range builtinDets {
		bump(slug, func(u *CategoryUses) { u.Detectors += n })
	}
	count := func(query string, add func(*CategoryUses, int)) error {
		rows, err := s.db.Query(query)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var slug string
			var n int
			if err := rows.Scan(&slug, &n); err != nil {
				return err
			}
			bump(slug, func(u *CategoryUses) { add(u, n) })
		}
		return rows.Err()
	}
	if err := count(`SELECT category, COUNT(*) FROM user_detectors GROUP BY category`,
		func(u *CategoryUses, n int) { u.Detectors += n }); err != nil {
		return nil, fmt.Errorf("count the detectors: %w", err)
	}
	fps, err := s.ListFingerprints()
	if err != nil {
		return nil, err
	}
	for _, f := range fps {
		bump(orOther(f.Category), func(u *CategoryUses) { u.Fingerprints++ })
	}
	if err := count(`SELECT category, COUNT(*) FROM scan_results GROUP BY category`,
		func(u *CategoryUses, n int) { u.Results += n }); err != nil {
		return nil, fmt.Errorf("count the scan results: %w", err)
	}
	if err := count(`SELECT category, COUNT(*) FROM scan_results
		WHERE scan_id = (SELECT id FROM scans ORDER BY created_at DESC, rowid DESC LIMIT 1) GROUP BY category`,
		func(u *CategoryUses, n int) { u.LatestResults += n }); err != nil {
		return nil, fmt.Errorf("count the latest scan's results: %w", err)
	}
	return out, nil
}

// DeleteCategory deletes one of your categories. When anything uses it,
// moveTo must name another known category: every detector, icon fingerprint
// and scan result in it moves there, in the same transaction as the delete
// (all or nothing). Without moveTo a used category is refused
// (CategoryInUseError). Returns what was moved.
func (s *Store) DeleteCategory(slug, moveTo string) (CategoryUses, error) {
	if IsBuiltinCategory(slug) {
		return CategoryUses{}, ErrCategoryBuiltin
	}
	s.catMu.Lock()
	defer s.catMu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return CategoryUses{}, fmt.Errorf("delete the category: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit
	var name string
	if err := tx.QueryRow(`SELECT name FROM discovery_categories WHERE slug = ?`, slug).Scan(&name); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return CategoryUses{}, ErrCategoryNotFound
		}
		return CategoryUses{}, fmt.Errorf("delete the category: %w", err)
	}
	var uses CategoryUses
	for _, q := range []struct {
		sql string
		n   *int
	}{
		{`SELECT COUNT(*) FROM user_detectors WHERE category = ?`, &uses.Detectors},
		{`SELECT COUNT(*) FROM favicon_fingerprints WHERE category = ?`, &uses.Fingerprints},
		{`SELECT COUNT(*) FROM scan_results WHERE category = ?`, &uses.Results},
	} {
		if err := tx.QueryRow(q.sql, slug).Scan(q.n); err != nil {
			return CategoryUses{}, fmt.Errorf("count the category's uses: %w", err)
		}
	}
	if uses.Total() > 0 {
		if moveTo == "" {
			return CategoryUses{}, &CategoryInUseError{Name: name, Uses: uses}
		}
		if moveTo == slug {
			return CategoryUses{}, invalid("Choose another category for its uses: not the one being deleted.")
		}
		known := IsBuiltinCategory(moveTo)
		if !known {
			var n int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM discovery_categories WHERE slug = ?`, moveTo).Scan(&n); err != nil {
				return CategoryUses{}, fmt.Errorf("delete the category: %w", err)
			}
			known = n > 0
		}
		if !known {
			return CategoryUses{}, invalid("The category chosen for its uses no longer exists. Reload the page and choose another.")
		}
		for _, t := range []string{"user_detectors", "favicon_fingerprints", "scan_results"} {
			if _, err := tx.Exec(`UPDATE `+t+` SET category = ? WHERE category = ?`, moveTo, slug); err != nil {
				return CategoryUses{}, fmt.Errorf("move the category's uses (%s): %w", t, err)
			}
		}
	}
	if _, err := tx.Exec(`DELETE FROM discovery_categories WHERE slug = ?`, slug); err != nil {
		return CategoryUses{}, fmt.Errorf("delete the category: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return CategoryUses{}, fmt.Errorf("delete the category: %w", err)
	}
	return uses, nil
}
