package discovery

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Detector inspects what's been probed on a host and emits zero or more
// hits (EmittedHit) when it recognises a service. Detectors are stateless and
// may be called concurrently across hosts.
//
// Two kinds:
//   - **Specific** detectors recognise a single service (Pi-hole,
//     Proxmox, …). They emit high or medium confidence on match.
//   - **Fallback** detectors emit lower-confidence catch-all results so
//     the admin still sees mystery web responders. Suppressed by the
//     orchestrator on any (host, port) tuple a specific detector claimed.
//
// The Registry keeps the two kinds apart (Specific and Fallback).
type Detector interface {
	ID() string                                     // stable id, e.g. "core/proxmox"
	Name() string                                   // human-readable
	Run(ctx context.Context, p *Probe) []EmittedHit // 0+ matches
}

// EmittedHit is what a Detector produces when it matches. The orchestrator
// writes each EmittedHit into the tables as a result (scanfacts.NewResult).
type EmittedHit struct {
	Port          int
	Confidence    string
	Category      string // category slug (see categories.go) or "yours:<id>" — drives auto-grouping at Add
	SuggestedName string
	SuggestedIcon string // a pointer: "mdi:…", "app:<name>", "yours:<id>", "none" or ""
	SuggestedURL  string
	SuggestedDesc string
	// HTTPCode and Server: the page's status and its Server header, as the
	// page answered (0 and "": not a web answer).
	HTTPCode int
	Server   string
	// NameSource: where SuggestedName came from (TileName's NameFrom*; ""
	// when a detector named the app). Create detector seeds a title
	// signature only from a real page title.
	NameSource string
	// AlsoPorts is the port on the host where the same detector matched the
	// same app over the other scheme (Portainer on 9000 and 9443, Pi-hole on
	// 80 and 443). One result is emitted; the port is claimed with it so the
	// fallback doesn't list it again as an unidentified web service.
	AlsoPorts []int
	// LeftOut, set only by the fallback, says why this port is not a
	// result: it answered, but not with a web page a person can open
	// (WebPageProblem). The orchestrator records it for Diagnostics.
	LeftOut *scanfacts.LeftOut
}

// Registry holds the bundled detectors and where the admin's detectors are
// read from, fresh on each scan (SpecificForScan). Specific detectors run
// first; fallback detectors run only on (host, port) tuples no specific
// detector claimed.
type Registry struct {
	bundled  []Detector
	fallback []Detector
	// loadUser fetches the switched-on detectors of yours and changed built-ins,
	// compiled, the keys of the built-ins switched off, and load warnings; nil:
	// the bundled ones only. A field so tests can count calls.
	loadUser func() (dets []Detector, off map[string]bool, warnings []scanfacts.Warning)
}

// NewRegistry returns the registry of bundled detectors. Pass defs (the
// tables' detector definitions, the scan sink's Detectors) to also run the
// admin's; nil for the bundled ones only.
func NewRegistry(defs func(context.Context) ([]scanfacts.Detector, error)) *Registry {
	r := &Registry{
		fallback: []Detector{
			httpFallbackDetector{},
		},
	}
	if defs != nil {
		r.loadUser = func() ([]Detector, map[string]bool, []scanfacts.Warning) {
			stored, err := defs(sinkCtx())
			dets, warnings := detectorsForScan(stored, err)
			return dets, builtInsOff(stored), warnings
		}
	}
	for _, d := range coreDetectors() {
		r.bundled = append(r.bundled, d)
	}
	return r
}

// SpecificForScan returns the specific detectors, bundled merged with
// admin-defined overrides and custom user detectors, plus any warnings
// about rows that could not be loaded. Loaded fresh on every call so
// admin changes take effect on the very next scan, without restart or
// cache invalidation. A scan calls this ONCE and passes the result to
// every probe; nothing may call it per host or port.
//
// Merge rules:
//   - For each bundled detector, a changed copy of it (the same key, e.g.
//     `core/sonarr`) replaces the bundled one. The copy carries the admin's
//     edited fields; the bundled definition is suppressed for that scan.
//   - Detectors of yours (`yours:<id>`) are appended at the end.
//   - A switched-off definition is skipped by detectorsForScan, and a
//     built-in switched off isn't run at all: HOPS's own definition never
//     stands in for it (owner 2026-12-12, "off really means off").
func (r *Registry) SpecificForScan() (dets []Detector, warnings []scanfacts.Warning) {
	out := make([]Detector, 0, len(r.bundled)+8)
	if r.loadUser == nil {
		out = append(out, r.bundled...)
		return out, nil
	}
	stored, off, warnings := r.loadUser()
	overrides := make(map[string]Detector, len(stored))
	customs := make([]Detector, 0, len(stored))
	for _, ud := range stored {
		if strings.HasPrefix(ud.ID(), scanfacts.YoursPrefix) {
			customs = append(customs, ud)
		} else {
			overrides[ud.ID()] = ud
		}
	}
	for _, b := range r.bundled {
		if off[b.ID()] {
			continue
		}
		if o, ok := overrides[b.ID()]; ok {
			out = append(out, o)
		} else {
			out = append(out, b)
		}
	}
	out = append(out, customs...)
	return out, warnings
}

