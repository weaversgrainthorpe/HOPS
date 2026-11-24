package discovery

// A file check's page match (Task 160): a name and an address of the file
// that show the same app are one site, whatever the file is (a Caddyfile,
// Caddy's JSON config, nginx, notes, a list). Proxy pairs read from the file
// (fileproxy.go) come first; this covers only what they didn't.
//
// Once every row of the check is known, each row by address is compared with
// each row by name by HOPS's one rule for "the same app" (sameAppPage, the
// rule Your domain uses): the detector that named the app on the address's
// page recognises the name's page by its content. Only the pages the check
// already fetched are compared; nothing is fetched again.
//
//   - A clear one-to-one match (the address matches only that name, and the
//     name only that address) that is also the same site by sameSiteRows
//     (the same title, and the same icon when both declare one) folds the address into the name's row, as a
//     proxy pair does: the address is in the "same site" group and the
//     name's row says it.
//   - Anything less clear (two addresses of one app and one name, one
//     address and two names, the same app with another title) is never folded: the address's row says which
//     names it may be the same site as.
//   - Rows by name and rows by address left with no link and nothing said
//     (neither from the file's layout nor by page) are said in the check's
//     notes: NoLink when nothing at all was linked, else Unlinked with how
//     many rows are left, so a site listed twice is never silent.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/url"
	"slices"
	"strings"
)

// unlinkedText is what the check's notes say when some names and addresses
// were linked but n rows by name and by address were left with no link.
func unlinkedText(n int) string {
	return fmt.Sprintf("HOPS couldn't tell which name goes to which address for %d of the sites in this file, so some may be listed twice: once by name and once by address.", n)
}

// NoLinkText is what the check's notes say when it had rows by name and rows
// by address and linked none of them (FileCheckSummary.NoLink).
const NoLinkText = "HOPS couldn't tell which name goes to which address in this file, so a site may be listed twice: once by name and once by address."

// maxMaybeSame: the most names an address row lists as "may be the same site
// as" (the rest are counted, maybeSameMore).
const maxMaybeSame = 10

// fileRowSaveFailed: the page match couldn't save a change to the rows.
const fileRowSaveFailed = "HOPS couldn't save which addresses in your file are the same site as a name, so a site may be listed twice. Details are in Settings › Logs."

// fileRowSeen is a row the check saved, with what its page showed.
type fileRowSeen struct {
	res              *Result
	a                FileAddress
	det              *httpFingerprintDetector // the app its page showed (nil: none HOPS knows)
	snap             *HTTPSnapshot
	final            *url.URL // where the page answered (for its declared icon)
	alts             []string // its other paths, offered in its address box
	checkedAlts      []string
	byName, pathWord bool
	// paired: in a proxy pair read from the file (a name that forwards, or
	// an address checked because its name gave no site): the file's pair wins.
	paired bool
}

// sameSiteText is a.Host[:port] as a name's row says it (as behind's notes).
func sameSiteText(a FileAddress) string {
	return FileAddressText(FileAddress{Host: a.Host, Port: a.Port})
}

// sameAppRows: the address row's app is the one the name row's page shows,
// by sameAppPage (no app named on the address: nothing to compare).
func sameAppRows(addr, name *fileRowSeen) bool {
	return addr.det != nil && name.snap != nil && sameAppPage(*addr.det, name.snap)
}

// sameSiteRows is the stricter test a fold needs (Task 160 ruling): two
// machines can run the same app (two Proxmox nodes), so the same app alone
// never makes an address and a name one site. They must show the same app
// (sameAppRows), the same page title (trimmed, case-insensitive; a page
// with no title never folds) and, when both pages declare an icon, the same
// icon (its path, as the hosts differ). Same app but not this: "may be the
// same site", never folded.
func sameSiteRows(addr, name *fileRowSeen) bool {
	if !sameAppRows(addr, name) || addr.snap == nil {
		return false
	}
	at, nt := strings.TrimSpace(extractHTMLTitle(addr.snap.Body)), strings.TrimSpace(extractHTMLTitle(name.snap.Body))
	if at == "" || !strings.EqualFold(at, nt) {
		return false
	}
	ai, ni := pageIconPath(addr), pageIconPath(name)
	return ai == "" || ni == "" || ai == ni
}

