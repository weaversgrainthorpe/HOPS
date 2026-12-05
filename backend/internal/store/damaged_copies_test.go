package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A copy of a damaged database kept aside is listed with the time its name carries (UTC); one an older release
// named in its computer's clock (no Z) with its file's saved date.
func TestDamagedCopiesAreListedWithTheTimeTheyWereKept(t *testing.T) {
	dir := t.TempDir()
	saved := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	for _, n := range []string{"hops.db.damaged-2026-12-01_02-03-04Z", "hops.db.damaged-2026-12-01_02-03-04Z-2", "hops.db.damaged-2026-11-25_05-00-00", "hops.db.damaged-junk"} {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, saved, saved); err != nil {
			t.Fatal(err)
		}
	}
	s := NewBackupService(nil, dir, nil, nil)
	got, err := s.DamagedCopies()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]time.Time{
		"hops.db.damaged-2026-12-01_02-03-04Z":   time.Date(2026, 12, 1, 2, 3, 4, 0, time.UTC),
		"hops.db.damaged-2026-12-01_02-03-04Z-2": time.Date(2026, 12, 1, 2, 3, 4, 0, time.UTC),
		"hops.db.damaged-2026-11-25_05-00-00":    saved,
	}
	if len(got) != len(want) {
		t.Fatalf("listed: %+v", got)
	}
	for _, c := range got {
		if !c.KeptAt.Equal(want[c.Name]) {
			t.Fatalf("%s: kept at %v, want %v", c.Name, c.KeptAt, want[c.Name])
		}
	}
}
