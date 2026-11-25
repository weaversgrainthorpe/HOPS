// Package settings is the HOPS helper's own settings store: the HOPS it is
// linked to (its address, this helper's id and secret) and the HOPS actions
// folder.
//
// The file holds {hops, helperId, secret, folder}. The installed service
// names it with "run --settings" (Linux /etc/hops-helper/settings.json,
// Windows %ProgramData%\HOPS helper\settings.json): the install writes it
// as the administrator and the service only reads it. Without that flag
// it is os.UserConfigDir()/hops-helper/settings.json. Only the helper writes it (mode 0600),
// always atomically (a temporary file, synced, then renamed over the old
// one), so a crash or a full disk never leaves half a file. Nobody is ever
// asked to edit it: the install line sets it.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/utcstamp"
)

// Settings is what the helper keeps.
type Settings struct {
	HOPS     string `json:"hops"`     // HOPS's address for helpers, e.g. http://hops.example.lan:8080
	HelperID string `json:"helperId"` // this helper's id on that HOPS
	Secret   string `json:"secret"`   // this helper's secret; HOPS keeps only its hash
	Folder   string `json:"folder"`   // the HOPS actions folder
}

// Store holds the settings in memory and writes every change through to the
// file before it takes effect.
type Store struct {
	path string

	mu      sync.Mutex
	s       Settings
	problem string
}

// DefaultPath is os.UserConfigDir()/hops-helper/settings.json.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("finding the settings folder: %w", err)
	}
	return filepath.Join(dir, "hops-helper", "settings.json"), nil
}

// Open reads the settings at path. A missing file is a first start: empty
// settings, nothing written yet. A file that isn't valid settings is moved
// aside to path.unreadable-<time> (never silently overwritten or used) and
// the store starts empty, with Problem saying so. A file that can't be read
// at all is an error.
func Open(path string) (*Store, error) {
	st := &Store{path: path}
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading the HOPS helper settings: %w", err)
	}
	var f Settings
	if err := json.Unmarshal(raw, &f); err != nil {
		aside := fmt.Sprintf("%s.unreadable-%s", path, utcstamp.Compact(time.Now()))
		if rerr := os.Rename(path, aside); rerr != nil {
			return nil, fmt.Errorf("the HOPS helper settings %s are damaged (%v) and couldn't be moved aside: %w", path, err, rerr)
		}
		st.problem = fmt.Sprintf("The HOPS helper's settings were damaged, so it started afresh (the old file is kept as %s). "+
			"Run the install line from HOPS again (Settings › HOPS helpers › Add a computer) to link it.", filepath.Base(aside))
		return st, nil
	}
	st.s = f
	return st, nil
}

// Path is where the settings live.
func (st *Store) Path() string { return st.path }

// Problem is a message for the user if the settings had to be reset at
// start-up, else "".
func (st *Store) Problem() string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.problem
}

// Folder is the HOPS actions folder, or "" if none is set.
func (st *Store) Folder() string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.s.Folder
}

// SetFolder sets the HOPS actions folder. If the write fails, nothing
// changes. The helper's own settings folder (or one inside it) is refused
// with ErrOwnFolder.
func (st *Store) SetFolder(folder string) error {
	if PathWithin(runtime.GOOS, folder, st.Dir()) {
		return ErrOwnFolder
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	next := st.s
	next.Folder = folder
	return st.commitLocked(next)
}

// Get is a copy of the settings.
func (st *Store) Get() Settings {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.s
}

// Linked reports whether the helper has a HOPS address, id and secret.
func (st *Store) Linked() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.s.HOPS != "" && st.s.HelperID != "" && st.s.Secret != ""
}

// SetLink records the HOPS this helper is paired with. If the write fails,
// nothing changes.
func (st *Store) SetLink(hops, id, secret string) error {
	if hops == "" || id == "" || secret == "" {
		return errors.New("a link needs the HOPS address, the helper id and its secret")
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	next := st.s
	next.HOPS, next.HelperID, next.Secret = hops, id, secret
	if err := st.commitLocked(next); err != nil {
		return err
	}
	st.problem = "" // linked again: the reset has been dealt with
	return nil
}

// commitLocked writes next to the file atomically, then makes it current.
func (st *Store) commitLocked(next Settings) error {
	raw, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	if err := writeAtomic(st.path, append(raw, '\n')); err != nil {
		return fmt.Errorf("saving the HOPS helper settings: %w", err)
	}
	st.s = next
	return nil
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".settings-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			tmp.Close()
			os.Remove(name)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, path); err != nil {
		return err
	}
	ok = true
	if d, err := os.Open(dir); err == nil { // make the rename durable where the OS allows
		d.Sync()
		d.Close()
	}
	return nil
}
