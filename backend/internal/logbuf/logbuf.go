// Package logbuf keeps the most recent log records in memory so an admin can
// read them on Settings › Logs without shell access.
//
// Every slog record goes to stderr exactly as before (journald still gets
// everything) and is also copied into a fixed-size ring buffer. Both copies
// pass through the same redaction first: an attribute whose key names a
// secret (password, token, cookie, session, csrf, authorization, …) has its
// value replaced, in nested groups too. The buffer records at the configured
// log level, i.e. exactly what stderr gets.
//
// The buffer is small and fixed (Capacity records, values capped at
// MaxValueBytes) so it costs little on a Pi Zero. It starts empty at each
// process start; when it is full the oldest record is discarded and counted,
// so the page can say how many lines it no longer has.
package logbuf

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"
)

// Capacity is how many records the shared buffer keeps. It is a constant,
// not a setting.
const Capacity = 2000

// MaxValueBytes caps one attribute value (or message) in the buffer, so a
// burst of huge values (panic stacks) can't grow memory. stderr keeps the
// full value; the buffered copy says it was cut.
const MaxValueBytes = 4096

// MaxAttrs and MaxRecordBytes cap one buffered record: at most MaxAttrs
// attributes and MaxRecordBytes of message + keys + values. What doesn't fit
// is replaced by one TruncatedKey attribute saying how many were left out.
const (
	MaxAttrs       = 32
	MaxRecordBytes = 16 * 1024
	TruncatedKey   = "…"
)

// Redacted replaces a sensitive attribute's value.
const Redacted = "[REDACTED]"

// Attr is one attribute of a buffered record, groups flattened to dotted keys.
type Attr struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// Record is one buffered log record.
type Record struct {
	Time    time.Time `json:"time"`
	Level   string    `json:"level"`
	Message string    `json:"message"`
	Attrs   []Attr    `json:"attrs"`
	level   slog.Level
	local   bool // logged with a LocalOnly context: never handed to the sink
}

// AtLeast reports whether the record's level is at or above min.
func (r Record) AtLeast(min slog.Level) bool { return r.level >= min }

// SlogLevel is the record's level as slog has it.
func (r Record) SlogLevel() slog.Level { return r.level }

// Buffer is a fixed-capacity ring of the most recent records.
type Buffer struct {
	mu        sync.Mutex
	recs      []Record // grows to capacity, then used as a ring
	start     int      // index of the oldest record once full
	capacity  int
	dropped   uint64
	startedAt time.Time
	// sink, when set, gets a copy of every record after it is buffered (the
	// syslog sender). It must not block.
	sink atomic.Pointer[func(Record)]
}

// SetSink makes fn receive every record from now on (nil stops it). fn is
// called on the logging goroutine, so it must return at once (queue, never
// send). Records logged with a LocalOnly context never reach it.
func (b *Buffer) SetSink(fn func(Record)) {
	if fn == nil {
		b.sink.Store(nil)
		return
	}
	b.sink.Store(&fn)
}

// localOnlyKey marks a context whose records stay on this computer.
type localOnlyKey struct{}

// LocalOnly returns a context whose records go to stderr and the buffer but
// never to the sink. The syslog sender logs its own problems this way, so it
// can never send (or loop on) its own errors.
func LocalOnly(ctx context.Context) context.Context {
	return context.WithValue(ctx, localOnlyKey{}, true)
}

func isLocalOnly(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(localOnlyKey{}).(bool)
	return v
}

// New returns an empty buffer holding at most capacity records.
func New(capacity int, startedAt time.Time) *Buffer {
	if capacity < 1 {
		capacity = 1
	}
	return &Buffer{capacity: capacity, startedAt: startedAt.UTC()} // sent as UTC with a Z (tenet 13)
}

