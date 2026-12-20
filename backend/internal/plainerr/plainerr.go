// Package plainerr names a Go error's cause in words a user can act on, so a
// message shown to the user never carries raw Go error text or a path. The
// raw error belongs in the log; callers log it.
package plainerr

import (
	"errors"
	"io/fs"
	"runtime"
	"strings"
	"syscall"
)

// LogsHaveReason is where a message whose failure has a technical side points for it, said one way everywhere (owner,
// 2026-12-08: "failure technical details should go"; fix round 25): no screen shows a Details fold any more, and
// Settings › Logs keeps HOPS's log lines only until HOPS next restarts, so the words say so. A message shown while
// HOPS can't open Settings (the can't-start page) never uses it.
const LogsHaveReason = "Settings › Logs has the technical reason, until HOPS next restarts"

// The words for a redirect HOPS stopped at, one wording wherever it is said (tenet 12; Task 5.A5b, pen test C6): the
// status check's badge, the frame check, Look up, From address and the file check.
const (
	SentOnTooOften = "it kept sending HOPS on to another page, too many times"
	SentOnNotWeb   = "it sent HOPS on to an address that isn't a web address, which HOPS can't check"
)

// AboutButtonWhere is where About HOPS is opened, said one way everywhere (review 3.6c list r19, R19-1; R5, tenet 12):
// its ⓘ button is in the top bar, and moves into the bar's ☰ menu when the bar is short of room (Navbar's helpInMenu).
// The browser's twin is ABOUT_BUTTON_WHERE (lib/utils/reportWhere.ts), checked to be the same words.
const AboutButtonWhere = "the " + AboutIconWhere + ", or in its ☰ menu"

// AboutIconWhere is About HOPS's ⓘ, where it is in the top bar: the place itself, typed once (AboutButtonWhere and
// DataFolderWhere are built from it). The browser's twin is ABOUT_ICON_WHERE.
const AboutIconWhere = "ⓘ in the top bar"

// DataFolderWhere is where HOPS's data folder is found, said one short way after the data folder is named (owner,
// 2026-12-10, review 3.6e-h: "shorten everywhere"): About HOPS shows it. The browser's twin is DATA_FOLDER_WHERE.
const DataFolderWhere = "(About HOPS, " + AboutIconWhere + ", shows where)"

// ReportWhere is where to report a fault in HOPS, in the one wording every "please report it" uses (review 3.6c list
// r18, R18-1; r19, R19-1; R29 7, R5, tenet 12): About HOPS's Report issue opens the issues page. A request joins it
// with " in " ("please report it in " + ReportWhere), never a colon. The browser's twin is REPORT_WHERE.
const ReportWhere = "About HOPS (" + AboutButtonWhere + ") › Report issue"

// FaultInHOPS is the one way a fault in HOPS's own code is said (review 3.6e-g H6; tenet 12, R28): never the admin's
// doing. Every message that says it uses this constant (TestAFaultInHOPSIsSaidOneWayWrittenOnce).
const FaultInHOPS = "This is a fault in HOPS, not something you did"

// Cause is err's cause in plain words, or "" when it is none of the common
// ones (only the log then says what happened).
func Cause(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, syscall.ENOSPC):
		return "the disk is full"
	case errors.Is(err, syscall.EDQUOT):
		return "the disk quota is used up"
	case windowsErrno(err, windowsDiskFull...):
		return "the disk is full"
	case windowsErrno(err, windowsQuotaUsedUp...):
		return "the disk quota is used up"
	case errors.Is(err, syscall.EROFS):
		return "HOPS's data folder is read-only"
	case errors.Is(err, fs.ErrPermission):
		return "HOPS isn't allowed to use a file in its data folder"
	case errors.Is(err, fs.ErrNotExist):
		return "a file HOPS needs is missing"
	}
	// SQLite's own words for the same causes (it wraps no syscall error).
	s := strings.ToLower(err.Error())
	switch {
	case strings.Contains(s, "database or disk is full") || strings.Contains(s, "no space left on device") ||
		strings.Contains(s, "not enough space on the disk"):
		return "the disk is full"
	case strings.Contains(s, "database is locked") || strings.Contains(s, "sqlite_busy"):
		return "HOPS's database was busy"
	case strings.Contains(s, "readonly database") || strings.Contains(s, "read-only file system"):
		return "HOPS's data folder is read-only"
	case strings.Contains(s, "permission denied"):
		return "HOPS isn't allowed to use a file in its data folder"
	case strings.Contains(s, "unable to open database file"):
		return "HOPS couldn't create a file it needs (it may not be allowed to write to that folder)"
	}
	return ""
}