// Fallback returns the catch-all detectors. The orchestrator runs these
// only on (host, port) tuples no specific detector claimed.
func (r *Registry) Fallback() []Detector { return r.fallback }

// BundledSpecific returns just the compiled-in specific detectors —
// excluding user detectors and fallbacks. Used by the API to list
// bundled detectors for the admin's view.
func (r *Registry) BundledSpecific() []Detector {
	out := make([]Detector, len(r.bundled))
	copy(out, r.bundled)
	return out
}

// DetectorView is the introspectable shape of a fingerprint detector.
// Lets the API serialise both bundled httpFingerprintDetector and
// user-defined detectors through the same wire format without each
// package having to know about the others' internals.
//
// The BundledHash of a detector is a hash of this struct as JSON, so its
// field names and order are load-bearing: changing either re-flags every
// customised built-in as updated (TestBundledHashGolden pins them).
type DetectorView struct {
	ID            string
	Name          string
	Icon          string
	Category      string
	Description   string
	Ports         []int
	Paths         []string
	URLPath       string
	BodyContains  []string
	TitleContains []string
	HeaderKeys    []string
	Confidence    string

	BodyPatterns, TitlePatterns, HeaderPatterns []string
	CertNames, CertPatterns                     []string

	// AnyPortBody: the any-port rule's marks (anyPortRule; Task 110). Never
	// part of the hash (hashView).
	AnyPortBody []string `json:",omitempty"`
	// AnyPortHeaders: the same rule's response headers (Task 112), same
	// grammar as HeaderKeys; not part of the hash either.
	AnyPortHeaders []string `json:",omitempty"`
}

// DetectorWireView extracts the introspectable fields from a Detector,
// or returns nil if the underlying type doesn't fit the standard
// fingerprint grammar (e.g. the HTTP fallback). The API uses this to
// build the JSON view sent to the frontend list page.
func DetectorWireView(d Detector) *DetectorView {
	hp, ok := d.(httpFingerprintDetector)
	if !ok {
		return nil
	}
	// Force non-nil slices so JSON serialises as `[]` rather than `null`
	// — the frontend reads `.length` on each and would crash on null.
	return &DetectorView{
		ID:            hp.id,
		Name:          hp.name,
		Icon:          hp.icon,
		Category:      hp.category,
		Description:   hp.description,
		Ports:         nonNilInts(hp.ports),
		Paths:         nonNilStrings(hp.paths),
		URLPath:       hp.urlPath,
		BodyContains:  nonNilStrings(hp.bodyContains),
		TitleContains: nonNilStrings(hp.titleContains),
		HeaderKeys:    nonNilStrings(hp.headerKeys),
		Confidence:    hp.confidence,

		BodyPatterns:   nonNilStrings(hp.bodyPatterns),
		TitlePatterns:  nonNilStrings(hp.titlePatterns),
		HeaderPatterns: nonNilStrings(hp.headerPatterns),
		CertNames:      nonNilStrings(hp.certNames),
		CertPatterns:   nonNilStrings(hp.certPatterns),
		AnyPortBody:    anyPortBody(hp.anyPort),
		AnyPortHeaders: anyPortHeaders(hp.anyPort),
	}
}

// BuiltInDefinitions are HOPS's built-in detectors the Detectors page lists (BundledSpecific's fingerprint ones:
// DetectorWireView), in HOPS's order, each in the shape the tables hold a definition in (keyed by BuiltinKey,
// switched on), so the page shows a built-in and your changed copy of it the same way. compileDetector is its twin
// the other way; the any-port rule isn't part of a definition (BundledAnyPort).
func BuiltInDefinitions() []scanfacts.Detector {
	var out []scanfacts.Detector
	for _, d := range NewRegistry(nil).BundledSpecific() {
		v := DetectorWireView(d)
		if v == nil {
			continue
		}
		rules := map[string][]string{}
		for kind, list := range map[string][]string{
			scanfacts.RulePath: v.Paths, scanfacts.RuleBodyContains: v.BodyContains,
			scanfacts.RuleTitleContains: v.TitleContains, scanfacts.RuleHeaderKey: v.HeaderKeys,
			scanfacts.RuleBodyPattern: v.BodyPatterns, scanfacts.RuleTitlePattern: v.TitlePatterns,
			scanfacts.RuleHeaderPattern: v.HeaderPatterns, scanfacts.RuleCertName: v.CertNames,
			scanfacts.RuleCertPattern: v.CertPatterns,
		} {
			if len(list) > 0 {
				rules[kind] = append([]string(nil), list...)
			}
		}
		out = append(out, scanfacts.Detector{BuiltinKey: v.ID, Name: v.Name, Description: v.Description, Icon: v.Icon,
			Category: v.Category, URLPath: v.URLPath, Confidence: v.Confidence, Enabled: true,
			Ports: append([]int(nil), v.Ports...), Rules: rules})
	}
	return out
}

