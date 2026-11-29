package store

import (
	"encoding/json"
	"encoding/pem"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// The old lists → the new ones: icon categories, icons, Discovery's categories, detectors, helpers, the
// one-time records and the notices (design §2.4, §2.9, §2.11, §2.12, §5.2 step 3).
//
//   - A built-in is read from HOPS (ruling "built-ins read from HOPS"): an old copy of a built-in becomes
//     nothing when it is exactly as some release seeded it (releasedIconSeeds, releasedIconCategorySeeds,
//     and for app icons today's "untouched" test, database.AppIconUntouched); when the admin had changed
//     it, a thin row holds the changes (decision 2), listed as kept. Built-ins keep HOPS's order.
//   - Yours become rows of yours. An icon of yours whose picture is a file is handed on (YourIconPictures)
//     to phase 2.3, which reads the data folder and brings it in through the one door.
//   - A detector of yours, or a built-in you changed, is stored whole (decision 9), a changed built-in with
//     the fingerprint of the built-in it was made from (3.2 builds kept it; older ones are given 3.1.0's, as
//     today's StampLegacyOverrideBases does), so "out of date" shows when the built-in has changed since.

// pemOf is one certificate's PEM text.
func pemOf(der []byte) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

// iconPointer is an old icon text as a pointer: a set icon's or an app icon's key HOPS has, or "" (with ok
// false) when HOPS can't use it.
// Old data names an icon as an Iconify key ("mdi:server"), a packaged Dashboard Icons picture
// ("/api/icons/dashboard/plex.svg") or a bare packaged name ("plex", as detectors do: discovery.RouteTileIcon).
// A picture of yours ("/icons/<file>") isn't a built-in: yourPicture says so, and the caller hands it on.
func iconPointer(s string) (string, bool, error) {
	s = strings.TrimSpace(s)
	if f, ok := strings.CutPrefix(s, "/api/icons/dashboard/"); ok {
		s = appPrefix + strings.TrimSuffix(f, path.Ext(f))
	} else if s != "" && !strings.ContainsAny(s, ":/\\ ") {
		s = appPrefix + strings.ToLower(s)
	}
	if !isIconKey(s) {
		return "", false, nil
	}
	_, known, err := BuiltInIcon(s)
	if err != nil {
		return "", false, failure(convertFailed, "reading HOPS's built-in icons for "+trunc(s), err)
	}
	return s, known, nil
}

// yourPicture: an old icon text naming a picture of yours in the old icons folder.
func yourPicture(s string) bool {
	s = strings.TrimSpace(s)
	return strings.HasPrefix(s, "/icons/") && discovery.IsServedIconPath(s)
}

// handOn records that row id of table points at a picture of yours, for phase 2.3 to point it at the icon once
// that picture is brought in (until then it shows HOPS's generic icon).
func (c *oldConv) handOn(table string, id int64, address string) {
	c.out.PictureUses = append(c.out.PictureUses, OldPictureUse{Table: table, RowID: id, Address: strings.TrimSpace(address)})
}

// wasSeeded: v is one of the values releases seeded.
func wasSeeded(values []string, v string) bool { return contains(values, v) }

// ---- icon categories ------------------------------------------------------------------------------

func (c *oldConv) iconCategories() error {
	rows := c.d.rows["icon_categories"]
	sort.SliceStable(rows, func(i, j int) bool {
		a, _ := rows[i].integer("order_num")
		b, _ := rows[j].integer("order_num")
		return a < b
	})
	pos := 0
	for _, r := range rows {
		id, name, icon := r.text("id"), strings.TrimSpace(r.text("name")), strings.TrimSpace(r.text("icon"))
		if r.yes("is_preset") {
			if b, ok := BuiltInCategory(IconCategories, id); ok {
				if err := c.builtInCategory(IconCategories, id, b, name, icon, releasedIconCategorySeeds[id]); err != nil {
					return err
				}
				c.out.IconCategories[id] = id
				continue
			}
			// A built-in this HOPS doesn't have: kept as one of yours, so nothing in it is lost.
			c.note(Change{Kind: ChangeEntryFixed, Field: "icon_categories", Old: name, Reason: reasonBuiltInNowYours})
		}
		ref, err := c.yourCategory(IconCategories, "icon_categories", name, icon, pos)
		if err != nil {
			return err
		}
		if ref != "" {
			c.out.IconCategories[id] = ref
			pos++
		}
	}
	return nil
}

// builtInCategory keeps a built-in category's changes (a name, an icon) on its thin row, when the admin
// changed it from what a release seeded.
func (c *oldConv) builtInCategory(list, key string, b BuiltInCat, name, icon string, seed releasedSeed) error {
	nameChanged := name != "" && name != b.Name && !wasSeeded(seed.names, name)
	iconChanged := icon != "" && icon != b.Icon && !wasSeeded(seed.icons, icon)
	if !nameChanged && !iconChanged {
		return nil
	}
	id, ok, err := resolveCategory(c.ctx, c.q, list, key)
	if err != nil || !ok {
		return writeFailed("adding the built-in category "+trunc(key), err)
	}
	if nameChanged {
		if _, err := c.q.ExecContext(c.ctx, `UPDATE `+list+` SET name = ? WHERE id = ?`, name, id); err != nil {
			return writeFailed("keeping the built-in category's name", err)
		}
	}
	if iconChanged && yourPicture(icon) {
		c.handOn(list, id, icon)
	} else if iconChanged {
		ptr, known, err := iconPointer(icon)
		if err != nil {
			return err
		}
		if !known {
			c.note(Change{Kind: ChangeEntryFixed, Field: list, Old: name, Reason: reasonIconUnknown, New: icon})
		} else if err := c.setCategoryIcon(list, id, ptr); err != nil {
			return err
		}
	}
	c.note(Change{Kind: ChangeBuiltInKept, Field: list, Old: b.Name, New: name})
	return nil
}

func (c *oldConv) setCategoryIcon(list string, id int64, ptr string) error {
	choice, iconID, err := categoryIcon(c.ctx, c.q, ptr)
	if err != nil {
		return err
	}
	if _, err := c.q.ExecContext(c.ctx, `UPDATE `+list+` SET icon_choice = ?, icon_id = ? WHERE id = ?`, choice, iconID, id); err != nil {
		return writeFailed("keeping the category's icon", err)
	}
	return nil
}

// yourCategory adds a category of yours at pos, with its icon (one HOPS can't use is dropped, listed), and
// answers its pointer ("" when it can't be kept: listed).
func (c *oldConv) yourCategory(list, field, name, icon string, pos int) (string, error) {
	if name == "" {
		c.note(Change{Kind: ChangeEntryDropped, Field: field, Reason: reasonNoName})
		return "", nil
	}
	if r := []rune(name); len(r) > 100 {
		name = string(r[:100])
		c.note(Change{Kind: ChangeEntryFixed, Field: field, Old: name, Reason: reasonNameShortened})
	}
	res, err := c.q.ExecContext(c.ctx, `INSERT INTO `+list+` (name, position) VALUES (?, ?)`, name, pos)
	if err != nil {
		return "", writeFailed("adding the category "+trunc(name), err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return "", writeFailed("reading the new category's number", err)
	}
	if yourPicture(icon) {
		c.handOn(list, id, icon)
	} else if icon != "" {
		ptr, known, err := iconPointer(icon)
		if err != nil {
			return "", err
		}
		if !known {
			c.note(Change{Kind: ChangeEntryFixed, Field: field, Old: name, Reason: reasonIconUnknown, New: icon})
		} else if err := c.setCategoryIcon(list, id, ptr); err != nil {
			return "", err
		}
	}
	return YoursRef(id), nil
}

// categoryOf is an old icon category id as a pointer now ("" for none: HOPS's own category).
func (c *oldConv) categoryOf(old string) string { return c.out.IconCategories[old] }

// ---- icons ------------------------------------------------------------------------------------------

func (c *oldConv) icons() error {
	for _, r := range c.d.rows["icons"] {
		id, name := r.text("id"), strings.TrimSpace(r.text("name"))
		icon, colour, img := strings.TrimSpace(r.text("icon")), strings.TrimSpace(r.text("color")), strings.TrimSpace(r.text("image_url"))
		cat := r.text("category_id")
		switch {
		case !r.yes("is_preset") && img != "":
			c.out.YourIconPictures = append(c.out.YourIconPictures, OldIconPicture{OldID: id, Name: name,
				Category: c.categoryOf(cat), Address: img, Colour: colour})
		case r.yes("is_preset") && img != "":
			if err := c.presetAppIcon(r, id, name, icon, colour, img, cat); err != nil {
				return err
			}
		case r.yes("is_preset"):
			seed, known := releasedIconSeeds[id]
			if known && wasSeeded(seed.names, name) && wasSeeded(seed.icons, icon) && cat == seed.category && colour == "" {
				continue // exactly as a release seeded it
			}
			if err := c.thinIcon(icon, name, cat, colour); err != nil {
				return err
			}
		default:
			if err := c.thinIcon(icon, name, cat, colour); err != nil {
				return err
			}
		}
	}
	return nil
}

// presetAppIcon: an old copy of an app icon HOPS ships. Untouched, it is nothing (HOPS reads it); changed,
// its changes go on its thin row.
func (c *oldConv) presetAppIcon(r oldRow, id, name, icon, colour, img, cat string) error {
	file, isApp, untouched, err := database.AppIconUntouched(database.OldAppIconRow{ID: id, Name: r.text("name"),
		Icon: r.text("icon"), Category: cat, Color: r.text("color"), ImageURL: img, Preset: true})
	if err != nil {
		return failure(convertFailed, "reading HOPS's built-in app icons", err)
	}
	if untouched {
		return nil
	}
	if !isApp {
		// An app icon this HOPS no longer ships: its copy goes (a tile that used it is listed by the document's
		// conversion, ChangeBuiltInMissing). Only a colour the admin gave it is a change of theirs to say.
		if file != "" && colour != "" {
			c.note(Change{Kind: ChangeEntryDropped, Field: "icons", Old: name, Reason: reasonBuiltInGone})
		}
		return nil
	}
	return c.keepIconChanges(appPrefix+file, name, cat, colour)
}

// thinIcon: an old entry that names a set icon (a built-in copy the admin changed, or one of yours with no
// picture of its own): a thin row with its name, category and colour.
func (c *oldConv) thinIcon(icon, name, cat, colour string) error {
	key, known, err := iconPointer(icon)
	if err != nil {
		return err
	}
	if !known {
		c.note(Change{Kind: ChangeEntryDropped, Field: "icons", Old: name, New: icon, Reason: reasonIconUnknown})
		return nil
	}
	return c.keepIconChanges(key, name, cat, colour)
}

// keepIconChanges puts an entry's name, category and colour on the built-in key's thin row: only what
// differs from HOPS's own. A second old entry for the same built-in is merged into the first (listed).
func (c *oldConv) keepIconChanges(key, name, cat, colour string) error {
	b, _, err := BuiltInIcon(key)
	if err != nil {
		return failure(convertFailed, "reading HOPS's built-in icons for "+trunc(key), err)
	}
	if first, dup := c.iconRows[key]; dup {
		c.note(Change{Kind: ChangeEntryMerged, Field: "icons", Old: name, New: first})
		return nil
	}
	var setName, setCat, setColour any
	if name != "" && name != b.Name {
		setName = name
	}
	if ptr := c.categoryOf(cat); ptr != "" && ptr != b.Category {
		catID, ok, err := resolveCategory(c.ctx, c.q, IconCategories, ptr)
		if err != nil {
			return writeFailed("finding the icon's category", err)
		}
		if ok {
			setCat = catID
		}
	}
	if colour != "" {
		n := strings.ToLower(colour)
		if isColour(n) {
			setColour = n
		} else {
			c.note(Change{Kind: ChangeEntryFixed, Field: "icons", Old: name, Reason: reasonColourUnreadable})
		}
	}
	if setName == nil && setCat == nil && setColour == nil {
		return nil // nothing differs from HOPS's own
	}
	id, ok, err := resolvePicture(c.ctx, c.q, c.now, "icons", key)
	if err != nil || !ok {
		return writeFailed("adding the built-in icon "+trunc(key), err)
	}
	if _, err := c.q.ExecContext(c.ctx, `UPDATE icons SET name = ?, category_id = ?, colour = ? WHERE id = ?`,
		setName, setCat, setColour, id); err != nil {
		return writeFailed("keeping the icon's changes", err)
	}
	c.iconRows[key] = name
	c.note(Change{Kind: ChangeBuiltInKept, Field: "icons", Old: b.Name, New: name})
	return nil
}

// ---- Discovery's categories (3.2 builds) ------------------------------------------------------------

func (c *oldConv) discoveryCategories() error {
	rows := c.d.rows["discovery_categories"]
	sort.SliceStable(rows, func(i, j int) bool {
		return strings.ToLower(rows[i].text("name")) < strings.ToLower(rows[j].text("name"))
	})
	for i, r := range rows {
		slug := r.text("slug")
		if _, builtIn := BuiltInCategory(DiscoveryCategories, slug); builtIn {
			c.discoveryCats[slug] = slug // built-ins are locked: there is nothing of yours to keep
			continue
		}
		ref, err := c.yourCategory(DiscoveryCategories, "discovery_categories", strings.TrimSpace(r.text("name")),
			strings.TrimSpace(r.text("icon")), i)
		if err != nil {
			return err
		}
		c.discoveryCats[slug] = ref
	}
	return nil
}

// ---- detectors ------------------------------------------------------------------------------------

// detectorLists: each old JSON list column → its rule kind.
var detectorLists = []struct{ col, kind string }{
	{"paths", "path"}, {"body_contains", "body-contains"}, {"title_contains", "title-contains"},
	{"header_keys", "header-key"}, {"body_patterns", "body-pattern"}, {"title_patterns", "title-pattern"},
	{"header_patterns", "header-pattern"}, {"cert_names", "cert-name"}, {"cert_patterns", "cert-pattern"},
}

func (c *oldConv) detectors() error {
	rows := c.d.rows["user_detectors"]
	if len(rows) == 0 {
		return nil
	}
	legacy, err := discovery.Hashes310()
	if err != nil {
		return failure(convertFailed, "reading HOPS 3.1.0's built-in detectors", err)
	}
	yours := 0
	for _, r := range rows {
		oldID := r.text("id")
		name := strings.TrimSpace(r.text("name"))
		_, isYours := strings.CutPrefix(oldID, "user/")
		d, ok := c.detector(r, name)
		if !ok {
			continue
		}
		created, updated := c.moment(r.text("created_at")), c.moment(r.text("updated_at"))
		var id int64
		if isYours {
			if yours >= maxDetectorsOfYours {
				c.note(Change{Kind: ChangeEntryDropped, Field: "user_detectors", Old: name, Reason: reasonTooMany})
				continue
			}
			yours++
			res, err := c.q.ExecContext(c.ctx, `INSERT INTO detectors (changed, name, confidence, created_at, updated_at)
VALUES (1, ?, ?, ?, ?)`, d.Name, d.Confidence, created, updated)
			if err != nil {
				return writeFailed("adding the detector "+trunc(name), err)
			}
			if id, err = res.LastInsertId(); err != nil {
				return writeFailed("reading the new detector's number", err)
			}
			if err := writeDefinition(c.ctx, c.q, id, d, "", updated); err != nil {
				return err
			}
		} else if ns, rest, ok := strings.Cut(oldID, "/"); !ok || ns == "" || rest == "" {
			c.note(Change{Kind: ChangeEntryDropped, Field: "user_detectors", Old: name, Reason: reasonUnreadable})
			continue
		} else {
			base := r.text("base_hash")
			if base == "" {
				base = legacy[oldID] // as today's StampLegacyOverrideBases
			}
			if !isFingerprint(base) {
				// No record of the built-in it was made from (today such a row stays unstamped and shows out of
				// date): a fingerprint no detector has, so it shows out of date the same way; said.
				base = unknownBase
				c.note(Change{Kind: ChangeEntryFixed, Field: "user_detectors", Old: name, Reason: reasonBaseUnknown})
			}
			res, err := c.q.ExecContext(c.ctx, `INSERT INTO detectors (builtin_key, changed, name, confidence,
  based_on_fingerprint, created_at, updated_at) VALUES (?, 1, ?, ?, ?, ?, ?)`, oldID, d.Name, d.Confidence, base, created, updated)
			if err != nil {
				return writeFailed("adding your copy of the built-in detector "+trunc(oldID), err)
			}
			if id, err = res.LastInsertId(); err != nil {
				return writeFailed("reading the new detector's number", err)
			}
			if err := writeDefinition(c.ctx, c.q, id, d, base, updated); err != nil {
				return err
			}
			if _, known := builtInDetectorFingerprint(oldID); !known {
				c.note(Change{Kind: ChangeEntryFixed, Field: "user_detectors", Old: name, Reason: reasonBuiltInGone})
			}
		}
		if _, err := c.q.ExecContext(c.ctx, `UPDATE detectors SET created_at = ?, updated_at = ? WHERE id = ?`, created, updated, id); err != nil {
			return writeFailed("keeping the detector's dates", err)
		}
		if icon := r.text("icon"); yourPicture(icon) {
			c.handOn("detectors", id, icon)
		}
	}
	return nil
}

// detector is an old row as a definition; false when it can't be kept (listed). A value HOPS can't use is
// left out (listed).
func (c *oldConv) detector(r oldRow, name string) (Detector, bool) {
	fix := func(reason string, v any) {
		c.note(Change{Kind: ChangeEntryFixed, Field: "user_detectors", Old: name, Reason: reason, New: v})
	}
	if name == "" {
		c.note(Change{Kind: ChangeEntryDropped, Field: "user_detectors", Old: r.text("id"), Reason: reasonNoName})
		return Detector{}, false
	}
	d := Detector{Name: name, Description: strings.TrimSpace(r.text("description")), URLPath: strings.TrimSpace(r.text("url_path")),
		Enabled: r.yes("enabled"), Rules: map[string][]string{}}
	d.Confidence = strings.ToLower(strings.TrimSpace(r.text("confidence")))
	if !contains(Confidences, d.Confidence) {
		fix(reasonConfidence, r.text("confidence"))
		d.Confidence = discovery.ConfidenceMedium
	}
	if icon := strings.TrimSpace(r.text("icon")); icon != "" && !yourPicture(icon) {
		ptr, known, err := iconPointer(icon)
		if err != nil || !known {
			fix(reasonIconUnknown, icon)
		} else {
			d.Icon = ptr
		}
	}
	switch slug := strings.TrimSpace(r.text("category")); {
	case slug == "" || slug == discovery.CategoryOther:
	case c.discoveryCats[slug] != "":
		d.Category = c.discoveryCats[slug]
	default:
		if _, builtIn := BuiltInCategory(DiscoveryCategories, slug); builtIn {
			d.Category = slug
		} else {
			fix(reasonCategoryUnknown, slug)
		}
	}
	var ports []int
	if raw := strings.TrimSpace(r.text("ports")); raw != "" {
		var list []json.Number
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&list); err != nil {
			c.note(Change{Kind: ChangeEntryDropped, Field: "user_detectors", Old: name, Reason: reasonUnreadable})
			return Detector{}, false
		}
		seen := map[int]bool{}
		for _, n := range list {
			p, err := strconv.Atoi(n.String())
			if err != nil || p < 1 || p > 65535 || seen[p] {
				fix(reasonBadPort, n.String())
				continue
			}
			seen[p] = true
			ports = append(ports, p)
		}
	}
	d.Ports = ports
	for _, l := range detectorLists {
		raw := strings.TrimSpace(r.text(l.col))
		if raw == "" {
			continue
		}
		var list []string
		if err := json.Unmarshal([]byte(raw), &list); err != nil {
			c.note(Change{Kind: ChangeEntryDropped, Field: "user_detectors", Old: name, Reason: reasonUnreadable})
			return Detector{}, false
		}
		for _, v := range list {
			if v == "" {
				fix(reasonEmptySignature, nil) // the new rules hold no empty signature
				continue
			}
			d.Rules[l.kind] = append(d.Rules[l.kind], v)
		}
	}
	if raw := strings.TrimSpace(r.text("favicon_hashes")); raw != "" && raw != "[]" {
		fix(reasonFaviconGone, nil) // not read since 3.2 (design §2.11): dropped
	}
	return d, true
}

// unknownBase is the fingerprint of no built-in detector: a changed built-in with no record of what it was made
// from shows out of date (decision 9), as today's unstamped row does.
const unknownBase = "0000000000000000"

// isFingerprint: a built-in detector's fingerprint as the detectors table keeps it (16 lower-case hex digits).
func isFingerprint(s string) bool {
	if len(s) != 16 {
		return false
	}
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

// ---- helpers (3.2 builds) -----------------------------------------------------------------------------

// helpers: the 1.8 review's carry-over (plan phase 2.2): "never connected" (last_seen = created_at) → no
// last_seen_at; no paired_at → created_at; created_at → added_at; link = 0 → no hello. A name or fact too
// long or unreadable is shortened and flagged, as a hello is (phase 1.8). Codes: only one still usable is
// carried (a used or expired code can never be used again). Move keys go with their helper.
func (c *oldConv) helpers() error {
	kept := map[string]bool{}
	for _, r := range c.d.rows["helpers"] {
		id := r.text("id")
		name, nameShort := pairingName(r.text("name"))
		secret := r.bytes("secret_hash")
		if id == "" || len(id) > helperIDMax || len(secret) == 0 {
			c.note(Change{Kind: ChangeEntryDropped, Field: "helpers", Old: name, Reason: reasonUnreadable})
			continue
		}
		created := c.moment(r.text("created_at"))
		paired := created
		if p, ok := oldMoment(r.text("paired_at")); ok {
			paired = p
		}
		var seen, hello, protocol any
		if s, ok := oldMoment(r.text("last_seen")); ok && strings.TrimSpace(r.text("last_seen")) != strings.TrimSpace(r.text("created_at")) && s != created {
			seen = s
			if link, _ := r.integer("link"); link > 0 {
				hello, protocol = s, link
			}
		}
		facts, sh := keepFacts(HelperFacts{OS: r.text("os"), Arch: r.text("arch"), Version: r.text("version"), Account: r.text("account")})
		args := append([]any{id, name, secret, created, paired, seen, hello, protocol, bit(nameShort)}, factArgs(facts, sh)...)
		if _, err := c.q.ExecContext(c.ctx, `INSERT INTO helpers (id, name, secret_hash, added_at, paired_at, last_seen_at,
  last_hello_at, hello_protocol, name_shortened, hello_os, hello_arch, hello_version, hello_account, os_shortened,
  arch_shortened, version_shortened, account_shortened) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, args...); err != nil {
			return writeFailed("adding the helper "+trunc(name), err)
		}
		kept[id] = true
	}
	for _, r := range c.d.rows["helper_move_keys"] {
		if !kept[r.text("helper_id")] {
			continue
		}
		if _, err := c.q.ExecContext(c.ctx, `INSERT INTO helper_move_keys (helper_id, public_key) VALUES (?, ?)`,
			r.text("helper_id"), r.bytes("public_key")); err != nil {
			return writeFailed("adding a helper's Move key", err)
		}
	}
	for _, r := range c.d.rows["helper_codes"] {
		exp, ok := oldMoment(r.text("expires_at"))
		if !ok || r.yes("used") || exp <= c.now || len(r.bytes("hash")) == 0 {
			continue
		}
		if _, err := c.q.ExecContext(c.ctx, `INSERT INTO helper_codes (hash, expires_at) VALUES (?, ?)`, r.bytes("hash"), exp); err != nil {
			return writeFailed("adding a pairing code", err)
		}
	}
	return nil
}

// ---- one-time records and notices ------------------------------------------------------------------

// onceRecords: settings_once and once_markers → once_done names (design §5.2 step 3). A marker not done
// (a step a 3.2 build had started) isn't carried: it is that build's own bookkeeping.
func (c *oldConv) onceRecords() error {
	add := func(name string, at string) error {
		if strings.TrimSpace(name) == "" {
			return nil
		}
		if _, err := MarkDoneOnce(c.ctx, c.q, name, c.moment(at)); err != nil {
			return err
		}
		return nil
	}
	for _, r := range c.d.rows["settings_once"] {
		if err := add(r.text("id"), r.text("applied_at")); err != nil {
			return err
		}
	}
	for _, r := range c.d.rows["once_markers"] {
		if r.text("state") != "done" {
			continue
		}
		if err := add(r.text("name"), r.text("updated_at")); err != nil {
			return err
		}
	}
	return nil
}

// The old one-time notices (design §9: "which old notice kinds are worth carrying", settled in phase 2.2):
//   - 2.x stored none.
//   - 3.0 and 3.1 worked their notices out at each start; dismissed_notices only remembered which were
//     dismissed: upload-defaults-moved-v3 (the upload limits moved to 3.0's defaults) and
//     tile-sizes-medium-<hash> (sizes set to Medium, in memory only). Not carried: what they said is either
//     said again by this listing (decision 6's settings) or was never stored. The upload move, if it was
//     never dismissed, is listed here with what it moved, so it isn't lost unread.
//   - A 3.2 build's armed_notices are finished sentences (no kind): each one still showing is listed here,
//     its words kept, and not carried as a notice (decision 11, no extra code).
const uploadMoveNotice = "upload-defaults-moved-v3"

func (c *oldConv) notices() {
	dismissed := map[string]bool{}
	for _, r := range c.d.rows["dismissed_notices"] {
		dismissed[r.text("id")] = true
	}
	for _, r := range c.d.rows["settings_once"] {
		if r.text("id") != "upload-defaults-v3" || dismissed[uploadMoveNotice] {
			continue
		}
		var moves []struct {
			Key      string `json:"key"`
			From, To int
		}
		if err := json.Unmarshal([]byte(r.text("detail")), &moves); err != nil || len(moves) == 0 {
			continue
		}
		var parts []string
		for _, m := range moves {
			parts = append(parts, fmt.Sprintf("%s %s → %s", settingLabel(m.Key), mbWords(m.From), mbWords(m.To)))
		}
		c.note(Change{Kind: ChangeNoticeDropped, Field: uploadMoveNotice, Old: strings.Join(parts, "; ")})
	}
	for _, r := range c.d.rows["armed_notices"] {
		if dismissed[r.text("id")] {
			continue
		}
		c.note(Change{Kind: ChangeNoticeDropped, Field: "armed", Old: r.text("text")})
	}
}
