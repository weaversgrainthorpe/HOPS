package discovery

// Conveniences only tests use, over the paths HOPS itself takes.

// matches: a content rule or a certificate-name rule matched (matchKinds).
func (d httpFingerprintDetector) matches(snap *HTTPSnapshot) bool {
	content, cert := d.matchKinds(snap)
	return content || cert
}
