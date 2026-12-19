package version

import (
	"fmt"
	"strconv"
	"strings"
)

type parsed struct {
	nums  [3]int
	label []string
}

func parse(v string) (parsed, error) {
	var p parsed
	core, label, hasLabel := strings.Cut(v, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return p, fmt.Errorf("%q isn't a HOPS version", v)
	}
	for i, s := range parts {
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 || s == "" || s[0] == '+' {
			return p, fmt.Errorf("%q isn't a HOPS version", v)
		}
		p.nums[i] = n
	}
	if hasLabel {
		p.label = strings.Split(label, ".")
		for _, s := range p.label {
			if s == "" {
				return p, fmt.Errorf("%q isn't a HOPS version", v)
			}
		}
	}
	return p, nil
}

func cmpInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// CompareRelease orders two versions by their release number only (major.minor.patch): a label
// ("-rc1", "-dev.…") doesn't count, so the builds of one release are the same release (owner,
// 2026-11-28: "Release number changes only"). Anything that isn't a version is an error.
func CompareRelease(a, b string) (int, error) {
	pa, err := parse(a)
	if err != nil {
		return 0, err
	}
	pb, err := parse(b)
	if err != nil {
		return 0, err
	}
	for i := 0; i < 3; i++ {
		if c := cmpInt(pa.nums[i], pb.nums[i]); c != 0 {
			return c, nil
		}
	}
	return 0, nil
}

// Release is a version's release number ("3.2.0" of "3.2.0-dev.12.0a1b2c3d"), or "" when it isn't a version.
func Release(v string) string {
	p, err := parse(v)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d.%d.%d", p.nums[0], p.nums[1], p.nums[2])
}
