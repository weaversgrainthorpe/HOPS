package hopstime

import "os"

// The TZ variable is read only to fill in the computer's zone while nothing is saved (owner ruling,
// Task 170): it is how Docker and systemd declare the machine's zone, deployment environment, not a
// setting, and it never overrides the saved Time zone.
func init() { lookupTZ = readTZ }

func readTZ() (string, bool) {
	return os.LookupEnv("TZ") // config-guard: allow The TZ variable is the computer's own zone (Docker, systemd), read only while no Time zone is saved, never a setting.
}
