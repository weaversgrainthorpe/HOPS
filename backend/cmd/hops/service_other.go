//go:build !windows

package main

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"

	"github.com/weaversgrainthorpe/HOPS/internal/selfinstall"
)

// runAsService: only Windows has a service manager HOPS must answer itself; systemd, launchd and Docker run it as any
// program.
func runAsService(func() bool) (code int, was bool) {
	keepLogSmall(os.Stderr, selfinstall.Layout{On: selfinstall.ThisSystem()}.ServiceLog())
	return 0, false
}

// keepLogSmall empties the file that a Mac's launchd has HOPS's log written in, when it has got long: nothing else does. file is "" on a
// system that keeps the log itself, and a HOPS that was started in a window doesn't write in it.
func keepLogSmall(stderr *os.File, file string) {
	if file == "" {
		return
	}
	is, err := os.Stat(file)
	if errors.Is(err, fs.ErrNotExist) { // HOPS isn't installed here
		return
	}
	its, itsErr := stderr.Stat()
	if err := errors.Join(err, itsErr); err != nil {
		slog.Warn("couldn't tell how long HOPS's log is, so it isn't emptied when it is long", "file", file, "error", err)
		return
	}
	if !os.SameFile(is, its) || is.Size() <= serviceLogMax {
		return
	}
	if err := stderr.Truncate(0); err != nil {
		slog.Warn("HOPS's log is over 5 MB and couldn't be emptied", "file", file, "error", err)
		return
	}
	slog.Info("this log was over 5 MB, so HOPS emptied it when it started", "file", file)
}
