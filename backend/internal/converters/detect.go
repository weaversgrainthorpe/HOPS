package converters

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"

	"gopkg.in/yaml.v3"
)

// Why a file isn't one HOPS can import (Task 144): three different things, never one "unknown
// format". The message is plain words, for the Import dialog.

// FormatProblem is what ImportFile.Format, or a file's converter, found wrong with a file HOPS can't import.
type FormatProblem int

const (
	// ProblemUnreadable: it isn't YAML or JSON at all.
	ProblemUnreadable FormatProblem = iota
	// ProblemPowerShell: a YAML or JSON file with PowerShell's @' ... '@ lines around it.
	ProblemPowerShell
	// ProblemNotDashboard: read, but it isn't any dashboard file HOPS knows.
	ProblemNotDashboard
	// ProblemEmpty: read, but there is nothing in it.
	ProblemEmpty
)

// FormatError is the error for such a file: Problem says which kind, and
// Error is the plain reason.
type FormatError struct {
	Problem FormatProblem
	msg     string
}

func (e *FormatError) Error() string { return e.msg }

// lookedFor names what HOPS looks for in a file, in plain words.
const lookedFor = "a HOPS export, Homer's config.yml (it has services), Dashy's conf.yml (it has sections), " +
	"Heimdall's export (a list of apps, each with a title and url) or Heimdall's app.sqlite"

var yamlLine = regexp.MustCompile(`line (\d+)`)

