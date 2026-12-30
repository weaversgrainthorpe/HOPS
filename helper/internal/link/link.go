// Package link is the HOPS helper's one connection to its HOPS: outbound
// from the helper, so nothing on this computer listens on the network.
//
// The helper pairs once with a one-time code (Pair), then keeps a
// long-lived command stream open (GET /api/helpers/link, one JSON command
// per line) and sends everything back as reports (POST /api/helpers/report):
// hello first after each connect, action listings, and run output in
// batches of at most 100 ms per run. HOPS acknowledges a report with 204;
// output it has not acknowledged is sent again, from the runner's own
// capped copy, once the link is back. The wire format is fixed in the 3.2
// plan ("Wire protocol").
package link

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/actions"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/runner"
)

// ProtocolVersion is the link protocol this helper speaks (hello.link).
const ProtocolVersion = 1

// UntrustedText is what a helper says when HOPS's https certificate isn't
// trusted on this computer.
const UntrustedText = "HOPS's certificate isn't trusted on this computer. Use HOPS's own http address for helpers (Settings › HOPS helpers)."

var (
	// ErrRemoved: HOPS no longer knows this helper (it was removed there,
	// or this HOPS never paired it). The helper stops trying.
	ErrRemoved = errors.New("HOPS no longer knows this helper: it was removed in Settings › HOPS helpers. " +
		"Run the install command from HOPS again (Settings › HOPS helpers › Add a computer) to link it.")
	// ErrCodeInvalid: the pairing code is unknown, used or expired.
	ErrCodeInvalid = errors.New("This command has been used or is over an hour old. " +
		"Get a new one in HOPS: Settings › HOPS helpers › Add a computer.")
	// ErrUntrustedCert: HOPS's https certificate isn't trusted here. The
	// error returned wraps the certificate error; errors.Is matches this.
	ErrUntrustedCert = errors.New(UntrustedText)
	// ErrUnreachable: HOPS couldn't be reached at all (no answer, not a
	// refusal). The errors returned wrap it; errors.Is matches this.
	ErrUnreachable = errors.New("can't reach HOPS")
	// ErrEstablished: Unpair refused because HOPS keeps a computer that
	// has already linked to it (it is removed in Settings › HOPS helpers).
	ErrEstablished = errors.New("HOPS keeps a computer that has already linked to it")
	// ErrNotKnown: Unpair refused because HOPS doesn't know this helper's
	// pairing (helper-removed). Not the ErrRemoved wording: after a failed
	// first install the helper was just paired, so this is a refusal to
	// tell; at uninstall it means HOPS no longer takes that pairing.
	ErrNotKnown = errors.New("HOPS didn't accept this computer's pairing")
)

// untrustedError carries the certificate error under the spec wording.
type untrustedError struct{ err error }

func (e *untrustedError) Error() string        { return UntrustedText + " (" + e.err.Error() + ")" }
func (e *untrustedError) Unwrap() error        { return e.err }
func (e *untrustedError) Is(target error) bool { return target == ErrUntrustedCert }

