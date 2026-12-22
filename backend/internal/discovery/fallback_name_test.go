package discovery

import (
	"context"
	"testing"
)

// Task 110: an error page's title is never a site's name. Two sites behind an
// nginx sign-in wall (a 401 on port 1880) were named "401 Authorization
// Required". A title that is only a status phrase (a 401 or 403 sign-in page
// keeps a real title) falls back to the name HOPS uses when there is no title:
// the host name, else the address, with the port (Task 114). (Since Task 114 a 404 or 5xx is never
// listed at all: TestHTTPFallback_OnlyWebPagesListed.)
func TestHTTPFallback_ErrorPageTitleIsNoName(t *testing.T) {
	html := func(title string) []byte {
		return []byte("<html><head><title>" + title + "</title></head><body>" + string(make([]byte, 300)) + "</body></html>")
	}
	for _, c := range []struct {
		name     string
		status   int
		title    string
		hostname string
		want     string
	}{
		{"nginx 401 sign-in wall, reverse name", 401, "401 Authorization Required", "hadev.example.lan", "hadev (port 1880)"},
		{"nginx 401, no reverse name", 401, "401 Authorization Required", "", "192.0.2.23 (port 1880)"},
		{"403", 403, "403 Access Denied", "nas.example.lan", "nas (port 1880)"},
		{"a 401 sign-in page with a real title keeps it", 401, "Sign in · Node-RED", "hadev.example.lan", "Node-RED"},
		{"a 403 sign-in page with a real title keeps it", 403, "Jenkins", "", "Jenkins"},
		{"a 401 titled only Unauthorized", 401, "Unauthorized", "hadev.example.lan", "hadev (port 1880)"},
		{"a 403 titled 403 Access Denied", 403, "403 Access Denied", "", "192.0.2.23 (port 1880)"},
		{"a 200 whose title is only a status phrase", 200, "404 - Not Found", "wiki.example.lan", "wiki (port 1880)"},
		{"a 200 titled Bad Gateway", 200, "Bad Gateway", "", "192.0.2.23 (port 1880)"},
		{"a 200 titled Error 502", 200, "Error 502", "", "192.0.2.23 (port 1880)"},
		{"a real page keeps its title", 200, "Node-RED", "hadev.example.lan", "Node-RED"},
		{"a title starting with a number that isn't a status", 200, "1880 Flows", "", "1880 Flows"},
	} {
		snap := &HTTPSnapshot{Status: c.status, Body: html(c.title), Headers: map[string]string{}}
		p := &Probe{Host: "192.0.2.23", Hostname: c.hostname, OpenPorts: []int{1880}, HTTPResponses: map[int]*HTTPSnapshot{1880: snap}}
		hits := httpFallbackDetector{}.Run(context.Background(), p)
		if len(hits) != 1 {
			t.Errorf("%s: %d hits, want 1", c.name, len(hits))
			continue
		}
		if hits[0].SuggestedName != c.want {
			t.Errorf("%s: named %q, want %q", c.name, hits[0].SuggestedName, c.want)
		}
	}
}

func TestIsStatusPhraseTitle(t *testing.T) {
	for _, s := range []string{"401 Authorization Required", "403 Forbidden", "404 Not Found", "502 Bad Gateway", "404 - Not Found", "Error 404", "HTTP 503", "Not Found", "Service Unavailable", "500"} {
		if !IsStatusPhraseTitle(s) {
			t.Errorf("%q is a status phrase", s)
		}
	}
	for _, s := range []string{"Node-RED", "Grafana", "1880 Flows", "4000 Things", "Home Assistant", "200 OK Club"} {
		if IsStatusPhraseTitle(s) {
			t.Errorf("%q is a real name", s)
		}
	}
}

// Task 5.A8b, W5: a found web page's tile has no description made of its answer code ("HTTP 200 at …"): a tile added
// from Discovery would show it to every visitor, and the results row never showed it.
func TestHTTPFallback_NoAnswerCodeDescription(t *testing.T) {
	for _, status := range []int{200, 401, 403} {
		snap := &HTTPSnapshot{Status: status, Body: []byte("<html><head><title>Family Photos</title></head></html>"), Headers: map[string]string{}}
		p := &Probe{Host: "192.0.2.23", OpenPorts: []int{3000}, HTTPResponses: map[int]*HTTPSnapshot{3000: snap}}
		for _, h := range (httpFallbackDetector{}).Run(context.Background(), p) {
			if h.SuggestedDesc != "" {
				t.Errorf("answer %d: description %q, want none", status, h.SuggestedDesc)
			}
		}
	}
}