// Windows' own error numbers for a full disk and a used-up quota (review 3.6e F2; tenet 4): Go's syscall.Errno.Is
// maps neither to ENOSPC or EDQUOT on Windows, so they are recognised by number. On Linux and macOS the same numbers
// mean other things (112 is "host is down", 39 "directory not empty"), so they count only on Windows.
var (
	windowsDiskFull = []uintptr{
		112, // ERROR_DISK_FULL: "There is not enough space on the disk."
		39,  // ERROR_HANDLE_DISK_FULL: "The disk is full."
	}
	windowsQuotaUsedUp = []uintptr{
		1295, // ERROR_DISK_QUOTA_EXCEEDED: the storage quota was exceeded.
	}
)

// onWindows says whether the error numbers above are Windows' (a variable, so a test on any computer can check them).
var onWindows = runtime.GOOS == "windows"

// windowsErrno: on Windows, err carries one of the error numbers in codes.
func windowsErrno(err error, codes ...uintptr) bool {
	if !onWindows {
		return false
	}
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return false
	}
	for _, c := range codes {
		if uintptr(errno) == c {
			return true
		}
	}
	return false
}

// Reason is a clause for a notice ("… failed: <Reason>"): the plain cause, or
// where the details are when it isn't known.
func Reason(err error) string {
	if c := Cause(err); c != "" {
		return c
	}
	return LogsHaveReason
}

// ReportWithLogs is the one way a report is asked for while Settings is open (review R24-4): "please report it" +
// ReportWithLogs. Since the Details folds went (owner, 2026-12-08), the cause is only in HOPS's log, which Settings ›
// Logs shows until HOPS next restarts.
const ReportWithLogs = " in " + ReportWhere + ", with what Settings › Logs shows (until HOPS next restarts)"

// IfItKeepsHappening is the one request for a report after a step the reader can take (review R26-4; tenet 12): "see
// Settings › Logs" named nothing to do, and the lines are gone at the next restart. The browser's twin is
// IF_IT_KEEPS_HAPPENING (lib/utils/reportWhere.ts).
const IfItKeepsHappening = "if it keeps happening, please report it" + ReportWithLogs

// TryAgain is the next step after an action that failed: do it again, and report it if it keeps happening.
const TryAgain = "Try again; " + IfItKeepsHappening + "."

// ReloadAgain is the next step after a page couldn't load or read something: reload, and report it if it keeps happening.
const ReloadAgain = "Reload the page; " + IfItKeepsHappening + "."

// LogFileWhere is where HOPS's log on its own computer is found, said one way (review R27-3): the Installation &
// Deployment Guide's Logs section has the commands, so no screen shows them. The browser's twin is LOG_FILE_WHERE.
const LogFileWhere = "the Installation & Deployment Guide, Logs, says where it is"

// LogHasReasonAtStart is where the technical reason is on a start that was refused (review 3.12 W12), where Settings ›
// Logs can't be opened: HOPS's own log on its computer, which LogFileWhere finds.
const LogHasReasonAtStart = "HOPS's log has the technical reason (" + LogFileWhere + ")"

// ReasonAtStart is Reason on a start that was refused: the plain cause, or where HOPS's own log is when it isn't known.
func ReasonAtStart(err error) string {
	if c := Cause(err); c != "" {
		return c
	}
	return LogHasReasonAtStart
}

// ReportWithLogFile is the same on the can't-start page, where Settings isn't open (review R24-4): HOPS's own log,
// which the Installation & Deployment Guide's Logs section finds (journalctl, docker logs, the console).
const ReportWithLogFile = "with HOPS's log: " + LogFileWhere

// IssuesAddress is where a fault in HOPS is reported, for a request made where About HOPS's Report issue isn't the way.
const IssuesAddress = "https://github.com/weaversgrainthorpe/HOPS/issues"

// ReportOnStartPage is the one request for a report on a page HOPS shows instead of starting (the "can't start" page),
// where neither Settings nor About HOPS opens: the address itself, and where HOPS's log is. The failed-upgrade page's
// report line says the same, with the address as a link (MigrationFailed.svelte; review R26-7).
const ReportOnStartPage = "Please report it at " + IssuesAddress + ", " + ReportWithLogFile