// formatProblem works out why data isn't a file HOPS knows.
func formatProblem(data []byte) *FormatError {
	if bytes.HasPrefix(data, []byte("\xff\xfe")) || bytes.HasPrefix(data, []byte("\xfe\xff")) {
		// Only the YAML reader takes UTF-16, so nothing below can say what a JSON file in it holds (A16-2).
		return &FormatError{ProblemUnreadable, "this file is saved as UTF-16, as Windows PowerShell saves one, and HOPS can't read it like that. " +
			"Open it in Notepad, click File › Save as, set Encoding to UTF-8, click Save, then import the file again."}
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	var first, last string
	for _, l := range lines {
		if first = strings.TrimSpace(l); first != "" {
			break
		}
	}
	for i := len(lines) - 1; i >= 0; i-- {
		if last = strings.TrimSpace(lines[i]); last != "" {
			break
		}
	}
	if (first == "@'" || first == `@"`) && (strings.HasPrefix(last, "'@") || strings.HasPrefix(last, `"@`)) {
		return &FormatError{ProblemPowerShell, "this file has PowerShell lines wrapped around it (first and last lines). " +
			"Delete those 2 lines, or run it in PowerShell to make the real file, then import that."}
	}
	if first == "" {
		return &FormatError{ProblemEmpty, "the file is empty: there is nothing in it to import. Choose the file again; if it is empty on disk, save or export it again."}
	}
	if why := exportVersionProblem(data); why != "" {
		return &FormatError{ProblemNotDashboard, why}
	}
	if why := damagedJSONProblem(data); why != "" {
		return &FormatError{ProblemUnreadable, why}
	}
	var v any
	if err := yaml.Unmarshal(data, &v); err != nil {
		at := ""
		if m := yamlLine.FindStringSubmatch(err.Error()); m != nil {
			if n, cerr := strconv.Atoi(m[1]); cerr == nil && n >= 1 && n <= len(lines) {
				at = fmt.Sprintf(" line %d (`%s`)", n, snippet(lines[n-1]))
			}
		}
		if at == "" {
			at = " it"
		}
		return &FormatError{ProblemUnreadable, fmt.Sprintf("HOPS couldn't read%s: this file isn't YAML or JSON, so it isn't a dashboard file. "+
			"Check that it is the right file, and that nothing was added to it or cut from it when it was saved or copied. HOPS reads %s.", at, lookedFor)}
	}
	switch x := v.(type) {
	case nil:
		return &FormatError{ProblemEmpty, "HOPS read the file, but it is empty: there is nothing in it to import."}
	case map[string]any:
		if len(x) == 0 {
			return &FormatError{ProblemEmpty, "HOPS read the file, but it is empty: there is nothing in it to import."}
		}
		keys := sortedKeys(x)
		for i, k := range keys {
			keys[i] = plainerr.Quoted(snippet(k))
		}
		// What the file has, in the reader's words (Task 5.A8c, U9: never "top level").
		has := noteListAsIs(keys)
		if len(keys) > 1 && len(keys) <= noteListMax {
			has = strings.Join(keys[:len(keys)-1], ", ") + " and " + keys[len(keys)-1]
		}
		if isCompose(x["services"]) {
			has = "Docker containers" // never "services", which Homer's file has too
		}
		return &FormatError{ProblemNotDashboard, fmt.Sprintf("HOPS read the file, but it isn't a dashboard file HOPS knows. It looked for %s. This file has %s instead.",
			lookedFor, has)}
	case []any:
		if len(x) == 0 {
			return &FormatError{ProblemEmpty, "HOPS read the file, but it is an empty list: there is nothing in it to import."}
		}
		return &FormatError{ProblemNotDashboard, fmt.Sprintf("HOPS read the file, but it isn't a dashboard file HOPS knows. It looked for %s. This file is a list, but not of Heimdall's apps.", lookedFor)}
	}
	// One value alone, said as what the file looks like (Task 5.A8c, U9: never "a single value"): a shopping list
	// reads as plain text.
	looks := "it looks like plain text"
	switch v.(type) {
	case int, int64, uint64, float64:
		looks = "it holds only a number"
	case bool:
		looks = "it holds only a yes or no"
	}
	return &FormatError{ProblemNotDashboard, fmt.Sprintf("HOPS read the file, but %s, not a dashboard file HOPS knows. It looked for %s.", looks, lookedFor)}
}

// yamlKinds names a YAML value's kind (yaml.v3's tag) as the admin sees it in the file.
var yamlKinds = map[string]string{"!!seq": "a list", "!!map": "a group of settings", "!!str": "a single text",
	"!!int": "a number", "!!float": "a number", "!!bool": "a yes or no"}

var yamlTypeLine = regexp.MustCompile(`^line (\d+): cannot unmarshal (!!\w+)`)

// wrongKindProblem is the refusal of a Homer or Dashy file (app, its file name file) that holds a value of the wrong
// kind for its place (a list where one text goes, Dashy's tags as one word): HOPS can't place it, so the file is
// refused, naming the first such line as the file has it, what is wrong with it and what to do, as an unreadable line
// is named (formatProblem). Task 5.A6. Any other error is returned as it is.
func (f *ImportFile) wrongKindProblem(app, file string, err error) error {
	var te *yaml.TypeError
	if !errors.As(err, &te) || len(te.Errors) == 0 {
		return err
	}
	m := yamlTypeLine.FindStringSubmatch(te.Errors[0])
	if m == nil {
		return err
	}
	n, cerr := strconv.Atoi(m[1])
	lines := strings.Split(strings.ReplaceAll(string(f.data), "\r\n", "\n"), "\n")
	if cerr != nil || n < 1 || n > len(lines) {
		return err
	}
	kind, ok := yamlKinds[m[2]]
	if !ok {
		kind = "a value"
	}
	want := "a single value"
	switch e := te.Errors[0]; {
	case strings.Contains(e, " into []"):
		want = "a list"
	case strings.Contains(e, " into converters.") || strings.Contains(e, " into struct"):
		want = "a group of settings"
	}
	more := ""
	if len(te.Errors) > 1 {
		more = ", and " + counted.Words(len(te.Errors)-1, "more line like it", "more lines like it")
	}
	slog.Info("import: a value of the wrong kind", "component", "import", "app", app, "error", err.Error())
	return &FormatError{ProblemUnreadable, fmt.Sprintf("HOPS couldn't read this %s file: line %d (`%s`) has %s where %s goes%s. "+
		"Change that in %s to %s%s, then import it again.", app, n, snippet(lines[n-1]), kind, want, more, file, want,
		wrongKindExample(lines[n-1], want))}
}

var yamlKeyLine = regexp.MustCompile(`^\s*(?:-\s+)?([A-Za-z0-9_.-]+):\s*(.*?)\s*(?:#.*)?$`)

// wrongKindExample is how the line would read with the right kind of value, for the refusal: " (for example
// `tags: [media]`)", or "" when the line isn't a plain "key: value" (Task 5.A6) or a group of settings goes there.
func wrongKindExample(line, want string) string {
	m := yamlKeyLine.FindStringSubmatch(strings.TrimRight(line, "\r"))
	if m == nil || m[2] == "" || want == "a group of settings" {
		return ""
	}
	key, v := m[1], m[2]
	if want == "a list" {
		v = "[" + v + "]"
	} else if inner, ok := strings.CutPrefix(v, "["); ok {
		first, _, _ := strings.Cut(strings.TrimSuffix(inner, "]"), ",")
		v = strings.TrimSpace(first)
	} else {
		return ""
	}
	return " (for example `" + snippet(key+": "+v) + "`)"
}

// snippet is the start of a line, for a message: at most 24 characters, control characters dropped.
func snippet(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '`' {
			return -1
		}
		return r
	}, s))
	if utf8.RuneCountInString(s) > 24 {
		return string([]rune(s)[:24]) + "…"
	}
	return s
}

