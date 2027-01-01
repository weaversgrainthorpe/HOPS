package store

import (
	"context"
	"fmt"
	"strings"
)

// The computers paired with the HOPS helper after a restore (Task 9.64; owner, 2027-01-01). They go back with the data
// (decision 10), and a helper stops for good once HOPS no longer knows it, so the restore's report names each computer
// the restore dropped and each it brought back. Two pairings are the same when their ids are: a computer added again
// is another pairing, whatever its name.

// The report's lines about a computer (Subject: its name).
const (
	ItemComputerDropped = "computer-dropped" // paired before the restore, not in the backup
	ItemComputerBack    = "computer-back"    // in the backup, not paired before the restore
)

func computerDroppedWords(it NoticeItem) string {
	return quoted(it.Subject) + " isn't in HOPS any more: you added it after this backup was made. To use it again, add it in " +
		"Settings › HOPS helpers"
}

func computerBackWords(it NoticeItem) string {
	return quoted(it.Subject) + " is back in Settings › HOPS helpers. If it shows as Offline, restart that computer. If you don't " +
		"want it, remove it there"
}

// pairedComputer is a paired computer as a restore compares it.
type pairedComputer struct{ id, name string }

// readComputers reads the paired computers, by name.
func readComputers(ctx context.Context, q querier) ([]pairedComputer, error) {
	var out []pairedComputer
	if err := eachRow(ctx, q, `SELECT id, name FROM helpers ORDER BY name COLLATE NOCASE, id`, func(s scanner) error {
		var c pairedComputer
		if err := s.Scan(&c.id, &c.name); err != nil {
			return err
		}
		out = append(out, c)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("reading the paired computers: %w", err)
	}
	return out, nil
}

// computersChanged are the report's lines for each computer paired before the restore (today) that the backup, in
// staged, doesn't have, and each the backup has that wasn't paired. A dropped computer whose name HOPS still lists, and
// one brought back in its place, get no line: that name isn't gone, and the computer itself has the dropped pairing, so
// restarting it doesn't link it.
func computersChanged(ctx context.Context, staged querier, today []pairedComputer) ([]NoticeItem, error) {
	restored, err := readComputers(ctx, staged)
	if err != nil {
		return nil, err
	}
	dropped, back := computersNotIn(today, restored), computersNotIn(restored, today)
	return append(computerLines(ItemComputerDropped, dropped, restored), computerLines(ItemComputerBack, back, dropped)...), nil
}

// computersNotIn are the computers in a whose pairing isn't in b.
func computersNotIn(a, b []pairedComputer) []pairedComputer {
	ids := map[string]bool{}
	for _, c := range b {
		ids[c.id] = true
	}
	var out []pairedComputer
	for _, c := range a {
		if !ids[c.id] {
			out = append(out, c)
		}
	}
	return out
}

// computerLines is a line of kind for each name in list (one for computers of the same name: the lines would read the
// same), except a name also in untrueFor, capitals aside, as Settings › HOPS helpers compares names.
func computerLines(kind string, list, untrueFor []pairedComputer) []NoticeItem {
	skip := map[string]bool{}
	for _, c := range untrueFor {
		skip[strings.ToLower(c.name)] = true
	}
	var out []NoticeItem
	for _, c := range list {
		if !skip[strings.ToLower(c.name)] {
			out = append(out, NoticeItem{Kind: kind, Subject: c.name})
		}
		skip[strings.ToLower(c.name)] = true
	}
	return out
}