// Hello is what the helper tells HOPS about itself after each connect.
// Name (the computer's name) is sent only when pairing.
type Hello struct {
	Version string `json:"version"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
	Account string `json:"account"`
	Folder  string `json:"folder"`
	Link    int    `json:"link"`
	// Runs are the runs HOPS asked for whose end HOPS hasn't yet
	// acknowledged: still running, or ended with the end still to send.
	// HOPS can end any other run it thinks is live on this helper.
	Runs []string `json:"runs"`
	Name string   `json:"-"`
	// HelperID and Secret, used only when pairing, are this computer's
	// current pairing (a new install line, or a Move line, on a computer
	// already linked): Pair sends the id and a proof that it holds the
	// secret (MoveProof, signed with a key derived from the secret), never
	// the secret itself, and HOPS keeps that helper, with a new secret,
	// instead of adding another.
	HelperID string `json:"-"`
	Secret   string `json:"-"`
}

// Event is one item of a run's output as reported to HOPS. Seq is the
// runner's: HOPS drops what it has already taken by Seq.
type Event struct {
	RunID string          `json:"runId"`
	Seq   uint64          `json:"seq"`
	Kind  string          `json:"kind"` // out | err | end
	Line  string          `json:"line,omitempty"`
	End   *runner.EndInfo `json:"end,omitempty"`
}

// command is one line of the link.
type command struct {
	Type             string `json:"type"`
	ID               string `json:"id"`
	RunID            string `json:"runId"`
	Action           string `json:"action"`
	StopAfterSeconds *int64 `json:"stopAfterSeconds"`
}

const (
	defaultSilence = 60 * time.Second // no line for this long: the link is lost
	stableLink     = 30 * time.Second // a link up this long resets the backoff
	batchWait      = 100 * time.Millisecond
	batchBytes     = 64 << 10
	requestTimeout = 30 * time.Second
	keepRunIDs     = 15 * time.Minute // a finished run's id is remembered this long
	maxRunID       = 128
)

// newHTTP is the client used when none is given: normal certificate trust,
// no overall time limit (the link is long-lived), but HOPS must answer
// within 30 s.
func newHTTP() *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.ResponseHeaderTimeout = requestTimeout
	return &http.Client{Transport: tr}
}

// pairHTTP is the client Pair uses.
var pairHTTP = newHTTP()

// baseURL checks hops is an http(s) address and drops a trailing slash.
func baseURL(hops string) (string, error) {
	u, err := url.Parse(hops)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("%q isn't a HOPS address: it must start with http:// or https://", hops)
	}
	return strings.TrimRight(hops, "/"), nil
}

// netErr words a failure to reach HOPS (NetWords), picking out an
// untrusted certificate.
func netErr(hops string, err error) error {
	var (
		cve *tls.CertificateVerificationError
		uae x509.UnknownAuthorityError
		cie x509.CertificateInvalidError
		he  x509.HostnameError
	)
	if errors.As(err, &cve) || errors.As(err, &uae) || errors.As(err, &cie) || errors.As(err, &he) {
		return &untrustedError{err}
	}
	return Unreachable(hops, err)
}

// statusErr turns a refusal from HOPS into an error: a 401 saying
// helper-removed is ErrRemoved.
func statusErr(resp *http.Response) error {
	_, err := refusal(resp)
	return err
}

// refusal reads HOPS's error code ("" if none) and words the refusal: HOPS's
// own message when it sent one, else the web status and any code.
func refusal(resp *http.Response) (code string, err error) {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var e struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	json.Unmarshal(body, &e)
	if resp.StatusCode == http.StatusUnauthorized && e.Error == "helper-removed" {
		return e.Error, ErrRemoved
	}
	msg := e.Message
	if msg == "" {
		msg = "HOPS answered " + resp.Status
		if e.Error != "" {
			msg += ": " + e.Error
		}
	}
	return e.Error, errors.New(msg)
}

// MoveKey is this helper's Move key: Ed25519 from the seed HMAC-SHA256
// keyed by the secret over "hops-helper-move-key-v2". HOPS keeps only its
// public half, so nothing HOPS stores (not even a copy of its database)
// can sign a Move. The server's helpers.MoveKey pins the same derivation
// (TestMoveKeyVector there, TestMoveProofVector here).
func MoveKey(secret string) ed25519.PrivateKey {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("hops-helper-move-key-v2"))
	return ed25519.NewKeyFromSeed(mac.Sum(nil))
}

// MoveProof proves this helper holds its secret without sending it
// (ruling I), when it pairs again (a new install line, or a Move to HOPS's
// new address): hex Ed25519 signature, with MoveKey(secret), of
// "hops-helper-move-v2 " + the code as sent. Bound to that code, so it
// can't be replayed.
func MoveProof(secret, code string) string {
	return hex.EncodeToString(ed25519.Sign(MoveKey(secret), []byte("hops-helper-move-v2 "+code)))
}

// Pair exchanges a one-time pairing code for this helper's id and secret.
// It stores nothing: keeping them is the caller's job. When hello carries
// the helper's current id and secret (both), the id and MoveProof are
// sent (never the secret), so HOPS keeps the same helper (its tiles keep
// working) and rotates the secret.
func Pair(ctx context.Context, hops, code string, hello Hello) (helperID, secret string, err error) {
	base, err := baseURL(hops)
	if err != nil {
		return "", "", err
	}
	name := hello.Name
	if name == "" {
		if name, err = os.Hostname(); err != nil {
			return "", "", fmt.Errorf("finding this computer's name: %w", err)
		}
	}
	fields := map[string]string{
		"code": code, "name": name, "os": hello.OS, "arch": hello.Arch,
		"account": hello.Account, "version": hello.Version, "folder": hello.Folder,
	}
	if hello.HelperID != "" && hello.Secret != "" {
		fields["helperId"], fields["moveProof"] = hello.HelperID, MoveProof(hello.Secret, code)
	}
	body, err := json.Marshal(fields)
	if err != nil {
		return "", "", err
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/helpers/pair", bytes.NewReader(body))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := pairHTTP.Do(req)
	if err != nil {
		return "", "", netErr(hops, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		code, err := refusal(resp)
		if resp.StatusCode == http.StatusUnauthorized && code == "code-invalid" {
			return "", "", ErrCodeInvalid
		}
		return "", "", err
	}
	var got struct {
		HelperID string `json:"helperId"`
		Secret   string `json:"secret"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&got); err != nil {
		return "", "", fmt.Errorf("HOPS's answer to pairing isn't readable: %w", err)
	}
	if got.HelperID == "" || got.Secret == "" {
		return "", "", errors.New("HOPS's answer to pairing has no helper id or secret")
	}
	return got.HelperID, got.Secret, nil
}

