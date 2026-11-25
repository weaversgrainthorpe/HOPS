package main

import (
	"errors"
	"fmt"
)

// serviceKeyProblem is what a Windows service's unreadable Parameters key means: nothing when the key
// isn't there (not a service HOPS installed), and a problem to show otherwise, since it might be a HOPS
// service that can't be looked at (R2: "can't look" is never "isn't there"). notExist is the
// registry's own not-found error; it is passed in so this runs, and is tested, on every system.
func serviceKeyProblem(name string, err, notExist error) string {
	if err == nil || errors.Is(err, notExist) {
		return ""
	}
	return fmt.Sprintf("Windows service %s: couldn't read its settings (%v)", name, err)
}
