package discovery

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"regexp"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery/iconlooks"
)

// Appearance match: a service no detector or icon fingerprint recognised is
// matched by how its favicon looks against the icons HOPS ships
// (internal/discovery/iconlooks). It is the third way of knowing what a page
// is, after detectors and icon fingerprints and before any host-name guess,
// and it never overrules either of them. The scan (unclaimed web ports) and
// the address lookup (tile dialog, Add to HOPS) both use matchByLooks.

// IconLooksCutoff is the highest score accepted as "looks like" a shipped
// icon (0 is identical). See iconlooks.Cutoff.
const IconLooksCutoff = iconlooks.Cutoff

// What the appearance match found (a scan row's raw_fingerprint "icon_looks",
// the lookup's IconCheck). Each is its own state: "couldn't read the icon" is
// never shown as "no match".
const (
	LooksMatched = "matched"
	// LooksNoMatch: the icon was compared and looks like no shipped icon.
	LooksNoMatch = "no-match"
	// LooksUnreadable: there is an icon, but not one HOPS can compare (an SVG,
	// or a picture it couldn't decode).
	LooksUnreadable = "unreadable"
	// LooksUnfetched: the page's icon couldn't be fetched (no answer in time,
	// a reset, an error answer such as HTTP 500 or 401, a redirect to another
	// host, or the scan or lookup ending before it was compared): nothing was
	// compared, and it is not "the page has no icon".
	LooksUnfetched = "unfetched"
	// LooksNoIcon: the page has no icon to compare (none declared, and
	// /favicon.ico is "not found" or not a picture).
	LooksNoIcon = "no-icon"
	// LooksUnavailable: the shipped icons' fingerprints couldn't be read (a
	// damaged build): nothing was compared.
	LooksUnavailable = "unavailable"
)

// DetectorLooks is a scan row recognised by its icon's appearance, and
// MethodLooks its raw_fingerprint "method".
const (
	DetectorLooks = "core/icon-looks"
	MethodLooks   = "icon-looks"
)

// LooksUnavailableWarning is said when the fingerprints couldn't be read.
const LooksUnavailableWarning = "Icons couldn't be compared with HOPS's icons by how they look (the icon data built into HOPS couldn't be read)"

// LooksHit is the app a favicon looks like.
type LooksHit struct {
	Icon     string // the shipped icon ("pi-hole-dark")
	Name     string // the app's name
	Category string // a category slug (CategoryOther when unknown)
	Score    float64
}

// looksSlots bounds how many favicons are decoded at once (a scan probes many
// hosts in parallel; the Pi Zero tenet).
var looksSlots = make(chan struct{}, 2)

// closestIcon is iconlooks.Closest; tests swap it (a table that can't be read).
var closestIcon = iconlooks.Closest

// looksInput is what a page's icon requests gave: the pictures, best first
// (the page's own icon, then /favicon.ico; empty ones are skipped), and
// whether any icon request failed.
type looksInput struct {
	pictures    [][]byte
	fetchFailed bool
}

// iconFetchFailed says whether an icon request failed, as opposed to
// answering: no answer (err, or nothing), or an answer that is neither the
// icon (2xx) nor "there is none" (404, 410).
func iconFetchFailed(snap *HTTPSnapshot, err error) bool {
	if err != nil || snap == nil {
		return true
	}
	switch {
	case snap.Status >= 200 && snap.Status < 300, snap.Status == http.StatusNotFound, snap.Status == http.StatusGone:
		return false
	}
	return true
}

// matchByLooks compares the first of in's pictures that can be read with the
// shipped icons. dets name and categorise a matched icon when a detector uses
// it; iconName gives the icon library's display name for an icon id (nil:
// made from the icon name). The error is set only for LooksUnavailable.
//
// With no picture compared, the state says why: a picture that couldn't be
// read (LooksUnreadable), else a request that failed (LooksUnfetched), else
// no icon at all (LooksNoIcon).
func matchByLooks(ctx context.Context, in looksInput, dets []Detector, iconName func(string) string) (LooksHit, string, error) {
	outcome := LooksNoIcon
	if in.fetchFailed {
		outcome = LooksUnfetched
	}
	for _, pic := range in.pictures {
		if len(pic) == 0 {
			continue
		}
		select {
		case looksSlots <- struct{}{}:
		case <-ctx.Done():
			// The scan or lookup ended (its time ran out, or it was
			// stopped) while waiting: the icon was never read, so this
			// is not "unreadable". It is said as not compared in time.
			slog.Debug("discovery: favicon not compared by its look", "component", "discovery", "error", ctx.Err())
			return LooksHit{}, LooksUnfetched, nil
		}
		img, err := iconlooks.Decode(pic)
		var feats iconlooks.Features
		visible := false
		if err == nil {
			feats, visible = iconlooks.Compute(img)
		}
		<-looksSlots
		if err != nil || !visible {
			// Not an error to the admin (an SVG or odd picture is common): the
			// state says it couldn't be compared; the reason is for the log.
			slog.Debug("discovery: favicon not compared by its look", "component", "discovery", "error", err, "visible", visible)
			outcome = LooksUnreadable
			continue
		}
		m, ok, err := closestIcon(feats, IconLooksCutoff)
		if err != nil {
			// Logged once by iconlooks; each caller says it as a warning.
			return LooksHit{}, LooksUnavailable, err
		}
		if !ok {
			return LooksHit{}, LooksNoMatch, nil
		}
		hit := LooksHit{Icon: m.Icon, Score: m.Score, Category: CategoryOther}
		hit.Name, hit.Category = looksIdentity(m.Icon, dets, iconName)
		return hit, LooksMatched, nil
	}
	return LooksHit{}, outcome, nil
}

