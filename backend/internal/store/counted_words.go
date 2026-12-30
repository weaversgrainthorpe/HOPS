package store

import (
	"fmt"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
)

// The words of the kinds whose lines can repeat with the same words (alikeAsOne): one function of (change, count) per
// kind, the count in the line in the reader's words, used for one line (WordsFor, n = 1) and for several that read the
// same (review 3.6c list fixes M1/M2; review 3.6c list r2, N2 and N5: one sentence for one and for several, so the two
// can't drift).

// some is how many facts a line stands for, and the words that go with that many.
type some struct{ n int }

// one: the line is about one fact.
func (s some) one() bool { return s.n == 1 }

// of is "a file" for one (a: its article) and "2 files" for several.
func (s some) of(a, one, several string) string {
	if s.one() {
		return a + " " + one
	}
	return counted.Text(s.n) + " " + several
}

// pick is one's words or several's.
func (s some) pick(one, several string) string {
	if s.one() {
		return one
	}
	return several
}

// it is "it" or "them".
func (s some) it() string { return s.pick("it", "them") }

// countedWords are the words of n facts of c's kind that read the same, the count in the line ("2 files that aren't
// pictures … weren't kept"); with n = 1, the kind's own line. False for a kind (or reason) with no counted words: its
// line is WordsFor's, and several of it take the last resort (alike_words.go).
func countedWords(c Change, n int) (string, bool) {
	s := some{n}
	if c.Field == "images" && c.Place.Kind != "" {
		if w, ok := slideshowWords(c, s); ok {
			return w, true
		}
	}
	switch c.Kind {
	case ChangeUnknownField:
		return unknownFieldWords(c, n), true
	case ChangeFileNotKept:
		what := s.of("a", "picture file that nothing used", "picture files that nothing used")
		switch c.Reason {
		case reasonNotAPicture:
			what = s.of("a", "file that isn't a picture", "files that aren't pictures")
		case reasonNotAFile: // a folder (or a link) inside it: never "a file" (review 3.6c list r3, P3)
			what = s.of("a", "folder or link", "folders or links")
		}
		folder := "icons"
		if c.Field == oldBackgroundsDir {
			folder = "backgrounds"
		}
		return "HOPS's data folder: " + what + " in HOPS's old " + folder + " folder " + s.pick("wasn't", "weren't") +
			" kept. Nothing you see has changed. " + nothingToDo, true
	case ChangeFileNotCarried:
		orFolders := ""
		if c.Count > 1 { // one line for many in one folder (Old names the first few, for HOPS's log)
			if !s.one() {
				return "", false
			}
			s, orFolders = some{c.Count}, " or folders"
		}
		where, fate := notCarriedWhere(c.Field, s)
		return "HOPS's data folder: " + s.of("a", "file", "files"+orFolders) + " in " + where + " " +
			s.pick("isn't one", "aren't ones") + " HOPS knows, so HOPS doesn't use " + s.it() + "; " + fate + ". " +
			nothingToDo, true
	case ChangeOldFileNotRemoved:
		what := oldFilesOf(textOf(c.Old), s)
		if what == "" {
			return "", false
		}
		place := oldFilesListed(s)
		if rel := textOf(c.Old); rel == newPicturesDir || strings.HasPrefix(rel, newPicturesDir+"/") {
			place = leftoverPicturesListed // HOPS's own unused copies are leftover pictures (ruling B21: one Delete for them all)
		}
		return "HOPS's data folder: HOPS couldn't delete " + what + " after the upgrade. HOPS never uses " + s.it() +
			" again. To delete " + s.it() + ": " + place, true
	case ChangeCopyUnchecked:
		return copyUncheckedWords(c, s)
	case ChangeCopyNotRemoved:
		when := "at this start, while copying in the pictures your old data had from websites"
		if c.Reason == reasonEarlierStop {
			when = "when it last stopped while copying in pictures from websites"
		}
		return "HOPS's data folder: HOPS couldn't remove " + s.of("a", "temporary copy of a picture", "temporary copies of pictures") +
			" it made " + when + ". HOPS doesn't use " + s.it() + " and tries again each time " +
			"it starts. Nothing to do; if Settings › Backups still lists " + s.it() + " under \"" + OldFilesHeading +
			"\" after the next start, click " + dbcheck.DeleteButton + " on " + s.pick("its row there", "each one's row there"), true
	case ChangeOldVersionUnusable:
		return "Backups: " + s.of("an", "older version of a picture", "older versions of pictures") + " HOPS kept for your " +
			"backups " + s.pick("was", "were") + " damaged, so " + s.pick("it wasn't", "they weren't") + " kept. If you restore a " +
			"backup that used " + s.pick("it", "one of them") + ", " + restoreShowsPlain + ". Nothing to do now", true
	case ChangeOldVersionMissing:
		return "Backups: " + s.of("an", "older version", "older versions") + " of the picture " +
			quotedText(nameOr(textOf(c.Old))) + " that HOPS kept for your backups " + s.pick("wasn't", "weren't") + " there, " +
			"so if you restore a backup that used " + s.pick("it", "one of them") + ", " + restoreShowsPlain + ". Nothing " +
			"to do now", true
	case ChangeNoticeFieldNotCarried:
		return "Backups: HOPS's old saved notices about backups held " + s.pick("something", counted.Text(n)+" things") +
			" HOPS doesn't know, so " + s.pick("it wasn't", "they weren't") + " kept. Nothing you see has changed. " +
			nothingToDo, true
	case ChangeBackupNotRecorded:
		w := "Backups: " + s.of("a", "file", "files") + " in the backups folder " + s.pick("is", "are") + " empty, so " +
			s.pick("it isn't a backup", "they aren't backups")
		if c.Count > 0 {
			w += fmt.Sprintf(", and the %s that came with %s %s kept", countOf(c.Count, "picture"), s.pick("it", "each"),
				map[bool]string{true: "wasn't", false: "weren't"}[c.Count == 1])
		}
		return w + ". To delete " + s.it() + ": Settings › Backups lists " + s.it() + " below your backups, as " +
			s.pick("a file that isn't", "files that aren't") + " in the list, " + s.pick("with", "each with") + " " + dbcheck.DeleteButton, true
	case ChangeBackupUnreadable:
		return "Backups: " + yourBackups(c, s) + " couldn't be read, so " +
			s.pick("it is", "they are") + " marked damaged and can't be restored. To delete " + s.it() + ": on Settings › " +
			"Backups, click " + dbcheck.DeleteButton + " on " + s.pick("its row", "each one's row"), true
	case ChangeBackupsCleaned: // one line for all (owner, 2026-12-17: "Yes, clean them")
		s = some{max(c.Count, 1)}
		return "Backups: HOPS removed your old admin password and every sign-in from " + s.pick("the backup", "the "+counted.Text(s.n)+" backups") +
			" your older HOPS made, as it does for every backup it keeps. Everything else in " + s.it() + " is kept, and " +
			"restoring " + s.pick("it", "one") + " asks you for a new password. " + nothingToDo, true
	case ChangeBackupNotCleaned:
		return "Backups: HOPS couldn't remove your old admin password and sign-ins from " + yourBackups(c, s) + ", made by " +
			"your older HOPS, so " + s.pick("it", "they") + " may still hold them: putting " + s.pick("it", "one") + " back " +
			"by hand under that HOPS would let your old password sign in. To delete " + s.it() + ": on Settings › Backups, " +
			"click " + dbcheck.DeleteButton + " on " + s.pick("its row", "each one's row"), true
	case ChangeBackupUnchecked:
		return "Backups: HOPS couldn't check " + yourBackups(c, s) + " during the upgrade, so " +
			s.pick("it is", "they are") + " listed as usual, not marked damaged; HOPS checks " +
			s.pick("it", "each") + " again if you restore it. " + nothingToDo, true
	case ChangeBackupPicturesUnknown:
		why := "HOPS has no record of which pictures " + yourBackups(c, s) + " " + s.pick("uses", "use")
		if c.Reason == reasonRecordUnreadable {
			why = "HOPS's " + s.pick("record", "records") + " of which pictures " + yourBackups(c, s) + " " +
				s.pick("uses was", "use were") + " damaged"
		}
		return "Backups: " + why + ", so HOPS keeps every picture " +
			s.pick("it", "they") + " might need while " + s.pick("that backup is", "those backups are") + " kept; this " +
			"only takes some disk space. " + nothingToDo, true
	case ChangeBackupPictureGone:
		// With no time, the line says how Settings › Backups shows such a backup, so the reader can find it (review r22,
		// R22-4: its file's name is in HOPS's log only).
		// What a restore of it does, in Add a backup from a file's words for the same fact (review r30, R30-1; tenet 12).
		restore := "Backups: " + yourBackups(c, s) + " " + s.pick("uses", "use") + " the picture " +
			quotedText(nameOr(textOf(c.New))) + ", which HOPS couldn't find. If you restore " + s.pick("it", "one of them") +
			", " + restoreShowsPlain
		if c.At == 0 {
			return restore + " (Settings › Backups shows a backup with no time in its name at the time its file was last " +
				"saved). Nothing to do now", true
		}
		return restore + ". Nothing to do now", true
	case ChangeBackupPictureUnsure:
		// Counted words, never "all 2 versions" or "the 1 version" (review 3.6c list r3, P6).
		versions := "all " + counted.Text(c.Count) + " versions it has of it"
		switch c.Count {
		case 1:
			versions = "the one version it has of it"
		case 2:
			versions = "both versions it has of it"
		}
		return "Backups: " + yourBackups(c, s) + " " + s.pick("uses", "use") + " the picture " +
			quotedText(nameOr(textOf(c.New))) + ", whose version HOPS couldn't tell when it made " +
			s.pick("the backup", "them") + ", so HOPS keeps " + versions + "; this only takes some disk space. " +
			nothingToDo, true
	case ChangeBackupTime:
		saved := backupSavedDateWords
		if !s.one() {
			saved = strings.Replace(saved, "shows it", "shows each", 1)
		}
		if c.At != 0 {
			saved += ", " + BackupMomentMark
		}
		if c.Reason == reasonZoneUnknown {
			return "Backups: HOPS doesn't know which time zone this computer was in when the older HOPS named " +
				s.of("one", "of your backups", "of your backups") + ", " + saved +
				". " + nothingToDo, true
		}
		return "Backups: HOPS couldn't read the time in the name of " + s.of("one", "of your backups", "of your backups") +
			", " + saved + ". " + nothingToDo, true
	case ChangeSettingDropped:
		if c.Reason == reasonUnknownSetting {
			return "Settings: your old data held " + s.of("a", "setting", "settings") + " HOPS 3.2.0 doesn't know, so " +
				s.pick("it wasn't", "they weren't") + " kept. Nothing you see has changed. " + nothingToDo, true
		}
	case ChangeEntryDropped:
		switch {
		case c.Field == "user_detectors" && c.Reason == reasonNoName:
			return "Discovery: " + s.of("one", "of your detectors", "of your detectors") + " had no name, so " +
				s.pick("it wasn't", "they weren't") + " kept. To make " + s.it() + " again: Settings › Discovery › Detectors, " +
				"click Add detector", true
		case c.Reason == reasonNoName:
			what := strings.TrimPrefix(oldEntryWords[c.Field], "the ")
			if what == "" {
				what = "entry"
			}
			return listArea(c.Field) + ": " + s.of(article(what), what, pluralOf(what)) + " with no name couldn't be kept. " +
				"To make " + s.it() + " again: " + manageCategories(listOf(c.Field)), true
		}
	}
	return "", false
}

