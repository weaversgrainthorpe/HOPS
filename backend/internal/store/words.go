package store

// The one set of words for the columns and table rules of the tables a save writes (R4): the model's
// refusals (check.go) and the database's own refusals put into words (save.go) both use them, so a
// column is never named by its database name in front of the admin. A test checks every column with
// a rule, and every table rule, of those tables has words here.

// columnWords names a column as the screen would: "<table>.<column>" first, then the column alone.
var columnWords = map[string]string{
	"id":                          "inner reference",
	"name":                        "name",
	"path":                        "address",
	"position":                    "place in its list",
	"revision":                    "save count",
	"admin_only":                  `"Admin only" switch`,
	"new_item_size":               "size for new tiles",
	"header_left":                 "header's left side choice",
	"header_left_text":            "header's own left text",
	"header_title":                "header's title choice",
	"header_title_text":           "header's own title text",
	"status_checks_enabled":       "status checks setting",
	"status_interval_minutes":     `"Check every"`,
	"status_timeout_seconds":      `"Wait for an answer for"`,
	"edit_idle_minutes":           `"Leave edit mode after"`,
	"animated_folder_backgrounds": `"Moving folder backgrounds"`,
	"dashboard_id":                "dashboard",
	"tab_id":                      "tab",
	"folder_id":                   "folder",
	"parent_folder_id":            "folder",
	"icon_choice":                 "chosen icon",
	"icon_id":                     "icon",
	"icon_backing":                "icon's backing colour",
	"colour":                      "colour",
	"opacity":                     "opacity",
	"text_opacity":                "text opacity",
	"icon_opacity":                "icon opacity",
	"text_colour":                 "text colour",
	"stops_status_checks":         "status checks switch",
	"kind":                        "kind",
	"x":                           "place across the tab",
	"y":                           "place down the tab",
	"size":                        "size",
	"description":                 "description",
	"open":                        "open or closed setting",
	"open_w":                      "open width",
	"open_h":                      "open height",
	"content_size":                "contents size",
	"item_sizing":                 `"When open, its tiles are" choice`,
	"max_cols":                    "most tiles across a page",
	"max_rows":                    "most tiles down a page",
	"shape":                       "shape",
	"tab_position":                "tab position",
	"minimised_icon":              "closed look",
	"show_title":                  `"Show title" switch`,
	"url":                         "address",
	"away_url":                    "away address",
	"open_mode":                   "way of opening",
	"status_check":                "status check switch",
	"check_timeout_seconds":       "check's wait",
	"check_must_contain":          `"must contain" text`,
	"item_id":                     "tile",
	"from_code":                   "status codes",
	"to_code":                     "status codes",
	"pin":                         "pin",
	"pin_colour":                  "pin's colour",
	"pin_metal":                   "pin's metal",
	"pin_place":                   "pin's place",
	"droops":                      "droop",
	"tape":                        "tape",
	"tail":                        "tail",
	"fold":                        "fold",
	"wide_w":                      "width",
	"wide_h":                      "height",
	"helper_id":                   "computer",
	"script_name":                 "script's name",
	"show_output":                 `"Show the output" switch`,
	"when_clicked":                "click choice",
	"stop_after_minutes":          "stop-after time",
	"signed_in_only":              `"Signed-in only" switch`,
	"builtin_key":                 "built-in picture",
	"picture_sha256":              "picture",
	"category_id":                 "category",
	"added_at":                    "date added",
	"added_by":                    "how it came in",
	"fit":                         "fit",
	"overlay_opacity":             "overlay's opacity",
	"overlay_blur":                "overlay's blur",
	"slide_seconds":               "time per background",
	"transition":                  "transition",
	"transition_seconds":          "transition time",
	"choice_id":                   "background",
	"picture_id":                  "picture",
	"checked_at":                  "check time",
	"response_ms":                 "answer time",
	"outcome":                     "check result",
	"http_code":                   "status code",
	"failing_since_at":            "failing time",
	"sent_to":                     "address a site sends visitors to",
	// A column whose words differ by table.
}

// colWords is the words for table.column, and whether there are any.
func colWords(table, column string) (string, bool) {
	if w, ok := columnWords[table+"."+column]; ok {
		return w, true
	}
	w, ok := columnWords[column]
	return w, ok
}

// ruleWords puts a table rule whose name uses column names into plain words; a rule not here is plain
// already (its name is what the admin reads).
var ruleWords = map[string]string{
	"header_left_text set exactly when header_left is own":              "the header's own left text goes with an own left side, and only with it",
	"header_title_text set exactly when header_title is own":            "the header's own title text goes with an own title, and only with it",
	"icon_id set exactly when icon_choice is icon":                      "a chosen icon needs its picture, and only a chosen icon has one",
	"x and y set exactly for an item on a tab":                          "only a tile, note or folder on a tab has a place on it, and it always has one",
	"open_w and open_h set together":                                    "its open width and height go together",
	"max_cols and max_rows set together":                                "its most tiles across and down a page go together",
	"from_code no more than to_code":                                    "a range of status codes runs from low to high",
	"wide_w and wide_h set together":                                    "a wide note's width and height go together",
	"picture_id set exactly for a picture background":                   "an image background needs a background chosen, and only it has one",
	"failing_since_at only while the check fails":                       "a failing time only while the check fails",
	"sent_to only on a connection that failed where a redirect sent it": "the address a site sends visitors to is kept only when that address didn't answer",
}
