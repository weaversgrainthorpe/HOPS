package api

import (
	"strings"
)

// The background categories of the old code's backgrounds.json, as its outside-pictures pass reads and writes them
// (loadBackgroundData). Settings › Backgrounds' Manage categories is answered from the tables (pictures_tables.go).

// isBuiltinBackgroundCategory: one of the categories HOPS ships (defaultCategories).
func isBuiltinBackgroundCategory(id string) bool {
	for _, c := range defaultCategories {
		if c.ID == id {
			return true
		}
	}
	return false
}

// uploadsNameTakenBy: the name of one of your own background categories that is called "Uploads"
// (any case), the built-in Uploads category's name, or "" when none is. Such a category can only be
// left from before 3.2 reserved the name (Task 48); while it is there, the built-in category keeps its
// old name "Uploaded", so no two categories share a name.
func uploadsNameTakenBy(cats []BackgroundCategory) string {
	for _, c := range cats {
		if !isBuiltinBackgroundCategory(c.ID) && strings.EqualFold(strings.TrimSpace(c.Name), UploadedBackgroundCategoryName) {
			return c.Name
		}
	}
	return ""
}

// mergeBuiltinBackgroundCategories makes the stored list hold every built-in category as HOPS ships
// it (Task 90): one missing from the file (an older or hand-restored backgrounds.json) is added, and
// a built-in one's icon is the shipped one (built-in categories can't be edited). The built-in Uploads
// category is called "Uploads", or "Uploaded" while one of your own categories has the name "Uploads"
// (uploadsNameTakenBy: never two categories with one name, and never your category renamed for you).
// It changes only what was read; the file is written with it on the next save.
func mergeBuiltinBackgroundCategories(data *BackgroundData) {
	uploadsName := UploadedBackgroundCategoryName
	if uploadsNameTakenBy(data.Categories) != "" {
		uploadsName = uploadedBackgroundCategoryOld
	}
	for _, def := range defaultCategories {
		at := backgroundCategoryIndex(data, def.ID)
		if at < 0 {
			c := def
			if c.ID == uploadedBackgroundCategoryID {
				c.Name = uploadsName
			}
			data.Categories = append(data.Categories, c)
			continue
		}
		data.Categories[at].Icon = def.Icon
		if def.ID == uploadedBackgroundCategoryID && data.Categories[at].Name == uploadedBackgroundCategoryOld {
			// The 3.2 rename, as soon as the name is free.
			data.Categories[at].Name = uploadsName
		}
	}
}

func backgroundCategoryIndex(data *BackgroundData, id string) int {
	for i, c := range data.Categories {
		if c.ID == id {
			return i
		}
	}
	return -1
}
