package settings

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/syslogsend"
)

// refused is CheckValue's refusal of value for key (nil when it is taken).
func refused(key, value string) error {
	_, err := CheckValue(key, value)
	return err
}

// --- schema integrity ---

func TestEveryKeyHasADefinition(t *testing.T) {
	// Every Key* constant in this package must have a corresponding entry
	// in Definitions, otherwise a reader of it has no default and no check.
	keys := []string{
		KeyServerPort, KeyServerListen, KeyLogLevel, KeyProxyTrustedCIDRs,
		KeyAuthLoginRateLimitPerMin, KeyAuthSessionLifetimeHours, KeyAuthSessionIdleHours,
		KeyEditModeIdleTimeoutMinutes,
		KeyStatusChecksEnabled, KeyStatusCheckIntervalMinutes, KeyStatusCheckTimeoutSeconds, KeyStatusDeadAfterHours,
		KeyUploadMaxBytesImport, KeyUploadMaxBytesBackground, KeyUploadMaxBytesIcon, KeyUploadMaxBytesBackup,
		KeyHTTPReadHeaderTimeoutSeconds, KeyHTTPReadTimeoutSeconds,
		KeyHTTPWriteTimeoutSeconds, KeyHTTPIdleTimeoutSeconds,
		KeyDiscoveryMaxParallelProbes, KeyDiscoveryPerHostTimeoutSecs, KeyDiscoveryMaxScanMinutes, KeyDiscoveryDomain,
		KeyFoldersAnimatedBackgrounds, KeyDisplayAnimations, KeyDisplaySignedOutButtons, KeyDisplayStickyBars, KeyDisplayDateStyle, KeyTimeZone, KeyBackupCount,
		KeySyslogEnabled, KeySyslogServer, KeySyslogPort, KeySyslogProtocol, KeySyslogMinLevel, KeySyslogCertificate,
	}
	for _, k := range keys {
		if _, ok := defByKey[k]; !ok {
			t.Errorf("Key constant %q has no entry in Definitions", k)
		}
	}
	if len(keys) != len(Definitions) {
		t.Errorf("key-constant count (%d) != Definitions count (%d) — one drifted from the other", len(keys), len(Definitions))
	}
}

func TestDefinitionDefaultsValidate(t *testing.T) {
	// Each Definition.Default must pass its own check: it is the value HOPS uses when nothing is saved.
	for _, d := range Definitions {
		if err := validate(d, d.Default); err != nil {
			t.Errorf("%s: default %q fails its own validator: %v", d.Key, d.Default, err)
		}
	}
}

// --- Validation ---

func TestValidateInt(t *testing.T) {
	tests := []struct {
		name    string
		key     string
		value   string
		wantErr bool
	}{
		{"valid port", KeyServerPort, "8080", false},
		{"min boundary", KeyServerPort, "1", false},
		{"max boundary", KeyServerPort, "65535", false},
		{"below min", KeyServerPort, "0", true},
		{"above max", KeyServerPort, "65536", true},
		{"non-numeric", KeyServerPort, "abc", true},
		{"empty", KeyServerPort, "", true},
		{"rate limit valid", KeyAuthLoginRateLimitPerMin, "100", false},
		{"rate limit above max", KeyAuthLoginRateLimitPerMin, "10000", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			def := defByKey[tt.key]
			err := validate(def, tt.value)
			if (err != nil) != tt.wantErr {
				t.Errorf("validate(%s, %q): wantErr=%v, got %v", tt.key, tt.value, tt.wantErr, err)
			}
		})
	}
}

func TestValidateLogLevel(t *testing.T) {
	tests := []struct {
		value   string
		wantErr bool
	}{
		{"debug", false}, {"info", false}, {"warn", false}, {"error", false},
		{"DEBUG", false}, // case-insensitive via ToLower
		{"trace", true},
		{"", true},
	}
	for _, tt := range tests {
		def := defByKey[KeyLogLevel]
		err := validate(def, tt.value)
		if (err != nil) != tt.wantErr {
			t.Errorf("log_level %q: wantErr=%v, got %v", tt.value, tt.wantErr, err)
		}
	}
}