func anyPortBody(r *anyPortRule) []string {
	if r == nil || len(r.bodyContains) == 0 {
		return nil
	}
	return append([]string(nil), r.bodyContains...)
}

func anyPortHeaders(r *anyPortRule) []string {
	if r == nil || len(r.headerKeys) == 0 {
		return nil
	}
	return append([]string(nil), r.headerKeys...)
}

// bundledAnyPort is the any-port rule of the built-in detector id, or nil.
// A changed copy of that built-in keeps it (compileDetector):
// the copy model has no field for it, and it isn't the admin's to edit.
func bundledAnyPort(id string) *anyPortRule { return builtIn(id).anyPort }

// builtIn is HOPS's own definition of the built-in detector id (an empty one: there is none).
func builtIn(id string) httpFingerprintDetector {
	for _, d := range bundledDetectors() {
		if hp, ok := d.(httpFingerprintDetector); ok && hp.id == id {
			return hp
		}
	}
	return httpFingerprintDetector{}
}

// BundledAnyPort: the built-in detector id (or a customised copy of it)
// also recognises its app on any other open web port (anyPortRule).
func BundledAnyPort(id string) bool { return bundledAnyPort(id) != nil }

// BundledHash identifies a bundled detector's current definition: the
// first 16 hex characters of the SHA-256 of its wire view as JSON
// (including the 3.2 pattern and certificate lists). A customised copy
// records the hash it was made from; when the two differ, the built-in
// changed since. Returns "" for a detector with no wire view.
func BundledHash(d Detector) string {
	v := DetectorWireView(d)
	if v == nil {
		return ""
	}
	return hashView(v)
}

// hashView hashes a view with nil lists normalised to empty, exactly as
// DetectorWireView produces them, so a view read back from JSON hashes
// the same as the live one. Only what Compare shows on the Detectors page
// counts: the any-port rule isn't in it, and a changed copy takes it from
// the built-in anyway.
func hashView(v *DetectorView) string {
	c := *v
	c.AnyPortBody, c.AnyPortHeaders = nil, nil
	c.Ports = nonNilInts(c.Ports)
	for _, l := range []*[]string{&c.Paths, &c.BodyContains, &c.TitleContains, &c.HeaderKeys,
		&c.BodyPatterns, &c.TitlePatterns, &c.HeaderPatterns, &c.CertNames, &c.CertPatterns} {
		*l = nonNilStrings(*l)
	}
	b, err := json.Marshal(c)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:16]
}

//go:embed data/bundled_defs_v3.1.0.json
var bundledDefsV310 []byte

// Hashes310 returns the BundledHash of every bundled detector as shipped
// in 3.1.0, the release before overrides recorded a base. An override
// row with no recorded base was necessarily made against that
// definition, so it is stamped with these. The definitions in
// data/bundled_defs_v3.1.0.json were dumped from a worktree of tag
// v3.1.0 (DetectorWireView of each bundled detector) and are hashed
// here with the current hash function; they never change. An icon stored
// there by its bare name ("sonarr") is read as today's pointer to the same
// icon ("app:sonarr"), so that alone is no change.
func Hashes310() (map[string]string, error) {
	var views []*DetectorView
	if err := json.Unmarshal(bundledDefsV310, &views); err != nil {
		return nil, fmt.Errorf("read 3.1.0 bundled definitions: %w", err)
	}
	out := make(map[string]string, len(views))
	for _, v := range views {
		if !strings.Contains(v.Icon, ":") {
			v.Icon = "app:" + v.Icon
		}
		out[v.ID] = hashView(v)
	}
	return out, nil
}

func nonNilInts(s []int) []int {
	if s == nil {
		return []int{}
	}
	return append([]int{}, s...)
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return append([]string{}, s...)
}

