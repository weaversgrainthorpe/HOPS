package database

// openBackupPlain gives a backup file as a plain SQLite database that can be
// opened: the file itself for a ".db" backup. done is always safe to call.
func (bm *BackupManager) openBackupPlain(path string) (plain string, done func(), err error) {
	return path, func() {}, nil
}
