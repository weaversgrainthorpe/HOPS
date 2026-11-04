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
	snap := &HTTPSnapshot{Status: 200, Body: []byte("<html><head><title>PiHole 7 admin</title></head></html>")}
	hits := runOn(d, 80, snap)
	if len(hits) != 1 {
		t.Fatalf("retitled Pi-hole not matched: %+v", hits)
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

// Every certificate-name seed is either backed by a real capture with a
// recorded certificate CN, or listed (with a note) in certRulesUnverified.
func TestCertRulesAreVerifiedOrMarked(t *testing.T) {
	haveCN := false
	for _, c := range loadRealCaptures(t) {
		for _, r := range c.Paths {
			if r.TLSCN != "" {
				haveCN = true
			}
		}
	}
	for _, d := range bundledDetectors() {
		h, ok := d.(httpFingerprintDetector)
		if !ok || (len(h.certNames) == 0 && len(h.certPatterns) == 0) {
			continue
		}
		note, marked := certRulesUnverified[h.id]
		if !marked && !haveCN {
			t.Errorf("%s has certificate rules, no real capture with a tlsCertCN, and is not in certRulesUnverified", h.id)
		}
		if marked && strings.TrimSpace(note) == "" {
			t.Errorf("%s: certRulesUnverified note is empty", h.id)
		}
	}
	for id := range certRulesUnverified {
		found := false
		for _, d := range bundledDetectors() {
			if h, ok := d.(httpFingerprintDetector); ok && h.id == id && (len(h.certNames) > 0 || len(h.certPatterns) > 0) {
				found = true
			}
		}
		if !found {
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
