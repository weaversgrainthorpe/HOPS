package discovery

import (
	"fmt"
	"slices"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// OwnNetworksScanText: the answer to Start scan when ErrOwnNetworks refused it (CheckHomeTargets).
const OwnNetworksScanText = "HOPS couldn't read the network addresses of the computer it runs on, so it can't tell whether " +
	"some of these addresses are on your home network or on the internet. The scan wasn't started, and your latest scan " +
	"or check is still there, as it was. " + plainerr.TryAgain

const (
	wontScanText       = "so HOPS won't scan it. Check it for a typing mistake. To add internet sites, use Settings › Discovery › Sites from a file."
	onInternetText     = "%s is on the internet, not your home network, " + wontScanText
	partOnInternetText = "%s includes addresses on the internet, such as %s, " + wontScanText
)

// CheckHomeTargets refuses a scan of the internet (owner, 2026-12-23). A network scan knocks on every address it is
// given, so it is only for the home network (IsHomeIP) and the networks HOPS's own computer is on, whatever their
// addresses: the file check's home zone (zoneOfIP). A mistyped number must not turn into a scan of strangers'
// computers. Internet sites are added with Sites from a file.
//
// The error's words name what was typed. ErrOwnNetworks: a public address was typed, and this computer's networks
// couldn't be read to tell whether it is on one of them.
func CheckHomeTargets(input string) error {
	hosts, err := expandTargets(input)
	if err != nil {
		return err
	}
	var fr *fileResolver // this computer's networks, read only when an address needs them
	onInternet := map[string]bool{}
	first := ""
	for _, h := range hosts {
		a, ok := netguard.ParseIP(h)
		if ok && homeAddrIP(a) {
			continue
		}
		if fr == nil {
			own, err := ownNetworks()
			if err != nil {
				return err
			}
			fr = &fileResolver{own: own}
		}
		if ok && fr.onOwnNetwork(a) {
			continue
		}
		onInternet[h] = true
		if first == "" {
			first = h
		}
	}
	if first == "" {
		return nil
	}
	for _, raw := range strings.Split(input, ",") {
		exclude, typed := stripExcludePrefix(strings.TrimSpace(raw))
		if exclude || typed == "" {
			continue
		}
		of, err := expandOneTarget(typed)
		if err != nil {
			return err
		}
		if !slices.Contains(of, first) {
			continue
		}
		if slices.ContainsFunc(of, func(h string) bool { return !onInternet[h] }) {
			return fmt.Errorf(partOnInternetText, typed, first)
		}
		return fmt.Errorf(onInternetText, typed)
	}
	return fmt.Errorf(onInternetText, first)
}

// OwnIPv4Networks is the IPv4 networks HOPS's own computer is on, as CheckHomeTargets sees them, so the New scan page
// can say a typed address is on the internet before Start scan (which checks it again).
func OwnIPv4Networks() ([]string, error) {
	own, err := ownNetworks()
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, p := range own {
		if p.Addr().Is4() {
			out = append(out, p.Masked().String())
		}
	}
	return out, nil
}
