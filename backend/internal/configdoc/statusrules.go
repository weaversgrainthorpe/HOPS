package configdoc

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// Limits on a tile's optional status-check rules. A tile's own wait goes as high as the dashboard's and the global
// Wait for an answer for (owner, 2026-12-10: "yes"; TestTileWaitMatchesTheGlobalSetting pins the two together).
const (
	MaxTileTimeoutSeconds = 120
	MaxMustContainRunes   = 200
	// MaxUpCode is the highest code a tile's own "Only these answer codes" list holds (the released rule, each 100
	// to 599). A server may send a higher one; such a code can't be listed.
	MaxUpCode = 599
)

// CodeRange is an inclusive range of HTTP status codes.
type CodeRange struct{ Lo, Hi int }

// StatusRules are a tile's optional status-check rules. The zero value means
// no rules (today's behaviour).
type StatusRules struct {
	TimeoutSeconds int
	UpCodes        []CodeRange
	MustContain    string
}

// ParseUpCodes parses the counts-as-up text: comma-separated codes or ranges
// ("200-299, 404"), each 100 to 599. Empty or whitespace-only is Normal
// (nil, nil). The error names the bad token and the rule it broke. Twin of
// the browser's parseUpCodes (frontend/src/lib/editor/upCodes.ts), which gives
// the same messages; shared cases:
// backend/internal/configdoc/testdata/up_codes_cases.json.
func ParseUpCodes(s string) ([]CodeRange, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
	var out []CodeRange
	for _, raw := range strings.Split(s, ",") {
		tok := strings.TrimSpace(raw)
		if tok == "" {
			return nil, fmt.Errorf("there's an extra comma: separate codes with one comma")
		}
		loS, hiS, isRange := strings.Cut(tok, "-")
		lo, ok := codeNumber(loS)
		hi := lo
		if ok && isRange {
			hi, ok = codeNumber(hiS)
		}
		if !ok {
			return nil, fmt.Errorf("%s isn't a code or range: use numbers like 404 or 200-299", plainerr.Quoted(tok))
		}
		if lo < 100 || hi < 100 || lo > MaxUpCode || hi > MaxUpCode {
			return nil, fmt.Errorf("%s isn't a code: codes run from 100 to %d", plainerr.Quoted(tok), MaxUpCode)
		}
		if lo > hi {
			return nil, fmt.Errorf("%s: the first number must not be bigger than the second", plainerr.Quoted(tok))
		}
		out = append(out, CodeRange{lo, hi})
	}
	return out, nil
}

// codeNumber reads a run of ASCII digits (spaces around it allowed).
func codeNumber(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 6 {
		return 0, false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}
