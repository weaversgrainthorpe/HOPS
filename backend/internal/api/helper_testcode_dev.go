//go:build dev

package api

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// devHelperCodeFile is the --test-helper-code-file path. This file exists
// only in `-tags dev` builds: a release binary can never mint a pairing
// code without a signed-in admin.
var devHelperCodeFile string

// SetDevHelperCodeFile makes HOPS mint one pairing code at start and write
// it to path (the e2e harness pairs the dev HOPS helper with it).
func SetDevHelperCodeFile(path string) { devHelperCodeFile = path }

// devMintHelperCode mints the test pairing code, in the tables, when asked
// to (SetStore calls it once start-up has handed them over). A failure is
// logged as an error and leaves no file, so the harness stops loudly.
func (r *Router) devMintHelperCode() {
	if devHelperCodeFile == "" {
		return
	}
	_ = os.Remove(devHelperCodeFile) // never a stale code from an earlier run
	if r.storeDB == nil {
		slog.Error("DEV BUILD: couldn't mint the test pairing code: HOPS has no tables open")
		return
	}
	code, _, err := store.MintHelperCode(context.Background(), r.storeDB, hopstime.NowMillis())
	if err != nil {
		slog.Error("DEV BUILD: couldn't mint the test pairing code", "error", err)
		return
	}
	tmp := filepath.Join(filepath.Dir(devHelperCodeFile), "."+filepath.Base(devHelperCodeFile)+".tmp")
	if err := os.WriteFile(tmp, []byte(code+"\n"), 0o600); err != nil {
		slog.Error("DEV BUILD: couldn't write the test pairing code", "path", devHelperCodeFile, "error", err)
		return
	}
	if err := os.Rename(tmp, devHelperCodeFile); err != nil {
		slog.Error("DEV BUILD: couldn't write the test pairing code", "path", devHelperCodeFile, "error", err)
		return
	}
	slog.Warn("DEV BUILD: minted a HOPS helper pairing code for the test harness (--test-helper-code-file)", "path", devHelperCodeFile)
}
