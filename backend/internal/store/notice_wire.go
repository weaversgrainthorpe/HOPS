package store

// The admin's notices as GET /api/config sends them (`notices`), written once here and generated to the browser
// (cmd/twinsgen, frontend/src/lib/generated/wire.ts; R28, review B13): the server words each one (store notices from
// their facts, api's worked-out ones from theirs); the browser shows them as sent.

// HOPS never writes a time in the words it sends (tenet 13; review R1, round 3): a notice's words, and a line's,
// carry a mark where its moment goes, sent as AtText (BackupAtText) beside the moment itself, and the page puts the
// moment there through the one formatter, in the Date and time style. So no screen shows a moment in the server's
// own form, or shows one twice; a page that gives the moment itself takes words with none (WordsWithoutMoment).
const (
	// MomentMark is where a notice's (or a line's) moment goes in its words.
	MomentMark = "{when}"
	// BackupMomentMark is where a backup's made-at goes (a restore that failed names its backup), shown with its
	// seconds as every backup's time is.
	BackupMomentMark = "{backup made}"
)

// Notice is one notice for the signed-in admin.
type Notice struct {
	ID string `json:"id"`
	// Kind: a stored notice's kind ("" for one worked out each time).
	Kind string `json:"kind,omitempty"`
	Text string `json:"text"`
	// Level is "warning" for a problem, "error" for a failure shown red (a damaged database); empty is information.
	Level string `json:"level,omitempty"`
	// Sticky: it can't be dismissed; it goes when its cause is fixed.
	Sticky bool `json:"sticky,omitempty"`
	// Link points at the Settings page where the notice can be acted on (the page draws only /settings/ links).
	Link *NoticeLink `json:"link,omitempty"`
	// Links: when a notice points at several pages (Link is the first of them).
	Links []NoticeLink `json:"links,omitempty"`
	// At is the moment the text names (RFC 3339, UTC) and AtText its mark in the text (MomentMark): the page puts
	// that moment there in the Date and time style.
	At     string `json:"at,omitempty"`
	AtText string `json:"atText,omitempty"`
	// BackupAt and BackupAtText: a backup's made-at the text names as well (a restore that failed), shown as every
	// backup's time is, with its seconds (owner, 2026-12-05).
	BackupAt     string `json:"backupAt,omitempty"`
	BackupAtText string `json:"backupAtText,omitempty"`
	// Lines: the notice's list (the upgrade's, a restore's), shown behind "Show the list": each line the reader's
	// sentence alone, with no Details (owner, 2026-12-08: "lets drop the technical details - they add no value to
	// admin"); a line's technical side is in HOPS's log.
	Lines []NoticeLine `json:"lines,omitempty"`
	// Report: the notice is the one report of an upgrade or a restore (round 29): its list is shown behind "Show the
	// report", with Download (GET /api/notices/{id}/report).
	Report bool `json:"report,omitempty"`
	// ReportFile: the name of the report's file in the reports folder of HOPS's data folder, for the server alone: the
	// notice's words name it, and the Download is named by the server (review r28-29, R29-8: never a field no page reads).
	ReportFile string `json:"-"`
	// PicturesRemoved: it tells that HOPS removed pictures, listed on Settings › Database › Removed pictures (its Link):
	// signed in outside Settings, the admin is told so by a short message with a button there (Task 195).
	PicturesRemoved bool `json:"picturesRemoved,omitempty"`
}

// NoticeLink is a labelled link to a page of HOPS (drawn as text and a link, never from markup in the notice).
type NoticeLink struct {
	Href  string `json:"href"`
	Label string `json:"label"`
}

// NoticeLine is one line of a notice's list: its plain words (no technical words: those are in HOPS's log), a moment
// it names (as a notice's At and AtText: MomentMark), a backup's made-at it names (as a notice's BackupAt and
// BackupAtText: BackupMomentMark, shown with its seconds), and, in the upgrade's list, its group (Group).
type NoticeLine struct {
	Text         string `json:"text"`
	At           string `json:"at,omitempty"`
	AtText       string `json:"atText,omitempty"`
	BackupAt     string `json:"backupAt,omitempty"`
	BackupAtText string `json:"backupAtText,omitempty"`
	// Group: in the upgrade's list, LineGroupLookAt or LineGroupNothingToDo (the page puts each group under its small
	// heading; owner, 2026-12-06); "" in any other list (no headings).
	Group string `json:"group,omitempty" ts:"LineGroup"`
	// Topic: in a report, the small heading the line is under in its group ("Backups"; LineTopics), which Text then
	// doesn't say again; the lines come in the order they show, each topic's together (owner, 2026-12-23).
	Topic string `json:"topic,omitempty"`
}

// The upgrade's list's two groups (Ruling R29's two classes, Change.LookAt), each under its own small heading inside
// Show the list (owner, 2026-12-06: "You may want to look at" and "Nothing to do").
const (
	LineGroupLookAt      = "look-at"
	LineGroupNothingToDo = "nothing-to-do"
)

// LineGroups are the upgrade's list's groups, in the order the page shows them (generated to the browser).
var LineGroups = []string{LineGroupLookAt, LineGroupNothingToDo}

// LineGroupHeadings are the groups' small headings, on the page and in a report's file (generated to the browser).
var LineGroupHeadings = map[string]string{LineGroupLookAt: "You may want to look at", LineGroupNothingToDo: "Nothing to do"}

// LineGroup is the group of a line of the upgrade's list.
func LineGroup(lookAt bool) string {
	if lookAt {
		return LineGroupLookAt
	}
	return LineGroupNothingToDo
}
