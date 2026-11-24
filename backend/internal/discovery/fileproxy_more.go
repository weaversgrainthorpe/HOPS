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
	if !strings.Contains(text, "use_backend") || !strings.Contains(text, "backend") {
		return
	}
	type route struct {
		names   []string
		backend string
	}
	var routes []route
	servers := map[string][]FileAddress{}
	section, name := "", ""
	acls := map[string][]string{}
	combined := map[string][]string{} // a use_backend condition of several acls → its names
	built := 0
	for line := range strings.Lines(text) {
		fields := strings.Fields(stripComment(line))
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
				acls[fields[1]] = append(acls[fields[1]], hs...)
			}
		case kw == "use_backend" && (section == "frontend" || section == "listen") && len(fields) >= 3:
			if strings.ToLower(fields[2]) != "if" || strings.Contains(fields[1], "%[") {
				continue // "unless", or a backend picked from a map HOPS doesn't have
			}
			cond := fields[3:]
			if len(cond) == 1 {
				// One acl: its own list, so its names are worked out once however many use it.
				if hs := acls[cond[0]]; len(hs) > 0 {
					routes = append(routes, route{hs, fields[1]})
				}
				continue
			}
			// Several acls: their names together, at most maxProxyPerBlock (the
			// rest are past the most HOPS matches: counted, never built). The
			// same condition again uses the same list; at most maxProxyWork
			// names are put together in all.
			key := strings.Join(cond, " ")
			if hs, ok := combined[key]; ok {
				routes = append(routes, route{hs, fields[1]})
				continue
			}
			if built >= maxProxyWork {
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
				routes = append(routes, route{names, fields[1]})
			}
		case kw == "server" && (section == "backend" || section == "listen") && len(fields) >= 3:
			u, ok := parseUpstream(fields[2])
			if !ok {
				c.unreadable(fields[2])
				continue
			}
			for _, p := range fields[3:] {
				if p == "ssl" && u.Scheme == "" {
					u.Scheme = "https"
				}
			}
			if len(servers[name]) < maxProxyPerBlock {
				servers[name] = append(servers[name], u)
			}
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
)

// apachePairs reads Apache's settings (see the top of this file).
func apachePairs(text string, c *pairCollector) {
	if !strings.Contains(text, "ProxyPass") || !strings.Contains(strings.ToLower(text), "<virtualhost") {
		return
	}
	for _, vh := range apacheVHostRe.FindAllStringSubmatch(text, -1) {
		var names []string
		var ups []FileAddress
		forwards := false
		for _, m := range apacheLineRe.FindAllStringSubmatch(vh[1], -1) {
			args := strings.Fields(stripComment(m[2]))
			switch strings.ToLower(m[1]) {
			case "servername", "serveralias":
				for _, a := range args {
					names = append(names, siteNames(strings.Trim(a, `"'`))...)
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
						}
					} else {
						c.unreadable(a)
					}
					break
				}
			}
		}
		if forwards {
			c.add(names, ups)
		}
	}
}
