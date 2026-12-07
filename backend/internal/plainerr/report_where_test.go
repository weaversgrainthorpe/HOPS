package plainerr

import (
	"go/scanner"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Review 3.6c list r18, R18-1 (R29 7, R5, tenet 12): every message that asks the reader to report a problem says where,
// in one wording: ReportWhere, the Sample notice's words. The only other place is the can't-start page, which gives the
// address to report at under its own words (MigrationFailed.svelte's report line), as these two do.
var reportsOnTheCantStartPage = map[string]string{
	// The start-up upgrade's "what to do" (AsksForReport: the page adds the address).
	"internal/store/upgrade.go": "Please report the problem, with the Details",
	// The 3.0/3.1 layout upgrade's hint (migrationHint), shown only on the can't-start page.
	"internal/api/dashboard_handlers.go": "please report the detail shown here",
}

var asksForAReport = regexp.MustCompile(`(?i)\b(report (it|this|them|the problem|the detail)|raise an issue)\b`)

// reportsWithoutWhere lists, for one Go file's source, every string that asks for a report with no ReportWhere in the
// same expression (the literals and names joined by + around it).
func reportsWithoutWhere(path string, src []byte) []string {
	fset := token.NewFileSet()
	file := fset.AddFile(path, fset.Base(), len(src))
	var s scanner.Scanner
	s.Init(file, src, nil, 0) // comments skipped
	type tk struct {
		tok token.Token
		lit string
		pos token.Pos
	}
	var toks []tk
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		toks = append(toks, tk{tok, lit, pos})
	}
	// chainNames are the identifiers of the + chain around toks[i].
	operand := func(j int) (from, to int) { // a name, a.b, or a literal ending at j
		from = j
		if toks[j].tok == token.IDENT && j >= 2 && toks[j-1].tok == token.PERIOD && toks[j-2].tok == token.IDENT {
			from = j - 2
		}
		return from, j
	}
	var bad []string
	for i, t := range toks {
		if t.tok != token.STRING {
			continue
		}
		v, err := strconv.Unquote(t.lit)
		if err != nil || !asksForAReport.MatchString(v) {
			continue
		}
		names := map[string]bool{}
		for j := i; j >= 2 && toks[j-1].tok == token.ADD; {
			from, to := operand(j - 2)
			for k := from; k <= to; k++ {
				names[toks[k].lit] = true
			}
			j = from
		}
		for j := i; j+2 < len(toks) && toks[j+1].tok == token.ADD; {
			k := j + 2
			names[toks[k].lit] = true
			if k+2 < len(toks) && toks[k+1].tok == token.PERIOD && toks[k+2].tok == token.IDENT {
				k += 2
				names[toks[k].lit] = true
			}
			j = k
		}
		if names["ReportWhere"] {
			continue
		}
		if want, ok := reportsOnTheCantStartPage[path]; ok && strings.Contains(v, want) {
			continue
		}
		bad = append(bad, fset.Position(t.pos).String()+": "+v)
	}
	return bad
}

func TestEveryReportSaysWhere(t *testing.T) {
	if ReportWhere != ReportWhereWords {
		t.Errorf("ReportWhere = %q, want %q", ReportWhere, ReportWhereWords)
	}
	root := filepath.Join("..", "..")
	files := 0
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "testdata" || d.Name() == "node_modules") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		files++
		rel, _ := filepath.Rel(root, p)
		for _, b := range reportsWithoutWhere(filepath.ToSlash(rel), src) {
			t.Errorf("asks for a report without saying where (%q): %s", ReportWhereWords, b)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 300 {
		t.Fatalf("read only %d Go files: the walk is wrong", files)
	}
	t.Logf("read %d Go files", files)
}

// ReportWhereWords is the wording every report names (ReportWhere's words, kept here so this test reads them).
const ReportWhereWords = "About HOPS (the ⓘ in the top bar) › Report issue"

// The scan catches what it is for, and lets through what it should.
func TestReportsWithoutWhereCanFail(t *testing.T) {
	for _, c := range []struct {
		src  string
		want int
	}{
		{`package x; const a = "This is a fault in HOPS: please report it."`, 1},
		{`package x; var a = "if it keeps happening, report it"`, 1},
		{`package x; func f() string { return "HOPS couldn't check it; please report this" }`, 1},
		{`package x; const a = "Reinstall it; if that doesn't fix it, raise an issue on GitHub."`, 1},
		{`package x; const a = "x" + "please report it: " + other + "."`, 1},
		{`package x; const a = "please report it: " + plainerr.ReportWhere + "."`, 0},
		{`package x; const a = "lead. Please report it: " + ReportWhere`, 0},
		{`package x; const a = plainerr.ReportWhere + " is where to report it"`, 0},
		{`package x; // please report it
const a = "nothing"`, 0},
	} {
		if got := reportsWithoutWhere("x.go", []byte(c.src)); len(got) != c.want {
			t.Errorf("%s: got %d %v, want %d", c.src, len(got), got, c.want)
		}
	}
}
