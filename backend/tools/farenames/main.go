// Command farenames writes the Font Awesome rename list the importers use (Task 144): the v4 and v5
// icon names that Font Awesome 6 renamed, from Font Awesome Free's own metadata, so an old name in a
// Homer or Dashy file ("fa-file-alt", "fa fa-tachometer") is read as its v6 name. It runs by hand
// when the Font Awesome sets are updated; nothing here is in the product.
//
//	go run ./tools/farenames -meta <fontawesome-free>/metadata > internal/converters/fa_renames.tsv
//
// <fontawesome-free> is the unpacked @fortawesome/fontawesome-free npm package of the same Font
// Awesome version as the @iconify-json/fa6-* sets (npm pack @fortawesome/fontawesome-free@6.7.2).
// Its metadata/shims.yml gives the v4 names (with the style when it isn't solid), and the
// aliases.names of metadata/icons.yml give the v5 names.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"gopkg.in/yaml.v3"
)

func main() {
	meta := flag.String("meta", "", "the metadata folder of the @fortawesome/fontawesome-free package")
	version := flag.String("version", "6.7.2", "its Font Awesome version (for the header)")
	flag.Parse()
	if *meta == "" {
		fmt.Fprintln(os.Stderr, "usage: farenames -meta <fontawesome-free>/metadata")
		os.Exit(2)
	}
	var shims map[string]struct {
		Prefix string `yaml:"prefix"`
		Name   string `yaml:"name"`
	}
	var icons map[string]struct {
		Aliases struct {
			Names []string `yaml:"names"`
		} `yaml:"aliases"`
	}
	read := func(name string, into any) {
		b, err := os.ReadFile(filepath.Join(*meta, name))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if err := yaml.Unmarshal(b, into); err != nil {
			fmt.Fprintln(os.Stderr, name+":", err)
			os.Exit(1)
		}
	}
	read("shims.yml", &shims)
	read("icons.yml", &icons)
	style := map[string]string{"": "", "fas": "solid", "far": "regular", "fab": "brands"}
	var lines []string
	for old, s := range shims {
		st, ok := style[s.Prefix]
		if !ok {
			fmt.Fprintf(os.Stderr, "shims.yml: %s has an unknown prefix %q\n", old, s.Prefix)
			os.Exit(1)
		}
		to := s.Name
		if to == "" {
			to = old
		}
		if to == old && st == "" {
			continue
		}
		lines = append(lines, fmt.Sprintf("v4\t%s\t%s\t%s", old, to, st))
	}
	for to, ic := range icons {
		for _, old := range ic.Aliases.Names {
			if old != to {
				lines = append(lines, fmt.Sprintf("v5\t%s\t%s\t", old, to))
			}
		}
	}
	if len(lines) < 100 {
		fmt.Fprintf(os.Stderr, "only %d renames: is -meta the right folder?\n", len(lines))
		os.Exit(1)
	}
	sort.Strings(lines)
	fmt.Printf("# Font Awesome's own rename list: old icon names (v4 and v5) and their Font Awesome 6 names.\n")
	fmt.Printf("# Source: @fortawesome/fontawesome-free %s, metadata/shims.yml (v4) and the aliases.names of\n", *version)
	fmt.Printf("# metadata/icons.yml (v5). Font Awesome Free; see THIRD_PARTY_NOTICES.md. Written by\n")
	fmt.Printf("# backend/tools/farenames; do not edit by hand.\n")
	fmt.Printf("# kind<TAB>old name<TAB>v6 name<TAB>style (solid, regular, brands; empty: as the file says)\n")
	for _, l := range lines {
		fmt.Println(l)
	}
}
