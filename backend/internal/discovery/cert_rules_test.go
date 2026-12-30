package discovery

import (
	"context"
	"strings"
	"testing"
)

// certRulesUnverified lists bundled detectors whose certificate-name
// rules are NOT backed by a real capture under testdata/real (none of the
// captures records a tlsCertCN). Each note says where the seed comes from
// and what is unconfirmed; the owner trial settles them. A cert-only
// match is capped at medium confidence, so a wrong seed can at worst
// miss, never mislabel with high confidence.
var certRulesUnverified = map[string]string{
	"core/proxmox": "seed from the 3.2 spec example (pve-ssl); no real TLS capture. Proxmox's default certificate CN is normally the node's own name, so this may never match; confirm in the owner trial",
	"core/unifi":   "seed from the 3.2 spec example (unifi); no real TLS capture and no vendor document cited; confirm in the owner trial",
}

// builtinsChangedIn32 lists the bundled detectors whose matching rules
// changed in 3.2. It no longer drives stamping (the frozen 3.1.0 hashes
// do); a test cross-checks it against them.
var builtinsChangedIn32 = map[string]bool{
	"core/pihole":      true, // body and title patterns
	"core/proxmox":     true, // certificate-name seed (unverified)
	"core/unifi":       true, // certificate-name seed (unverified)
	"core/immich":      true, // its ping answer ({"res":"pong"}) names it (Task 110)
	"core/tplink-deco": true, // only the Deco web app's markers name it, never the brand (Task 121)
	"core/opnsense":    true, // port 8443 and the Server: OPNsense any-port rule (Task 131)
	// Their bare names in a page's body no longer name them (Task 9.08, R10-9).
	"core/pgadmin": true, "core/phpmyadmin": true, "core/adminer": true,
}

// builtinsNewIn32 lists the bundled detectors 3.2 added: they have no 3.1.0
// definition, so no customised copy of them can be stale.
var builtinsNewIn32 = map[string]bool{
	"core/hops":          true, // Task 110
	"core/pigallery2":    true, // Task 112
	"core/tplink-switch": true, // Task 121
}

func coreByID(t *testing.T, id string) Detector {
	t.Helper()
	for _, d := range coreDetectors() {
		if d.ID() == id {
			return d
		}
	}
	t.Fatalf("no bundled detector %s", id)
	return nil
}

func runOn(d Detector, port int, snap *HTTPSnapshot) []EmittedHit {
	p := &Probe{
		Host: "10.0.0.5", OpenPorts: []int{port},
		HTTPResponses: map[int]*HTTPSnapshot{port: snap},
		HTTP:          func(context.Context, int, string) (*HTTPSnapshot, error) { return nil, nil },
	}
	return d.Run(context.Background(), p)
}

func TestPiholeMatchesWithoutExactWording(t *testing.T) {
	d := coreByID(t, "core/pihole")
	// Title-only path: no banner, no header, no other pihole text.
	titleOnly := &HTTPSnapshot{Status: 200, Body: []byte("<html><head><title>PiHole 7 admin</title></head></html>")}
	if hits := runOn(d, 80, titleOnly); len(hits) != 1 {
		t.Fatalf("title-only retitled Pi-hole not matched: %+v", hits)
	}
	// Body-banner path: unrelated title, no x-pi-hole header.
	banner := &HTTPSnapshot{Status: 404, Headers: map[string]string{},
		Body: []byte("<!doctype html><!--\n*  Pi-hole: A black hole for Internet advertisements\n--><html><head><title>My DNS box</title></head></html>")}
	if hits := runOn(d, 80, banner); len(hits) != 1 {
		t.Fatalf("banner-only Pi-hole (no header) not matched: %+v", hits)
	}
}

func TestPiholeNotMatchedByMerelyMentioningIt(t *testing.T) {
	d := coreByID(t, "core/pihole")
	for name, body := range map[string]string{
		"dashboard svg": `<html><head><title>Homepage</title></head><body><a href="http://dns.lan/admin"><img src="/icons/pi-hole.svg" alt="Pi-hole">Pi-hole</a></body></html>`,
		"dashboard png": `<html><head><title>Heimdall</title></head><body><a href="http://dns.lan/admin"><img src="pi-hole.png">Pi-hole</a></body></html>`,
		"link":          `<html><head><title>Notes</title></head><body><a href="http://dns.lan/admin">my Pi-hole</a></body></html>`,
		// Pi-hole's own address on another page (Task 9.10, R11-3).
		"dashboard tile to pi.hole": `<html><head><title>Homepage</title></head><body><a href="http://pi.hole/admin">Pi-hole</a></body></html>`,
	} {
		if hits := runOn(d, 80, &HTTPSnapshot{Status: 200, Body: []byte(body)}); len(hits) != 0 {
			t.Errorf("%s: matched core/pihole: %+v", name, hits)
		}
	}
}

