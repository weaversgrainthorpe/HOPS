//go:build windows

package hopstime

import "golang.org/x/sys/windows/registry"

// On Windows the zone is read from the registry, by its Windows name; ComputerZone maps it to the
// zone HOPS uses (windowsZones). Reading it changes nothing.
func init() { windowsZone = readWindowsZone }

func readWindowsZone() (string, error) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\TimeZoneInformation`, registry.QUERY_VALUE)
	if err != nil {
		return "", err
	}
	defer k.Close()
	name, _, err := k.GetStringValue("TimeZoneKeyName")
	return name, err
}