// Unpair takes this helper back out of HOPS (POST /api/helpers/unpair,
// with its own credential): a first install that paired, then failed, so
// the computer isn't left in Settings › HOPS helpers. HOPS answers 204.
func Unpair(ctx context.Context, hops, helperID, secret string) error {
	base, err := baseURL(hops)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/helpers/unpair", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "HOPS-Helper "+helperID+"."+secret)
	resp, err := pairHTTP.Do(req)
	if err != nil {
		return netErr(hops, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNoContent {
		return nil
	}
	code, err := refusal(resp)
	if resp.StatusCode == http.StatusConflict && code == "established" {
		// HOPS removes only a helper that has never linked or reported.
		return ErrEstablished
	}
	if errors.Is(err, ErrRemoved) {
		err = ErrNotKnown
	}
	return err
}

// Client keeps the link to one HOPS and runs what it asks.
type Client struct {
	HOPS     string // HOPS's address for helpers
	HelperID string
	Secret   string
	Runner   *runner.Runner
	Folder   func() string // the HOPS actions folder
	Hello    Hello         // sent after each connect; Link and Folder are filled in
	HTTP     *http.Client  // nil: normal certificate trust
	Now      func() time.Time
	// TimeScale divides stopAfterSeconds. It is 1 (or 0) except under a
	// dev build's --test-time-scale.
	TimeScale float64
	// Logf writes the helper's log; nil is log.Printf.
	Logf func(format string, args ...any)

	// Timings; tests shorten them.
	tick       time.Duration // how often the silence watchdog looks
	silence    time.Duration // no line for this long: the link is lost
	backoffMin time.Duration // reconnect waits start here and double
	backoffMax time.Duration
	retry      time.Duration // first wait before sending a run's output again
	goos       string
	// sleep waits d or until ctx ends (false); tests record the waits.
	sleep func(ctx context.Context, d time.Duration) bool

	initOnce sync.Once
	mu       sync.Mutex
	up       chan struct{} // closed while the link is up (hello taken)
	isUp     bool
	runs     map[string]*runState // by HOPS's runId
	removed  chan struct{}
	rmOnce   sync.Once
}

// runState is one run HOPS asked for.
type runState struct {
	hopsID   string
	runnerID string          // "" when it couldn't be started at all
	failed   *runner.EndInfo // its end, when runnerID is ""
	finished time.Time       // when HOPS took its end; zero before
}

func (c *Client) init() {
	c.initOnce.Do(func() {
		if c.HTTP == nil {
			c.HTTP = newHTTP()
		}
		if c.Now == nil {
			c.Now = time.Now
		}
		if c.TimeScale <= 0 {
			c.TimeScale = 1
		}
		if c.Logf == nil {
			c.Logf = log.Printf
		}
		if c.tick == 0 {
			c.tick = time.Second
		}
		if c.silence == 0 {
			c.silence = defaultSilence
		}
		if c.backoffMin == 0 {
			c.backoffMin = time.Second
		}
		if c.backoffMax == 0 {
			c.backoffMax = 60 * time.Second
		}
		if c.retry == 0 {
			c.retry = time.Second
		}
		if c.goos == "" {
			c.goos = runtime.GOOS
		}
		if c.sleep == nil {
			c.sleep = func(ctx context.Context, d time.Duration) bool {
				t := time.NewTimer(d)
				defer t.Stop()
				select {
				case <-ctx.Done():
					return false
				case <-c.removed:
					return false
				case <-t.C:
					return true
				}
			}
		}
		c.up = make(chan struct{})
		c.runs = map[string]*runState{}
		c.removed = make(chan struct{})
	})
}

func (c *Client) base() string { return strings.TrimRight(c.HOPS, "/") }

func (c *Client) auth(req *http.Request) {
	req.Header.Set("Authorization", "HOPS-Helper "+c.HelperID+"."+c.Secret)
}

func (c *Client) folder() string {
	if c.Folder == nil {
		return ""
	}
	return c.Folder()
}

func (c *Client) markRemoved() { c.rmOnce.Do(func() { close(c.removed) }) }

func (c *Client) setUp(on bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if on == c.isUp {
		return
	}
	c.isUp = on
	if on {
		close(c.up)
	} else {
		c.up = make(chan struct{})
	}
}

// waitUp waits for the link to be up. False: the helper is stopping.
func (c *Client) waitUp(ctx context.Context) bool {
	c.mu.Lock()
	up := c.up
	c.mu.Unlock()
	select {
	case <-up:
		return true
	case <-ctx.Done():
		return false
	case <-c.removed:
		return false
	}
}

// Run keeps the link up, reconnecting with backoff (1 s doubling to 60 s),
// until ctx ends or HOPS says this helper was removed (ErrRemoved). The
// backoff starts again from 1 s only after a link that stayed up for 30 s,
// so a link HOPS takes and drops at once (two computers sharing one
// helper's secret, say) backs off like any other failure. Every failure is
// logged once per backoff step; at the shortest wait, the same failure
// again is not logged again.
func (c *Client) Run(ctx context.Context) error {
	c.init()
	if _, err := baseURL(c.HOPS); err != nil {
		return err
	}
	stable := time.Duration(float64(stableLink) / c.TimeScale)
	wait := c.backoffMin
	last := ""
	for {
		upSince, err := c.session(ctx)
		select {
		case <-c.removed:
			err = ErrRemoved
		default:
		}
		if errors.Is(err, ErrRemoved) {
			c.markRemoved()
			c.Logf("%v", ErrRemoved)
			return ErrRemoved
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !upSince.IsZero() && c.Now().Sub(upSince) >= stable {
			wait = c.backoffMin
			last = ""
		}
		msg := err.Error()
		if words := UnreachableWords(err); words != "" {
			msg = words // the address is already in the line
		}
		if msg != last || wait > c.backoffMin && wait < c.backoffMax {
			c.Logf("The link to HOPS at %s is down: %s Trying again in %s.", c.HOPS, sentence(msg), wait)
			last = msg
		}
		if !c.sleep(ctx, wait) {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			continue // removed: reported at the top
		}
		if wait *= 2; wait > c.backoffMax {
			wait = c.backoffMax
		}
	}
}

// sentence ends msg with a full stop.
func sentence(msg string) string {
	if strings.HasSuffix(msg, ".") || strings.HasSuffix(msg, "?") {
		return msg
	}
	return msg + "."
}

// session is one connection: hello, then commands until the link ends.
// upSince is when HOPS took the hello (zero if it never did).
func (c *Client) session(ctx context.Context) (upSince time.Time, err error) {
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(sctx, http.MethodGet, c.base()+"/api/helpers/link", nil)
	if err != nil {
		return time.Time{}, err
	}
	c.auth(req)
	req.Header.Set("Accept", "application/x-ndjson")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return time.Time{}, netErr(c.HOPS, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return time.Time{}, statusErr(resp)
	}
	if mt, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); mt != "application/x-ndjson" {
		return time.Time{}, fmt.Errorf("%s isn't answering as HOPS (it sent %q, not a HOPS link); "+
			"the address for helpers must be HOPS's own, not a sign-in page", c.HOPS, resp.Header.Get("Content-Type"))
	}

	// Times keep their monotonic reading, so a wall-clock step back never
	// blinds the silence check.
	var lastLine atomic.Pointer[time.Time]
	mark := func() { t := c.Now(); lastLine.Store(&t) }
	mark()

	h := c.Hello
	h.Link = ProtocolVersion
	h.Folder = c.folder()
	h.Runs = c.unfinished()
	if err := c.report(sctx, map[string]any{"hello": h}); err != nil {
		if errors.Is(err, ErrRemoved) {
			return time.Time{}, err
		}
		return time.Time{}, fmt.Errorf("HOPS didn't take the hello: %w", err)
	}
	upSince = c.Now()
	c.setUp(true)
	defer c.setUp(false)
	c.Logf("Linked to HOPS at %s.", c.HOPS)

	var silent atomic.Bool
	go func() {
		t := time.NewTicker(c.tick)
		defer t.Stop()
		for {
			select {
			case <-sctx.Done():
				return
			case <-c.removed:
				cancel()
				return
			case <-t.C:
				if c.Now().Sub(*lastLine.Load()) >= c.silence {
					silent.Store(true)
					cancel()
					return
				}
			}
		}
	}()

	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 4096), 1<<20)
	for sc.Scan() {
		mark()
		c.handle(ctx, sc.Bytes())
	}
	switch {
	case silent.Load():
		return upSince, fmt.Errorf("nothing came from HOPS for %s", c.silence)
	case sc.Err() != nil && ctx.Err() == nil:
		return upSince, fmt.Errorf("the link broke: %w", sc.Err())
	}
	return upSince, errors.New("HOPS closed the link")
}

