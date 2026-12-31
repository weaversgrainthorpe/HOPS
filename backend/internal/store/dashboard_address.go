package store

import (
	"fmt"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// DashboardAddressProblem is why a dashboard can't have the address p, checked as it was sent, before it is stored
// in its one form ("/" and p without its leading slashes: " /x" would otherwise be stored as "/ /x"), or "": spaces
// at its ends, one of HOPS's own pages (configdoc.ReservedDashboardSegments), a backslash or a control character, or
// a "/" in its middle (DashboardAddressParts).
// It is the one rule: every save checks it (saver.run, for every route into the tables), and the pages that word
// their own refusal or choose a free address call it. Twin of the browser's dashboardPathProblem
// (frontend/src/lib/utils/dashboardPath.ts), with the same words; shared cases:
// backend/internal/api/testdata/dashboard_name_path_rules.json.
func DashboardAddressProblem(p string) string {
	if why := DashboardAddressSpaces(p); why != "" {
		return why
	}
	if page := configdoc.HOPSPageOf(p); page != "" {
		return fmt.Sprintf("%s is %s, so a dashboard can't use it. Choose another address", page, configdoc.HOPSOwnWords(page))
	}
	if why := DashboardAddressCharacters(p); why != "" {
		return why
	}
	return DashboardAddressParts(p)
}

// DashboardAddressParts is why a dashboard's address p with a "/" in its middle can't be used, or "": the dashboard
// route opens an address of one part only (/[dashboard]; released 3.1.0 had the same route), so /home/media could be
// stored but never opened (Task 5.A3c, owner 2026-12-20). A slash at either end is only trimmed (OneAddressForm). The
// words offer the address in one part (configdoc.OnePartAddress).
func DashboardAddressParts(p string) string {
	if one := configdoc.OnePartAddress(p); one != p {
		return `The address has a "/" in the middle, so it can't be opened. Use one word, such as ` + one
	}
	return ""
}

// addressRefused is the save's refusal of the dashboard d whose address, as it was sent, the rule refuses (why).
func addressRefused(d *Dashboard, sent, why string) *Refusal {
	return &Refusal{Problems: []Problem{{Where: dashWhere(d), Rule: why, Detail: ruleDetail("dashboards.path: the address rule", sent)}},
		whole: "Not saved: the address of the dashboard " + plainerr.Quoted(configdoc.Untitled(d.Name)) + " can't be used. " + why + "."}
}

// DashboardAddressSpaces is why a dashboard's address p with spaces at its start or end can't be used, or "".
// DashboardAddressCharacters is why one with a backslash or a control character can't be (a browser reads "/\x" as
// another site), or "". The save's rule (DashboardAddressProblem, which adds HOPS's own pages) and the import's
// (importAddressFits) are these one rule (phase 3.9 b12v).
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
