package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/helperbundle"
	"github.com/weaversgrainthorpe/HOPS/internal/helperbundle/bundletest"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// These tests render the install scripts and parse them (sh -n, shellcheck
// when it is there); they never run one as it is. The only shell they run is cut out
// of the rendered script: a quoted assignment, the pure uname mapping
// function, and the checksum and root stage pieces (fixed text) with stub
// hashers and a FAKE hops-helper that only records how it was run; and, once,
// the whole script in a closed room (installShRoom) with that same fake. The
// real helper is never run.

const testBundleVersion = "9.9.9"

// withBundle gives the rig's HOPS a synthetic helper bundle, the new tables
// (where the settings row holds the address, as start-up hands them over)
// and an address.
func withBundle(g *helperRig, addr string) {
	g.t.Helper()
	g.rt.storeDB = settingsDBOf(g.t, g.rt)
	g.rt.helperBundle = helperbundle.Load(bundletest.MapFS(testBundleVersion, nil), testBundleVersion)
	if g.rt.helperBundle.State != helperbundle.Ready {
		g.t.Fatalf("bundle: %s", g.rt.helperBundle.Problem)
	}
	if addr != "" {
		setAddress(g, addr, http.StatusOK)
	}
}

func setAddress(g *helperRig, addr string, want int) *httptest.ResponseRecorder {
	g.t.Helper()
	if g.rt.storeDB == nil {
		g.rt.storeDB = settingsDBOf(g.t, g.rt) // the settings row is in the new tables
	}
	b, _ := json.Marshal(map[string]string{"helperAddress": addr})
	w := g.admin("PUT", "/api/helpers/address", string(b))
	if w.Code != want {
		g.t.Fatalf("PUT address %q: %d %s, want %d", addr, w.Code, w.Body, want)
	}
	return w
}

// says: a refusal's body holds text, as the script it is (install.sh's
// refusals are a script that prints the words) or as plain words.
func says(body, text string) bool {
	return strings.Contains(body, text) || strings.Contains(body, shellQuote(text))
}

func shParses(t *testing.T, script string) {
	t.Helper()
	cmd := exec.Command("sh", "-n")
	cmd.Stdin = strings.NewReader(script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sh -n: %v\n%s\n---\n%s", err, out, script)
	}
	if _, err := exec.LookPath("shellcheck"); err == nil {
		cmd := exec.Command("shellcheck", "-s", "sh", "-S", "warning", "-")
		cmd.Stdin = strings.NewReader(script)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("shellcheck: %v\n%s", err, out)
		}
	}
}

// shValue evaluates one assignment line cut from a script and returns the
// variable's value: what the shell really reads.
func shValue(t *testing.T, script, name string) string {
	t.Helper()
	m := regexp.MustCompile(`(?m)^\s*` + name + `=(.*)$`).FindStringSubmatch(script)
	if m == nil {
		t.Fatalf("no %s= in\n%s", name, script)
	}
	out, err := exec.Command("sh", "-c", name+"="+m[1]+"\nprintf '%s' \"$"+name+"\"").Output()
	if err != nil {
		t.Fatalf("evaluating %s=%s: %v", name, m[1], err)
	}
	return string(out)
}

// psLiteral reads the PowerShell single-quoted string starting at s[0]:
// its value and the rest after it. Every kind of single quote ends it
// unless doubled, as PowerShell reads it.
func psLiteral(t *testing.T, s string) (string, string) {
	t.Helper()
	isQ := func(r rune) bool { return strings.ContainsRune("'\u2018\u2019\u201A\u201B", r) }
	rs := []rune(s)
	if len(rs) == 0 || !isQ(rs[0]) {
		t.Fatalf("not a quoted literal: %.40q", s)
	}
	var b strings.Builder
	for i := 1; i < len(rs); i++ {
		if isQ(rs[i]) {
			if i+1 < len(rs) && isQ(rs[i+1]) {
				b.WriteRune(rs[i+1])
				i++
				continue
			}
			return b.String(), string(rs[i+1:])
		}
		b.WriteRune(rs[i])
	}
	t.Fatalf("unterminated literal: %.60q", s)
	return "", ""
}

func psValue(t *testing.T, script, prefix string) string {
	t.Helper()
	i := strings.Index(script, prefix)
	if i < 0 {
		t.Fatalf("no %q in\n%s", prefix, script)
	}
	v, _ := psLiteral(t, script[i+len(prefix):])
	return v
}

