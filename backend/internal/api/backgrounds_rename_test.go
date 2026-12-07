package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The 3.2 rename of the built-in background category "Uploaded" to "Uploads" (as on Settings ›
// Icons): fresh install, existing install (once, idempotent, nothing else touched), a name you
// changed, and a clash with one of your own categories.
func TestRenameUploadedBackgroundCategory(t *testing.T) {
	write := func(t *testing.T, v any) string {
		t.Helper()
		p := filepath.Join(t.TempDir(), "backgrounds.json")
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	read := func(t *testing.T, p string) map[string]any {
		t.Helper()
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	nameOf := func(m map[string]any, id string) string {
		for _, c := range m["categories"].([]any) {
			if c.(map[string]any)["id"] == id {
				return c.(map[string]any)["name"].(string)
			}
		}
		return ""
	}
	cats := func(extra ...map[string]any) map[string]any {
		list := []any{
			map[string]any{"id": "network", "name": "Network", "icon": "mdi:network"},
			map[string]any{"id": "uploaded", "name": "Uploaded", "icon": "mdi:folder-image"},
		}
		for _, e := range extra {
			list = append(list, e)
		}
		return map[string]any{
			"categories": list,
			"images":     []any{map[string]any{"id": "a", "name": "A", "url": "/backgrounds/a.jpg", "category": "uploaded", "source": "uploaded"}},
			"futureKey":  "kept",
		}
	}

	t.Run("fresh install: no file yet, the defaults say Uploads", func(t *testing.T) {
		dir := t.TempDir()
		p := filepath.Join(dir, "backgrounds.json")
		if err := renameUploadedBackgroundCategoryIn(p); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("no file should be written on a fresh install: %v", err)
		}
		found := false
		for _, c := range defaultCategories {
			if c.ID == "uploaded" {
				found = c.Name == "Uploads"
			}
		}
		if !found {
			t.Fatal(`the fresh seed's "uploaded" category should be named Uploads`)
		}
	})

	t.Run("existing install: renamed once, idempotent, nothing else changed", func(t *testing.T) {
		p := write(t, cats())
		if err := renameUploadedBackgroundCategoryIn(p); err != nil {
			t.Fatal(err)
		}
		m := read(t, p)
		if got := nameOf(m, "uploaded"); got != "Uploads" {
			t.Fatalf("name = %q, want Uploads", got)
		}
		if nameOf(m, "network") != "Network" || m["futureKey"] != "kept" {
			t.Fatalf("other data changed: %v", m)
		}
		if img := m["images"].([]any)[0].(map[string]any); img["category"] != "uploaded" {
			t.Fatalf("the id must not change: %v", img)
		}
		before, _ := os.ReadFile(p)
		if err := renameUploadedBackgroundCategoryIn(p); err != nil {
			t.Fatal(err)
		}
		after, _ := os.ReadFile(p)
		if !bytes.Equal(before, after) {
			t.Fatal("a second start should change nothing")
		}
		if ents, _ := os.ReadDir(filepath.Dir(p)); len(ents) != 1 {
			t.Fatalf("a temporary file was left behind: %v", ents)
		}
	})

	t.Run("a name you changed is left alone", func(t *testing.T) {
		c := cats()
		c["categories"].([]any)[1].(map[string]any)["name"] = "My pictures"
		p := write(t, c)
		before, _ := os.ReadFile(p)
		if err := renameUploadedBackgroundCategoryIn(p); err != nil {
			t.Fatal(err)
		}
		after, _ := os.ReadFile(p)
		if !bytes.Equal(before, after) {
			t.Fatal("a changed name must be left alone")
		}
	})

	t.Run("your own category is already called Uploads: the built-in keeps its old name, and a warning names it", func(t *testing.T) {
		var logs bytes.Buffer
		prev := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
		defer slog.SetDefault(prev)
		p := write(t, cats(map[string]any{"id": "mine", "name": "uploads", "icon": "mdi:folder"}))
		if err := renameUploadedBackgroundCategoryIn(p); err != nil {
			t.Fatal(err)
		}
		m := read(t, p)
		if nameOf(m, "uploaded") != "Uploaded" || nameOf(m, "mine") != "uploads" {
			t.Fatalf("names changed: %v", m["categories"])
		}
		if s := logs.String(); !strings.Contains(s, "level=WARN") || !strings.Contains(s, "taken_by=uploads") || !strings.Contains(s, "wanted=Uploads") {
			t.Fatalf("want a WARN naming the clash, got %q", s)
		}
	})

	t.Run("an unreadable file is an error (shown as a notice), and is left as it was", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "backgrounds.json")
		if err := os.WriteFile(p, []byte("{not json"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := renameUploadedBackgroundCategoryIn(p); err == nil {
			t.Fatal("want an error")
		}
		r := &Router{bgRenameErr: errors.New("boom")}
		if n, ok := r.bgRenameNotice(); !ok || !strings.Contains(n.Detail, "boom") || n.Level != "warning" ||
			!strings.Contains(n.Text, "Then restart HOPS (Settings › Global settings › Restart HOPS).") || !strings.Contains(n.Text, "About HOPS") {
			t.Fatalf("notice = %+v", n)
		}
	})

	// Review 3.6c list r7, R7-3: plain words in the text, never Go's error or a path; those are behind Details.
	t.Run("a failed rename's notice says why in plain words, with the raw error behind Details", func(t *testing.T) {
		path := "/srv/hops-data/backgrounds.json"
		err := fmt.Errorf("couldn't read %s to rename the Uploaded background category: %w", path,
			&os.PathError{Op: "open", Path: path, Err: os.ErrPermission})
		n, ok := (&Router{bgRenameErr: err}).bgRenameNotice()
		want := `HOPS couldn't rename the background category "Uploaded" to "Uploads" when it started: HOPS isn't allowed ` +
			`to use a file in its data folder. Your backgrounds are fine; the category keeps its old name. Check that HOPS ` +
			`can read and write its data folder (About HOPS, the ⓘ in the top bar, or in its ☰ menu, shows where it is). Then restart HOPS ` +
			`(Settings › Global settings › Restart HOPS).`
		if !ok || n.Text != want || n.Detail != err.Error() {
			t.Fatalf("notice:\n got %+v\nwant text %q", n, want)
		}
		for _, raw := range []string{path, "open ", "permission denied"} {
			if strings.Contains(n.Text, raw) {
				t.Errorf("the text carries %q: %q", raw, n.Text)
			}
		}
		t.Logf("NOTICE the background category rename failed at start-up: %s", n.Text)
	})
}
