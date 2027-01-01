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
	"slices"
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
func healthAddress(host string, port int) string { return healthURL(host, port).String() }

func healthURL(host string, port int) *url.URL {
	host = withoutBrackets(host)
	if a, err := netip.ParseAddr(host); host == "" || err == nil && a.IsUnspecified() {
		host = "127.0.0.1"
	}
	return &url.URL{Scheme: "http", Host: net.JoinHostPort(host, strconv.Itoa(port))}
}

// askHealth is Sys.Health.
func askHealth(host string, port int) (Health, error) { return askWith(healthClient(), host, port) }

func askWith(client *http.Client, host string, port int) (Health, error) {
	at := healthAddress(host, port)
	defer client.CloseIdleConnections()
	ask := healthURL(host, port)
	ask.Path = "/api/health"
	// HOPS answers to any address, but only to the names it knows, which one after --host may not be: so that is only called.
	res, err := client.Do(&http.Request{URL: ask, Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(port))}) // #nosec G107 -- this computer's own HOPS
	if err != nil {
		reason := why(err)
		if slow := net.Error(nil); errors.As(err, &slow) && slow.Timeout() {
			reason = "it took more than " + hopstime.DurationWords(client.Timeout)
		}
		return Health{}, &problem{"nothing answered at " + named(at) + ": " + reason, err}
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
	quietLimit  = time.Minute                    // without a good answer
	portLimit   = 2*time.Minute + 30*time.Second // the same, where macOS can keep the port from the new HOPS for a while
	askEvery    = 2 * time.Second
	sayEvery    = time.Minute      // while it is updating its data
	longUpdated = 10 * time.Minute // as HOPS's own "HOPS is updating" page
)

// WaitState is how far a HOPS got that waitFor gave up on.
type WaitState string

// The ways of not being ready.
const (
	Silent          WaitState = "silent"           // it didn't answer; another program at its port may have
	Answers         WaitState = "answers"          // it did, but not as a HOPS of this version that is ready
	StoppedUpdating WaitState = "stopped updating" // it was updating the data, and then didn't answer any more
	CantStart       WaitState = "can't start"      // it says it can't start safely on this data
)

// NotReady is a HOPS that was started and didn't get ready.
type NotReady struct {
	State   WaitState
	Address string // where it answered last, or was asked first
	Last    Health // its last answer, if any
	text    string
	cause   error
}

func (n *NotReady) Error() string { return n.text }
func (n *NotReady) Unwrap() error { return n.cause }

// waitFor waits until a HOPS that is a service, just started with this data folder and --host ("" is none), says that it is ok
// and the wanted version ("" is any). As long as quiet without a good answer is a *NotReady, but while it says that it is
// updating the data it has all the time it needs, and say gets a line a minute. Only ctx ends it early. l is this computer's.
//
// It is asked at the port HOPS last listened on, which it writes in the data folder and can change meanwhile, and at each of
// ports: the one saved in its settings, where it answers while it is updating. Another program may have those now, another
// HOPS even, so an answer only counts from a program of the service.
func waitFor(ctx context.Context, sys Sys, l Layout, service, data, host string, ports []int, version string, quiet time.Duration, say func(string)) error {
	var asked []int
	var answered int // the port of n's Address and Last
	var failures map[int]error
	var portErr error
	n := &NotReady{State: Silent}
	quietFrom := sys.Now()
	var saidAt time.Time
	saidLong := false
	for {
		if err := ctx.Err(); err != nil {
			return &problem{"stopped waiting for HOPS", err}
		}
		asked, portErr = askedPorts(data, ports)
		failures = map[int]error{}
		for _, port := range asked {
			h, err := askOurs(sys, service, host, port)
			if err != nil {
				failures[port] = err
				continue
			}
			now := sys.Now()
			answered, n.Address, n.Last = port, healthAddress(host, port), h
			switch h.Status {
			case "ok":
				n.State = Answers
				if version == "" || h.Version == version {
					if running, err := sys.Running(service); err != nil {
						failures[port] = err
					} else if running {
						return nil
					}
				}
			case "updating":
				n.State, quietFrom = StoppedUpdating, now
				if saidAt.IsZero() {
					say("HOPS is updating your data, which can take several minutes on a small computer.")
					saidAt = now
				} else if now.Sub(saidAt) >= sayEvery {
					so := time.Duration(h.Seconds) * time.Second
					say("HOPS is still updating your data (" + hopstime.DurationWords(so) + " so far).")
					saidAt = now
					if so >= longUpdated && !saidLong {
						say("This is taking longer than usual. To see what HOPS is doing, " + l.On.words().another() + " and type: " +
							string(l.On.words().serviceLog(l, l.On.bareName(service), true)))
						saidLong = true
					}
				}
			case "unavailable", "unsafe-to-start":
				n.State, n.text = CantStart, "HOPS started, but says that it can't start safely on this data"
				return n
			default:
				n.State = Answers
			}
		}
		if sys.Now().Sub(quietFrom) >= quiet {
			break
		}
		sys.Sleep(askEvery)
	}
	if n.Address == "" {
		n.Address = healthAddress(host, asked[0])
	}
	causes := []error{portErr}
	if n.State == Answers {
		n.text = answersText(l.On, n, version, quiet)
		if err := failures[answered]; err != nil {
			n.text += " (" + err.Error() + ")"
			causes = append(causes, err)
		}
	} else {
		n.text = silentText(n.State, host, asked, failures, quiet)
		for _, port := range asked {
			who, err := whoHas(sys, service, port, failures[port])
			n.text += who
			causes = append(causes, failures[port], err)
		}
	}
	running, err := sys.Running(service)
	switch {
	case err != nil:
		n.text += ". Whether its service is running couldn't be found out: " + err.Error()
	case !running:
		text := ". Its service isn't running"
		if windows, ok := sys.(interface{ starting(service string) bool }); ok && windows.starting(service) {
			text = ". Windows says that its service is still starting"
		}
		n.text += text
	}
	if portErr != nil {
		n.text += ". The port HOPS used last couldn't be read, so its usual one was tried: " + portErr.Error()
	}
	n.cause = errors.Join(append(causes, err)...)
	return n
}

