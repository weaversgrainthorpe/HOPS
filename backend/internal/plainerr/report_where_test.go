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
	// The one request for a report on the "can't start" page, where About HOPS doesn't open (ReportOnStartPage): the
	// address itself.
	"internal/plainerr/plainerr.go": "Please report it at ",
	// The 3.0/3.1 layout upgrade's hint (migrationHint), shown only on the can't-start page.
	"internal/api/dashboard_handlers.go": "please report the problem",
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
		if names["ReportWhere"] || names["ReportWithLogs"] { // ReportWithLogs is built on ReportWhere (review R24-4)
			continue
		}
		if want, ok := reportsOnTheCantStartPage[path]; ok && strings.Contains(v, want) {
			continue
		}
		bad = append(bad, fset.Position(t.pos).String()+": "+v)
	}
	return bad
}

// placeJoinedBadly lists, for one Go file's source, every ReportWhere joined to the request before it by anything but
// " in " ("please report it in About HOPS (…) › Report issue"; review 3.6c list r19, R19-1: never a colon, which makes
// the place read as a new clause and "with the Details" as if the Details were About HOPS).
func placeJoinedBadly(path string, src []byte) []string {
	toks := scan(path, src)
	var bad []string
	for i, t := range toks {
		if t.tok != token.IDENT || t.lit != "ReportWhere" {
			continue
		}
		j := i
		if j >= 2 && toks[j-1].tok == token.PERIOD && toks[j-2].tok == token.IDENT {
			j -= 2
		}
		if j < 2 || toks[j-1].tok != token.ADD || toks[j-2].tok != token.STRING {
			continue
		}
		v, err := strconv.Unquote(toks[j-2].lit)
		if err != nil || strings.HasSuffix(v, " in ") {
			continue
		}
		bad = append(bad, t.at+": "+strconv.Quote(v)+" + ReportWhere")
	}
	return bad
}

// aboutPlaceRetyped lists, for one Go file's source, every string that types where About HOPS is itself ("the ⓘ in the
// top bar", "the i in the top bar", "the ⓘ button in the top bar", however it is typed) instead of using
// AboutButtonWhere (review 3.6c list r19, R19-1: About HOPS may be in the bar's ☰ menu, so the place is said one way,
// from one constant; r20, R20-1: the scan matches the place however it is typed).
func aboutPlaceRetyped(path string, src []byte) []string {
	var bad []string
	for _, t := range scan(path, src) {
		if t.tok != token.STRING {
			continue
		}
		v, err := strconv.Unquote(t.lit)
		if err != nil || !aboutPlaceTyped.MatchString(v) {
			continue
		}
		if path == "internal/plainerr/plainerr.go" && v == AboutIconWhereWords {
			continue
		}
		bad = append(bad, t.at+": "+v)
	}
	return bad
}

// aboutPlaceTyped is the place About HOPS is opened from, however it is typed (review 3.6c list r20, R20-1).
var aboutPlaceTyped = regexp.MustCompile(`(ⓘ|\bi)( button)? in the top bar`)

type scanned struct {
	tok token.Token
	lit string
	at  string
}

// scan is src's tokens, comments skipped.
func scan(path string, src []byte) []scanned {
	fset := token.NewFileSet()
	file := fset.AddFile(path, fset.Base(), len(src))
	var s scanner.Scanner
	s.Init(file, src, nil, 0)
	var out []scanned
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			return out
		}
		out = append(out, scanned{tok, lit, fset.Position(pos).String()})
	}
}

