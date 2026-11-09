package instance

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Info is what a running helper says about itself, in a run file next to
// its lock: which process it is (so an upgrade or uninstall can stop it),
// the port it answers on and its version (so the installer can check that
// the copy it started is the one answering). The file is trusted only while
// the lock is held; the helper removes it when it quits.
type Info struct {
	PID     int    `json:"pid"`
	Port    int    `json:"port"`
	Version string `json:"version"`
}

// WriteInfo writes in to path atomically (a temp file, then a rename).
func WriteInfo(path string, in Info) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".helper.run-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

// ReadInfo reads the run file at path. A missing file is an os.IsNotExist
// error; a damaged one is an error that says so.
func ReadInfo(path string) (Info, error) {
	var in Info
	b, err := os.ReadFile(path)
	if err != nil {
		return in, err
	}
	if err := json.Unmarshal(b, &in); err != nil || in.PID <= 0 {
		return Info{}, fmt.Errorf("the helper's run file %s is damaged", path)
	}
	return in, nil
}

// Held reports whether some process holds the lock at path. It takes the
// lock for a moment to find out, and gives it straight back.
func Held(path string) (bool, error) {
	l, err := Acquire(path)
	if errors.Is(err, ErrRunning) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return false, l.Release()
}
