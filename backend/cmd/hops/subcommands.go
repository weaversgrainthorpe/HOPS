package main

import (
	"io"

	"github.com/weaversgrainthorpe/HOPS/internal/selfinstall"
)

// subcommands are HOPS's own commands, each by the word after `hops` (and after --data, whose folder is dataDir: "" when
// it isn't given). args are what follows the word; the answer is the exit code. Each does its one job and ends.
var subcommands = map[string]func(dataDir string, args []string, stdout, stderr io.Writer) int{
	resetPasswordCommand: runResetPassword,
	// A compressed backup, unpacked beside it (Task 187).
	unpackBackupCommand: func(_ string, args []string, stdout, stderr io.Writer) int {
		return runUnpackBackup(args, stdout, stderr)
	},
	selfinstall.InstallCommand: func(_ string, args []string, stdout, stderr io.Writer) int {
		return thisInstaller().install(args, stdout, stderr)
	},
}