func TestEveryReportSaysWhere(t *testing.T) {
	if AboutIconWhere != AboutIconWhereWords || DataFolderWhere != "(About HOPS, "+AboutIconWhereWords+", shows where)" {
		t.Errorf("AboutIconWhere = %q, DataFolderWhere = %q", AboutIconWhere, DataFolderWhere)
	}
	if AboutButtonWhere != AboutButtonWhereWords {
		t.Errorf("AboutButtonWhere = %q, want %q", AboutButtonWhere, AboutButtonWhereWords)
	}
	if ReportWhere != ReportWhereWords {
		t.Errorf("ReportWhere = %q, want %q", ReportWhere, ReportWhereWords)
	}
	if built := "About HOPS (" + AboutButtonWhere + ") › Report issue"; ReportWhere != built {
		t.Errorf("ReportWhere = %q, not built from AboutButtonWhere (%q)", ReportWhere, built)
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
		for _, b := range placeJoinedBadly(filepath.ToSlash(rel), src) {
			t.Errorf("joins the request to where to report with something other than \" in \": %s", b)
		}
		for _, b := range aboutPlaceRetyped(filepath.ToSlash(rel), src) {
			t.Errorf("types where About HOPS is itself, instead of using AboutButtonWhere: %s", b)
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

// ReportWhereWords is the wording every report names (ReportWhere's words, kept here so this test reads them), and
// AboutButtonWhereWords where About HOPS is (AboutButtonWhere's): in the bar, or in its ☰ menu when the bar is short of
// room (Navbar.svelte, helpInMenu).
const (
	ReportWhereWords      = "About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue"
	AboutButtonWhereWords = "the ⓘ in the top bar, or in its ☰ menu"
	// AboutIconWhereWords is the place itself, typed once in plainerr.go (AboutIconWhere; review 3.6e-h, owner
	// 2026-12-10: the data folder's place is said shorter, from the same words).
	AboutIconWhereWords = "ⓘ in the top bar"
)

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
		{`package x; const a = "please report it in " + plainerr.ReportWhere + "."`, 0},
		{`package x; const a = "lead. Please report it in " + ReportWhere`, 0},
		{`package x; const a = "please report it: " + plainerr.ReportWhere + "."`, 0},
		{`package x; const a = plainerr.ReportWhere + " is where to report it"`, 0},
		{`package x; // please report it
const a = "nothing"`, 0},
	} {
		if got := reportsWithoutWhere("x.go", []byte(c.src)); len(got) != c.want {
			t.Errorf("%s: got %d %v, want %d", c.src, len(got), got, c.want)
		}
	}
}

// The two scans of review 3.6c list r19, R19-1 catch what they are for, and let through what they should.
func TestPlaceScansCanFail(t *testing.T) {
	for _, c := range []struct {
		src  string
		want int
	}{
		{`package x; const a = "please report it: " + plainerr.ReportWhere + "."`, 1},
		{`package x; const a = "please report it, with the Details: " + ReportWhere`, 1},
		{`package x; const a = "please report it in " + plainerr.ReportWhere + "."`, 0},
		{`package x; const a = "please report it, with the Details below, in " + ReportWhere`, 0},
		{`package x; const a = plainerr.ReportWhere + " is where to report it"`, 0},
	} {
		if got := placeJoinedBadly("x.go", []byte(c.src)); len(got) != c.want {
			t.Errorf("joined: %s: got %d %v, want %d", c.src, len(got), got, c.want)
		}
	}
	for _, c := range []struct {
		path, src string
		want      int
	}{
		{"x.go", `package x; const a = "(About HOPS, the ⓘ in the top bar, shows where it is)"`, 1},
		{"x.go", `package x; const a = "the ⓘ in the top bar, or in its ☰ menu"`, 1},
		{"internal/plainerr/plainerr.go", `package x; const a = "the ⓘ in the top bar, or in its ☰ menu"`, 1},
		{"internal/plainerr/plainerr.go", `package x; const a = "ⓘ in the top bar"`, 0},
		{"internal/plainerr/plainerr.go", `package x; const a = "(About HOPS, ⓘ in the top bar, shows where)"`, 1},
		{"internal/plainerr/plainerr.go", `package x; const a = "About HOPS (the ⓘ in the top bar) › Report issue"`, 1},
		{"x.go", `package x; const a = "(About HOPS, " + plainerr.AboutButtonWhere + ", shows where it is)"`, 0},
		{"x.go", "package x; // the ⓘ in the top bar\nconst a = 1", 0},
		// Review 3.6c list r20, R20-1: the place however it is typed.
		{"x.go", `package x; const a = "(About HOPS, the i in the top bar, shows where it is)"`, 1},
		{"x.go", `package x; const a = "The ⓘ button in the top bar shows"`, 1},
		{"x.go", `package x; const a = "click the pencil in the top bar"`, 0},
	} {
		if got := aboutPlaceRetyped(c.path, []byte(c.src)); len(got) != c.want {
			t.Errorf("retyped: %s: got %d %v, want %d", c.src, len(got), got, c.want)
		}
	}
}
