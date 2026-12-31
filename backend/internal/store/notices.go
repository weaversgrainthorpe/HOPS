package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// Notices and one-time records (design §2.9; plan phase 1.6). A notice is a fact: its kind and values
// (a subject the words name, a moment, a count, its technical side, and a list). The technical side is never shown
// (owner, 2026-12-08: "failure technical details should go"): it is written to HOPS's log once, when what the notice
// tells of has happened (LogNoticeDetail), and kept with the notice only for the kinds read back later (detailReadLater).
// The words come from code when it is shown (owner, item 5: "Store the fact, word it when shown"), so a
// wording fix reaches old notices. Dismiss deletes the row. A notice about a condition (the database is
// damaged, a backup can't be read) is never stored: it is worked out from its fact each time.
//
// Kinds are checked by HOPS's code, not by a CHECK list (decision 12): RaiseNotice takes only a kind in
// noticeKinds, and a stored kind this HOPS doesn't know (written by a newer release, say) is kept and
// shown as "a notice this HOPS doesn't recognise", never dropped.
//
// Keep rules (owner: "Everything stored has a limit"): at most one notice per kind and subject (raising
// it again updates its moment, count, detail and list); a notice lives until it is dismissed; its list is
// the one the latest raise gave (replaced, never appended), so it is bounded by what one event names.
// once_done holds one row per one-time event HOPS's code names, so it is bounded by the code.
//
// Since phase 3.6c the admin's notices on the new tables come from here (api's notices_tables.go); the old
// tables' armed_notices and dismissed_notices are not read or written by HOPS (only the upgrade reads a released
// one's dismissed_notices), and the database's health is db_health's.

// What a notice is about, which decides whether a restore carries it (decision 10).
const (
	// AboutInstall: about this install (backups, restore, health, start-up problems): carried across a
	// restore, like the backups list.
	AboutInstall = "install"
	// AboutData: about the data: rolls back with it.
	AboutData = "data"
)

// A NoticeKind is a kind HOPS's code names: what it is about, and its words.
type NoticeKind struct {
	About string
	// Words are the notice's plain words for the admin (R4, R5): what happened, when, and what to do. They
	// never include the technical side (HOPS's log has it); a moment is named only as ShownNotice.When or BackupWhen
	// (marks), where the page puts it through the one formatter (tenet 13).
	Words func(n ShownNotice) string
	// Items words each fact the notice's list can hold (NoticeItem.Kind), by its kind (batch-2 review C7: a
	// list holds facts, worded when shown). A kind with no Items holds no list.
	Items map[string]func(it NoticeItem) string
	// Info: a report the admin may like to read, not a problem (shown as information, not as a warning).
	Info bool
	// Inline: its list's lines are part of its words (a sentence each), not shown as a list of their own.
	Inline bool
	// PicturesRemoved: it tells that HOPS removed pictures (they are on Settings › Database › Removed pictures), so
	// it links there and the admin is told at sign-in (Task 195).
	PicturesRemoved bool
}

// RemovedPicturesHref is Settings › Database › Removed pictures, where every picture HOPS removed is listed.
const RemovedPicturesHref = "/settings/database/removed-pictures"

// removedPicturesLink is the link a notice that tells of removed pictures shows after its words.
var removedPicturesLink = NoticeLink{Href: RemovedPicturesHref, Label: removedPicturesPlace}

// The facts a notice's list holds (NoticeItem.Kind): a picture a restore found missing, by the icon or background
// that uses it (Subject: its name; Detail: the file's name, and why it couldn't be looked for, kept with the notice
// and written to HOPS's log, never shown: fix round 22), so no two lines read the same (review B4).
const (
	ItemIconMissing         = "icon-missing"         // the icon's picture file isn't there
	ItemBackgroundMissing   = "background-missing"   // the background's picture file isn't there
	ItemIconUnchecked       = "icon-unchecked"       // HOPS couldn't look for the icon's picture file
	ItemBackgroundUnchecked = "background-unchecked" // HOPS couldn't look for the background's picture file
)

// pictureNamed is "the icon "Router"", or "an icon with no name".
func pictureNamed(what, name string) string {
	if name == "" {
		return "a" + map[bool]string{true: "n", false: ""}[what == "icon"] + " " + what + " with no name"
	}
	return "the " + what + " " + quoted(name)
}

func missingPictureWords(what string) func(NoticeItem) string {
	return func(it NoticeItem) string {
		return capitalised(pictureNamed(what, it.Subject)) + " has no picture file in HOPS's data folder, so it shows as missing"
	}
}

func uncheckedPictureWords(what string) func(NoticeItem) string {
	return func(it NoticeItem) string {
		return "HOPS couldn't look for the picture file of " + pictureNamed(what, it.Subject) + ", so it may be missing. To check: " +
			"Settings › Database, click Check database"
	}
}