func TestValidateCIDRList(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		wantErr bool
	}{
		{"empty array", `[]`, false},
		{"single valid", `["10.0.0.0/8"]`, false},
		{"multiple valid", `["10.0.0.0/8","192.168.1.5/32"]`, false},
		{"ipv6", `["fd00::/8"]`, false},
		{"not JSON", `10.0.0.0/8`, true},
		{"not an array", `{"cidr":"10.0.0.0/8"}`, true},
		{"contains invalid CIDR", `["10.0.0.0/8","not-a-cidr"]`, true},
		{"missing slash", `["10.0.0.0"]`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			def := defByKey[KeyProxyTrustedCIDRs]
			err := validate(def, tt.value)
			if (err != nil) != tt.wantErr {
				t.Errorf("cidr_list %q: wantErr=%v, got %v", tt.value, tt.wantErr, err)
			}
		})
	}
}

// The trusted proxies are checked as the list they are kept as (one row each), never as JSON text: each entry an
// address with a range, in the same words as the text form's check; a setting that isn't such a list is refused.
func TestCheckListTrustedProxies(t *testing.T) {
	for _, ok := range [][]string{nil, {}, {"10.0.0.0/8"}, {"10.0.0.0/8", "192.168.1.5/32"}, {"fd00::/8"}} {
		if err := CheckList(KeyProxyTrustedCIDRs, ok); err != nil {
			t.Errorf("CheckList(%q): %v", ok, err)
		}
	}
	err := CheckList(KeyProxyTrustedCIDRs, []string{"10.0.0.0/8", "10.0.0.0"})
	want := `"10.0.0.0" isn't an address with a range. Write it like 192.168.1.5/32 (one machine) or 172.17.0.0/16 (a network).`
	if err == nil || err.Error() != want {
		t.Errorf("CheckList with a missing range: %v, want %s", err, want)
	}
	if err := validate(defByKey[KeyProxyTrustedCIDRs], `["10.0.0.0"]`); err == nil || err.Error() != want {
		t.Errorf("the text form's words differ: %v", err)
	}
	if CheckList(KeyLogLevel, []string{"info"}) == nil || CheckList("no.such.key", nil) == nil {
		t.Error("a setting that isn't a list of addresses was taken as one")
	}
}

