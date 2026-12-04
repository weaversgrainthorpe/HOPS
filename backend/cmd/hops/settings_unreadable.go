package main

import (
	"path/filepath"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// settingsUnreadableAtStart is the can't-start page for a settings row HOPS couldn't read (the why is the
// signed-in admin's alone). Its steps are the one by-hand restore HOPS documents for a database that can't
// be used: a backup is a compressed file with no admin password in it, so it is unpacked with
// `hops unpack-backup`, moved in as hops.db, and given a password with `hops reset-password`. hops.db is
// kept first: only its settings couldn't be read, and everything else is still in it. program is the HOPS
// program's own path ("" when it can't be told: the steps then say "hops").
func settingsUnreadableAtStart(dataDir, program string) *database.UnsafeStartError {
	if program == "" {
		program = "hops"
	}
	db := filepath.Join(dataDir, "hops.db")
	backups := filepath.Join(dataDir, "backups")
	return &database.UnsafeStartError{
		Msg:   "HOPS couldn't read its settings from its database, so it has not started",
		Lead:  "HOPS couldn't read its settings from its database, so it has not started: running on its defaults would ignore the port, the sign-in limits and everything else you set. HOPS's log says what couldn't be read.",
		Files: []string{db},
		Steps: []string{
			"1. Restart HOPS the way you installed it (for a service on Linux: sudo systemctl restart hops). A database that was busy for a moment reads fine at the next start.",
			"2. If this page comes back, put back a backup by hand. First stop HOPS, and copy " + db + " somewhere safe: your dashboards and pictures are still in it.",
			"3. On the computer that runs HOPS, open a terminal (on Windows: PowerShell) and unpack the newest backup, the newest file ending in .db.gz in " + backups + ": run " + program + " " + unpackBackupCommand + " followed by that file's full name. It writes a file beside it with the same name, starting unpacked- and ending in .db, and changes nothing else.",
			"4. In " + dataDir + ", move hops.db somewhere else, with hops.db-wal and hops.db-shm if they are there. Then move the unpacked file into " + dataDir + " and rename it hops.db.",
			"5. A backup holds no admin password. In the same terminal, run " + program + " " + resetPasswordCommand + " and note the user name and the temporary password it prints.",
			"6. Start HOPS and sign in with them. HOPS asks you to choose a new password.",
		},
	}
}
