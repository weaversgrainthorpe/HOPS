package discovery

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

func mustPatterns(t *testing.T, body, title, header, certNames, certPatterns []string) compiledPatterns {
	t.Helper()
	cp, err := compilePatterns(body, title, header, certNames, certPatterns)
	if err != nil {
		t.Fatalf("compilePatterns: %v", err)
	}
	return cp
}

func snapBody(body string) *HTTPSnapshot {
	return &HTTPSnapshot{Status: 200, Body: []byte(body)}
}

func snapTitle(title string) *HTTPSnapshot {
	return snapBody("<html><head><title>" + title + "</title></head></html>")
}

func TestBodyPatternMatchesCaseInsensitive(t *testing.T) {
	d := httpFingerprintDetector{patterns: mustPatterns(t, []string{`pi-?hole v6`}, nil, nil, nil, nil)}
	if !d.matches(snapBody("welcome to PI-HOLE V6")) {
		t.Fatal("pattern should match case-insensitively")
	}
	if d.matches(snapBody("something else")) {
		t.Fatal("pattern matched unrelated body")
	}
}

func TestExactOrPatternEither(t *testing.T) {
	d := httpFingerprintDetector{
		bodyContains: []string{"ExactText"},
		patterns:     mustPatterns(t, []string{`pat+ern`}, nil, nil, nil, nil),
	}
	if !d.matches(snapBody("xx ExactText xx")) {
		t.Fatal("exact alone should match")
	}
	if !d.matches(snapBody("xx patttern xx")) {
		t.Fatal("pattern alone should match")
	}
	if !d.matches(snapBody("ExactText patern")) {
		t.Fatal("both should match")
	}
	if d.matches(snapBody("neither")) {
		t.Fatal("neither should not match")
	}
}

func TestTitlePattern(t *testing.T) {
	d := httpFingerprintDetector{patterns: mustPatterns(t, nil, []string{`^pi-?hole`}, nil, nil, nil)}
	if !d.matches(snapTitle("Pi-hole - Login")) {
		t.Fatal("title pattern should match")
	}
	if d.matches(snapTitle("Not Pi-hole")) {
		t.Fatal("anchored title pattern matched mid-title")
	}
}

func TestHeaderPatternValue(t *testing.T) {
	d := httpFingerprintDetector{patterns: mustPatterns(t, nil, nil, []string{`server: ^FTL`}, nil, nil)}
	if !d.matches(&HTTPSnapshot{Headers: map[string]string{"server": "FTL 6.0"}}) {
		t.Fatal("header pattern should match value")
	}
	if d.matches(&HTTPSnapshot{Headers: map[string]string{"server": "nginx FTL"}}) {
		t.Fatal("anchored header pattern matched mid-value")
	}
	if d.matches(&HTTPSnapshot{Headers: map[string]string{"x-other": "FTL"}}) {
		t.Fatal("absent header must not match")
	}
	if d.matches(&HTTPSnapshot{}) {
		t.Fatal("nil headers must not match")
	}
}

func TestCertNameSubstringCaseInsensitive(t *testing.T) {
	d := httpFingerprintDetector{patterns: mustPatterns(t, nil, nil, nil, []string{`unifi`}, nil)}
	if !d.matches(&HTTPSnapshot{TLSCertCN: "UniFi"}) {
		t.Fatal("CN substring should match case-insensitively")
	}
	if d.matches(&HTTPSnapshot{TLSCertCN: "other"}) {
		t.Fatal("unrelated CN matched")
	}
}

func TestCertNameInSAN(t *testing.T) {
	d := httpFingerprintDetector{patterns: mustPatterns(t, nil, nil, nil, []string{`unifi`, `*.nas.lan`}, nil)}
	if !d.matches(&HTTPSnapshot{TLSCertSANs: []string{"a.example", "my-UNIFI.lan"}}) {
		t.Fatal("SAN substring should match")
	}
	if !d.matches(&HTTPSnapshot{TLSCertSANs: []string{"*.nas.lan"}}) {
		t.Fatal("wildcard SAN matches as literal text")
	}
	if d.matches(&HTTPSnapshot{TLSCertSANs: []string{"b.nas.lan"}}) {
		t.Fatal("wildcard rule is literal, must not glob")
	}
}

func TestCertPattern(t *testing.T) {
	d := httpFingerprintDetector{patterns: mustPatterns(t, nil, nil, nil, nil, []string{`^pve-?ssl`})}
	if !d.matches(&HTTPSnapshot{TLSCertCN: "PVE-SSL.lan"}) {
		t.Fatal("cert pattern should match CN")
	}
	if !d.matches(&HTTPSnapshot{TLSCertCN: "x", TLSCertSANs: []string{"pvessl.lan"}}) {
		t.Fatal("cert pattern should match SAN")
	}
	if d.matches(&HTTPSnapshot{TLSCertCN: "node-pve-ssl"}) {
		t.Fatal("anchored cert pattern matched mid-name")
	}
}

func TestNoCertNoCertMatch(t *testing.T) {
	d := httpFingerprintDetector{patterns: compiledPatterns{certNames: []string{""}}}
	if d.matches(&HTTPSnapshot{Status: 200, Body: []byte("plain")}) {
		t.Fatal("empty-string rule matched a plain-HTTP snapshot")
	}
	d2 := httpFingerprintDetector{patterns: mustPatterns(t, nil, nil, nil, []string{`unifi`}, []string{`unifi`})}
	if d2.matches(&HTTPSnapshot{Status: 200, Body: []byte("unifi in body only")}) {
		t.Fatal("cert rules must not look at the body")
	}
	if d2.matches(&HTTPSnapshot{TLSCertSANs: []string{""}}) {
		t.Fatal("empty SAN matched")
	}
}

