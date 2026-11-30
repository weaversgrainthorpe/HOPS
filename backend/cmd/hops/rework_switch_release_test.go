//go:build !dev

package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// A build without the dev tag runs nothing new while batch 3 is unfinished (controller, 2026-11-30, Q3): the
// start-up page says it can't run yet and what to do, and HOPS never opens (or makes) its database.
func TestReleaseBuildCantRunYet(t *testing.T) {
	dir := t.TempDir()
	e := reworkNotFinished(dir)
	if !strings.Contains(e.Lead, "This build of HOPS can't run yet: the change to how it stores your data isn't finished") ||
		len(e.Steps) != 1 || !strings.Contains(e.Steps[0], "start the release of HOPS you had before") ||
		!strings.Contains(e.Steps[0], "https://github.com/weaversgrainthorpe/HOPS/releases") || len(e.Files) != 0 {
		t.Fatalf("%+v", e)
	}
	if exists(filepath.Join(dir, "hops.db")) {
		t.Fatal("the database was made")
	}
	if e := reworkNotFinished(filepath.Dir(olderData(t, ""))); len(e.Files) != 1 {
		t.Fatalf("the data's file isn't named: %+v", e)
	}
}