func TestBoolSetting(t *testing.T) {
	if defByKey[KeyStatusChecksEnabled].Default != "true" {
		t.Fatal("status.checks_enabled should default to true")
	}
	for _, bad := range []string{"", "yes", "1", "TRUE", "on"} {
		if err := refused(KeyStatusChecksEnabled, bad); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
	if err := refused(KeyStatusChecksEnabled, "false"); err != nil {
		t.Fatalf("false: %v", err)
	}
}

func TestEnumSetting(t *testing.T) {
	// No current setting is an enum (layout.default_mode was the only one,
	// removed); the type is still checked exactly.
	def := Definition{Key: "test.enum", Type: "enum", Default: "a", Enum: []string{"a", "b"}}
	for _, bad := range []string{"a ", "c", "", "A"} {
		if err := validate(def, bad); err == nil {
			t.Errorf("validate(%q) should be rejected", bad)
		}
	}
	if err := validate(def, "b"); err != nil {
		t.Fatalf("validate(b): %v", err)
	}
	if err := refused("no.such.key", "x"); err == nil {
		t.Error("an unknown key should be refused")
	}
}

// Free layout is gone, so is the layout.default_mode setting.
func TestLayoutDefaultModeRemoved(t *testing.T) {
	if _, ok := Lookup("layout.default_mode"); ok {
		t.Error("layout.default_mode is still a setting")
	}
}

// --- upload limits ---

func TestUploadLimitBoundsAndDefaults(t *testing.T) {
	const mb = 1 << 20
	cases := []struct {
		key           string
		def, min, max int
	}{
		{KeyUploadMaxBytesImport, 50 * mb, 1 * mb, 200 * mb},
		{KeyUploadMaxBytesBackground, 25 * mb, 1 * mb, 100 * mb},
		{KeyUploadMaxBytesIcon, 2 * mb, 1 * mb, 10 * mb},
		// A backup with its pictures is often bigger than an import; it streams to disk, never memory.
		{KeyUploadMaxBytesBackup, 500 * mb, 1 * mb, 1024 * mb},
	}
	for _, c := range cases {
		d := defByKey[c.key]
		if d.Default != strconv.Itoa(c.def) || d.Min != c.min || d.Max != c.max {
			t.Errorf("%s: default/min/max = %s/%d/%d, want %d/%d/%d", c.key, d.Default, d.Min, d.Max, c.def, c.min, c.max)
		}
		if err := validate(d, strconv.Itoa(c.max+1)); err == nil {
			t.Errorf("%s: a value above the ceiling must be refused", c.key)
		}
		if err := validate(d, strconv.Itoa(c.min-1)); err == nil {
			t.Errorf("%s: a value below 1 MB must be refused", c.key)
		}
	}
}

// "Animations" is a global On / Off / Always setting, On
// by default (Always plays even when the device asks for reduced motion). It is
// GUI-set (Settings › Global settings) and stored like every other setting.
func TestAnimationsSettingIsOnOffAlwaysDefaultOn(t *testing.T) {
	if KeyDisplayAnimations != "display.animations" {
		t.Fatalf("key = %q, want display.animations", KeyDisplayAnimations)
	}
	def, ok := defByKey[KeyDisplayAnimations]
	if !ok {
		t.Fatal("display.animations has no definition")
	}
	if def.Type != "enum" || def.Default != AnimationsOn || def.RestartRequired ||
		strings.Join(def.Enum, ",") != "off,on,always" {
		t.Fatalf("definition = %+v, want enum off/on/always, default on, applies live", def)
	}
	if def.Description == "" {
		t.Fatal("display.animations has no description for the admin UI")
	}
	for _, v := range []string{"off", "always", "on"} {
		if err := refused(KeyDisplayAnimations, v); err != nil {
			t.Fatalf("%q: %v", v, err)
		}
	}
	for _, bad := range []string{"true", "false", "", "ON"} {
		if err := refused(KeyDisplayAnimations, bad); err == nil {
			t.Errorf("%q: accepted, want refused", bad)
		}
	}
}

// "Show the edit and Settings buttons when signed out" is a GUI-set bool, On by
// default so nothing changes for anyone who leaves it alone, and applies live.
func TestSignedOutButtonsSettingDefaultsOn(t *testing.T) {
	if KeyDisplaySignedOutButtons != "display.signed_out_buttons" {
		t.Fatalf("key = %q", KeyDisplaySignedOutButtons)
	}
	def, ok := defByKey[KeyDisplaySignedOutButtons]
	if !ok {
		t.Fatal("no definition")
	}
	if def.Type != "bool" || def.Default != "true" || def.RestartRequired {
		t.Fatalf("definition = %+v, want bool, default true, applies live", def)
	}
	// The way back in is said where the setting is.
	want := "To sign in while they're hidden, go to your HOPS address followed by /settings (e.g. http://hops.example.lan:8080/settings) and bookmark it."
	if !strings.Contains(def.Description, want) {
		t.Fatalf("description %q lacks %q", def.Description, want)
	}
	// An installed app has no address bar to type /settings into.
	if app := "The installed HOPS app always shows the gear, since it has no address bar."; !strings.Contains(def.Description, app) {
		t.Fatalf("description %q lacks %q", def.Description, app)
	}
	if err := refused(KeyDisplaySignedOutButtons, "false"); err != nil {
		t.Fatal(err)
	}
}

// "Keep the tabs and Recently used at the top while scrolling" is a GUI-set bool,
// On by default, that applies live; its help says what a short screen keeps.
func TestStickyBarsSettingDefaultsOn(t *testing.T) {
	if KeyDisplayStickyBars != "display.sticky_bars" {
		t.Fatalf("key = %q", KeyDisplayStickyBars)
	}
	def, ok := defByKey[KeyDisplayStickyBars]
	if !ok {
		t.Fatal("no definition")
	}
	if def.Type != "bool" || def.Default != "true" || def.RestartRequired {
		t.Fatalf("definition = %+v, want bool, default true, applies live", def)
	}
	want := "On a short screen (a phone, or a short window) only the tabs stay; Recently used scrolls away to leave room for your tiles."
	if def.Description != want {
		t.Fatalf("description = %q, want %q", def.Description, want)
	}
	if err := refused(KeyDisplayStickyBars, "false"); err != nil {
		t.Fatal(err)
	}
}

// "Date and time style" is a GUI-set choice of four, "named" (18 Nov 2026,
// 14:02) by default, that applies live; anything else is refused.
func TestDateStyleSettingDefaultsNamed(t *testing.T) {
	if KeyDisplayDateStyle != "display.date_style" {
		t.Fatalf("key = %q", KeyDisplayDateStyle)
	}
	def, ok := defByKey[KeyDisplayDateStyle]
	if !ok {
		t.Fatal("no definition")
	}
	if def.Type != "enum" || def.Default != "named" || def.RestartRequired ||
		strings.Join(def.Enum, ",") != "named,numeric,iso,us" {
		t.Fatalf("definition = %+v, want enum named,numeric,iso,us, default named, applies live", def)
	}
	if strings.Count(def.Description, ".") != 1 {
		t.Fatalf("help %q: want one plain sentence", def.Description)
	}
	for _, v := range []string{"numeric", "iso", "us", "named"} {
		if err := refused(KeyDisplayDateStyle, v); err != nil {
			t.Fatalf("%q: %v", v, err)
		}
	}
	for _, bad := range []string{"", "US", "dd/mm/yyyy"} {
		if err := refused(KeyDisplayDateStyle, bad); err == nil {
			t.Errorf("%q: accepted, want refused", bad)
		}
	}
}

// Task 172: one number, Number of backups kept: default 100 (the owner), 3–1000.
func TestBackupCountSetting(t *testing.T) {
	def, ok := defByKey[KeyBackupCount]
	if !ok || def.Type != "int" || def.Default != "100" || def.Min != 3 || def.Max != 1000 || def.ZeroOff {
		t.Fatalf("definition = %+v", def)
	}
	for _, old := range []string{"backup.keep_count", "backup.keep_days", "backup.max_count"} {
		if _, ok := defByKey[old]; ok {
			t.Errorf("%s must be gone from the registry", old)
		}
	}
	if err := refused(KeyBackupCount, "2"); err == nil {
		t.Fatal("2 accepted")
	}
	if err := refused(KeyBackupCount, "1001"); err == nil {
		t.Fatal("1001 accepted")
	}
	if err := refused(KeyBackupCount, "5"); err != nil {
		t.Fatalf("5: %v", err)
	}
}

// Task 172 §3.4, as the owner ruled again on 2026-12-05 ("what it actually had"): 3.0/3.1's three settings become the
// one number, and the number is what the old settings actually kept: "Always keep the newest", capped by "Never keep
// more than", inside 3–1000; "Also keep every backup newer than" doesn't change it. An "Always keep the newest" that
// can't be read gives its old default, 10, and is said. (The upgrade's use of it: store's oldtables tests.)
func TestOldBackupNumber(t *testing.T) {
	for _, tc := range []struct {
		name     string
		rows     map[string]string
		want     int
		unmapped bool
	}{
		{"the old defaults keep the newest 10", map[string]string{"backup.keep_count": "10", "backup.keep_days": "0", "backup.max_count": "100"}, 10, false},
		{"keeping by age doesn't change the number", map[string]string{"backup.keep_count": "10", "backup.keep_days": "30", "backup.max_count": "250"}, 10, false},
		{"a ceiling below the newest caps it", map[string]string{"backup.keep_count": "200", "backup.max_count": "150"}, 150, false},
		{"a higher ceiling doesn't raise it", map[string]string{"backup.keep_count": "5", "backup.max_count": "20"}, 5, false},
		{"no newest stored: its old default", map[string]string{"backup.max_count": "1000"}, 10, false},
		{"an unreadable ceiling is the old default ceiling", map[string]string{"backup.keep_count": "50", "backup.max_count": "lots"}, 50, false},
		{"below today's least", map[string]string{"backup.keep_count": "1"}, 3, false},
		{"above today's most", map[string]string{"backup.keep_count": "5000", "backup.max_count": "5000"}, 1000, false},
		{"an unreadable newest: its old default, said", map[string]string{"backup.keep_count": "lots", "backup.max_count": "100"}, 10, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			def := defByKey[KeyBackupCount]
			keep, hadKeep := tc.rows["backup.keep_count"]
			ceiling, hadMax := tc.rows["backup.max_count"]
			n, _, unreadable := OldBackupNumber(keep, ceiling, hadKeep, hadMax, def.Min, def.Max)
			if n != tc.want || unreadable != tc.unmapped {
				t.Fatalf("OldBackupNumber = %d (unreadable %v), want %d (unreadable %v)", n, unreadable, tc.want, tc.unmapped)
			}
		})
	}
}

