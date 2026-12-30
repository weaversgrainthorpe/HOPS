package discovery

import (
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// mdnsRecord is one record of a made-up device's answer.
func mdnsRecord(name string, typ dnsmessage.Type, body dnsmessage.ResourceBody) dnsmessage.Resource {
	return dnsmessage.Resource{Header: dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName(name), Type: typ,
		Class: dnsmessage.ClassINET, TTL: 120}, Body: body}
}

// mdnsPacket is a device's answer with these records in its Answer and Additional sections.
func mdnsPacket(t *testing.T, answers, additionals []dnsmessage.Resource) []byte {
	t.Helper()
	msg := dnsmessage.Message{Header: dnsmessage.Header{Response: true, Authoritative: true}, Answers: answers, Additionals: additionals}
	raw, err := msg.Pack()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// Task 9.12, A12-1: a device that answers the way the DNS-SD standard recommends (RFC 6763 section 12.1: the service in
// the Answer section, its port and address in the Additional one) is found with its address.
func TestMDNSReadsTheAddressFromTheAdditionalSection(t *testing.T) {
	const service, instance, target = "_googlecast._tcp.local.", "speaker._googlecast._tcp.local.", "speaker.local."
	raw := mdnsPacket(t,
		[]dnsmessage.Resource{mdnsRecord(service, dnsmessage.TypePTR, &dnsmessage.PTRResource{PTR: dnsmessage.MustNewName(instance)})},
		[]dnsmessage.Resource{
			mdnsRecord(instance, dnsmessage.TypeSRV, &dnsmessage.SRVResource{Port: 8009, Target: dnsmessage.MustNewName(target)}),
			mdnsRecord(target, dnsmessage.TypeA, &dnsmessage.AResource{A: [4]byte{192, 0, 2, 5}}),
		})
	byKey := map[string]*mdnsInstance{}
	parseMDNSMessage(raw, byKey)
	got := collectMDNS(byKey, newHostAllowlist([]string{"192.0.2.5"}))
	if len(got) != 1 || got[0].Host != "192.0.2.5" || got[0].Port != 8009 || got[0].Service != service || got[0].Instance != "speaker" {
		t.Fatalf("found %+v, want the speaker at 192.0.2.5, port 8009", got)
	}
}

// Task 9.12, A12-2: an answer cut off in the middle of a record ends its reading, whatever kind of record was cut and
// whichever section it is in, and keeps what came before it. (It was read again and again without end, so the scan never
// moved on.)
func TestMDNSAnswerCutOffEndsTheReading(t *testing.T) {
	const service, instance, target = "_http._tcp.local.", "nas._http._tcp.local.", "nas.local."
	whole := []dnsmessage.Resource{
		mdnsRecord(service, dnsmessage.TypePTR, &dnsmessage.PTRResource{PTR: dnsmessage.MustNewName(instance)}),
		mdnsRecord(instance, dnsmessage.TypeSRV, &dnsmessage.SRVResource{Port: 80, Target: dnsmessage.MustNewName(target)}),
		mdnsRecord(target, dnsmessage.TypeA, &dnsmessage.AResource{A: [4]byte{192, 0, 2, 5}}),
	}
	for name, last := range map[string]dnsmessage.Resource{
		"PTR": mdnsRecord(service, dnsmessage.TypePTR, &dnsmessage.PTRResource{PTR: dnsmessage.MustNewName("x.example.")}),
		"SRV": mdnsRecord(instance, dnsmessage.TypeSRV, &dnsmessage.SRVResource{Port: 80, Target: dnsmessage.MustNewName("x.example.")}),
		"A":   mdnsRecord(target, dnsmessage.TypeA, &dnsmessage.AResource{A: [4]byte{192, 0, 2, 6}}),
		"TXT": mdnsRecord(instance, dnsmessage.TypeTXT, &dnsmessage.TXTResource{TXT: []string{"path=/"}}),
	} {
		for section, raw := range map[string][]byte{
			"answer":     mdnsPacket(t, append(whole[:len(whole):len(whole)], last), nil),
			"additional": mdnsPacket(t, whole, []dnsmessage.Resource{last}),
		} {
			t.Run(name+" "+section, func(t *testing.T) {
				byKey := map[string]*mdnsInstance{}
				done := make(chan struct{})
				go func() {
					parseMDNSMessage(raw[:len(raw)-2], byKey)
					close(done)
				}()
				select {
				case <-done:
				case <-time.After(2 * time.Second):
					t.Fatal("a cut-off answer is still being read after 2 seconds")
				}
				if got := collectMDNS(byKey, newHostAllowlist([]string{"192.0.2.5"})); len(got) != 1 || got[0].Port != 80 {
					t.Errorf("found %+v, want the device named before the cut", got)
				}
			})
		}
	}
}

// Task 9.12, A12-9: a device's name keeps its capitals: it is the tile name HOPS suggests. Its records are still matched
// whatever case each is written in.
func TestMDNSKeepsTheDevicesNameAsWritten(t *testing.T) {
	raw := mdnsPacket(t,
		[]dnsmessage.Resource{mdnsRecord("_GoogleCast._tcp.local.", dnsmessage.TypePTR,
			&dnsmessage.PTRResource{PTR: dnsmessage.MustNewName("Living Room TV._googlecast._tcp.local.")})},
		[]dnsmessage.Resource{
			mdnsRecord("living room tv._googlecast._tcp.local.", dnsmessage.TypeSRV, &dnsmessage.SRVResource{Port: 8009, Target: dnsmessage.MustNewName("TV.local.")}),
			mdnsRecord("tv.local.", dnsmessage.TypeA, &dnsmessage.AResource{A: [4]byte{192, 0, 2, 5}}),
		})
	byKey := map[string]*mdnsInstance{}
	parseMDNSMessage(raw, byKey)
	got := collectMDNS(byKey, newHostAllowlist([]string{"192.0.2.5"}))
	if len(got) != 1 || got[0].Instance != "Living Room TV" || got[0].Service != "_googlecast._tcp.local." || got[0].Port != 8009 {
		t.Fatalf("found %+v, want Living Room TV at port 8009", got)
	}
}
