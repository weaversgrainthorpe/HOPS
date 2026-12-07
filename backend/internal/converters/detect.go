package converters

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
)

// Why a file isn't one HOPS can import (Task 144): three different things, never one "unknown
// format". The message is plain words, for the Import dialog.

// FormatProblem is what DetectFormat found wrong with a file it couldn't place.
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

// FormatError is DetectFormat's error for a file it couldn't place: Problem says which kind, and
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
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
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
		return &FormatError{ProblemPowerShell, "This file has PowerShell lines wrapped around it (first and last lines). " +
			"Delete those two lines, or run it in PowerShell to make the real file, then import that."}
	}
	if first == "" {
		return &FormatError{ProblemEmpty, "The file is empty: there is nothing in it to import. Choose the file again; if it is empty on disk, save or export it again."}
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
			keys[i] = fmt.Sprintf("%q", snippet(k))
		}
		return &FormatError{ProblemNotDashboard, fmt.Sprintf("HOPS read the file, but it isn't a dashboard file HOPS knows. It looked for %s. This file's top level has %s.",
			lookedFor, noteListAsIs(keys))}
	case []any:
		if len(x) == 0 {
			return &FormatError{ProblemEmpty, "HOPS read the file, but it is an empty list: there is nothing in it to import."}
		}
		return &FormatError{ProblemNotDashboard, fmt.Sprintf("HOPS read the file, but it isn't a dashboard file HOPS knows. It looked for %s. This file is a list of %s, but not Heimdall's apps.",
			lookedFor, counted.Words(len(x), "entry", "entries"))}
	}
	return &FormatError{ProblemNotDashboard, fmt.Sprintf("HOPS read the file, but it isn't a dashboard file HOPS knows: it holds a single value. It looked for %s.", lookedFor)}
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
