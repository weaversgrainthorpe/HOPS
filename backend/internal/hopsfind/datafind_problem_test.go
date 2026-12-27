package hopsfind

import (
	"errors"
	"strings"
	"testing"
)

func TestServiceKeyProblem(t *testing.T) {
	notExist := errors.New("the system cannot find the file specified")
	if p := serviceKeyProblem("Spooler", notExist, notExist); p != "" {
		t.Errorf("a service with no Parameters key: %q, want nothing", p)
	}
	if p := serviceKeyProblem("hops", errors.New("Access is denied."), notExist); !strings.Contains(p, "couldn't read its settings (Access is denied.)") {
		t.Errorf("an unreadable key: %q, want it said", p)
	}
}
