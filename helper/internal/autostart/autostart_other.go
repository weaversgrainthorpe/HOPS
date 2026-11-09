//go:build !linux && !windows

package autostart

import "errors"

var errUnsupported = errors.New("starting the HOPS helper at login isn't available on this system yet")

func Enable(exe string) error { return errUnsupported }
func Disable() error          { return errUnsupported }
func Start(exe string) error  { return errUnsupported }
func LogHint() string         { return "the helper's output" }
