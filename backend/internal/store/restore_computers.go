package store

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// The computers paired with the HOPS helper after a restore (Task 9.64; owner, 2027-01-01). They go back with the data
// (decision 10), and a helper stops for good once HOPS no longer knows its pairing, so the restore's report names each
// computer whose pairing the restore changed. Two pairings are the same when their id and their secret are: a computer
// added again has another id, or, when its helper was still there, the same id with another secret (PairHelper).

// The report's lines about the computers (Subject: a computer's name).
const (
	ItemComputerDropped = "computer-dropped" // paired before the restore, not in the backup
	ItemComputerAgain   = "computer-again"   // in the backup, but added again after it was made
	ItemComputerBack    = "computer-back"    // in the backup, not paired before the restore
	ItemComputersUnread = "computers-unread" // the ones paired before the restore couldn't be read (Detail: why)
)

func computerDroppedWords(it NoticeItem) string {
	return quoted(it.Subject) + " isn't in HOPS any more: you added it after this backup was made. To use it again, add it in " +
		"Settings › HOPS helpers"
}

// computerAgainWords keep the computer's tiles (Task 9.68; owner, 2027-01-01): HOPS removes no computer a tile uses, and
// refuses it added again over its helper, so the helper comes off first and the old entry goes last.
func computerAgainWords(it NoticeItem) string {
	return quoted(it.Subject) + " was added again after this backup was made, so it can't connect to HOPS now. To fix it and keep " +
		"its tiles: in Settings › HOPS helpers, click Manage › Uninstall the helper from " + it.Subject + ", run the command it " +
		"shows on that computer, then add the computer again. In edit mode, choose the " + quoted(it.Subject) + " without " +
		"\"(offline)\" as the Computer in each of its tiles, and save. Then remove the old one in Settings › HOPS helpers"
}

func computerBackWords(it NoticeItem) string {
	return quoted(it.Subject) + " is back in Settings › HOPS helpers. If it shows as Offline, restart that computer. If you don't " +
		"want it, remove it there"
}

func computersUnreadWords(NoticeItem) string {
	return "HOPS couldn't read which computers were paired before the restore, so it can't say which changed. Look at Settings › " +
		"HOPS helpers: add any that is missing, and restart any that shows as Offline"
}

// pairedComputer is a paired computer as a restore compares it. secret is the hash HOPS keeps: only compared, never said.
type pairedComputer struct {
	id, name, secret string
	pairedAt         int64
}

func (c pairedComputer) samePairing(o pairedComputer) bool {
	return c.id == o.id && c.secret == o.secret
}

// sameComputer: c and o may be one computer: the same id, or the same name, capitals aside, as Settings › HOPS helpers
// compares names.
func (c pairedComputer) sameComputer(o pairedComputer) bool {
	return c.id == o.id || strings.EqualFold(c.name, o.name)
}

// readComputers reads the paired computers, by name.
func readComputers(ctx context.Context, q querier) ([]pairedComputer, error) {
	var out []pairedComputer
	if err := eachRow(ctx, q, `SELECT id, name, secret_hash, paired_at FROM helpers ORDER BY name COLLATE NOCASE, id`, func(s scanner) error {
		var c pairedComputer
		if err := s.Scan(&c.id, &c.name, &c.secret, &c.pairedAt); err != nil {
			return err
		}
		out = append(out, c)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("reading the paired computers: %w", err)
	}
	return out, nil
}

// computersChanged are the report's lines for the computers whose pairing differs between before the restore (today) and
// the backup, in staged. A computer has its latest pairing, so when HOPS still lists it under another one, when each was
// paired tells which way the restore went: today's is the later, and it was added again after the backup; or the
// backup's is (the undo of such a restore), and the pairing it has is back.
func computersChanged(ctx context.Context, staged querier, today []pairedComputer) ([]NoticeItem, error) {
	restored, err := readComputers(ctx, staged)
	if err != nil {
		return nil, err
	}
	var dropped, again, back []NoticeItem
	said := map[string]bool{} // the restored computers an "added again" line is about, by id
	for _, c := range computersNotIn(today, restored) {
		listed, ok := latestOf(c, restored)
		switch {
		case !ok:
			dropped = append(dropped, NoticeItem{Kind: ItemComputerDropped, Subject: c.name})
		case c.pairedAt > listed.pairedAt:
			said[listed.id] = true
			again = append(again, NoticeItem{Kind: ItemComputerAgain, Subject: listed.name})
		}
	}
	for _, c := range computersNotIn(restored, today) {
		if !said[c.id] {
			back = append(back, NoticeItem{Kind: ItemComputerBack, Subject: c.name})
		}
	}
	return slices.Compact(slices.Concat(dropped, again, back)), nil // by name: computers of one name read the same
}

// computersNotIn are the computers in a whose pairing isn't in b.
func computersNotIn(a, b []pairedComputer) []pairedComputer {
	var out []pairedComputer
	for _, c := range a {
		if !slices.ContainsFunc(b, c.samePairing) {
			out = append(out, c)
		}
	}
	return out
}

// latestOf is the latest pairing in list of what may be the computer c; ok false: none.
func latestOf(c pairedComputer, list []pairedComputer) (latest pairedComputer, ok bool) {
	for _, o := range list {
		if c.sameComputer(o) && (!ok || o.pairedAt > latest.pairedAt) {
			latest, ok = o, true
		}
	}
	return latest, ok
}