func capitalised(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// The subjects of the damaged-copy-kept notice: whether HOPS made new secret keys after keeping the copy (the
// factory reset over a damaged database), so the copy's keys no longer work, or couldn't.
const (
	DamagedCopyKeysRenewed    = "keys-renewed"
	DamagedCopyKeysNotRenewed = "keys-not-renewed"
)

// ItemCopyMayNotBeWhole is the fact of the damaged-copy-kept notice's list when the damaged database couldn't be held
// still while it was copied (keepDamagedCopy); the notice's own words say it.
const ItemCopyMayNotBeWhole = "copy-may-not-be-whole"

// DamagedCopyKeysStillWork is what the kept damaged copy's notice and the factory reset's answer say after "the copy"
// when HOPS couldn't make new secret keys (one wording, tenet 12). What the keys allow: the helper-update key lets
// anyone holding it make update commands this HOPS accepts (api/helper_install.go updateKeyValid), which download the
// HOPS helper and its install script without signing in, but can't pair a computer; the CSRF key is of no use without
// a signed-in browser's own sign-in, which the copy doesn't hold (it keeps only their scrambled form).
const DamagedCopyKeysStillWork = "still holds keys that work, which would let anyone who has it download the HOPS helper " +
	"from this HOPS without signing in: don't share it"

// noticeKinds is every kind this HOPS raises. Phase 1.6 names the kinds the backups, the restore, the
// database check and the picture passes raise; phase 3.6c the restore's outcome and start-up's records.
var noticeKinds = map[string]NoticeKind{
	// Subject: the cause (restoreCauseWords); AboutAt: when the backup was made (0: not known).
	"restore-failed": {About: AboutInstall, Words: func(n ShownNotice) string {
		which := "a backup"
		if n.BackupWhen != "" {
			which = "the backup from " + n.BackupWhen
		}
		return "Couldn't restore " + which + " when HOPS restarted" + inBrackets(n.When) + ": " + RestoreFailedReason(n)
	}, Items: map[string]func(NoticeItem) string{
		itemCopyKept: func(NoticeItem) string {
			return "The backup's unpacked copy is kept in the list on Settings › Backups as \"Restore that failed\", with " +
				dbcheck.DownloadButton + " and " + dbcheck.DeleteButton
		},
		itemCopyNotSetAside: func(NoticeItem) string {
			// True whether the restore waits (its check failed), its journal was kept (undone; never tried again), or another
			// restore waits by now.
			return "HOPS couldn't set the backup's unpacked copy aside. If Settings › Backups says a restore is waiting, HOPS " +
				"tries that one when it next starts: to stop that, click Cancel the restore there"
		},
	}, Inline: true},
	"restore-backgrounds-kept": {About: AboutInstall, Words: func(n ShownNotice) string {
		return "The backup you restored" + inBrackets(n.When) + " was made before backups held the backgrounds list, so Settings › Backgrounds " +
			"keeps today's list, and any background the restored dashboards use that wasn't in it is added in the " +
			"Uploads category"
	}, Info: true},
	// Start-up's records after a committed upgrade (Detail, logged: why; Subject of version-not-recorded: the release).
	"upgrade-not-recorded": {About: AboutInstall, Words: func(n ShownNotice) string {
		return "HOPS converted your data" + inBrackets(n.When) + " and it is in use, but it couldn't note what went wrong after the conversion, " +
			"so some old files may still be in its data folder. " + plainerr.DataFolderCheckSentence
	}},
	"upgrade-tidy-not-recorded": {About: AboutInstall, Words: func(n ShownNotice) string {
		return "HOPS couldn't note that it finished tidying up after converting your data" + inBrackets(n.When) + ", so it tidies up again when " +
			"it next starts; nothing more is removed. " + plainerr.DataFolderCheckSentence
	}},
	"version-not-recorded": {About: AboutInstall, Words: func(n ShownNotice) string {
		return "HOPS couldn't note that version" + space(n.Subject) + " now uses this data" + inBrackets(n.When) + ". " + plainerr.DataFolderCheckSentence
	}},
	// Subject: "undone" or "applied"; Detail (logged): what the undo found.
	"restore-recovered": {About: AboutInstall, Words: func(n ShownNotice) string {
		if n.Subject == "undone" {
			return "A restore was interrupted, so HOPS undid it when it started again" + inBrackets(n.When) + ": your data is as it was before " +
				"the restore. Try the restore again on Settings › Backups"
		}
		return "A restore was interrupted, and HOPS finished it when it started again" + inBrackets(n.When) + ": the " +
			"restored data is in use"
	}},
	// Subject: whether HOPS made new secret keys after keeping the copy (DamagedCopyKeysRenewed), or couldn't (any
	// other: the safe words, that the copy's keys still work). Its list: ItemCopyMayNotBeWhole, or none.
	"damaged-copy-kept": {About: AboutInstall, Words: func(n ShownNotice) string {
		var where string
		for _, it := range n.Items {
			where += it.Words + ". "
		}
		where += "It is on Settings › Backups: to keep it, click " + dbcheck.DownloadButton + " on its row; once you no longer " +
			"need it, click " + dbcheck.DeleteButton + " there"
		if n.Subject == DamagedCopyKeysRenewed {
			return "HOPS kept a copy of the damaged database" + inBrackets(n.When) + ". " + where + ". HOPS then made new secret " +
				"keys, so the ones in the copy no longer work; an update command for a HOPS helper copied before then no " +
				"longer works either: get a new one on Settings › HOPS helpers (Manage › Update the helper on that computer's row)"
		}
		return "HOPS kept a copy of the damaged database" + inBrackets(n.When) + ", but couldn't make new secret keys after it, " +
			"so the copy " + DamagedCopyKeysStillWork + ". " + where
	}, Items: map[string]func(NoticeItem) string{
		ItemCopyMayNotBeWhole: func(NoticeItem) string {
			return "The copy may not be whole, because the database couldn't be held still while it was copied"
		},
	}, Inline: true},
	"damaged-before-restore": {About: AboutInstall, Words: func(n ShownNotice) string {
		return "The database HOPS had before the restore was damaged" + inBrackets(foundByWords(n.Subject)) + ". The " +
			"restore" + inBrackets(n.When) + " replaced it, so HOPS no longer uses it, and HOPS checks the restored database when it " +
			"starts. Nothing to do"
	}},
	"pictures-removed": {About: AboutInstall, Words: func(n ShownNotice) string {
		return "Some pictures couldn't be kept" + removalEventWords(n.Subject) + inBrackets(n.When) + ". See which, and where they were used, " +
			"on Settings › Database › Removed pictures"
	}, PicturesRemoved: true},
	// An import's list (Subject: the file's name as the list records it): one notice per file name, gone with the last
	// list from that file (DeleteRemoval; phase 3.9 b12y).
	ImportPicturesRemovedKind: {About: AboutInstall, Words: func(n ShownNotice) string {
		return "Some pictures couldn't be kept when " + importedFileWords(n.Subject) + " was imported" + inBrackets(n.When) +
			". See which, and where they were used, on Settings › Database › Removed pictures"
	}, PicturesRemoved: true},
	"picture-not-removed": {About: AboutInstall, Words: func(n ShownNotice) string {
		return "HOPS couldn't delete a picture file" + inBrackets(joined(n.Subject, n.When)) + " that nothing uses any more. Delete it on " +
			"Settings › Backups"
	}},
	"restore-facts-lost": {About: AboutInstall, Words: func(n ShownNotice) string {
		return lostWords(n.Subject) + " couldn't be read from the database HOPS had before the restore" + inBrackets(n.When) +
			", which may be damaged, so " + lostOutcome(n.Subject) + ". The restore itself went ahead"
	}},
	"pictures-missing": {About: AboutInstall, Words: func(n ShownNotice) string {
		return "Some pictures your icons or backgrounds use aren't in HOPS's data folder" + removalEventWords(n.Subject) +
			inBrackets(n.When) + ", so they show as missing. Settings › Database › Check database lists each one, where it is used, and " +
			"offers to remove it"
	}, Items: map[string]func(NoticeItem) string{
		ItemIconMissing:         missingPictureWords("icon"),
		ItemBackgroundMissing:   missingPictureWords("background"),
		ItemIconUnchecked:       uncheckedPictureWords("icon"),
		ItemBackgroundUnchecked: uncheckedPictureWords("background"),
	}},
	// About the data (decision 10; controller, review 1, #4): the listing travels with the data it describes, so a
	// restore brings the restored data's listing and drops the replaced one.
	// Its list: the listing's lines and the items the upgrade raised (report.go; round 29: one report). Items: init.
	upgradeNoticeKind: {About: AboutData, Words: reportNoticeWords, Info: true},
	// A restore's one report (report.go): raised inside the restored data, so it rolls back with it. Items: init.
	RestoreReportKind: {About: AboutData, Words: reportNoticeWords, Info: true},
	filesNotRemovedKind: {About: AboutInstall, Words: func(n ShownNotice) string {
		return "HOPS couldn't finish tidying up some old files" + inBrackets(n.When) + ". Each one is listed, with what to do"
	}},
	// Subject: the port the "HOPS is updating" page answered on, when it couldn't read the saved one, and the port HOPS
	// answers on once up (StartPagePortSubject); Detail: why (controller, 2026-12-06, review 3.6c list fixes Q1: told
	// to the admin once HOPS is up, never only logged; review 3.6c list r2, N1: true whether the ports agree or not).
	StartPagePortKind: {About: AboutInstall, Words: startPagePortWords, Info: true},
	// Detail (logged): why the address couldn't be noted (f1 ruling 2).
	AddressNotNotedKind: {About: AboutInstall, Words: func(n ShownNotice) string {
		return "HOPS couldn't note in its data folder the address it answers on now" + inBrackets(n.When) + ". HOPS works " +
			"as usual; it only matters if a later start goes wrong: the page HOPS shows while it starts may then open at an " +
			"older address, or at HOPS's default port, instead of this one, and if the port saved in Settings › Global " +
			"settings › Server can't be used, HOPS can't go back to this address. " + plainerr.DataFolderCheckSentence +
			"; HOPS notes the address again each time it starts"
	}},
	// Subject: how many backups from before a start that made a new HOPS found, or that it couldn't look
	// (started_as_new.go; Task 8.39).
	StartedAsNewKind: {About: AboutInstall, Words: startedAsNewWords},
	// The 3.2 Sample's one-time add (sample_add.go); its list is the dashboards added, named in its words.
	"sample-added": {About: AboutData, Words: sampleAddedWords, Items: map[string]func(NoticeItem) string{
		itemSampleDashboard:   func(it NoticeItem) string { return "The dashboard " + quoted(it.Subject) },
		itemSampleRenamed:     func(it NoticeItem) string { return "The dashboard " + quoted(it.Subject) },
		itemAdminTools:        func(it NoticeItem) string { return "The dashboard " + quoted(it.Subject) },
		itemAdminToolsRenamed: func(it NoticeItem) string { return "The dashboard " + quoted(it.Subject) },
	}, Info: true, Inline: true},
}

// reportNoticeWords is a report's one line, from how many of its lines are to look at (readyReport).
func reportNoticeWords(n ShownNotice) string {
	return ReportWords(n.Kind, n.Subject, n.When, n.BackupWhen, n.LookAt)
}

// The reports' items are worded by the folded notices' own kinds (reportItemWords), so they are set here, after
// noticeKinds is made (a reference inside its own literal would be an initialisation cycle).
func init() {
	for _, k := range []string{upgradeNoticeKind, RestoreReportKind} {
		v := noticeKinds[k]
		v.Items = reportItemWords()
		noticeKinds[k] = v
	}
}

// lostWords names a group of facts the carry couldn't read (carry.go's carryGroups).
func lostWords(group string) string {
	switch group {
	case "backups":
		return "Your list of backups, their pins and which pictures they need"
	case "health":
		return "The record of the database's health"
	case "removed-pictures":
		return "The lists of removed pictures"
	case "notices":
		return "Some notices about HOPS itself"
	case "version-check":
		return "The last check for a new release of HOPS"
	case "sample-added":
		return "The record that HOPS had already added its Sample dashboards"
	case "save-counts":
		return "The save counts of the dashboards HOPS had before the restore"
	}
	return "Some of HOPS's records" + inBrackets(quotedOrNone(group))
}

// lostOutcome says what that means now.
func lostOutcome(group string) string {
	switch group {
	case "backups":
		// A backup holds no backups list (the scrub empties it), so the restored list starts with none of them.
		return "the list of backups on Settings › Backups has none of them. The backup files are still in the backups " +
			"folder: Settings › Backups lists each one under the list, as a file that isn't in it. To use one again, " +
			"click " + dbcheck.DownloadButton + " on its row, then add the file with Add a backup from a file"
	case "health":
		// A backup holds no health record (the scrub empties it).
		return "HOPS has no record of it now. Run Check database on Settings › Database to check the database again"
	case "removed-pictures":
		return "they are lost; the pictures themselves were already removed"
	case "notices":
		return "they are lost"
	case "version-check":
		return "HOPS has no record of it now. To check again, open About HOPS (" + plainerr.AboutIconWhere + ") and click Check now"
	case "sample-added":
		return "if the backup was made before HOPS 3.2.0, HOPS adds them again. If you don't want them, delete them on Settings › Dashboards"
	case "save-counts":
		return "HOPS set the restored dashboards' save counts from its clock. If a dashboard was open for editing " +
			"before the restore, reload that page before you save"
	}
	return "they are as the restored backup had them"
}

// unknownKindWords: a kind this HOPS doesn't know (decision 12).
func unknownKindWords(kind, when string) string {
	return "This is a notice this HOPS doesn't recognise (its kind is " + quoted(kind) + prefixed(", raised ", when) + "); it may come from a newer " +
		"release of HOPS, which can say what it means. Nothing to do here: dismiss it once you have read this"
}

func quoted(s string) string { return plainerr.Quoted(s) }

// The pieces that name a subject, each empty when there is none, so words never read `""` (R4).
func quotedOrNone(s string) string {
	if s == "" {
		return ""
	}
	return quoted(s)
}

func space(s string) string {
	if s == "" {
		return ""
	}
	return " " + s
}

func prefixed(p, s string) string {
	if s == "" {
		return ""
	}
	return p + s
}

// joined is the non-empty parts, with ", " between them.
func joined(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, ", ")
}

