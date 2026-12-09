package settings

import (
	"strings"
	"testing"
)

// Task 187 review F8: Number of backups kept explains the pin rule in the
// approved words, never the old "every kind together" rule. The words are the
// owner's of 2026-12-09 ("yes please use"; TestSettingsTextsOf20261209 has them whole).
func TestBackupCountSaysThePinRule(t *testing.T) {
	var d string
	for _, def := range Definitions {
		if def.Key == KeyBackupCount {
			d = def.Description
		}
	}
	if !strings.Contains(d, "How many backups HOPS keeps, not counting pinned ones.") {
		t.Errorf("description doesn't say the rule: %q", d)
	}
	for _, old := range []string{"every kind together", "kept until you delete it\"", "before an upgrade", "oldest automatic"} {
		if strings.Contains(d, old) {
			t.Errorf("description still says %q: %q", old, d)
		}
	}
}
