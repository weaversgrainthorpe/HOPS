package helpers

import "errors"

// Conveniences only tests use, over the paths HOPS itself takes.

// Code returns err's code when it is an *Error, else "".
func Code(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}
