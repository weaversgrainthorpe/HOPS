package configdoc

import (
	"bytes"
	"strconv"
	"strings"
)

// loggedFailure is the technical words of the last failure logged in logs (captureLogs): a failed migration says them
// in HOPS's log only, where it fails (review R24-7: MigrationResult carries no Detail; owner, 2026-12-08: "failure
// technical details should go").
func loggedFailure(logs *bytes.Buffer) string {
	lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := lines[i]
		if !strings.Contains(l, "level=ERROR") {
			continue
		}
		at := strings.Index(l, " detail=")
		if at < 0 {
			continue
		}
		v := l[at+len(" detail="):]
		if strings.HasPrefix(v, `"`) {
			if q, err := strconv.QuotedPrefix(v); err == nil {
				if s, err := strconv.Unquote(q); err == nil {
					return s
				}
			}
		}
		if sp := strings.IndexByte(v, ' '); sp >= 0 {
			v = v[:sp]
		}
		return v
	}
	return ""
}
