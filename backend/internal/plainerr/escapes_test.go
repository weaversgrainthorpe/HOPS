package plainerr

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Task 9.43 (A02-5, A08-7, A09-2, A10-3, A21-16): a name in a message for a person is put in quotes by Quoted, never by
// Go's %q or strconv.Quote, which write a quote, a backslash or a joined emoji in it as code (`\"`, `\\`, `\u200d`).
// Every use of those two that stays is in codeQuotes, with the reason it never reaches a person as a name. A new one
// fails here: use Quoted (hopsfind.Quoted for a line a terminal shows; words.Quoted in the helper), or, when only a
// developer, a log's technical detail or a file's syntax needs it, add it to the list with its reason.

// escapingVerb is %q with any flags, width or argument number: %q, %+q, %#q, %-10q, %[1]q.
var escapingVerb = regexp.MustCompile(`%[-+#0]*(\[\d+\])?[\d.*]*(\[\d+\])?q`)

// escapes counts, for one Go file, the uses of %q and of strconv's Quote functions in each function ("-" outside any;
// a method by its type: "checker.fail"), comments left out.
func escapes(src []byte) (map[string]int, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, d := range f.Decls {
		in := "-"
		if fn, ok := d.(*ast.FuncDecl); ok {
			in = fn.Name.Name
			if fn.Recv != nil && len(fn.Recv.List) > 0 {
				t := fn.Recv.List[0].Type
				if p, ok := t.(*ast.StarExpr); ok {
					t = p.X
				}
				if id, ok := t.(*ast.Ident); ok {
					in = id.Name + "." + in
				}
			}
		}
		ast.Inspect(d, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.BasicLit:
				if n.Kind != token.STRING {
					return true
				}
				s, err := strconv.Unquote(n.Value)
				if err != nil {
					return true // the parser took it, so this can't be
				}
				if c := len(escapingVerb.FindAllString(strings.ReplaceAll(s, "%%", ""), -1)); c > 0 {
					out[in] += c
				}
			case *ast.SelectorExpr:
				if x, ok := n.X.(*ast.Ident); ok && x.Name == "strconv" && (strings.HasPrefix(n.Sel.Name, "Quote") || strings.HasPrefix(n.Sel.Name, "AppendQuote")) {
					out[in]++
				}
			}
			return true
		})
	}
	return out, nil
}

func TestEscapesAreCounted(t *testing.T) {
	const planted = `package x
import ("fmt"; "strconv")
// %q in a comment is no use of it
var a = fmt.Sprintf("the tile %q", "x")
func f() { _ = fmt.Sprintf("%+q %[1]q %%q %s", 1, 2) ; _ = strconv.Quote("x") }
func (c *T) g() { _ = strconv.AppendQuoteToASCII(nil, "x") }
func h() { _ = "50% quicker, 100%" }
`
	got, err := escapes([]byte(planted))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"-": 1, "f": 3, "T.g": 1}
	if len(got) != len(want) {
		t.Errorf("found %v, want %v", got, want)
	}
	for k, n := range want {
		if got[k] != n {
			t.Errorf("%s: %d, want %d", k, got[k], n)
		}
	}
}