// pageIconPath is the path (and query) of the icon a row's page declares, ""
// when it declares none.
func pageIconPath(s *fileRowSeen) string {
	if s.final == nil {
		return ""
	}
	u := DeclaredPageIcon(s.snap, s.final, nil)
	if u == nil {
		return ""
	}
	return u.EscapedPath() + "?" + u.RawQuery
}

// pageMatches is, for each address row, the name rows that show the same app,
// and for each name row the address rows; rows in a pair from the file and
// rows found by trying a path word are left out.
func pageMatches(rows []*fileRowSeen) (byAddr, byName map[*fileRowSeen][]*fileRowSeen) {
	byAddr, byName = map[*fileRowSeen][]*fileRowSeen{}, map[*fileRowSeen][]*fileRowSeen{}
	var names, addrs []*fileRowSeen
	for _, s := range rows {
		switch {
		case s.pathWord || s.paired:
		case s.byName:
			names = append(names, s)
		default:
			addrs = append(addrs, s)
		}
	}
	for _, a := range addrs {
		for _, n := range names {
			if sameAppRows(a, n) {
				byAddr[a] = append(byAddr[a], n)
				byName[n] = append(byName[n], a)
			}
		}
	}
	return byAddr, byName
}

// linkByPage folds each address that is clearly the same site as one name
// into that name's row, notes the unclear ones on their rows, and says when
// rows by name and rows by address were left with no link and nothing said
// (NoLink: none linked at all; Unlinked: how many were left).
func (r *fileCheckRun) linkByPage() {
	r.mu.Lock()
	rows := slices.Clone(r.seen)
	r.mu.Unlock()
	slices.SortFunc(rows, func(x, y *fileRowSeen) int { return strings.Compare(x.res.SuggestedURL, y.res.SuggestedURL) })
	byAddr, byName := pageMatches(rows)

	folded, linked := 0, map[*fileRowSeen]bool{}
	for _, a := range rows {
		names := byAddr[a]
		if len(names) == 0 {
			continue
		}
		// Linked or said on its row ("may be the same site as"): never silent.
		linked[a] = true
		for _, n := range names {
			linked[n] = true
		}
		if len(names) == 1 && len(byName[names[0]]) == 1 && sameSiteRows(a, names[0]) && r.fold(a, names[0]) {
			folded++
			continue
		}
		r.noteMaybeSame(a, names)
	}

	// Rows left with no link and nothing said: a name not paired by the
	// file nor matched by page, an address likewise (one checked because its
	// paired name gave no site says so on its row).
	var leftNames, leftAddrs int
	for _, s := range rows {
		if s.pathWord || s.paired || linked[s] {
			continue
		}
		if s.byName {
			leftNames++
		} else {
			leftAddrs++
		}
	}
	r.mu.Lock()
	if leftNames > 0 && leftAddrs > 0 {
		if r.sum.BehindProxy == 0 && len(linked) == 0 {
			r.sum.NoLink = true
		} else {
			r.sum.Unlinked = leftNames + leftAddrs
		}
	}
	r.mu.Unlock()
	if folded > 0 {
		slog.Info("discovery file check: addresses linked to a name by their page", "component", "discovery", "scan_id", r.scanID, "linked", folded)
	}
}

