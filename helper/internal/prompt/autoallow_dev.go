//go:build dev

package prompt

// AutoAllow is the dev-only Asker behind --test-auto-allow: it allows every
// HOPS address without asking, "chooses" Folder, and opens nothing. It is
// built only with the dev tag, so release helpers can't contain it.
type AutoAllow struct {
	Folder string
}

// AskAllow allows at once.
func (AutoAllow) AskAllow(origin string) (bool, error) { return true, nil }

// ChooseFolder returns the --folder given, or cancels if there is none.
func (a AutoAllow) ChooseFolder(start string) (string, error) {
	if a.Folder == "" {
		return "", ErrCancelled
	}
	return a.Folder, nil
}

// OpenFolder only checks the folder exists, so the API's errors still show.
func (AutoAllow) OpenFolder(path string) error {
	return checkFolder(path)
}
