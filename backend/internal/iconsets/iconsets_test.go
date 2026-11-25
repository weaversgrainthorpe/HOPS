package iconsets

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"strings"
	"testing"
)

func TestCounts(t *testing.T) {
	for _, tc := range []struct {
		prefix string
		min    int
	}{{"mdi", 7000}, {"simple-icons", 3000}, {"fa6-solid", 1300}, {"fa6-regular", 150}, {"fa6-brands", 450}} {
		n, err := Count(tc.prefix)
		if err != nil {
			t.Fatal(err)
		}
		if n < tc.min {
			t.Errorf("%s: only %d icons", tc.prefix, n)
		}
	}
	if _, err := Count("logos"); err == nil {
		t.Error("logos is not a set HOPS includes")
	}
}

func TestSubset(t *testing.T) {
	raw, err := Subset("fa6-brands", []string{"github", "github-square", "no-such-icon"})
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Prefix   string                     `json:"prefix"`
		Icons    map[string]json.RawMessage `json:"icons"`
		Aliases  map[string]json.RawMessage `json:"aliases"`
		NotFound []string                   `json:"not_found"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Prefix != "fa6-brands" || out.Icons["github"] == nil {
		t.Fatalf("github missing: %s", raw)
	}
	// An alias comes with the icon it points at.
	if out.Aliases["github-square"] == nil || out.Icons["square-github"] == nil {
		t.Errorf("alias not resolved: %s", raw)
	}
	if len(out.NotFound) != 1 || out.NotFound[0] != "no-such-icon" {
		t.Errorf("not_found = %v", out.NotFound)
	}
	if _, err := Subset("logos", []string{"x"}); err == nil {
		t.Error("only the sets HOPS includes are served")
	}
}

// Task 171: Material Design Icons and Simple Icons are built in, whole, and sent by HOPS itself.
func TestSubset_MaterialDesignAndSimpleIcons(t *testing.T) {
	for _, tc := range []struct{ prefix, name string }{{"mdi", "server"}, {"mdi", "test-tube"}, {"simple-icons", "github"}, {"simple-icons", "plex"}} {
		raw, err := Subset(tc.prefix, []string{tc.name})
		if err != nil {
			t.Fatalf("%s: %v", tc.prefix, err)
		}
		var out struct {
			Prefix string                     `json:"prefix"`
			Icons  map[string]json.RawMessage `json:"icons"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		if out.Prefix != tc.prefix || out.Icons[tc.name] == nil {
			t.Errorf("%s:%s missing: %.200s", tc.prefix, tc.name, raw)
		}
	}
}

func TestPrefixes_TheSetsHOPSIncludes(t *testing.T) {
	want := "mdi simple-icons fa6-solid fa6-regular fa6-brands"
	if got := strings.Join(Prefixes, " "); got != want {
		t.Errorf("Prefixes = %q, want %q", got, want)
	}
	for _, p := range Prefixes {
		if !IsPrefix(p) {
			t.Errorf("IsPrefix(%q) = false", p)
		}
	}
}

// The start-up check reads every embedded set through (the gzip checksum included) and says which
// one is missing or damaged, never passing over one.
func TestCheck(t *testing.T) {
	if err := Check(); err != nil {
		t.Fatalf("the embedded sets: %v", err)
	}
	gz := func(s string) []byte {
		var b bytes.Buffer
		zw := gzip.NewWriter(&b)
		_, _ = zw.Write([]byte(s))
		_ = zw.Close()
		return b.Bytes()
	}
	good := gz(`{"prefix":"mdi","icons":{"a":{"body":"<path/>"}}}`)
	damaged := append([]byte{}, good...)
	damaged[len(damaged)-6] ^= 0xff // the checksum no longer matches
	for _, tc := range []struct {
		name string
		data []byte
		want string
	}{
		{"missing", nil, "missing"},
		{"not gzip", []byte("plain"), "damaged"},
		{"checksum", damaged, "damaged"},
		{"wrong set", gz(`{"prefix":"logos","icons":{}}`), "damaged"},
		{"not json", gz(`nope`), "damaged"},
	} {
		err := checkOne("mdi", tc.data, tc.data != nil)
		if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "Material Design") {
			t.Errorf("%s: err = %v, want it to name Material Design and say %q", tc.name, err, tc.want)
		}
	}
	if err := checkOne("mdi", good, true); err != nil {
		t.Errorf("a good set: %v", err)
	}
}

func TestLabel(t *testing.T) {
	for p, want := range map[string]string{"mdi": "Material Design", "simple-icons": "Simple Icons", "fa6-solid": "Font Awesome", "fa6-brands": "Font Awesome"} {
		if got := Label(p); got != want {
			t.Errorf("Label(%q) = %q, want %q", p, got, want)
		}
	}
}