func inBrackets(s string) string {
	if s == "" {
		return ""
	}
	return " (" + s + ")"
}

// foundByWords names the check that found damage.
func foundByWords(by string) string {
	switch by {
	case "full-check":
		return "found by Check database"
	case "start-check":
		return "found when HOPS started"
	case "backup-check":
		return "found before a backup"
	case "save-check":
		return "found by the check after a save"
	case "":
		return ""
	}
	return "found by a check this HOPS doesn't recognise: " + quoted(by)
}

// removalEventWords says when, with its leading space ("" for no event).
func removalEventWords(event string) string {
	switch event {
	case "upgrade":
		return " when HOPS was upgraded"
	case "restore":
		return " when a backup was restored"
	case "import":
		return " when a file was imported"
	case "":
		return ""
	}
	return " (" + quoted(event) + ")"
}

// ImportPicturesRemovedKind is an import's "Some pictures couldn't be kept" notice (Subject: the file's name).
const ImportPicturesRemovedKind = "import-pictures-removed"

// importedFileWords names an imported file in quotes, or "a file" when the import wasn't given its name.
func importedFileWords(name string) string {
	if name == "" || name == importUnnamedFile {
		return "a file"
	}
	return quoted(name)
}

// ErrNoNotice: no notice has that id (it may have been dismissed meanwhile).
var ErrNoNotice = errors.New("that notice isn't there any more; reload the page")

