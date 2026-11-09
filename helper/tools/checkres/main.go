// Command checkres checks a Windows HOPS helper download carries what
// go-winres was asked to put in it: the HOPS icon at every size and this
// version's information. helper/scripts/build-release.sh runs it on each
// Windows build, so a release can't ship without them by accident.
//
// Usage: go run ./checkres <exe> <version>
package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

// iconSizes are the sizes the icon must have (scripts/build-icons.sh).
var iconSizes = []int{16, 24, 32, 48, 64, 256}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: checkres <exe> <version>")
		os.Exit(2)
	}
	f, err := os.Open(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "✗", err)
		os.Exit(1)
	}
	defer f.Close()
	rs, err := winres.LoadFromEXE(f)
	if err == nil {
		err = check(rs, os.Args[2])
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "✗ %s: %v\n", os.Args[1], err)
		os.Exit(1)
	}
	fmt.Printf("  %s: icon %v px, version %s\n", os.Args[1], iconSizes, os.Args[2])
}

// check reports what rs lacks: the APP icon at every size in iconSizes, and
// version information whose FileVersion and ProductVersion are ver (the
// numeric fields its X.Y.Z part).
func check(rs *winres.ResourceSet, ver string) error {
	icon, err := rs.GetIcon(winres.Name("APP"))
	if err != nil || icon == nil {
		return fmt.Errorf("no icon (APP): %v", err)
	}
	var ico bytes.Buffer
	if err := icon.SaveICO(&ico); err != nil {
		return fmt.Errorf("reading the icon: %w", err)
	}
	have, err := icoSizes(ico.Bytes())
	if err != nil {
		return err
	}
	for _, s := range iconSizes {
		if !slices.Contains(have, s) {
			return fmt.Errorf("the icon has sizes %v, not %d", have, s)
		}
	}

	var data []byte
	rs.WalkType(winres.RT_VERSION, func(_ winres.Identifier, _ uint16, d []byte) bool {
		data = d
		return false
	})
	if data == nil {
		return errors.New("no version information")
	}
	vi, err := version.FromBytes(data)
	if err != nil {
		return fmt.Errorf("reading the version information: %w", err)
	}
	want := numeric(ver)
	if vi.FileVersion != want || vi.ProductVersion != want {
		return fmt.Errorf("version numbers %v / %v, want %v for %s", vi.FileVersion, vi.ProductVersion, want, ver)
	}
	js, err := vi.MarshalJSON()
	if err != nil {
		return err
	}
	var doc struct {
		Info map[string]map[string]string `json:"info"`
	}
	if err := json.Unmarshal(js, &doc); err != nil {
		return err
	}
	if len(doc.Info) == 0 {
		return errors.New("no version strings")
	}
	for lang, kv := range doc.Info {
		if kv["FileVersion"] != ver || kv["ProductVersion"] != ver {
			return fmt.Errorf("version strings (%s) are %q / %q, want %s", lang, kv["FileVersion"], kv["ProductVersion"], ver)
		}
	}
	return nil
}

// numeric is ver's X.Y.Z as the four version numbers (the fourth 0).
func numeric(ver string) [4]uint16 {
	var v [4]uint16
	core, _, _ := strings.Cut(ver, "-")
	for i, p := range strings.SplitN(core, ".", 4) {
		n, _ := strconv.Atoi(p)
		v[i] = uint16(n)
	}
	return v
}

// icoSizes lists the image sizes in an .ico file.
func icoSizes(b []byte) ([]int, error) {
	if len(b) < 6 || binary.LittleEndian.Uint16(b[2:]) != 1 {
		return nil, errors.New("the icon isn't a valid .ico")
	}
	n := int(binary.LittleEndian.Uint16(b[4:]))
	if len(b) < 6+16*n {
		return nil, errors.New("the icon's directory is cut short")
	}
	var sizes []int
	for i := 0; i < n; i++ {
		w := int(b[6+16*i])
		if w == 0 {
			w = 256
		}
		sizes = append(sizes, w)
	}
	return sizes, nil
}
