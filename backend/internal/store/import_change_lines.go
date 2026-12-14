package store

import "strings"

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
