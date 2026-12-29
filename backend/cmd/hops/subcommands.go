package main

import (
	"fmt"
	"io"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/licences"
	"github.com/weaversgrainthorpe/HOPS/internal/selfinstall"
	"github.com/weaversgrainthorpe/HOPS/internal/version"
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
	// The licences of what HOPS is built from, as About's download has them. It needs no data folder.
	hopsfind.LicencesCommand: func(_ string, _ []string, stdout, stderr io.Writer) int {
		if _, err := io.WriteString(stdout, licences.Text(version.String())); err != nil {
			fmt.Fprintf(stderr, "Couldn't print all of the licences: %v\n", err)
			return 1
		}
		return 0
	},
}
