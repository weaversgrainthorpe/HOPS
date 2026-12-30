package discovery

import (
	"testing"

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
