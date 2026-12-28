package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// unpackBackupCommand is `hops unpack-backup <file.db.gz>` (Task 187): backups
// are stored compressed, so putting one back by hand (when HOPS can't start,
// or to go back to an older HOPS) needs it unpacked first, on any computer,
// with nothing else to install.
const unpackBackupCommand = hopsfind.UnpackBackupCommand

// runUnpackBackup unpacks the one backup named in args beside it, as
// "unpacked-<its name>.db" (a name the backups list ignores). It returns
// the process exit code.
func runUnpackBackup(args []string, stdout, stderr io.Writer) int {
	return unpackBackup(args, stdout, stderr, programTyped(hopsfind.Default().Exe), defaultAccountOps())
}

// unpackBackup does it. program is this program, and acct who runs it, for the line that they type next.
func unpackBackup(args []string, stdout, stderr io.Writer, program string, acct accountOps) int {
	if len(args) != 1 {
		fmt.Fprintf(stderr, "Usage: hops %s <backup file ending in .db.gz>\n", unpackBackupCommand)
		return 2
	}
	out, err := store.UnpackBackupFile(args[0], func(path string) error {
		return store.CheckBackupFile(context.Background(), path)
	})
	if err != nil {
		var ue *store.UnpackError
		if asUnpack(err, &ue) {
			fmt.Fprintf(stderr, "Couldn't unpack %s: the file is damaged (%v). Nothing was changed; try another backup.\n", args[0], ue.Err)
			return 1
		}
		fmt.Fprintf(stderr, "Couldn't unpack %s: %v\n", args[0], err)
		return 1
	}
	fmt.Fprintf(stdout, "Unpacked it to %s.\nTo use it, stop HOPS and move it into the data folder as hops.db. It holds no admin password. When it is in place, type this to get a temporary one:\n  %s\n", out, acct.again(program))
	return 0
}

// asUnpack is errors.As for a damaged compressed backup.
func asUnpack(err error, target **store.UnpackError) bool { return errors.As(err, target) }
