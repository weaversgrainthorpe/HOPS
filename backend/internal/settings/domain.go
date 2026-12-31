package settings

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// normalise is the form a value is checked and stored in. A domain
// (discovery.domain) is trimmed, lower-cased and loses a final dot, so
// "Example.COM." is saved as "example.com". Every other kind is unchanged.
func normalise(def Definition, value string) string {
	if def.Type != "domain" {
		return value
	}
	return NormaliseDomain(value)
}

// NormaliseDomain is the form a domain is checked and kept in: trimmed,
// lower-cased, without a final dot ("Example.COM." is "example.com"). A
// scan's Your domain (Task 140) is normalised the same way as the setting.
func NormaliseDomain(value string) string {
	v := strings.ToLower(strings.TrimSpace(value))
	return strings.TrimSuffix(v, ".")
}

// domainExample ends every refusal: what a good value looks like.
const domainExample = "for example example.com"

// CheckDomain checks a bare domain name as discovery.domain stores it
// (already normalised): no scheme, path, port or spaces, only letters,
// digits, hyphens and dots. Empty is fine: it means off. Each refusal says
// what is wrong and how to fix it.
func CheckDomain(v string) error {
	if v == "" {
		return nil
	}
	switch {
	case strings.Contains(v, "://"):
		return fmt.Errorf("Type only the domain, without %s in front: %s.", v[:strings.Index(v, "://")+3], domainExample)
	case strings.ContainsAny(v, " \t\r\n"):
		return errors.New("A domain has no spaces. Type it as one word with dots, " + domainExample + ".")
	case strings.ContainsAny(v, "/?#"):
		return errors.New("Type only the domain, with nothing after it (no / and no page): " + domainExample + ".")
	case strings.Contains(v, "@"):
		return errors.New("Type only the domain, without a name and @ in front: " + domainExample + ".")
	case strings.HasPrefix(v, "*."):
		return errors.New("Type the domain without *. in front: " + domainExample + ".")
	}
	if _, err := netip.ParseAddr(strings.Trim(v, "[]")); err == nil {
		return errors.New("That is an address, not a domain. Type the domain your sites are reached by, " + domainExample + ".")
	}
	if strings.Contains(v, ":") {
		return errors.New("Type only the domain, without a port (the : and the number after it): " + domainExample + ".")
	}
	if len(v) > 253 {
		return errors.New("That domain is too long: a domain has at most 253 characters.")
	}
	for _, label := range strings.Split(v, ".") {
		if why := domainLabelProblem(label); why != "" {
			return errors.New(why)
		}
	}
	return nil
}

// domainLabelProblem says what is wrong with one part of a domain (between
// dots), or "" when it is fine.
func domainLabelProblem(label string) string {
	if label == "" {
		return "A domain can't start with a dot or have 2 dots together: " + domainExample + "."
	}
	if len(label) > 63 {
		return "Each part of a domain between dots has at most 63 characters."
	}
	if label[0] == '-' || label[len(label)-1] == '-' {
		return "A part of a domain can't start or end with a hyphen (-): " + domainExample + "."
	}
	for _, r := range label {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
			return fmt.Sprintf("A domain has only letters, numbers, hyphens and dots, so %s can't be in it: %s.", plainerr.Quoted(string(r)), domainExample)
		}
	}
	return ""
}
