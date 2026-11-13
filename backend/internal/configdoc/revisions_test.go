package configdoc

import "testing"

func TestRaiseRevisionsPastAFloor(t *testing.T) {
	doc := Obj{"dashboards": []any{
		Obj{"id": "a", "revision": float64(1)},
		Obj{"id": "b", "revision": float64(9)},
		Obj{"id": "c", "revision": 3},
		Obj{"id": "d"}, // unreadable: raised too
	}}
	if h := HighestRevision(doc); h != 9 {
		t.Fatalf("HighestRevision = %d, want 9", h)
	}
	if n := RaiseRevisions(doc, 5); n != 3 {
		t.Fatalf("raised %d, want 3", n)
	}
	want := map[string]int{"a": 6, "b": 9, "c": 6, "d": 6}
	for _, d := range doc["dashboards"].([]any) {
		m := d.(Obj)
		if n, _ := revisionOf(m); n != want[m["id"].(string)] {
			t.Errorf("%v: revision %v, want %d", m["id"], m["revision"], want[m["id"].(string)])
		}
	}
	if HighestRevision(Obj{}) != 0 {
		t.Error("no dashboards: want 0")
	}
}