const (
	noticeFailed = "couldn't record a notice for the admin. Restart HOPS from Settings › Global settings; if it " +
		"keeps happening, " + plainerr.DataFolderCheck
	noticeReadFailed = "couldn't read the notices. Reload the page; if it keeps happening, restart HOPS from " +
		"Settings › Global settings"
)

// NewNotice is a notice to raise.
type NewNotice struct {
	Kind    string // a kind in noticeKinds
	Subject string // a name the words use; "" for none
	At      int64  // when it was raised (HOPS's clock, ms)
	AboutAt int64  // a moment the words name; 0 for none
	Detail  string // its technical side: logged once (LogNoticeDetail), never shown; stored only for detailReadLater
	Items   []NoticeItem
	// IntoReport: raised by this start's upgrade after its conversion, so said as a line of its report (RaiseIntoReport;
	// round 29); never stored.
	IntoReport bool
}

// NoticeItem is one entry of a notice's list: a fact (batch-2 review C7), never a sentence.
type NoticeItem struct {
	Subject string // a name the fact is about (an icon's name); its kind's words name it
	Kind    string // what is true of it: a fact the notice's kind words (NoticeKind.Items)
	Detail  string // raw technical words: kept with the notice and written to HOPS's log, never shown (fix round 22)
	// Words: the line's plain words, made when shown (ListNotices); never stored.
	Words string
	// LookAt: a line of the upgrade's list the reader may want to look at (Change.LookAt); never stored.
	LookAt bool
	// BackupAt: the backup's made-at the line's words name at BackupMomentMark (Change.At; 0 for none).
	BackupAt int64
	// facts: how many stored facts the line stands for (alikeAsOne merges those that read the same); never stored
	// or sent.
	facts int
}

