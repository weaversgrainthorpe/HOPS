//go:build !dev

package api

// The release versions of the Discovery race-test seams: nothing
// (discovery_testhook_dev.go has the dev ones).

func runPromoteLoadedHook() {}

func runPatchLoadedHook() {}
