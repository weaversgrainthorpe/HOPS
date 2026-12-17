package api

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The csp-no-outside-hosts guard (Ruling R1, tenets 3 and 10; scripts/check-tenets.sh runs it): the
// page security policy HOPS sends lets the browser load nothing from outside HOPS: no picture, font,
// script, style or fetch. The one outside source it allows is frame-src's http:/https:, because an
// outside page a tile opens in its own window is the user's chosen destination, not something HOPS
// draws (owner, 2026-11-25).
//
// A known breach owned by a later task is listed in scripts/guard-waivers.txt (guard
// csp-no-outside-hosts, breach "<directive> <source>"). This test fails on any outside source not
// listed there, and on a listed one that is no longer in the policy, so a waiver can't outlive its
// breach. The GUARD-* lines are read by scripts/lib/tenet_guards.py.

// cspInsideSources are the sources that keep the browser inside HOPS.
var cspInsideSources = map[string]bool{
	"'self'": true, "'none'": true, "'unsafe-inline'": true, "data:": true, "'strict-dynamic'": true,
}

// cspOutsideOK are the directives allowed to name outside sources: frame-src only, for the outside page a tile
// opens in its own window (the user's chosen destination, not something HOPS draws).
var cspOutsideOK = map[string]bool{"frame-src": true}

// outsideCSPSources returns "<directive> <source>" for every source in csp that lets the browser
// reach outside HOPS: a host, a URL, or a bare scheme (https: allows every host).
func outsideCSPSources(csp string) []string {
	var out []string
	for _, d := range strings.Split(csp, ";") {
		f := strings.Fields(d)
		if len(f) == 0 || cspOutsideOK[f[0]] {
			continue
		}
		for _, s := range f[1:] {
			if cspInsideSources[s] || strings.HasPrefix(s, "'sha256-") || strings.HasPrefix(s, "'nonce-") {
				continue
			}
			out = append(out, f[0]+" "+s)
		}
	}
	return out
}

type cspWaiver struct {
	line   int
	breach string
	used   bool
}

func readCSPWaivers(t *testing.T) []*cspWaiver {
	t.Helper()
	path := filepath.Join("..", "..", "..", "scripts", "guard-waivers.txt")
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: the waivers file can't be read: %v", err)
	}
	defer f.Close()
	var out []*cspWaiver
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		p := strings.Split(line, "|")
		if len(p) == 6 && strings.TrimSpace(p[0]) == "csp-no-outside-hosts" {
			out = append(out, &cspWaiver{line: n, breach: strings.TrimSpace(p[2])})
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: the waivers file can't be read: %v", err)
	}
	return out
}

func TestGuardCSPNoOutsideSources(t *testing.T) {
	// G1: prove the check fails on a planted breach, and passes a clean policy, before trusting it.
	planted := "default-src 'self'; img-src 'self' data: https://pics.example-cdn.net; font-src 'self' https:; " +
		"connect-src 'self' api.example-icons.net; frame-src http: https:"
	if got := outsideCSPSources(planted); len(got) != 3 {
		t.Fatalf("GUARD BROKEN: the planted policy has 3 outside sources, the check found %d: %v", len(got), got)
	}
	clean := "default-src 'self'; script-src 'self' 'sha256-abc'; img-src 'self' data:; frame-src http: https:; object-src 'none'"
	if got := outsideCSPSources(clean); len(got) != 0 {
		t.Fatalf("GUARD BROKEN: the clean policy was flagged: %v", got)
	}
	t.Log("GUARD-CANARY ok")

	csp := appContentSecurityPolicy([]byte("<script>x</script>"))
	waivers := readCSPWaivers(t)
	found := outsideCSPSources(csp)
	for _, s := range found {
		waived := false
		for _, w := range waivers {
			if w.breach == s {
				w.used, waived = true, true
				t.Log("GUARD-WAIVER-USED " + strconv.Itoa(w.line))
			}
		}
		if !waived {
			t.Errorf("the page security policy lets the browser reach outside HOPS: %s (Ruling R1: everything HOPS draws is its own copy)", s)
		}
	}
	for _, w := range waivers {
		if !w.used {
			t.Errorf("stale waiver (scripts/guard-waivers.txt line %d): %q is no longer in the policy: remove the waiver", w.line, w.breach)
		}
	}
	t.Logf("GUARD-COVERAGE %d directives, %d sources outside HOPS (%d waived) in the app policy",
		len(strings.Split(csp, ";")), len(found), len(waivers))
}
