package store

// The answers of Settings › Icons', Settings › Backgrounds' and the pickers' routes (api/pictures_tables.go). Their
// browser types are generated (cmd/twinsgen), so the page reads them as they are sent.

// PictureAdded is an upload's, a found icon's or From address's answer: the entry, as a dashboard's draft carries
// it (the picker adds it to the draft's icons or backgrounds list as it is), and whether HOPS used one already there.
type PictureAdded struct {
	Entry PictureEntry `json:"entry"`
	// Reused: the same picture was already one of yours, so HOPS used it and added nothing; Notice names it.
	Reused bool   `json:"reused"`
	Notice string `json:"notice,omitempty"`
	// SameName: another of yours already had this name, and how to replace that one's picture instead (Task 5.A8b).
	SameName string `json:"sameName,omitempty"`
	// Warning: what the admin must also be told (that the backup HOPS takes before each change couldn't be made: tenet
	// 9, said on every write as dashboards' writes say it).
	Warning string `json:"warning,omitempty"`
}

// Entry is a, as the draft carries it.
func (a *Added) Entry() PictureEntry {
	return PictureEntry{Ref: a.Ref, Name: a.Name, Address: a.Address}
}

// PictureDeleted is a delete's answer: what it did, in words, and how many places it changed (Delete anyway).
type PictureDeleted struct {
	Message string `json:"message"`
	Changed int    `json:"changed"`
	// FileKept: the entry went, but its picture file couldn't be removed or tidied away (Message says so): shown as
	// a warning, not a plain success (R3.4 review S2).
	FileKept bool `json:"fileKept,omitempty"`
	// Warning: what the admin must also be told (that the backup HOPS takes before each change couldn't be made: tenet
	// 9, said on every write as dashboards' writes say it).
	Warning string `json:"warning,omitempty"`
}

// PictureInUse is a delete refused because the entry is used: the question's words and every place.
type PictureInUse struct {
	Error  string     `json:"error"`
	Places []UsePlace `json:"places"`
}

// CategoryList is GET /api/icon-categories' and GET /api/backgrounds/categories' answer: HOPS's built-in
// categories, then yours, each with its icon and how many it holds; Max is how many of yours a list keeps.
type CategoryList struct {
	Categories []ListCategory `json:"categories"`
	Max        int            `json:"max"`
}

// CategoryChange is a category's Add or Edit…: a name, an icon ("" nothing chosen, "none" No icon, a built-in
// icon's key or "yours:<id>"), or both (a nil part is left as it is).
type CategoryChange struct {
	Name *string `json:"name,omitempty"`
	Icon *string `json:"icon,omitempty"`
}

// CategoryAddedAnswer is Add category's answer: the new category's ref.
type CategoryAddedAnswer struct {
	Ref string `json:"ref"`
	// Warning: what the admin must also be told (that the backup HOPS takes before each change couldn't be made: tenet
	// 9, said on every write as dashboards' writes say it).
	Warning string `json:"warning,omitempty"`
}

// CategoryDeleted is a category's delete's answer: how many moved to the category chosen.
type CategoryDeleted struct {
	Moved int `json:"moved"`
	// Warning: what the admin must also be told (that the backup HOPS takes before each change couldn't be made: tenet
	// 9, said on every write as dashboards' writes say it).
	Warning string `json:"warning,omitempty"`
}

// CategoryNotEmpty is a category's delete refused (409) because things are in it and no category to move them to was
// given: why, in words, and how many, so the page asks where they go. The icon, background and Discovery categories'.
type CategoryNotEmpty struct {
	Error      string `json:"error"`
	InCategory int    `json:"inCategory"`
}

// PictureChanged is Edit…'s answer, and a category's: done, and what the admin must also be told.
type PictureChanged struct {
	OK bool `json:"ok"`
	// Warning: what the admin must also be told (that the backup HOPS takes before each change couldn't be made: tenet
	// 9, said on every write as dashboards' writes say it).
	Warning string `json:"warning,omitempty"`
}

// PictureReplaced is Replace picture's answer (PUT /api/icons/replace-picture/{ref}, and a background's): the entry's
// name after the change and where HOPS serves its new picture.
type PictureReplaced struct {
	OK      bool   `json:"ok"`
	Name    string `json:"name"`
	Address string `json:"address"`
	// Warning: as PictureChanged's.
	Warning string `json:"warning,omitempty"`
}