// askedPorts is where HOPS may be listening. An error is beside them.
func askedPorts(data string, saved []int) ([]int, error) {
	last, err := lastPort(data)
	asked := []int{last}
	for _, p := range saved {
		if p > 0 && p <= 65535 && !slices.Contains(asked, p) {
			asked = append(asked, p)
		}
	}
	return asked, err
}

var (
	errOther = errors.New("what answers there isn't this HOPS")
	errWhose = errors.New("whose answer it is couldn't be found out")
)

// askOurs is Health, only from a program of the service.
func askOurs(sys Sys, service, host string, port int) (Health, error) {
	h, err := sys.Health(host, port)
	if err != nil {
		return Health{}, err
	}
	ours, err := sys.Listens(service, port)
	if err != nil {
		return Health{}, &problem{err.Error(), errors.Join(errWhose, err)}
	}
	if !ours {
		return Health{}, errOther
	}
	return h, nil
}

// silentText is where HOPS didn't answer, and how asking failed.
func silentText(state WaitState, host string, asked []int, failures map[int]error, quiet time.Duration) string {
	var where, how []string
	for _, port := range asked {
		where = append(where, healthAddress(host, port))
		if err := failures[port]; err != nil && !errors.Is(err, errOther) && !errors.Is(err, errWhose) { // whoHas says those
			how = append(how, err.Error())
		}
	}
	text := "HOPS"
	if state == StoppedUpdating {
		text += " was updating the data, and then"
	}
	text += " didn't answer at " + strings.Join(where, " or ") + " for " + hopstime.DurationWords(quiet)
	if len(how) > 0 {
		text += " (" + strings.Join(how, "; ") + ")"
	}
	return text
}

// whoHas is the program that has a port where HOPS didn't answer, "" when that is HOPS or none. failure is how asking there
// ended.
func whoHas(sys Sys, service string, port int, failure error) (string, error) {
	at := strconv.Itoa(port)
	holder, err := sys.PortHolder(port)
	if err != nil {
		return ". Which program has port " + at + " couldn't be found out: " + err.Error(), err
	}
	if holder == "" {
		switch {
		case errors.Is(failure, errOther): // a rule of the firewall can send a port on to a container or another computer
			return ". Something that isn't this HOPS answered at port " + at + ", but no program on this computer has that port", nil
		case errors.Is(failure, errWhose):
			return ". Something answered at port " + at + ", but whether that was this HOPS couldn't be found out: " + failure.Error(), nil
		}
		return "", nil
	}
	ours, err := sys.Listens(service, port)
	switch {
	case err != nil:
		return ". Port " + at + " is used by " + holder + ", and whether that is this HOPS couldn't be found out: " + err.Error(), err
	case ours:
		return "", nil
	}
	return ". Another program has port " + at + ": " + holder, nil
}

// answersText is how HOPS answered, when that isn't as it should.
func answersText(on System, n *NotReady, version string, quiet time.Duration) string {
	at := " at " + named(n.Address)
	switch {
	case n.Last.Status == "ok" && version != "" && n.Last.Version != version:
		return "HOPS " + n.Last.Version + " answers" + at + ", and not HOPS " + version
	case n.Last.Status == "ok":
		return "HOPS answers" + at + ", but " + on.words().manager() + " doesn't say that its service is running"
	case n.Last.Status != "":
		return "HOPS answers" + at + ", but wasn't ready within " + hopstime.DurationWords(quiet) + ": it says it is " + named(n.Last.Status)
	}
	const most = 200
	body := strings.Join(strings.Fields(n.Last.Body), " ")
	if len(body) > most {
		body = strings.ToValidUTF8(body[:most], "") + " ..."
	}
	return "HOPS was started, but what answers" + at + " isn't an answer of HOPS's: it says " + named(body)
}

// lastPort is the port HOPS last listened on, or its usual one before it ever has. One that can't be read is an error
// beside the usual one.
func lastPort(data string) (int, error) {
	file := filepath.Join(data, safemode.LastPortFile)
	f, err := os.OpenFile(file, os.O_RDONLY|dontWait, 0) // #nosec G304 -- a fixed name in the data folder
	if errors.Is(err, fs.ErrNotExist) {
		return safemode.DefaultPort, nil
	}
	if err != nil {
		return safemode.DefaultPort, couldnt("read", file, err)
	}
	defer func() { _ = f.Close() }() // it was only read
	if info, err := f.Stat(); err != nil {
		return safemode.DefaultPort, couldnt("look at", file, err)
	} else if !info.Mode().IsRegular() {
		return safemode.DefaultPort, &problem{named(file) + " isn't a file", fs.ErrInvalid}
	}
	const most = 16
	b, err := io.ReadAll(io.LimitReader(f, most+1))
	if err != nil {
		return safemode.DefaultPort, couldnt("read", file, err)
	}
	port, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || len(b) > most || port < 1 || port > 65535 {
		return safemode.DefaultPort, &problem{named(file) + " has no port number in it", fs.ErrInvalid}
	}
	return port, nil
}
