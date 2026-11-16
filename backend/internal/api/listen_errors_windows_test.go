//go:build windows

package api

import (
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestListenProblemWindowsWords(t *testing.T) {
	if got := ListenProblem(8080, windows.WSAEADDRINUSE); !strings.Contains(got, "already used by another program") {
		t.Fatal(got)
	}
	if got := ListenProblem(50000, windows.WSAEACCES); !strings.Contains(got, "Windows doesn't let HOPS use port 50000") {
		t.Fatal(got)
	}
}