// report posts one report. HOPS answers 2xx (204) when it took it.
func (c *Client) report(ctx context.Context, body any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base()+"/api/helpers/report", bytes.NewReader(b))
	if err != nil {
		return err
	}
	c.auth(req)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return netErr(c.HOPS, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 == 2 {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil
	}
	return statusErr(resp)
}

// handle acts on one line of the link. ctx is the Run's, so runs outlive
// the connection that started them.
func (c *Client) handle(ctx context.Context, line []byte) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return
	}
	var cmd command
	if err := json.Unmarshal(line, &cmd); err != nil {
		c.Logf("HOPS sent a command this helper can't read (%v); it was ignored.", err)
		return
	}
	switch cmd.Type {
	case "ping":
	case "list":
		go c.list(ctx, cmd.ID)
	case "run":
		c.startRun(ctx, cmd)
	case "stop":
		c.stop(cmd.RunID)
	default:
		c.Logf("HOPS sent a command this helper doesn't know (%q); it was ignored. Is the helper older than HOPS?", cmd.Type)
	}
}

// list reports the actions folder's listing.
func (c *Client) list(ctx context.Context, id string) {
	l, err := actions.List(c.folder(), c.goos)
	if err != nil && l.FolderError == "" {
		l.FolderError = "The HOPS helper couldn't list the folder: " + err.Error()
	}
	if l.Detail != "" {
		c.Logf("Couldn't list the HOPS actions folder %s: %s", l.Folder, l.Detail)
	}
	for _, ig := range l.Ignored {
		if ig.Detail != "" {
			c.Logf("Couldn't read %s in the HOPS actions folder %s: %s", ig.File, l.Folder, ig.Detail)
		}
	}
	err = c.report(ctx, map[string]any{"actions": map[string]any{"id": id, "listing": l}})
	switch {
	case errors.Is(err, ErrRemoved):
		c.markRemoved()
	case err != nil && ctx.Err() == nil:
		c.Logf("Couldn't send the actions list to HOPS: %v", err)
	}
}

