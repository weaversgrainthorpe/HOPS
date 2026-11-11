package install

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"strings"
)

// AccountFolderCommand is the helper's internal command that makes the
// HOPS actions folder, run by the install as the account (see
// Sys.AccountFolder). It is not for people; it does only what the account
// running it may do anyway.
const AccountFolderCommand = "account-folder"

// accountFolderArgs: retry names the example files to write in a folder
// that is already there (file names never hold a comma).
func accountFolderArgs(folder string, retry []string) []string {
	return []string{AccountFolderCommand, "--folder", folder, "--retry=" + strings.Join(retry, ",")}
}

// RunAccountFolder is that command: it makes the folder (see
// prepareFolder) and prints the result as JSON.
func RunAccountFolder(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("hops-helper "+AccountFolderCommand, flag.ContinueOnError)
	fs.SetOutput(stderr)
	folder := fs.String("folder", "", "")
	retryList := fs.String("retry", "", "")
	if err := fs.Parse(args); err != nil || *folder == "" || fs.NArg() > 0 {
		fmt.Fprintln(stderr, "hops-helper account-folder: needs --folder")
		return 2
	}
	var retry []string
	if *retryList != "" {
		retry = strings.Split(*retryList, ",")
	}
	fr, err := prepareFolder(runtime.GOOS, func(p string) string { return p }, *folder, retry, nil)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	json.NewEncoder(stdout).Encode(fr)
	return 0
}

// runAccountFolder runs that child and reads what it did.
func runAccountFolder(cmd *exec.Cmd) (FolderResult, error) {
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	var fr FolderResult
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(errOut.String()); msg != "" {
			return fr, fmt.Errorf("%s", msg)
		}
		return fr, err
	}
	if err := json.Unmarshal(out.Bytes(), &fr); err != nil {
		return fr, fmt.Errorf("its answer can't be read: %w", err)
	}
	return fr, nil
}
