package logbuf

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

// newTestLogger returns a logger teeing into a fresh buffer of the given
// capacity, with the stderr side captured in out.
func newTestLogger(capacity int, level slog.Level) (*slog.Logger, *Buffer, *bytes.Buffer, *slog.LevelVar) {
	var out bytes.Buffer
	lv := &slog.LevelVar{}
	lv.Set(level)
	buf := New(capacity, time.Now())
	inner := slog.NewTextHandler(&out, &slog.HandlerOptions{Level: lv})
	return slog.New(NewHandler(inner, buf, lv)), buf, &out, lv
}

func messages(s Snapshot) []string {
	var m []string
	for _, r := range s.Records {
		m = append(m, r.Message)
	}
	return m
}

func attr(r Record, key string) (string, bool) {
	for _, a := range r.Attrs {
		if a.Key == key {
			return a.Value, true
		}
	}
	return "", false
}

func TestRingBufferWrapsAndCountsDropped(t *testing.T) {
	log, buf, _, _ := newTestLogger(3, slog.LevelDebug)
	for i := 1; i <= 2; i++ {
		log.Info(fmt.Sprintf("m%d", i))
	}
	s := buf.Snapshot()
	if got := strings.Join(messages(s), ","); got != "m1,m2" {
		t.Fatalf("before wrap: %s", got)
	}
	if s.Dropped != 0 || s.Capacity != 3 {
		t.Fatalf("dropped %d capacity %d", s.Dropped, s.Capacity)
	}
	for i := 3; i <= 7; i++ {
		log.Info(fmt.Sprintf("m%d", i))
	}
	s = buf.Snapshot()
	if got := strings.Join(messages(s), ","); got != "m5,m6,m7" {
		t.Fatalf("after wrap, oldest first: %s", got)
	}
	if s.Dropped != 4 {
		t.Fatalf("dropped = %d, want 4", s.Dropped)
	}
	// The snapshot is a copy: later records don't change it.
	log.Info("m8")
	if got := strings.Join(messages(s), ","); got != "m5,m6,m7" {
		t.Fatalf("snapshot changed: %s", got)
	}
}

func TestCapacityConstantIsSmall(t *testing.T) {
	if Capacity != 2000 {
		t.Fatalf("Capacity = %d, want 2000", Capacity)
	}
	if Shared().Snapshot().Capacity != Capacity {
		t.Fatal("the shared buffer uses Capacity")
	}
}

func TestCapturesAtTheConfiguredLevelAndStderrStillGetsEverything(t *testing.T) {
	log, buf, out, lv := newTestLogger(10, slog.LevelWarn)
	log.Debug("dbg")
	log.Info("inf")
	log.Warn("wrn", "component", "test")
	log.Error("err", "error", errors.New("boom"))
	s := buf.Snapshot()
	if got := strings.Join(messages(s), ","); got != "wrn,err" {
		t.Fatalf("captured %s", got)
	}
	if s.Records[0].Level != "warn" || s.Records[1].Level != "error" {
		t.Fatalf("levels %s %s", s.Records[0].Level, s.Records[1].Level)
	}
	if v, _ := attr(s.Records[1], "error"); v != "boom" {
		t.Fatalf("error attr %q", v)
	}
	if s.Records[0].Time.IsZero() {
		t.Fatal("time not stored")
	}
	text := out.String()
	if !strings.Contains(text, "msg=wrn") || !strings.Contains(text, "msg=err") || strings.Contains(text, "msg=inf") {
		t.Fatalf("stderr: %s", text)
	}
	// A level change applies to both at once.
	lv.Set(slog.LevelDebug)
	log.Debug("dbg2")
	if got := messages(buf.Snapshot()); got[len(got)-1] != "dbg2" {
		t.Fatalf("after level change: %v", got)
	}
	if !strings.Contains(out.String(), "msg=dbg2") {
		t.Fatal("stderr missed dbg2")
	}
}

type secretValuer struct{}

func (secretValuer) LogValue() slog.Value { return slog.StringValue("hunter2-valuer") }