// httpFingerprintDetector is a config-driven specific detector that
// matches a small grammar: try a path on one or more ports, look for any
// of a set of signatures (body substring, HTML title substring, or
// header presence), emit at the configured confidence. ~80 % of homelab
// apps fit this shape; the rest get bespoke Go detectors as they need
// them.
//
// Lookup priority within a single detector:
//  1. The pre-fetched GET / response on each candidate port.
//  2. (Optional) a list of additional paths fetched on demand via
//     Probe.HTTP — useful for apps whose root is a generic JS shell.
//
// A note on title matching: modern SPAs (the *arr suite, Portainer,
// Jellyfin, …) serve a tiny HTML shell as the root document — the body
// has nothing identifying because the real content loads via JS. But
// almost all of them still set <title>AppName</title> in the static
// shell. Title matching catches what body-string matching misses.
type httpFingerprintDetector struct {
	id          string
	name        string
	icon        string
	category    string // category slug (see categories.go); blank → "other"
	description string
	ports       []int    // candidate ports to inspect
	paths       []string // extra paths to GET if root doesn't match (optional)
	urlPath     string   // path appended to the suggested URL (defaults to /)
	// ownFolder: urlPath is a folder the app may or may not be in (pgAdmin is
	// at / in its own container, at /pgadmin4/ behind a proxy): its tile opens
	// the page the app was found on (emit). Bundled-only.
	ownFolder     bool
	bodyContains  []string // any of these in body → match (case-sensitive bytes)
	titleContains []string // any of these in <title> → match (case-insensitive)
	// headerKeys: any entry matching → match. A bare key ("x-plex-
	// protocol") matches on presence; "key: value" matches when that
	// header's value contains value (case-insensitive) — e.g.
	// "server: CouchDB/". Header names can't contain ':', so the two
	// forms never collide.
	headerKeys []string
	// excludeTitleContains vetoes a match on a response whose <title>
	// contains any of these (case-insensitive). Title-only on purpose:
	// a page that merely mentions a sibling app in its body still
	// belongs to its own detector. Bundled-only: separates a fork from
	// its parent on the same port (Jellyseerr vs Overseerr, Jellyfin vs
	// Emby).
	excludeTitleContains []string
	confidence           string // "high" | "medium" | "low"

	// Raw regexp / certificate-name lists (RE2, case-insensitive). Bundled
	// detectors declare these and coreDetectors() compiles them into
	// patterns; user detectors compile theirs once per scan.
	bodyPatterns, titlePatterns, headerPatterns []string // headerPatterns: "key: regexp"
	certNames, certPatterns                     []string // CN / DNS SAN substring text, regexps
	patterns                                    compiledPatterns

	// anyPort: bundled-only rules strict enough to name the app on ANY open
	// web port, not only its listed ones (Task 110: HOPS and Immich were
	// missed on ports their detectors don't list). nil: listed ports only.
	anyPort *anyPortRule
}

// anyPortRule recognises an app on an open web port outside its detector's
// list. Its rules are deliberately narrower than the detector's own: a page
// that merely mentions the app (a dashboard with a tile for it) must never
// match. Only the page already fetched at / is read (a 2xx answer), so it
// costs a scan no extra requests.
type anyPortRule struct {
	bodyContains []string
	// headerKeys: a response header only the app sends (the headerKeys
	// grammar: a bare key matches on presence). Page text can't set a
	// header, so a page that merely mentions the app never matches.
	headerKeys []string
}

// matchAnyPort is the anyPort rule on one port's page, or nil.
func (d httpFingerprintDetector) matchAnyPort(p *Probe, port int) *HTTPSnapshot {
	snap := p.HTTPResponses[port]
	if d.anyPort == nil || snap == nil || snap.Status < 200 || snap.Status >= 300 {
		return nil
	}
	for _, needle := range d.anyPort.bodyContains {
		if bytes.Contains(snap.Body, []byte(needle)) {
			return snap
		}
	}
	for _, h := range d.anyPort.headerKeys {
		if headerSignatureMatches(snap.Headers, h) {
			return snap
		}
	}
	return nil
}

func (d httpFingerprintDetector) ID() string   { return d.id }
func (d httpFingerprintDetector) Name() string { return d.name }