// ShownNotice is a stored notice with its words.
type ShownNotice struct {
	ID       int64
	Kind     string
	Subject  string
	RaisedAt int64
	Count    int
	AboutAt  int64
	Items    []NoticeItem
	// Known: a kind this HOPS names. An unknown kind is still listed, with unknownKindWords.
	Known  bool
	About  string // AboutInstall or AboutData; "" for an unknown kind
	Info   bool   // NoticeKind.Info
	Inline bool   // NoticeKind.Inline
	// When marks where RaisedAt goes in the words (MomentMark), and BackupWhen where AboutAt goes (BackupMomentMark);
	// "" for none. The words name them (a stored notice never reads as new: review S4), and the page puts each moment
	// there in the Date and time style (HOPS never writes the time itself: review R1, round 3).
	When       string
	BackupWhen string
	Words      string
	// LookAt: how many lines of the upgrade's list the reader may want to look at; they come first in Items.
	LookAt int
	// Report: an upgrade's or a restore's one report (round 29); ReportFile: its file's name in the reports folder
	// ("" when none was written yet).
	Report     bool
	ReportFile string
	// PicturesRemoved: it tells that HOPS removed pictures still listed on Settings › Database › Removed pictures (a
	// kind that says so, or a report whose upgrade or restore removed some: ItemPicturesRemoved); Link is then that
	// list (Task 195: the admin is told at sign-in, with a way there).
	PicturesRemoved bool
	Link            *NoticeLink
}

// noticeDetailLog is the log message of a notice's technical side (LogNoticeDetail).
const noticeDetailLog = "the technical side of a notice on the admin's pages"

// LogNoticeDetail writes n's technical side to HOPS's log, once, when what n tells of has happened (the screen shows its
// words alone: owner, 2026-12-08, "failure technical details should go"; fix round 25). Nothing when it has none.
// component is the part of HOPS it is about ("restore", "upgrade"…).
func LogNoticeDetail(component string, n NewNotice) {
	if strings.TrimSpace(n.Detail) == "" {
		return
	}
	slog.Warn(noticeDetailLog, "component", component, "notice", n.Kind, "subject", n.Subject, "detail", n.Detail)
}

// detailReadLater are the kinds whose technical words are read back after they are raised: the restore's own notices,
// raised inside the carry's transaction in the staged file, are logged once the restore is in place (logRestored).
var detailReadLater = map[string]bool{"restore-facts-lost": true, "damaged-before-restore": true}

// RaiseNotice records a notice, in a transaction of its own (raiseNotice inside a caller's).
func RaiseNotice(ctx context.Context, db *sql.DB, n NewNotice) error {
	return inTxAs(ctx, db, noticeFailed, func(q querier) error { return raiseNotice(ctx, q, n) })
}

