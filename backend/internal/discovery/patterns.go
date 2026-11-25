package discovery

import (
	"fmt"
	"regexp"
	"regexp/syntax"
	"strings"
)

// maxPatternProgSize caps a pattern's compiled program (instructions), so a
// short pattern such as [a-z]{1000}x cannot expand into a huge matcher.
const maxPatternProgSize = 1000

// checkPatternCost refuses an expression whose simplified, compiled program
// is larger than maxPatternProgSize. expr is the raw pattern (flags are added
// here). A syntax error is reported by the caller's own regexp.Compile.
func checkPatternCost(expr string) error {
	re, err := syntax.Parse("(?i)"+expr, syntax.Perl)
	if err != nil {
		return nil // nsf: allow The caller's own regexp.Compile reports the syntax error to the user.
	}
	prog, err := syntax.Compile(re.Simplify())
	if err != nil {
		return nil // nsf: allow The caller's own regexp.Compile reports a pattern that doesn't compile.
	}
	if len(prog.Inst) > maxPatternProgSize {
		return fmt.Errorf("pattern %q is too complex", expr)
	}
	return nil
}

// compiledPatterns are a detector's regexp patterns and certificate-name
// rules, compiled once (per scan for user detectors, at start-up for
// bundled ones). Go's regexp is RE2: matching is linear in the input, so
// a hostile pattern or body cannot stall a scan.
type compiledPatterns struct {
	body, title  []*regexp.Regexp
	header       []headerPattern
	certNames    []string // lowercased substrings of the cert CN / DNS SANs
	certPatterns []*regexp.Regexp
}

// headerPattern is one "key: regexp" rule: the regexp is matched against
// the value of the (lowercased) header key.
type headerPattern struct {
	key string
	re  *regexp.Regexp
}

// compilePatterns compiles every list case-insensitively (a (?i) prefix).
// header entries are "key: regexp"; a bare key is refused (headerKeys
// handles presence). Certificate-name text is lowercased for substring
// comparison.
func compilePatterns(body, title, header, certNames, certPatterns []string) (compiledPatterns, error) {
	var c compiledPatterns
	var err error
	if c.body, err = compileList("body pattern", body); err != nil {
		return compiledPatterns{}, err
	}
	if c.title, err = compileList("title pattern", title); err != nil {
		return compiledPatterns{}, err
	}
	for _, h := range header {
		key, expr, ok := strings.Cut(h, ":")
		key = strings.ToLower(strings.TrimSpace(key))
		expr = strings.TrimSpace(expr)
		if !ok || key == "" || expr == "" {
			return compiledPatterns{}, fmt.Errorf("header pattern %q must be \"name: regexp\"", h)
		}
		re, err := regexp.Compile("(?i)" + expr)
		if err != nil {
			return compiledPatterns{}, fmt.Errorf("header pattern %q: %w", h, err)
		}
		if err := checkPatternCost(expr); err != nil {
			return compiledPatterns{}, fmt.Errorf("header pattern %q: %w", h, err)
		}
		c.header = append(c.header, headerPattern{key: key, re: re})
	}
	for _, n := range certNames {
		c.certNames = append(c.certNames, strings.ToLower(strings.TrimSpace(n)))
	}
	if c.certPatterns, err = compileList("certificate pattern", certPatterns); err != nil {
		return compiledPatterns{}, err
	}
	return c, nil
}

func compileList(what string, exprs []string) ([]*regexp.Regexp, error) {
	var out []*regexp.Regexp
	for _, e := range exprs {
		re, err := regexp.Compile("(?i)" + e)
		if err != nil {
			return nil, fmt.Errorf("%s %q: %w", what, e, err)
		}
		if err := checkPatternCost(e); err != nil {
			return nil, fmt.Errorf("%s %q: %w", what, e, err)
		}
		out = append(out, re)
	}
	return out, nil
}

// mustCompile compiles a bundled detector's raw pattern lists into its
// patterns field; a bad bundled pattern is a programming error and
// panics at start-up (guarded by the core detector tests).
func (d httpFingerprintDetector) mustCompile() httpFingerprintDetector {
	cp, err := compilePatterns(d.bodyPatterns, d.titlePatterns, d.headerPatterns, d.certNames, d.certPatterns)
	if err != nil {
		panic(fmt.Sprintf("discovery: detector %s: %v", d.id, err))
	}
	d.patterns = cp
	return d
}

func (c compiledPatterns) matchContent(snap *HTTPSnapshot) bool {
	for _, re := range c.body {
		if re.Match(snap.Body) {
			return true
		}
	}
	if len(c.title) > 0 {
		if title := extractHTMLTitle(snap.Body); title != "" {
			for _, re := range c.title {
				if re.MatchString(title) {
					return true
				}
			}
		}
	}
	for _, hp := range c.header {
		if v, ok := snap.Headers[hp.key]; ok && hp.re.MatchString(v) {
			return true
		}
	}
	return false
}

// matchCert reports whether a certificate-name rule matches the leaf CN
// or any DNS SAN. A plain-HTTP snapshot (no CN, no SANs) never matches,
// and empty rules are ignored.
func (c compiledPatterns) matchCert(snap *HTTPSnapshot) bool {
	if len(c.certNames) == 0 && len(c.certPatterns) == 0 {
		return false
	}
	names := make([]string, 0, 1+len(snap.TLSCertSANs))
	if snap.TLSCertCN != "" {
		names = append(names, snap.TLSCertCN)
	}
	for _, s := range snap.TLSCertSANs {
		if s != "" {
			names = append(names, s)
		}
	}
	for _, n := range names {
		ln := strings.ToLower(n)
		for _, rule := range c.certNames {
			if rule != "" && strings.Contains(ln, rule) {
				return true
			}
		}
		for _, re := range c.certPatterns {
			if re.MatchString(n) {
				return true
			}
		}
	}
	return false
}
