package api

import (
	"errors"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Task 171: the built-in icon sets are read through at start. Whole sets show no notice.
func TestIconSetsCheck_WholeSetsNoNotice(t *testing.T) {
	r, _, _ := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	if r.iconSetsProblem != "" {
		t.Fatalf("start-up recorded an icon set problem: %s", r.iconSetsProblem)
	}
	if _, ok := r.iconSetsNotice(); ok {
		t.Fatal("whole icon sets show a notice")
	}
}

// A set that can't be read at start is never silent: a sticky warning for the admin, in plain words,
// saying which set and what the user sees meanwhile (HOPS's generic icon).
func TestIconSetsCheck_DamagedSetIsAStickyNotice(t *testing.T) {
	r, _, db := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	r.checkIconSets(func() error {
		return errors.Join(errors.New("the Material Design icons are damaged in this build (its checksum doesn't match)"),
			errors.New("the Simple Icons icons are missing from this build"))
	})
	n, ok := r.iconSetsNotice()
	if !ok || !n.Sticky || n.Level != "warning" {
		t.Fatalf("iconSetsNotice = %+v, %v", n, ok)
	}
	for _, want := range []string{"Material Design", "Simple Icons", "generic icon", "Settings › Logs"} {
		if !strings.Contains(n.Text, want) {
			t.Errorf("notice %q doesn't say %q", n.Text, want)
		}
	}
	if strings.Contains(n.Text, "\n") {
		t.Errorf("notice text has a line break: %q", n.Text)
	}
	stored, err := configdoc.Load(db)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range r.currentNotices(stored) {
		found = found || c.ID == noticeIconSetsDamaged
	}
	if !found {
		t.Fatal("the icon set notice is not in the current notices")
	}
}
