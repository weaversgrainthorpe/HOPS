package api

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Task 30 fix round 1 (C1): a message that sends the user to Settings › Logs
// must have the matching log line. A writeJSONError / plainText / newAPIError
// literal naming Settings › Logs needs a slog or logRaw call in the 6 lines
// above it; plainFailure* text is logged by the caller (writePlainError*,
// plainAPIError or an slog just above, checked the same way).
func TestSeeLogsMessagesAreLogged(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	literal := regexp.MustCompile(`(writeJSONError|plainText|newAPIError|refuse)\(.*(Settings › Logs|plainFailure)`)
	logged := regexp.MustCompile(`slog\.(Error|Warn|Info)|logRaw\(`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "plain_error.go" {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(string(b), "\n")
		for i, l := range lines {
			if !literal.MatchString(l) {
				continue
			}
			ok := false
			for j := i - 1; j >= 0 && j >= i-6; j-- {
				if logged.MatchString(lines[j]) {
					ok = true
					break
				}
			}
			if !ok {
				t.Errorf("%s:%d sends the user to Settings › Logs but logs nothing just before: %s", f, i+1, strings.TrimSpace(l))
			}
		}
	}
}
