package discovery

// Sites from a file (Task 161): two more reverse proxies' settings, read the
// same way as the others in fileproxy.go (which name forwards to which
// address). Only their common, well-defined form is read; anything else in
// them is left to the generic text scan, and a name whose address HOPS can't
// read is counted and said (pairCollector.noAddress).
//
//   - HAProxy: a frontend's (or listen's) "acl x hdr(host) -i nas.example.com"
//     and "use_backend nas if x" (or "if { hdr(host) -i … }"), and the
//     backend's "server s1 192.0.2.5:8080".
//   - Apache: a <VirtualHost>'s ServerName and ServerAlias, and its
//     "ProxyPass / http://192.0.2.5:8080/".

import (
	"regexp"
	"strings"
)

// haproxySections are the words that start an HAProxy section.
var haproxySections = map[string]bool{
	"global": true, "defaults": true, "frontend": true, "backend": true, "listen": true,
	"resolvers": true, "userlist": true, "peers": true, "mailers": true, "program": true,
	"http-errors": true, "cache": true, "ring": true,
}

// haproxyHostFetches are the samples that hold the site's name.
var haproxyHostFetches = map[string]bool{
	"hdr(host)": true, "req.hdr(host)": true, "hdr_dom(host)": true, "req.hdr_dom(host)": true,
	"hdr_end(host)": true, "req.ssl_sni": true, "ssl_fc_sni": true,
}

// haproxyHostValues reads an acl's criterion and values ("hdr(host) -i
// nas.example.com"): the names, or nil when it isn't about the host.
func haproxyHostValues(fields []string) []string {
	if len(fields) == 0 {
		return nil
	}
	fetch := strings.ToLower(fields[0])
	if k := strings.IndexByte(fetch, ','); k >= 0 {
		fetch = fetch[:k] // ",lower" and other converters
	}
	if !haproxyHostFetches[fetch] {
		return nil
	}
	var out []string
	for i := 1; i < len(fields); i++ {
		f := fields[i]
		switch {
		case f == "-m" || f == "-f" || f == "-M":
			i++ // its argument (a match kind, or a file HOPS doesn't have)
		case strings.HasPrefix(f, "-"):
		default:
			if k := strings.LastIndexByte(f, ':'); k > 0 && parsePort(f[k+1:]) > 0 {
				f = f[:k]
			}
			out = append(out, f)
		}
	}
	return out
}

// haproxyPairs reads HAProxy's settings (see the top of this file).
func haproxyPairs(text string, c *pairCollector) {
	if !strings.Contains(text, "use_backend") {
		return
	}
	type route struct {
		names   []string
		backend string
	}
	// What is kept is bounded (c2c): at most maxProxyPairs routes, backends, acls and conditions of one section,
	// maxProxyPerBlock names in one acl and servers in one backend; the rest is counted.
	var routes []route
	addRoute := func(names []string, backend string) {
		if len(routes) >= maxProxyPairs {
			c.offeredOver += len(names) // past the most HOPS reads: counted, said with the other limits
			return
		}
		routes = append(routes, route{names, backend})
	}
	servers := map[string][]FileAddress{}
	section, name := "", ""
	acls := map[string][]string{}
	combined := map[string][]string{} // a use_backend condition of several acls → its names
	built := 0
	for line := range strings.Lines(text) {
		fields, more := fieldsUpTo(stripComment(line), maxLineFields)
		if len(fields) == 0 {
			continue
		}
		kw := strings.ToLower(fields[0])
		if haproxySections[kw] {
			section, name = kw, ""
			if len(fields) > 1 {
				name = fields[1]
			}
			acls = map[string][]string{}
			combined = map[string][]string{}
			continue
		}
		switch {
		case kw == "acl" && (section == "frontend" || section == "listen") && len(fields) >= 3:
			if hs := haproxyHostValues(fields[2:]); hs != nil {
				c.offeredOver += more // names past the most HOPS reads for one site: counted
				room := maxProxyPerBlock - len(acls[fields[1]])
				if _, ok := acls[fields[1]]; !ok && len(acls) >= maxProxyPairs {
					room = 0
				}
				if len(hs) > room {
					c.offeredOver += len(hs) - room // past the most HOPS reads: counted, said with the other limits
					hs = hs[:room]
				}
				if len(hs) > 0 {
					acls[fields[1]] = append(acls[fields[1]], hs...)
				}
			}
		case kw == "use_backend" && (section == "frontend" || section == "listen") && len(fields) >= 3:
			if strings.ToLower(fields[2]) != "if" || strings.Contains(fields[1], "%[") {
				continue // "unless", or a backend picked from a map HOPS doesn't have
			}
			cond := fields[3:]
			c.offeredOver += more // a condition past the most HOPS reads: counted
			if len(cond) == 1 {
				// One acl: its own list, so its names are worked out once however many use it.
				if hs := acls[cond[0]]; len(hs) > 0 {
					addRoute(hs, fields[1])
				}
				continue
			}
			// Several acls: their names together, at most maxProxyPerBlock (the
			// rest are past the most HOPS matches: counted, never built). The
			// same condition again uses the same list; at most maxProxyWork
			// names are put together in all.
			key := strings.Join(cond, " ")
			if hs, ok := combined[key]; ok {
				addRoute(hs, fields[1])
				continue
			}
			if built >= maxProxyWork || len(combined) >= maxProxyPairs {
				c.offeredOver++ // past the most HOPS reads: counted
				continue
			}
			var names []string
			take := func(hs []string) {
				room := maxProxyPerBlock - len(names)
				if len(hs) > room {
					c.offeredOver += len(hs) - room
					hs = hs[:room]
				}
				names = append(names, hs...)
			}
			for i := 0; i < len(cond); i++ {
				t := cond[i]
				if t == "{" {
					j := i + 1
					for j < len(cond) && cond[j] != "}" {
						j++
					}
					take(haproxyHostValues(cond[i+1 : j]))
					i = j
					continue
				}
				take(acls[t])
			}
			built += len(names)
			combined[key] = names
			if len(names) > 0 {
				addRoute(names, fields[1])
			}
		case kw == "server" && (section == "backend" || section == "listen") && len(fields) >= 3:
			u, ok := parseUpstream(fields[2])
			if !ok {
				continue // a container name or localhost: the backend's names are counted (noAddress)
			}
			for _, p := range fields[3:] {
				if p == "ssl" && u.Scheme == "" {
					u.Scheme = "https"
				}
			}
			_, known := servers[name]
			if len(servers[name]) >= maxProxyPerBlock || !known && len(servers) >= maxProxyPairs {
				c.offeredOver++ // past the most HOPS reads: counted, said with the other limits
				continue
			}
			servers[name] = append(servers[name], u)
		}
	}
	for _, r := range routes {
		// A backend that isn't in the file: its names are counted (noAddress).
		c.add(r.names, servers[r.backend])
	}
}