func TestInstallScriptsNeedAValidUnusedCode(t *testing.T) {
	g := newHelperRig(t)
	withBundle(g, "http://hops.example.lan:8080")

	used := g.mintCode()
	if w := g.pair(used, nil); w.Code != http.StatusOK {
		t.Fatalf("pair: %d", w.Code)
	}
	expired, _, err := store.MintHelperCode(context.Background(), g.sdb, time.Now().Add(-2*time.Hour).UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	for _, script := range []string{"install.sh", "install.ps1"} {
		for name, c := range map[string]struct {
			query, want string
			status      int
		}{
			"no code":  {"", helperNoCodeText, http.StatusForbidden},
			"unknown":  {"?code=AAAA-BBBB-CCCC-DDDD", helperCodeUsedText, http.StatusForbidden},
			"used":     {"?code=" + used, helperCodeUsedText, http.StatusForbidden},
			"expired":  {"?code=" + expired, helperCodeUsedText, http.StatusForbidden},
			"bad key":  {"?update=123.abc", helperUpdateOldText, http.StatusForbidden},
			"both":     {"?code=" + used + "&update=1.2", helperBothText, http.StatusBadRequest},
			"no value": {"?code=", helperNoCodeText, http.StatusForbidden},
		} {
			w := g.anon("GET", "/api/helpers/"+script+c.query, "")
			if w.Code != c.status || !says(w.Body.String(), c.want) {
				t.Errorf("%s %s: %d %q, want %d with %q", script, name, w.Code, w.Body, c.status, c.want)
			}
			if ct := w.Header().Get("Content-Type"); ct != "text/plain; charset=utf-8" {
				t.Errorf("%s %s: content type %q", script, name, ct)
			}
			if script == "install.sh" {
				// Piped to sh, the refusal prints its words and fails.
				shParses(t, w.Body.String())
				if !strings.HasSuffix(w.Body.String(), "exit 1\n") {
					t.Errorf("%s %s: %q doesn't fail", script, name, w.Body)
				}
			}
		}
	}
}

func TestInstallShHoldsAddressCodeAndDownloads(t *testing.T) {
	g := newHelperRig(t)
	// An address whose path holds every character a shell cares about.
	addr := "http://hops.example.lan:8080/it's/$(touch%20x)/`id`/\"q\";&|<>*~!\\"
	withBundle(g, addr+"/")
	code := g.mintCode()
	// Typed in lower case with spaces, the code still works, and still reads back exactly.
	typed := strings.ToLower(strings.ReplaceAll(code, "-", " "))
	w := g.anon("GET", "/api/helpers/install.sh?code="+strings.ReplaceAll(typed, " ", "%20"), "")
	if w.Code != http.StatusOK {
		t.Fatalf("install.sh: %d %s", w.Code, w.Body)
	}
	script := w.Body.String()
	shParses(t, script)

	if got := shValue(t, script, "hops"); got != addr {
		t.Errorf("hops reads as %q, want %q", got, addr)
	}
	if !strings.Contains(script, `--code `+shellQuote(typed)+` "$@"`) {
		t.Errorf("the install doesn't pass the code then the line's options:\n%s", script)
	}
	if !strings.Contains(script, `$sudo /bin/sh -c "$root_stage" hops-stage "$sum" "$bin" install --hops "$hops"`) {
		t.Errorf("no sudo install line:\n%s", script)
	}
	b := g.rt.helperBundle
	for _, f := range b.Files {
		if f.OS == "windows" {
			if strings.Contains(script, f.Name) {
				t.Errorf("install.sh names %s", f.Name)
			}
			continue
		}
		target := f.OS + "-" + f.Arch
		block := regexp.MustCompile(`(?s)\n\t` + target + `\)\n(.*?);;`).FindStringSubmatch(script)
		if block == nil {
			t.Fatalf("no case for %s", target)
		}
		wantURL := addr + "/api/helpers/download/" + f.Name + "?code=" + strings.ReplaceAll(typed, " ", "+")
		if got := shValue(t, block[1], "url"); got != wantURL {
			t.Errorf("%s url %q, want %q", f.Arch, got, wantURL)
		}
		if got := shValue(t, block[1], "sum"); got != f.SHA256 {
			t.Errorf("%s sum %q", f.Arch, got)
		}
	}
}

// hops_target, cut from the rendered script, maps every uname the brief
// names (it's a pure function: it only prints).
func TestInstallShMapsUname(t *testing.T) {
	g := newHelperRig(t)
	withBundle(g, "http://hops.example.lan:8080")
	w := g.anon("GET", "/api/helpers/install.sh?code="+g.mintCode(), "")
	script := w.Body.String()
	fn := regexp.MustCompile(`(?s)\nsay\(\) \{.*?\n\}\n.*?\nhops_target\(\) \{.*?\n\}\n`).FindString(script)
	if fn == "" {
		t.Fatalf("no hops_target in\n%s", script)
	}
	for _, c := range []struct{ os, m, out, err string }{
		{"Linux", "x86_64", "linux-amd64", ""},
		{"Linux", "amd64", "linux-amd64", ""},
		{"Linux", "aarch64", "linux-arm64", ""},
		{"Linux", "arm64", "linux-arm64", ""},
		{"Linux", "armv7l", "linux-armv7", ""},
		{"Linux", "armv8l", "linux-armv7", ""},
		{"Linux", "armv6l", "", "This processor (armv6) has no HOPS helper."},
		{"Linux", "i686", "", "This processor (i686) has no HOPS helper."},
		{"Linux", "i386", "", "This processor (i386) has no HOPS helper."},
		{"Linux", "riscv64", "", "This processor (riscv64) has no HOPS helper."},
		{"Darwin", "arm64", "darwin-arm64", ""},
		{"Darwin", "x86_64", "darwin-amd64", ""},
		{"Darwin", "i386", "", "This Mac's processor (i386) has no HOPS helper."},
		{"FreeBSD", "amd64", "", "This system (FreeBSD) has no HOPS helper yet."},
	} {
		cmd := exec.Command("sh", "-c", fn+`hops_target "$1" "$2"`, "sh", c.os, c.m)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if c.err == "" {
			if err != nil || strings.TrimSpace(string(out)) != c.out {
				t.Errorf("%s %s: %q %v %q, want %s", c.os, c.m, out, err, stderr.String(), c.out)
			}
			continue
		}
		if err == nil || strings.TrimSpace(stderr.String()) != c.err || len(out) != 0 {
			t.Errorf("%s %s: out %q err %v stderr %q, want refusal %q", c.os, c.m, out, err, stderr.String(), c.err)
		}
	}
}

func TestInstallPs1HoldsAddressCodeAndAccount(t *testing.T) {
	g := newHelperRig(t)
	addr := "https://hops.example.lan/it's/‘curly’/$(x)/`y`;\"z\""
	withBundle(g, addr)
	code := g.mintCode()
	w := g.anon("GET", "/api/helpers/install.ps1?code="+code, "")
	if w.Code != http.StatusOK {
		t.Fatalf("install.ps1: %d %s", w.Code, w.Body)
	}
	s := w.Body.String()
	if got := psValue(t, s, "$hops = "); got != addr {
		t.Errorf("$hops reads as %q, want %q", got, addr)
	}
	if got := psValue(t, s, "'--code', "); got != code {
		t.Errorf("code reads as %q", got)
	}
	for _, want := range []string{
		"param([string]$Folder = '')",
		"'--account', $who",
		"[Security.Principal.WindowsIdentity]::GetCurrent()",
		"$argv += @('--folder', $Folder)",
		"$argv += @('--default-folder', (Join-Path ([Environment]::GetFolderPath('MyDocuments')) 'HOPS actions'))",
		"if ($env:OS -ne 'Windows_NT')",
		"On Linux or macOS, use their command from HOPS (Settings > HOPS helpers).",
		"Install-HopsHelper -Folder $Folder",
		"\"The install didn't finish. If nothing above says why, something else", // no raw exit code (Task 6.1, R5-16)
	} {
		if !strings.Contains(s, want) {
			t.Errorf("install.ps1 lacks %q", want)
		}
	}
	noSecondPowerShell(t, "install.ps1", s)
	checksForAdmin(t, "install.ps1", s, "Nothing was installed.", "Invoke-WebRequest")
	// H1: a standard account can't be helped by "Run as administrator" (the
	// scripts would run as the administrator who said yes), so it is told apart.
	check := strings.Index(s, "$me.Claims | Where-Object { $_.Value -eq 'S-1-5-32-544' }")
	refuse := strings.Index(s, "on Windows that account must be an administrator. $who isn't one. Sign in to an administrator account "+
		"(the one the scripts should run as), or make $who an administrator, and run the command again. Nothing was installed.")
	if check < 0 || refuse < check || refuse > strings.Index(s, "Invoke-WebRequest") {
		t.Errorf("the administrator check is missing or comes too late (check %d, refusal %d)", check, refuse)
	}
	// I1: the download goes straight into the private folder, is checked
	// there before it runs, and nothing passes through the account's own
	// temp folder, where a program of the account could swap it.
	hasPrivateFolder(t, "install.ps1", s)
	inOrder(t, "install.ps1", s,
		"$stage = New-HopsHelperFolder",
		"$exe = Join-Path $stage 'hops-helper.exe'",
		"Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $exe",
		"Get-FileHash -Algorithm SHA256 -LiteralPath $exe",
		"if ($got -ne $sum) {",
		"& $exe @argv 2>&1",
		"$code = $LASTEXITCODE",
		"} finally {",
		"Remove-HopsHelperFolder $stage",
	)
	// Stopped part way with nothing said (security software): says where to look.
	if !strings.Contains(s, "If this computer's security software stopped it, its notifications say so.") {
		t.Error("an install that is stopped from outside doesn't say where to look")
	}
	for _, f := range g.rt.helperBundle.Files {
		if f.OS != "windows" {
			if strings.Contains(s, f.Name) {
				t.Errorf("install.ps1 names %s", f.Name)
			}
			continue
		}
		i := strings.Index(s, "'"+strings.ToUpper(f.Arch)+"' { $url = ")
		if i < 0 {
			t.Fatalf("no case for %s", f.Arch)
		}
		rest := s[i+len("'"+strings.ToUpper(f.Arch)+"' { $url = "):]
		u, rest := psLiteral(t, rest)
		if want := addr + "/api/helpers/download/" + f.Name + "?code=" + code; u != want {
			t.Errorf("%s url %q, want %q", f.Arch, u, want)
		}
		if sum := psValue(t, rest, "$sum = "); sum != f.SHA256 {
			t.Errorf("%s sum %q", f.Arch, sum)
		}
	}
	// Plain ASCII apart from the values: Windows PowerShell reads it whatever its code page.
	escaped := psQuote(addr)
	plain := strings.ReplaceAll(s, escaped[1:len(escaped)-1], "")
	for i, r := range plain {
		if r > 0x7e || (r < 0x20 && r != '\n' && r != '\r') {
			t.Fatalf("install.ps1 has %q at %d", r, i)
		}
	}
	// Braces and brackets balance outside the quoted values.
	depth := map[rune]int{}
	for _, r := range plain {
		switch r {
		case '{', '(', '[':
			depth[r]++
		case '}':
			depth['{']--
		case ')':
			depth['(']--
		case ']':
			depth['[']--
		}
	}
	for r, d := range depth {
		if d != 0 {
			t.Errorf("%c unbalanced by %d", r, d)
		}
	}
}

// Task 5.A8g: Bitdefender on Windows 11 stopped an install whose script
// started a second PowerShell (hidden, encoded, past the script policy, as
// administrator), which is what malware does. The Windows lines are pasted
// into a PowerShell opened as administrator, so no script starts another
// program than the HOPS helper.
func noSecondPowerShell(t *testing.T, name, s string) {
	t.Helper()
	for _, never := range []string{"Start-Process", "RunAs", "EncodedCommand", "ToBase64String", "ExecutionPolicy", "WindowStyle", "powershell.exe",
		"Invoke-Expression", "iex ", "GetTempPath", "$env:TEMP", "$env:SystemRoot"} {
		if strings.Contains(strings.ToLower(s), strings.ToLower(never)) {
			t.Errorf("%s uses %q", name, never)
		}
	}
}

// checksForAdmin: a PowerShell not opened as administrator is refused before
// before (and before the private folder is made), saying how to open one.
func checksForAdmin(t *testing.T, name, s, outcome, before string) {
	t.Helper()
	inOrder(t, name, s,
		"[Security.Principal.WindowsBuiltInRole]::Administrator",
		"if (-not (Test-HopsAdministrator)) {",
		"This command needs PowerShell opened as administrator, and this one isn't. "+outcome+
			" Click Start, type powershell, click `\"Run as administrator`\" on the right, click Yes, then paste the command again there.",
		"$stage = New-HopsHelperFolder",
		before,
	)
}

// hasPrivateFolder: made new in Windows' own Temp folder, owned by
// Administrators, open to SYSTEM and Administrators only, and checked.
func hasPrivateFolder(t *testing.T, name, s string) {
	t.Helper()
	inOrder(t, name, s,
		"function New-HopsHelperFolder {",
		"[Environment]::GetFolderPath('Windows')) 'Temp') ('hops-helper-' + [guid]::NewGuid().ToString('N'))",
		"if (Test-Path -LiteralPath $dir) { throw",
		"$sec.SetOwner($admins)",
		"$sec.SetAccessRuleProtection($true, $false)",
		"foreach ($who in $system, $admins) {",
		"[IO.FileSystemAclExtensions]::CreateDirectory($sec, $dir)", // PowerShell 7
		"[IO.Directory]::CreateDirectory($dir, $sec)",               // Windows PowerShell
		"[IO.FileAttributes]::ReparsePoint",
		"GetOwner([Security.Principal.SecurityIdentifier]) -ne $admins",
	)
	if n := strings.Count(s, "AddAccessRule("); n != 1 {
		t.Errorf("%s gives access in %d places", name, n)
	}
}

func inOrder(t *testing.T, name, s string, parts ...string) {
	t.Helper()
	at := 0
	for _, p := range parts {
		i := strings.Index(s[at:], p)
		if i < 0 {
			t.Errorf("%s lacks %q (or it comes too early)", name, p)
			continue
		}
		at += i + len(p)
	}
}

// PowerShell's quoting, checked against every quote PowerShell knows.
func TestPsQuote(t *testing.T) {
	for _, s := range []string{"", "plain", "it's", "‘a’ ‚b‛", "''", "$(x) `y` \"z\"", `C:\Users\jo\HOPS actions`} {
		q := psQuote(s)
		got, rest := psLiteral(t, q)
		if got != s || rest != "" {
			t.Errorf("psQuote(%q) = %s reads back %q rest %q", s, q, got, rest)
		}
	}
}

func TestShellQuote(t *testing.T) {
	for _, s := range []string{"", "plain", "it's", "'", "a b", "$(id) `id` \"x\" ; & | \\ \n *"} {
		out, err := exec.Command("sh", "-c", "printf '%s' "+shellQuote(s)).Output()
		if err != nil || string(out) != s {
			t.Errorf("shellQuote(%q): %q %v", s, out, err)
		}
	}
}

func TestDownloadWithCodeOrSession(t *testing.T) {
	g := newHelperRig(t)
	withBundle(g, "http://hops.example.lan:8080")
	code := g.mintCode()
	g.rt.downloadLimiter.Stop()
	g.rt.downloadLimiter = NewRateLimiter(100, time.Minute)
	b := g.rt.helperBundle
	check := func(name string, w *httptest.ResponseRecorder, f helperbundle.File) {
		t.Helper()
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body)
		}
		sum := sha256.Sum256(w.Body.Bytes())
		if hex.EncodeToString(sum[:]) != f.SHA256 || int64(w.Body.Len()) != f.Size {
			t.Errorf("%s: bytes don't match the manifest", name)
		}
		if w.Header().Get("Content-Length") != strconv.FormatInt(f.Size, 10) {
			t.Errorf("%s: content length %q", name, w.Header().Get("Content-Length"))
		}
	}
	for _, f := range b.Files {
		check("code "+f.Name, g.anon("GET", helperDownloadPrefix+f.Name+"?code="+code, ""), f)
	}
	// A signed-in admin needs no code.
	f := b.Files[0]
	req := httptest.NewRequest("GET", helperDownloadPrefix+f.Name, nil)
	req.Header.Set("Cookie", "hops_session="+g.session)
	check("session", g.do(req), f)
	// An update key.
	var info struct{ UpdateKey string }
	json.Unmarshal(g.admin("GET", "/api/helpers/install-info", "").Body.Bytes(), &info)
	check("key", g.anon("GET", helperDownloadPrefix+f.Name+"?key="+info.UpdateKey, ""), f)
	// HEAD answers without the body.
	if w := g.anon("HEAD", helperDownloadPrefix+f.Name+"?code="+code, ""); w.Code != http.StatusOK || w.Body.Len() != 0 {
		t.Errorf("HEAD: %d len %d", w.Code, w.Body.Len())
	}

	// Checking the code didn't use it: it still pairs, and then opens nothing.
	if w := g.pair(code, nil); w.Code != http.StatusOK {
		t.Fatalf("pair after downloads: %d %s", w.Code, w.Body)
	}
	for name, c := range map[string]struct {
		target, want string
		status       int
	}{
		"used code":  {helperDownloadPrefix + f.Name + "?code=" + code, helperCodeUsedText, http.StatusForbidden},
		"nothing":    {helperDownloadPrefix + f.Name, helperDownloadNeeds, http.StatusForbidden},
		"bad key":    {helperDownloadPrefix + f.Name + "?key=" + info.UpdateKey + "0", helperUpdateOldText, http.StatusForbidden},
		"no such":    {helperDownloadPrefix + "manifest.json?key=" + info.UpdateKey, `no HOPS helper download called "manifest.json"`, http.StatusNotFound},
		"traversal":  {helperDownloadPrefix + "..%2fmanifest.json?key=" + info.UpdateKey, "no HOPS helper download called", http.StatusNotFound},
		"wrong verb": {helperDownloadPrefix + f.Name + "?key=" + info.UpdateKey, "Method not allowed", http.StatusMethodNotAllowed},
	} {
		method := "GET"
		if name == "wrong verb" {
			method = "POST"
		}
		w := g.anon(method, c.target, "")
		if w.Code != c.status || !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("%s: %d %q, want %d %q", name, w.Code, w.Body, c.status, c.want)
		}
	}
}

