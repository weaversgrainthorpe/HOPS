package discovery

import (
	"regexp"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// CheckDefinition checks a detector the admin saves on Settings › Discovery › Detectors (3.7b step b12), before
// the store writes it: what the store can't judge (its patterns compile and match something in particular, its
// texts are long enough to mean something, at least one rule to match a site by). A refusal is a
// *ValidationError whose Reason says, in the edit dialog's own words, what to change ("couldn't save the detector,
// nothing was changed: " comes before it); the store checks the rest (ports, confidence, icon, category, how many
// of yours). It tidies d in place: the name and the certificate names are trimmed, as they are stored.
// offMayBeEmpty lets a detector that is Off have nothing to match (one whose only rule was its site icons, no
// longer used): it can still be renamed or kept off; turning it on needs a rule.
//
// Twin of the browser's detectorRefusal (frontend/src/lib/settings/detectorPatterns.ts), which the edit dialog
// runs before it sends anything, in the same words and order (one wording for each rule, review 3.7b M2); the
// browser leaves to the server what it can't judge the same way (a pattern only Go can read, one too complicated).
// shared cases: backend/internal/api/testdata/detector_save_rules.json.
func CheckDefinition(d *scanfacts.Detector, offMayBeEmpty bool) error {
	d.Name = strings.TrimSpace(d.Name)
	if d.Name == "" {
		return invalid("give it a name in Name, then save")
	}
	if len(d.Name) > 200 {
		return invalid("its name is longer than 200 characters. Shorten it, then save")
	}
	if len(d.Ports) == 0 {
		return invalid("add at least one port in Ports, then save")
	}
	if d.URLPath != "" && !strings.HasPrefix(d.URLPath, "/") {
		return invalid(`the page in "Page to open" must start with /. Change it, then save`)
	}
	r := d.Rules
	for _, p := range r[scanfacts.RulePath] {
		if !strings.HasPrefix(p, "/") || strings.Contains(p, "..") {
			return invalid(shownValue(p) + ` can't be used: each page in "Extra pages to check" must start with / and can't ` +
				`contain "..". Change it, then save`)
		}
	}
	if certs := r[scanfacts.RuleCertName]; len(certs) > 0 {
		for i, n := range certs {
			certs[i] = strings.TrimSpace(n)
		}
	}
	for _, l := range []struct {
		kind, label string
		min         int
	}{
		{scanfacts.RuleBodyContains, "Page text contains", minSignatureLen},
		{scanfacts.RuleTitleContains, "Title contains", 3},
		{scanfacts.RuleCertName, "Certificate names", minSignatureLen},
	} {
		for _, s := range r[l.kind] {
			if len(s) < l.min {
				return invalid(`each line in "` + l.label + `" needs at least ` + counted.Words(l.min, "character", "characters") +
					", and " + shownValue(s) + " is shorter. Make it longer or remove it, then save")
			}
			if l.kind == scanfacts.RuleCertName && len(s) > maxPatternLen {
				return invalid(`each line in "Certificate names" can be at most ` + counted.Words(maxPatternLen, "character", "characters") +
					" long, and " + shownValue(s) + " is longer. Shorten it, then save")
			}
		}
	}
	for _, l := range []struct{ kind, label string }{
		{scanfacts.RuleBodyPattern, "Page text patterns"}, {scanfacts.RuleTitlePattern, "Title patterns"},
		{scanfacts.RuleHeaderPattern, "Header patterns"}, {scanfacts.RuleCertName, "Certificate names"},
		{scanfacts.RuleCertPattern, "Certificate patterns"},
	} {
		if n := len(r[l.kind]); n > maxPatternsPerList {
			return invalid(`"` + l.label + `" can have at most ` + counted.Words(maxPatternsPerList, "line", "lines") + ", and it has " +
				counted.Text(n) + ". Remove some, then save")
		}
		if l.kind == scanfacts.RuleCertName {
			continue
		}
		for _, p := range r[l.kind] {
			expr := p
			if l.kind == scanfacts.RuleHeaderPattern {
				key, e, ok := strings.Cut(p, ":")
				if !ok || strings.TrimSpace(key) == "" || strings.TrimSpace(e) == "" {
					return invalid(`each line in "Header patterns" is a header's name, a colon, then a pattern, and ` + shownValue(p) +
						` isn't. To match a header being there at all, use "Response headers present". Change it, then save`)
				}
				expr = strings.TrimSpace(e)
			}
			if why := patternProblem(expr); why != "" {
				return invalid(shownValue(p) + ` in "` + l.label + `" ` + why + ", then save")
			}
		}
	}
	if NothingToMatchRules(r) && !(offMayBeEmpty && !d.Enabled) {
		return invalid("add at least one thing to match: page text, page title, header, pattern or certificate name. Then save")
	}
	return nil
}

// NothingToMatchRules says a definition's rules match no site: none of them but the pages to check, which only say
// where to look (NothingToMatch's rule, read from the lists).
func NothingToMatchRules(rules map[string][]string) bool {
	for kind, l := range rules {
		if kind != scanfacts.RulePath && len(l) > 0 {
			return false
		}
	}
	return true
}

// patternProblem is why expr can't be a detector's pattern and what to do about it, in words that follow its value
// and come before ", then save" ("isn't a pattern HOPS can read. Check …"), or "" when it can.
func patternProblem(expr string) string {
	if len(expr) > maxPatternLen {
		return "is longer than " + counted.Words(maxPatternLen, "character", "characters") + ". Shorten it"
	}
	re, err := regexp.Compile("(?i)" + expr)
	if err != nil {
		return "isn't a pattern HOPS can read. Check its brackets and special characters"
	}
	if re.MatchString("") {
		return "matches every page, so it would recognise any site. Make it match something in particular"
	}
	if checkPatternCost(expr) != nil {
		return "is too complicated for HOPS to check quickly. Make it simpler"
	}
	if len(expr) < minSignatureLen {
		return "is shorter than " + counted.Words(minSignatureLen, "character", "characters") + ". Make it longer"
	}
	return ""
}

// shownValue is a value the admin typed, in quotes, cut short when long.
func shownValue(s string) string {
	const most = 60
	if r := []rune(s); len(r) > most {
		s = string(r[:most]) + "…"
	}
	return `"` + s + `"`
}