// iconVariant is a shipped icon's colour variant suffix.
var iconVariant = regexp.MustCompile(`-(light|dark|white)$`)

// looksIdentity is a matched icon's app name and category: a detector that
// uses the icon gives both; else the icon library's display name for it, else
// a name made from the icon's ("nginx-proxy-manager" → "Nginx Proxy
// Manager"), in category Other.
func looksIdentity(icon string, dets []Detector, iconName func(string) string) (string, string) {
	base := iconVariant.ReplaceAllString(icon, "")
	for _, d := range dets {
		if di := detectorIcon(d); di != "" && (di == base || di == icon) {
			return d.Name(), detectorCategory(d)
		}
	}
	if iconName != nil {
		if n := strings.TrimSpace(iconName(base)); n != "" {
			return n, CategoryOther
		}
	}
	return displayNameFromIcon(base), CategoryOther
}

// displayNameFromIcon is the icon library's naming of a shipped icon (as
// database.formatDisplayName): words split on - and _, each capitalised.
func displayNameFromIcon(name string) string {
	words := strings.Fields(strings.NewReplacer("-", " ", "_", " ").Replace(name))
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + strings.ToLower(w[1:])
	}
	return strings.Join(words, " ")
}

// dataURLBytes is the picture in a base64 data: address ("" or another kind gives nil).
func dataURLBytes(dataURL string) []byte {
	rest, ok := strings.CutPrefix(dataURL, "data:")
	if !ok {
		return nil
	}
	meta, b64, ok := strings.Cut(rest, ",")
	if !ok || !strings.HasSuffix(meta, ";base64") {
		return nil
	}
	b, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil
	}
	return b
}

// IconDisplayName is the icon library's name for an icon id ("pi-hole" →
// its row's name, which the admin may have changed), "" when there is no
// such row. A failed read is logged and gives "" (the name is then made from
// the icon's own name: a fallback with a name, never a missing one).
func (s *Store) IconDisplayName(id string) string {
	var name string
	err := s.db.QueryRow(`SELECT name FROM icons WHERE id = ?`, strings.ToLower(id)).Scan(&name)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		slog.Debug("discovery: icon library name not read", "component", "discovery", "icon", id, "error", err)
	}
	return name
}

// emitLooksMatch compares an unclaimed web port's favicon with the shipped
// icons and, when it looks like one, persists a low-confidence result naming
// that app. It records what the comparison found in looks[port] either way,
// and reports whether a result was stored (the caller then claims the port).
func (o *Orchestrator) emitLooksMatch(ctx context.Context, scanID string, probe *Probe, port int, tlsOn bool, dets []Detector, looks map[int]string) bool {
	if probe.HTTP == nil {
		return false
	}
	dataURL, failed := probe.pageIconFetched(ctx, port)
	in := looksInput{pictures: [][]byte{dataURLBytes(dataURL)}, fetchFailed: failed}
	if fav, ferr := probe.iconHTTP(ctx, port, "/favicon.ico"); ferr == nil && fav != nil {
		if _, body, _, ok := iconImage(fav); ok && !bytes.Equal(body, in.pictures[0]) {
			in.pictures = append(in.pictures, body)
		}
	}
	hit, state, err := matchByLooks(ctx, in, dets, o.store.IconDisplayName)
	looks[port] = state
	if err != nil {
		o.addWarning(scanID, LooksUnavailableWarning+". Unrecognised web pages were not compared with them in this scan.")
		return false
	}
	if state != LooksMatched {
		return false
	}
	r := &Result{
		ID:            newID(),
		ScanID:        scanID,
		Host:          probe.Host,
		Hostname:      probe.Hostname,
		Port:          port,
		DetectorID:    DetectorLooks,
		Confidence:    ConfidenceLow,
		Category:      orOther(hit.Category),
		SuggestedName: hit.Name,
		SuggestedIcon: hit.Icon,
		SuggestedURL:  constructURL(schemeForPort(tlsOn), probe.Host, port),
		// No description: how it was recognised is provenance (the row's
		// label, raw_fingerprint), not words for the tile.
		RawFingerprint: map[string]interface{}{
			"detector":         DetectorLooks,
			"method":           MethodLooks,
			"icon_looks":       LooksMatched,
			"looks_icon":       hit.Icon,
			"looks_score":      math.Round(hit.Score*1000) / 1000,
			"favicon_data_url": dataURL,
		},
		CurateState: CuratePending,
	}
	if hash, ok := probe.faviconHash(ctx, port); ok {
		r.RawFingerprint["favicon_mmh3"] = hash
	}
	if err := o.store.InsertResult(r); err != nil {
		slog.Error("discovery: failed to persist icon-look result",
			"component", "discovery", "scan_id", scanID,
			"host", probe.Host, "port", port, "error", err)
		return false
	}
	return true
}