func TestNoBundleIsSaid(t *testing.T) {
	g := newHelperRig(t)
	setAddress(g, "http://hops.example.lan:8080", http.StatusOK)
	g.rt.helperBundle = helperbundle.Load(fstest.MapFS{".gitkeep": &fstest.MapFile{}}, testBundleVersion)
	code := g.mintCode()
	for _, target := range []string{"/api/helpers/install.sh?code=" + code, "/api/helpers/install.ps1?code=" + code,
		helperDownloadPrefix + helperbundle.FileName(testBundleVersion, helperbundle.Targets[0]) + "?code=" + code} {
		w := g.anon("GET", target, "")
		if w.Code != http.StatusNotFound || !says(w.Body.String(), "This HOPS was built without the HOPS helper downloads.") {
			t.Errorf("%s: %d %q", target, w.Code, w.Body)
		}
	}
	var info helperInstallInfo
	json.Unmarshal(g.admin("GET", "/api/helpers/install-info", "").Body.Bytes(), &info)
	if info.Downloads.Available || info.Downloads.Problem != helperbundle.NoBundleMessage || info.Downloads.Files == nil {
		t.Errorf("install-info %+v", info.Downloads)
	}
}

func TestUpdateLinesKeepThePairing(t *testing.T) {
	g := newHelperRig(t)
	withBundle(g, "http://hops.example.lan:8080")
	w := g.admin("GET", "/api/helpers/install-info", "")
	var info helperInstallInfo
	if err := json.Unmarshal(w.Body.Bytes(), &info); err != nil || w.Code != http.StatusOK {
		t.Fatalf("install-info: %d %s", w.Code, w.Body)
	}
	if info.UpdateKey == "" || time.Until(info.UpdateKeyExpiresAt) < 59*time.Minute || time.Until(info.UpdateKeyExpiresAt) > time.Hour {
		t.Fatalf("update key %q until %s", info.UpdateKey, info.UpdateKeyExpiresAt)
	}
	if info.HelperAddress != "http://hops.example.lan:8080" || !info.Downloads.Available || len(info.Downloads.Files) != 7 || info.HOPSVersion == "" {
		t.Errorf("install-info %+v", info)
	}

	sh := g.anon("GET", "/api/helpers/install.sh?update="+info.UpdateKey, "")
	if sh.Code != http.StatusOK {
		t.Fatalf("update install.sh: %d %s", sh.Code, sh.Body)
	}
	shParses(t, sh.Body.String())
	if strings.Contains(sh.Body.String(), "--code") || !strings.Contains(sh.Body.String(), `$sudo /bin/sh -c "$root_stage" hops-stage "$sum" "$bin" install --hops "$hops" "$@"`) ||
		!strings.Contains(sh.Body.String(), "?key="+info.UpdateKey) {
		t.Errorf("update install.sh:\n%s", sh.Body)
	}
	ps := g.anon("GET", "/api/helpers/install.ps1?update="+info.UpdateKey, "")
	if ps.Code != http.StatusOK || strings.Contains(ps.Body.String(), "--code") || strings.Contains(ps.Body.String(), "MyDocuments") ||
		strings.Contains(ps.Body.String(), "--default-folder") ||
		!strings.Contains(ps.Body.String(), "'--account', $who") {
		t.Errorf("update install.ps1: %d\n%s", ps.Code, ps.Body)
	}

	// The key never pairs.
	if w := g.pair(info.UpdateKey, nil); w.Code != http.StatusUnauthorized {
		t.Errorf("pairing with an update key: %d", w.Code)
	}
	// An old key, or one HOPS didn't sign, is refused.
	secret, _ := g.rt.helperUpdateSecret()
	old := updateKeyFor(secret, time.Now().Add(-time.Second))
	far := updateKeyFor(secret, time.Now().Add(3*time.Hour))
	forged := updateKeyFor([]byte("not this HOPS's secret, 32 bytes"), time.Now().Add(time.Hour))
	for name, k := range map[string]string{"old": old, "far": far, "forged": forged, "junk": "x.y"} {
		if w := g.anon("GET", "/api/helpers/install.sh?update="+k, ""); w.Code != http.StatusForbidden || !says(w.Body.String(), helperUpdateOldText) {
			t.Errorf("%s key: %d %q", name, w.Code, w.Body)
		}
	}
}

