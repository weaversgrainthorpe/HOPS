package plainerr

import (
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Review R24-4 (fix round 26; R29 7: what to do must be doable and useful): since the Details folds went (owner,
// 2026-12-08), a failure's cause is only in HOPS's log, so every request for a report says where that is, one way: with
// Settings open, ReportWithLogs (what Settings › Logs shows, until HOPS next restarts); on the can't-start page, where
// Settings isn't open, ReportWithLogFile (HOPS's log, which Logs, in Installation & Deployment: the details, finds),
// and never Settings › Logs.

// reportsWhoseLineIsTheCause: a report whose own words are all the project needs, so it promises no log (which may
// be gone by the time it is read): the upgrade list's line for a change HOPS has no words for names the place, and that
// is the fault (review r22, R22-2: the list is read long after HOPS restarted).
var reportsWhoseLineIsTheCause = map[string]string{
	"internal/store/convert_words.go": "please report it in ",
}

// logPointers are the names and words that say where a report's cause is.
var logPointers = []string{"LogsHaveReason", "ReportWithLogs", "ReportWithLogFile"}

// reportsWithoutTheirCause lists, for one Go file's source, every string asking for a report whose expression (the
// literals and names joined by + around it) doesn't say where the cause is; and, in a can't-start page's file
// (reportsOnTheCantStartPage), a report there that names Settings › Logs.
func reportsWithoutTheirCause(path string, src []byte) []string {
	toks := scan(path, src)
	operand := func(j int) (from, to int) {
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
		var parts []string // the chain's names and literal words
		add := func(k int) {
			if toks[k].tok == token.STRING {
				if s, err := strconv.Unquote(toks[k].lit); err == nil {
					parts = append(parts, s)
				}
				return
			}
			parts = append(parts, toks[k].lit)
		}
		add(i)
		for j := i; j >= 2 && toks[j-1].tok == token.ADD; {
			from, to := operand(j - 2)
			for k := from; k <= to; k++ {
				add(k)
			}
			j = from
		}
		for j := i; j+2 < len(toks) && toks[j+1].tok == token.ADD; {
			k := j + 2
			add(k)
			if k+2 < len(toks) && toks[k+1].tok == token.PERIOD && toks[k+2].tok == token.IDENT {
				k += 2
				add(k)
			}
			j = k
		}
		if want, ok := reportsWhoseLineIsTheCause[path]; ok && v == want {
			continue
		}
		whole := strings.Join(parts, " ")
		says := strings.Contains(whole, "Settings › Logs") || strings.Contains(whole, "Logs, in Installation & Deployment: the details")
		for _, n := range logPointers {
			says = says || strings.Contains(whole, n)
		}
		if want, ok := reportsOnTheCantStartPage[path]; ok && strings.Contains(v, want) {
			if strings.Contains(whole, "Settings › Logs") || strings.Contains(whole, "LogsHaveReason") || strings.Contains(whole, "ReportWithLogs") {
				bad = append(bad, t.at+": on the can't-start page, where Settings isn't open, names Settings › Logs: "+v)
				continue
			}
			if !strings.Contains(whole, "ReportWithLogFile") {
				bad = append(bad, t.at+": on the can't-start page, doesn't say where HOPS's log is: "+v)
			}
			continue
		}
		if !says {
			bad = append(bad, t.at+": "+v)
		}
	}
	return bad
}

func TestEveryReportSaysWhereItsCauseIs(t *testing.T) {
	if ReportWithLogs != " in "+ReportWhere+", with what Settings › Logs shows (until HOPS next restarts)" {
		t.Errorf("ReportWithLogs = %q", ReportWithLogs)
	}
	if ReportWithLogFile != "with HOPS's log: Logs, in Installation & Deployment: the details, says where it is" {
		t.Errorf("ReportWithLogFile = %q", ReportWithLogFile)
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
		for _, b := range reportsWithoutTheirCause(filepath.ToSlash(rel), src) {
			t.Errorf("asks for a report without saying where its cause is: %s", b)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 300 {
		t.Fatalf("read only %d Go files: the walk is wrong", files)
	}
}

// The scan catches what it is for, and lets through what it should.
func TestReportsWithoutTheirCauseCanFail(t *testing.T) {
	for _, c := range []struct {
		path, src string
		want      int
	}{
		{"x.go", `package x; const a = "please report it in " + plainerr.ReportWhere + "."`, 1},
		{"x.go", `package x; const a = "please report it" + plainerr.ReportWithLogs + "."`, 0},
		{"x.go", `package x; const a = "please report it in " + plainerr.ReportWhere + ". " + plainerr.LogsHaveReason`, 0},
		// The "can't start" page's one request (ReportOnStartPage; the map's entry moved there in review R26-7).
		{"internal/plainerr/plainerr.go", `package x; const a = "Please report it at x"`, 1},
		{"internal/plainerr/plainerr.go", `package x; const a = "Please report it at x, " + ReportWithLogFile`, 0},
		{"internal/plainerr/plainerr.go", `package x; const a = "Please report it at x. " + plainerr.LogsHaveReason`, 1},
	} {
		if got := reportsWithoutTheirCause(c.path, []byte(c.src)); len(got) != c.want {
			t.Errorf("%s: got %d %v, want %d", c.src, len(got), got, c.want)
		}
	}
}
