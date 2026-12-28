//go:build !windows

package selfinstall

import (
	"encoding/xml"
	"errors"
	"io/fs"
	"strings"
	"testing"
)

const macUnitHead = `<?xml version="1.0" encoding="UTF-8"?>
<!-- Written by HOPS ("hops install", service file 1). Running that command again
     writes this file anew, so don't change it. HOPS's settings, its port and where
     it listens included, are set in HOPS itself (Settings › Global settings). -->
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
`

// The file of HOPS's service on a Mac, whole.
func TestMacUnitText(t *testing.T) {
	want := macUnitHead + `<plist version="1.0">
<dict>
	<key>Label</key>
	<string>lan.hops.server</string>
	<key>ProgramArguments</key>
	<array>
		<string>/Library/Application Support/HOPS/hops</string>
		<string>--data</string>
		<string>/Library/Application Support/HOPS/data</string>
	</array>
	<key>UserName</key>
	<string>_hops</string>
	<key>GroupName</key>
	<string>_hops</string>
	<key>WorkingDirectory</key>
	<string>/Library/Application Support/HOPS/data</string>
	<key>RunAtLoad</key>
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
	<string>/Library/Logs/HOPS/hops.log</string>
</dict>
</plist>
`
	l := Layout{On: Mac}
	got, err := unitTextFor(l, UnitOptions{Data: l.Data()})
	must(t, err)
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if !isInstallers(got) {
		t.Error("it isn't known as HOPS's own")
	}

	const odd = `/Volumes/Sam's "big" disk/R&D <a>/hops $HOME`
	got, err = unitTextFor(l, UnitOptions{Data: odd, Host: "[2001:db8::4]"})
	must(t, err)
	for _, s := range []string{"\t\t<string>--host</string>\n\t\t<string>2001:db8::4</string>\n\t</array>", "R&amp;D &lt;a&gt;"} {
		if !strings.Contains(got, s) {
			t.Errorf("%q isn't in\n%s", s, got)
		}
	}
	var read struct {
		All []string `xml:"dict>array>string"`
	}
	must(t, xml.Unmarshal([]byte(got), &read))
	if len(read.All) != 5 || read.All[2] != odd {
		t.Errorf("a Mac reads its data folder as %q", read.All)
	}
}

func TestMacUnitText_Refuses(t *testing.T) {
	for _, o := range []UnitOptions{{}, {Data: "data"}, {Data: "/a\nb"}, {Data: "/a\x1b"}, {Data: "/a\xff"}, {Data: "/a", Host: "--data"}, {Data: "/a", Host: "a b"}} {
		if text, err := unitTextFor(Layout{On: Mac}, o); !errors.Is(err, fs.ErrInvalid) || text != "" {
			t.Errorf("%+v: %v, %q", o, err, text)
		}
	}
}