func TestRedactsSensitiveKeysInBufferAndStderr(t *testing.T) {
	log, buf, out, _ := newTestLogger(20, slog.LevelDebug)
	secrets := []string{"hunter2-password", "hash-$2a$10$abc", "sess-tok-123", "csrf-tok-456",
		"cookie-val", "Bearer abc.def", "s3cr3t", "api-key-1", "grouped-pass", "group-whole", "with-attrs-tok", "hunter2-valuer"}
	log.Info("login attempt",
		"username", "admin",
		"password", secrets[0],
		"password_hash", secrets[1],
		"session_id", secrets[2],
		"X-CSRF-Token", secrets[3],
		"Cookie", secrets[4],
		"Authorization", secrets[5],
		"clientSecret", secrets[6],
		"api_key", secrets[7],
		slog.Group("req", slog.String("path", "/api/x"), slog.Group("form", slog.String("newPassword", secrets[8]))),
		slog.Group("session", slog.String("id", secrets[9])),
		"token", secretValuer{},
	)
	log.With("auth_token", secrets[10]).WithGroup("g").Info("with attrs", "count", 3)

	s := buf.Snapshot()
	var all strings.Builder
	for _, r := range s.Records {
		all.WriteString(r.Message)
		for _, a := range r.Attrs {
			fmt.Fprintf(&all, " %s=%s", a.Key, a.Value)
		}
		all.WriteString("\n")
	}
	for _, sec := range secrets {
		if strings.Contains(all.String(), sec) {
			t.Errorf("buffer leaked %q:\n%s", sec, all.String())
		}
		if strings.Contains(out.String(), sec) {
			t.Errorf("stderr leaked %q:\n%s", sec, out.String())
		}
	}
	r := s.Records[0]
	if v, _ := attr(r, "username"); v != "admin" {
		t.Errorf("non-sensitive attr changed: %q", v)
	}
	if v, _ := attr(r, "req.path"); v != "/api/x" {
		t.Errorf("nested non-sensitive attr: %q", v)
	}
	for _, k := range []string{"password", "session_id", "req.form.newPassword", "session.id", "token"} {
		if v, ok := attr(r, k); !ok || v != Redacted {
			t.Errorf("%s = %q (present %v), want %s", k, v, ok, Redacted)
		}
	}
	r2 := s.Records[1]
	if v, _ := attr(r2, "auth_token"); v != Redacted {
		t.Errorf("WithAttrs attr not redacted: %q", v)
	}
	if v, _ := attr(r2, "g.count"); v != "3" {
		t.Errorf("WithGroup attr: %q", v)
	}
}

func TestIsSensitiveKey(t *testing.T) {
	for _, k := range []string{"password", "Password", "old_password", "passwd", "secret", "token", "csrfToken", "X-CSRF-Token",
		"cookie", "Set-Cookie", "authorization", "session", "session_id", "sessionID", "sessionid", "hops_session", "SessionKey",
		"api_key", "apiKey", "credentials", "private_key", "bearer", "bearer_token", "jwt", "id_jwt", "pass", "db_pass", "PassPhrase", "smtpPass"} {
		if !IsSensitiveKey(k) {
			t.Errorf("%q should be sensitive", k)
		}
	}
	for _, k := range []string{"component", "error", "path", "status", "user_id", "key", "hash", "host", "name", "level", "value",
		"session_count", "sessions", "sessionCount", "passive", "bypass", "compass", "passes", "intensity"} {
		if IsSensitiveKey(k) {
			t.Errorf("%q should not be sensitive", k)
		}
	}
}

func TestLongValuesAreTruncatedVisibly(t *testing.T) {
	log, buf, out, _ := newTestLogger(5, slog.LevelDebug)
	long := strings.Repeat("x", MaxValueBytes+500)
	log.Error("panic in handler", "stack", long)
	v, _ := attr(buf.Snapshot().Records[0], "stack")
	if len(v) >= len(long) || !strings.Contains(v, "truncated") {
		t.Fatalf("not truncated visibly: len %d", len(v))
	}
	if !strings.Contains(out.String(), long) {
		t.Fatal("stderr must keep the full value")
	}
}

