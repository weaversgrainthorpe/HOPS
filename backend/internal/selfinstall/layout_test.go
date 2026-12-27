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
			{"LogFile", l.LogFile(), "/var/log/hops-install.log"},
			{"FailedLog", l.FailedLog(), "/opt/hops/failed-start.log"},
			{"KeptSetAside", l.KeptSetAside("2026-12-27_14-05-00Z"), "/opt/hops/set-aside-2026-12-27_14-05-00Z"},
			{"Incoming", Incoming(l.Kept()), "/opt/hops/previous.incoming"},
			{"SetAside", SetAside(l.Data(), "2026-12-27_14-05-00Z"), "/var/lib/hops.set-aside-2026-12-27_14-05-00Z"},
			{"Previous", Previous(l.Data()), "/var/lib/hops.previous"},
		} {
			if want := root + filepath.FromSlash(c.want); c.got != want {
				t.Errorf("Root %q: %s = %q, want %q", root, c.what, c.got, want)
			}
		}
	}
}
