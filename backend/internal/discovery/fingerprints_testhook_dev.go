//go:build dev

package discovery

// SetBuiltinFingerprintsForTest replaces the built-in fingerprint source and
// returns a restore func. Dev builds only: API tests inject a known entry here
// so they never depend on the shipped table.
func SetBuiltinFingerprintsForTest(m map[int32]FaviconMatch) (restore func()) {
	old := builtinFingerprints
	builtinFingerprints = func() map[int32]FaviconMatch { return m }
	return func() { builtinFingerprints = old }
}