// fold makes address row a part of name row n: the address row is removed
// and the name's row says the address (sameSite) and offers its other paths.
// It reports whether it did (not when the address's row was already added as
// a tile, or the change couldn't be saved: then both rows stay, and the
// address's row says it may be the same site).
func (r *fileCheckRun) fold(a, n *fileRowSeen) bool {
	fp := maps.Clone(n.res.RawFingerprint)
	text := sameSiteText(a.a)
	same, _ := fp["sameSite"].([]string)
	fp["sameSite"] = append(slices.Clone(same), text)
	paths, _ := fp["paths"].([]string)
	paths = slices.Clone(paths)
	if u, err := url.Parse(a.res.SuggestedURL); err == nil && u.Path != "" && u.Path != "/" {
		paths = append(paths, a.res.SuggestedURL) // the address's own link, when it is a path
	}
	paths = append(paths, a.alts...)
	if len(paths) > 0 {
		fp["paths"] = paths
	}
	if len(a.checkedAlts) > 0 {
		checked, _ := fp["pathsChecked"].([]string)
		fp["pathsChecked"] = append(slices.Clone(checked), a.checkedAlts...)
	}
	done, err := r.o.store.foldFileRow(r.scanID, a.res.ID, n.res.ID, fp)
	if err != nil {
		slog.Error("discovery: file check couldn't fold an address into its name's row", "component", "discovery", "scan_id", r.scanID, "error", err)
		r.o.addWarning(r.scanID, fileRowSaveFailed)
		return false
	}
	if !done {
		return false // already added as a tile: it stays a row of its own
	}
	n.res.RawFingerprint = fp
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sum.Rows--
	r.sum.SameSite++
	// Its other paths were offered in the address's row: now in the name's.
	was, now := OtherPathText+a.res.SuggestedURL, OtherPathText+n.res.SuggestedURL
	for i := range r.entries {
		if r.entries[i].group == FileGroupOtherPath && r.entries[i].Reason == was {
			r.entries[i].Reason = now
		}
	}
	r.entries = append(r.entries, fileGroupEntry{group: FileGroupSameSite, FileEntry: FileEntry{Address: FileAddressText(a.a), Reason: n.a.Host}})
	return true
}

// noteMaybeSame says on an address's row the names it may be the same site
// as (their links, at most maxMaybeSame, the rest counted).
func (r *fileCheckRun) noteMaybeSame(a *fileRowSeen, names []*fileRowSeen) {
	var links []string
	for _, n := range names {
		links = append(links, n.res.SuggestedURL)
	}
	fp := maps.Clone(a.res.RawFingerprint)
	fp["maybeSame"] = links[:min(len(links), maxMaybeSame)]
	if more := len(links) - maxMaybeSame; more > 0 {
		fp["maybeSameMore"] = more
	}
	if err := r.o.store.setFileRowFingerprint(r.scanID, a.res.ID, fp); err != nil {
		slog.Error("discovery: file check couldn't note a possible same site", "component", "discovery", "scan_id", r.scanID, "error", err)
		r.o.addWarning(r.scanID, fileRowSaveFailed)
		return
	}
	a.res.RawFingerprint = fp
}

// foldFileRow removes a file check's address row and replaces its name row's
// raw fingerprint, in one transaction. done is false (nothing changed) when
// the address row was already added as a tile.
func (s *Store) foldFileRow(scanID, addrID, nameID string, nameFP map[string]interface{}) (done bool, err error) {
	b, err := json.Marshal(nameFP)
	if err != nil {
		return false, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	res, err := tx.Exec(`DELETE FROM scan_results WHERE id = ? AND scan_id = ? AND curate_state != ?`, addrID, scanID, CuratePromoted)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		_ = tx.Rollback()
		return false, nil
	}
	if err = updateRawFingerprint(tx, scanID, nameID, b); err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// setFileRowFingerprint replaces one row's raw fingerprint.
func (s *Store) setFileRowFingerprint(scanID, id string, fp map[string]interface{}) error {
	b, err := json.Marshal(fp)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if err := updateRawFingerprint(tx, scanID, id, b); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func updateRawFingerprint(tx *sql.Tx, scanID, id string, b []byte) error {
	res, err := tx.Exec(`UPDATE scan_results SET raw_fingerprint = ? WHERE id = ? AND scan_id = ?`, string(b), id, scanID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("the row is gone")
	}
	return nil
}