func certProbe(snap *HTTPSnapshot) *Probe {
	return &Probe{
		Host:          "10.0.0.5",
		OpenPorts:     []int{443},
		HTTPResponses: map[int]*HTTPSnapshot{443: snap},
		HTTP: func(ctx context.Context, port int, path string) (*HTTPSnapshot, error) {
			return nil, nil
		},
	}
}

func TestCertOnlyIsMedium(t *testing.T) {
	d := httpFingerprintDetector{
		id: "t/x", name: "X", ports: []int{443}, confidence: ConfidenceHigh,
		patterns: mustPatterns(t, nil, nil, nil, []string{`unifi`}, nil),
	}
	hits := d.Run(context.Background(), certProbe(&HTTPSnapshot{Status: 200, TLSCertCN: "UniFi"}))
	if len(hits) != 1 || hits[0].Confidence != ConfidenceMedium {
		t.Fatalf("cert-only: %+v", hits)
	}
	// A detector configured low stays low (min of the two).
	d.confidence = ConfidenceLow
	hits = d.Run(context.Background(), certProbe(&HTTPSnapshot{Status: 200, TLSCertCN: "UniFi"}))
	if len(hits) != 1 || hits[0].Confidence != ConfidenceLow {
		t.Fatalf("cert-only low: %+v", hits)
	}
}

func TestCertPlusContentIsHigh(t *testing.T) {
	d := httpFingerprintDetector{
		id: "t/x", name: "X", ports: []int{443}, confidence: ConfidenceHigh,
		bodyContains: []string{"UniFi OS"},
		patterns:     mustPatterns(t, nil, nil, nil, []string{`unifi`}, nil),
	}
	hits := d.Run(context.Background(), certProbe(&HTTPSnapshot{Status: 200, Body: []byte("UniFi OS"), TLSCertCN: "UniFi"}))
	if len(hits) != 1 || hits[0].Confidence != ConfidenceHigh {
		t.Fatalf("cert+content: %+v", hits)
	}
	// Content alone is also high.
	hits = d.Run(context.Background(), certProbe(&HTTPSnapshot{Status: 200, Body: []byte("UniFi OS")}))
	if len(hits) != 1 || hits[0].Confidence != ConfidenceHigh {
		t.Fatalf("content only: %+v", hits)
	}
}

func TestPatternHugeBodyPromptly(t *testing.T) {
	body := append(bytes.Repeat([]byte("a"), 1<<20), '!')
	d := httpFingerprintDetector{patterns: mustPatterns(t, []string{`(a+)+$`}, nil, nil, nil, nil)}
	start := time.Now()
	if d.matches(&HTTPSnapshot{Body: body}) {
		t.Fatal("(a+)+$ must not match a body ending in '!'")
	}
	if el := time.Since(start); el > 2*time.Second {
		t.Fatalf("took %v", el)
	}
}

func TestCompileRejectsBadHeaderPattern(t *testing.T) {
	if _, err := compilePatterns(nil, nil, []string{"server"}, nil, nil); err == nil {
		t.Fatal("bare key must be refused")
	}
	if _, err := compilePatterns([]string{"("}, nil, nil, nil, nil); err == nil {
		t.Fatal("invalid regexp must be refused")
	}
	if _, err := compilePatterns(nil, nil, []string{"server: ("}, nil, nil); err == nil {
		t.Fatal("invalid header regexp must be refused")
	}
}

func TestPatternCostCap(t *testing.T) {
	if err := ValidatePattern(`[a-z]{1000}x`); err == nil || !strings.Contains(err.Error(), "too complex") {
		t.Fatalf("expected too complex, got %v", err)
	}
	if err := ValidatePattern(`pi-?hole`); err != nil {
		t.Fatalf("pi-?hole refused: %v", err)
	}
	// Stored rows are held to the same cap at scan time.
	if _, err := compilePatterns([]string{`[a-z]{1000}x`}, nil, nil, nil, nil); err == nil {
		t.Fatal("body pattern over the cap compiled")
	}
	if _, err := compilePatterns(nil, nil, []string{`server: [a-z]{1000}x`}, nil, nil); err == nil {
		t.Fatal("header pattern over the cap compiled")
	}
	if _, err := compilePatterns(nil, nil, nil, nil, []string{`[a-z]{1000}x`}); err == nil {
		t.Fatal("cert pattern over the cap compiled")
	}
}

func TestForwardEnumIgnoresCertificateOnlyMatch(t *testing.T) {
	d := httpFingerprintDetector{id: "core/unifi", certNames: []string{"unifi.home.example"}}.mustCompile()
	snap := &HTTPSnapshot{Status: 200, Body: []byte("<html>nothing relevant</html>"), TLSCertSANs: []string{"unifi.home.example"}}
	if !d.matches(snap) {
		t.Fatal("precondition: cert-only match should match")
	}
	if id := matchForwardEnumDetector(snap, []Detector{d}); id != "" {
		t.Fatalf("forward enumeration used a certificate-only match: %q", id)
	}
}
