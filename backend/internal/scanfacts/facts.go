// Package scanfacts holds what a Discovery scan finds, as facts: kinds and their values, never sentences
// (owner, item 5: "Store the fact, word it when shown"). The scan engine (package discovery) hands them to a
// Sink; the store writes them into the latest-scan tables (store.ScanSink) and words each kind when shown
// (store/discovery_words.go). One type for each fact, used by both sides: the store's names are aliases of
// these, so there is nothing to map between them.
package scanfacts

import "errors"

var (
	// ErrScanReplaced: a newer scan started, or the scan was cleared, so this write belongs to no scan.
	ErrScanReplaced = errors.New("this scan was replaced by a newer one or cleared, so what it found wasn't saved")
	// ErrScanFinished: the scan has ended, so it takes no more results.
	ErrScanFinished = errors.New("this scan has already ended, so it takes no more results")
	// ErrNothingChanged: Start failed before it removed the previous scan, so the tables hold it as it was.
	ErrNothingChanged = errors.New("the new scan didn't start, so the previous scan is still there, as it was")
)

// Run names one started scan: a random token stored with it, which never repeats (also across Clear, at the
// same clock value, or with the clock stepped back: review 1, ruling 1), and its start time.
type Run struct {
	Token     int64
	StartedAt int64
}

// FileFacts are what a file check's upload read from its file (until 3.7a, discovery's FileUploadNotes).
type FileFacts struct {
	// Found: the addresses in the file (the ones read and the ones not read).
	Found   int `json:"found"`
	NotRead int `json:"notRead"`
	// NmapOther: the services in the file that aren't web pages, so weren't checked: nmap's other open ports,
	// and addresses written without http:// on a port that is never a web page (phase 3.7c d5).
	NmapOther   int  `json:"nmapOther"`
	NmapSkipped int  `json:"nmapSkipped"`
	NmapUnread  bool `json:"nmapUnreadable"`
	// CaddyUnread: the file is shaped like Caddy's JSON config but isn't
	// valid JSON; JSONUnread: shaped like JSON (not Caddy's), not valid JSON.
	CaddyUnread bool `json:"caddyUnreadable"`
	JSONUnread  bool `json:"jsonUnreadable"`
	// ProxyLocal: forwarded-to addresses that are container names or
	// localhost, which HOPS can't check from here.
	ProxyLocal int `json:"proxyLocal"`
	// ProxyNotPaired: names and forwarded-to addresses past the most HOPS matches.
	ProxyNotPaired int `json:"proxyNotPaired"`
	// ProxyNoAddress: names in proxy settings forwarded only to addresses HOPS can't use (Task 164).
	ProxyNoAddress int `json:"proxyNoAddress"`
	// ProxyTooDeep: Caddy JSON routes and Traefik settings nested deeper than HOPS reads.
	ProxyTooDeep int `json:"proxyTooDeep"`
	// NPMUnread: shaped like an Nginx Proxy Manager export, not valid JSON (Task 161).
	NPMUnread bool `json:"npmUnreadable,omitempty"`
	// CaddyNoSites: Caddy's JSON config with no site HOPS can read (Task 161).
	CaddyNoSites bool `json:"caddyNoSites,omitempty"`
	// ProxySites: site names the proxy settings forward somewhere (Task 161):
	// above 0, the file is a reverse proxy's settings.
	ProxySites int `json:"proxySites,omitempty"`
	// ProxyPatterns: site names that are patterns, not one site's name (fix round).
	ProxyPatterns int `json:"proxyPatterns,omitempty"`
}

// NewScan is a scan or file check to start.
type NewScan struct {
	Source      string // "network" or "file"
	Ranges      string // a network scan's addresses, as typed
	Intensity   string // a network scan's
	DomainTried string // a network scan's Your domain; "" when it was off
	File        *FileFacts
	At          int64 // HOPS's clock
}

// ScanEnd is how a scan ended.
type ScanEnd struct {
	State            string // complete, cancelled or failed
	Failure          string // a failed scan's ScanFailures kind (its technical side goes to HOPS's log where it fails)
	TimeLimitMinutes int    // a time-limit failure's limit
	At               int64
}

// DomainCheck is what trying a result's link on Your domain found (ruling F).
type DomainCheck struct {
	Outcome    string `json:"outcome" ts:"DomainCheckOutcome"` // one of DomainChecks
	URL        string `json:"url"`                             // the link tried (its host is the name tried)
	AddressURL string `json:"addressUrl"`                      // the row's link by its address
	App        string `json:"app,omitempty"`                   // different: what answered instead ("" = not recognised)
	ErrorCode  int    `json:"errorCode,omitempty"`             // different, with no App: the error page's code (400–999) that answered; 0 = not an error page
	Why        string `json:"why,omitempty"`                   // no-answer: one of DomainWhys ("" = not said)
	Target     string `json:"target,omitempty"`                // redirect: where it sends visitors
	Port       int    `json:"port,omitempty"`                  // used-by-port: the port whose row uses the link
	Name       string `json:"name"`                            // read: the name tried
	Words      string `json:"words"`                           // read
}

