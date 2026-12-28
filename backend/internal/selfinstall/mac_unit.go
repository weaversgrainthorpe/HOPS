package selfinstall

import (
	"io/fs"
	"strings"
)

// macUnitText is the file of HOPS's service on a Mac, a launchd job. After an exit that isn't clean launchd starts HOPS again: also after
// the 75 that it leaves with when it asks for that.
func macUnitText(l Layout, o UnitOptions) (string, error) {
	if !strings.HasPrefix(o.Data, "/") || !plain(o.Data) {
		return "", &problem{"the data folder " + named(o.Data) + " can't be written in a service file: it has to be a full path without hidden characters", fs.ErrInvalid}
	}
	start := []string{l.Program(), "--data", o.Data}
	if o.Host != "" {
		host, err := listenHost(o.Host)
		if err != nil {
			return "", err
		}
		start = append(start, "--host", host)
	}
	text := func(s string) string {
		return "<string>" + strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s) + "</string>\n"
	}
	args := ""
	for _, a := range start {
		args += "\t\t" + text(a)
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
` + writtenByHOPSOnMac + ` ("hops install", service file 1). Running that command again
     writes this file anew, so don't change it. HOPS's settings, its port and where
     it listens included, are set in HOPS itself (Settings › Global settings). -->
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	` + text(l.Service()) + `	<key>ProgramArguments</key>
	<array>
` + args + `	</array>
	<key>UserName</key>
	` + text(l.Account()) + `	<key>GroupName</key>
	` + text(l.Account()) + `	<key>WorkingDirectory</key>
	` + text(o.Data) + `	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<dict>
		<key>SuccessfulExit</key>
		<false/>
	</dict>
	<key>ThrottleInterval</key>
	<integer>5</integer>
	<key>ExitTimeOut</key>
	<integer>30</integer>
	<key>StandardErrorPath</key>
	` + text(l.ServiceLog()) + `</dict>
</plist>
`, nil
}