// add buffers r and hands it to the sink, both under the buffer's lock, so
// SetSinkWithBacklog sees every record exactly once: in its backlog or
// through the sink, never both and never neither.
func (b *Buffer) add(r Record) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.recs) < b.capacity {
		b.recs = append(b.recs, r)
	} else {
		b.recs[b.start] = r
		b.start = (b.start + 1) % b.capacity
		b.dropped++
	}
	if fn := b.sink.Load(); fn != nil && !r.local {
		(*fn)(r)
	}
}

// SetSinkWithBacklog is SetSink that first gives backlog the records already
// buffered (oldest first, local-only ones left out) and how many older ones
// the buffer has dropped, atomically with connecting fn: no record is missed
// or given twice. backlog and fn must not log (they run under the buffer's
// lock) and must return at once.
func (b *Buffer) SetSinkWithBacklog(fn func(Record), backlog func(recs []Record, dropped uint64)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	recs := make([]Record, 0, len(b.recs))
	for _, r := range append(append([]Record(nil), b.recs[b.start:]...), b.recs[:b.start]...) {
		if !r.local {
			recs = append(recs, r)
		}
	}
	backlog(recs, b.dropped)
	b.sink.Store(&fn)
}

// Snapshot is a copy of the buffer's contents and what is missing from it.
type Snapshot struct {
	StartedAt time.Time
	Capacity  int
	Dropped   uint64
	Records   []Record // oldest first
}

// Snapshot copies the buffer, oldest record first.
func (b *Buffer) Snapshot() Snapshot {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]Record, 0, len(b.recs))
	out = append(out, b.recs[b.start:]...)
	out = append(out, b.recs[:b.start]...)
	return Snapshot{StartedAt: b.startedAt, Capacity: b.capacity, Dropped: b.dropped, Records: out}
}

// ---- sensitive keys ----

// SensitiveParts are matched anywhere in the key lowercased with everything
// but letters and digits removed ("X-CSRF-Token" → "xcsrftoken").
var SensitiveParts = []string{
	"password", "passwd", "passphrase", "secret", "token", "cookie",
	"authorization", "csrf", "apikey", "credential", "privatekey", "bearer", "jwt",
}

// SensitiveSuffixes match the end of the normalised key: "session" names a
// session ID (hops_session, session_id, sessionKey) but session_count doesn't.
var SensitiveSuffixes = []string{"session", "sessionid", "sessionkey"}

// SensitiveWords match one whole word of the key (split at punctuation and
// camelCase): "pass" in db_pass or smtpPass, not in passive or bypass.
var SensitiveWords = []string{"pass", "pwd"}