func TestParseAndNameLevels(t *testing.T) {
	for in, want := range map[string]slog.Level{"debug": slog.LevelDebug, "INFO": slog.LevelInfo, "warn": slog.LevelWarn, "warning": slog.LevelWarn, "error": slog.LevelError} {
		got, ok := ParseLevel(in)
		if !ok || got != want {
			t.Errorf("ParseLevel(%q) = %v %v", in, got, ok)
		}
	}
	if _, ok := ParseLevel("loud"); ok {
		t.Error("unknown level accepted")
	}
	if LevelName(slog.LevelWarn) != "warn" || LevelName(slog.LevelDebug) != "debug" || LevelName(slog.LevelError+4) != "error" {
		t.Error("LevelName")
	}
}

func TestHandlerEnabledFollowsLevel(t *testing.T) {
	_, buf, _, lv := newTestLogger(5, slog.LevelError)
	h := NewHandler(slog.NewTextHandler(&bytes.Buffer{}, &slog.HandlerOptions{Level: lv}), buf, lv)
	if h.Enabled(context.Background(), slog.LevelWarn) {
		t.Fatal("warn enabled at error level")
	}
	if !h.Enabled(context.Background(), slog.LevelError) {
		t.Fatal("error not enabled")
	}
}

func TestPerRecordCapOnAttrCount(t *testing.T) {
	log, buf, out, _ := newTestLogger(5, slog.LevelDebug)
	args := []any{}
	for i := 0; i < 40; i++ {
		args = append(args, fmt.Sprintf("k%02d", i), i)
	}
	log.Info("many attrs", args...)
	r := buf.Snapshot().Records[0]
	if len(r.Attrs) != MaxAttrs+1 {
		t.Fatalf("kept %d attrs, want %d + the marker", len(r.Attrs), MaxAttrs)
	}
	last := r.Attrs[len(r.Attrs)-1]
	if last.Key != TruncatedKey || !strings.Contains(last.Value, "8 more attributes") {
		t.Fatalf("marker %+v", last)
	}
	if !strings.Contains(out.String(), "k39=39") {
		t.Fatal("stderr keeps every attr")
	}
}

func TestPerRecordCapOnTotalBytes(t *testing.T) {
	log, buf, _, _ := newTestLogger(5, slog.LevelDebug)
	big := strings.Repeat("y", MaxValueBytes)
	log.Info("big values", "a", big, "b", big, "c", big, "d", big, "e", big, "f", "small")
	r := buf.Snapshot().Records[0]
	total := len(r.Message)
	for _, a := range r.Attrs {
		total += len(a.Key) + len(a.Value)
	}
	if total > MaxRecordBytes+512 {
		t.Fatalf("record holds %d bytes, cap %d", total, MaxRecordBytes)
	}
	last := r.Attrs[len(r.Attrs)-1]
	if last.Key != TruncatedKey || !strings.Contains(last.Value, "more attributes") {
		t.Fatalf("marker %+v", last)
	}
}

func TestTruncationIsUTF8Safe(t *testing.T) {
	log, buf, _, _ := newTestLogger(5, slog.LevelDebug)
	// "é" is 2 bytes: with an odd prefix the cut lands mid-rune unless it backs off.
	long := "x" + strings.Repeat("é", MaxValueBytes)
	log.Info(long, "v", long)
	r := buf.Snapshot().Records[0]
	if !utf8.ValidString(r.Message) || !utf8.ValidString(r.Attrs[0].Value) {
		t.Fatal("truncated value is not valid UTF-8")
	}
	if !strings.Contains(r.Attrs[0].Value, "truncated") {
		t.Fatal("no truncation marker")
	}
}

