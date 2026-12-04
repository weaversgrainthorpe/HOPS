package settingstest

import (
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// The test reader refuses what the real settings refuse: a list or syslog's old On/Off read as a value,
// and a subscription to anything that is neither a setting with a value nor a list.
func TestReaderPanicsWhereTheRealSettingsDo(t *testing.T) {
	r := New()
	for name, call := range map[string]func(){
		"Text of syslog's old On/Off":      func() { r.Text(settings.KeySyslogEnabled) },
		"Bool of syslog's old On/Off":      func() { r.Bool(settings.KeySyslogEnabled) },
		"Text of the trusted proxies":      func() { r.Text(settings.KeyProxyTrustedCIDRs) },
		"Text of the certificates":         func() { r.Text(settings.KeySyslogCertificate) },
		"Subscribe to syslog's old On/Off": func() { r.Subscribe(settings.KeySyslogEnabled, func() {}) },
		"Text of no setting":               func() { r.Text("no.such_setting") },
		"Subscribe to no setting":          func() { r.Subscribe("no.such_setting", func() {}) },
		"Int of a choice":                  func() { r.Int(settings.KeyLogLevel) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s didn't panic", name)
				}
			}()
			call()
		}()
	}
	// What the real settings allow: a value read, and following a value or a list.
	if r.Int(settings.KeyBackupCount) != 100 {
		t.Error("a number setting isn't its default")
	}
	r.Subscribe(settings.KeyBackupCount, func() {})
	r.Subscribe(settings.KeyProxyTrustedCIDRs, func() {})
	r.Subscribe(settings.KeySyslogCertificate, func() {})
}
