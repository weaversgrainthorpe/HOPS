package iconnames

import "testing"

func TestKnown(t *testing.T) {
	for name, want := range map[string]bool{
		"mdi:server": true, "mdi:folder": true, "mdi:flask": true, "simple-icons:github": true,
		"fa6-solid:gauge-high": true, "fa6-regular:file-lines": true, "fa6-brands:github": true, "fa6-regular:gauge-high": false,
		"mdi:nope-not-an-icon": false, "mdi:": false, "": false,
	} {
		got, err := Known(name)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("Known(%q) = %v, want %v", name, got, want)
		}
	}
	if !Checked("mdi:x") || !Checked("simple-icons:x") || !Checked("fa6-brands:x") || Checked("fa:x") || Checked("nocolon") {
		t.Error("Checked")
	}
	if len(names) < 10000 {
		t.Errorf("only %d names", len(names))
	}
}