// ZeroOff is explicit: exactly the numeric settings that may be 0 (Min 0) and mean "off" by it. A new numeric
// setting with no minimum must be marked ZeroOff on purpose (or given a minimum), never shown as a tick box by accident.
func TestZeroOffIsExplicit(t *testing.T) {
	numeric := map[string]bool{"int": true, "duration_seconds": true, "duration_minutes": true, "duration_hours": true}
	var got []string
	for _, d := range Definitions {
		if d.ZeroOff {
			got = append(got, d.Key)
			if !numeric[d.Type] || d.Min != 0 {
				t.Errorf("%s: ZeroOff needs a numeric type and Min 0 (type %s, min %d)", d.Key, d.Type, d.Min)
			}
		} else if numeric[d.Type] && d.Min == 0 {
			t.Errorf("%s: a numeric setting with no minimum must say whether 0 means off (ZeroOff) or get a Min", d.Key)
		}
	}
	want := []string{KeyAuthSessionIdleHours, KeyEditModeIdleTimeoutMinutes}
	if len(got) != len(want) {
		t.Fatalf("ZeroOff settings = %v, want %v", got, want)
	}
	for _, k := range want {
		found := false
		for _, g := range got {
			found = found || g == k
		}
		if !found {
			t.Errorf("%s should be ZeroOff", k)
		}
	}
}