// A dashboard that only links to a database's web page on another computer isn't that page (Task 9.08, R10-9); the
// page itself is told by its title.
func TestADashboardThatLinksToADatabasePageIsntOne(t *testing.T) {
	dashboard := []byte(`<html><head><title>Homepage</title></head><body><a href="http://db.lan/phpmyadmin/">phpMyAdmin</a>` +
		`<a href="http://db.lan/pgadmin4/"><img src="/icons/pgadmin.svg">pgAdmin 4</a><a href="http://db.lan/adminer.php">Adminer</a></body></html>`)
	for id, title := range map[string]string{"core/phpmyadmin": "phpMyAdmin", "core/pgadmin": "pgAdmin 4", "core/adminer": "Login - Adminer"} {
		d := coreByID(t, id)
		if hits := runOn(d, 80, &HTTPSnapshot{Status: 200, Body: dashboard}); len(hits) != 0 {
			t.Errorf("%s: matched a page that only links to it: %+v", id, hits)
		}
		if hits := runOn(d, 80, &HTTPSnapshot{Status: 200, Body: []byte("<html><head><title>" + title + "</title></head><body></body></html>")}); len(hits) != 1 {
			t.Errorf("%s: its own page isn't found: %+v", id, hits)
		}
	}
}

func TestPiholePatternDoesNotMatchPiano(t *testing.T) {
	d := coreByID(t, "core/pihole")
	snap := &HTTPSnapshot{Status: 200, Body: []byte("<html><head><title>Piano tuner</title></head></html>")}
	if hits := runOn(d, 80, snap); len(hits) != 0 {
		t.Fatalf("Piano tuner matched Pi-hole: %+v", hits)
	}
}

func TestCertRuleSeedsMatchSpecExamples(t *testing.T) {
	for _, c := range []struct {
		id   string
		port int
		cn   string
	}{{"core/proxmox", 8006, "pve-ssl"}, {"core/unifi", 8443, "unifi"}} {
		hits := runOn(coreByID(t, c.id), c.port, &HTTPSnapshot{Status: 200, TLSCertCN: c.cn})
		if len(hits) != 1 || hits[0].Confidence != ConfidenceMedium {
			t.Errorf("%s with CN %q: want one medium hit, got %+v", c.id, c.cn, hits)
		}
	}
}

// Every certificate-name seed is either backed by a real capture OF THAT
// DETECTOR'S OWN APP with a recorded certificate CN, or listed (with a
// note) in certRulesUnverified; once verified it must leave the list.
func TestCertRulesAreVerifiedOrMarked(t *testing.T) {
	verified := map[string]bool{} // detector id -> own capture records a CN
	for _, c := range loadRealCaptures(t) {
		for _, r := range c.Paths {
			if r.TLSCN != "" && c.Want != "" {
				verified[c.Want] = true
			}
		}
	}
	withRules := map[string]bool{}
	for _, d := range bundledDetectors() {
		h, ok := d.(httpFingerprintDetector)
		if !ok || (len(h.certNames) == 0 && len(h.certPatterns) == 0) {
			continue
		}
		withRules[h.id] = true
		note, marked := certRulesUnverified[h.id]
		if !marked && !verified[h.id] {
			t.Errorf("%s has certificate rules, no real capture of its own with a tlsCertCN, and is not in certRulesUnverified", h.id)
		}
		if marked && verified[h.id] {
			t.Errorf("%s is verified by its own capture; remove it from certRulesUnverified", h.id)
		}
		if marked && strings.TrimSpace(note) == "" {
			t.Errorf("%s: certRulesUnverified note is empty", h.id)
		}
	}
	for id := range certRulesUnverified {
		if !withRules[id] {
			t.Errorf("certRulesUnverified lists %s, which has no certificate rules", id)
		}
	}
}

func TestBuiltinsChangedIn32AreRealDetectors(t *testing.T) {
	for id := range builtinsChangedIn32 {
		coreByID(t, id)
	}
	if !builtinsChangedIn32["core/pihole"] {
		t.Error("core/pihole must be listed as changed in 3.2")
	}
}
