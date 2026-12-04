// Package settingstest is a settings.Reader for tests of the packages that can't use the real one
// (store.LiveSettings: the store imports configdoc and discovery). It is as strict as the real one: a
// key with no definition, or read as the wrong kind, panics. Only test files import it.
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

// New is every setting at its default, then each of set (key, value pairs checked as a save is).
func New(set map[string]string) *Reader {
	r := &Reader{values: map[string]string{}, subs: map[string][]func(){}}
	for k, v := range set {
		r.Set(k, v)
	}
	return r
}

// Set stores value as a save would (checked with the setting's own check; a refused value panics,
// so a test can't run on one HOPS would never hold) and tells key's subscribers when it changed.
func (r *Reader) Set(key, value string) {
	v, err := settings.CheckValue(key, value)
	if err != nil {
		panic("settingstest: " + key + " = " + value + ": " + err.Error())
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
}

func (r *Reader) textLocked(key string) string {
	d, ok := settings.Lookup(key)
	if !ok {
		panic("settingstest: no setting " + key)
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
	if _, ok := settings.Lookup(key); !ok {
		panic("settingstest: no setting " + key)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.subs[key] = append(r.subs[key], fn)
}
