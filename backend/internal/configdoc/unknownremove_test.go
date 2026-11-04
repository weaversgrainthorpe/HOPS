package configdoc

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestRemoveUnknownFields_AllLevels(t *testing.T) {
	d := saveDash()
	known, _ := json.Marshal(d)
	d["top"] = 1
	d["settings"] = Obj{"zzz": 1}
	d["header"] = Obj{"zzz": 1}
	tab := d["tabs"].([]any)[0].(Obj)
	tab["tabx"] = 1
	kids := tabKids(d)
	kids[0].(Obj)["tilex"] = 1
	kids[0].(Obj)["statusCheck"].(Obj)["scx"] = 1
	folder := kids[1].(Obj)
	folder["folderx"] = 1
	folder["content"].(Obj)["children"].([]any)[0].(Obj)["nested"] = 1

	n := RemoveUnknownFields(d)
	if n != 8 {
		t.Errorf("removed %d, want 8", n)
	}
	if fs := UnknownFields(d); len(fs) != 0 {
		t.Errorf("left %v", whereList(fs))
	}
	// settings and header were created empty above; compare the rest.
	delete(d, "settings")
	delete(d, "header")
	got, _ := json.Marshal(d)
	var a, b any
	_ = json.Unmarshal(known, &a)
	_ = json.Unmarshal(got, &b)
	if !reflect.DeepEqual(a, b) {
		t.Errorf("known fields changed:\n%s\n%s", known, got)
	}
}

func TestRemoveUnknownFields_NoneIsZero(t *testing.T) {
	if n := RemoveUnknownFields(saveDash()); n != 0 {
		t.Errorf("removed %d", n)
	}
}