func TestHelperAddressSetting(t *testing.T) {
	g := newHelperRig(t)
	withBundle(g, "")
	code := g.mintCode()
	if w := g.anon("GET", "/api/helpers/install.sh?code="+code, ""); w.Code != http.StatusConflict || !says(w.Body.String(), helperNoAddressText) {
		t.Errorf("no address: %d %q", w.Code, w.Body)
	}
	for _, bad := range []string{"hops.example.lan", "ftp://hops.example.lan", "http://", "http://:8080", "http://jo:pw@hops.example.lan",
		"http://hops.example.lan/?a=1", "http://hops.example.lan/#x", "http://hops.example.lan/a b", "javascript:alert(1)",
		"http://hops.example.lan/" + strings.Repeat("a", 600)} {
		w := setAddress(g, bad, http.StatusBadRequest)
		var said struct{ Error, Message string }
		if err := json.Unmarshal(w.Body.Bytes(), &said); err != nil || said.Error != "bad-address" || said.Message != store.HelpersAddressBadWords {
			t.Errorf("%q: %s", bad, w.Body)
		}
	}
	w := setAddress(g, "  https://hops.example.lan/hops/  ", http.StatusOK)
	if !strings.Contains(w.Body.String(), `"helperAddress":"https://hops.example.lan/hops"`) {
		t.Errorf("saved %s", w.Body)
	}
	var info helperInstallInfo
	json.Unmarshal(g.admin("GET", "/api/helpers/install-info", "").Body.Bytes(), &info)
	if info.HelperAddress != "https://hops.example.lan/hops" {
		t.Errorf("read back %q", info.HelperAddress)
	}
	// Not a global setting: the Global settings list doesn't show it.
	if body := g.admin("GET", "/api/settings", "").Body.String(); strings.Contains(body, "hops.example.lan/hops") {
		t.Errorf("/api/settings lists the HOPS address for helpers: %s", body)
	}
	// Empty clears it.
	setAddress(g, "", http.StatusOK)
	json.Unmarshal(g.admin("GET", "/api/helpers/install-info", "").Body.Bytes(), &info)
	if info.HelperAddress != "" {
		t.Errorf("cleared to %q", info.HelperAddress)
	}
	// Admin only, CSRF on the write.
	if w := g.anon("GET", "/api/helpers/install-info", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("anonymous install-info: %d", w.Code)
	}
	req := httptest.NewRequest("PUT", "/api/helpers/address", strings.NewReader(`{"helperAddress":"http://x.example.lan"}`))
	req.Header.Set("Cookie", "hops_session="+g.session+"; hops_csrf="+g.csrf)
	if w := g.do(req); w.Code != http.StatusForbidden {
		t.Errorf("PUT without the CSRF token: %d", w.Code)
	}
}