func TestNoNameIsShownWithCodeEscapes(t *testing.T) {
	repo := filepath.Join("..", "..", "..")
	files, found := 0, map[string]int{}
	for _, dir := range []string{"backend", "helper"} {
		err := filepath.WalkDir(filepath.Join(repo, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && d.Name() == "testdata" {
				return filepath.SkipDir
			}
			if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			files++
			in, err := escapes(b)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(repo, p)
			for fn, n := range in {
				found[filepath.ToSlash(rel)+" "+fn] = n
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if files < 480 {
		t.Fatalf("read only %d files: the walk is wrong", files)
	}
	listed := map[string]int{}
	for _, r := range codeQuotes {
		if len(strings.Fields(r.why)) < 5 {
			t.Errorf("give a whole reason for %v", r.uses)
		}
		for use, n := range r.uses {
			if _, twice := listed[use]; twice {
				t.Errorf("%s is listed twice", use)
			}
			listed[use] = n
		}
	}
	all := 0
	for use, n := range found {
		all += n
		if n > listed[use] {
			t.Errorf("%s: %d uses of %%q or strconv.Quote, %d listed: put a name for a person in quotes with Quoted, or list it with its reason", use, n, listed[use])
		}
	}
	for use, n := range listed {
		if n > found[use] {
			t.Errorf("%s: %d listed, %d there: take the rest off the list", use, n, found[use])
		}
	}
	t.Logf("%d Go files, %d uses of %%q or strconv.Quote in %d functions", files, all, len(found))
	if t.Failed() && testing.Verbose() {
		var uses []string
		for use, n := range found {
			uses = append(uses, strconv.Quote(use)+": "+strconv.Itoa(n)+",")
		}
		slices.Sort(uses)
		t.Log("all of them:\n" + strings.Join(uses, "\n"))
	}
}

// codeQuotes are the uses that stay: file and function, how many, and why.
var codeQuotes = []struct {
	why  string
	uses map[string]int
}{
	{"a developer's own tools: they run at the build, and no shipped program has them", map[string]int{
		"backend/cmd/licencesgen/pieces.go apacheText":        1,
		"backend/cmd/licencesgen/pieces.go newPiece":          1,
		"backend/cmd/licencesgen/pieces.go publishedTexts":    1,
		"backend/cmd/twinsgen/generate.go file.choice":        1,
		"backend/cmd/twinsgen/generate.go file.nameMap":       1,
		"backend/cmd/twinsgen/generate.go layout":             1,
		"backend/cmd/twinsgen/generate.go lists":              4,
		"backend/cmd/twinsgen/generate.go settingDefinitions": 1,
		"backend/cmd/twinsgen/wire.go listTypesOf":            1,
		"backend/cmd/twinsgen/wire.go unionType":              1,
		"backend/tools/farenames/main.go main":                1,
		"helper/tools/checkres/main.go check":                 2,
	}},
	{"Go source that a generator writes: the escapes are Go's own syntax", map[string]int{
		"backend/internal/hopstime/gen_zones.go main":         1,
		"backend/internal/hopstime/gen_zones.go writeWindows": 2,
	}},
	{"a download's name in the Content-Disposition header, whose syntax this is", map[string]int{
		"backend/internal/api/reports.go Router.serveReport": 1,
	}},
	{"a line for a terminal: a character that wouldn't show, or would act on the terminal, is spelled out (Quoted there shows every other name as typed)", map[string]int{
		"backend/internal/hopsfind/shown.go Quoted": 1,
		"backend/internal/hopsfind/shown.go Shown":  1,
	}},
	{"a word of a command line for Windows, which no Windows name with a hidden character can reach", map[string]int{
		"backend/internal/hopsfind/shown.go ShellQuote": 1,
	}},
	{`the syslog line's own form: key="value", each record on one line`, map[string]int{
		"backend/internal/syslogsend/format.go formatValue": 1,
		"backend/internal/syslogsend/format.go oneLine":     1,
	}},
	{"a key HOPS compares and never shows", map[string]int{
		"backend/internal/status/checker.go ruleSignature":              2,
		"backend/internal/store/old_safety_backup.go oldSafetySnapshot": 2,
	}},
	{"HOPS's check of its own conversion of old data: what it found is the technical side, which only the log has", map[string]int{
		"backend/internal/configdoc/backgrounds.go verifier.sameKeys":      1,
		"backend/internal/configdoc/upgrade.go verifier.noExtraKeys":       1,
		"backend/internal/configdoc/verify.go VerifyMigrationFull":         5,
		"backend/internal/configdoc/verify.go quoteList":                   1,
		"backend/internal/configdoc/verify.go verifier.checkIDs":           3,
		"backend/internal/configdoc/verify.go verifier.checkOwned":         6,
		"backend/internal/configdoc/verify.go verifier.compareKeys":        2,
		"backend/internal/configdoc/verify.go verifier.compareLevel":       3,
		"backend/internal/configdoc/verify.go verifier.compareStatusCheck": 1,
		"backend/internal/configdoc/verify.go verifier.compareTabs":        3,
		"backend/internal/configdoc/verify.go verifier.expectedID":         5,
		"backend/internal/configdoc/verify.go verifier.noKeys":             1,
	}},
	{"the technical detail of a log line, whose sentence and whose words on screen are others", map[string]int{
		"backend/internal/discovery/gateway.go parseProcNetRoute":       1,
		"backend/internal/discovery/pageicon.go iconRejection":          1,
		"backend/internal/discovery/patterns.go checkPatternCost":       1,
		"backend/internal/discovery/patterns.go compileList":            2,
		"backend/internal/discovery/patterns.go compilePatterns":        3,
		"backend/internal/helperbundle/helperbundle.go Load":            4,
		"backend/internal/iconsets/categories.go readCategories":        1,
		"backend/internal/iconsets/iconsets.go Subset":                  2,
		"backend/internal/iconsets/iconsets.go get":                     1,
		"backend/internal/netguard/netguard.go Control":                 2,
		"backend/internal/sampleplace/place.go PlaceSample":             1,
		"backend/internal/sampleplace/place.go SampleTaken.FreeAddress": 1,
		"backend/internal/sampleplace/place.go SampleTaken.free":        1,
		"backend/internal/status/checker.go sshTarget":                  1,
		"backend/internal/version/compare.go parse":                     3,
	}},
	{"a setting's key that HOPS's own code got wrong: the page's settings are looked up before these run", map[string]int{
		"backend/internal/settings/check_value.go CheckList":  2,
		"backend/internal/settings/check_value.go CheckValue": 1,
	}},
	{"the store's technical side (Technical, Detail, a wrapped cause), which only the log has: its Plain words are what a person reads (Task 9.02)", map[string]int{
		"backend/internal/store/assemble.go readItems":                       1,
		"backend/internal/store/backup_archive.go BackupService.readArchive": 5,
		"backend/internal/store/backup_archive.go archiveEntryKind":          8,
		"backend/internal/store/backup_make.go checkBackupCopy":              1,
		"backend/internal/store/categories.go AddCategory":                   1,
		"backend/internal/store/categories.go DeleteCategory":                1,
		"backend/internal/store/categories.go EditCategory":                  1,
		"backend/internal/store/check.go checker.id":                         1,
		"backend/internal/store/check.go valueText":                          1,
		"backend/internal/store/check_database.go DatabaseCheck.checkLayout": 1,
		"backend/internal/store/check_database.go foreignKeyCheck":           2,
		"backend/internal/store/convert.go unknownTextColour":                2,
		"backend/internal/store/dashboards_write.go OrderRefusal.Error":      2,
		"backend/internal/store/detectors.go checkDetector":                  2,
		"backend/internal/store/entry_edit.go EditEntry":                     1,
		"backend/internal/store/fresh_install.go freshInstall":               1,
		"backend/internal/store/fresh_install.go seedRefused":                1,
		"backend/internal/store/import.go readExport":                        1,
		"backend/internal/store/import_choices.go importer.plan":             2,
		"backend/internal/store/import_old.go readFileAsIs":                  1,
		"backend/internal/store/notices.go raiseNotice":                      2,
		"backend/internal/store/oldtables.go ReadOldTables":                  1,
		"backend/internal/store/pictures.go Pictures.add":                    1,
		"backend/internal/store/places.go Usage":                             1,
		"backend/internal/store/removals.go RecordRemoval":                   3,
		"backend/internal/store/removals_now.go rowNow":                      1,
		"backend/internal/store/report.go appendReportItems":                 1,
		"backend/internal/store/save.go saver.newIDsFree":                    1,
		"backend/internal/store/scan.go AddResult":                           2,
		"backend/internal/store/scan.go AddWarning":                          2,
		"backend/internal/store/scan.go ChangeResult":                        1,
		"backend/internal/store/scan.go FailUnfinished":                      1,
		"backend/internal/store/scan.go StartScan":                           1,
		"backend/internal/store/settings_schema.go settingCol":               1,
		"backend/internal/store/start_listen.go SavedListen":                 1,
		"backend/internal/store/status_tiles.go WriteResults":                1,
		"backend/internal/store/status_tiles.go placeTile":                   1,
		"backend/internal/store/upgrade.go Upgrade":                          1,
		"backend/internal/store/upgrade.go upgrade.run":                      1,
		"backend/internal/store/upgrade_changes.go movedKind":                1,
		"backend/internal/store/upgrade_changes.go readValue":                2,
	}},
	{"the helper's own log on its computer, where each event stays on one line", map[string]int{
		"helper/internal/actions/actions.go validFile":  4,
		"helper/internal/link/link.go Client.handle":    1,
		"helper/internal/link/link.go Client.session":   1,
		"helper/internal/link/link.go Client.startRun":  2,
		"helper/internal/link/link.go Client.stop":      1,
		"helper/internal/runner/runner.go Runner.Start": 1,
		"helper/internal/runner/runner.go Runner.wait":  4,
	}},
	{"what one of the computer's own tools answered that the helper can't read, kept whole and on one line", map[string]int{
		"helper/internal/install/group_dscl.go dsGroups.lookup":      2,
		"helper/internal/install/service_schtasks.go schtasks.state": 2,
		"helper/internal/install/service_systemd.go systemd.Running": 1,
		"helper/internal/install/sys_unix.go getentGroup":            2,
	}},
}
