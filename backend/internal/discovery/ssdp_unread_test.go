package discovery

import (
	"context"
	"errors"
	"testing"
)

// Task 9.13, A13-10: an answer HOPS can't read as a device's description is counted with those that couldn't be read,
// never listed as a nameless "UPnP device".
func TestAnUnreadableDescriptionIsCounted(t *testing.T) {
	pending := map[string]string{
		descriptionServer(t, 200, `<root><device><friendlyName>TV</friendlyName></device></root>`) + "/dev.xml": "127.0.0.1",
		// Another letter coding than HOPS reads.
		descriptionServer(t, 200, `<?xml version="1.0" encoding="ISO-8859-1"?><root><device><friendlyName>Radio</friendlyName></device></root>`) + "/dev.xml": "127.0.0.1",
		// A web page saying something went wrong.
		descriptionServer(t, 200, `<!DOCTYPE html><html><head><title>Error</title></head><body>Not now</body></html>`) + "/dev.xml": "127.0.0.1",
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