// raiseNotice records n inside q: a new row, or the one row of its kind and subject updated (its moment,
// count, detail and list). A kind HOPS's code doesn't name is refused: that is a fault in HOPS, never
// stored quietly.
func raiseNotice(ctx context.Context, q querier, n NewNotice) error {
	k, ok := noticeKinds[n.Kind]
	if !ok {
		return failure(noticeFailed, "raising a notice", fmt.Errorf("kind %q is not one HOPS names", n.Kind))
	}
	for _, it := range n.Items {
		if k.Items[it.Kind] == nil {
			return failure(noticeFailed, "raising a "+n.Kind+" notice", fmt.Errorf("its list's fact %q is not one HOPS words", it.Kind))
		}
	}
	if n.At <= 0 {
		return failure(noticeFailed, "raising a "+n.Kind+" notice", errors.New("no time it was raised"))
	}
	// The technical words are stored only for the kinds HOPS reads them back from (review R24-7): every other kind's
	// are logged where it is raised (LogNoticeDetail), and a stored copy would only travel, unread, into every backup.
	if !detailReadLater[n.Kind] {
		n.Detail = ""
	}
	// "subject IS ?": the table's one rule is the index on (kind, ifnull(subject, '')); finding the row by subject IS ?
	// keeps no-subject notices to one.
	var id int64
	err := q.QueryRowContext(ctx, `SELECT id FROM notices WHERE kind = ? AND subject IS ?`, n.Kind, nullText(n.Subject)).Scan(&id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		r, err := q.ExecContext(ctx, `INSERT INTO notices (kind, subject, raised_at, count, about_at, detail) VALUES (?, ?, ?, 1, ?, ?)`,
			n.Kind, nullText(n.Subject), n.At, nullMoment(n.AboutAt), nullText(n.Detail))
		if err != nil {
			return failure(noticeFailed, "adding a "+n.Kind+" notice", err)
		}
		if id, err = r.LastInsertId(); err != nil {
			return failure(noticeFailed, "reading the new notice's number", err)
		}
	case err != nil:
		return failure(noticeFailed, "looking for an earlier "+n.Kind+" notice", err)
	default:
		if _, err := q.ExecContext(ctx, `UPDATE notices SET raised_at = ?, count = coalesce(count, 0) + 1, about_at = ?, detail = ?
WHERE id = ?`, n.At, nullMoment(n.AboutAt), nullText(n.Detail), id); err != nil {
			return failure(noticeFailed, "updating the "+n.Kind+" notice", err)
		}
		if _, err := q.ExecContext(ctx, `DELETE FROM notice_items WHERE notice_id = ?`, id); err != nil {
			return failure(noticeFailed, "replacing the "+n.Kind+" notice's list", err)
		}
	}
	for i, it := range n.Items {
		if _, err := q.ExecContext(ctx, `INSERT INTO notice_items (notice_id, position, subject, kind, detail) VALUES (?, ?, ?, ?, ?)`,
			id, i, it.Subject, it.Kind, nullText(it.Detail)); err != nil {
			return failure(noticeFailed, "adding the "+n.Kind+" notice's list", err)
		}
	}
	return nil
}

