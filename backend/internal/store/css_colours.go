package store

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"golang.org/x/image/colornames"
)

// cssColour is s, a colour as an older HOPS drew it (Background › Colour was a free text box drawn as CSS in every
// release), in HOPS's one way (IsColour): its own code, a CSS colour name, rgb() or rgba() with whole numbers or
// percentages, or a code with a see-through part (#rgba, #rrggbbaa). seeThrough: it was partly see-through, which HOPS
// doesn't keep. "": HOPS can't read it, or it was wholly see-through.
func cssColour(s string) (colour string, seeThrough bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if IsColour(s) {
		return s, false
	}
	if s == "rebeccapurple" { // the one CSS name that isn't SVG's too
		return "#663399", false
	}
	if c, ok := colornames.Map[s]; ok {
		return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B), false
	}
	alpha := 1.0
	switch in, isRGB := strings.CutPrefix(strings.Replace(s, "rgba(", "rgb(", 1), "rgb("); {
	case isRGB && strings.HasSuffix(in, ")"):
		parts := strings.Fields(strings.NewReplacer(",", " ", "/", " ").Replace(strings.TrimSuffix(in, ")")))
		if len(parts) != 3 && len(parts) != 4 {
			return "", false
		}
		s = "#"
		for _, p := range parts[:3] {
			n, whole := cssNumber(p, 255)
			if !whole {
				return "", false
			}
			s += fmt.Sprintf("%02x", int(math.Round(min(max(n, 0), 255))))
		}
		if len(parts) == 4 {
			a, ok := cssNumber(parts[3], 1)
			if f, err := strconv.ParseFloat(parts[3], 64); !ok && err == nil {
				a, ok = f, true
			}
			if !ok {
				return "", false
			}
			alpha = a
		}
	case len(s) == 5 && IsColour(s[:4]) && IsColour("#00"+s[4:]):
		s = "#" + strings.Repeat(s[1:2], 2) + strings.Repeat(s[2:3], 2) + strings.Repeat(s[3:4], 2) + strings.Repeat(s[4:], 2)
		fallthrough
	case len(s) == 9 && IsColour(s[:7]) && IsColour("#0"+s[7:]):
		a, _ := strconv.ParseUint(s[7:], 16, 8)
		s, alpha = s[:7], float64(a)/255
	default:
		return "", false
	}
	if !(alpha > 0) {
		return "", false
	}
	return s, alpha < 1
}

// cssNumber is p, a whole number, or a percentage of full.
func cssNumber(p string, full float64) (float64, bool) {
	if pc, isPercent := strings.CutSuffix(p, "%"); isPercent {
		f, err := strconv.ParseFloat(pc, 64)
		return f * full / 100, err == nil && !math.IsNaN(f)
	}
	n, err := strconv.Atoi(p)
	return float64(n), err == nil
}
