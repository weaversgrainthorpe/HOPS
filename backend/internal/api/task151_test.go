package api

import (
	"fmt"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Task 151: things found importing the big sample files.

// The rest are on the tables: import_tables_task151_test.go (phase 3.9 b12r). This one stays until a converted file's
// check refusal is worded on the tables as here (HOPS's fault, where to report, Settings › Logs).

// A refusal that remains is in plain words: for a converted file never "configdoc", "verification
// failed" or an id HOPS made up while converting.
func TestImportCheckProblemPlain(t *testing.T) {
	err := &configdoc.VerifyError{Problems: []string{`tile "Copy SSH command" ("entry-6-7"): url is "x"`}}
	got := importCheckProblem("Homelab", fmt.Errorf("wrapped: %w", err), false)
	for _, never := range []string{"configdoc", "verification failed", "entry-6-7", "url is"} {
		if strings.Contains(got, never) {
			t.Errorf("message %q shows %q", got, never)
		}
	}
	if !strings.Contains(got, "Settings › Logs") {
		t.Errorf("message %q doesn't say where the details are", got)
	}
	// A HOPS file's own ids and keys go to the log with where each is, never on screen (review 3.6c list r17,
	// R17-2), and never the "configdoc: verification failed" wrapper.
	logs := problemLog(t)
	got = importCheckProblem("X", err, true)
	if strings.Contains(got, "configdoc") || strings.Contains(got, "verification failed") {
		t.Errorf("own file: %q", got)
	}
	refusedByTheCheck(t, "own file", got, logs, `url is "x"`)
}
