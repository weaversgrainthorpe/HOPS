package selfinstall

import (
	"path/filepath"
	"testing"
)

func TestLayout(t *testing.T) {
	for _, root := range []string{"", t.TempDir()} {
		l := Layout{Root: root}
		for _, c := range []struct{ what, got, want string }{
			{"Program", l.Program(), "/opt/hops/hops"},
			{"ProgramDir", l.ProgramDir(), "/opt/hops"},
			{"Data", l.Data(), "/var/lib/hops"},
			{"Unit", l.Unit(), "/etc/systemd/system/hops.service"},
			{"UnitDropIns", l.UnitDropIns(), "/etc/systemd/system/hops.service.d"},
			{"Kept", l.Kept(), "/opt/hops/previous"},
			{"RecordFile", l.RecordFile(), "/opt/hops/install-record.json"},
			{"KeptRecordFile", l.KeptRecordFile(), "/opt/hops/previous/record.json"},
			{"LogFile", l.LogFile(), "/opt/hops/install.log"},
			{"Previous", Previous(l.Data()), "/var/lib/hops.previous"},
		} {
			if want := root + filepath.FromSlash(c.want); c.got != want {
				t.Errorf("Root %q: %s = %q, want %q", root, c.what, c.got, want)
			}
		}
	}
}
