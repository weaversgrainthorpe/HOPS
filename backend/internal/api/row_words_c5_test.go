package api

import "testing"

// R3.7c c5 (wording round, owner rule 2026-12-11): the database check's steps name the button as the screen shows it
// and say "on its row" (HOPS's one pattern for a button on a list's row), never "beside it"; the Dashboards list's
// pencil is "the pencil (Edit dashboard)", as the notice about a dashboard's settings names it. Word for word.
func TestTheDatabaseChecksStepsSayOnItsRow(t *testing.T) {
	for _, f := range []struct{ got, want string }{
		{howToChange("tile"), "click Edit… on its row below"},
		{howToChange("dashboard"), "in Settings › Dashboards, click the pencil (Edit dashboard) on its row"},
		{howToChange("folder"), "click Locate on its row below, then click the pencil in the top bar and the folder's own pencil"},
		{dashboardSettingsUnreadableText, "Its settings can't be read, so HOPS uses the global settings for it. To save new " +
			"ones: in Settings › Dashboards, click the pencil (Edit dashboard) on its row, open its Settings tab and save new values."},
		{dashboardSettingNotAllowedWords("Check every", "0 minutes", "5 minutes"), `Its "Check every" setting (0 minutes) ` +
			"isn't allowed any more, so HOPS uses the global value (5 minutes). To save a new one: in Settings › Dashboards, " +
			"click the pencil (Edit dashboard) on its row, open its Settings tab and save a new value."},
		{dashboardSameAddressWords("/home", `the dashboard "Home"`), `It has the same address (/home) as the dashboard ` +
			`"Home", so only one of them can be opened. To change one's address: in Settings › Dashboards, click the pencil ` +
			"(Edit dashboard) on that dashboard's row."},
	} {
		if f.got != f.want {
			t.Errorf("got\n%s\nwant\n%s", f.got, f.want)
		}
	}
}
