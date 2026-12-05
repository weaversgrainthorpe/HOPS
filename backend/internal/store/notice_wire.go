package store

// The admin's notices as GET /api/config sends them (`notices`), written once here and generated to the browser
// (cmd/twinsgen, frontend/src/lib/generated/wire.ts; R28, review B13): the server words each one (store notices from
// their facts, api's worked-out ones from theirs); the browser shows them as sent.

// Notice is one notice for the signed-in admin.
type Notice struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	// Level is "warning" for a problem, "error" for a failure shown red (a damaged database); empty is information.
	Level string `json:"level,omitempty"`
	// Sticky: it can't be dismissed; it goes when its cause is fixed.
	Sticky bool `json:"sticky,omitempty"`
	// Link points at the Settings page where the notice can be acted on (the page draws only /settings/ links).
	Link *NoticeLink `json:"link,omitempty"`
	// Links: when a notice points at several pages (Link is the first of them).
	Links []NoticeLink `json:"links,omitempty"`
	// At is the moment the text names (RFC 3339, UTC) and AtText how the text says it in the HOPS time zone
	// (hopstime.Words): the page puts that moment in the Date and time style in place of AtText.
	At     string `json:"at,omitempty"`
	AtText string `json:"atText,omitempty"`
	// BackupAt and BackupAtText: a backup's made-at the text names as well (a restore that failed), shown as every
	// backup's time is, with its seconds (owner, 2026-12-05).
	BackupAt     string `json:"backupAt,omitempty"`
	BackupAtText string `json:"backupAtText,omitempty"`
	// Detail: the technical words, shown behind Details ("" for none).
	Detail string `json:"detail,omitempty"`
	// Lines: the notice's list (the upgrade's, a restore's), shown behind "Show the list", each with its own Details.
	Lines []NoticeLine `json:"lines,omitempty"`
}

// NoticeLink is a labelled link to a page of HOPS (drawn as text and a link, never from markup in the notice).
type NoticeLink struct {
	Href  string `json:"href"`
	Label string `json:"label"`
}

// NoticeLine is one line of a notice's list: its plain words, its technical words behind its own Details, and a
// moment it names (as a notice's At and AtText).
type NoticeLine struct {
	Text   string `json:"text"`
	Detail string `json:"detail,omitempty"`
	At     string `json:"at,omitempty"`
	AtText string `json:"atText,omitempty"`
}