// keyWords splits a key into lower-case words at non-alphanumerics and at
// lower→upper camelCase boundaries.
func keyWords(key string) []string {
	var words []string
	var cur []rune
	var prev rune
	flush := func() {
		if len(cur) > 0 {
			words = append(words, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}
	for _, c := range key {
		switch {
		case !unicode.IsLetter(c) && !unicode.IsDigit(c):
			flush()
		case unicode.IsUpper(c) && (unicode.IsLower(prev) || unicode.IsDigit(prev)):
			flush()
			cur = append(cur, c)
		default:
			cur = append(cur, c)
		}
		prev = c
	}
	flush()
	return words
}

// IsSensitiveKey reports whether an attribute with this key must never be
// logged with its value.
func IsSensitiveKey(key string) bool {
	var b strings.Builder
	for _, c := range strings.ToLower(key) {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			b.WriteRune(c)
		}
	}
	k := b.String()
	for _, p := range SensitiveParts {
		if strings.Contains(k, p) {
			return true
		}
	}
	for _, sfx := range SensitiveSuffixes {
		if strings.HasSuffix(k, sfx) {
			return true
		}
	}
	for _, w := range keyWords(key) {
		for _, sw := range SensitiveWords {
			if w == sw {
				return true
			}
		}
	}
	return false
}

// redact returns a with every sensitive value replaced, descending into
// groups. force redacts everything (the attr sits inside a sensitive group).
func redact(a slog.Attr, force bool) slog.Attr {
	a.Value = a.Value.Resolve()
	sensitive := force || (a.Key != "" && IsSensitiveKey(a.Key))
	if a.Value.Kind() == slog.KindGroup {
		group := a.Value.Group()
		out := make([]slog.Attr, len(group))
		for i, g := range group {
			out[i] = redact(g, sensitive)
		}
		a.Value = slog.GroupValue(out...)
		return a
	}
	if sensitive {
		a.Value = slog.StringValue(Redacted)
		return a
	}
	switch a.Value.Kind() {
	case slog.KindString:
		if v := a.Value.String(); mayHoldSecret(v) {
			a.Value = slog.StringValue(ScrubText(v))
		}
	case slog.KindAny:
		// An error, or any other value (a *url.URL, a Stringer, a struct):
		// scrubbed as the text it is written as.
		if v := a.Value.String(); mayHoldSecret(v) {
			if clean := ScrubText(v); clean != v {
				a.Value = slog.StringValue(clean)
			}
		}
	}
	return a
}

// ---- secrets inside text ----
//
// Redaction by key can't see a secret inside a message or an error's text,
// such as a status check's "Get \"http://nas.example.lan/api?token=…\"". Every
// message and string (or error) value is therefore scrubbed of the usual
// shapes: a password in a web address (user:pass@), the value of a sensitive
// query parameter (token=, password=, api_key=, key=, auth=, sig=, …) and a
// bearer token. Everything else is left as it is.

var (
	userinfoRe = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.\-]*://)([^/\s:@"'<>]*):([^/\s@"'<>]+)@`)
	queryRe    = regexp.MustCompile(`([?&;#])([A-Za-z0-9_.\-\[\]]+)=([^&#;\s"'<>]*)`)
	bearerRe   = regexp.MustCompile(`(?i)\b(bearer)\s+[A-Za-z0-9\-._~+/]{8,}=*`)
	authHdrRe  = regexp.MustCompile(`(?i)(authorization["']?\s*[:=]\s*["']?)((?:basic|bearer|digest)\s+)?[^\s"',]+`)
)

// SensitiveParams are query parameter names that carry secrets but that
// IsSensitiveKey (written for log attribute keys) doesn't name.
var SensitiveParams = map[string]bool{"key": true, "auth": true, "sig": true, "signature": true, "access_key": true}

// SensitiveLastWords: a parameter whose last word is one of these carries a
// secret (api_key, accessKey, x-auth; never "monkey" or "keyboard").
var SensitiveLastWords = []string{"key", "auth", "sig"}

// IsSensitiveParam is THE rule for a web address's parameter that carries a
// secret (Task 166, tenet 12): the log scrubber, an import's strip, every
// masked address and the stored-keys notice all use it. Twin of the browser's
// isSensitiveParam (frontend/src/lib/utils/urlSecrets.ts), whose lists are
// generated from the ones here; shared cases:
// backend/internal/logbuf/testdata/sensitive_params.json. It is IsSensitiveKey (any name holding
// token, password, passwd, secret, apikey, jwt, credential, …; the words pass
// and pwd), the names in SensitiveParams, or a name ending in the word key,
// auth or sig. Matching ignores case and punctuation.
func IsSensitiveParam(name string) bool {
	if IsSensitiveKey(name) || SensitiveParams[strings.ToLower(name)] {
		return true
	}
	if w := keyWords(name); len(w) > 0 {
		for _, lw := range SensitiveLastWords {
			if w[len(w)-1] == lw {
				return true
			}
		}
	}
	return false
}

// mayHoldSecret is a cheap test before the regular expressions run.
func mayHoldSecret(s string) bool {
	l := strings.ToLower(s)
	return strings.Contains(s, "://") || strings.ContainsAny(s, "?&#;") ||
		strings.Contains(l, "bearer") || strings.Contains(l, "authorization")
}