func TestConcurrentLogging(t *testing.T) {
	log, buf, _, lv := newTestLogger(500, slog.LevelDebug)
	const goroutines, each = 32, 200
	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			l := log.With("g", g)
			for i := 0; i < each; i++ {
				l.Info("concurrent", "i", i, "password", "hunter2")
				if i%50 == 0 {
					_ = buf.Snapshot()
					lv.Set(slog.LevelDebug)
				}
			}
		}(g)
	}
	wg.Wait()
	s := buf.Snapshot()
	if len(s.Records) != 500 {
		t.Fatalf("records %d", len(s.Records))
	}
	if s.Dropped != goroutines*each-500 {
		t.Fatalf("dropped %d, want %d", s.Dropped, goroutines*each-500)
	}
	for _, r := range s.Records {
		if v, _ := attr(r, "password"); v != Redacted {
			t.Fatalf("password %q", v)
		}
	}
}

func TestSinkGetsRecordsButNotLocalOnlyOnes(t *testing.T) {
	log, buf, _, _ := newTestLogger(10, slog.LevelInfo)
	var mu sync.Mutex
	var got []Record
	buf.SetSink(func(r Record) {
		mu.Lock()
		got = append(got, r)
		mu.Unlock()
	})
	log.Info("to the sink", "password", "hunter2")
	log.InfoContext(LocalOnly(context.Background()), "kept on this computer")
	log.Debug("below the level")
	buf.SetSink(nil)
	log.Info("after the sink was removed")
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || got[0].Message != "to the sink" || got[0].SlogLevel() != slog.LevelInfo {
		t.Fatalf("sink got %+v", got)
	}
	if v, _ := attr(got[0], "password"); v != Redacted {
		t.Fatalf("the sink got an unredacted secret: %q", v)
	}
	if n := len(buf.Snapshot().Records); n != 3 {
		t.Fatalf("buffer has %d records, want 3 (local-only lines are still buffered)", n)
	}
}

func TestScrubsSecretsInsideTextEverywhere(t *testing.T) {
	log, buf, out, _ := newTestLogger(10, slog.LevelDebug)
	err := errors.New(`Get "http://admin:s3cret@nas.example.lan/api?token=abc123&page=2": dial tcp: refused`)
	log.Warn("status check failed for http://u:pw@x.example.lan/?api_key=K1", "error", err,
		"url", "https://ha.example.lan/auth?code=1&key=SIGKEY&sig=XYZ#access_token=AT",
		"header", "Authorization: Bearer abcdefghijkl", "note", "Bearer tokenvalue123")
	rec := buf.Snapshot().Records[0]
	all := rec.Message
	for _, a := range rec.Attrs {
		all += " " + a.Value
	}
	for _, secret := range []string{"s3cret", "abc123", "pw@", "K1", "SIGKEY", "XYZ", "=AT", "abcdefghijkl", "tokenvalue123"} {
		if strings.Contains(all, secret) {
			t.Errorf("buffer kept %q: %s", secret, all)
		}
		if strings.Contains(out.String(), secret) {
			t.Errorf("stderr kept %q: %s", secret, out.String())
		}
	}
	// What isn't a secret stays readable.
	for _, keep := range []string{"admin:[REDACTED]@nas.example.lan", "page=2", "code=1", "dial tcp: refused", "status check failed"} {
		if !strings.Contains(all, keep) {
			t.Errorf("lost %q: %s", keep, all)
		}
	}
}

func TestScrubTextLeavesOrdinaryTextAlone(t *testing.T) {
	for _, s := range []string{
		"Basic authentication is on", "status check failed", "a & b", "http://nas.example.lan:8080/path?page=2",
		"what? nothing", "bearer of good news",
	} {
		if got := ScrubText(s); got != s {
			t.Errorf("ScrubText(%q) = %q", s, got)
		}
	}
}

