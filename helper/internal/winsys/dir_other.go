//go:build !windows

package winsys

import "errors"

// Dir: there is no such folder here.
func Dir() (string, error) { return "", errors.New("this isn't Windows") }