var (
	apacheVHostRe = regexp.MustCompile(`(?is)<VirtualHost\b[^>]*>(.*?)</VirtualHost\s*>`)
	apacheLineRe  = regexp.MustCompile(`(?im)^\s*(ServerName|ServerAlias|ProxyPass)\s+(.+?)\s*$`)
	// apacheVHostOpenRe: "<VirtualHost" in any case.
	apacheVHostOpenRe = regexp.MustCompile(`(?i)<virtualhost`)
)

// apachePairs reads Apache's settings (see the top of this file).
func apachePairs(text string, c *pairCollector) {
	// Looked for in place (c2c): a lower-case copy of the text was a second copy of the file.
	if !strings.Contains(text, "ProxyPass") || !apacheVHostOpenRe.MatchString(text) {
		return
	}
	// One <VirtualHost> and one line at a time (c2c): no list of them all; at most maxProxyPerBlock names and
	// addresses in one, the rest counted.
	eachMatch(apacheVHostRe, text, nil, func(vm []int) bool {
		vh := text[vm[2]:vm[3]]
		var names []string
		var ups []FileAddress
		forwards := false
		eachMatch(apacheLineRe, vh, atLineStart, func(m []int) bool {
			args, more := fieldsUpTo(stripComment(vh[m[4]:m[5]]), maxLineFields)
			switch strings.ToLower(vh[m[2]:m[3]]) {
			case "servername", "serveralias":
				c.offeredOver += more // past the most HOPS reads for one site: counted
				for _, a := range args {
					for _, n := range siteNames(strings.Trim(a, `"'`), c) {
						if len(names) >= maxProxyPerBlock {
							c.offeredOver++ // past the most HOPS reads for one site: counted
							continue
						}
						names = append(names, n)
					}
				}
			case "proxypass":
				// "ProxyPass /path http://…" or, inside <Location>, "ProxyPass http://…"; "!" forwards nothing.
				for _, a := range args {
					a = strings.Trim(a, `"'`)
					if a == "!" {
						break
					}
					if !strings.Contains(a, "://") {
						continue
					}
					forwards = true
					if u, ok := parseUpstream(a); ok {
						if len(ups) < maxProxyPerBlock {
							ups = append(ups, u)
						} else {
							c.offeredOver++ // past the most HOPS reads for one site: counted
						}
					} else {
						c.notHost(a, false)
					}
					break
				}
			}
			return true
		})
		if forwards {
			c.add(names, ups)
		}
		return true
	})
}