// The HOPS address for helpers is the settings row's (phase 3.8 a1): PUT /api/helpers/address writes it there and
// nowhere else, install-info and the install scripts read it from there, and a row that can't be read is said,
// never taken as "no address".
func TestHelperAddressIsTheSettingsRows(t *testing.T) {
	g := newHelperRig(t)
	withBundle(g, "")
	tables := settingsDBOf(t, g.rt)
	setAddress(g, "http://hops.example.lan:8080/", http.StatusOK)
	if a, err := store.HelpersAddress(t.Context(), tables); err != nil || a != "http://hops.example.lan:8080" {
		t.Fatalf("the settings row holds %q %v", a, err)
	}
	// What the row holds is what the scripts carry.
	if _, err := store.SetHelpersAddress(t.Context(), tables, "https://hops.example.lan/hops"); err != nil {
		t.Fatal(err)
	}
	sh := g.anon("GET", "/api/helpers/install.sh?code="+g.mintCode(), "")
	if sh.Code != http.StatusOK || shValue(t, sh.Body.String(), "hops") != "https://hops.example.lan/hops" {
		t.Fatalf("install.sh: %d\n%s", sh.Code, sh.Body)
	}
	ps := g.anon("GET", "/api/helpers/install.ps1?code="+g.mintCode(), "")
	if ps.Code != http.StatusOK || psValue(t, ps.Body.String(), "$hops = ") != "https://hops.example.lan/hops" {
		t.Fatalf("install.ps1: %d\n%s", ps.Code, ps.Body)
	}
	var info helperInstallInfo
	if w := g.admin("GET", "/api/helpers/install-info", ""); w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &info) != nil ||
		info.HelperAddress != "https://hops.example.lan/hops" {
		t.Fatalf("install-info: %d %s", w.Code, w.Body)
	}
	// A row that can't be read: 500 with the words, never "no address yet".
	code := g.mintCode()
	if _, err := tables.Exec(`DELETE FROM settings WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	w := g.admin("GET", "/api/helpers/install-info", "")
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "HOPS couldn't read the HOPS address for helpers.") ||
		strings.Contains(w.Body.String(), "helperAddress") {
		t.Errorf("install-info, unreadable: %d %s", w.Code, w.Body)
	}
	for _, p := range []string{"/api/helpers/install.sh?code=", "/api/helpers/install.ps1?code="} {
		w := g.anon("GET", p+code, "")
		if w.Code != http.StatusInternalServerError || !says(w.Body.String(), helperCheckFailText) || says(w.Body.String(), helperNoAddressText) {
			t.Errorf("%s, unreadable: %d %s", p, w.Code, w.Body)
		}
	}
	if w := setAddress(g, "http://hops.example.lan", http.StatusInternalServerError); !strings.Contains(w.Body.String(), "HOPS couldn't save the address.") {
		t.Errorf("PUT, no row: %s", w.Body)
	}
}

// Downloads are limited per client (each is real work on a Pi Zero).
func TestDownloadsLimitedPerClient(t *testing.T) {
	g := newHelperRig(t)
	withBundle(g, "http://hops.example.lan:8080")
	code := g.mintCode()
	f := g.rt.helperBundle.Files[2]
	for i := 0; i < helperDownloadsPerMinute; i++ {
		if w := g.anon("HEAD", helperDownloadPrefix+f.Name+"?code="+code, ""); w.Code != http.StatusOK {
			t.Fatalf("download %d: %d", i+1, w.Code)
		}
	}
	w := g.anon("GET", helperDownloadPrefix+f.Name+"?code="+code, "")
	if w.Code != http.StatusTooManyRequests || !strings.Contains(w.Body.String(), "Too many HOPS helper downloads") {
		t.Errorf("over the limit: %d %q", w.Code, w.Body)
	}
}

func TestInstallScriptsLimitedPerClient(t *testing.T) {
	g := newHelperRig(t)
	withBundle(g, "http://hops.example.lan:8080")
	for i := 0; i < installScriptsPerMinute; i++ {
		w := g.anon("GET", fmt.Sprintf("/api/helpers/install.sh?code=AAAA-BBBB-CCCC-%04d", i), "")
		if w.Code != http.StatusForbidden {
			t.Fatalf("fetch %d: %d, want 403", i+1, w.Code)
		}
	}
	w := g.anon("GET", "/api/helpers/install.sh?code=AAAA-BBBB-CCCC-9999", "")
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("31st fetch: %d, want 429", w.Code)
	}
	if !says(w.Body.String(), "Too many install commands from here in the last minute. Wait a minute, then run the command again.") {
		t.Errorf("429 body: %q", w.Body)
	}
	shParses(t, w.Body.String())
	if !strings.HasSuffix(w.Body.String(), "exit 1\n") {
		t.Errorf("429 script doesn't fail: %q", w.Body)
	}
}

// installShPieces renders install.sh and cuts out its two fixed pieces:
// hashText (the text that defines sha256_of) and stage (root_stage's value,
// as sh reads it).
func installShPieces(t *testing.T) (hashText, stage string) {
	t.Helper()
	g := newHelperRig(t)
	withBundle(g, "http://hops.example.lan:8080")
	script := g.anon("GET", "/api/helpers/install.sh?code="+g.mintCode(), "").Body.String()
	shParses(t, script)
	hashText = regexp.MustCompile(`(?s)\nhash_fn='sha256_of\(\) \{.*?\n\}'\neval "\$hash_fn"\n`).FindString(script)
	stageText := regexp.MustCompile(`(?s)\nroot_stage='.*?\nexit "\$st"'\n`).FindString(script)
	if hashText == "" || stageText == "" {
		t.Fatalf("no hash_fn or root_stage in\n%s", script)
	}
	out, err := exec.Command("sh", "-c", hashText+stageText+`printf '%s' "$root_stage"`).Output()
	if err != nil {
		t.Fatalf("reading root_stage: %v", err)
	}
	return hashText, string(out)
}

// stageDir is a fresh folder for one stage test, and base: the stage's own
// folder in it (not made yet), in a parent only this account may change
// (the test's stand-in for root's /var/lib).
func stageDir(t *testing.T) (dir, base string) {
	dir = t.TempDir()
	parent := filepath.Join(dir, "varlib")
	if err := os.Mkdir(parent, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir, filepath.Join(parent, "hops-helper-stage")
}

// writeExe writes an executable file.
func writeExe(t *testing.T, p, text string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
}

// fakeProgram is a FAKE hops-helper: it records $0, its folder's mode and
// its arguments, one per line, in record, and exits with status.
func fakeProgram(t *testing.T, dir, record string, status int) string {
	p := filepath.Join(dir, "download", "hops-helper")
	os.MkdirAll(filepath.Dir(p), 0o755)
	writeExe(t, p, fmt.Sprintf("#!/bin/sh\n{ printf '%%s\\n' \"$0\"; ls -ld \"${0%%/*}\" | cut -c1-10; printf '%%s\\n' \"$@\"; } > %s\nexit %d\n",
		shellQuote(record), status))
	return p
}

func sha256File(t *testing.T, p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// installShRoom is a closed room for the whole install.sh: a PATH of only the
// tools it needs, with a fake curl (it hands over fake, a FAKE hops-helper),
// a fake id that says uid, and no sudo; root's stage works in a folder of the
// test's. Nothing outside the test's folders is touched, and the real helper
// is never run. run gives the script to tail, the end of the line HOPS gives
// (what comes after "| "), and answers what it said and its status.
func installShRoom(t *testing.T, script, fake string) (run func(uid, tail string) (string, int)) {
	t.Helper()
	dir, base := stageDir(t)
	if strings.Count(script, "base=/var/lib/hops-helper-stage") != 1 || strings.Count(script, "case $(uname -s) in") != 1 {
		t.Fatalf("no Linux stage folder in\n%s", script)
	}
	script = strings.Replace(script, "base=/var/lib/hops-helper-stage", "base="+base, 1)
	script = strings.Replace(script, "case $(uname -s) in", "case Linux in", 1)
	file := filepath.Join(dir, "install.sh")
	if err := os.WriteFile(file, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"sh", "cat", "cp", "chmod", "head", "mktemp", "rm", "sha256sum"} {
		p, err := exec.LookPath(tool)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(p, filepath.Join(bin, tool)); err != nil {
			t.Fatal(err)
		}
	}
	writeExe(t, filepath.Join(bin, "uname"), "#!/bin/sh\n[ \"$1\" = -m ] && echo x86_64 || echo Linux\n")
	writeExe(t, filepath.Join(bin, "id"), "#!/bin/sh\necho \"$FAKE_UID\"\n")
	writeExe(t, filepath.Join(bin, "curl"), "#!/bin/sh\nwhile [ $# -gt 0 ]; do [ \"$1\" = -o ] && cp "+shellQuote(fake)+" \"$2\"; shift; done\nprintf 200\n")
	return func(uid, tail string) (string, int) {
		cmd := exec.Command(filepath.Join(bin, "sh"), "-c", "cat "+shellQuote(file)+" | "+tail)
		cmd.Env = []string{"PATH=" + bin, "TMPDIR=" + dir, "FAKE_UID=" + uid}
		var stderr strings.Builder
		cmd.Stderr = &stderr
		err := cmd.Run()
		return stderr.String(), exitCode(err)
	}
}

// Task 7.25: on a computer without sudo, what the script says to type at the
// end of the line works on the line HOPS gave ("… | sh", and "… | sh -s --
// --folder '…'" with a folder chosen; installLine in the browser's
// computers.ts): --as-root reaches the helper's install.
func TestInstallShAsRootAdviceWorksOnTheLine(t *testing.T) {
	record := filepath.Join(t.TempDir(), "ran")
	fake := fakeProgram(t, t.TempDir(), record, 0)
	program, err := os.ReadFile(fake)
	if err != nil {
		t.Fatal(err)
	}
	g := newHelperRig(t)
	withBundle(g, "http://hops.example.lan:8080")
	g.rt.helperBundle = helperbundle.Load(bundletest.MapFS(testBundleVersion, map[helperbundle.Target][]byte{{OS: "linux", Arch: "amd64"}: program}), testBundleVersion)
	code := g.mintCode()
	run := installShRoom(t, g.anon("GET", "/api/helpers/install.sh?code="+code, "").Body.String(), fake)

	for _, c := range []struct{ tail, folder string }{
		{"sh", ""},
		{"sh -s -- --folder '/srv/my scripts'", "--folder|/srv/my scripts|"},
	} {
		said, status := run("1000", c.tail)
		add := regexp.MustCompile(`(-s -- )?--as-root`).FindString(said)
		if status != 1 || add == "" {
			t.Fatalf("| %s, no sudo: status %d, said %q", c.tail, status, said)
		}
		if _, err := os.Stat(record); err == nil {
			t.Fatalf("| %s: the fake ran without sudo", c.tail)
		}
		line := c.tail + " " + add
		out, status := run("0", line)
		b, err := os.ReadFile(record)
		if err != nil {
			t.Errorf("| %s: the install never ran: status %d, %q", line, status, out)
			continue
		}
		args := strings.Split(strings.TrimSpace(string(b)), "\n")[2:]
		want := "install|--hops|http://hops.example.lan:8080|--code|" + code + "|" + c.folder + "--as-root"
		if got := strings.Join(args, "|"); status != 0 || got != want {
			t.Errorf("| %s: status %d, the install got %q, want %q (%q)", line, status, got, want, out)
		}
		if !strings.Contains(said, "with a space and "+add+" at its end") {
			t.Errorf("| %s: it doesn't say where to type it: %q", c.tail, said)
		}
		os.Remove(record)
	}
}

// L11: no hasher, a hasher that fails or one whose answer isn't a SHA-256
// stops the line: never "not checked".
func TestInstallShHashFailsClosed(t *testing.T) {
	hashText, _ := installShPieces(t)
	dir, _ := stageDir(t)
	file := filepath.Join(dir, "file")
	os.WriteFile(file, []byte("synthetic download"), 0o644)
	run := func(path string) (string, string, error) {
		cmd := exec.Command("/bin/sh", "-c", hashText+`sha256_of "$1"`, "sh", file)
		cmd.Env = []string{"PATH=" + path}
		var stdout, stderr strings.Builder
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		return stdout.String(), stderr.String(), err
	}
	// With the system's own hasher it prints the hash.
	if out, errOut, err := run(os.Getenv("PATH")); err != nil || strings.TrimSpace(out) != sha256File(t, file) {
		t.Errorf("real hasher: %q %q %v", out, errOut, err)
	}
	none := filepath.Join(dir, "none")
	os.Mkdir(none, 0o755)
	const noHasher = "This computer has no sha256sum or shasum, so the download couldn't be checked. Nothing was installed. Install coreutils (or shasum) and run the command again."
	if out, errOut, err := run(none); exitCode(err) != 1 || out != "" || strings.TrimSpace(errOut) != noHasher {
		t.Errorf("no hasher: %q %q %v", out, errOut, err)
	}
	const cantCheck = "Couldn't check the download's checksum. Nothing was installed. Run the command again."
	for name, stub := range map[string]string{
		"fails":   "#!/bin/sh\nexit 1\n",
		"empty":   "#!/bin/sh\nexit 0\n",
		"blank":   "#!/bin/sh\necho\n",
		"short":   "#!/bin/sh\necho 'abc123  x'\n",
		"not hex": "#!/bin/sh\necho 'zz" + strings.Repeat("0", 62) + "  x'\n",
	} {
		bin := filepath.Join(dir, strings.ReplaceAll(name, " ", "-"))
		os.Mkdir(bin, 0o755)
		writeExe(t, filepath.Join(bin, "sha256sum"), stub)
		if out, errOut, err := run(bin); exitCode(err) != 1 || out != "" || !strings.HasSuffix(strings.TrimSpace(errOut), cantCheck) {
			t.Errorf("%s: %q %q %v", name, out, errOut, err)
		}
	}
	// shasum (macOS) is used when there is no sha256sum.
	mac := filepath.Join(dir, "mac")
	os.Mkdir(mac, 0o755)
	writeExe(t, filepath.Join(mac, "shasum"), "#!/bin/sh\n[ \"$1 $2\" = '-a 256' ] || exit 9\necho '"+strings.Repeat("ab", 32)+"  '\"$3\"\n")
	if out, errOut, err := run(mac); err != nil || strings.TrimSpace(out) != strings.Repeat("ab", 32) {
		t.Errorf("shasum: %q %q %v", out, errOut, err)
	}
}

func exitCode(err error) int {
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode()
	}
	if err != nil {
		return -1
	}
	return 0
}

// runStage runs the root stage as the line does, but not as root: as this
// account (its "only root" checks then mean only this account), on the
// Linux branch, with base in place of /var/lib/hops-helper-stage. TMPDIR
// names a folder that isn't there: the stage must never use it.
func runStage(t *testing.T, stage, base string, args ...string) (string, int) {
	t.Helper()
	if !strings.Contains(stage, "base=/var/lib/hops-helper-stage") || !strings.Contains(stage, "case $(uname -s) in") {
		t.Fatalf("no Linux stage folder in\n%s", stage)
	}
	stage = strings.ReplaceAll(stage, "base=/var/lib/hops-helper-stage", "base="+shellQuote(base))
	stage = strings.ReplaceAll(stage, "case $(uname -s) in", "case Linux in")
	cmd := exec.Command("sh", append([]string{"-c", stage, "hops-stage"}, args...)...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "TMPDIR=" + filepath.Join(filepath.Dir(base), "no-such-tmp")}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stderr.String(), exitCode(err)
}

// L12: root runs a copy it made in a new private folder and checked there,
// never the download itself; the copy and its folder go after, and the
// line ends with the program's own status.
func TestInstallShRootStageRunsACheckedCopy(t *testing.T) {
	_, stage := installShPieces(t)
	dir, base := stageDir(t)
	record := filepath.Join(dir, "ran")
	fake := fakeProgram(t, dir, record, 3)
	errOut, code := runStage(t, stage, base, sha256File(t, fake), fake, "install", "--hops", "x")
	if code != 3 {
		t.Errorf("status %d, want the fake's 3 (%q)", code, errOut)
	}
	b, err := os.ReadFile(record)
	if err != nil {
		t.Fatalf("the fake never ran: %v (%q)", err, errOut)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 5 || lines[0] == fake || filepath.Dir(filepath.Dir(lines[0])) != base || filepath.Base(lines[0]) != "hops-helper" ||
		!strings.HasPrefix(filepath.Base(filepath.Dir(lines[0])), "run.") {
		t.Fatalf("ran as %q, want a copy in a new folder in %s", lines, base)
	}
	if st, err := os.Lstat(base); err != nil || !st.IsDir() || st.Mode().Perm() != 0o700 {
		t.Errorf("stage folder %v %v, want a 0700 folder", st, err)
	}
	if lines[1] != "drwx------" {
		t.Errorf("the copy's folder was %s, want only its owner's", lines[1])
	}
	if got := strings.Join(lines[2:], " "); got != "install --hops x" {
		t.Errorf("args %q", got)
	}
	if left, _ := os.ReadDir(base); len(left) != 0 {
		t.Errorf("the copy's folder was left: %v", left)
	}
	// The program's status 126 (it couldn't be run) is worded.
	writeExe(t, fake, "#!/bin/sh\nexit 126\n")
	if errOut, code := runStage(t, stage, base, sha256File(t, fake), fake, "install"); code != 126 ||
		strings.TrimSpace(errOut) != "Couldn't run the checked copy in "+base+": programs can't be run from that folder's disk (is it mounted noexec?). Nothing was installed." {
		t.Errorf("126: %d %q", code, errOut)
	}
}

// L12: a download changed after the line's own check (another sum) is
// refused as root, and the program never runs.
func TestInstallShRootStageRefusesASwap(t *testing.T) {
	_, stage := installShPieces(t)
	dir, base := stageDir(t)
	record := filepath.Join(dir, "ran")
	fake := fakeProgram(t, dir, record, 0)
	other := filepath.Join(dir, "other")
	os.WriteFile(other, []byte("the program that was checked"), 0o644)
	errOut, code := runStage(t, stage, base, sha256File(t, other), fake, "install", "--hops", "x")
	if code != 1 || strings.TrimSpace(errOut) != "The downloaded program changed after it was checked. Nothing was installed. Run the command again." {
		t.Errorf("status %d, stderr %q", code, errOut)
	}
	if _, err := os.Stat(record); !os.IsNotExist(err) {
		t.Error("the fake ran")
	}
	if left, _ := os.ReadDir(base); len(left) != 0 {
		t.Errorf("the copy's folder was left: %v", left)
	}
}

// L12: root's stage finds its tools only in the system's folders, and is
// fixed text (nothing from HOPS in it); the line runs it with sudo.
func TestInstallShRootStageSetsSafePATH(t *testing.T) {
	_, stage := installShPieces(t)
	if !strings.HasPrefix(stage, "PATH=/usr/sbin:/usr/bin:/sbin:/bin; export PATH\n") {
		t.Errorf("stage starts %q", stage[:min(len(stage), 80)])
	}
	if strings.Contains(stage, "hops.example.lan") || strings.Contains(stage, "{{") || strings.Contains(stage, "exec ") {
		t.Errorf("stage isn't fixed text, or execs (no cleanup):\n%s", stage)
	}
	// I1: never $TMPDIR or /tmp; root's own folders, per system; HUP
	// cleans up too (M8).
	for _, want := range []string{
		`d=$(mktemp -d "$base/run.XXXXXX")`,
		"\tbase=\"/Library/Application Support/HOPS helper/stage\"\n",
		`root_dir "/Library/Application Support/HOPS helper" 755`,
		"*) base=/var/lib/hops-helper-stage ;;",
		`root_dir "$base" 700`,
		`exit 129'\'' HUP`,
	} {
		if !strings.Contains(stage, strings.ReplaceAll(want, `'\''`, "'")) {
			t.Errorf("stage lacks %q", want)
		}
	}
	if strings.Contains(stage, "TMPDIR") || strings.Contains(stage, "/tmp") {
		t.Errorf("stage uses TMPDIR or /tmp:\n%s", stage)
	}
}

// I1: the stage folder's parent must be one only root may change, and the
// stage folder a real folder of root's; otherwise nothing runs.
func TestInstallShRootStageRefusesLooseFolders(t *testing.T) {
	_, stage := installShPieces(t)
	for name, setup := range map[string]func(base string){
		"parent others may change": func(base string) { os.Chmod(filepath.Dir(base), 0o777) },
		"parent group may change":  func(base string) { os.Chmod(filepath.Dir(base), 0o775) },
		"stage is a link": func(base string) {
			os.Mkdir(base+"-elsewhere", 0o700)
			os.Symlink(base+"-elsewhere", base)
		},
		"stage others may change": func(base string) { os.Mkdir(base, 0o700); os.Chmod(base, 0o757) },
	} {
		dir, base := stageDir(t)
		record := filepath.Join(dir, "ran")
		fake := fakeProgram(t, dir, record, 0)
		setup(base)
		errOut, code := runStage(t, stage, base, sha256File(t, fake), fake, "install")
		if code != 1 || !strings.Contains(errOut, "isn't a folder only root can change") || !strings.HasSuffix(strings.TrimSpace(errOut), "Nothing was installed.") {
			t.Errorf("%s: status %d, stderr %q", name, code, errOut)
		}
		if _, err := os.Stat(record); !os.IsNotExist(err) {
			t.Errorf("%s: the fake ran", name)
		}
	}
}

// Task 19: the Windows uninstall script is fixed text, served without a code.
func TestUninstallPs1IsFixedAndPublic(t *testing.T) {
	g := newHelperRig(t)
	withBundle(g, "https://hops.example.lan")
	w := g.anon("GET", "/api/helpers/uninstall.ps1", "")
	if w.Code != http.StatusOK {
		t.Fatalf("uninstall.ps1: %d %s", w.Code, w.Body)
	}
	if ct := w.Header().Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Errorf("Content-Type %q", ct)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control %q", cc)
	}
	if w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("no nosniff header")
	}
	s := w.Body.String()
	noSecondPowerShell(t, "uninstall.ps1", s)
	checksForAdmin(t, "uninstall.ps1", s, "Nothing was changed.", "Copy-Item")
	hasPrivateFolder(t, "uninstall.ps1", s)
	// It runs from a copy, so the installed program can be deleted straight
	// away (a running one can't delete itself, and would leave that to a
	// hidden PowerShell).
	inOrder(t, "uninstall.ps1", s,
		"$env:ProgramW6432",
		"HOPS helper\\hops-helper.exe",
		"$stage = New-HopsHelperFolder",
		"Copy-Item -LiteralPath $exe -Destination $copy",
		"& $copy uninstall 2>&1",
		"$code = $LASTEXITCODE",
		"} finally {",
		"Remove-HopsHelperFolder $stage",
	)
	for _, want := range []string{
		"The HOPS helper isn't installed here (there is no program at $exe), so nothing was changed.",
		// Its program taken away (by security software, say) but not the rest.
		"The HOPS helper's program is gone from $exe, but its settings are still in $left.",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("uninstall.ps1 lacks %q", want)
		}
	}
	// No raw exit code: it gives the reader nothing to act on (Task 6.1, R5-16).
	if !strings.Contains(s, "\"The uninstall didn't finish. If nothing above says why, something else") || strings.Contains(s, "(exit code") {
		t.Error("uninstall.ps1 shows the uninstall's raw code")
	}
	// Nothing from the request or from HOPS's settings goes into it: the same
	// bytes whatever is asked, and no address or code in it.
	w2 := g.anon("GET", "/api/helpers/uninstall.ps1?code=ZZ-secret&update=KEY123&path=C:%5Cevil", "")
	if w2.Code != http.StatusOK || w2.Body.String() != s {
		t.Errorf("a query changed the script: %d", w2.Code)
	}
	for _, bad := range []string{"hops.example.lan", "ZZ-secret", "KEY123", "evil"} {
		if strings.Contains(s, bad) {
			t.Errorf("uninstall.ps1 holds %q", bad)
		}
	}
	if w := g.anon("POST", "/api/helpers/uninstall.ps1", ""); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: %d", w.Code)
	}
}

// The helper-update key is the store's (hops.db's server_secrets), made once and kept: a new HOPS
// on the same data (a restart) signs with the same key, so an update line copied before a restart still works.
func TestHelperUpdateKeyIsTheStoresAndSurvivesARestart(t *testing.T) {
	g := newHelperRig(t)
	secret, err := g.rt.helperUpdateSecret()
	if err != nil || len(secret) != 32 {
		t.Fatalf("the key: %d bytes, %v", len(secret), err)
	}
	var stored []byte
	if err := signInDB(t).QueryRow("SELECT value FROM server_secrets WHERE name = ?", helperKeySecret).Scan(&stored); err != nil ||
		string(stored) != string(secret) {
		t.Fatalf("the store holds %x (%v), want the key in use", stored, err)
	}
	g.rt.helperKeyMu.Lock()
	g.rt.helperKey = nil // as a restart starts with none loaded
	g.rt.helperKeyMu.Unlock()
	again, err := g.rt.helperUpdateSecret()
	if err != nil || string(again) != string(secret) {
		t.Fatalf("after a restart the key changed (%v)", err)
	}
}
