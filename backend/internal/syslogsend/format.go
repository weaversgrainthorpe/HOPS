// Package syslogsend sends HOPS's log lines to the admin's own syslog server,
// when the admin turns it on in Settings › Global settings › Send logs to a
// syslog server. Nothing is sent anywhere else, and nothing is on by default.
//
// Lines are RFC 5424 (APP-NAME "hops", HOSTNAME this computer's name), the
// level mapped to the syslog severity and the line's attributes written into
// the message as key=value, as Settings › Logs shows them. UDP sends one line
// per datagram (RFC 5426); TCP and TLS use octet-counting framing (RFC 6587).
//
// It is a small sender written for HOPS (the standard library's log/syslog is
// Unix-only and has no TLS; no third-party module is used). It never blocks
// the code that logs: lines go into a bounded queue (QueueSize) that a single
// goroutine drains; when the queue is full the oldest lines are dropped and
// counted. Its own problems are logged on this computer only
// (logbuf.LocalOnly), never sent through itself.
package syslogsend

import (
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/logbuf"
)

// AppName is RFC 5424's APP-NAME for every line.
const AppName = "hops"

// Facility is the syslog facility of every line: 3, "daemon" (system
// daemons), the usual one for a service.
const Facility = 3

// Severities (RFC 5424 §6.2.1).
const (
	SevError   = 3
	SevWarning = 4
	SevInfo    = 6
	SevDebug   = 7
)

// MaxLineBytes caps one line (header and message) over TCP and TLS;
// MaxUDPBytes over UDP, the size every RFC 5426 receiver must accept. A longer
// line is cut at a character boundary and says so.
const (
	MaxLineBytes = 8192
	MaxUDPBytes  = 2048
)

// Severity maps a slog level to its syslog severity: error 3, warn 4,
// info 6, debug 7.
func Severity(l slog.Level) int {
	switch {
	case l >= slog.LevelError:
		return SevError
	case l >= slog.LevelWarn:
		return SevWarning
	case l >= slog.LevelInfo:
		return SevInfo
	default:
		return SevDebug
	}
}

// Hostname makes name safe for RFC 5424's HOSTNAME: printable US-ASCII
// without spaces, at most 255 characters, "-" (the NILVALUE) when empty.
func Hostname(name string) string {
	var b strings.Builder
	for i := 0; i < len(name) && b.Len() < 255; i++ {
		if c := name[i]; c >= 33 && c <= 126 {
			b.WriteByte(c)
		}
	}
	if b.Len() == 0 {
		return "-"
	}
	return b.String()
}

// formatValue writes an attribute value as Settings › Logs does: as it is,
// or quoted (JSON style) when empty or holding spaces, quotes, = or
// backslashes.
func formatValue(v string) string {
	if v != "" && !strings.ContainsAny(v, " \t\r\n\"=\\") && !hasControl(v) {
		return v
	}
	return strconv.Quote(v)
}

func hasControl(s string) bool {
	for _, c := range s {
		if c < 0x20 || c == 0x7f {
			return true
		}
	}
	return false
}

// oneLine keeps a message on one line: a line break or other control
// character is written as \n, \t, … so a receiver never splits it.
func oneLine(s string) string {
	if !hasControl(s) {
		return s
	}
	q := strconv.Quote(s)
	return q[1 : len(q)-1]
}

// Message is a record's text as sent: the message, then each attribute as
// key=value.
func Message(r logbuf.Record) string {
	var b strings.Builder
	b.WriteString(oneLine(r.Message))
	for _, a := range r.Attrs {
		b.WriteByte(' ')
		b.WriteString(oneLine(a.Key))
		b.WriteByte('=')
		b.WriteString(formatValue(a.Value))
	}
	return b.String()
}

// Line is one RFC 5424 line:
//
//	<PRI>1 TIMESTAMP HOSTNAME hops PROCID - - MSG
//
// PRI = Facility*8 + severity; TIMESTAMP is RFC 3339 in UTC with
// milliseconds; MSGID and STRUCTURED-DATA are "-". The line is cut to max
// bytes (0 = no cap) at a character boundary, marked with "…".
func Line(t time.Time, sev int, hostname string, procID int, msg string, max int) []byte {
	ts := hopstime.StampMilli(t)
	if ts == "" {
		ts = "-" // RFC 5424's NILVALUE: no time known, never an empty field
	}
	head := fmt.Sprintf("<%d>1 %s %s %s %d - - ", Facility*8+sev, ts, Hostname(hostname), AppName, procID)
	line := head + msg
	if max > 0 && len(line) > max {
		const mark = "… [cut]"
		cut := max - len(mark)
		if cut < len(head) {
			cut = len(head)
		}
		for cut > len(head) && !utf8.RuneStart(line[cut]) {
			cut--
		}
		line = line[:cut] + mark
	}
	return []byte(line)
}

// Frame is RFC 6587 octet counting: the line's length in bytes, a space,
// then the line.
func Frame(line []byte) []byte {
	out := make([]byte, 0, len(line)+8)
	out = strconv.AppendInt(out, int64(len(line)), 10)
	out = append(out, ' ')
	return append(out, line...)
}