// "Listen on": every network connection (the default) or this computer
// only; it applies after a restart, like the port beside it.
func TestListenOnSetting(t *testing.T) {
	def, ok := defByKey[KeyServerListen]
	if !ok {
		t.Fatal("server.listen has no definition")
	}
	if def.Type != "enum" || def.Default != ListenAll || !def.RestartRequired || strings.Join(def.Enum, ",") != "all,local" {
		t.Fatalf("definition = %+v", def)
	}
	if ListenHost(ListenAll) != "" || ListenHost(ListenLocal) != "127.0.0.1" || ListenHost("junk") != "" {
		t.Fatal("ListenHost: all → every interface, local → 127.0.0.1")
	}
	if err := refused(KeyServerListen, "0.0.0.0"); err == nil {
		t.Fatal("an address was accepted: only the two choices are")
	}
	if err := refused(KeyServerListen, ListenLocal); err != nil {
		t.Fatalf("local: %v", err)
	}
}

// Task 72 (plain words 4.1, guard 4): a refused value says what to do in
// plain words, never the setting's key ("backup.count") or Go error text.
func TestValidateErrorsNameNoKeys(t *testing.T) {
	key := regexp.MustCompile(`\b[a-z]+\.[a-z_]+\b`)
	bad := []string{"abc", "-5", "99999999999", "maybe", `["not-a-cidr"]`, "{", "x"}
	for _, d := range Definitions {
		for _, v := range bad {
			err := refused(d.Key, v)
			if err == nil {
				continue
			}
			// "example.com" is the example a domain's refusal gives (Task 138), never a key.
			if key.MatchString(strings.ReplaceAll(err.Error(), "example.com", "")) || strings.Contains(err.Error(), "strconv") || strings.Contains(err.Error(), "invalid character") {
				t.Errorf("%s=%q: %q names a key or a Go error", d.Key, v, err.Error())
			}
		}
	}
	if err := refused(KeyAuthSessionIdleHours, "99999"); err == nil || err.Error() != "Use a whole number of hours from 1 to 8,760 (or switch it off)." {
		t.Errorf("ZeroOff range: %v", err)
	}
}

