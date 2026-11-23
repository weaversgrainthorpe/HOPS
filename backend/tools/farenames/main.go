// Command farenames writes the Font Awesome rename list the importers use (Task 144): the v4 and v5
// icon names that Font Awesome 6 renamed, from Font Awesome Free's own metadata, so an old name in a
// Homer or Dashy file ("fa-file-alt", "fa fa-tachometer") is read as its v6 name. It runs by hand
// when the Font Awesome sets are updated; nothing here is in the product.
//
//	go run ./tools/farenames -pkg <fontawesome-free> > internal/converters/fa_renames.tsv
//
// <fontawesome-free> is the unpacked @fortawesome/fontawesome-free npm package of the same Font
// Awesome version as the @iconify-json/fa6-* sets (npm pack @fortawesome/fontawesome-free@6.7.2).
// Its js/v4-shims.js is Font Awesome's complete v4 list (every v4 name, with its v6 name and style,
// including names that only changed style, such as fa-github -> brands and fa-star-o -> regular),
// and the aliases.names of metadata/icons.yml give the v5 names.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"

	"gopkg.in/yaml.v3"
)

func main() {
	pkg := flag.String("pkg", "", "the unpacked @fortawesome/fontawesome-free package")
	version := flag.String("version", "6.7.2", "its Font Awesome version (for the header)")
	flag.Parse()
	if *pkg == "" {
		fmt.Fprintln(os.Stderr, "usage: farenames -pkg <fontawesome-free>")
		os.Exit(2)
	}
	var icons map[string]struct {
		Aliases struct {
			Names []string `yaml:"names"`
		} `yaml:"aliases"`
	}
	read := func(name string, into any) {
		b, err := os.ReadFile(filepath.Join(*pkg, "metadata", name))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if err := yaml.Unmarshal(b, into); err != nil {
			fmt.Fprintln(os.Stderr, name+":", err)
			os.Exit(1)
		}
	}
	read("icons.yml", &icons)
	js, err := os.ReadFile(filepath.Join(*pkg, "js", "v4-shims.js"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	m := regexp.MustCompile(`(?s)const shims = (\[.*?\]);`).FindSubmatch(js)
	if m == nil {
		fmt.Fprintln(os.Stderr, "js/v4-shims.js: no shims list")
		os.Exit(1)
	}
	var shims [][]any // [old, prefix|null, new|null]; entries keyed by a number are unicode shims
	if err := json.Unmarshal(m[1], &shims); err != nil {
		fmt.Fprintln(os.Stderr, "js/v4-shims.js:", err)
		os.Exit(1)
	}
	style := map[string]string{"": "", "fas": "solid", "far": "regular", "fab": "brands"}
	var lines []string
	seen := map[string]bool{}
	for _, sh := range shims {
		if len(sh) != 3 {
			continue
		}
		old, ok := sh[0].(string)
		if !ok || seen[old] {
			continue
		}
		seen[old] = true
		prefix, _ := sh[1].(string)
		st, ok := style[prefix]
		if !ok {
			fmt.Fprintf(os.Stderr, "v4-shims.js: %s has an unknown prefix %q\n", old, prefix)
			os.Exit(1)
		}
		to, _ := sh[2].(string)
		if to == "" {
			to = old
		}
		// Every shim is kept, an unchanged one too, so a test checks every target is shipped.
		lines = append(lines, fmt.Sprintf("v4\t%s\t%s\t%s", old, to, st))
	}
	for to, ic := range icons {
		for _, old := range ic.Aliases.Names {
			if old != to {
				lines = append(lines, fmt.Sprintf("v5\t%s\t%s\t", old, to))
			}
		}
	}
	if len(lines) < 400 {
		fmt.Fprintf(os.Stderr, "only %d renames: is -pkg the right folder?\n", len(lines))
		os.Exit(1)
	}
	sort.Strings(lines)
	fmt.Printf("# Font Awesome's own rename list: old icon names (v4 and v5) and their Font Awesome 6 names.\n")
	fmt.Printf("# Source: @fortawesome/fontawesome-free %s, js/v4-shims.js (v4, the complete list) and the aliases.names of\n", *version)
	fmt.Printf("# metadata/icons.yml (v5). Font Awesome Free; see THIRD_PARTY_NOTICES.md. Written by\n")
	fmt.Printf("# backend/tools/farenames; do not edit by hand.\n")
	fmt.Printf("# kind<TAB>old name<TAB>v6 name<TAB>style (solid, regular, brands; empty: as the file says)\n")
	for _, l := range lines {
		fmt.Println(l)
	}
}