// IfItKeepsHappeningWithLogFile is IfItKeepsHappening where Settings › Logs can't be opened (signing in failed; review
// R27-3): About HOPS opens from the top bar when signed out too, and the log is the one on HOPS's computer. The
// browser's twin is IF_IT_KEEPS_HAPPENING_WITH_LOG_FILE.
const IfItKeepsHappeningWithLogFile = "if it keeps happening, please report it in " + ReportWhere + ", " + ReportWithLogFile

// The plain words for a connection that failed in a known way, one phrase per cause, written once and used by every
// place that says one: the tile badge, Check all links and Dead links, the Inside HOPS check, Discovery and syslog
// (review R27-2; tenet 12, R4). None names a network term.
const (
	// NetNothingListening: the connection was refused.
	NetNothingListening = "nothing is listening at that address"
	// NetCutOff: the connection was reset; it follows who cut it off ("the site", "the server").
	NetCutOff = "cut the connection off before it answered"
	// NetCantReach: no route to the address or its network, from HOPS's computer.
	NetCantReach = "HOPS can't reach that address from the computer it runs on"
	// NetNameNotFound: the name server says there is no such name.
	NetNameNotFound = "the name couldn't be found"
	// NetNameNotLookedUp: the name couldn't be looked up (the name server didn't answer, say).
	NetNameNotLookedUp = "the name couldn't be looked up"
)

// The data folder in what-to-do words (dispatch 3.6e item 6; R29, tenet 12): the room advice only when the cause is
// known to be a full disk or a used-up quota; any other failure to use the data folder says HOPS's one data-folder
// sentence, which says where to find the folder. On the can't-start page, where About HOPS isn't open, the start
// page's own sentence stands in for it.
const (
	DiskRoomCheck          = "check the disk HOPS keeps its data on has room"
	DataFolderCheck        = "check that HOPS can use its data folder " + DataFolderWhere
	DataFolderCheckAtStart = "check that HOPS is allowed to use its data folder and that the disk it is on is working"
	// DataFolderCheckAtStartSentence is DataFolderCheckAtStart starting a sentence (a constant, for the words other
	// constants make).
	DataFolderCheckAtStartSentence = "Check that HOPS is allowed to use its data folder and that the disk it is on is working"
	// DataFolderCheckSentence is DataFolderCheck starting a sentence (a constant, for the words other constants make).
	DataFolderCheckSentence = "Check that HOPS can use its data folder " + DataFolderWhere
	// ThenStartAgain ends what to do when a start was refused and the admin has put its cause right: the start-up
	// page and Settings › Backups (which a refused start still opens) say it in the same words. A refused start
	// can't be restarted from Settings, so neither points at Restart HOPS (review B, I1).
	ThenStartAgain = "then start HOPS again"
)

// diskFull: err's cause is known to be a full disk (or a used-up quota).
func diskFull(err error) bool {
	c := Cause(err)
	return c == "the disk is full" || c == "the disk quota is used up"
}

// DataFolderCheckFor is what to check about the data folder after err, in a message shown with HOPS open.
func DataFolderCheckFor(err error) string {
	if diskFull(err) {
		return DiskRoomCheck
	}
	return DataFolderCheck
}

// DataFolderCheckAtStartFor is what to check about the data folder after err, on the can't-start page.
func DataFolderCheckAtStartFor(err error) string {
	if diskFull(err) {
		return DiskRoomCheck
	}
	return DataFolderCheckAtStart
}

// Capital is s with its first letter a capital, for a sentence that starts with one of the checks above.
func Capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// RoomWhenFull is what with its data-folder sentence (either form, starting a sentence or inside one) said as the
// room advice when err's cause is a full disk: the words a failure is made with name the data folder, and only the
// cause tells that the disk is full.
func RoomWhenFull(what string, err error) string {
	if !diskFull(err) {
		return what
	}
	for _, c := range []string{DataFolderCheck, DataFolderCheckAtStart} {
		if strings.Contains(what, Capital(c)) {
			return strings.Replace(what, Capital(c), Capital(DiskRoomCheck), 1)
		}
		if strings.Contains(what, c) {
			return strings.Replace(what, c, DiskRoomCheck, 1)
		}
	}
	return what
}