func (d httpFingerprintDetector) Run(ctx context.Context, p *Probe) []EmittedHit {
	var out []EmittedHit
	for _, port := range d.ports {
		snap, at, certOnly := d.matchPort(ctx, p, port)
		if snap == nil {
			continue
		}
		// Its http and https are one app (Portainer on 9000 and 9443). 2 ports of
		// the same scheme are 2 copies of it (2 qBittorrents on 8080 and 8090),
		// each a row of its own.
		pair := slices.IndexFunc(out, func(h EmittedHit) bool { return len(h.AlsoPorts) == 0 && p.tlsFor(h.Port) != p.tlsFor(port) })
		if pair >= 0 {
			out[pair].AlsoPorts = []int{port}
			continue
		}
		out = append(out, d.emit(p, port, snap, at, certOnly))
	}
	// The app on another open web port (anyPort): only its strict rules, and
	// one row per port, never folded into AlsoPorts: a second match here is
	// almost surely another copy (two HOPS servers on 8080 and 8081), so only
	// the port that matched is kept from the fallback.
	if d.anyPort != nil {
		for _, port := range p.OpenPorts {
			if slices.Contains(d.ports, port) {
				continue
			}
			if snap := d.matchAnyPort(p, port); snap != nil {
				out = append(out, d.emit(p, port, snap, "/", false))
			}
		}
	}
	return out
}

// matchPort returns the response on port that this detector matched, or
// nil: the pre-fetched GET /, then the page a root redirect points at,
// then the detector's extra paths. at is where: that extra path, else "/"
// (which leads to the page a redirect points at). certOnly is true when the
// only rule that matched was a certificate-name rule.
func (d httpFingerprintDetector) matchPort(ctx context.Context, p *Probe, port int) (snap *HTTPSnapshot, at string, certOnly bool) {
	paths := d.paths
	if d.ownFolder {
		// Its own pages first: a start page that only links to the app names it too. "/login" is many apps' page.
		own := slices.DeleteFunc(slices.Clone(d.paths), func(path string) bool { return path == "/login" })
		if snap, at, certOnly = d.matchPaths(ctx, p, port, own); snap != nil {
			return snap, at, certOnly
		}
		paths = slices.DeleteFunc(slices.Clone(d.paths), func(path string) bool { return path != "/login" })
	}
	snap = p.HTTPResponses[port]
	if c, k := d.matchKinds(snap); c || k {
		return snap, "/", !c
	}
	// Many apps answer / with a bare redirect to their real first
	// page — a fresh Home Assistant to /onboarding.html, AdGuard
	// Home's setup wizard to /install.html. Match on that page too
	// (fetched once per probe and shared by every detector).
	if s := followRootRedirect(ctx, p, port, snap); s != nil {
		if c, k := d.matchKinds(s); c || k {
			return s, "/", !c
		}
	}
	return d.matchPaths(ctx, p, port, paths)
}

// matchPaths is matchPort for the detector's additional paths. A rejected
// status's body is never looked at, so it isn't waited for (Task 122).
func (d httpFingerprintDetector) matchPaths(ctx context.Context, p *Probe, port int, paths []string) (snap *HTTPSnapshot, at string, certOnly bool) {
	pctx := withRejectedBodySkipped(ctx)
	for _, path := range paths {
		s, err := p.pathHTTP(pctx, port, path)
		if err != nil || s == nil {
			continue
		}
		// Reject path-based matches on 4xx (except auth-required
		// 401/403) — many web servers echo the requested URL in
		// their 404 body, which would make any verbose 404 page
		// match a detector whose path mentions the app name
		// (TP-Link Deco vs core/minio /minio/health/live, etc.).
		if rejectedPathStatus(s.Status) {
			continue
		}
		if c, k := d.matchKinds(s); c || k {
			return s, path, !c
		}
	}
	return nil, "", false
}

// followRootRedirect returns the page a same-host root redirect points
// at, or nil when the root isn't a redirect, the target is off-host or
// / itself, or the target answered with an error (the same 4xx rule as
// detector paths: verbose 404 pages echo the path).
func followRootRedirect(ctx context.Context, p *Probe, port int, root *HTTPSnapshot) *HTTPSnapshot {
	if root == nil || root.Status < 300 || root.Status >= 400 || p.HTTP == nil {
		return nil
	}
	path := p.redirectPath(root.Headers["location"], port)
	if path == "" || path == "/" {
		return nil
	}
	s, err := p.HTTP(withRejectedBodySkipped(ctx), port, path)
	if err != nil || s == nil || rejectedPathStatus(s.Status) {
		return nil
	}
	return s
}