// Task 72 fix round 2: a setting whose minimum is 0 (0 is Off) refuses a
// negative number with the plain range, never stores it.
func TestMinZeroSettingRefusesNegative(t *testing.T) {
	want := "Use a whole number of hours from 1 to 8,760 (or switch it off)."
	if err := refused(KeyAuthSessionIdleHours, "-5"); err == nil || err.Error() != want {
		t.Errorf("-5 = %v, want %q", err, want)
	}
	if err := refused(KeyAuthSessionIdleHours, "0"); err != nil {
		t.Errorf("0 (Off) refused: %v", err)
	}
}

// Task 128: sending logs to a syslog server is off by default and its fields are checked. (Sending is on exactly while
// a server is saved: the store's rule, tested in store's settings tests.)
func TestSyslogSettings(t *testing.T) {
	if d := defByKey[KeySyslogProtocol]; strings.Join(d.Enum, ",") != strings.Join([]string{syslogsend.ProtoUDP, syslogsend.ProtoTCP, syslogsend.ProtoTLS}, ",") {
		t.Fatalf("protocol choices %v differ from the sender's", d.Enum)
	}
	for key, want := range map[string]string{KeySyslogEnabled: "false", KeySyslogServer: "", KeySyslogPort: "514",
		KeySyslogProtocol: "udp", KeySyslogMinLevel: "info", KeySyslogCertificate: ""} {
		if got := defByKey[key].Default; got != want {
			t.Errorf("%s: default %q, want %q", key, got, want)
		}
	}
	for _, port := range []string{"0", "65536", "-1", "x"} {
		if err := refused(KeySyslogPort, port); err == nil {
			t.Errorf("port %q accepted", port)
		}
	}
	for _, bad := range []string{"udp://192.168.1.5", "192.168.1.5:514", " 192.168.1.5", "two words"} {
		if err := refused(KeySyslogServer, bad); err == nil {
			t.Errorf("server %q accepted", bad)
		}
	}
	if err := refused(KeySyslogProtocol, "TLS"); err == nil {
		t.Error("protocol must be one of the choices exactly")
	}
	if err := refused(KeySyslogCertificate, "-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n"); err == nil ||
		!strings.Contains(err.Error(), "private key") {
		t.Errorf("a private key was accepted: %v", err)
	}
	for _, ok := range []string{"192.168.1.5", ""} {
		if err := refused(KeySyslogServer, ok); err != nil {
			t.Errorf("server %q refused: %v", ok, err)
		}
	}
}

// Task 182: the Time zone row has no box and no list: the map under it is the one way to choose. Its explanation
// and its refusal say so, and never name a box, a list or a Pick on the map button that isn't there.
func TestTimeZone_WordsNameTheMap(t *testing.T) {
	def, ok := Lookup(KeyTimeZone)
	if !ok {
		t.Fatal("no Time zone setting")
	}
	err := refused(KeyTimeZone, "Mars/Olympus_Mons")
	if err == nil {
		t.Fatal("an unknown time zone was accepted")
	}
	for what, text := range map[string]string{"explanation": def.Description, "refusal": err.Error()} {
		// Task 185: the map has no city dots any more, and no city is named.
		for _, gone := range []string{"Type part", "type part", "from the list", "Pick on the map", " box", "city", "dot"} {
			if strings.Contains(text, gone) {
				t.Errorf("the %s still says %q: %s", what, gone, text)
			}
		}
		if !strings.Contains(text, "on the map") {
			t.Errorf("the %s doesn't say to choose on the map: %s", what, text)
		}
	}
	if err := refused(KeyTimeZone, "Europe/London"); err != nil {
		t.Errorf("Europe/London refused: %v", err)
	}
}

