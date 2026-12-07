package configdoc

import "strings"

// Untitled is name as a reader sees it: the name, or "Untitled" when it is missing or blank (only spaces). The one
// word for a thing with no name in everything HOPS says, decided here alone (review 3.6c list r14, R14-6; tenet 12):
// the api's, the store's, the converters' and configdoc's own messages all call it, as the browser calls named()
// (frontend/src/lib/utils/untitled.ts). Never an inner id or "(no name)".
func Untitled(name string) string {
	if strings.TrimSpace(name) == "" {
		return "Untitled"
	}
	return name
}
