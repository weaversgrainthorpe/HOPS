package discovery

import (
	"context"
	"fmt"
	"testing"
)

// Task 9.11, A11-04: one app over http and https on 2 of its ports is one result; the same app on 2 ports of the same
// scheme is 2 copies of it, each with its own result.
func TestOnlyAnHTTPAndHTTPSPairIsOneResult(t *testing.T) {
	qb := fxResp{body: html("qBittorrent WebUI", "")}.snap()
	fr := fxResp{body: html("Frigate", "")}.snap()
	po := fxResp{body: html("Portainer", "")}.snap()
	for _, c := range []struct {
		id    string
		pages map[int]*HTTPSnapshot
		want  string // each hit's port and AlsoPorts
	}{
		{"core/qbittorrent", map[int]*HTTPSnapshot{8080: qb, 8090: qb}, "8080[] 8090[] "},
		{"core/frigate", map[int]*HTTPSnapshot{5000: fr, 8971: fr}, "5000[8971] "},
		{"core/portainer", map[int]*HTTPSnapshot{9000: po, 9443: po}, "9000[9443] "},
	} {
		p := &Probe{Host: fxHost, HTTPResponses: c.pages}
		for port := range c.pages {
			p.OpenPorts = append(p.OpenPorts, port)
		}
		got := ""
		for _, h := range builtIn(c.id).Run(context.Background(), p) {
			got += fmt.Sprintf("%d%v ", h.Port, h.AlsoPorts)
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.id, got, c.want)
		}
	}
	// 2 copies, one of them over https too: that pair is one result, the other copy its own.
	d := httpFingerprintDetector{id: "core/made-up", name: "Made-up", ports: []int{80, 8080, 443, 8443}, titleContains: []string{"Made-up"}}
	page := fxResp{body: html("Made-up", "")}.snap()
	got := ""
	for _, h := range d.Run(context.Background(), &Probe{Host: fxHost, OpenPorts: d.ports,
		HTTPResponses: map[int]*HTTPSnapshot{80: page, 8080: page, 443: page}}) {
		got += fmt.Sprintf("%d%v ", h.Port, h.AlsoPorts)
	}
	if got != "80[443] 8080[] " {
		t.Errorf("3 ports: %q", got)
	}
}
