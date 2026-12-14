package store

import (
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// ImportChangeLines words an import's Changes (Imported.Changes) for its result, as the upgrade's list words them
// (alikeAsOne: lines that read the same become one), split by what each needs from the reader (Change.LookAt): the
// lines worth a look first, then those that need nothing. app names the app a file came from when it isn't a HOPS
// file ("Homer", "Dashy", "Heimdall"): the conversion's lines then name it where they would say "your HOPS 2" (the
// converters make such a file into HOPS 2's dashboards first); "" for a HOPS file.
func ImportChangeLines(changes []Change, app string) (lookAt, nothing []string) {
	if app != "" {
		named := make([]Change, 0, len(changes))
		for _, c := range changes {
			if c.Kind == ChangeLeftovers || c.Kind == ChangeOldName {
				// HOPS 2's own leftovers and old names: the converter's HOPS 2 form had them, the reader's file didn't
				// (R29: nothing about what the reader never had).
				continue
			}
			if c.Kind == ChangeHidden && c.Reason == reasonNoteOpensNothing {
				// A note's way of opening: the converter's HOPS 2 form gives every entry one; the other app's note
				// (Homer's message) never had it (R29, as above).
				continue
			}
			if c.Release == releaseHOPS2 || c.Release == "" {
				c.Release = releaseOtherApp + app
			}
			named = append(named, c)
		}
		changes = named
	}
	for _, it := range alikeAsOne(changes) {
		line := sentenceOf(it.Words)
		if it.LookAt {
			lookAt = append(lookAt, line)
		} else {
			nothing = append(nothing, line)
		}
	}
	return lookAt, nothing
}

// releaseOtherApp marks a Change's Release as another app's (its name follows): olderHOPS says that app's name.
const releaseOtherApp = "app:"

// otherApp is the app a Change came from, when it isn't a HOPS's ("" when it is).
func otherApp(c Change) string {
	app, _ := strings.CutPrefix(c.Release, releaseOtherApp)
	if app == c.Release {
		return ""
	}
	return app
}

// V2GlobalOf is the HOPS 2 setting a ChangeV2Setting records (the conversion's note: Field, Old, and New for the
// Default view's dashboard), for an import's own lines (V2SettingWords with V2SettingsFrom.Imported), never the
// upgrade's.
func V2GlobalOf(c Change) configdoc.V2Global {
	return configdoc.V2Global{Setting: c.Field, Value: textOf(c.Old), Dashboard: textOf(c.New)}
}

// SplitV2Settings takes HOPS 2's settings (ChangeV2Setting) out of an import's Changes, in their order: an import
// words them itself, once the admin's choices are known (V2SettingsFrom.DefaultView), under their own count.
func SplitV2Settings(changes []Change) (v2 []configdoc.V2Global, rest []Change) {
	for _, c := range changes {
		if c.Kind == ChangeV2Setting {
			v2 = append(v2, V2GlobalOf(c))
			continue
		}
		rest = append(rest, c)
	}
	return v2, rest
}
