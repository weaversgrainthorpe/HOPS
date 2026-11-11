package install

// The hops-helper group on macOS, through Directory Services (dscl and
// dseditgroup; macOS has no groupadd or getent). No build tag: the steps
// are unit-tested everywhere, with fake commands.

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// dsGroups works on macOS's local groups.
type dsGroups struct {
	Run commandRunner
}

// dsNotFound: dscl's answer for a record that isn't there.
func dsNotFound(out []byte) bool {
	return strings.Contains(string(out), "eDSRecordNotFound")
}

// lookup reads the group's id and members. A group with no
// GroupMembership has no members; any answer that can't be read is an
// error, never "no group" or "no members".
func (d dsGroups) lookup(name string) (gid int, members []string, found bool, err error) {
	out, err := d.Run("/usr/bin/dscl", ".", "-read", "/Groups/"+name, "PrimaryGroupID", "GroupMembership")
	if err != nil {
		if dsNotFound(out) {
			return 0, nil, false, nil
		}
		return 0, nil, false, fmt.Errorf("dscl . -read /Groups/%s: %w (%s)", name, err, strings.TrimSpace(string(out)))
	}
	id := ""
	for _, line := range strings.Split(string(out), "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		switch strings.TrimSpace(k) {
		case "PrimaryGroupID":
			id = strings.TrimSpace(v)
		case "GroupMembership":
			members = strings.Fields(v)
		}
	}
	if id == "" {
		return 0, nil, false, fmt.Errorf("dscl . -read /Groups/%s: no group id in its answer %q", name, strings.TrimSpace(string(out)))
	}
	gid, err = strconv.Atoi(id)
	if err != nil {
		return 0, nil, false, fmt.Errorf("dscl . -read /Groups/%s: the group id %q isn't a number", name, id)
	}
	return gid, members, true, nil
}

// create makes the group (macOS picks its id) and reads its id back.
func (d dsGroups) create(name string) (int, error) {
	if out, err := d.Run("/usr/sbin/dseditgroup", "-o", "create", "-r", "HOPS helper", name); err != nil {
		return 0, fmt.Errorf("dseditgroup: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	gid, _, found, err := d.lookup(name)
	if err == nil && !found {
		err = errors.New("it was made but can't be found")
	}
	return gid, err
}

// remove deletes the group; one that isn't there is already done.
func (d dsGroups) remove(name string) error {
	_, _, found, err := d.lookup(name)
	if err != nil || !found {
		return err
	}
	if out, err := d.Run("/usr/sbin/dseditgroup", "-o", "delete", name); err != nil {
		return fmt.Errorf("dseditgroup: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}