// article is "a" or "an" for what.
func article(what string) string {
	if what != "" && strings.ContainsRune("aeiou", rune(what[0])) {
		return "an"
	}
	return "a"
}

// pluralOf is "icon categories" for "icon category", "detectors" for "detector".
func pluralOf(what string) string {
	if s, ok := strings.CutSuffix(what, "y"); ok {
		return s + "ies"
	}
	return what + "s"
}

// slideshowWords: n pictures of one slideshow (a dashboard's, a tab's or a folder's background) that the same thing
// happened to, as the reader sees them (review 3.6c list r2, N2): the slideshow, how many of its pictures, what shows
// now. False for a kind with no slideshow words of its own.
func slideshowWords(c Change, s some) (string, bool) {
	owner := c.Place
	owner.Part = ""
	show := "the slideshow of " + thingWords(owner)
	switch owner.Kind {
	case PlaceDashboard, PlaceTab:
		show = thingWords(owner) + "'s slideshow"
	}
	gone := ", so " + s.pick("it was", "they were") + " removed"
	switch c.ShowsNow {
	case reasonSlideGone:
		gone += " and the slideshow goes on without " + s.it()
	case reasonSlideshowEmpty:
		gone += "; with no backgrounds left in it, " + thingAlone(owner) + " now shows what's behind it"
	}
	another := s.pick("To choose another: ", "To choose others: ") + editWords(c.Place) + ", and choose a background"
	pictures := s.of("a", "background", "backgrounds") // a slideshow's pictures are backgrounds (owner, 2026-11-21, Task 112)
	switch c.Kind {
	case ChangePictureMissing:
		if yours := yourPictureWords(c); yours != "" && s.one() {
			return lineAt(c.Place, show+" used "+yours+", whose picture HOPS couldn't find among its files"+gone+". "+another), true
		}
		return lineAt(c.Place, show+" used "+pictures+" that HOPS couldn't find among its files"+gone+". "+another), true
	case ChangePictureUnusable:
		why := s.pick("wasn't a picture", "weren't pictures") + " HOPS can use"
		used := pictures
		switch c.Reason {
		case reasonUnreadable:
			why = "couldn't be read"
		case reasonTooBig:
			why = s.pick("was", "were") + " bigger than HOPS takes"
		case reasonNotAddress:
			why = s.pick("wasn't", "weren't") + " at an address HOPS can use"
		case reasonEmptyFile:
			why = s.pick(emptyFileWords, "were empty files")
		}
		if why == s.pick("wasn't a picture", "weren't pictures")+" HOPS can use" {
			used = s.of("a", "file", "files") // never "a picture that wasn't a picture" (review 3.6c list r3, P3)
		}
		return lineAt(c.Place, show+" used "+used+" that "+why+gone+". "+another), true
	case ChangeOutsideRemoved:
		return lineAt(c.Place, show+" used "+s.of("a", "picture from a website", "pictures from websites")+", and HOPS "+
			"couldn't copy "+s.it()+removalWhyBracketsOf(c.Reason, s)+gone+". "+s.pick("Its old address is", "Their old addresses are")+
			" on "+removedPicturesPlace+". "+another), true
	case ChangeOutsideCopied:
		return lineAt(c.Place, show+" used "+s.of("a", "picture from a website", "pictures from websites")+". HOPS now "+
			"keeps its own "+s.pick("copy of that picture", "copies of those pictures")+", so the slideshow looks the same "+
			"and keeps "+s.it()+" even when the "+s.pick("website is", "websites are")+" down. "+nothingToDo), true
	case ChangeBuiltInMissing:
		return lineAt(c.Place, show+" had "+s.of("a", "built-in background", "built-in backgrounds")+" that HOPS 3.2.0 "+
			"doesn't have"+gone+". "+another), true
	case ChangeClamped: // more backgrounds than a slideshow can hold: the first MaxSlides kept (A17-1)
		had, _ := configdoc.Number(c.Old)
		kept, _ := configdoc.Number(c.New)
		dialog := "Background…"
		if owner.Kind == PlaceDashboard {
			dialog = "Background"
		}
		left := some{int(had - kept)}
		return lineAt(c.Place, show+" had "+counted.Text(int(had))+" backgrounds, more than the "+counted.Text(int(kept))+
			" a slideshow can hold, so HOPS kept its first "+counted.Text(int(kept))+" and left out the last "+
			left.pick("one, which is", counted.Text(left.n)+", which are")+" still on Settings › Backgrounds. To choose which "+
			"backgrounds to show: "+editWords(c.Place)+", then "+dialog+", and look at Selected backgrounds"), true
	case ChangeUnknownValue: // a picture of the slideshow left blank (the document's check refuses any other)
		blank := show + " had " + s.of("a", "background left blank", "backgrounds left blank")
		if c.ShowsNow == reasonSlideshowEmpty {
			return lineAt(c.Place, blank+strings.Replace(gone, " removed", " left out", 1)+". "+another), true
		}
		// The old slideshow skipped it: what the admin sees is unchanged (review 3.6c list r3, P3); one "it" for one thing
		// (review 3.6c list r4, R4-10).
		return lineAt(c.Place, blank+", which the slideshow already skipped, so "+s.pick("it was", "they were")+" removed; "+
			"the slideshow looks as before. "+nothingToDo), true
	}
	return "", false
}

