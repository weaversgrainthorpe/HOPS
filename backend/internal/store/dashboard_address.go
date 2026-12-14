package store

import "strings"

// DashboardAddressSpaces is why a dashboard's address p with spaces at its start or end can't be used, or "".
// DashboardAddressCharacters is why one with a backslash or a control character can't be (a browser reads "/\x" as
// another site), or "". The save's rule (api dashboardPathProblem, which adds HOPS's own pages) and the import's
// (importAddressesFit) are these one rule (phase 3.9 b12v).
func DashboardAddressSpaces(p string) string {
	if p != strings.TrimSpace(p) {
		return "Remove the spaces at the start or end of the address"
	}
	return ""
}

// DashboardAddressCharacters: above.
func DashboardAddressCharacters(p string) string {
	for _, r := range p {
		if r == '\\' {
			return `The address has a backslash ("\") in it`
		}
		if r < 0x20 || r == 0x7f {
			return "The address has a character that can't be used"
		}
	}
	return ""
}

// importAddressFits refuses the dashboard called name whose address in the file, p, a save couldn't keep (spaces at
// its ends, a backslash, a control character); an address of one of HOPS's own pages is moved, not refused.
func importAddressFits(name, p string) error {
	why := DashboardAddressSpaces(p)
	if why == "" {
		why = DashboardAddressCharacters(p)
	}
	if why == "" {
		return nil
	}
	return importRefused(importRefusedStart+"the address of the dashboard "+quotedText(nameOr(name))+" can't be used. "+
		why+". Change it in the HOPS it came from, export the dashboard again, then import that file", "dashboard address")
}
