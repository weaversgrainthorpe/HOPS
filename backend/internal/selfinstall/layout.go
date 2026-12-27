// Package selfinstall is HOPS installing itself: where its program, data and service go on this computer, and the
// steps that put them there without ever risking the data of the HOPS that is already here.
package selfinstall

import "path/filepath"

// Layout is where everything goes. Root is "" on a real computer, and a temporary folder in tests.
type Layout struct{ Root string }

func (l Layout) at(path string) string { return filepath.Join(l.Root, path) }

// ProgramDir is the folder of the program, which only an administrator can change.
func (l Layout) ProgramDir() string { return l.at("/opt/hops") }

// Program is the HOPS program itself.
func (l Layout) Program() string { return filepath.Join(l.ProgramDir(), "hops") }

// Data is HOPS's data folder.
func (l Layout) Data() string { return l.at("/var/lib/hops") }

// Unit is the file of the service hops.
func (l Layout) Unit() string { return l.at("/etc/systemd/system/hops.service") }

// UnitDropIns is the folder of the changes made to that service with "systemctl edit".
func (l Layout) UnitDropIns() string { return l.Unit() + ".d" }

// Kept is where the program, the service file and the record of the HOPS that was here before are kept, for going back.
func (l Layout) Kept() string { return filepath.Join(l.ProgramDir(), "previous") }

// RecordFile is the record of an install under way: what it found and how far it got. It isn't in Kept, whose own record
// is what going back needs, until the new HOPS has been checked.
func (l Layout) RecordFile() string { return filepath.Join(l.ProgramDir(), "install-record.json") }

// KeptRecordFile is the record of the HOPS that is kept for going back.
func (l Layout) KeptRecordFile() string { return filepath.Join(l.Kept(), "record.json") }

// LogFile is what an install writes as it works, and the terminal shows. It isn't in the program folder, which may belong to a
// person until the install has closed it.
func (l Layout) LogFile() string { return l.at("/var/log/hops-install.log") }

// Temporary is where a copy of somebody's settings is made to read them, whatever TMPDIR says: a later run looks there too.
func (l Layout) Temporary() string { return l.at("/tmp") }

// FailedLog is what a new HOPS wrote that didn't work, and so was taken out again.
func (l Layout) FailedLog() string { return filepath.Join(l.ProgramDir(), "failed-start.log") }

// KeptSetAside is where what was in Kept goes when nothing that was shown to the admin says that it is deleted.
func (l Layout) KeptSetAside(stamp string) string {
	return filepath.Join(l.ProgramDir(), "set-aside-"+stamp)
}

// Incoming is the name of a folder on its way to path: whole, but the new HOPS hasn't been checked.
func Incoming(path string) string { return path + ".incoming" }

// SetAside is a new name for a folder that makes way and isn't deleted. stamp is a hopstime.FileStamp.
func SetAside(path, stamp string) string { return path + ".set-aside-" + stamp }

// Previous is where the kept copy of the data folder data is: beside it.
func Previous(data string) string { return data + ".previous" }
