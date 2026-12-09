package iconsets

import (
	"bytes"
	"compress/gzip"
	"testing"
)

func gz(t *testing.T, s string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	if _, err := w.Write([]byte(s)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// The embedded list gives Material Design and Font Awesome icons their packages' own categories; Font Awesome's
// three styles are one Source; Simple Icons has none.
func TestCategoriesOfTheEmbeddedSets(t *testing.T) {
	if err := CheckCategories(); err != nil {
		t.Fatal(err)
	}
	cats, err := CategoriesOf("mdi:account")
	if err != nil || len(cats) == 0 {
		t.Fatalf("mdi:account: %v %v, want its categories", cats, err)
	}
	if cats, _ := CategoriesOf("simple-icons:github"); len(cats) != 0 {
		t.Fatalf("a Simple Icons icon has no set category, got %v", cats)
	}
	// Iconoir's icons have their package's own categories too (Task R3.6c-IC).
	if cats, err := CategoriesOf("iconoir:internet"); err != nil || len(cats) == 0 || cats[0] != "Communication" {
		t.Fatalf("iconoir:internet: %v %v, want its categories (Communication)", cats, err)
	}
	for _, src := range []string{"mdi", "font-awesome", "iconoir"} {
		names, err := CategoryNames(src)
		if err != nil || len(names) < 5 {
			t.Fatalf("%s: %d categories (%v), want its own", src, len(names), err)
		}
		for i := 1; i < len(names); i++ {
			if !lessFold(names[i-1], names[i]) {
				t.Fatalf("%s categories not A–Z: %q before %q", src, names[i-1], names[i])
			}
		}
	}
	if names, _ := CategoryNames("simple-icons"); len(names) != 0 {
		t.Fatalf("Simple Icons has no categories of its own, got %v", names)
	}
}

// A list that can't be read, or holds nothing, is an error: never "no categories" (R2).
func TestCategoriesUnreadableIsAnError(t *testing.T) {
	for name, packed := range map[string][]byte{
		"not gzip":     []byte("plain text"),
		"empty":        gz(t, ""),
		"unknown line": gz(t, "nope\n"),
		"unknown set":  gz(t, "zz:icon\tThings\n"),
	} {
		if _, _, err := readCategories(packed); err == nil {
			t.Errorf("%s: read without an error", name)
		}
	}
	of, names, err := readCategories(gz(t, "fa6-solid:cat\tAnimals\nfa6-regular:cat\tAnimals\tNature\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(of["fa6-regular:cat"]) != 2 || len(names["font-awesome"]) != 2 {
		t.Fatalf("got %v %v", of, names)
	}
}
