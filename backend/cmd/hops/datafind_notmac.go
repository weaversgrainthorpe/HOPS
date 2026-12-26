//go:build !windows && !darwin

package main

// askMacProcess is only asked on a Mac (datafind_darwin.go): defaultDataSearch reads /proc on Linux.
func askMacProcess(int) (macProcess, bool) { return macProcess{}, false }
