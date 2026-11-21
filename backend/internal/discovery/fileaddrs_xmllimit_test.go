package discovery

import (
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// F3: an nmap XML file nested millions deep is refused in plain words,
// without holding every open element in memory first.
func TestNmapXMLTooDeepRefused(t *testing.T) {
	deep := "<nmaprun>" + strings.Repeat("<a>", 1_700_000) // about 5 MB, as the pentest sent
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	ex := ExtractAddresses(deep)
	runtime.ReadMemStats(&after)
	if ex.Refused != xmlTooDeepText || len(ex.Addresses) != 0 {
		t.Fatalf("refused %q, %d addresses; want the too-deep words and nothing read", ex.Refused, len(ex.Addresses))
	}
	// Before the limit this allocated about 630 MB; now the parse stops at
	// depth 65. The text scan never runs on a refused file.
	if got := after.TotalAlloc - before.TotalAlloc; got > 64<<20 {
		t.Errorf("allocated %d MB reading a deep file, want under 64 MB", got>>20)
	}

	// Deep inside a <host>: DecodeElement's tokens pass the limit too.
	inHost := "<nmaprun><host>" + strings.Repeat("<a>", 200) + strings.Repeat("</a>", 200) + "</host></nmaprun>"
	if ex := ExtractAddresses(inHost); ex.Refused != xmlTooDeepText {
		t.Errorf("deep in a host: refused %q", ex.Refused)
	}
}

func TestNmapXMLTooManyAttributesRefused(t *testing.T) {
	var b strings.Builder
	b.WriteString("<nmaprun><x")
	for i := range 100 {
		b.WriteString(" a")
		b.WriteString(strings.Repeat("b", i%5+1))
		b.WriteString(strconv.Itoa(i))
		b.WriteString(`="1"`)
	}
	b.WriteString("/></nmaprun>")
	if ex := ExtractAddresses(b.String()); ex.Refused != xmlTooManyAttrsText {
		t.Errorf("refused %q", ex.Refused)
	}
}

func TestNmapXMLTooManyTokensRefused(t *testing.T) {
	// Flat, so only the token count stops it: <a/> is two tokens.
	flat := "<nmaprun>" + strings.Repeat("<a/>", maxXMLTokens/2+10) + "</nmaprun>"
	if ex := ExtractAddresses(flat); ex.Refused != xmlTooLongText {
		t.Errorf("refused %q", ex.Refused)
	}
}

// A real nmap file still reads, and a broken one still falls back to the
// text scan (not refused).
func TestNmapXMLLimitsLeaveRealFilesAlone(t *testing.T) {
	if ex := ExtractAddresses(readFixture(t, "nmap.xml")); ex.Refused != "" || ex.NmapUnreadable {
		t.Errorf("real nmap file: refused %q, unreadable %v", ex.Refused, ex.NmapUnreadable)
	}
	if ex := ExtractAddresses("<nmaprun><host></nmaprun> http://nas.lan/"); ex.Refused != "" || !ex.NmapUnreadable || len(ex.Addresses) != 1 {
		t.Errorf("broken nmap file: %+v", ex)
	}
}

// Review Minor 13: one start tag with a huge number of attributes is refused
// by a byte scan before the decoder reads (and allocates) it.
func TestNmapXMLHugeTagRefusedBeforeParsing(t *testing.T) {
	huge := "<nmaprun><x" + strings.Repeat(` a="1"`, 400_000) + "/></nmaprun>" // about 2.4 MB in one tag
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	ex := ExtractAddresses(huge)
	runtime.ReadMemStats(&after)
	if ex.Refused != xmlTagTooLongText {
		t.Fatalf("refused %q", ex.Refused)
	}
	if got := after.TotalAlloc - before.TotalAlloc; got > 8<<20 {
		t.Errorf("allocated %d MB, want under 8 MB", got>>20)
	}
}