// exportVersionProblem names a HOPS export envelope (JSON or YAML) whose schemaVersion is not the one this HOPS reads:
// a newer HOPS made it, or it has none HOPS can read. "" for any other file.
func exportVersionProblem(data []byte) string {
	var env struct {
		Format        string `json:"format" yaml:"format"`
		SchemaVersion any    `json:"schemaVersion" yaml:"schemaVersion"`
	}
	if json.Unmarshal(data, &env) != nil {
		env.Format, env.SchemaVersion = "", nil
		if yaml.Unmarshal(data, &env) != nil {
			return ""
		}
	}
	if env.Format != "hops-export" {
		return ""
	}
	var n float64
	switch v := env.SchemaVersion.(type) {
	case int:
		n = float64(v)
	case float64:
		n = v
	default:
		return "this file says it is a HOPS export, but not which HOPS made it, so HOPS can't read it. Export it again " +
			"from the HOPS it came from, then import the new file."
	}
	if n > configdoc.SchemaVersion {
		// The own format's words for a newer HOPS (store's importNewer), never the file's version numbers (Task 5.A6b).
		return "this file was made by a newer HOPS. Update this HOPS, then import the file again."
	}
	if n == configdoc.SchemaVersion {
		return "" // this version: something else is wrong with it
	}
	return "this file says it is a HOPS export, but from a HOPS this HOPS doesn't know, so HOPS can't read it. Export it " +
		"again from the HOPS it came from, then import the new file."
}

// damagedJSONProblem names a file that starts like JSON (after any white space) but does not
// parse, in plain words; where it goes wrong, in the parser's own words, is for the log only (review 3.6c list r6,
// R6-6). "" for any other file.
func damagedJSONProblem(data []byte) string {
	body := bytes.TrimLeft(data, " \t\r\n")
	if len(body) == 0 || (body[0] != '{' && body[0] != '[') {
		return ""
	}
	var v any
	err := json.Unmarshal(body, &v)
	if err == nil {
		return ""
	}
	var se *json.SyntaxError
	if !errors.As(err, &se) {
		return ""
	}
	skipped := int64(len(data) - len(body))
	slog.Info("import: damaged JSON", "component", "import", "error", se.Error(), "offset", se.Offset+skipped, "size", len(data))
	return "this file looks like JSON but is damaged or incomplete, so HOPS can't read it. It may have been cut off " +
		"while it was downloaded or copied: export it again, or choose another file."
}
