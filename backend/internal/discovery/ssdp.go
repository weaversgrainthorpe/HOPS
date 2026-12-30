package discovery

import (
	"bufio"
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
)

// SSDP / UPnP discovery. Sends a multicast M-SEARCH to
// 239.255.255.250:1900 and listens for the typically-bursty stream of
// responses for a fixed window. Each response carries a LOCATION URL
// to a device-description XML file; fetching it (through the same
// SSRF-safe dialer the rest of the scanner uses) yields manufacturer +
// friendly name + model. Useful class of devices: smart TVs, Roku,
// Sonos / Chromecast Audio, NAS UPnP servers, IGD-capable routers.
//
// Design mirrors mdns.go in shape: passive enrichment, bounded
// listening window, hostAllowlist filter on the responder IP, never
// emit Results for hosts outside the scan target set.

const (
	ssdpMulticastAddr = "239.255.255.250:1900"
	ssdpListenWindow  = 3 * time.Second
	// ssdpMX is the MX header value — instructs responders to spread
	// their replies over this many seconds. Matching our listen window
	// keeps the response burst contained.
	ssdpMX = 2
	// Per-LOCATION-fetch budget. Some devices serve their XML slowly;
	// a 2s cap is generous without letting one slow device drag out
	// the whole sweep.
	ssdpFetchTimeout = 2 * time.Second
	// Cap how many distinct LOCATION URLs we'll fetch per sweep —
	// a noisy LAN can have a flood of duplicate-ish announcements.
	ssdpMaxFetches = 64
	// ssdpAtOnce: how many descriptions are read at once, so a slow device uses only its own time.
	ssdpAtOnce = 8
)

// SearchTargets we send M-SEARCH for. `ssdp:all` is the catch-all;
// rootdevice catches devices that ignore the all-target. IGD and
// MediaRenderer are filtered subsets — handy for routers and TVs that
// don't always answer the broader queries reliably.
var ssdpSearchTargets = []string{
	"ssdp:all",
	"upnp:rootdevice",
	"urn:schemas-upnp-org:device:InternetGatewayDevice:1",
	"urn:schemas-upnp-org:device:MediaRenderer:1",
	"urn:schemas-upnp-org:device:MediaServer:1",
}

// ssdpDevice is one discovered UPnP device with the fields we actually
// surface as a tile suggestion. Empty strings for fields the device
// didn't advertise.
type ssdpDevice struct {
	Host         string // responder IP (filled from UDP source)
	FriendlyName string
	Manufacturer string
	ModelName    string
	DeviceType   string
}