// startRun runs the action HOPS named, by name, from the actions folder
// only. A name that isn't an action there ends missing-action; a script
// other users can change ends could-not-start with the reason.
func (c *Client) startRun(ctx context.Context, cmd command) {
	if cmd.RunID == "" || len(cmd.RunID) > maxRunID {
		c.Logf("HOPS asked for a run without a usable run id; nothing was run.")
		return
	}
	c.mu.Lock()
	if c.runs[cmd.RunID] != nil {
		c.mu.Unlock()
		c.Logf("HOPS asked again for run %s, which this helper already has; nothing new was started.", cmd.RunID)
		return
	}
	rs := &runState{hopsID: cmd.RunID}
	c.runs[cmd.RunID] = rs
	c.pruneLocked()
	c.mu.Unlock()

	folder := c.folder()
	a := actions.Action{Name: cmd.Action} // no File: it ends missing-action
	if l, err := actions.List(folder, c.goos); err == nil {
		same := func(name string) bool {
			return name == cmd.Action || (c.goos != "linux" && strings.EqualFold(name, cmd.Action))
		}
		found := false
		for _, x := range l.Actions {
			if same(x.Name) {
				a, found = x, true
				break
			}
		}
		// A script other users can change is listed as ignored, not as an
		// action. It still exists, so name its file: the runner's trust
		// check then ends the run could-not-start with the sentence that
		// says why and how to fix it, not "has no script called".
		for _, ig := range l.Ignored {
			if found {
				break
			}
			if ig.Reason == actions.ReasonOthersCanChange && same(actions.NameOf(ig.File)) {
				a, found = actions.Action{Name: actions.NameOf(ig.File), File: ig.File}, true
			}
		}
	}
	var stopAfter time.Duration
	if s := cmd.StopAfterSeconds; s != nil && *s > 0 {
		stopAfter = time.Duration(float64(*s) * float64(time.Second) / c.TimeScale)
	}
	id, _, err := c.Runner.Start(cmd.RunID, a, folder, stopAfter)
	if err != nil {
		why := "The HOPS helper couldn't start the script. Try again; if it keeps happening, " + c.Runner.LogWords() + " says why."
		if errors.Is(err, runner.ErrTooManyRuns) {
			why = fmt.Sprintf("This computer is already running %d scripts for HOPS, so this one didn't start. Wait for one to finish, then try again.", runner.DefaultMaxRunning)
		}
		rs.failed = &runner.EndInfo{Status: runner.StatusCouldNotStart, Reason: why}
		c.Logf("HOPS asked to run %q (run %s); it couldn't start: %v", cmd.Action, cmd.RunID, err)
	} else {
		rs.runnerID = id
		c.Logf("HOPS asked to run %q (run %s).", cmd.Action, cmd.RunID)
	}
	go c.send(ctx, rs)
}

