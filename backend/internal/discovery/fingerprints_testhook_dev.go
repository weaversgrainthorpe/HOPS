//go:build dev

package discovery

// SetBuiltinFingerprintsForTest replaces the built-in fingerprint source and
// returns a restore func. Dev builds only: the shipped table is empty, so API
// tests inject entries here.
func SetBuiltinFingerprintsForTest(m map[int32]FaviconMatch) (restore func()) {
	old := builtinFingerprints
	builtinFingerprints = func() map[int32]FaviconMatch { return m }
	return func() { builtinFingerprints = old }
}