// yourBackups names the backups a line is about as Settings › Backups shows them (review L16): one by when it was
// made, the page putting that time at the mark with its seconds, as every backup's time is; "one of your backups"
// when the line has no time; "2 of your backups" for several (their files' names are in HOPS's log: logListed).
func yourBackups(c Change, s some) string {
	switch {
	case c.At != 0 && s.one():
		return "your backup from " + BackupMomentMark
	case c.At != 0:
		return counted.Text(s.n) + " of your backups from " + BackupMomentMark
	}
	return s.of("one", "of your backups", "of your backups")
}

// oldFilesListed is where old files HOPS couldn't remove are listed, with the row's icon-only Delete (named by its look,
// dbcheck.DeleteButton; review 3.6c list r9, R9-8).
func oldFilesListed(s some) string {
	return "Settings › Backups lists " + s.it() + " under \"" + OldFilesHeading + "\", " + s.pick("with", "each with") +
		" " + dbcheck.DeleteButton
}

// leftoverPicturesListed is where picture files in the pictures folder that nothing uses are deleted (Settings ›
// Backups' leftover pictures, ruling B21), as the sweep's notice says it.
const leftoverPicturesListed = "on Settings › Backups, click Delete leftover pictures"

// copyUncheckedWords: old picture files HOPS kept where they were for one reason (ChangeCopyUnchecked).
func copyUncheckedWords(c Change, s some) (string, bool) {
	rel := textOf(c.Old)
	what := oldFilesOf(rel, s)
	if what == "" {
		return "", false
	}
	it, place := s.it(), oldFilesListed(s)
	where := s.pick("it where it was", "them where they were")
	// A file only an older backup used: what it means for a restore, never upload advice, and nothing to do (review
	// 3.6e-g H4, H5; shortened, review 3.6e-h).
	if oldPictureKindOf(rel) == "picture" && c.Reason != reasonUnsure {
		return backupOnlyWords(c, s), true
	}
	switch c.Reason {
	case reasonOldUnreadable:
		return "HOPS's data folder: HOPS couldn't read " + what + " to check its own " + s.pick("copy", "copies") +
			", so it left the " + s.pick("file where it was", "files where they were") + " and doesn't use " + it +
			". Once your pictures show as before, to delete " + it + ": " + place, true
	case reasonChangedSince, reasonAppearedSince:
		how := " changed after HOPS read " + it + " for the upgrade"
		if c.Reason == reasonAppearedSince {
			how = " appeared after HOPS read the folder for the upgrade"
		}
		// Only a picture is marked "may be the only copy", with Download (review 3.6e fixes G1): "if it is a picture".
		// HOPS keeps no picture with these bytes, so it never knows its name: say to rename it (review 3.6e-j L2).
		return "HOPS's data folder: " + what + how + ", so HOPS left " + where + " and doesn't use " + it + ". To use " +
			it + ", if " + s.pick("it is a picture", "they are pictures") + ": " + oldPictureKept(rel, s) + ". " +
			renameOldPictureWords(oldPictureKindOf(rel), s) + ". If you don't want " + it + " back, to delete " + it + ": " + place, true
	case reasonUnsure:
		return "HOPS's data folder: " + what + " " + s.pick("was", "were") + " still there after an upgrade that stopped " +
			"partway, and HOPS can't tell whether it chose not to keep " + it + ", so it left " + where + "; HOPS doesn't " +
			"use " + it + ". If you don't need " + it + ", to delete " + it + ": " + place, true
	}
	state := s.pick("is", "are") + " missing"
	if c.Reason == reasonCopyDamaged {
		state = s.pick("is", "are") + " damaged"
	}
	lost := copyLostWords(rel, s)
	return "HOPS's data folder: HOPS's own " + s.pick("copy", "copies") + " of " + what + " " + state + ", so HOPS kept the " +
		"old " + s.pick("file where it was", "files where they were") + ". " + lost, true
}

