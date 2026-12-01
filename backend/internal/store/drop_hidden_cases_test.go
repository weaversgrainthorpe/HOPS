package store

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"sort"
	"testing"
)

// The shared drop cases (testdata/drop_hidden_cases.json): DropHidden leaves out exactly the listed values. The
// browser's test twin (frontend/src/test/dropHidden.ts) reads the same file, so the editor's output is checked
// against the server's own rules (review 4 follow-up, 2026-12-01).
func TestDropHiddenCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/drop_hidden_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Cases []struct {
			Name      string          `json:"name"`
			Dashboard json.RawMessage `json:"dashboard"`
			Dropped   []string        `json:"dropped"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Cases) < 5 {
		t.Fatalf("only %d cases", len(file.Cases))
	}
	for _, c := range file.Cases {
		var d Dashboard
		if err := json.Unmarshal(c.Dashboard, &d); err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		before := asTree(t, &d)
		said := DropHidden(&d)
		after := asTree(t, &d)
		got := changedPaths(before, after, "")
		sort.Strings(got)
		want := append([]string{}, c.Dropped...)
		sort.Strings(want)
		if len(got) == 0 {
			got = nil
		}
		if len(want) == 0 {
			want = nil
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: dropped %v, want %v", c.Name, got, want)
		}
		if (len(said) == 0) != (len(want) == 0) {
			t.Errorf("%s: said %v for %v", c.Name, said, want)
		}
	}
}

func asTree(t *testing.T, d *Dashboard) any {
	t.Helper()
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// changedPaths are the paths of before's values that after left out or changed (a leaf, or a list or object
// left out whole), in the browser twin's path form ("tabs[0].items[1].folder.contentSize").
func changedPaths(before, after any, at string) []string {
	switch b := before.(type) {
	case map[string]any:
		a, _ := after.(map[string]any)
		var out []string
		for k, v := range b {
			p := k
			if at != "" {
				p = at + "." + k
			}
			av, ok := a[k]
			if !ok {
				out = append(out, p)
				continue
			}
			out = append(out, changedPaths(v, av, p)...)
		}
		return out
	case []any:
		a, ok := after.([]any)
		if !ok || len(a) != len(b) {
			return []string{at}
		}
		var out []string
		for i := range b {
			out = append(out, changedPaths(b[i], a[i], fmt.Sprintf("%s[%d]", at, i))...)
		}
		return out
	}
	if !reflect.DeepEqual(before, after) {
		return []string{at}
	}
	return nil
}
