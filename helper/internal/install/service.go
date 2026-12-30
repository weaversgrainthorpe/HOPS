package install

import "errors"

// The helper's service: the systemd unit hops-helper.service on Linux, the
// scheduled task "HOPS helper" on Windows, the LaunchDaemon lan.hops.helper
// on macOS.
const (
	unitName     = "hops-helper.service"
	taskName     = "HOPS helper"
	launchdLabel = "lan.hops.helper"
)

// ServiceSpec is what the start-at-boot service runs: Binary with
// "run --settings SettingsPath --state StatePath", as Account (on Linux
// also in the supplementary Group, which may read the settings; on macOS
// with Group as its group).
type ServiceSpec struct {
	Binary       string
	Account      string
	SettingsPath string
	StatePath    string
	StderrPath   string // macOS: launchd's StandardErrorPath ("" none)
	Group        string
	// StageDir (Windows) is a folder on this disk that only administrators
	// may change, for files the service manager reads while the service is
	// set up (the task XML): the settings folder, secured before.
	StageDir string
}

// Service is this computer's service manager, for the helper's one service.
// Every method treats a service that isn't there as already done (Stop,
// Remove) or not running (Running).
type Service interface {
	// Install sets the service up to start at boot as spec.Account and
	// (re)starts it now, so an update runs the new program at once.
	Install(spec ServiceSpec) error
	// Stop stops it now (it still starts at the next boot).
	Stop() error
	// Start starts the one already set up, if it isn't running.
	Start() error
	// Remove stops it and removes it.
	Remove() error
	// Running reports whether it is running now.
	Running() (bool, error)
}

// ErrNoSystemd: Linux without systemd running.
var ErrNoSystemd = errors.New("This computer has no systemd, which the HOPS helper needs to start at boot. Nothing was installed.")