// backupOnlyWords: old picture files only an older backup used that HOPS kept where they were (ChangeCopyUnchecked),
// by reason. HOPS and its restores never use them, so there is nothing to do; deleting them only frees the space.
func backupOnlyWords(c Change, s some) string {
	it := s.it()
	files := s.of("a", "picture file an older backup used", "picture files older backups used")
	left := s.pick("it where it was", "them where they were")
	free := "Nothing to do; to free the space, delete " + it + " on Settings › Backups under \"" + OldFilesHeading + "\""
	unused := "HOPS and its restores don't use " + it + ". "
	switch c.Reason {
	case reasonOldUnreadable:
		return "HOPS's data folder: HOPS couldn't read " + files + ", so it left " + left + ". " + unused + free
	case reasonChangedSince:
		return "HOPS's data folder: " + files + " changed during the upgrade, so HOPS left " + left + ". " + unused + free
	case reasonAppearedSince:
		return "HOPS's data folder: " + files + " appeared during the upgrade, so HOPS left " + left + ". " + unused + free
	}
	state := s.pick("is", "are") + " missing"
	if c.Reason == reasonCopyDamaged {
		state = s.pick("is", "are") + " damaged"
	}
	return "HOPS's data folder: HOPS's " + s.pick("copy of a picture an older backup used", "copies of "+counted.Text(s.n)+
		" pictures older backups used") + " " + state + ". If you restore " + s.pick("that backup", "one of those backups") + ", " +
		"what used " + s.pick("that picture ", "those pictures ") + restoreShows(!s.one()) + ". Nothing to do. The old " +
		s.pick("file left behind isn't used", "files left behind aren't used") + "; to free the space, delete " + it +
		" on Settings › Backups under \"" + OldFilesHeading + "\""
}

