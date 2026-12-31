package settings

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// Other names for HOPS (Task 5.A5c, owner 2026-12-20: "yes - add the known names list"): HOPS answers only a
// visit whose name it knows (api.HostCheck), and this list holds the names the admin adds. Each entry is a host
// name on its own (hops.example.lan), or *. and a domain for every name in it (*.example.lan). It is kept one row
// each, lower-cased and without a final dot, as a browser sends it; CheckList checks each one with HostNameEntry.

// The shortest and longest an entry can be, in characters, as kept (a name has at most 253; *. adds 2). The
// host_names table holds the same bounds.
const (
	HostNameMinChars = 1
	HostNameMaxChars = 255
)

// hostNameExample ends every refusal that says how a name looks.
const hostNameExample = "for example hops.example.lan"

// NormaliseHostName is the form a name is checked and kept in: trimmed, lower-cased, without a final dot
// ("HOPS.Example.LAN." is "hops.example.lan"), as browsers send it.
func NormaliseHostName(value string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(value)), ".")
}

// HostNameEntry checks one entry of Other names for HOPS and answers it as kept (NormaliseHostName), or the
// refusal in plain words. Someone who pastes a whole address (https://hops.example.lan:8080/) is told the name
// to type instead.
func HostNameEntry(value string) (string, error) {
	v := NormaliseHostName(value)
	if v == "" {
		return "", errors.New("Type a name, " + hostNameExample + ".")
	}
	// A whole address pasted: say the name in it, when there is one.
	if i := strings.Index(v, "://"); i >= 0 {
		if u, err := url.Parse(v); err == nil && u.Hostname() != "" {
			if name, err := HostNameEntry(u.Hostname()); err == nil {
				return "", fmt.Errorf("That is a whole address. Type only the name in it: %s.", name)
			}
		}
		return "", fmt.Errorf("Type only the name, without %s in front: %s.", v[:i+3], hostNameExample)
	}
	if strings.ContainsAny(v, " \t\r\n") {
		return "", errors.New("A name has no spaces. Type it as one word with dots, " + hostNameExample + ".")
	}
	if strings.Contains(v, "@") {
		return "", errors.New("Type only the name, without a user name and @ in front: " + hostNameExample + ".")
	}
	if i := strings.IndexAny(v, "/?#"); i >= 0 {
		if name, err := HostNameEntry(v[:i]); err == nil {
			return "", fmt.Errorf("Type only the name, with nothing after it (no / and no page): %s.", name)
		}
		return "", errors.New("Type only the name, with nothing after it (no / and no page): " + hostNameExample + ".")
	}
	if _, err := netip.ParseAddr(strings.Trim(v, "[]")); err == nil {
		return "", errors.New("That is an address, not a name. HOPS always opens by an IP address, so it doesn't need adding.")
	}
	if i := strings.LastIndex(v, ":"); i >= 0 {
		if name, err := HostNameEntry(v[:i]); err == nil {
			return "", fmt.Errorf("Type the name without a port (the : and the number after it): %s.", name)
		}
		return "", errors.New("Type the name without a port (the : and the number after it): " + hostNameExample + ".")
	}
	name, whole := v, false
	if strings.HasPrefix(v, "*.") {
		name, whole = v[2:], true
		if !strings.Contains(name, ".") {
			return "", fmt.Errorf("*. is for every name in a domain, and a domain has at least 2 parts: for example *.example.lan.")
		}
	}
	if len(name) > 253 {
		return "", errors.New("That name is too long: a name has at most 253 characters.")
	}
	for _, label := range strings.Split(name, ".") {
		if why := hostLabelProblem(label, whole); why != "" {
			return "", errors.New(why)
		}
	}
	return v, nil
}

// hostLabelProblem says what is wrong with one part of a name (between dots), or "" when it is fine. An
// underscore is allowed: browsers open names with one.
func hostLabelProblem(label string, whole bool) string {
	switch {
	case label == "":
		return "A name can't start or end with a dot or have 2 dots together: " + hostNameExample + "."
	case label == "*" && whole:
		return "Only the first part can be *: for example *.example.lan."
	case len(label) > 63:
		return "Each part of a name between dots has at most 63 characters."
	case label[0] == '-' || label[len(label)-1] == '-':
		return "A part of a name can't start or end with a hyphen (-): " + hostNameExample + "."
	}
	for _, r := range label {
		if r == '*' {
			return "Only *. at the very start is allowed, for every name in a domain: for example *.example.lan."
		}
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return fmt.Sprintf("A name has only letters a to z, numbers, hyphens (-), underscores (_) and dots, so %s can't be in it: %s.", plainerr.Quoted(string(r)), hostNameExample)
		}
	}
	return ""
}

// checkHostNames is the check of the list: each entry a HostNameEntry (the store keeps each in the form
// HostNameEntry answers, as the domain setting is kept lower-cased).
func checkHostNames(list []string) error {
	for _, v := range list {
		if _, err := HostNameCheck(v); err != nil {
			return err
		}
	}
	return nil
}

// HostNameCheck is one entry checked as Save checks the list: the entry as kept, or Save's own sentence for it
// ("\"http://hops.example.lan:18431/\": that is a whole address. Type only the name in it: hops.example.lan."),
// so Add can say it at once (Task 5.A8b, W8).
func HostNameCheck(v string) (string, error) {
	kept, err := HostNameEntry(v)
	if err != nil {
		why := err.Error()
		return "", fmt.Errorf("%s: %s", quoteEntry(v), strings.ToLower(why[:1])+why[1:])
	}
	return kept, nil
}

// quoteEntry is an entry as a refusal names it (cut short when very long, so a refusal stays readable).
func quoteEntry(v string) string {
	if r := []rune(v); len(r) > 80 {
		v = string(r[:80]) + "…"
	}
	return plainerr.Quoted(v)
}
