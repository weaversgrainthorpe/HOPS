package main

import (
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// wire writes the TypeScript types of the read side's wire (design §4.1, data rework phase 3.1) from the store's
// Go structs, so the browser's types and the server's tree can't drift (R28; design §8, risk 7). A field the Go
// struct may leave out (omitempty, omitzero, or a pointer) is optional. A list-backed field names its choice list's
// type in its `ts` struct tag (e.g. `ts:"ItemSize"`) and takes that type, imported from lists.ts.
func wire(f *file) error {
	known := map[string]bool{}
	for _, c := range choiceLists() {
		known[c.typeName] = true
	}
	used, err := listTypesOf(known, wireRoots())
	if err != nil {
		return err
	}
	if len(used) > 0 {
		f.line("")
		f.line("import type { %s } from './lists';", strings.Join(used, ", "))
	}
	f.line("")
	f.line("/** The format number GET /api/config's answer carries for this wire form (Go: store.ReadFormat). */")
	f.line("export const READ_FORMAT = %d;", store.ReadFormat)
	f.line("")
	f.line("/** The heading Settings › Backups lists old files HOPS no longer uses under, as the upgrade's lines name it (Go: store.OldFilesHeading). */")
	f.line("export const OLD_FILES_HEADING = %s;", js(store.OldFilesHeading))
	f.line("")
	f.line("/** An old file's ownCopy: HOPS has no sound copy of its picture, or couldn't read it to tell (Go: store.OwnCopyNone, OwnCopyUnread). */")
	f.line("export const OWN_COPY = { none: %s, unread: %s } as const;", js(store.OwnCopyNone), js(store.OwnCopyUnread))
	f.line("")
	f.line("/** How an old icon or background that may be the only copy is kept, by its picture kind; the report's lines say the same (Go: store.KeepOldPicture). */")
	f.line("export const KEEP_OLD_PICTURE = { icon: %s, background: %s } as const;", js(store.KeepOldPicture["icon"]), js(store.KeepOldPicture["background"]))
	f.line("")
	f.line("/** What an old icon or background's Delete question adds when HOPS doesn't know its picture's name, by its picture kind (Go: store.RenameOldPicture). */")
	f.line("export const RENAME_OLD_PICTURE = { icon: %s, background: %s } as const;", js(store.RenameOldPicture["icon"]), js(store.RenameOldPicture["background"]))
	f.line("")
	f.line("/** The Delete question's words for an old picture only an older backup used, by whether HOPS has its own copy (none) or couldn't read the file (unread); the report's lines agree (Go: store.OldBackupPictureRestore). */")
	f.line("export const OLD_BACKUP_PICTURE_RESTORE = { none: %s, unread: %s } as const;", js(store.OldBackupPictureRestore[store.OwnCopyNone]), js(store.OldBackupPictureRestore[store.OwnCopyUnread]))
	f.line("")
	f.line("/** How what to do ends when a start was refused: the start-up page and Settings › Backups say it in these words (Go: plainerr.ThenStartAgain). */")
	f.line("export const THEN_START_AGAIN = %s;", js(plainerr.ThenStartAgain))
	f.line("")
	f.line("/** The kinds of leftover file DELETE /api/backups/leftover takes (Go: store.LeftoverBackupFile, LeftoverPictureFile, LeftoverOldFile). */")
	f.line("export const LEFTOVER_KINDS = { backupFile: %s, pictureFile: %s, oldFile: %s } as const;", js(store.LeftoverBackupFile), js(store.LeftoverPictureFile), js(store.LeftoverOldFile))
	for _, r := range wireRoots() {
		if err := wireInterface(f, reflect.TypeOf(r), wireNamed()); err != nil {
			return err
		}
	}
	wireRequired(f)
	return nil
}

// wireRequired writes, for each saved struct, the fields a save must carry (Go's `wire:"required"` tags: every
// field the read always writes, controller's ruling 2026-12-01), so the browser's tests can check a fixture or the
// editor's output for a left-out one at run time, from the same source as the server's refusal (MissingField).
// The structs are every one the dashboard's tree reaches, walked from store.Dashboard as api's
// TestWireRequiredAgrees walks it, so a new nested struct can't be left out (an embedded one, Look, is its own).
func wireRequired(f *file) {
	f.line("")
	f.line("/** Each saved type's fields a save must carry (Go: the `wire:\"required\"` tags; store.MissingField refuses one left out). */")
	f.line("export const WIRE_REQUIRED = {")
	for _, t := range savedTypes() {
		var keys []string
		for i := 0; i < t.NumField(); i++ {
			if sf := t.Field(i); sf.Tag.Get("wire") == "required" {
				name, _, _ := strings.Cut(sf.Tag.Get("json"), ",")
				keys = append(keys, js(name))
			}
		}
		f.line("  %s: [%s],", t.Name(), strings.Join(keys, ", "))
	}
	f.line("} as const;")
}

// savedTypes is every struct the dashboard's tree reaches from store.Dashboard, depth first in field order.
func savedTypes() []reflect.Type {
	var out []reflect.Type
	seen := map[reflect.Type]bool{}
	var walk func(t reflect.Type)
	walk = func(t reflect.Type) {
		for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct || seen[t] {
			return
		}
		seen[t] = true
		out = append(out, t)
		for i := 0; i < t.NumField(); i++ {
			walk(t.Field(i).Type)
		}
	}
	walk(reflect.TypeOf(store.Dashboard{}))
	return out
}

// wireRoots are the structs wire.ts writes, in its order.
func wireRoots() []any {
	return []any{store.WireIndexEntry{}, store.WireDashboard{}, store.WireDisplay{}, store.IndexEntry{},
		store.Dashboard{}, store.Header{}, store.DashSettings{}, store.Look{}, store.Tab{}, store.Item{},
		store.Placement{}, store.Folder{}, store.MaxTiles{}, store.Link{}, store.CodeRange{}, store.Note{},
		store.Script{}, store.Background{}, store.PictureEntry{}, store.WireConfig{}, store.WireDashboardAnswer{},
		// Pictures on screen (phase 3.4): Settings › Icons, Settings › Backgrounds, the pickers, Manage categories.
		store.PictureList{}, store.PictureRow{}, store.ListSource{}, store.ListCategory{}, store.ListSetCategory{}, store.ListAt{},
		store.PictureUsage{}, store.EntryUses{}, store.UsePlace{}, store.EntryEdit{}, store.PictureAdded{}, store.PictureDeleted{},
		store.PictureInUse{}, store.CategoryList{}, store.CategoryChange{}, store.CategoryAddedAnswer{}, store.CategoryDeleted{}, store.PictureChanged{},
		// The Settings pages (phase 3.5): what GET /api/settings answers and what a save sends.
		store.SettingsAnswer{}, store.SettingRow{}, store.SettingListEntry{}, store.RestartRuntime{}, store.SettingsRuntime{}, store.ListenFallback{},
		store.SettingSave{}, store.SettingSaved{},
		// Settings › Backups (phase 3.6a): the list with its leftover files, and each button's answer.
		store.BackupsAnswer{}, store.BackupRow{}, store.BackupProblem{}, store.BackupRetention{}, store.BackupLeftovers{},
		store.BackupLeftover{}, store.DamagedCopy{}, store.BackupMade{}, store.BackupCount{}, store.BackupAdded{},
		store.BackupPicturesPlan{}, store.BackupDeletion{}, store.BackupCleanupPlan{}, store.BackupCleanupDone{}, store.BackupNotDeleted{}, store.BackupAlreadyHad{}, store.BackupNamed{},
		store.LeftoversDeleted{}, store.LeftoverNotDeleted{}, store.OldFile{},
		// The admin's notices (GET /api/config's `notices`, review 3.6c B13).
		store.Notice{}, store.NoticeLink{}, store.NoticeLine{},
		// Discovery's latest scan (phase 3.7b): GET /api/discovery/scan's answer, and a row's Edit… changes.
		store.ScanAnswer{}, store.FileCheckAnswer{}, store.ScanStartAnswer{}, store.ScanCancelAnswer{}, store.ScanCleared{},
		store.ResultAnswer{},
		store.ScanLive{}, store.LatestScan{}, store.ShownResult{}, store.Edits{}, store.FileFacts{}, store.ScanFile{},
		store.DomainCheck{}, store.ResultPath{}, store.LeftOut{}, store.Gateway{}, store.SlowHost{}, store.FileEntry{},
		store.Warning{},
		// Settings › Discovery › Diagnostics, from the latest scan (phase 3.7b b10).
		store.DiagnosticsAnswer{}, store.DetectorCount{}, store.SlowHostLines{},
		// Settings › Discovery › Detectors on the tables (phase 3.7b b12): the list, a save's body, each change's answer.
		store.DetectorsAnswer{}, store.ListedDetector{}, store.DetectorSave{}, store.DetectorSwitch{}, store.DetectorSaved{},
		store.DetectorChanged{}, store.DetectorDeleted{}, store.DetectorsReset{},
		// The Discovery categories on the tables (phase 3.7b b13): the list (its changes answer as the picture categories').
		store.DiscoveryCategoriesAnswer{}, store.ListedDiscoveryCategory{}, store.DiscoveryCategoryUses{}}
}

func wireNamed() map[reflect.Type]bool {
	named := map[reflect.Type]bool{}
	for _, r := range wireRoots() {
		named[reflect.TypeOf(r)] = true
	}
	return named
}

// listTypesOf is every list type a field of roots (the wire roots) names (sorted), each checked to be a choice list's type and to sit on a
// text field (or a list of texts).
func listTypesOf(known map[string]bool, roots []any) ([]string, error) {
	seen := map[string]bool{}
	for _, r := range roots {
		t := reflect.TypeOf(r)
		for i := 0; i < t.NumField(); i++ {
			sf := t.Field(i)
			name := sf.Tag.Get("ts")
			if name == "" {
				continue
			}
			if !known[name] {
				return nil, fmt.Errorf("store.%s.%s names %q, which isn't a choice list's type", t.Name(), sf.Name, name)
			}
			ft := sf.Type
			if ft.Kind() == reflect.Slice {
				ft = ft.Elem()
			}
			if ft.Kind() != reflect.String {
				return nil, fmt.Errorf("store.%s.%s names a list but isn't text", t.Name(), sf.Name)
			}
			seen[name] = true
		}
	}
	out := make([]string, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	sort.Strings(out)
	return out, nil
}

func wireInterface(f *file, t reflect.Type, named map[reflect.Type]bool) error {
	var extends []string
	var fields []string
	var own []string // the fields this struct adds to the ones it embeds
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		ft := sf.Type
		if sf.Anonymous {
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if !named[ft] {
				return fmt.Errorf("store.%s embeds %s, which isn't in the list", t.Name(), ft.Name())
			}
			extends = append(extends, ft.Name())
			continue
		}
		tag := sf.Tag.Get("json")
		name, opts, _ := strings.Cut(tag, ",")
		if name == "-" || !sf.IsExported() {
			continue
		}
		if name == "" {
			return fmt.Errorf("store.%s.%s has no JSON name", t.Name(), sf.Name)
		}
		optional := strings.Contains(opts, "omitempty") || strings.Contains(opts, "omitzero") || ft.Kind() == reflect.Pointer
		if union := sf.Tag.Get("tsunion"); union != "" {
			ts, err := unionType(t, sf, union, named)
			if err != nil {
				return err
			}
			q := ""
			if optional {
				q = "?"
			}
			fields = append(fields, fmt.Sprintf("  %s%s: %s;", name, q, ts))
			continue
		}
		ts, err := tsType(ft, named)
		if err != nil {
			return fmt.Errorf("store.%s.%s: %w", t.Name(), sf.Name, err)
		}
		if list := sf.Tag.Get("ts"); list != "" {
			ts = list
			if ft.Kind() == reflect.Slice {
				ts = list + "[]"
			}
		}
		q := ""
		if optional {
			q = "?"
		}
		fields = append(fields, fmt.Sprintf("  %s%s: %s;", name, q, ts))
		own = append(own, name)
	}
	f.line("")
	f.line("/** Go: store.%s */", t.Name())
	head := "export interface " + t.Name()
	if len(extends) > 0 {
		head += " extends " + strings.Join(extends, ", ")
	}
	f.line("%s {", head)
	for _, l := range fields {
		f.line("%s", l)
	}
	f.line("}")
	// An answer that embeds a saved struct (WireDashboard embeds Dashboard): the fields only the answer carries,
	// which a save leaves out (they are computed per read, never stored).
	if len(extends) > 0 && strings.HasPrefix(t.Name(), "Wire") {
		quoted := make([]string, len(own))
		for i, n := range own {
			quoted[i] = js(n)
		}
		f.line("")
		f.line("/** The fields only %s carries beside %s: computed per read, never saved. */", t.Name(), strings.Join(extends, ", "))
		f.line("export const %s_ANSWER_ONLY = [%s] as const;", upperSnake(t.Name()), strings.Join(quoted, ", "))
	}
	return nil
}

// upperSnake is "WireDashboard" as "WIRE_DASHBOARD".
func upperSnake(name string) string {
	var b strings.Builder
	for i, c := range name {
		if i > 0 && c >= 'A' && c <= 'Z' {
			b.WriteByte('_')
		}
		b.WriteRune(c)
	}
	return strings.ToUpper(b.String())
}

// unionType is a field that holds one of several wire structs (a list of `any`, or an `any`): its tsunion tag names
// them, each checked to be one wire.ts writes.
func unionType(t reflect.Type, sf reflect.StructField, union string, named map[reflect.Type]bool) (string, error) {
	names := map[string]bool{}
	for nt := range named {
		names[nt.Name()] = true
	}
	parts := strings.Split(union, ",")
	for _, p := range parts {
		if !names[p] {
			return "", fmt.Errorf("store.%s.%s: tsunion names %q, which wire.ts doesn't write", t.Name(), sf.Name, p)
		}
	}
	u := strings.Join(parts, " | ")
	switch {
	case sf.Type.Kind() == reflect.Slice && sf.Type.Elem().Kind() == reflect.Interface:
		return "(" + u + ")[]", nil
	case sf.Type.Kind() == reflect.Interface:
		return u, nil
	}
	return "", fmt.Errorf("store.%s.%s: tsunion is only for an `any` or a list of them", t.Name(), sf.Name)
}

func tsType(t reflect.Type, named map[reflect.Type]bool) (string, error) {
	switch t.Kind() {
	case reflect.Pointer:
		return tsType(t.Elem(), named)
	case reflect.String:
		return "string", nil
	case reflect.Bool:
		return "boolean", nil
	case reflect.Int, reflect.Int64, reflect.Float64:
		return "number", nil
	case reflect.Slice:
		el, err := tsType(t.Elem(), named)
		if err != nil {
			return "", err
		}
		return el + "[]", nil
	case reflect.Struct:
		if !named[t] {
			return "", fmt.Errorf("%s isn't in the list", t.Name())
		}
		return t.Name(), nil
	case reflect.Map:
		if t.Key().Kind() != reflect.String {
			return "", fmt.Errorf("a map keyed by %s has no TypeScript type here (only text keys)", t.Key().Kind())
		}
		el, err := tsType(t.Elem(), named)
		if err != nil {
			return "", err
		}
		return "Record<string, " + el + ">", nil
	}
	return "", fmt.Errorf("a %s has no TypeScript type here", t.Kind())
}
