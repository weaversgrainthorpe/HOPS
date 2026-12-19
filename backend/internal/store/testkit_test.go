package store

import (
	"sort"
	"strings"
)

// Conveniences only tests use, over the paths HOPS itself takes.

// oldFileWords names an old file or folder (its path in the data folder) as the admin knows it.
func oldFileWords(rel string) string { return oldFilesOf(rel, some{1}) }

// builtInDetectorKeys are the keys of the built-in detectors a changed copy can be made of, in HOPS's order.
func builtInDetectorKeys() []string {
	loadBuiltInDetectors()
	return append([]string(nil), builtInDetectorOrder...)
}

// sortedWarningKinds is every warning kind HOPS names, sorted.
func sortedWarningKinds() []string {
	out := make([]string, 0, len(warningKinds))
	for k := range warningKinds {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Type is the column's declared type (INTEGER, REAL, TEXT or BLOB).
func (c Col) Type() string { return strings.Fields(c.Decl)[0] }
