package api

import "testing"

// R3.7c c9: a busy refusal says where to cancel the running scan or check (its button, on Settings › Discovery) and
// how to start yours after it (the button you just clicked), word for word; Discovery names a place "on Settings ›".
func TestDiscoveryBusyWordsSayWhereAndHow(t *testing.T) {
	for _, c := range []struct{ name, got, want string }{
		{"scan while a scan runs", scanBusyScan, "A scan is already running. Wait for it to finish, or click Cancel " +
			"scan on Settings › Discovery, then start yours."},
		{"scan while a check runs", scanBusyFileCheck, "HOPS is checking the addresses in a file. Wait for that check " +
			"to finish, or click Cancel check on Settings › Discovery, then start your scan."},
		{"file while a check runs", fileSitesBusyFileCheck, "HOPS is still checking another file. Wait for that check " +
			"to finish, or click Cancel check on Settings › Discovery, then click Check file again."},
		{"file while a scan runs", fileSitesBusyScan, "A network scan is running. Wait for it to finish, or click " +
			"Cancel scan on Settings › Discovery, then click Check file again."},
		{"file while something runs", fileSitesBusyUnknown, "Another scan or check is running. Wait for it to " +
			"finish, then click Check file again."},
		{"file while Discovery is busy", discoveryBusyFileText, "HOPS is busy with Discovery for a moment. Click " +
			"Check file again."},
		{"a check nothing worked on", cancelStoppedWords(jobCheck), "HOPS had already stopped working on this check, " +
			"so it is marked as failed. Give HOPS the file again on Settings › Discovery › Sites from a file if you " +
			"need it checked."},
		{"file too big", uploadFileSites.next, "Choose a smaller file, paste only the part with the addresses, or " +
			"raise Largest import file on Settings › Global settings › Uploads."},
	} {
		if c.got != c.want {
			t.Errorf("%s:\ngot  %s\nwant %s", c.name, c.got, c.want)
		}
	}
}
