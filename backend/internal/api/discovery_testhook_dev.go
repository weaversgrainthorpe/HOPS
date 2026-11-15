//go:build dev

package api

// Test seams for Discovery's race tests (discovery_race_dev_test.go). This
// file exists only in `-tags dev` builds; a release binary has the no-op
// versions (discovery_testhook_release.go).

// promoteLoadedHook runs after an Add has read its rows and before it writes;
// patchLoadedHook after a row edit has read its row and before it writes.
// A test sets them to make a scan's replacement land in between.
var promoteLoadedHook, patchLoadedHook func()

func runPromoteLoadedHook() {
	if promoteLoadedHook != nil {
		promoteLoadedHook()
	}
}

func runPatchLoadedHook() {
	if patchLoadedHook != nil {
		patchLoadedHook()
	}
}
