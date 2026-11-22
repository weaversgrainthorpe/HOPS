package discovery

// certRulesUnverified lists bundled detectors whose certificate-name
// rules are NOT backed by a real capture under testdata/real (none of the
// captures records a tlsCertCN). Each note says where the seed comes from
// and what is unconfirmed; the owner trial settles them. A cert-only
// match is capped at medium confidence, so a wrong seed can at worst
// miss, never mislabel with high confidence.
var certRulesUnverified = map[string]string{
	"core/proxmox": "seed from the 3.2 spec example (pve-ssl); no real TLS capture. Proxmox's default certificate CN is normally the node's own name, so this may never match; confirm in the owner trial",
	"core/unifi":   "seed from the 3.2 spec example (unifi); no real TLS capture and no vendor document cited; confirm in the owner trial",
}

// builtinsChangedIn32 lists the bundled detectors whose matching rules
// changed in 3.2. It no longer drives stamping (the frozen 3.1.0 hashes
// do); a test cross-checks it against them.
var builtinsChangedIn32 = map[string]bool{
	"core/pihole":      true, // body and title patterns
	"core/proxmox":     true, // certificate-name seed (unverified)
	"core/unifi":       true, // certificate-name seed (unverified)
	"core/immich":      true, // its ping answer ({"res":"pong"}) names it (Task 110)
	"core/tplink-deco": true, // only the Deco web app's markers name it, never the brand (Task 121)
	"core/opnsense":    true, // port 8443 and the Server: OPNsense any-port rule (Task 131)
}

// builtinsNewIn32 lists the bundled detectors 3.2 added: they have no 3.1.0
// definition, so no customised copy of them can be stale.
var builtinsNewIn32 = map[string]bool{
	"core/hops":          true, // Task 110
	"core/pigallery2":    true, // Task 112
	"core/tplink-switch": true, // Task 121
}
