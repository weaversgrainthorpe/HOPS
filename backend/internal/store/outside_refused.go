package store

import (
	"fmt"
	"net/url"
	"slices"

	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
)

// removalRefused: a picture at an address HOPS never connects to (netguard's one rule: link-local, where cloud
// metadata lives, cloud-metadata addresses, multicast, unspecified, reserved), in any spelling. It is refused
// before anything is handed to the fetch, at an upgrade, a restore, an import and its preview alike, and listed
// with the old import's words (removalWhyOf).
const removalRefused = "refused"

// removalRefusedRedirect: a picture whose website answered with a redirect to an address HOPS never connects to,
// refused at that hop by the fetch (Task 5.A4c). The picture's own address was fine, so it is said as the website
// having sent HOPS on (removalWhyOf), never as refusedWords.
const removalRefusedRedirect = "refused-redirect"

// refusedWords: why such a picture was removed, as the old import said it.
const refusedWords = "HOPS does not connect to that kind of address"

// outsideRefused reports whether the outside picture at address is on a host HOPS never connects to, read as the
// fetch reads it (a //host address as https). A host name is judged by its addresses when the fetch dials it
// (netguard.Dialer); only an address written as an IP literal is known here.
func outsideRefused(address string) bool {
	a, ok := FetchableAddr(address)
	if !ok {
		return false
	}
	u, err := url.Parse(a)
	if err != nil || u.Hostname() == "" {
		return false
	}
	return netguard.CheckHost(u.Hostname()) != nil
}

// refusedFail is the outcome of a picture at an address HOPS never connects to.
var refusedFail = outsideFail{Reason: removalRefused, Detail: "an address HOPS never connects to (netguard)"}

// RefusedAddressLines names the pictures at addresses HOPS never connects to (each once, as shown: no password or
// key), for an import's result, or for its preview (before true): what HOPS did with them, and that the import's
// other lines say where each was used. None when there are none.
func RefusedAddressLines(addrs []string, before bool) []string {
	if len(addrs) == 0 {
		return nil
	}
	const most = 5
	var names []string
	for i, a := range addrs {
		if i == most {
			names = append(names, fmt.Sprintf("%d more", len(addrs)-most))
			break
		}
		names = append(names, quotedText(shown(a)))
	}
	pics := "the picture at "
	if len(addrs) > 1 {
		pics = "the pictures at "
	}
	if before {
		return []string{refusedWords + ", so it won't try to copy " + pics + andList(names) +
			": the import removes " + map[bool]string{true: "it", false: "them"}[len(addrs) == 1] + " and lists where " +
			map[bool]string{true: "it was", false: "each was"}[len(addrs) == 1] + " used."}
	}
	return []string{refusedWords + ", so it didn't try to copy " + pics + andList(names) + "."}
}

// RefusedAddressesOf is the addresses, each once in the order first met, of the removed pictures HOPS never connects to.
func RefusedAddressesOf(rm *Removal) []string {
	if rm == nil {
		return nil
	}
	var out []string
	for _, p := range rm.Pictures {
		if p.Reason == removalRefused && !slices.Contains(out, p.Address) {
			out = append(out, p.Address)
		}
	}
	return out
}