// ScrubText replaces passwords in web addresses, sensitive query values,
// bearer tokens and Authorization header values in s with Redacted.
func ScrubText(s string) string {
	if !mayHoldSecret(s) {
		return s
	}
	s = userinfoRe.ReplaceAllString(s, "${1}${2}:"+Redacted+"@")
	s = queryRe.ReplaceAllStringFunc(s, func(m string) string {
		sub := queryRe.FindStringSubmatch(m)
		name := sub[2]
		if sub[3] == "" || sub[3] == Redacted || !IsSensitiveParam(name) {
			return m
		}
		return sub[1] + name + "=" + Redacted
	})
	s = authHdrRe.ReplaceAllString(s, "${1}${2}"+Redacted)
	return bearerRe.ReplaceAllString(s, "${1} "+Redacted)
}

func capValue(s string) string {
	if len(s) <= MaxValueBytes {
		return s
	}
	cut := MaxValueBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut-- // never split a multi-byte character
	}
	return fmt.Sprintf("%s… [truncated: %d bytes in all; the full line is in the system log]", s[:cut], len(s))
}

// capRecord keeps at most MaxAttrs attributes and MaxRecordBytes in all
// (message included), replacing the rest with one TruncatedKey marker.
func capRecord(msg string, attrs []Attr) []Attr {
	total := len(msg)
	for i, a := range attrs {
		size := len(a.Key) + len(a.Value)
		if i >= MaxAttrs || total+size > MaxRecordBytes {
			n := len(attrs) - i
			kept := append(attrs[:i:i], Attr{Key: TruncatedKey, Value: fmt.Sprintf(
				"truncated: %d more attributes not kept here; the full line is in the system log", n)})
			return kept
		}
		total += size
	}
	return attrs
}

// flatten appends a (already redacted) to dst with groups as dotted keys.
func flatten(dst []Attr, prefix string, a slog.Attr) []Attr {
	if a.Value.Kind() == slog.KindGroup {
		p := prefix
		if a.Key != "" {
			p = prefix + a.Key + "."
		}
		for _, g := range a.Value.Group() {
			dst = flatten(dst, p, g)
		}
		return dst
	}
	if a.Key == "" && a.Value.Any() == nil {
		return dst // slog ignores empty attrs
	}
	// Scrubbed again as the final text, whatever its kind (redact already
	// did strings and other values; this keeps the buffer safe on its own).
	return append(dst, Attr{Key: prefix + a.Key, Value: capValue(ScrubText(a.Value.String()))})
}

// ---- handler ----

type handler struct {
	inner     slog.Handler // stderr; WithAttrs/WithGroup already applied (redacted)
	buf       *Buffer
	level     slog.Leveler
	prefix    string // open groups as "a.b."
	sensitive bool   // an open group's name is sensitive: redact everything under it
	pre       []Attr // WithAttrs attributes, flattened and redacted
}

// NewHandler tees records into inner (unchanged apart from redaction) and buf.
// Records below level are dropped from both.
func NewHandler(inner slog.Handler, buf *Buffer, level slog.Leveler) slog.Handler {
	return &handler{inner: inner, buf: buf, level: level}
}

func (h *handler) Enabled(_ context.Context, l slog.Level) bool { return l >= h.level.Level() }

func (h *handler) Handle(ctx context.Context, r slog.Record) error {
	message := ScrubText(r.Message)
	red := slog.NewRecord(r.Time, r.Level, message, r.PC)
	attrs := make([]Attr, len(h.pre), len(h.pre)+r.NumAttrs())
	copy(attrs, h.pre)
	r.Attrs(func(a slog.Attr) bool {
		a = redact(a, h.sensitive)
		red.AddAttrs(a)
		attrs = flatten(attrs, h.prefix, a)
		return true
	})
	t := r.Time
	if t.IsZero() {
		t = time.Now()
	}
	t = t.UTC() // kept and sent as UTC with a Z; Settings › Logs shows it in the HOPS time zone (tenet 13)
	msg := capValue(message)
	rec := Record{Time: t, Level: LevelName(r.Level), Message: msg, Attrs: capRecord(msg, attrs), level: r.Level, local: isLocalOnly(ctx)}
	h.buf.add(rec)
	return h.inner.Handle(ctx, red)
}