// ResultPath is another address of a file check's row: a page HOPS found by trying a path word on the same site,
// checked like the row's own.
type ResultPath struct {
	URL string `json:"url"`
}

// NewResult is one result to add.
type NewResult struct {
	Host, HostName string
	Port           int // 0: a passive answer with no port
	URL            string
	Detector       string // a built-in key (core/plex, passive/mdns, file/site…) or "yours:<id>"
	Confidence     string
	Category       string // a discovery category's key or "yours:<id>"; "" = Other
	Name           string
	Description    string
	Icon           string // the icon its tile gets: "" nothing, a built-in key or "yours:<id>"
	PageIconURL    string // the page's own icon's address
	HTTPCode       int
	Server         string
	NameSource     string
	FileAddress    string
	NoSiteName     string
	PathWord       bool
	// Internet: a file check's row of an internet site (its page icon is fetched again at Add only from the
	// internet, never from your home network).
	Internet bool
	// CertNotValid: a file check's row of an internet site whose security certificate isn't valid (owner ruling
	// N1, 2026-12-12): named by its address, with nothing taken from its page.
	CertNotValid bool
	Paths        []ResultPath
	Behind       []string
	Domain       *DomainCheck
}

// LeftOut is an address that answered but isn't listed, with why.
type LeftOut struct {
	Host         string `json:"host"`
	HostName     string `json:"hostName"`
	Port         int    `json:"port"`
	Path         string `json:"path"`
	Reason       string `json:"reason"`                 // one of LeftOutReasons
	HTTPCode     int    `json:"httpCode,omitempty"`     // status
	Target       string `json:"target,omitempty"`       // the redirects
	TargetPort   int    `json:"targetPort,omitempty"`   // a redirect to the same machine
	FetchFailure string `json:"fetchFailure,omitempty"` // unfinished, redirect-dead
	Words        string `json:"words"`                  // read
	// GatewayNote: read; the gateway's words when this row is on this computer's gateway and the scan checked
	// it, "" otherwise (store's gateway-row rule).
	GatewayNote string `json:"gatewayNote,omitempty"`
}

// Gateway is what the scan did with this computer's gateway.
type Gateway struct {
	Address      string `json:"address,omitempty"`
	Name         string `json:"name,omitempty"`
	Kind         string `json:"kind,omitempty"`
	State        string `json:"state" ts:"DiscoveryGatewayState"`
	Problem      string `json:"problem,omitempty"`
	InRange      *bool  `json:"inRange,omitempty"` // nil where the state doesn't check it
	Ports        []int  `json:"ports"`             // that answered, in the order tried
	ProblemWords string `json:"problemWords,omitempty"`
}

// SlowHost is a machine the scan ran out of time on, or whose ports stopped answering.
type SlowHost struct {
	Host     string `json:"host"`
	HostName string `json:"hostName"`
	Stopped  string `json:"stopped"` // checks, ports, or "" (it didn't run out of time)
	Ports    []int  `json:"ports"`   // the ports that stopped answering
}

// FileEntry is an address of a file check that didn't become a row, in its group, with why.
type FileEntry struct {
	Group        string `json:"group" ts:"DiscoveryFileGroup"` // one of FileGroups
	Address      string `json:"address"`                       // "" only when a backup left it out (read)
	Reason       string `json:"reason,omitempty"`
	HTTPCode     int    `json:"httpCode,omitempty"`
	Target       string `json:"target,omitempty"`
	FetchFailure string `json:"fetchFailure,omitempty"`
	NoAnswer     string `json:"noAnswer,omitempty"`
	Name         string `json:"name,omitempty"`
	Link         string `json:"link,omitempty"`
	NoSiteName   string `json:"noSiteName,omitempty"`
	Words        string `json:"words"` // read
}

// Warning is one of the scan's warnings, as a fact.
type Warning struct {
	Kind    string `json:"kind"`
	Subject string `json:"subject,omitempty"`
	Count   int    `json:"count,omitempty"`
	Total   int    `json:"total,omitempty"`
	Detail  string `json:"detail,omitempty"` // a cause its words name, in brackets (warningWordsIn)
	Known   bool   `json:"known"`            // read: a kind HOPS names
	Words   string `json:"words"`            // read
}
