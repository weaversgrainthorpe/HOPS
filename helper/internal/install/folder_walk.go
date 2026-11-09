package install

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// walkOps are the steps walkCreate takes on this disk's paths.
type walkOps struct {
	// isDir looks at p without following a link or junction: whether it
	// exists; something there that isn't a real folder is an error.
	isDir func(p string) (bool, error)
	// make makes p (final: the folder itself, else a missing parent) with
	// its security in the same step; it fails if anything is there.
	make func(p string, final bool) error
}

// errChanged: a folder on the way changed while the install made it.
var errChanged = errors.New("it changed while the install was making it")

// walkCreate makes dir and its missing parents one by one, from the
// deepest folder that exists: that one is checked (a real folder, not a
// link), then each missing folder is made with its security and checked
// again before the next is made inside it. Nothing is made by a path that
// was not just checked, so a folder swapped for a link part way is found.
func walkCreate(dir string, ops walkOps) error {
	var missing []string
	for p := dir; ; {
		ok, err := ops.isDir(p)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		if ok {
			break
		}
		missing = append([]string{p}, missing...)
		parent := filepath.Dir(p)
		if parent == p {
			return fmt.Errorf("%s: the drive isn't there", p)
		}
		p = parent
	}
	for i, p := range missing {
		if err := ops.make(p, i == len(missing)-1); err != nil {
			return fmt.Errorf("making %s: %w", p, err)
		}
		if ok, err := ops.isDir(p); err != nil || !ok {
			return fmt.Errorf("%s: %w", p, errChanged)
		}
	}
	return nil
}

// ace is one entry of a Windows ACL, as looseWhy needs it.
type ace struct {
	SID         string
	Allow       bool
	InheritOnly bool // applies only to what is inside, not to the folder
	Mask        uint32
}

// looseNames are well-known groups of other accounts, named for the warning.
var looseNames = map[string]string{
	"S-1-1-0":      "Everyone",
	"S-1-5-11":     "Authenticated Users",
	"S-1-5-32-545": "Users",
	"S-1-5-4":      "INTERACTIVE",
	"S-1-5-32-546": "Guests",
}

// trustedSIDs may change any folder without it being "loose": SYSTEM,
// Administrators, TrustedInstaller, and CREATOR OWNER (it only ever means
// whoever made something inside). The account itself is added per call.
var trustedSIDs = map[string]bool{
	"S-1-5-18":     true,
	"S-1-5-32-544": true,
	"S-1-5-80-956008885-3425870976-2526637426-2876339016-1063052094": true,
	"S-1-3-0": true,
}

// Rights that let someone change which scripts a folder holds: on the
// folder itself, adding files or folders too; on a folder above it,
// renaming or deleting it, or what is in it, or changing its permissions.
const (
	rightAddFile     = 0x2
	rightAddSubdir   = 0x4
	rightDeleteChild = 0x40
	rightDelete      = 0x10000
	rightWriteDAC    = 0x40000
	rightWriteOwner  = 0x80000
	rightGenericAll  = 0x10000000
	rightGenericWr   = 0x40000000

	aboveMask = rightDeleteChild | rightDelete | rightWriteDAC | rightWriteOwner | rightGenericAll
	selfMask  = aboveMask | rightAddFile | rightAddSubdir | rightGenericWr
)

// looseWhy says who, other than SYSTEM, Administrators, TrustedInstaller
// and the account (accountSID), may change a folder (self: the HOPS actions
// folder itself; else a folder above it), or owns it; "" if no one. name
// words a SID for people (nil, or "" back: the SID itself).
func looseWhy(aces []ace, owner string, self bool, accountSID string, name func(string) string) string {
	mask := uint32(aboveMask)
	if self {
		mask = selfMask
	}
	trusted := func(sid string) bool { return trustedSIDs[sid] || (accountSID != "" && sid == accountSID) }
	word := func(sid string) string {
		if n, ok := looseNames[sid]; ok {
			return n
		}
		if name != nil {
			if n := name(sid); n != "" {
				return n
			}
		}
		return sid
	}
	var who []string
	seen := map[string]bool{}
	for _, a := range aces {
		if trusted(a.SID) || !a.Allow || a.InheritOnly || a.Mask&mask == 0 || seen[a.SID] {
			continue
		}
		seen[a.SID] = true
		who = append(who, word(a.SID))
	}
	var parts []string
	if owner != "" && !trusted(owner) {
		parts = append(parts, word(owner)+" owns it")
	}
	if len(who) > 0 {
		what := "rename or delete it, or what is in it"
		if self {
			what = "add, change or delete what is in it"
		}
		parts = append(parts, strings.Join(who, ", ")+" may "+what)
	}
	return strings.Join(parts, "; ")
}

// looseText is the warning for a HOPS actions folder others can change.
func looseText(p, why string) string {
	return fmt.Sprintf("Other accounts on this computer can change '%s', so they could change which scripts run. "+
		"Choose a folder only you and administrators can change. (%s.)", p, why)
}
