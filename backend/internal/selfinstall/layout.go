// Package selfinstall is HOPS installing itself: where its program, data and service go on this computer, and the
// steps that put them there without ever risking the data of the HOPS that is already here.
package selfinstall

import (
	"path/filepath"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// Layout is where everything goes, and what it is called. Root is "" on a real computer, and a temporary folder in tests.
type Layout struct {
	Root string
	On   System
}

// asWindowsWrites: the places are the real ones of a Windows computer. They are put together by hand, as filepath writes them
// for the system that this program runs on. Under a Root they are real folders of that system.
func (l Layout) asWindowsWrites() bool { return l.On == Windows && l.Root == "" }

// at is a place on the computer, from its top: on Windows, from C:.
func (l Layout) at(path string) string {
	if l.asWindowsWrites() {
		return "C:" + strings.ReplaceAll(path, "/", `\`)
	}
	return filepath.Join(l.Root, path)
}

// in is something in the program folder.
func (l Layout) in(name string) string {
	if l.asWindowsWrites() {
		return l.ProgramDir() + `\` + name
	}
	return filepath.Join(l.ProgramDir(), name)
}

// each is what is Linux's, a Mac's or Windows's of something.
func (l Layout) each(linux, mac, windows string) string {
	switch l.On {
	case Mac:
		return mac
	case Windows:
		return windows
	}
	return linux
}

// Service is the name of HOPS's service, as the system has it.
func (l Layout) Service() string { return l.each(ourService, "lan.hops.server", "HOPSServer") }

// ServiceShown is the name of HOPS's service, as a person reads it.
func (l Layout) ServiceShown() string { return l.each(serviceName, "lan.hops.server", "HOPS server") }

// Account is the account that HOPS runs as.
func (l Layout) Account() string { return l.each(ourAccount, "_hops", `NT SERVICE\HOPSServer`) }

// ProgramDir is the folder of the program, which only an administrator can change. On a Mac the data folder is in it.
func (l Layout) ProgramDir() string {
	return l.at(l.each("/opt/hops", "/Library/Application Support/HOPS", "/Program Files/HOPS"))
}

// Program is the HOPS program itself.
func (l Layout) Program() string { return l.in(l.each("hops", "hops", "hops.exe")) }

// Data is HOPS's data folder.
func (l Layout) Data() string {
	return l.at(l.each("/var/lib/hops", "/Library/Application Support/HOPS/data", "/ProgramData/HOPS"))
}

// OldData is where the screens have the admin put data that has to be somewhere else first. On a Mac it isn't beside Data(), as the
// program folder that this is in is only made by the install.
func (l Layout) OldData() string {
	if l.On == Mac {
		return l.ProgramDir() + "-old-data"
	}
	return l.Data() + "-old-data"
}

// Unit is the file of HOPS's service. Windows keeps none for a service, so there it is HOPS's own, in step with the service.
func (l Layout) Unit() string {
	if l.On == Windows {
		return l.in(l.unitName())
	}
	return l.at(l.each("/etc/systemd/system/", "/Library/LaunchDaemons/", "") + l.unitName())
}

// unitName is what that file is called.
func (l Layout) unitName() string { return l.each(ourService, "lan.hops.server.plist", "service.txt") }

// UnitDropIns is the folder of the changes made to that service with "systemctl edit". "" is a system that has no such thing.
func (l Layout) UnitDropIns() string {
	if l.On != Linux {
		return ""
	}
	return l.Unit() + ".d"
}

// Kept is where the program, and the service file of the HOPS that was here before are kept, for going back.
func (l Layout) Kept() string { return l.in("previous") }

// LogFile is what an install writes as it works, and the terminal shows. It isn't in the program folder, which may belong to a
// person until the install has closed it.
func (l Layout) LogFile() string {
	return l.at(l.each("/var/log/hops-install.log", "/Library/Logs/HOPS/install.log", "/ProgramData/HOPS logs/install.log"))
}

// ServiceLog is the file that the installed HOPS writes its log in. "" is Linux, where systemd has it.
func (l Layout) ServiceLog() string {
	if l.On == Linux {
		return ""
	}
	return l.at(l.each("", "/Library/Logs/HOPS/hops.log", "/ProgramData/HOPS logs/hops.log"))
}

// FailedLog is what a new HOPS wrote that didn't work, and so was taken out again. On Windows every account can read what is in the program
// folder, so there it is with the other logs.
func (l Layout) FailedLog() string {
	if l.On == Windows {
		return l.at("/ProgramData/HOPS logs/failed-start.log")
	}
	return l.in("failed-start.log")
}

// KeptSetAside is where what was in Kept goes when nothing that was shown to the admin says that it is deleted.
func (l Layout) KeptSetAside(stamp string) string { return l.in("set-aside-" + stamp) }

// isService reports whether a HOPS that was found is started by the service with the name of the installed one.
func (l Layout) isService(in *hopsfind.Install) bool {
	return in.Kind == hopsfind.SystemService && in.Service == l.Service()
}

// Incoming is the name of a folder on its way to path: whole, but the new HOPS hasn't been checked.
func Incoming(path string) string { return path + ".incoming" }

// SetAside is a new name for a folder that makes way and isn't deleted. stamp is a hopstime.FileStamp.
func SetAside(path, stamp string) string { return path + ".set-aside-" + stamp }

// Previous is where the kept copy of the data folder data is: beside it.
func Previous(data string) string { return data + ".previous" }
