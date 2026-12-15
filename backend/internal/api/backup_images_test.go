package api

import (
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// A backup's pictures: the notice of pictures a restore couldn't find, and the attic's notices. (A backup's download and upload with its pictures, on the tables: store
// TestABackupDownloadsWithItsPicturesAndComesBackWithItsOwnTime, TestAFileThatIsntAUsableBackupIsRefusedSayingWhich; its pictures checked like uploads:
// TestABackupWithABrokenPictureIsAcceptedWithoutIt.)
// Synthetic data only.

func TestRestoreImagesAndAtticNoticeWords(t *testing.T) {
	n := backupProblemNotice(store.BackupProblem{Kind: database.ProblemRestoreImages, At: hopstime.Stamp(time.Now()),
		Reason: "After the restore, 1 picture the restored data uses couldn't be found anywhere and will show as broken: icons/x.png"})
	if n.Sticky || !strings.Contains(n.Text, "icons/x.png") {
		t.Fatalf("notice %+v", n)
	}
	ir := backupProblemNotice(store.BackupProblem{Kind: database.ProblemAtticIndexRebuilt, At: hopstime.Stamp(time.Now()), Reason: "The attic index was missing; HOPS rebuilt it"})
	if ir.Sticky || !strings.Contains(ir.Text, "rebuilt") {
		t.Fatalf("index-rebuilt notice %+v", ir)
	}
	for _, k := range []string{database.ProblemAtticBlocked, database.ProblemAtticDeleteFailed, database.ProblemAtticLarge} {
		n := backupProblemNotice(store.BackupProblem{Kind: k, At: hopstime.Stamp(time.Now()), Reason: "why it happened"})
		if !n.Sticky || !strings.Contains(strings.ToLower(n.Text), "why it happened") || strings.HasPrefix(n.Text, "A backup problem") {
			t.Errorf("%s: %+v", k, n)
		}
	}
}
