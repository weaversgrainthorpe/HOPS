package hopsfind

import (
	"fmt"
	"io"
	"runtime"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// The command line's words (`hops reset-password`) name folders, services and programs that HOPS didn't make, and a
// name can hold a new line, a code that moves the cursor, or a character that turns the text round. So none reaches
// the terminal as it is: Textf (and Say, which prints it) puts every word it's given through Shown.

// hidden reports whether s holds anything a terminal wouldn't show as the character it is.
func hidden(s string) bool {
	return !utf8.ValidString(s) || strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsGraphic(r) })
}

// Shown is s as it is when every character of it can be seen, and otherwise in quote marks with each hidden one
// spelled out ("/srv/a\nb").
func Shown(s string) string {
	if !hidden(s) {
		return s
	}
	return strconv.Quote(s)
}

// Quoted is a name, or another text HOPS didn't make, in quote marks for a line a terminal shows: as it was typed
// (plainerr.Quoted), or, when a character of it wouldn't show or would act on the terminal, with each of those spelled
// out, as Shown does.
func Quoted(s string) string {
	if hidden(s) {
		return strconv.Quote(s)
	}
	return plainerr.Quoted(s)
}

// Textf is fmt.Sprintf with every string and error put through Shown.
func Textf(format string, a ...any) string {
	words := make([]any, len(a))
	for i, v := range a {
		switch v := v.(type) {
		case string:
			words[i] = Shown(v)
		case error:
			words[i] = Shown(v.Error())
		default:
			words[i] = v
		}
	}
	return fmt.Sprintf(format, words...)
}

// Say prints Textf's words to w.
func Say(w io.Writer, format string, a ...any) {
	_, _ = io.WriteString(w, Textf(format, a...))
}

// ShellQuote quotes a word for a command line when it needs it: '...' for a Unix shell (bash and zsh's $'...' when it
// holds a hidden character, so the line is one line and still names exactly that word), "..." on Windows.
func ShellQuote(s string) string {
	if runtime.GOOS == "windows" {
		if hidden(s) {
			return strconv.Quote(s) // no Windows name holds one
		}
		if s != "" && !strings.ContainsAny(s, " \t&()^%!") {
			return s
		}
		return `"` + s + `"`
	}
	if hidden(s) {
		return dollarQuote(s)
	}
	if s != "" && !strings.ContainsAny(s, " \t\n'\"\\$`!&;|<>()*?[]#~{}") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// dollarQuote is s as $'...': a new line as \n, every other hidden character byte by byte (\033).
func dollarQuote(s string) string {
	var b strings.Builder
	b.WriteString("$'")
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\\' || r == '\'':
			b.WriteByte('\\')
			b.WriteRune(r)
		case (r == utf8.RuneError && n == 1) || !unicode.IsGraphic(r):
			for _, c := range []byte(s[i : i+n]) {
				fmt.Fprintf(&b, `\%03o`, c)
			}
		default:
			b.WriteRune(r)
		}
		i += n
	}
	b.WriteByte('\'')
	return b.String()
}
