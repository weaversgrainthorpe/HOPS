package settings

import (
	"strings"
	"testing"
)

// Task 5.A5c: each entry of Other names for HOPS is a name on its own, kept lower-cased without a final dot; a
// whole address, a port, a path or an address is refused, and the refusal says what to type instead.
func TestHostNameEntry(t *testing.T) {
	for in, want := range map[string]string{
		"hops.example.lan":   "hops.example.lan",
		" HOPS.Example.LAN.": "hops.example.lan",
		"hops":               "hops",
		"my_pi.example.lan":  "my_pi.example.lan",
		"*.example.lan":      "*.example.lan",
		"*.Example.LAN":      "*.example.lan",
		"xn--caf-dma.lan":    "xn--caf-dma.lan",
	} {
		got, err := HostNameEntry(in)
		if err != nil || got != want {
			t.Errorf("HostNameEntry(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for in, want := range map[string]string{
		"https://hops.home.lan:8080/": "That is a whole address. Type only the name in it: hops.home.lan.",
		"http://HOPS.home.lan":        "That is a whole address. Type only the name in it: hops.home.lan.",
		"hops.home.lan:8080":          "Type the name without a port (the : and the number after it): hops.home.lan.",
		"hops.home.lan/settings":      "Type only the name, with nothing after it (no / and no page): hops.home.lan.",
		"192.168.1.10":                "That is an address, not a name. HOPS always opens by an IP address, so it doesn't need adding.",
		"[2001:db8::1]":               "That is an address, not a name. HOPS always opens by an IP address, so it doesn't need adding.",
		"":                            "Type a name, for example hops.example.lan.",
		"hops example":                "A name has no spaces. Type it as one word with dots, for example hops.example.lan.",
		"*.lan":                       "*. is for every name in a domain, and a domain has at least 2 parts: for example *.example.lan.",
		"hops.*.lan":                  "Only *. at the very start is allowed, for every name in a domain: for example *.example.lan.",
		"café.lan":                    `A name has only letters a to z, numbers, hyphens (-), underscores (_) and dots, so "é" can't be in it: for example hops.example.lan.`,
		`caf"e.lan`:                   `A name has only letters a to z, numbers, hyphens (-), underscores (_) and dots, so """ can't be in it: for example hops.example.lan.`,
		"-hops.lan":                   "A part of a name can't start or end with a hyphen (-): for example hops.example.lan.",
		"hops..lan":                   "A name can't start or end with a dot or have 2 dots together: for example hops.example.lan.",
		"admin@hops.lan":              "Type only the name, without a user name and @ in front: for example hops.example.lan.",
		strings.Repeat("a", 64):       "Each part of a name between dots has at most 63 characters.",
	} {
		_, err := HostNameEntry(in)
		if err == nil || err.Error() != want {
			t.Errorf("HostNameEntry(%q): %v\n want %s", in, err, want)
		}
	}
	long := strings.Repeat(strings.Repeat("a", 60)+".", 5)
	if _, err := HostNameEntry(long); err == nil || !strings.Contains(err.Error(), "at most 253") {
		t.Errorf("a name of %d characters: %v", len(long), err)
	}
}

// The list is checked entry by entry, and a refusal names the entry at fault first.
func TestCheckListOtherNames(t *testing.T) {
	if err := CheckList(KeyServerOtherNames, []string{"hops.example.lan", "*.example.lan"}); err != nil {
		t.Fatal(err)
	}
	err := CheckList(KeyServerOtherNames, []string{"hops.example.lan", "https://hops.home.lan:8080/"})
	want := `"https://hops.home.lan:8080/": that is a whole address. Type only the name in it: hops.home.lan.`
	if err == nil || err.Error() != want {
		t.Errorf("a whole address in the list: %v\n want %s", err, want)
	}
	if _, err := CheckValue(KeyServerOtherNames, "hops.example.lan"); err == nil {
		t.Error("CheckValue took a name for a list setting")
	}
	if !IsList(KeyServerOtherNames) || HasValue(KeyServerOtherNames) {
		t.Error("Other names for HOPS isn't a list")
	}
}