// ListNotices is every stored notice, oldest first, with its words. An unknown kind is listed too.
func ListNotices(ctx context.Context, q querier) ([]ShownNotice, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, kind, coalesce(subject, ''), raised_at, coalesce(count, 1), coalesce(about_at, 0)
FROM notices ORDER BY raised_at, id`)
	if err != nil {
		return nil, failure(noticeReadFailed, "reading the notices", err)
	}
	var out []ShownNotice
	at := map[int64]int{}
	for rows.Next() {
		var n ShownNotice
		if err := rows.Scan(&n.ID, &n.Kind, &n.Subject, &n.RaisedAt, &n.Count, &n.AboutAt); err != nil {
			rows.Close()
			return nil, failure(noticeReadFailed, "reading a notice", err)
		}
		at[n.ID] = len(out)
		out = append(out, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, failure(noticeReadFailed, "reading the notices", err)
	}
	items, err := q.QueryContext(ctx, `SELECT notice_id, subject, kind, coalesce(detail, '') FROM notice_items ORDER BY notice_id, position`)
	if err != nil {
		return nil, failure(noticeReadFailed, "reading the notices' lists", err)
	}
	defer items.Close()
	for items.Next() {
		var id int64
		var it NoticeItem
		if err := items.Scan(&id, &it.Subject, &it.Kind, &it.Detail); err != nil {
			return nil, failure(noticeReadFailed, "reading a notice's list", err)
		}
		if i, ok := at[id]; ok {
			out[i].Items = append(out[i].Items, it)
		}
	}
	if err := items.Err(); err != nil {
		return nil, failure(noticeReadFailed, "reading the notices' lists", err)
	}
	// A listing's lines are facts (upgrade_changes), worded now, after the notice's own list: the lines to look at
	// first (owner, 2026-12-05), and how many there are.
	lines, err := readChanges(ctx, q)
	if err != nil {
		return nil, err
	}
	var where placeOrder
	if len(lines) > 0 {
		if where, err = readPlaceOrder(ctx, q); err != nil {
			return nil, err
		}
	}
	for id, cs := range lines {
		if i, ok := at[id]; ok {
			ordered, _ := orderLines(cs, where)
			items := groupedLines(ordered)
			out[i].Items = append(out[i].Items, items...)
			for _, it := range items {
				if it.LookAt {
					out[i].LookAt++
				}
			}
		}
	}
	for i := range out {
		out[i].When, out[i].BackupWhen = momentMark(out[i].RaisedAt, MomentMark), momentMark(out[i].AboutAt, BackupMomentMark)
		// The list first: a notice's words may name its lines (restore-failed).
		k, ok := noticeKinds[out[i].Kind]
		if isReport(out[i].Kind) {
			readyReport(&out[i])
		}
		for j, it := range out[i].Items {
			if it.Words == "" {
				out[i].Items[j] = itemWords(k.Items, it)
			}
		}
		if ok {
			out[i].Known, out[i].About, out[i].Info, out[i].Inline = true, k.About, k.Info, k.Inline
			out[i].Words = k.Words(out[i])
			out[i].PicturesRemoved = out[i].PicturesRemoved || k.PicturesRemoved
		} else {
			out[i].Words = unknownKindWords(out[i].Kind, out[i].When)
		}
	}
	if err := stillListed(ctx, q, out); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].PicturesRemoved {
			l := removedPicturesLink
			out[i].Link = &l
		}
	}
	return out, nil
}

// stillListed: a report says pictures were removed only while Settings › Database › Removed pictures still lists some
// from its kind of event (an upgrade's, a restore's); once the admin has deleted those lists, there is nothing to see.
// (An import's notice goes with its file's last list: DeleteRemoval.)
func stillListed(ctx context.Context, q querier, ns []ShownNotice) error {
	asked := false
	for _, n := range ns {
		asked = asked || (n.PicturesRemoved && n.Report)
	}
	if !asked {
		return nil
	}
	events := map[string]bool{}
	if err := eachRow(ctx, q, `SELECT DISTINCT event FROM picture_removals`, func(s scanner) error {
		var e string
		if err := s.Scan(&e); err != nil {
			return err
		}
		events[e] = true
		return nil
	}); err != nil {
		return failure(noticeReadFailed, "reading which removed-pictures lists there are", err)
	}
	for i, n := range ns {
		if !n.PicturesRemoved || !n.Report {
			continue
		}
		event := "restore"
		if n.Kind == upgradeNoticeKind {
			event = "upgrade"
		}
		ns[i].PicturesRemoved = events[event]
	}
	return nil
}

// Shown is n as ListNotices would show it once raised (id 0): for a notice that couldn't be recorded, shown
// for the run instead (never dropped).
func Shown(n NewNotice) ShownNotice {
	out := ShownNotice{Kind: n.Kind, Subject: n.Subject, RaisedAt: n.At, Count: 1, AboutAt: n.AboutAt,
		When: momentMark(n.At, MomentMark), BackupWhen: momentMark(n.AboutAt, BackupMomentMark)}
	k, ok := noticeKinds[n.Kind]
	for _, it := range n.Items {
		out.Items = append(out.Items, itemWords(k.Items, it))
	}
	if ok {
		out.Known, out.About, out.Info, out.Inline = true, k.About, k.Info, k.Inline
		out.Words = k.Words(out)
		if k.PicturesRemoved {
			l := removedPicturesLink
			out.PicturesRemoved, out.Link = true, &l
		}
	} else {
		out.Words = unknownKindWords(n.Kind, out.When)
	}
	return out
}

// momentMark is where a moment (ms) goes in a notice's words: mark, which the page replaces with the moment in the
// Date and time style (never a time HOPS writes itself: review R1, round 3); "" for none.
func momentMark(ms int64, mark string) string {
	if ms <= 0 {
		return ""
	}
	return mark
}

// itemWords words a stored fact of a notice's list with its kind's words (its raw detail is never shown: HOPS's log
// has it, from when it was raised; fix round 22). A fact the kind doesn't word (a newer HOPS's) is said, never dropped.
func itemWords(words map[string]func(NoticeItem) string, it NoticeItem) NoticeItem {
	if w := words[it.Kind]; w != nil {
		it.Words = w(it)
	} else {
		it.Words = "A line this HOPS doesn't recognise (" + quoted(it.Kind) + "); it may come from a newer release of HOPS"
	}
	return it
}

// DismissNotice deletes the notice (its list goes with it).
func DismissNotice(ctx context.Context, db *sql.DB, id int64) error {
	r, err := db.ExecContext(ctx, `DELETE FROM notices WHERE id = ?`, id)
	if err != nil {
		return failure(changeFailed, "dismissing notice "+strconv.FormatInt(id, 10), err)
	}
	if n, err := r.RowsAffected(); err != nil {
		return failure(changeFailed, "dismissing notice "+strconv.FormatInt(id, 10)+": reading how many rows went", err)
	} else if n == 0 {
		return ErrNoNotice
	}
	return nil
}

// installKinds are the kinds about the install, sorted: what a restore carries (carry.go) and a
// backup leaves out (scrub.go).
func installKinds() []string {
	var out []string
	for k, v := range noticeKinds {
		if v.About == AboutInstall {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// knownKinds are every kind HOPS's code names, sorted.
func knownKinds() []string {
	var out []string
	for k := range noticeKinds {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// MarkDoneOnce records that the one-time event name has happened, at at. first is true the first time
// only; after that the first time is kept.
func MarkDoneOnce(ctx context.Context, q querier, name string, at int64) (first bool, err error) {
	if strings.TrimSpace(name) == "" || at <= 0 {
		return false, failure(changeFailed, "recording a one-time event", errors.New("no name or no time"))
	}
	r, err := q.ExecContext(ctx, `INSERT INTO once_done (name, done_at) VALUES (?, ?) ON CONFLICT (name) DO NOTHING`, name, at)
	if err != nil {
		return false, failure(changeFailed, "recording the one-time event "+name, err)
	}
	n, err := r.RowsAffected()
	if err != nil {
		return false, failure(changeFailed, "recording the one-time event "+name+": reading how many rows changed", err)
	}
	return n == 1, nil
}

// DoneOnce says whether the one-time event name has happened, and when.
func DoneOnce(ctx context.Context, q querier, name string) (at int64, done bool, err error) {
	err = q.QueryRowContext(ctx, `SELECT done_at FROM once_done WHERE name = ?`, name).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, failure(noticeReadFailed, "reading the one-time event "+name, err)
	}
	return at, true, nil
}

// onceFirstCleanupWait records when an upgrade moved 3.0 or 3.1's three backup settings to one number (Task 172):
// the first automatic clean-up waits FirstCleanupWait after it.
const onceFirstCleanupWait = "first-cleanup-wait"

// FirstCleanupWait is how long the first automatic clean-up after that move waits, so the upgrade's list says what
// it will delete before it does (Task 172; owner, 2026-12-05).
const FirstCleanupWait = 24 * 60 * 60 * 1000 // ms

// FirstCleanupWaitUntil is when the automatic clean-ups may delete backups again after the move to one backup
// number (0: no move, so no wait: a new install's clean-ups don't wait).
func FirstCleanupWaitUntil(ctx context.Context, q querier) (int64, error) {
	at, done, err := DoneOnce(ctx, q, onceFirstCleanupWait)
	if err != nil || !done {
		return 0, err
	}
	return at + FirstCleanupWait, nil
}

// WordsWithoutMoment are n's words for a page that gives the moment itself (Settings › Backups frames a restore's
// notice with it): no moment and no mark, so the page says it once, through the one formatter (review R1, round 3).
func (n ShownNotice) WordsWithoutMoment() string {
	n.When, n.BackupWhen = "", ""
	if k, ok := noticeKinds[n.Kind]; ok {
		return k.Words(n)
	}
	return unknownKindWords(n.Kind, "")
}

// alikeAsOne words the ordered lines, and makes lines that would read exactly the same one line, so the reader never
// sees two identical lines (controller, 2026-12-06). Lines about ONE thing (the same inner
// reference: one tile with two settings HOPS doesn't know) become one line about that thing that says how many
// (sameThingWords); lines about different things (two tiles named "Untitled" in one folder, both with no address)
// become one line that names them all ("each of the 2 tiles named "Untitled""), or, when the line names no tile or
// folder, says how many there are (manyThingsWords). "Each of the N" is said only of N different things (review
// 3.6c list fixes, M1).
func alikeAsOne(ordered []Change) []NoticeItem {
	items, _ := alikeWith(ordered)
	return items
}

// alikeWith is alikeAsOne, with the changes each line stands for.
func alikeWith(ordered []Change) (items []NoticeItem, same [][]Change) {
	type thing struct {
		c     Change
		words string
		facts int
	}
	type thingKey struct {
		words    string
		at       int64
		kind, id string
	}
	var things []*thing
	byThing := map[thingKey]*thing{}
	for _, c := range ordered {
		w := c.Words()
		k := thingKey{w, c.At, c.Place.Kind, c.ID}
		if o, ok := byThing[k]; ok && c.ID != "" {
			o.facts++
			continue
		}
		o := &thing{c: c, words: w, facts: 1}
		if c.ID != "" {
			byThing[k] = o
		}
		things = append(things, o)
	}
	for _, o := range things {
		if o.facts > 1 {
			o.words = sameThingWords(o.c, o.words, o.facts)
		}
	}
	type key struct {
		words string
		at    int64 // the same words about two backups read differently on the page, each with its time
	}
	at := map[key]int{}
	for _, o := range things {
		k := key{o.words, o.c.At}
		if i, ok := at[k]; ok {
			same[i] = append(same[i], o.c)
			items[i].facts += o.facts
			continue
		}
		at[k] = len(items)
		items = append(items, NoticeItem{Words: o.words, LookAt: o.c.LookAt(), BackupAt: o.c.At, facts: o.facts})
		same = append(same, []Change{o.c})
	}
	for i, cs := range same {
		named := true // each a tile or folder of its own (an inner reference), so "each of the N" is true
		for _, c := range cs {
			named = named && c.ID != ""
		}
		if len(cs) > 1 {
			items[i].Words = manyThingsWords(cs[0], items[i].Words, len(cs), named)
		}
	}
	return items, same
}

// groupedLines are an upgrade's or a restore's ordered lines as its report shows them: those that read the same as one
// (alikeAsOne), then those of one kind in several places that ask nothing as one, where the first was (groupKey). An
// import's lines aren't grouped: its result names each place its preview named.
func groupedLines(ordered []Change) []NoticeItem {
	items, same := alikeWith(ordered)
	groups := map[string][]int{}
	for i, cs := range same {
		if k := groupKey(cs[0]); k != "" {
			groups[k] = append(groups[k], i)
		}
	}
	out := items[:0:0]
	for i, cs := range same {
		g := groups[groupKey(cs[0])]
		if len(g) > 1 {
			if g[0] != i {
				continue
			}
			var all []Change
			facts := 0
			for _, j := range g {
				facts += items[j].facts
				all = append(all, same[j]...)
			}
			items[i].facts, items[i].Words = facts, groupWords(all, facts)
		}
		out = append(out, items[i])
	}
	return out
}
