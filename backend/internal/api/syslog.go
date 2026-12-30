package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/logbuf"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
	"github.com/weaversgrainthorpe/HOPS/internal/syslogsend"
)

// Sending logs to the admin's own syslog server (Task 128): the settings are
// in Settings › Global settings › Send logs to a syslog server; the sender's
// state is on Settings › Logs (GET /api/logs, "syslog") and, while it fails,
// a warning notice where HOPS shows its other problems.

// SyslogConfig is the sender's configuration from the saved settings.
// Sending is On exactly when a server is saved (decision 4: no separate switch); the certificates are the
// saved list, one PEM each.
func SyslogConfig(svc *store.LiveSettings) syslogsend.Config {
	min, ok := logbuf.ParseLevel(svc.Text(settings.KeySyslogMinLevel))
	if !ok {
		min, _ = logbuf.ParseLevel("info")
	}
	return syslogsend.Config{
		Enabled:  svc.SyslogOn(),
		Host:     svc.Text(settings.KeySyslogServer),
		Port:     svc.Int(settings.KeySyslogPort),
		Protocol: svc.Text(settings.KeySyslogProtocol),
		MinLevel: min,
		CAPEM:    strings.Join(svc.SyslogCertificates(), "\n"),
	}
}

// SyslogKeys are the settings the sender follows.
var SyslogKeys = []string{
	settings.KeySyslogServer, settings.KeySyslogPort,
	settings.KeySyslogProtocol, settings.KeySyslogMinLevel, settings.KeySyslogCertificate,
}

// syslogSender is what the router needs of the sender.
type syslogSender interface {
	Status() syslogsend.Status
	Hostname() string
}

// SetSyslog connects the running sender (its state for Settings › Logs and
// the notice, and the host name for test lines).
func (r *Router) SetSyslog(s syslogSender) { r.syslog = s }

// syslogTesting allows one test line at a time.
var syslogTesting sync.Mutex

// syslogStatusJSON is the sender's state for GET /api/logs, or nil when
// sending is off (or HOPS has no sender).
func (r *Router) syslogStatusJSON() map[string]any {
	if r.syslog == nil {
		return nil
	}
	st := r.syslog.Status()
	if !st.Enabled {
		return nil
	}
	out := map[string]any{
		"target":   st.Target,
		"protocol": st.Protocol,
		"waiting":  st.Waiting,
		"dropped":  st.Dropped,
	}
	if st.MaybeLost > 0 {
		out["maybeLost"] = st.MaybeLost
	}
	if st.NotBackfilled > 0 {
		out["notBackfilled"] = st.NotBackfilled
	}
	if !st.LastSent.IsZero() {
		out["lastSentAt"] = hopstime.StampNano(st.LastSent)
	}
	if st.Failing() {
		out["failingSince"] = hopstime.StampNano(st.FailingSince)
		out["reason"] = st.Reason
		out["detail"] = st.Detail
	}
	return out
}

// syslogNoticeGrace is how long sending must have failed before the warning
// notice shows (longer than the first retry's backoff).
const syslogNoticeGrace = 15 * time.Second

var logsPageLink = &noticeLink{Href: "/settings/logs", Label: "Settings › Logs"}

// syslogNotice is the sticky warning while sending fails; it goes by itself
// once a line is sent again or sending is turned off.
func (r *Router) syslogNotice(now time.Time) (notice, bool) {
	if r.syslog == nil {
		return notice{}, false
	}
	st := r.syslog.Status()
	// A short grace: one failed attempt that the next retry fixes isn't worth a
	// warning on every page. Settings › Logs says it at once, so it is never
	// silent; the warning comes once it has lasted syslogNoticeGrace.
	if !st.Failing() || now.Sub(st.FailingSince) < syslogNoticeGrace {
		return notice{}, false
	}
	since := store.MomentMark // the page puts the moment there
	text := fmt.Sprintf("HOPS can't send its log to your syslog server %s (since %s: %s). %s "+
		"Lines written while it can't be reached may never arrive there, but HOPS's own log has them.",
		st.Target, since, st.Reason, waitingText(st))
	if st.MaybeLost > 0 {
		text += " " + counted.Words(int(st.MaybeLost), "line", "lines") + " sent over UDP while it refused may not have arrived."
	}
	return withMoment(notice{
		ID:     "syslog-failing",
		Text:   text + " HOPS keeps trying. " + plainerr.LogsHaveReason + ".",
		Level:  "warning",
		Sticky: true,
		Link:   logsPageLink,
	}, st.FailingSince), true
}

// waitingText: "120 lines waiting, 35 dropped."
func waitingText(st syslogsend.Status) string {
	s := counted.Words(st.Waiting, "line", "lines") + " waiting"
	if st.Dropped > 0 {
		s += ", " + counted.Text(int(st.Dropped)) + " dropped"
	}
	return s + "."
}

// handleSyslogTest serves POST /api/syslog/test (admin + CSRF): one test line
// to the SAVED server, port and protocol (whether or not sending is on), and
// what happened in words. HOPS sends only where the settings say.
func (r *Router) handleSyslogTest(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !syslogTesting.TryLock() {
		writeJSONError(w, "A test line is already being sent. Wait a moment, then try again.", http.StatusTooManyRequests)
		return
	}
	defer syslogTesting.Unlock()
	host := ""
	if r.syslog != nil {
		host = r.syslog.Hostname()
	}
	cfg := SyslogConfig(r.settings)
	res := syslogsend.SendTest(req.Context(), cfg, host)
	// The result is logged on this computer only: a test is not a log line to send.
	slog.InfoContext(logbuf.LocalOnly(req.Context()), "syslog: test line", "component", "syslog",
		"server", cfg.Target(), "protocol", cfg.Protocol, "sent", res.OK, "result", res.Text)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, res)
}
