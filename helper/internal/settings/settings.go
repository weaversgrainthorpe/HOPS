// Package settings is the HOPS helper's own settings store: the HOPS actions
// folder and the HOPS addresses (origins) it is connected to.
//
// The file is os.UserConfigDir()/hops-helper/settings.json, holding
// {instanceId, folder, connections:[{origin, tokenHash, addedAt}]}. Only the helper
// writes it, and always atomically (a temporary file, synced, then renamed
// over the old one), so a crash or a full disk never leaves half a file.
// Tokens are never stored: only their SHA-256.
package settings

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

// Connection is one Allow given to a HOPS address. Each browser that
// connects gets its own token, so one origin may have several.
type Connection struct {
	Origin    string    `json:"origin"`
	TokenHash string    `json:"tokenHash"`
	AddedAt   time.Time `json:"addedAt"`
}

type file struct {
	// InstanceID is this install's random id, made on first start and
	// written with the first save. Removing the settings (uninstall) makes
	// a new one. Hello never shows it as is: see the api package.
	InstanceID  string       `json:"instanceId"`
	Folder      string       `json:"folder"`
	Connections []Connection `json:"connections"`
}

// Store holds the settings in memory and writes every change through to the
// file before it takes effect.
type Store struct {
	path string

	mu      sync.Mutex
	s       file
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
	st, err := readFile(path)
	if err != nil {
		return nil, err
	}
	if st.s.InstanceID == "" {
		// First start (or a file from before instance ids): a new id, kept
		// in memory and written with the first save. No browser can hold a
		// token before that save (Connect saves), so nothing depends on an
		// id that a restart before it would change.
		b := make([]byte, 16)
		if _, err := rand.Read(b); err != nil {
			return nil, fmt.Errorf("making the HOPS helper's instance id: %w", err)
		}
		st.s.InstanceID = hex.EncodeToString(b)
	}
	return st, nil
}

func readFile(path string) (*Store, error) {
	st := &Store{path: path}
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading the HOPS helper settings: %w", err)
	}
	var f file
	if err := json.Unmarshal(raw, &f); err != nil {
		aside := fmt.Sprintf("%s.unreadable-%s", path, time.Now().UTC().Format("20060102T150405Z"))
		if rerr := os.Rename(path, aside); rerr != nil {
			return nil, fmt.Errorf("the HOPS helper settings %s are damaged (%v) and couldn't be moved aside: %w", path, err, rerr)
		}
		st.problem = fmt.Sprintf("The HOPS helper's settings were damaged, so it started afresh (the old file is kept as %s). "+
			"Connect again and choose the HOPS actions folder again.", filepath.Base(aside))
		return st, nil
	}
	st.s = f
	return st, nil
}

// InstanceID is this install's random id (32 hex characters).
func (st *Store) InstanceID() string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.s.InstanceID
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
	next := st.copyLocked()
	next.Folder = folder
	return st.commitLocked(next)
}

// HashToken is the stored form of a token.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Connect records an Allow for origin and returns the new token. The token
// itself is shown once, here, and never stored.
func (st *Store) Connect(origin string) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("making a token: %w", err)
	}
	token := hex.EncodeToString(b)
	st.mu.Lock()
	defer st.mu.Unlock()
	next := st.copyLocked()
	next.Connections = append(next.Connections, Connection{Origin: origin, TokenHash: HashToken(token), AddedAt: time.Now().UTC()})
	next.Connections = capPerOrigin(next.Connections, origin)
	if err := st.commitLocked(next); err != nil {
		return "", err
	}
	st.problem = "" // connected again: the reset has been dealt with
	return token, nil
}

// MaxPerOrigin is how many browsers may be connected to one HOPS address.
// Connecting one more drops the oldest, so tokens from browsers whose
// storage was cleared don't stay valid for ever.
const MaxPerOrigin = 10

// capPerOrigin keeps the newest MaxPerOrigin connections for origin.
func capPerOrigin(conns []Connection, origin string) []Connection {
	n := 0
	for _, c := range conns {
		if c.Origin == origin {
			n++
		}
	}
	out := conns[:0]
	for _, c := range conns {
		if c.Origin == origin && n > MaxPerOrigin {
			n-- // the oldest come first
			continue
		}
		out = append(out, c)
	}
	return out
}

// Valid reports whether token is a live token for origin.
func (st *Store) Valid(origin, token string) bool {
	if token == "" {
		return false
	}
	h := []byte(HashToken(token))
	st.mu.Lock()
	defer st.mu.Unlock()
	ok := false
	for _, c := range st.s.Connections {
		if c.Origin == origin && subtle.ConstantTimeCompare([]byte(c.TokenHash), h) == 1 {
			ok = true
		}
	}
	return ok
}

// HasOrigin reports whether origin has any connection.
func (st *Store) HasOrigin(origin string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, c := range st.s.Connections {
		if c.Origin == origin {
			return true
		}
	}
	return false
}

// Disconnect removes the connection for origin that token belongs to.
func (st *Store) Disconnect(origin, token string) error {
	h := HashToken(token)
	st.mu.Lock()
	defer st.mu.Unlock()
	next := st.copyLocked()
	next.Connections = next.Connections[:0]
	for _, c := range st.s.Connections {
		if c.Origin == origin && c.TokenHash == h {
			continue
		}
		next.Connections = append(next.Connections, c)
	}
	return st.commitLocked(next)
}

func (st *Store) copyLocked() file {
	c := file{InstanceID: st.s.InstanceID, Folder: st.s.Folder, Connections: make([]Connection, 0, len(st.s.Connections)+1)}
	c.Connections = append(c.Connections, st.s.Connections...)
	return c
}

// commitLocked writes next to the file atomically, then makes it current.
func (st *Store) commitLocked(next file) error {
	if next.Connections == nil {
		next.Connections = []Connection{}
	}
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