// browseSSDPForHosts performs the M-SEARCH + listen + device-description
// fetch loop and returns the deduplicated set of devices whose IP is in
// the scan's allowlist. ctx cancellation short-circuits the listen
// window and the per-device XML fetch.
func browseSSDPForHosts(ctx context.Context, allow hostAllowlist) ([]ssdpDevice, error) {
	addr, err := net.ResolveUDPAddr("udp4", ssdpMulticastAddr)
	if err != nil {
		return nil, err
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	// Fire one M-SEARCH per target. Many devices only answer the
	// specific search target their handler subscribes to. One that can't
	// be sent is counted and said, like mDNS's: its devices may be missing.
	var sendErr error
	sent := 0
	for _, st := range ssdpSearchTargets {
		if err := sendSSDPSearch(conn, addr, st); err != nil {
			sendErr = err
			continue
		}
		sent++
	}
	if sent == 0 {
		return nil, fmt.Errorf("sending M-SEARCH: %w", sendErr)
	}

	deadline := time.Now().Add(ssdpListenWindow)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetReadDeadline(deadline)

	// Dedupe by LOCATION URL: many devices announce themselves under
	// multiple search targets and we don't want to fetch the same XML
	// five times.
	pending := map[string]string{}

	var listenErr error
	capped := false
	buf := make([]byte, 4096)
	for ctx.Err() == nil {
		n, src, err := conn.ReadFromUDP(buf)
		if err != nil {
			// The listen window ending is normal; any other socket error
			// is reported, with the devices heard before it still fetched.
			listenErr = listenReadErr(ctx, err)
			break
		}
		ip := src.IP.String()
		if !allow.contains(ip) {
			continue
		}
		location := parseSSDPResponse(buf[:n])
		if location == "" {
			continue
		}
		if _, dup := pending[location]; dup {
			continue
		}
		if len(pending) >= ssdpMaxFetches {
			// One more device than HOPS asks about answered: the rest
			// aren't heard, and that is said (Task 161, L5).
			capped = true
			break
		}
		pending[location] = ip
	}

	out, err := fetchSSDPDevices(ctx, pending)
	if listenErr != nil {
		err = fmt.Errorf("listening for answers: %w", listenErr)
	} else if capped {
		// Said with any failure to fetch a description, never instead of it (N1).
		err = &ssdpCapError{err: err}
	}
	if unsent := len(ssdpSearchTargets) - sent; unsent > 0 {
		// Said with whatever else failed, never instead of it.
		return out, &partialSendError{unsent: unsent, total: len(ssdpSearchTargets), err: sendErr, also: err}
	}
	return out, err
}

// ssdpCapError: more devices answered than HOPS asks about (ssdpMaxFetches);
// err is any other failure of the same browse (nil when none).
type ssdpCapError struct{ err error }

func (e *ssdpCapError) Error() string {
	if e.err != nil {
		return "more devices answered than HOPS asks about; " + e.err.Error()
	}
	return "more devices answered than HOPS asks about"
}
func (e *ssdpCapError) Unwrap() error { return e.err }

// ssdpUnreadError: of the total devices (addresses) that answered, HOPS couldn't find out what unread are: their
// description couldn't be read, or time ran out first. So they may not be listed.
type ssdpUnreadError struct{ unread, total int }

func (e *ssdpUnreadError) Error() string {
	return fmt.Sprintf("%d of %d UPnP devices answered but HOPS couldn't read what they are", e.unread, e.total)
}

// fetchSSDPDevices fetches the device description of each responder in pending
// (its LOCATION → the IP address it answered from), ssdpAtOnce at a time. Devices
// that answered but whose description couldn't be read, or wasn't asked for in
// time, are counted and reported, never silently dropped.
func fetchSSDPDevices(ctx context.Context, pending map[string]string) ([]ssdpDevice, error) {
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		out  = make([]ssdpDevice, 0, len(pending))
		all  = map[string]bool{}
		read = map[string]bool{} // an address with one description read is found, whatever else it gives
		sem  = make(chan struct{}, ssdpAtOnce)
	)
	for _, loc := range slices.Sorted(maps.Keys(pending)) {
		ip := pending[loc]
		all[ip] = true
		sem <- struct{}{} // never long: a fetch ends with ctx
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			dev, ok := fetchSSDPDeviceDescription(ctx, loc, ip)
			mu.Lock()
			defer mu.Unlock()
			if ok {
				out = append(out, dev)
				read[ip] = true
			}
		}()
	}
	wg.Wait()
	if len(read) < len(all) {
		return out, &ssdpUnreadError{unread: len(all) - len(read), total: len(all)}
	}
	return out, nil
}

// sendSSDPMSearch writes one M-SEARCH datagram to the multicast group
// with the given search target.
// sendSSDPSearch sends one M-SEARCH; a variable for tests (nothing leaves the machine).
var sendSSDPSearch = sendSSDPMSearch

func sendSSDPMSearch(conn *net.UDPConn, dst *net.UDPAddr, st string) error {
	req := fmt.Sprintf(
		"M-SEARCH * HTTP/1.1\r\n"+
			"HOST: %s\r\n"+
			"MAN: \"ssdp:discover\"\r\n"+
			"MX: %d\r\n"+
			"ST: %s\r\n"+
			"USER-AGENT: HOPS-Discovery/1.0 UPnP/1.1\r\n\r\n",
		ssdpMulticastAddr, ssdpMX, st)
	_, err := conn.WriteToUDP([]byte(req), dst)
	return err
}

// parseSSDPResponse pulls LOCATION from a UDP datagram that
// looks like an HTTP/1.1 response. Cheap line-scan — full HTTP parsing
// would be overkill for these tiny, structured payloads.
func parseSSDPResponse(raw []byte) (location string) {
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		line := scanner.Text()
		colon := strings.IndexByte(line, ':')
		if colon < 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(line[:colon]))
		val := strings.TrimSpace(line[colon+1:])
		if key == "location" {
			location = val
		}
	}
	return location
}

