package selfinstall

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
)

// Health is a HOPS's answer about itself.
type Health struct {
	Status  string // ok, updating, unavailable, unsafe-to-start, busy or degraded; "" when it isn't an answer of HOPS
	Version string // "" while it is updating, or can't start
	Seconds int64  // how long it has been updating
	Body    string // the answer as it came, at most 64 KB of it
}

const mostOfHealth = 64 << 10

// healthClient asks one question at a time: it takes 5 seconds at most, never goes through a proxy (which would look for
// HOPS from another computer) and never to another address that the answer names.
func healthClient() *http.Client {
	return &http.Client{
		Timeout:       5 * time.Second,
		Transport:     &http.Transport{Proxy: nil, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// healthAddress is where a HOPS that listens on host and port is asked. One that listens everywhere is asked on this
// computer's own address.
func healthAddress(host string, port int) string {
	host = withoutBrackets(host)
	if a, err := netip.ParseAddr(host); host == "" || err == nil && a.IsUnspecified() {
		host = "127.0.0.1"
	}
	at := url.URL{Scheme: "http", Host: net.JoinHostPort(host, strconv.Itoa(port))}
	return at.String()
}

// askHealth is Sys.Health.
func askHealth(host string, port int) (Health, error) { return askWith(healthClient(), host, port) }

func askWith(client *http.Client, host string, port int) (Health, error) {
	at := healthAddress(host, port)
	defer client.CloseIdleConnections()
	res, err := client.Get(at + "/api/health") // #nosec G107 -- this computer's own HOPS
	if err != nil {
		reason := why(err)
		if slow := net.Error(nil); errors.As(err, &slow) && slow.Timeout() {
			reason = "it took more than " + hopstime.DurationWords(client.Timeout)
		}
		return Health{}, &problem{"nothing answered at " + at + ": " + reason, err}
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, mostOfHealth))
	if err != nil {
		return Health{}, &problem{"the answer from " + at + " stopped halfway: " + why(err), err}
	}
	h := Health{Body: string(body)}
	var said struct {
		Status  string `json:"status"`
		Version string `json:"version"`
		Seconds int64  `json:"seconds"`
	}
	if err := json.Unmarshal(body, &said); err != nil {
		said.Status = "" // it isn't HOPS's answer, which the empty Status says
	}
	switch said.Status {
	case "ok", "updating", "unavailable", "unsafe-to-start", "busy", "degraded":
		h.Status, h.Version, h.Seconds = said.Status, said.Version, said.Seconds
	}
	return h, nil
}

const (
	quietLimit  = time.Minute // without a good answer
	askEvery    = 2 * time.Second
	sayEvery    = time.Minute      // while it is updating its data
	longUpdated = 10 * time.Minute // as HOPS's own "HOPS is updating" page
)

// WaitState is how far a HOPS got that WaitNew gave up on.
type WaitState string

// The ways of not being ready.
const (
	Silent          WaitState = "silent"           // nothing answered
	Answers         WaitState = "answers"          // something did, but not a HOPS of this version that is ready
	StoppedUpdating WaitState = "stopped updating" // it was updating the data, and then didn't answer any more
	CantStart       WaitState = "can't start"      // it says it can't start safely on this data
)

// NotReady is a HOPS that was started and didn't get ready.
type NotReady struct {
	State   WaitState
	Address string // where it was asked last
	Last    Health // its last answer, if any
	text    string
	cause   error
}

func (n *NotReady) Error() string { return n.text }
func (n *NotReady) Unwrap() error { return n.cause }

// WaitNew waits until the installed HOPS, just started with this data folder and --host ("" is none), says that it is ok
// and the wanted version ("" is any). 60 seconds without a good answer is a *NotReady, but while it says that it is
// updating the data it has all the time it needs, and say gets a line a minute. It is asked at the port HOPS writes in
// its data folder when it listens, which changes when another one was saved in Settings. Only ctx ends it early.
func WaitNew(ctx context.Context, sys Sys, data, host, version string, say func(string)) error {
	return waitFor(ctx, sys, ourService, data, host, version, say)
}

// waitFor is WaitNew for a service of any name.
func waitFor(ctx context.Context, sys Sys, service, data, host, version string, say func(string)) error {
	var last Health
	var lastErr, portErr error
	var at string
	state := Silent
	quietFrom := sys.Now()
	var saidAt time.Time
	saidLong := false
	for {
		if err := ctx.Err(); err != nil {
			return &problem{"stopped waiting for HOPS", err}
		}
		var port int
		port, portErr = lastPort(data)
		at = healthAddress(host, port)
		var h Health
		h, lastErr = sys.Health(host, port)
		now := sys.Now()
		if lastErr == nil {
			last = h
			switch h.Status {
			case "ok":
				state = Answers
				if version == "" || h.Version == version {
					var running bool
					if running, lastErr = sys.Running(service); running && lastErr == nil {
						return nil
					}
				}
			case "updating":
				state, quietFrom = StoppedUpdating, now
				if saidAt.IsZero() {
					say("HOPS is updating your data, which can take several minutes on a small computer.")
					saidAt = now
				} else if now.Sub(saidAt) >= sayEvery {
					so := time.Duration(h.Seconds) * time.Second
					say("HOPS is still updating your data (" + hopstime.DurationWords(so) + " so far).")
					saidAt = now
					if so >= longUpdated && !saidLong {
						say("This is taking longer than usual. To see what HOPS is doing, open another terminal window on this computer and type: sudo journalctl -u " +
							strings.TrimSuffix(service, ".service") + " -f")
						saidLong = true
					}
				}
			case "unavailable", "unsafe-to-start":
				return &NotReady{State: CantStart, Address: at, Last: h, text: "HOPS started, but says that it can't start safely on this data"}
			default:
				state = Answers
			}
		}
		if now.Sub(quietFrom) >= quietLimit {
			break
		}
		sys.Sleep(askEvery)
	}
	n := &NotReady{State: state, Address: at, Last: last}
	running, runErr := sys.Running(service)
	n.cause = errors.Join(lastErr, runErr, portErr)
	n.text = notReadyText(n, version, lastErr)
	switch {
	case runErr != nil:
		n.text += ". Whether its service is running couldn't be found out: " + runErr.Error()
	case !running:
		n.text += ". Its service isn't running"
	}
	if portErr != nil {
		n.text += ". The port HOPS used last couldn't be read, so its usual one was tried: " + portErr.Error()
	}
	return n
}

// notReadyText is what happened, without the state of the service.
func notReadyText(n *NotReady, version string, lastErr error) string {
	limit := hopstime.DurationWords(quietLimit)
	detail := ""
	if lastErr != nil {
		detail = " (" + lastErr.Error() + ")"
	}
	switch {
	case n.State == Silent:
		return "HOPS didn't answer at " + n.Address + " for " + limit + detail
	case n.State == StoppedUpdating:
		return "HOPS was updating the data, and then didn't answer at " + n.Address + " for " + limit + detail
	case n.Last.Status == "ok" && version != "" && n.Last.Version != version:
		return "HOPS " + n.Last.Version + " answers at " + n.Address + ", and not HOPS " + version + detail
	case n.Last.Status == "ok":
		return "a HOPS answers at " + n.Address + ", but it isn't certain that it is the installed one" + detail
	case n.Last.Status != "":
		return "HOPS answers at " + n.Address + ", but wasn't ready within " + limit + ": it says it is " + named(n.Last.Status) + detail
	}
	const most = 200
	body := strings.Join(strings.Fields(n.Last.Body), " ")
	if len(body) > most {
		body = strings.ToValidUTF8(body[:most], "") + " ..."
	}
	return "what answers at " + n.Address + " isn't HOPS: it says " + named(body) + detail
}

// lastPort is the port HOPS last listened on, or its usual one before it ever has. One that can't be read is an error
// beside the usual one.
func lastPort(data string) (int, error) {
	file := filepath.Join(data, safemode.LastPortFile)
	b, err := os.ReadFile(file) // #nosec G304 -- a fixed name in the data folder
	if errors.Is(err, fs.ErrNotExist) {
		return safemode.DefaultPort, nil
	}
	if err != nil {
		return safemode.DefaultPort, couldnt("read", file, err)
	}
	port, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || port < 1 || port > 65535 {
		return safemode.DefaultPort, &problem{named(file) + " has no port number in it", fs.ErrInvalid}
	}
	return port, nil
}
