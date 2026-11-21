//go:build !linux && !darwin && !windows

package discovery

// systemGateway: HOPS has no gateway lookup on this platform; Diagnostics
// says so.
func systemGateway() (string, error) { return "", errGatewayUnsupported }