// matchKinds reports whether a content rule (body/title/header, exact or
// pattern) matched, and whether a certificate-name rule matched. The
// excludeTitleContains veto applies to both.
func (d httpFingerprintDetector) matchKinds(snap *HTTPSnapshot) (content bool, cert bool) {
	if snap == nil {
		return false, false
	}
	if len(d.excludeTitleContains) > 0 {
		title := strings.ToLower(extractHTMLTitle(snap.Body))
		for _, veto := range d.excludeTitleContains {
			if title != "" && strings.Contains(title, strings.ToLower(veto)) {
				return false, false
			}
		}
	}
	for _, needle := range d.bodyContains {
		if bytes.Contains(snap.Body, []byte(needle)) {
			return true, d.patterns.matchCert(snap)
		}
	}
	if len(d.titleContains) > 0 {
		written := extractHTMLTitle(snap.Body)
		if title := strings.ToLower(written); title != "" {
			shown := strings.ToLower(decodedTitle(written)) // as a person reads it, and as Create detector fills it in
			for _, needle := range d.titleContains {
				if n := strings.ToLower(needle); strings.Contains(title, n) || strings.Contains(shown, n) {
					return true, d.patterns.matchCert(snap)
				}
			}
		}
	}
	for _, h := range d.headerKeys {
		if headerSignatureMatches(snap.Headers, h) {
			return true, d.patterns.matchCert(snap)
		}
	}
	if d.patterns.matchContent(snap) {
		return true, d.patterns.matchCert(snap)
	}
	return false, d.patterns.matchCert(snap)
}

// headerSignatureMatches applies one headerKeys entry: a bare key
// matches on presence, "key: value" on a case-insensitive substring of
// that header's value. Headers carry lowercased keys.
func headerSignatureMatches(headers map[string]string, sig string) bool {
	key, want, hasValue := strings.Cut(sig, ":")
	key = strings.ToLower(strings.TrimSpace(key))
	want = strings.ToLower(strings.TrimSpace(want))
	got, ok := headers[key]
	if !ok {
		return false
	}
	if !hasValue || want == "" {
		return true
	}
	return strings.Contains(strings.ToLower(got), want)
}

// emit is the hit for port, whose page snap matched at the path at (matchPort).
func (d httpFingerprintDetector) emit(p *Probe, port int, snap *HTTPSnapshot, at string, certOnly bool) EmittedHit {
	scheme := "http"
	if p.tlsFor(port) {
		scheme = "https"
	}
	urlPath := d.urlPath
	if d.ownFolder && !strings.HasPrefix(at, urlPath) {
		urlPath = at
	}
	if urlPath == "" {
		urlPath = "/"
	}
	url := fmt.Sprintf("%s://%s:%d%s", scheme, p.Host, port, urlPath)
	// Drop the default port from the URL for visual cleanliness.
	if (scheme == "http" && port == 80) || (scheme == "https" && port == 443) {
		url = fmt.Sprintf("%s://%s%s", scheme, p.Host, urlPath)
	}
	conf := d.confidence
	if conf == "" {
		conf = ConfidenceHigh
	}
	// A certificate name alone is weaker evidence than page content.
	if certOnly && conf == ConfidenceHigh {
		conf = ConfidenceMedium
	}
	cat := d.category
	if cat == "" {
		cat = CategoryOther
	}
	return EmittedHit{
		Port:          port,
		Confidence:    conf,
		Category:      cat,
		SuggestedName: d.name,
		SuggestedIcon: d.icon,
		SuggestedURL:  url,
		SuggestedDesc: d.description,
		HTTPCode:      snap.Status,
		Server:        snap.Headers["server"],
	}
}

// httpFallbackDetector is the catch-all for HTTP responders no specific
// detector matched. Unlike the bundled fingerprint detectors, it isn't
// tied to a single port — Run() iterates every OpenPort with an
// HTTPResponse and emits a hit for each one (the orchestrator then
// filters out ports already claimed by a specific detector).
//
// One emission per port lets the diagnostics view surface ALL
// unidentified HTTP services, not just those on 80/443. Its ID is the
// same for http and https.
type httpFallbackDetector struct{}

func (d httpFallbackDetector) ID() string   { return "core/http-fallback" }
func (d httpFallbackDetector) Name() string { return "HTTP service" }

