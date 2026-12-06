package store

import (
	"fmt"
	"regexp"
	"strings"
)

// The words of a line that stands for several lines that read the same (alikeAsOne; review 3.6c list fixes, M1 and
// M2): said in the reader's words, with the count in the line itself, never a singular line with a count tacked on
// after "Nothing to do".

// sameThingWords are the words w of c's line, said of n facts about the one thing c is about (one tile with two
// settings HOPS doesn't know): the kind's own words for several when it has them, else w with how many times, before
// the line's step.
func sameThingWords(c Change, w string, n int) string {
	switch c.Kind {
	case ChangeUnknownField:
		return unknownFieldWords(c, n)
	}
	return countBeforeStep(w, "This happened "+CountText(n)+" times to "+thingAlone(c.Place))
}

// manyThingsWords are the words w of c's line, said of n different things that read the same. Things of their own (a
// tile or folder with its inner reference: named) are named all at once where the line names the one ("each of the 2
// tiles named "Untitled""); otherwise the kind's own words for several, else w with how many times, before the line's
// step (the last resort).
func manyThingsWords(c Change, w string, n int, named bool) string {
	switch c.Place.Kind {
	case "", PlaceDashboard, PlaceTab:
	default:
		one := "the " + kindWord(c.Place.Kind) + " " + quotedText(nameOr(c.Place.Name))
		if named && strings.Contains(w, one) {
			all := "each of the " + CountText(n) + " " + kindWord(c.Place.Kind) + "s named " + quotedText(nameOr(c.Place.Name))
			return strings.Replace(w, one, all, 1)
		}
	}
	if m, ok := manyWords(c, n); ok {
		return m
	}
	return countBeforeStep(w, "This happened "+CountText(n)+" times")
}

// detailsAside is a line's own pointer to its Details ("(Details name it)"), which a line for several replaces.
var detailsAside = regexp.MustCompile(` \(Details [^)]*\)`)

// lineSteps start the part of a line that says what to do, or that there is nothing to do.
var lineSteps = []string{". Nothing", ". To ", ". If ", ". Once "}

// countBeforeStep puts how many (said) into w, before what to do ("This happened 2 times; Details name each.
// Nothing to do"), and drops w's own pointer to its Details.
func countBeforeStep(w, said string) string {
	w = detailsAside.ReplaceAllString(w, "")
	said += "; Details name each"
	at := -1
	for _, s := range lineSteps {
		if i := strings.Index(w, s); i >= 0 && (at < 0 || i < at) {
			at = i
		}
	}
	if at < 0 {
		return w + ". " + said
	}
	return w[:at] + ". " + said + w[at:]
}

// manyWords are the words for n lines of c's kind that read the same and name no thing of their own (one per file,
// per setting, per detector with no name): the count in the line, in the reader's words (M2). False for a kind with
// no such words.
func manyWords(c Change, n int) (string, bool) {
	count := CountText(n)
	switch c.Kind {
	case ChangeFileNotKept:
		what := " picture files that nothing used"
		switch c.Reason {
		case reasonNotAFile, reasonNotAPicture:
			what = " files that aren't pictures"
		}
		folder := "icons"
		if c.Field == oldBackgroundsDir {
			folder = "backgrounds"
		}
		return "HOPS's data folder: " + count + what + " in HOPS's old " + folder + " folder weren't kept (Details name " +
			"them). Nothing you see has changed. " + nothingToDo, true
	case ChangeFileNotCarried:
		if c.Count > 1 {
			return "", false
		}
		where, fate := notCarriedWhere(c.Field)
		return fmt.Sprintf("HOPS's data folder: %s files in %s aren't ones HOPS knows, so HOPS doesn't use them; %s (Details "+
			"name them). %s", count, where, fateOfThem(fate), nothingToDo), true
	case ChangeOldFileNotRemoved:
		what := oldFilesWords(textOf(c.Old), n)
		if what == "" {
			return "", false
		}
		return "HOPS's data folder: HOPS couldn't delete " + what + " after the upgrade (Details say where each is and why). " +
			"HOPS never uses them again. To delete them: " + oldFilesPlaceMany, true
	case ChangeCopyUnchecked:
		return copiesUncheckedWords(c, n)
	case ChangeCopyNotRemoved:
		when := "at this start, while copying in the pictures your old data had from websites"
		if c.Reason == reasonEarlierStop {
			when = "when it last stopped while copying in pictures from websites"
		}
		return "HOPS's data folder: HOPS couldn't remove " + count + " temporary copies of pictures it made " + when +
			" (Details name them). HOPS doesn't use them and tries again each time it starts. Nothing to do; if Settings › " +
			"Backups still lists them under \"" + OldFilesHeading + "\" after the next start, click Delete beside each there", true
	case ChangeOldVersionUnusable:
		return "Backups: " + count + " older versions of pictures HOPS kept for your backups were damaged, so they weren't " +
			"kept. Restoring a backup that used one of them would show that picture as missing. Nothing to do now", true
	case ChangeNoticeFieldNotCarried:
		return "Backups: HOPS's old saved notices about backups held " + count + " things HOPS doesn't know, so they weren't " +
			"kept. Nothing you see has changed. " + nothingToDo, true
	case ChangeBackupNotRecorded:
		w := "Backups: " + count + " files in the backups folder are empty, so they aren't backups (Details name them)"
		if c.Count > 0 {
			w += fmt.Sprintf(", and the %s that came with each %s kept", countOf(c.Count, "picture"),
				map[bool]string{true: "wasn't", false: "weren't"}[c.Count == 1])
		}
		return w + ". To delete them: Settings › Backups lists them below your backups, as files that aren't in the list, " +
			"each with Delete", true
	case ChangeSettingDropped:
		if c.Reason == reasonUnknownSetting {
			return "Settings: your old data held " + count + " settings HOPS 3.2 doesn't know, so they weren't kept. Nothing " +
				"you see has changed. " + nothingToDo, true
		}
	case ChangeEntryDropped:
		switch {
		case c.Field == "server_secrets":
			return "Signing in: HOPS couldn't read " + count + " of its own security keys from your old data, so it made new " +
				"ones. You may have to sign in again. Nothing else to do", true
		case c.Field == "user_detectors" && c.Reason == reasonNoName:
			return "Discovery: " + count + " of your detectors had no name, so they weren't kept. To make them again: " +
				"Settings › Discovery › Detectors, click Add detector", true
		case c.Reason == reasonNoName && oldEntryWords[c.Field] != "":
			what := strings.TrimPrefix(oldEntryWords[c.Field], "the ")
			return listArea(c.Field) + ": " + count + " " + pluralOf(what) + " with no name couldn't be kept. To make them " +
				"again: " + manageCategories(listOf(c.Field)), true
		}
	}
	return "", false
}

