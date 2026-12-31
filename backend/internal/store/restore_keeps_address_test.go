package store

import (
	"context"
	"database/sql"
	"os"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// A restore keeps the port and Listen on HOPS is using now (owner, 2026-12-26: "it stays on port its listening on"):
// the backup's own never move HOPS to an address nobody is looking at. Every other setting comes back.

func savedListenAt(t *testing.T, path string) (int, string) {
	t.Helper()
	db, err := openCopyReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	port, listen, err := SavedListen(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	return port, listen
}

func setTo(t *testing.T, db *sql.DB, key, value string) {
	t.Helper()
	if err := SetSetting(context.Background(), db, key, value); err != nil {
		t.Fatal(err)
	}
}

func TestARestoreKeepsThePortAndListenOnHOPSUsesNow(t *testing.T) {
	for _, tc := range []struct {
		name               string
		backupPort         string
		backupListen       string
		savedNow           string // saved since, waiting for a restart: not what HOPS uses
		now                ListenAt
		storedPort, stored any // as the settings row then holds them: empty for HOPS's default
	}{
		{"another port", "9000", settings.ListenLocal, "9500", ListenAt{Port: 8123, Listen: settings.ListenAll}, int64(8123), nil},
		{"HOPS's default port", "9000", settings.ListenAll, "", ListenAt{Port: 8080, Listen: settings.ListenAll}, nil, nil},
		{"this computer only", "8080", settings.ListenAll, "", ListenAt{Port: 8080, Listen: settings.ListenLocal}, nil, settings.ListenLocal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newBackupFixture(t)
			ctx := context.Background()
			setTo(t, f.db, settings.KeyServerPort, tc.backupPort)
			setTo(t, f.db, settings.KeyServerListen, tc.backupListen)
			setTo(t, f.db, settings.KeyLogLevel, "debug")
			b := f.make(t, BackupByYou)
			setTo(t, f.db, settings.KeyLogLevel, "error")
			if tc.savedNow != "" {
				setTo(t, f.db, settings.KeyServerPort, tc.savedNow)
			}
			f.s.SetListensAt(func() ListenAt { return tc.now })

			if _, err := f.s.StageRestore(ctx, b.FileName, newHash); err != nil {
				t.Fatalf("StageRestore: %v", err)
			}
			// The "HOPS is updating" page reads the staged file, so it too answers where HOPS is now.
			if p, l := savedListenAt(t, f.s.PendingRestorePath()); p != tc.now.Port || l != tc.now.Listen {
				t.Fatalf("the staged restore listens at %d %s, want %+v", p, l, tc.now)
			}
			if applied, err := ApplyRestore(ctx, f.stopped(), "3.2.0", unreached); err != nil || !applied.Applied() {
				t.Fatalf("ApplyRestore: %+v, %v", applied, err)
			}
			if p, l := savedListenAt(t, LiveDBPath(f.dir)); p != tc.now.Port || l != tc.now.Listen {
				t.Fatalf("the restored HOPS listens at %d %s, want %+v", p, l, tc.now)
			}
			live := openLiveDB(t, f.dir)
			if got := storedSetting(t, live, "server_port"); got != tc.storedPort {
				t.Errorf("server_port is stored as %v, want %v", got, tc.storedPort)
			}
			if got := storedSetting(t, live, "server_listen"); got != tc.stored {
				t.Errorf("server_listen is stored as %v, want %v", got, tc.stored)
			}
			if got := storedSetting(t, live, "log_level"); got != "debug" {
				t.Errorf("the backup's other settings come back: log_level is %v, want debug", got)
			}
		})
	}
}

func TestARestoreOfAnOldBackupKeepsThePortAndListenOnHOPSUsesNow(t *testing.T) {
	for _, now := range []ListenAt{{Port: 18307, Listen: settings.ListenLocal}, {Port: 8080, Listen: settings.ListenAll}, {Port: 18307, Listen: settings.ListenAll}} {
		for _, version := range []string{"v2.2.1", "v3.0.1", "v3.1.0"} {
			f := newBackupFixture(t)
			ctx := context.Background()
			in := oldInstall(t, version, "configdoc/testdata/v3_showcase_export.json")
			mustExec(t, in.db, `INSERT OR REPLACE INTO app_settings (key, value) VALUES ('server.port', '9000')`)
			_ = in.db.Close()
			file, err := os.Open(in.path("hops.db"))
			if err != nil {
				t.Fatal(err)
			}
			added, err := f.s.AddFromFile(ctx, file, testLimits)
			_ = file.Close()
			if err != nil {
				t.Fatalf("%s: AddFromFile: %v", version, err)
			}
			f.s.SetListensAt(func() ListenAt { return now })
			if _, err := f.s.StageRestore(ctx, added.Backup.FileName, newHash); err != nil {
				t.Fatalf("%s: StageRestore: %v", version, err)
			}
			if p, l := savedListenAt(t, f.s.PendingRestorePath()); p != now.Port || l != now.Listen {
				t.Errorf("%s: the staged restore listens at %d %s, want %+v", version, p, l, now)
			}
			applied, err := ApplyRestore(ctx, f.stopped(), "3.2.0", unreached)
			if err != nil || !applied.Applied() {
				t.Fatalf("%s: ApplyRestore: %+v, %v", version, applied, err)
			}
			wantConverted(t, f.dir)
			if p, l := savedListenAt(t, LiveDBPath(f.dir)); p != now.Port || l != now.Listen {
				t.Errorf("%s: the restored HOPS listens at %d %s, want %+v", version, p, l, now)
			}
		}
	}
}

// Without the running HOPS to ask (the store's own tests), it is what today's settings say.
func TestARestoreKeepsTodaysSavedPortWhenNothingSaysWhereHOPSListens(t *testing.T) {
	f := newBackupFixture(t)
	setTo(t, f.db, settings.KeyServerPort, "9000")
	b := f.make(t, BackupByYou)
	setTo(t, f.db, settings.KeyServerPort, "9500")
	if _, err := f.s.StageRestore(context.Background(), b.FileName, newHash); err != nil {
		t.Fatalf("StageRestore: %v", err)
	}
	if p, l := savedListenAt(t, f.s.PendingRestorePath()); p != 9500 || l != settings.ListenAll {
		t.Fatalf("the staged restore listens at %d %s, want 9500 all", p, l)
	}
}