func (d httpFallbackDetector) Run(ctx context.Context, p *Probe) []EmittedHit {
	out := make([]EmittedHit, 0)
	for _, port := range p.OpenPorts {
		tlsOn := p.tlsFor(port)
		scheme := "http"
		if tlsOn {
			scheme = "https"
		}
		url := fmt.Sprintf("%s://%s", scheme, p.Host)
		if (tlsOn && port != 443) || (!tlsOn && port != 80) {
			url = fmt.Sprintf("%s://%s:%d", scheme, p.Host, port)
		}
		snap := p.HTTPResponses[port]
		if snap == nil {
			// Open, but no web answer: not a page to open (Task 114), said
			// with why (it timed out, its https failed, or it isn't HTTP).
			out = append(out, EmittedHit{Port: port, SuggestedURL: url, LeftOut: rootFailReason(p.rootErr[port])})
			continue
		}

		// Many real services redirect "/" to "/dashboard" or "/login" —
		// Uptime Kuma, GitLab, etc. A redirect on the same host and port is
		// followed once, so the page rule and the naming see the real
		// content. One hop only: a second redirect is left out, with why
		// (the file check's rule, Task 113).
		if snap.Status >= 300 && snap.Status < 400 {
			if loc := snap.Headers["location"]; loc != "" {
				if path := p.redirectPath(loc, port); path != "" {
					followed, err := p.HTTP(ctx, port, path)
					if err != nil || followed == nil {
						out = append(out, EmittedHit{Port: port, SuggestedURL: url, LeftOut: &scanfacts.LeftOut{Reason: scanfacts.LeftOutRedirectDead, FetchFailure: fetchFailure(err)}})
						continue
					}
					if followed.Status >= 300 && followed.Status < 400 {
						out = append(out, EmittedHit{Port: port, SuggestedURL: url, LeftOut: &scanfacts.LeftOut{Reason: scanfacts.LeftOutTwoHops}})
						continue
					}
					snap = followed
				}
			}
		}

		// A redirect to this same machine on another port or scheme (http to
		// https) is said as that, not as "another address" (Task 118).
		if snap.Status >= 300 && snap.Status < 400 {
			if why := p.sameHostRedirect(snap.Headers["location"], port); why != nil {
				out = append(out, EmittedHit{Port: port, SuggestedURL: url, LeftOut: why})
				continue
			}
		}

		// Only a web page a person can use is listed (WebPageProblem): a
		// 405, JSON, SOAP, an empty answer or a web server's default page is
		// left out, with its reason.
		if why := WebPageProblem(snap); why != nil {
			out = append(out, EmittedHit{Port: port, SuggestedURL: url, LeftOut: why})
			continue
		}

		confidence := ConfidenceMedium
		if snap.Status < 200 || snap.Status >= 400 {
			confidence = ConfidenceLow
		}

		// The one name order (TileName): the same address gets the same name
		// here as in the tile dialog and Add to HOPS. The full host name stays
		// in the row's Host column.
		var rdns []string
		if p.Hostname != "" {
			rdns = []string{p.Hostname}
		}
		name, nameSource, _ := TileName(NameInputs{Page: snap, Host: p.Host, Port: port, ReverseNames: func() []string { return rdns }})

		// No description: the answer code is no words for a tile's visitors (Task 5.A8b, W5); the row's own columns
		// say it to the admin.
		out = append(out, EmittedHit{
			Port:          port,
			Confidence:    confidence,
			Category:      CategoryOther,
			SuggestedName: name,
			SuggestedURL:  url,
			HTTPCode:      snap.Status,
			Server:        snap.Headers["server"],
			NameSource:    nameSource,
		})
	}
	return out
}

// sameHostRedirect is the Not listed reason for a redirect from port to this
// same machine (its address, its name, or the name the port answered by) on
// another port or scheme, or nil when loc goes elsewhere. The target is named
// by scheme, host and port only, never its path or query.
func (p *Probe) sameHostRedirect(loc string, port int) *scanfacts.LeftOut {
	u, err := url.Parse(strings.TrimSpace(loc))
	if err != nil || u.Host == "" {
		return nil
	}
	if u.Scheme == "" { // "//host:port/": the scheme the port was asked with
		u.Scheme = "http"
		if p.tlsFor(port) {
			u.Scheme = "https"
		}
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil
	}
	if !p.isThisHost(u.Hostname(), port) {
		return nil
	}
	to := 80
	if u.Scheme == "https" {
		to = 443
	}
	if u.Port() != "" {
		n, err := strconv.Atoi(u.Port())
		if err != nil || n < 1 || n > 65535 {
			return nil
		}
		to = n
	}
	if to == port {
		return nil // the same port (by another name): the general words
	}
	target := capText(constructURL(u.Scheme, u.Hostname(), to), maxTargetLen)
	if slices.Contains(p.OpenPorts, to) {
		return &scanfacts.LeftOut{Reason: scanfacts.LeftOutRedirectSameHost, Target: target, TargetPort: to}
	}
	return &scanfacts.LeftOut{Reason: scanfacts.LeftOutRedirectSameHostClosed, Target: target, TargetPort: to}
}