func (h *handler) WithAttrs(as []slog.Attr) slog.Handler {
	red := make([]slog.Attr, len(as))
	pre := append([]Attr(nil), h.pre...)
	for i, a := range as {
		red[i] = redact(a, h.sensitive)
		pre = flatten(pre, h.prefix, red[i])
	}
	return &handler{inner: h.inner.WithAttrs(red), buf: h.buf, level: h.level, prefix: h.prefix, sensitive: h.sensitive, pre: pre}
}

func (h *handler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	return &handler{inner: h.inner.WithGroup(name), buf: h.buf, level: h.level, prefix: h.prefix + name + ".",
		sensitive: h.sensitive || IsSensitiveKey(name), pre: h.pre}
}

// ---- levels ----

// ParseLevel reads debug / info / warn (warning) / error, any case.
func ParseLevel(s string) (slog.Level, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug, true
	case "info":
		return slog.LevelInfo, true
	case "warn", "warning":
		return slog.LevelWarn, true
	case "error":
		return slog.LevelError, true
	}
	return 0, false
}

// LevelName is the lower-case name of the band a level falls in.
func LevelName(l slog.Level) string {
	switch {
	case l >= slog.LevelError:
		return "error"
	case l >= slog.LevelWarn:
		return "warn"
	case l >= slog.LevelInfo:
		return "info"
	default:
		return "debug"
	}
}

// ---- the process-wide logger ----

var (
	shared      = New(Capacity, time.Now()) // created at process start
	sharedLevel = &slog.LevelVar{}
	installOnce sync.Once
)

// Shared is the process's buffer (what /api/logs serves).
func Shared() *Buffer { return shared }

// Level is the log level in effect.
func Level() slog.Level { return sharedLevel.Level() }

// Install makes the default slog logger write text to w (as before) and tee
// into the shared buffer, both redacted, at the given level. Later calls only
// change the level (the settings subscriber calls it on every change).
func Install(w io.Writer, level slog.Level) {
	sharedLevel.Set(level)
	installOnce.Do(func() {
		inner := slog.NewTextHandler(w, &slog.HandlerOptions{Level: sharedLevel})
		slog.SetDefault(slog.New(NewHandler(inner, shared, sharedLevel)))
	})
}

// plainNameWords are the words a parameter's name may be made of to be shown by name when an import
// takes it out (Task 166 re-review S2): the rule's own words and the usual parts of such names.
var plainNameWords = map[string]bool{
	"password": true, "passwd": true, "passphrase": true, "secret": true, "token": true, "cookie": true,
	"authorization": true, "csrf": true, "apikey": true, "apitoken": true, "credential": true, "credentials": true,
	"privatekey": true, "bearer": true, "jwt": true, "session": true, "sessionid": true, "sessionkey": true,
	"pass": true, "pwd": true, "key": true, "auth": true, "sig": true, "signature": true, "api": true,
	"access": true, "private": true, "client": true, "refresh": true, "id": true, "user": true, "db": true,
	"app": true, "x": true, "plex": true, "personal": true, "login": true, "admin": true, "oauth": true,
	"hmac": true, "license": true, "sort": true, "page": true, "next": true, "continuation": true,
	"primary": true, "group": true, "long": true, "lived": true, "ha": true, "secure": true, "shared": true,
}

// IsPlainParamName reports whether a parameter's name can be shown as it is (short, and made only of
// the usual words of such names). A name with anything else in it (a key glued onto it, as in
// "apikeyAB12…" or "token_<value>" with no "=") is never shown: say "a key" instead.
func IsPlainParamName(name string) bool {
	if name == "" || len(name) > 40 {
		return false
	}
	for _, c := range name {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '-' || c == '_' || c == '.') {
			return false
		}
	}
	words := keyWords(name)
	if len(words) == 0 {
		return false
	}
	for _, w := range words {
		if !plainNameWords[w] {
			return false
		}
	}
	return true
}