// oldPictureKept is how old picture files left in the old icons or backgrounds folder (rel the first's path) are kept
// (its kind from the list's own table, oldPictureKindOf; review 3.6e-g H5):
// from their rows under OldFilesHeading, as Settings › Backups' own Delete question says it (keepOldPictureWords; review
// 3.6e fixes G7, G9).
func oldPictureKept(rel string, s some) string {
	return "on Settings › Backups, under \"" + OldFilesHeading + "\", " + keepOldPictureWords(oldPictureKindOf(rel), s)
}

// copyLostWords says what shows now, and what to do, when HOPS's copies of old icons or backgrounds are lost (a picture
// only an older backup used is said by restoreDoesntUse).
func copyLostWords(rel string, s some) string {
	if strings.HasPrefix(rel, oldBackgroundsDir+"/") {
		return "Anything using " + s.pick("that background", "those backgrounds") + " shows what's behind it. To get " +
			s.it() + " back: " + oldPictureKept(rel, s)
	}
	return "Anything using " + s.pick("that icon", "those icons") + " shows its plain icon. To get " + s.it() + " back: " +
		oldPictureKept(rel, s)
}

// oldFilesOf names old files or folders of one kind (their path in the data folder: the first's) as the admin knows
// them, never by name, path or a fingerprint (HOPS's log has those: logListed; R29); "" for several of a path that
// names one thing of its own (a folder, the backgrounds list).
func oldFilesOf(rel string, s some) string {
	parts := strings.Split(rel, "/")
	only := func(w string) string { return s.pick(w, "") }
	switch {
	case rel == "":
		return only("some old files it no longer uses in its data folder")
	case rel == newPicturesDir:
		return only("the unused earlier copies of pictures in HOPS's pictures folder")
	case parts[0] == newPicturesDir && len(parts) == 2 && pictureFileName.MatchString(parts[1]):
		return s.of("an", "unused earlier copy of a picture in HOPS's pictures folder",
			"unused earlier copies of pictures in HOPS's pictures folder")
	case rel == oldBackgroundsList:
		return only("your old backgrounds list")
	case rel == oldIconsDir || rel == oldBackgroundsDir:
		return only("HOPS's old " + rel + " folder")
	case parts[0] == oldIconsDir || parts[0] == oldBackgroundsDir:
		return s.of("a", "file", "files") + " in HOPS's old " + parts[0] + " folder"
	case rel == oldAtticDir:
		return only("the folder of deleted pictures HOPS kept for backups")
	case parts[0] == oldAtticDir:
		return s.of("a", "file", "files") + " in the folder of deleted pictures HOPS kept for backups"
	case rel == oldBackupsDir+"/"+oldNoticesFile:
		return only("HOPS's old saved backup notices")
	case rel == oldBackupsDir+"/"+oldStagedImages:
		return only("the folder of pictures that came with added backups")
	case len(parts) >= 3 && parts[0] == oldBackupsDir && parts[1] == oldStagedImages:
		if len(parts) >= 5 {
			return s.of("a", "picture that came with one of your added backups", "pictures that came with your added backups")
		}
		return s.of("a", "file that came with one of your added backups", "files that came with your added backups")
	case len(parts) == 2 && parts[0] == oldBackupsDir && strings.HasSuffix(parts[1], oldImageRecord):
		return s.pick("HOPS's old record of the pictures one of your backups uses",
			counted.Text(s.n)+" of HOPS's old records of the pictures your backups use")
	}
	return s.of("a", "file", "files") + " HOPS no longer uses in its data folder"
}

// notCarriedWhere names a folder of the old data folder as the admin knows it, and what happens to the files in it
// that no released HOPS wrote: left where they are, or removed with the old folder after the upgrade (phase 2.4
// removes attic/ and the added backups' pictures whole, and leaves anything else it doesn't know).
func notCarriedWhere(rel string, s some) (where, fate string) {
	left := "HOPS left " + s.pick("it where it is", "them where they are")
	switch {
	case rel == "":
		return "HOPS's data folder", left
	case rel == oldBackupsDir:
		return "the backups folder", left
	case rel == newPicturesDir:
		return "the pictures folder", left
	case strings.HasPrefix(rel, oldAtticDir):
		return "the folder of deleted pictures HOPS kept for backups", "HOPS removes " + s.it() + " with that folder"
	case strings.HasPrefix(rel, oldBackupsDir+"/"+oldStagedImages):
		return "the pictures that came with added backups", "HOPS removes " + s.it() + " along with those pictures"
	}
	return "HOPS's data folder", left
}