// localRedirectPath returns the path (plus query) a Location header
// points at when the redirect stays on the probed host:port, or ""
// for off-host redirects (never followed) and blank Locations. Used to
// land on the real content of services whose root is a redirect
// (Uptime Kuma → /dashboard, Home Assistant → /onboarding.html).
// Accepts the three shapes real apps send: "/dashboard", a bare
// relative "web/" (Jellyfin), and an absolute URL back to the same
// host and port ("http://<host>:8080/dashboard/", Traefik).
func localRedirectPath(loc, host string, port int) string {
	loc = strings.TrimSpace(loc)
	if loc == "" {
		return ""
	}
	u, err := url.Parse(loc)
	if err != nil {
		return ""
	}
	if u.Scheme != "" || u.Host != "" {
		if u.Scheme != "http" && u.Scheme != "https" {
			return ""
		}
		if !strings.EqualFold(u.Hostname(), host) {
			return ""
		}
		want := u.Port()
		if want == "" {
			want = "80"
			if u.Scheme == "https" {
				want = "443"
			}
		}
		if want != strconv.Itoa(port) {
			return ""
		}
	}
	return (&url.URL{Path: "/"}).ResolveReference(&url.URL{Path: u.Path, RawPath: u.RawPath, RawQuery: u.RawQuery}).RequestURI()
}

// httpNoisePatterns matches default web-server placeholder pages — the
// "Welcome to nginx!" / "It works!" / Apache default / NPM Default Site
// content that responds 200 OK but isn't actually a service. Keeping
// these out of fallback results cuts the medium-confidence noise the
// admin has to scroll past on a typical homelab scan.
var httpNoisePatterns = [][]byte{
	[]byte("Welcome to nginx!"),
	[]byte("Apache2 Ubuntu Default Page"),
	[]byte("Apache2 Debian Default Page"),
	[]byte("Test Page for the Apache HTTP Server"),
	[]byte("Welcome to Nginx Proxy Manager"),
	[]byte("Congratulations! You've successfully started the Nginx Proxy Manager"),
	[]byte("If you see this page, the nginx web server is successfully installed"),
	[]byte("This is the default web page for this server"),
	[]byte("IIS Windows Server"),
	[]byte("The plain HTTP request was sent to HTTPS port"), // nginx, plain http:// to its https port
}

// itWorksMaxBytes: Apache's own "It works!" page is under 250 bytes; those words in a bigger page are its author's.
const itWorksMaxBytes = 512

// isHTTPNoise returns true for responses that look like a default
// placeholder page.
func isHTTPNoise(snap *HTTPSnapshot) bool {
	if snap == nil {
		return false
	}
	// (A redirect never gets here: WebPageProblem leaves it out first.)
	// Substring match against known default pages.
	for _, needle := range httpNoisePatterns {
		if bytes.Contains(snap.Body, needle) {
			return true
		}
	}
	if len(snap.Body) <= itWorksMaxBytes && bytes.Contains(snap.Body, []byte("It works!")) {
		return true
	}
	// Title is just an HTTP status reason phrase or a default-site
	// placeholder name (e.g. NPM's "Default Site", OpenResty defaults).
	switch strings.TrimSpace(extractHTMLTitle(snap.Body)) {
	case "":
		// Empty title doesn't tell us much; don't filter on its own.
	case "302 Found", "301 Moved Permanently", "303 See Other",
		"307 Temporary Redirect", "308 Permanent Redirect",
		"404 Not Found", "403 Forbidden", "401 Unauthorized",
		"500 Internal Server Error", "503 Service Unavailable":
		return true
	case "Default Site", "Welcome to OpenResty!",
		"Index of /", "Forbidden":
		return true
	}
	return false
}

// extractHTMLTitle pulls the contents of the first <title>...</title> out
// of an HTML body. Returns "" if no title is found, the body is binary,
// or the title is empty / huge. Deliberately tiny — we're not parsing
// HTML, just finding a substring between two tags.
func extractHTMLTitle(body []byte) string {
	const maxTitleLen = 120
	if len(body) == 0 {
		return ""
	}
	lower := bytesToLowerASCII(body)
	start := indexBytes(lower, []byte("<title"))
	if start < 0 {
		return ""
	}
	gt := indexBytes(lower[start:], []byte(">"))
	if gt < 0 {
		return ""
	}
	contentStart := start + gt + 1
	end := indexBytes(lower[contentStart:], []byte("</title"))
	if end < 0 {
		return ""
	}
	title := body[contentStart : contentStart+end]
	out := make([]byte, 0, len(title))
	skipWS := true
	for _, c := range title {
		if skipWS && (c == ' ' || c == '\t' || c == '\n' || c == '\r') {
			continue
		}
		skipWS = false
		out = append(out, c)
		if len(out) >= maxTitleLen {
			break
		}
	}
	for len(out) > 0 {
		c := out[len(out)-1]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			out = out[:len(out)-1]
			continue
		}
		break
	}
	return string(out)
}

func bytesToLowerASCII(b []byte) []byte {
	out := make([]byte, len(b))
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		out[i] = c
	}
	return out
}

func indexBytes(haystack, needle []byte) int {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		match := true
		for j := range needle {
			if haystack[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}
