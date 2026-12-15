package api

import (
	"net/http"
	"testing"
)

// Pentest 2026-11-21: the three kinds of category share the same hygiene.
// I1: invisible bidi and zero-width characters are removed from names (the cap on your own categories:
// store TestCategoryLimit).

const rlo, zwsp = "‮", "​"

// pictureCategoryName adds a category to an icon or background category list on the tables and reads its name back
// from the list ("" when the add was refused).
func pictureCategoryName(t *testing.T, h http.Handler, session, csrf, list, name string) string {
	t.Helper()
	code, added := send(t, h, http.MethodPost, list, map[string]any{"name": name}, session, csrf)
	if code != http.StatusOK {
		return ""
	}
	_, got, _ := getJSON(t, h, list, session)
	cats, _ := got["categories"].([]any)
	for _, c := range cats {
		if m := c.(map[string]any); m["ref"] == added["ref"] {
			n, _ := m["name"].(string)
			return n
		}
	}
	t.Fatalf("%s: %v not listed: %v", list, added, got)
	return ""
}

func TestCategoryNamesLoseInvisibleCharacters(t *testing.T) {
	dirty := rlo + "nimdA" + zwsp + " lab"
	_, th, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, th)
	for _, list := range []string{"/api/icon-categories", "/api/backgrounds/categories"} {
		if got := pictureCategoryName(t, th, session, csrf, list, dirty); got != "nimdA lab" {
			t.Errorf("%s: %q", list, got)
		}
		// Only invisible characters: empty, refused.
		if code, _ := send(t, th, http.MethodPost, list, map[string]any{"name": zwsp + rlo}, session, csrf); code != http.StatusBadRequest {
			t.Errorf("%s: an invisible-only name: %d", list, code)
		}
	}
	// Discovery's categories are on the tables (3.7b b13): the same names, read back from the list.
	tc := newClient(t, th)
	if ref := addCategory(t, tc, dirty, ""); listedCategory(t, tc, ref)["name"] != "nimdA lab" {
		t.Errorf("discovery category: %v", listedCategory(t, tc, ref))
	}
	if code, _ := tc.do("POST", dcPath, map[string]any{"name": zwsp + rlo}); code != 400 {
		t.Errorf("invisible-only discovery name: %d", code)
	}
}

// Fix round 1 (review Minor 9): emoji stay whole. The zero-width joiner,
// variation selectors and tag characters are kept; only the bidi controls,
// U+200B and U+FEFF go.
func TestCategoryNamesKeepEmoji(t *testing.T) {
	_, th, _ := tablesInstall(t, "v2_basic.v31.json")
	tc := newClient(t, th)
	session, csrf := loginTestUserWithCSRF(t, th)
	for i, name := range []string{
		"👨\u200d💻 Dev", // a ZWJ sequence
		"❤\ufe0f Fav",  // a variation selector
		"🏴\U000e0067\U000e0062\U000e0073\U000e0063\U000e0074\U000e007f Scotland", // tag characters (the flag)
		"🇬🇧 UK",
	} {
		if got := listedCategory(t, tc, addCategory(t, tc, name, ""))["name"]; got != name {
			t.Errorf("discovery %d: %q, want %q", i, got, name)
		}
		if got := pictureCategoryName(t, th, session, csrf, "/api/backgrounds/categories", name); got != name {
			t.Errorf("background %d: %q, want %q", i, got, name)
		}
	}
	// The ones that go: every bidi control, U+200B and U+FEFF.
	dirty := "\u200eA\u200fB\u202aC\u202bD\u202cE\u202dF\u202eG\u2066H\u2067I\u2068J\u2069K\u200bL\ufeffM"
	if got := listedCategory(t, tc, addCategory(t, tc, dirty, ""))["name"]; got != "ABCDEFGHIJKLM" {
		t.Errorf("stripped: %q", got)
	}
	if got := pictureCategoryName(t, th, session, csrf, "/api/icon-categories", dirty); got != "ABCDEFGHIJKLM" {
		t.Errorf("icon category stripped: %q", got)
	}
}
