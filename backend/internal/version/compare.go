package version

import (
	"fmt"
	"strconv"
	"strings"
)

// Compare orders two HOPS versions ("3.2.1", "3.2.0-rc1",
// "3.2.0-dev.124.0a1b2c3d"): -1 when a is older than b, 0 when they are the
// same, 1 when a is newer. A version with a label ("-rc1", "-dev.…") comes
// before the same version without one; labels are compared part by part
// (split at each dot), numbers as numbers, words as text, a number before a
// word, and a shorter label first when the rest is the same (as semantic
// versioning orders them). Anything that isn't a version is an error.
func Compare(a, b string) (int, error) {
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
	switch {
	case len(pa.label) == 0 && len(pb.label) == 0:
		return 0, nil
	case len(pa.label) == 0:
		return 1, nil
	case len(pb.label) == 0:
		return -1, nil
	}
	for i := 0; i < len(pa.label) && i < len(pb.label); i++ {
		if c := cmpPart(pa.label[i], pb.label[i]); c != 0 {
			return c, nil
		}
	}
	return cmpInt(len(pa.label), len(pb.label)), nil
}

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

// cmpPart orders two label parts: numbers by value, before any word; words as text.
func cmpPart(a, b string) int {
	na, errA := strconv.Atoi(a)
	nb, errB := strconv.Atoi(b)
	switch {
	case errA == nil && errB == nil:
		return cmpInt(na, nb)
	case errA == nil:
		return -1
	case errB == nil:
		return 1
	}
	return strings.Compare(a, b)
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