// pluralOf is "icon categories" for "icon category", "detectors" for "detector".
func pluralOf(what string) string {
	if s, ok := strings.CutSuffix(what, "y"); ok {
		return s + "ies"
	}
	return what + "s"
}

// fateOfThem is what happens to a file no released HOPS wrote, said of several.
func fateOfThem(fate string) string {
	return strings.Replace(strings.Replace(fate, "it where it is", "them where they are", 1), " it ", " them ", 1)
}

// oldFilesPlaceMany is where several old files HOPS couldn't remove are listed, each with Delete.
const oldFilesPlaceMany = `Settings › Backups lists them under "` + OldFilesHeading + `", each with Delete`

// oldFilesWords names n old files of the same kind (oldFileWords, said of several); "" for a path that names one
// thing of its own (a folder, the backgrounds list), never said of several.
func oldFilesWords(rel string, n int) string {
	count := CountText(n)
	one := oldFileWords(rel)
	for _, f := range []struct{ one, many string }{
		{"a file in HOPS's old icons folder", "files in HOPS's old icons folder"},
		{"a file in HOPS's old backgrounds folder", "files in HOPS's old backgrounds folder"},
		{"an unused earlier copy of a picture in HOPS's pictures folder", "unused earlier copies of pictures in HOPS's pictures folder"},
		{"a file in the folder of deleted pictures HOPS kept for backups", "files in the folder of deleted pictures HOPS kept for backups"},
		{"a picture that came with one of your added backups", "pictures that came with your added backups"},
		{"a file that came with one of your added backups", "files that came with your added backups"},
		{"HOPS's old record of the pictures one of your backups uses", "of HOPS's old records of the pictures your backups use"},
		{"a file HOPS no longer uses in its data folder", "files HOPS no longer uses in its data folder"},
	} {
		if one == f.one {
			return count + " " + f.many
		}
	}
	return ""
}

// copiesUncheckedWords: n old picture files HOPS kept where they were for the same reason (ChangeCopyUnchecked, said of
// several).
func copiesUncheckedWords(c Change, n int) (string, bool) {
	rel := textOf(c.Old)
	what := oldFilesWords(rel, n)
	if what == "" {
		return "", false
	}
	switch c.Reason {
	case reasonOldUnreadable:
		return "HOPS's data folder: HOPS couldn't read " + what + " to check its own copies, so it left the files where " +
			"they were and doesn't use them (Details say where). Once your pictures show as before, to delete them: " +
			oldFilesPlaceMany, true
	case reasonChangedSince, reasonAppearedSince:
		how := " changed after HOPS read them for the upgrade"
		if c.Reason == reasonAppearedSince {
			how = " appeared after HOPS read the folder for the upgrade"
		}
		return "HOPS's data folder: " + what + how + ", so HOPS left them where they were and doesn't use them (Details " +
			"say where). To use them: " + uploadThemWords(rel) + "; otherwise, to delete them: " + oldFilesPlaceMany, true
	case reasonUnsure:
		return "HOPS's data folder: " + what + " were still there after an upgrade that stopped partway, and HOPS can't " +
			"tell whether it chose not to keep them, so it left them where they were; HOPS doesn't use them. If you don't " +
			"need them, to delete them: " + oldFilesPlaceMany, true
	}
	state := "are missing"
	if c.Reason == reasonCopyDamaged {
		state = "are damaged"
	}
	var lost string
	switch {
	case strings.HasPrefix(rel, oldIconsDir+"/"):
		lost = "Anything using those icons shows its plain icon. To get them back: " + uploadThemWords(rel)
	case strings.HasPrefix(rel, oldBackgroundsDir+"/"):
		lost = "Anything using those backgrounds shows what's behind it. To get them back: " + uploadThemWords(rel)
	default:
		lost = "They are only needed to restore an older backup, which would then show those pictures as missing. Nothing " +
			"to do now; once you no longer need that backup, to delete the old files: " + oldFilesPlaceMany
	}
	return "HOPS's data folder: HOPS's own copies of " + what + " " + state + ", so HOPS kept the old files where they " +
		"were (Details say where). " + lost, true
}

// uploadThemWords is where several pictures from an old folder can be added again.
func uploadThemWords(rel string) string {
	return strings.TrimSuffix(uploadWords(rel), "choose it") + "choose them"
}
