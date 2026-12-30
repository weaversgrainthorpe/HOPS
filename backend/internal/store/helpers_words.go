package store

import (
	"fmt"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
)

// The plain words of paired helpers (R4, R5), in one place, like words.go's and pictures_words.go's. A
// computer is named by its name as the admin sees it on Settings › HOPS helpers, never by its id.

// The failures (something went wrong that isn't what was asked).
const (
	codeMintFailed = "couldn't make a pairing code, nothing was changed. Try again; if it keeps happening, restart HOPS " +
		"from Settings › Global settings"
	codeCheckFailed = "couldn't check the pairing code. Try again; if it keeps happening, restart HOPS from Settings › " +
		"Global settings"
	pairFailed = "couldn't pair the computer, nothing was changed and the pairing code still works. Run the line " +
		"again; if it keeps happening, restart HOPS from Settings › Global settings"
	credentialFailed = "couldn't check the computer's pairing. It tries again by itself; if it keeps happening, restart " +
		"HOPS from Settings › Global settings"
	helpersReadFailed = "couldn't read the computers. Reload the page; if it keeps happening, restart HOPS from " +
		"Settings › Global settings"
	helloFailed = "couldn't take the computer's hello, nothing was changed. It tries again by itself; if it keeps " +
		"happening, restart HOPS from Settings › Global settings"
	seenFailed = "couldn't record when the computer was last seen. Try again; if it keeps happening, restart HOPS " +
		"from Settings › Global settings"
	uninstalledFailed = "couldn't record that the computer's HOPS helper was uninstalled, nothing was changed. Remove " +
		"the computer in HOPS (Settings › HOPS helpers)"
	renameFailed = "couldn't rename the computer, nothing was changed. Try again; if it keeps happening, restart HOPS " +
		"from Settings › Global settings"
	removeFailed = "couldn't remove the computer, nothing was changed. Try again; if it keeps happening, restart HOPS " +
		"from Settings › Global settings"
)

// The refusals (what was asked can't be done; nothing was changed).
const (
	codeRefusedWords = "that pairing code doesn't work: it was already used, it is more than an hour old, or it " +
		"was typed wrong. Make a new code on Settings › HOPS helpers › Add a computer, then run the new line"
	moveKeyMissingWords = "HOPS can't check that this is the same computer, because what it keeps about this computer " +
		"is incomplete. Remove the computer in HOPS (Settings › HOPS helpers), then add it again from Add a computer"
	proofRefusedWords = "this computer's pairing doesn't match what HOPS has for it. Remove the computer in HOPS " +
		"(Settings › HOPS helpers), then run a new line from Add a computer"
	establishedWords = "this computer has already connected to HOPS, so it can only be removed in HOPS " +
		"(Settings › HOPS helpers)"
)

// nameRefusedWords is the refusal of a computer's name that is empty or over HelperNameMax characters.
var nameRefusedWords = "a computer's name is 1 to " + counted.Text(HelperNameMax) + " characters. Type a shorter name, or one that isn't empty"

// noHelper: no helper has that id (it was removed, or never paired).
func noHelper(id string) *HelperRefusal {
	return helperRefused(ErrNoHelper, "that computer isn't paired with this HOPS any more. Reload Settings › HOPS "+
		"helpers; to use it again, add it from Add a computer", "no helpers row "+trunc(id))
}

func noProtocolWords(computer string) string {
	return fmt.Sprintf("HOPS didn't take the hello from %s, nothing was changed: it didn't say which link protocol "+
		"it speaks. Update the HOPS helper on %[1]s (Settings › HOPS helpers shows how)", quotedText(nameOr(computer)))
}

func inUseWords(computer, uses string) string {
	return fmt.Sprintf("couldn't remove the computer %s, nothing was changed: remote script tiles run on it: %s. On each "+
		"dashboard, choose another computer for each of those tiles (in edit mode: the tile's Edit… › Computer), or "+
		"delete them, then remove it", quotedText(nameOr(computer)), uses)
}
