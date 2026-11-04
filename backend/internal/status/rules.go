package status

import (
	"strconv"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// maxMatchBody caps how much of a page is read for the must-contain rule
// (exactly 256 KB), so a huge page can't cost memory on a small host.
const maxMatchBody = 256 << 10

// judgeRules maps an HTTP status code to a check outcome. With no custom list
// it is judgeHTTP unchanged. With a list, a code is up only if listed (even
// 401/403); an unlisted one is an error for 4xx and down otherwise.
func judgeRules(code int, upCodes []configdoc.CodeRange) (status, detail string) {
	if len(upCodes) == 0 {
		return judgeHTTP(code)
	}
	for _, r := range upCodes {
		if code >= r.Lo && code <= r.Hi {
			return "up", ""
		}
	}
	detail = "unexpected answer " + strconv.Itoa(code)
	if code >= 400 && code < 500 {
		return "error", detail
	}
	return "down", detail
}

// containsFold reports whether body contains want, ignoring case and any
// invalid UTF-8 bytes.
func containsFold(body []byte, want string) bool {
	return strings.Contains(
		strings.ToLower(strings.ToValidUTF8(string(body), "")),
		strings.ToLower(want))
}
