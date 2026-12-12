package settings

import "testing"

// R3.7c c9: Longest scan says it limits a check of a file too (R25: the setting explains itself), and Largest import
// file names Sites from a file's place in Discovery's one form ("on Settings › …"); word for word.
func TestDiscoverySettingsSayWhatTheyLimit(t *testing.T) {
	for _, c := range []struct{ key, want string }{
		{KeyDiscoveryMaxScanMinutes, "A network scan, or a check of the sites in a file (Sites from a file), that runs " +
			"this long stops, keeps what it found, and is marked as stopped early. A typical home network (up to 254 " +
			"devices) takes well under a minute; a much larger range, or a file with many sites, can take far longer."},
		{KeyUploadMaxBytesImport, "Files bigger than this are refused when you import dashboards (Settings › Dashboards " +
			"› Import) or check a file on Settings › Discovery › Sites from a file. HOPS reads the whole file into " +
			"memory, so keep it modest on a small machine. To move a whole HOPS, use a backup instead."},
	} {
		d, ok := Lookup(c.key)
		if !ok || d.Description != c.want {
			t.Errorf("%s:\ngot  %s\nwant %s", c.key, d.Description, c.want)
		}
	}
}
