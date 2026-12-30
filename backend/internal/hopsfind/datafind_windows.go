//go:build windows

package hopsfind

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// dontWait is for the pipes of other systems: Windows has none in its folders.
const dontWait = 0

// Default looks next to this program, then at Windows services
// installed with NSSM that run a HOPS program. Only Installs looks at
// running programs, and at every service (Running and Jobs).
func Default() Search {
	s := Search{SelfPID: os.Getpid(), Services: nssmServices, Running: runningPrograms, Jobs: startedByWindows}
	if exe, err := os.Executable(); err == nil {
		s.Exe = exe
	}
	return s
}

// nssmServices lists the services whose NSSM Parameters\Application is a
// HOPS program, with their AppParameters and AppDirectory, and a line for
// each HOPS service it could not read fully. A service with no Parameters key
// is not an NSSM service and is skipped; one whose key is there but cannot be
// opened is said (serviceKeyProblem).
func nssmServices() ([]ServiceCommand, []string, error) {
	root, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services`, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	names, err := root.ReadSubKeyNames(-1)
	if err != nil {
		return nil, nil, err
	}
	var out []ServiceCommand
	var problems []string
	for _, name := range names {
		k, err := registry.OpenKey(root, name+`\Parameters`, registry.QUERY_VALUE)
		if err != nil {
			if p := serviceKeyProblem(name, err, registry.ErrNotExist); p != "" {
				problems = append(problems, p)
			}
			continue
		}
		app, err := regString(k, "Application")
		if err != nil || !isHOPSProgram(app) || !strings.HasSuffix(strings.ToLower(app), ".exe") {
			k.Close()
			continue
		}
		params, perr := regString(k, "AppParameters")
		dir, derr := regString(k, "AppDirectory")
		k.Close()
		if perr != nil && perr != registry.ErrNotExist {
			problems = append(problems, Textf("Windows service %s: couldn't read AppParameters (%v)", name, perr))
		}
		if derr != nil || !filepath.IsAbs(dir) {
			if derr != nil && derr != registry.ErrNotExist {
				problems = append(problems, Textf("Windows service %s: couldn't read AppDirectory (%v)", name, derr))
			}
			dir = ""
		}
		out = append(out, nssmCommand(name, app, params, dir))
	}
	return out, problems, nil
}

// regString reads a string value, expanding %VARIABLES% in a REG_EXPAND_SZ.
func regString(k registry.Key, name string) (string, error) {
	v, typ, err := k.GetStringValue(name)
	if err != nil {
		return "", err
	}
	if typ == registry.EXPAND_SZ {
		return registry.ExpandString(v)
	}
	return v, nil
}
