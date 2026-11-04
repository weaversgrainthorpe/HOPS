package discovery

import (
	"context"
	"strings"
	"testing"
)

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
		"dashboard svg": `<html><head><title>Homepage</title></head><body><img src="/icons/pi-hole.svg"></body></html>`,
		"dashboard png": `<html><head><title>Heimdall</title></head><body><img src="pi-hole.png"></body></html>`,
		"link":          `<html><head><title>Notes</title></head><body><a href="http://dns.lan/admin">my pihole</a></body></html>`,
	} {
		if hits := runOn(d, 80, &HTTPSnapshot{Status: 200, Body: []byte(body)}); len(hits) != 0 {
			t.Errorf("%s: matched core/pihole: %+v", name, hits)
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
