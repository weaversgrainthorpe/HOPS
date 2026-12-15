package api

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

// Review 3.6c list r17, R17-2: HOPS's own check's problems (ids, keys, "want …") go to the log, never on screen. The
// tests that named a problem in a refusal now find it, word for word, in the log, and the refusal in plain words.

// rawLog keeps each log record's message and attribute values as they are (no quoting), so a test finds a problem's
// own words in it.
type rawLog struct{ b *bytes.Buffer }

func (h rawLog) Enabled(context.Context, slog.Level) bool { return true }
func (h rawLog) Handle(_ context.Context, r slog.Record) error {
	h.b.WriteString(r.Message)
	r.Attrs(func(a slog.Attr) bool {
		fmt.Fprintf(h.b, " %s=%s", a.Key, a.Value.String())
		return true
	})
	h.b.WriteString("\n")
	return nil
}
func (h rawLog) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h rawLog) WithGroup(string) slog.Handler      { return h }

// problemLog sends the log, unquoted, to a buffer for the test's length.
func problemLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(rawLog{&b}))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &b
}

// refusedByTheCheck fails unless msg is a refusal in plain words that sends the reader to Settings › Logs, with none of
// the check's own words in it, and the log has want (the check's problem).
func refusedByTheCheck(t *testing.T, what, msg string, logs *bytes.Buffer, want string) {
	t.Helper()
	if !strings.Contains(msg, "Settings › Logs") {
		t.Errorf("%s: %q isn't the plain refusal", what, msg)
	}
	noDeveloperWords(t, what, msg)
	if !strings.Contains(logs.String(), want) {
		t.Errorf("%s: the log doesn't have %q:\n%s", what, want, logs.String())
	}
}

// loggedLine fails unless the log has a line whose message is msg and that carries each of attrs ("key=value", as
// rawLog writes them) in that same line: a dashboard's id seen only on another line (the request's own, with its
// address) doesn't count (review R17-2: the refusal's own line names the dashboard).
func loggedLine(t *testing.T, what string, logs *bytes.Buffer, msg string, attrs ...string) {
	t.Helper()
	for _, line := range strings.Split(logs.String(), "\n") {
		if line != msg && !strings.HasPrefix(line, msg+" ") {
			continue
		}
		fields := strings.Fields(strings.TrimPrefix(line, msg))
		has := map[string]bool{}
		for _, f := range fields {
			has[f] = true
		}
		all := true
		for _, a := range attrs {
			if !has[a] {
				all = false
			}
		}
		if all {
			return
		}
	}
	t.Errorf("%s: no log line %q with %q:\n%s", what, msg, attrs, logs.String())
}
