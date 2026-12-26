// Package settingstest is a settings.Reader for tests of the packages that can't use the real one
// (store.LiveSettings: the store imports configdoc and discovery). It is as strict as the real one: a
// key that isn't a setting with a value of its own (no such setting, one of the three lists, syslog's old
// On/Off), or one read as the wrong kind, panics; and only a setting with a value or a list can be
// followed. Only test files import it.
package settingstest

import (
	"strconv"
	"sync"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Reader is every setting at its default, plus what the test set.
type Reader struct {
	mu     sync.Mutex
	values map[string]string
	subs   map[string][]func()
}

// New is every setting at its default.
func New() *Reader {
	return &Reader{values: map[string]string{}, subs: map[string][]func(){}}
}

// Set stores value as a save would (checked with the setting's own check, so a test can't run on a
// value HOPS would never hold) and tells key's subscribers when it changed.
func (r *Reader) Set(key, value string) error {
	v, err := settings.CheckValue(key, value)
	if err != nil {
		return err
	}
	r.mu.Lock()
	changed := r.textLocked(key) != v
	r.values[key] = v
	subs := append([]func(){}, r.subs[key]...)
	r.mu.Unlock()
	if changed {
		for _, fn := range subs {
			fn()
		}
	}
	return nil
}

func (r *Reader) textLocked(key string) string {
	d, ok := settings.Lookup(key)
	if !ok {
		panic("settingstest: no setting " + key)
	}
	if !settings.HasValue(key) {
		panic("settingstest: setting " + key + " has no value of its own to read (a list, or syslog's old On/Off)")
	}
	if v, ok := r.values[key]; ok {
		return v
	}
	return d.Default
}

func (r *Reader) Text(key string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.textLocked(key)
}

func (r *Reader) Int(key string) int {
	n, err := strconv.Atoi(r.Text(key))
	if err != nil {
		panic("settingstest: setting " + key + " is not a number")
	}
	return n
}

func (r *Reader) Bool(key string) bool {
	v := r.Text(key)
	if v != "true" && v != "false" {
		panic("settingstest: setting " + key + " is not a yes/no setting")
	}
	return v == "true"
}

func (r *Reader) Subscribe(key string, fn func()) {
	if !settings.HasValue(key) && !settings.IsList(key) {
		panic("settingstest: setting " + key + " can't be followed: it is neither a setting with a value nor a list")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.subs[key] = append(r.subs[key], fn)
}