// unfinished lists the runs whose end HOPS hasn't acknowledged, sorted.
func (c *Client) unfinished() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := []string{}
	for id, rs := range c.runs {
		if rs.finished.IsZero() {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

// pruneLocked forgets runs whose end HOPS took a while ago.
func (c *Client) pruneLocked() {
	now := c.Now()
	for id, rs := range c.runs {
		if !rs.finished.IsZero() && now.Sub(rs.finished) > keepRunIDs {
			delete(c.runs, id)
		}
	}
}

func (c *Client) stop(runID string) {
	c.mu.Lock()
	rs := c.runs[runID]
	c.mu.Unlock()
	if rs == nil || rs.runnerID == "" {
		c.Logf("HOPS asked to stop run %q, which this helper doesn't have (it may have restarted since).", runID)
		return
	}
	if err := c.Runner.Stop(rs.runnerID); err != nil {
		c.Logf("Couldn't stop run %s: %v", runID, err)
	}
}

// send reports a run's output to HOPS until HOPS has taken its end. When
// a report fails, it waits (1 s doubling to 60 s, logged at each step) for
// the link and sends again from the first event HOPS hasn't acknowledged.
func (c *Client) send(ctx context.Context, rs *runState) {
	var acked uint64
	wait := c.retry
	for {
		if !c.waitUp(ctx) {
			return
		}
		before := acked
		done, err := c.pump(ctx, rs, &acked)
		if done {
			c.mu.Lock()
			rs.finished = c.Now()
			c.mu.Unlock()
			return
		}
		if acked > before {
			wait = c.retry // HOPS is taking it again
		}
		if err == nil {
			continue // its live stream was cut off: subscribe again
		}
		if errors.Is(err, ErrRemoved) {
			c.markRemoved()
			return
		}
		if ctx.Err() != nil {
			return
		}
		c.Logf("Couldn't send run %s's output to HOPS: %v. Trying again from line %d in %s.", rs.hopsID, err, acked+1, wait)
		if !c.sleep(ctx, wait) {
			return
		}
		if wait *= 2; wait > c.backoffMax {
			wait = c.backoffMax
		}
	}
}

// pump sends what the runner has of the run beyond *acked, then live
// events, in batches. done: HOPS has taken the end (or the run is gone).
// err nil and not done: the live stream was cut off; subscribe again.
func (c *Client) pump(ctx context.Context, rs *runState, acked *uint64) (done bool, err error) {
	var (
		replay []runner.Event
		live   <-chan runner.Event
		cancel = func() {}
	)
	if rs.runnerID == "" {
		replay = []runner.Event{{Seq: 1, Kind: "end", End: rs.failed}}
		closed := make(chan runner.Event)
		close(closed)
		live = closed
	} else {
		var ok bool
		replay, live, cancel, ok = c.Runner.Subscribe(rs.runnerID)
		if !ok {
			c.Logf("Run %s's output is no longer kept by the helper, so HOPS can't be sent the rest of it.", rs.hopsID)
			return true, nil
		}
	}
	defer cancel()

	var (
		batch  []Event
		size   int
		queued = *acked
		ended  bool
		timer  *time.Timer
		tick   <-chan time.Time
	)
	flush := func() error {
		if timer != nil {
			timer.Stop()
			timer, tick = nil, nil
		}
		if len(batch) == 0 {
			return nil
		}
		if err := c.report(ctx, map[string]any{"events": batch}); err != nil {
			return err
		}
		*acked = batch[len(batch)-1].Seq
		batch, size = nil, 0
		return nil
	}
	// add queues ev, first sending the batch if ev would take its encoded
	// size past batchBytes.
	add := func(ev runner.Event) error {
		if ev.Seq <= queued {
			return nil // HOPS has it, or it is already in this batch
		}
		we := Event{RunID: rs.hopsID, Seq: ev.Seq, Kind: ev.Kind, Line: ev.Line, End: ev.End}
		b, err := json.Marshal(we)
		if err != nil {
			return err
		}
		if len(batch) > 0 && size+len(b)+1 > batchBytes {
			if err := flush(); err != nil {
				return err
			}
		}
		queued = ev.Seq
		batch = append(batch, we)
		size += len(b) + 1
		if ev.Kind == "end" {
			ended = true
		}
		if timer == nil {
			timer = time.NewTimer(batchWait)
			tick = timer.C
		}
		return nil
	}

	for _, ev := range replay {
		if err := add(ev); err != nil {
			return false, err
		}
	}
	for !ended {
		select {
		case <-ctx.Done():
			return true, nil
		case ev, ok := <-live:
			if !ok {
				return false, flush()
			}
			if err := add(ev); err != nil {
				return false, err
			}
		case <-tick:
			if err := flush(); err != nil {
				return false, err
			}
		}
	}
	if err := flush(); err != nil {
		return false, err
	}
	return true, nil
}