func TestSetSinkWithBacklogGivesEachRecordOnce(t *testing.T) {
	log, buf, _, _ := newTestLogger(100, slog.LevelDebug)
	log.Info("before 1")
	log.InfoContext(LocalOnly(context.Background()), "before local")
	log.Info("before 2")
	var mu sync.Mutex
	var seen []string
	var dropped uint64
	// Logging concurrently while connecting: every line is in the backlog or the sink, once.
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			log.Info(fmt.Sprintf("during %d", i))
		}
	}()
	buf.SetSinkWithBacklog(func(r Record) {
		mu.Lock()
		seen = append(seen, r.Message)
		mu.Unlock()
	}, func(recs []Record, d uint64) {
		for _, r := range recs {
			seen = append(seen, r.Message)
		}
		dropped = d
	})
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	count := map[string]int{}
	for _, m := range seen {
		count[m]++
	}
	if count["before 1"] != 1 || count["before 2"] != 1 || count["before local"] != 0 || dropped != 0 {
		t.Fatalf("backlog: %v dropped %d", count, dropped)
	}
	for i := 0; i < 200; i++ {
		if n := count[fmt.Sprintf("during %d", i)]; n != 1 {
			t.Fatalf("during %d seen %d times", i, n)
		}
	}
}

type urlish struct{ s string }

func (u urlish) String() string { return u.s }

func TestScrubsAnyValueWrittenAsText(t *testing.T) {
	log, buf, out, _ := newTestLogger(10, slog.LevelDebug)
	log.Info("fetched", "where", urlish{"http://u:pw1234@nas.example.lan/x?token=SECRETVAL"})
	rec := buf.Snapshot().Records[0]
	v, _ := attr(rec, "where")
	for _, secret := range []string{"pw1234", "SECRETVAL"} {
		if strings.Contains(v, secret) || strings.Contains(out.String(), secret) {
			t.Fatalf("kept %q: %s / %s", secret, v, out.String())
		}
	}
}

// Task 166: THE parameter rule, against the table the page's copy is tested with too.
func TestIsSensitiveParamTable(t *testing.T) {
	b, err := os.ReadFile("testdata/sensitive_params.json")
	if err != nil {
		t.Fatal(err)
	}
	var table struct {
		Parts     []string        `json:"parts"`
		Suffixes  []string        `json:"suffixes"`
		Words     []string        `json:"words"`
		Params    []string        `json:"params"`
		LastWords []string        `json:"lastWords"`
		Cases     map[string]bool `json:"cases"`
	}
	if err := json.Unmarshal(b, &table); err != nil {
		t.Fatal(err)
	}
	params := make([]string, 0, len(sensitiveParams))
	for p := range sensitiveParams {
		params = append(params, p)
	}
	sort.Strings(params)
	for what, pair := range map[string][2][]string{
		"parts": {table.Parts, sensitiveParts}, "suffixes": {table.Suffixes, sensitiveSuffixes},
		"words": {table.Words, sensitiveWords}, "params": {table.Params, params}, "lastWords": {table.LastWords, sensitiveLastWords},
	} {
		if !reflect.DeepEqual(pair[0], pair[1]) {
			t.Errorf("%s: testdata %v, logbuf %v", what, pair[0], pair[1])
		}
	}
	for name, want := range table.Cases {
		if got := IsSensitiveParam(name); got != want {
			t.Errorf("IsSensitiveParam(%q) = %v, want %v", name, got, want)
		}
	}
}

// Task 166 re-review S2: a removed parameter is named only when its name can't hold a key.
func TestIsPlainParamName(t *testing.T) {
	for name, want := range map[string]bool{
		"X-Plex-Token": true, "apikey": true, "api_key": true, "access_token": true, "sortKey": true,
		"passwd": true, "jwt": true, "client_secret": true, "pageToken": true, "sig": true,
		"apikeyAB12CD34EF56": false, "token_9f8e7d6c5b4a": false, "token_abcdefgh": false, "apikeyabcdef": false,
		"tokenXyzzyPlugh": false, "": false, "key%3D": false, "a b": false, strings.Repeat("token", 10): false,
	} {
		if got := IsPlainParamName(name); got != want {
			t.Errorf("IsPlainParamName(%q) = %v, want %v", name, got, want)
		}
	}
}