// A setting that is only what each dashboard starts from says so in its description, in one sentence, the
// same words on each: the page has no other mark for it.
func TestDashboardStartingPointsSayADashboardCanChooseDifferently(t *testing.T) {
	const want = "A dashboard can choose differently in its settings."
	for _, key := range []string{KeyEditModeIdleTimeoutMinutes, KeyFoldersAnimatedBackgrounds, KeyStatusCheckIntervalMinutes, KeyStatusCheckTimeoutSeconds} {
		def, ok := defByKey[key]
		if !ok {
			t.Fatalf("%s: no definition", key)
		}
		if strings.Count(def.Description, want) != 1 {
			t.Errorf("%s: description %q must say %q once", key, def.Description, want)
		}
	}
}

// Moving folder backgrounds says what it does now, from the reader's side: a folder's slideshow moves from picture to
// picture, or stays on its first (owner, 2026-12-08: "i dont recall videos ever been mentioned. drop references to it").
func TestMovingFolderBackgroundsSaysWhatItDoes(t *testing.T) {
	d, ok := Lookup(KeyFoldersAnimatedBackgrounds)
	if !ok {
		t.Fatal("no Moving folder backgrounds setting")
	}
	const want = "Lets a folder's slideshow move from background to background. Untick to show only the first background of " +
		"each folder slideshow, which is kinder to slow devices. A dashboard can choose differently in its settings."
	if d.Description != want {
		t.Errorf("got  %q\nwant %q", d.Description, want)
	}
}

// The settings texts of 2026-12-09, word for word as the owner approved them ("yes" / "ok" / "yes please use"): Stay
// signed in for and Sign out when unused for ("do these 2 options contradict each other?"), Leave edit mode after
// ("what about unsaved changes?"), Largest backup you can upload, and Number of backups kept ("confusing").
func TestSettingsTextsOf20261209(t *testing.T) {
	want := map[string]string{
		KeyAuthSessionLifetimeHours: "The longest you stay signed in on a browser before HOPS asks for your password again, however much " +
			"you use it. Applies the next time you sign in; browsers already signed in keep the time they had. Sign out on a " +
			"browser to end it sooner.",
		KeyAuthSessionIdleHours: "Ticked: a browser that hasn't saved, deleted or started anything for this long is signed out sooner. " +
			"Just looking at pages, and status dots updating, don't count. Unticked: only Stay signed in for applies.",
		KeyUploadMaxBytesBackup: "The biggest backup file that Add a backup from a file (Settings › Backups) accepts. Backups with " +
			"icons and backgrounds are often over 50 MB. If one of yours is refused as too big, raise this.",
		KeyEditModeIdleTimeoutMinutes: "If you're editing a dashboard and don't use the page (mouse, keyboard or touch) for this long, " +
			"HOPS leaves edit mode, so nothing gets changed by accident later. Unsaved changes are never thrown away: HOPS asks " +
			"whether to save them, discard them or keep editing. You stay signed in. Unticked: you stay in edit mode until you " +
			"leave it. A dashboard can choose differently in its settings.",
		KeyBackupCount: "How many backups HOPS keeps, not counting pinned ones. Pin a backup on Settings › Backups to keep it " +
			"until you delete it. When there are more, HOPS deletes the oldest unpinned ones after each new backup and once a " +
			"day, or when you click Clean up now on Settings › Backups.",
	}
	for _, d := range Definitions {
		if w, ok := want[d.Key]; ok {
			if d.Description != w {
				t.Errorf("%s:\n got %q\nwant %q", d.Key, d.Description, w)
			}
			delete(want, d.Key)
		}
	}
	if len(want) != 0 {
		t.Errorf("settings not found: %v", want)
	}
}
