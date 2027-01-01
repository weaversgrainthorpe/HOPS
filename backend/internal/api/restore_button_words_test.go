package api

import (
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Review 3.6c list r7, R7-7: the Restore button on a backup's row on Settings › Backups shows only its icon, so every
// instruction to restore names it the way HOPS names the pencil: by its look, with its name in brackets.
func TestRestoreInstructionsNameTheRestoreButton(t *testing.T) {
	for name, text := range map[string]string{
		"the damaged-database notice":   damagedNoticeText("1 Dec 2026, 06:00"),
		"dashboards that can't be read": damagedReadText,
		"a manual backup's refusal":     damagedBackupText(),
		"Clean up now's held answer":    cleanupHeldText(nil),
		"a backup refused, its notice":  backupProblemNotice(store.BackupProblem{Kind: dbcheck.ProblemBackupRefused, Trigger: "startup", At: hopstime.Stamp(time.Unix(1, 0)), Reason: "part of the file can't be read"}).Text,
	} {
		if !strings.Contains(text, "click the circular-arrow button (Restore) on ") || strings.Contains(text, "click Restore") {
			t.Errorf("%s: %q", name, text)
		}
	}
}
