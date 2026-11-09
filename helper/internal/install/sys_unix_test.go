//go:build !windows

package install

import (
	"reflect"
	"testing"
)

// The folder step runs as the account: its ids and groups, its HOME, from
// /, with the installed program.
func TestAccountCommandDropsToTheAccount(t *testing.T) {
	a := Account{Name: "jo", UID: 1000, GID: 1000, Home: "/home/jo"}
	cmd := accountCommand("/usr/local/bin/hops-helper", a, []uint32{1000, 27}, "/home/jo/HOPS actions", true)
	c := cmd.SysProcAttr.Credential
	if c == nil || c.Uid != 1000 || c.Gid != 1000 || !reflect.DeepEqual(c.Groups, []uint32{1000, 27}) || c.NoSetGroups {
		t.Errorf("credential %+v", c)
	}
	if cmd.Path != "/usr/local/bin/hops-helper" || cmd.Dir != "/" ||
		!reflect.DeepEqual(cmd.Args[1:], []string{"account-folder", "--folder", "/home/jo/HOPS actions", "--example=true"}) {
		t.Errorf("command %s %q in %s", cmd.Path, cmd.Args, cmd.Dir)
	}
	if !reflect.DeepEqual(cmd.Env, []string{"HOME=/home/jo", "USER=jo", "LOGNAME=jo", "PATH=/usr/bin:/bin"}) {
		t.Errorf("env %q", cmd.Env)
	}
}

// N4: the child has a session of its own and no controlling terminal.
func TestAccountCommandHasNoTerminal(t *testing.T) {
	cmd := accountCommand("/usr/local/bin/hops-helper", Account{Name: "jo", UID: 1000, GID: 1000, Home: "/home/jo"}, nil, "/x", false)
	if !cmd.SysProcAttr.Setsid || cmd.SysProcAttr.Setctty || cmd.Stdin != nil {
		t.Errorf("setsid %v setctty %v stdin %v", cmd.SysProcAttr.Setsid, cmd.SysProcAttr.Setctty, cmd.Stdin)
	}
}
