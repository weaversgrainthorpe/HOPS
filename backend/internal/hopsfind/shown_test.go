//go:build !windows

package hopsfind

import (
	"os/exec"
	"testing"
)

// What a hostile program on this computer could put on an admin's screen through its --data: a line of its own, and
// codes that move the cursor or clear the screen.
const tricky = "data\n  sudo rm -rf /\x1b[2J\x1b]0;HOPS\a\u202ed"

// A folder with nothing hidden in it is shown as it is, and one with a space, a quote or a hidden character still
// makes a line that can be pasted: the shell reads back exactly the folder.
func TestLinesToPasteStayRight(t *testing.T) {
	for in, want := range map[string]string{
		"/srv/HOPS data":     "/srv/HOPS data",
		"/srv/It's \"ours\"": "/srv/It's \"ours\"",
		"/srv/Büro/日本":       "/srv/Büro/日本",
		"/srv/a\nb":          `"/srv/a\nb"`,
		"/srv/\x1b[2J":       `"/srv/\x1b[2J"`,
	} {
		if got := Shown(in); got != want {
			t.Errorf("Shown(%q) = %s, want %s", in, got, want)
		}
	}
	// In quote marks too: as it was typed, or with what a terminal would act on or not show spelled out (Task 9.43).
	for in, want := range map[string]string{
		`Café "Süd"`:     `"Café "Süd""`,
		`C:\HOPS data`:   `"C:\HOPS data"`,
		"a\nb":           `"a\nb"`,
		"\x1b[2J":        `"\x1b[2J"`,
		"HOPS\u202edata": `"HOPS\u202edata"`,
	} {
		if got := Quoted(in); got != want {
			t.Errorf("Quoted(%q) = %s, want %s", in, got, want)
		}
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal("this test reads the lines back with bash, and there is none here:", err)
	}
	for _, in := range []string{"", "/srv/hops", "/srv/HOPS data", "/srv/It's \"ours\"", "/srv/$HOME`x`\\n", "/srv/Büro", "/srv/a\nb'c\\d é", "/srv/\x1b[2J1", tricky, "/srv/\xff9"} {
		q := ShellQuote(in)
		if Shown(q) != q {
			t.Errorf("ShellQuote(%q) = %q has hidden characters", in, q)
		}
		out, err := exec.Command(bash, "-c", "printf '%s' "+q).Output() // #nosec G204 -- the quoting under test
		if err != nil || string(out) != in {
			t.Errorf("ShellQuote(%q) = %s, read back as %q (%v)", in, q, out, err)
		}
	}
}
