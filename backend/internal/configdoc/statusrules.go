package configdoc

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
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
			return nil, fmt.Errorf("%q isn't a code or range: use numbers like 404 or 200-299", tok)
		}
		if lo < 100 || hi < 100 || lo > MaxUpCode || hi > MaxUpCode {
			return nil, fmt.Errorf("%q isn't a code: codes run from 100 to %d", tok, MaxUpCode)
		}
		if lo > hi {
			return nil, fmt.Errorf("%q: the first number must not be bigger than the second", tok)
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

// whole reports x as an integer when it is a JSON number with no fraction.
func whole(x any) (int, bool) {
	switch n := x.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		if n == math.Trunc(n) && math.Abs(n) < 1e9 {
			return int(n), true
		}
	}
	return 0, false
}

func validMustContain(s string) bool {
	return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= MaxMustContainRunes
}

// TileRules reads a tile's rules. Invalid stored values are ignored here
// (verify refuses them on save), so the zero value means no rules.
func TileRules(tile Obj) StatusRules {
	var r StatusRules
	sc, _ := tile["statusCheck"].(Obj)
	if sc == nil {
		return r
	}
	if n, ok := whole(sc["timeoutSeconds"]); ok && n >= 1 && n <= MaxTileTimeoutSeconds {
		r.TimeoutSeconds = n
	}
	if s, ok := sc["upCodes"].(string); ok {
		if ranges, err := ParseUpCodes(s); err == nil {
			r.UpCodes = ranges
		}
	}
	if s, ok := sc["mustContain"].(string); ok && validMustContain(s) {
		r.MustContain = s
	}
	return r
}

// checkTileRules refuses malformed rule fields on a tile's statusCheck; null
// reads as absent.
func (v *verifier) checkTileRules(id any, sc Obj) {
	if x, has := sc["timeoutSeconds"]; has && x != nil {
		if n, ok := whole(x); !ok || n < 1 || n > MaxTileTimeoutSeconds {
			v.add("tile %s: statusCheck.timeoutSeconds is %s, want a whole number of seconds from 1 to %d (or null)", show(id), trunc(show(x)), MaxTileTimeoutSeconds)
		}
	}
	if x, has := sc["upCodes"]; has && x != nil {
		s, ok := x.(string)
		if !ok {
			v.add("tile %s: statusCheck.upCodes is %s, want text such as 200-299, 404 (or null)", show(id), trunc(show(x)))
		} else if _, err := ParseUpCodes(s); err != nil {
			v.add("tile %s: statusCheck.upCodes: %v", show(id), err)
		}
	}
	if x, has := sc["mustContain"]; has && x != nil {
		s, ok := x.(string)
		switch {
		case !ok:
			v.add("tile %s: statusCheck.mustContain is %s, want text (or null)", show(id), trunc(show(x)))
		case strings.TrimSpace(s) == "":
			v.add("tile %s: statusCheck.mustContain is blank; leave it empty (null) or give the text to look for", show(id))
		case utf8.RuneCountInString(s) > MaxMustContainRunes:
			v.add("tile %s: statusCheck.mustContain is longer than %d characters", show(id), MaxMustContainRunes)
		}
	}
}
