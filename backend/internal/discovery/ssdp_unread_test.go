package discovery

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

// Task 9.13, A13-10: an answer HOPS can't read as a device's description is counted with those that couldn't be read,
// never listed as a nameless "UPnP device".
func TestAnUnreadableDescriptionIsCounted(t *testing.T) {
	pending := map[string]string{
		descriptionServer(t, 200, `<root><device><friendlyName>TV</friendlyName></device></root>`) + "/dev.xml": "127.0.0.1",
		// Another letter coding than HOPS reads.
		descriptionServerAt(t, "127.0.0.2", 200, `<?xml version="1.0" encoding="ISO-8859-1"?><root><device><friendlyName>Radio</friendlyName></device></root>`) + "/dev.xml": "127.0.0.2",
		// A web page saying something went wrong.
		descriptionServerAt(t, "127.0.0.3", 200, `<!DOCTYPE html><html><head><title>Error</title></head><body>Not now</body></html>`) + "/dev.xml": "127.0.0.3",
	}
	devs, err := fetchSSDPDevices(context.Background(), pending)
	if len(devs) != 1 || devs[0].FriendlyName != "TV" {
		t.Errorf("devices = %+v, want only the TV", devs)
	}
	var unread *ssdpUnreadError
	if !errors.As(err, &unread) || *unread != (ssdpUnreadError{unread: 2, total: 3}) {
		t.Errorf("err = %v, want 2 of 3 unread", err)
	}
}

// Task 9.11, R13-2: a device slow to say what it is uses only its own time: the others are still asked, ssdpAtOnce at a
// time. What is counted is devices (addresses), however many descriptions each gives.
func TestASlowDeviceDoesntKeepTheOthersFromBeingAsked(t *testing.T) {
	pending := map[string]string{}
	at := func(ip, path string, h http.HandlerFunc) {
		pending["http://"+net.JoinHostPort(ip, strconv.Itoa(loopSiteAt(t, ip, 0, h)))+path] = ip
	}
	var now, most atomic.Int32
	for i := 2; i <= 6; i++ {
		at("127.0.0."+strconv.Itoa(i), "/dev.xml", func(w http.ResponseWriter, _ *http.Request) {
			most.Store(max(most.Load(), now.Add(1)))
			defer now.Add(-1)
			_, _ = w.Write([]byte(`<root><device><friendlyName>TV</friendlyName></device></root>`))
		})
	}
	silent := func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }
	at("127.0.0.7", "/dev.xml", silent)
	at("127.0.0.8", "/dev.xml", silent)
	at("127.0.0.8", "/renderer.xml", silent) // a TV that gives 2 descriptions is 1 device
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	devs, err := fetchSSDPDevices(ctx, pending)
	var unread *ssdpUnreadError
	if len(devs) != 5 || !errors.As(err, &unread) || *unread != (ssdpUnreadError{unread: 2, total: 7}) {
		t.Errorf("%d devices read, %v; want 5, and 2 of 7 not", len(devs), err)
	}
	if most.Load() > ssdpAtOnce {
		t.Errorf("%d asked at once", most.Load())
	}
}

// Task 9.10, R11-6: a device that gives 2 descriptions, one read and one not, is found: it isn't counted as one HOPS
// couldn't find out about.
func TestADeviceWithOneReadableDescriptionIsFound(t *testing.T) {
	pending := map[string]string{
		descriptionServer(t, 200, `<root><device><friendlyName>TV</friendlyName></device></root>`) + "/dev.xml": "127.0.0.1",
		descriptionServer(t, 200, `<html><body>Not now</body></html>`) + "/renderer.xml":                        "127.0.0.1",
	}
	if devs, err := fetchSSDPDevices(context.Background(), pending); len(devs) != 1 || err != nil {
		t.Errorf("%+v, %v; want the TV and nothing unread", devs, err)
	}
}