// fetchSSDPDeviceDescription fetches the LOCATION URL and parses its
// XML root.device block. Bounded by ssdpFetchTimeout and the SSRF-safe
// dialer (the resolved IP must match `expectedIP` — devices sometimes
// advertise the LOCATION under a different IP they're multi-homed on,
// which we refuse to chase across hosts).
func fetchSSDPDeviceDescription(ctx context.Context, location, expectedIP string) (ssdpDevice, bool) {
	fctx, cancel := context.WithTimeout(ctx, ssdpFetchTimeout)
	defer cancel()

	// Refuse, BEFORE any request, a LOCATION whose host isn't the SSDP
	// responder's own IP (compared after normalisation; hostnames never
	// match). A hostile responder can't point us at another address.
	u, err := url.Parse(location)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ssdpDevice{}, false
	}
	locIP, ok1 := netguard.ParseIP(u.Hostname())
	respIP, ok2 := netguard.ParseIP(expectedIP)
	if !ok1 || !ok2 || locIP != respIP || netguard.Blocked(locIP) {
		return ssdpDevice{}, false
	}

	req, err := http.NewRequestWithContext(fctx, http.MethodGet, location, nil)
	if err != nil {
		return ssdpDevice{}, false
	}
	req.Header.Set("User-Agent", "HOPS-Discovery/1.0")
	resp, err := httpClient(ssdpFetchTimeout).Do(req)
	if err != nil {
		return ssdpDevice{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return ssdpDevice{}, false
	}

	// Cap the XML at 64 KB — device-description docs are normally
	// 1-4 KB; anything larger is either pathological or a trap.
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil || len(body) == 0 {
		return ssdpDevice{}, false
	}
	dev, err := parseSSDPDeviceXML(body)
	if err != nil {
		return ssdpDevice{}, false
	}
	dev.Host = expectedIP
	return dev, true
}

// parseSSDPDeviceXML extracts the inner <device> block fields we care
// about. Unknown elements are ignored; missing fields stay empty. An error:
// it isn't a device description HOPS can read.
func parseSSDPDeviceXML(body []byte) (ssdpDevice, error) {
	type xmlDevice struct {
		DeviceType   string `xml:"deviceType"`
		FriendlyName string `xml:"friendlyName"`
		Manufacturer string `xml:"manufacturer"`
		ModelName    string `xml:"modelName"`
	}
	type xmlRoot struct {
		XMLName xml.Name  `xml:"root"`
		Device  xmlDevice `xml:"device"`
	}
	var r xmlRoot
	dec := xml.NewDecoder(bytes.NewReader(body))
	dec.Strict = false
	if err := dec.Decode(&r); err != nil {
		return ssdpDevice{}, err
	}
	return ssdpDevice{
		DeviceType:   r.Device.DeviceType,
		FriendlyName: r.Device.FriendlyName,
		Manufacturer: r.Device.Manufacturer,
		ModelName:    r.Device.ModelName,
	}, nil
}

// ssdpSuggest picks a tile name / icon / category from a discovered
// device. The deviceType URN is the main signal; manufacturer is a
// good icon hint for well-known brands. The description is the manufacturer
// and model, or none: a tile's description is shown to visitors.
func ssdpSuggest(dev ssdpDevice) (name, icon, category, desc string) {
	name = dev.FriendlyName
	if name == "" {
		name = strings.TrimSpace(dev.Manufacturer + " " + dev.ModelName)
	}
	if name == "" {
		name = "UPnP device"
	}
	if dev.Manufacturer != "" {
		desc = dev.Manufacturer
		if dev.ModelName != "" {
			desc += " " + dev.ModelName
		}
	}

	mfg := strings.ToLower(dev.Manufacturer)
	dt := strings.ToLower(dev.DeviceType)

	// Manufacturer-specific icons first — these are reliable.
	switch {
	case strings.Contains(mfg, "roku"):
		icon = "mdi:remote-tv"
		category = CategoryMedia
		return
	case strings.Contains(mfg, "sonos"):
		icon = "mdi:speaker"
		category = CategoryMedia
		return
	case strings.Contains(mfg, "samsung"):
		icon = "mdi:television"
		category = CategoryMedia
		return
	case strings.Contains(mfg, "lg electronics"), strings.Contains(mfg, "lge"):
		icon = "mdi:television"
		category = CategoryMedia
		return
	case strings.Contains(mfg, "philips"):
		icon = "mdi:television"
		category = CategoryMedia
		return
	case strings.Contains(mfg, "google"):
		icon = "mdi:cast"
		category = CategoryMedia
		return
	}

	// Otherwise classify by device-type URN.
	switch {
	case strings.Contains(dt, "internetgatewaydevice"):
		icon = "mdi:router-network"
		category = CategoryNetwork
	case strings.Contains(dt, "mediaserver"):
		icon = "mdi:server-network"
		category = CategoryMedia
	case strings.Contains(dt, "mediarenderer"):
		icon = "mdi:cast-audio"
		category = CategoryMedia
	case strings.Contains(dt, "printer"):
		icon = "mdi:printer"
		category = CategoryDocuments
	default:
		icon = "mdi:lan-pending"
		category = CategoryOther
	}
	return
}
