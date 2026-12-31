package api

import (
	"go/build"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The party themes (the edit-mode logo easter egg) come in order only in the owner's internal builds:
// GET /api/config says `partyCycle: true` there, and has no such key in a release build.
func TestPartyCycleFlagFollowsTheBuild(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	v := getView(t, c)
	got, has := v["partyCycle"]
	if has != partyCycle {
		t.Fatalf("partyCycle in GET /api/config: present=%v, but this build's partyCycle=%v", has, partyCycle)
	}
	if has && got != true {
		t.Fatalf("partyCycle = %v, want true", got)
	}
}

// A plain `go build` (every release binary) compiles partycycle_off.go only: no flag, no cycling.
// -tags dev (local dev servers) and -tags partycycle (the dev box, deploy-local.sh) compile partycycle_on.go.
func TestPlainBuildHasNoPartyCycle(t *testing.T) {
	cases := []struct {
		tags   []string
		on     bool
		reason string
	}{
		{nil, false, "a plain go build (release)"},
		{[]string{"dev"}, true, "-tags dev"},
		{[]string{"partycycle"}, true, "-tags partycycle"},
	}
	for _, tc := range cases {
		ctx := build.Default
		ctx.BuildTags = tc.tags
		on, err := ctx.MatchFile(".", "partycycle_on.go")
		if err != nil {
			t.Fatal(err)
		}
		off, err := ctx.MatchFile(".", "partycycle_off.go")
		if err != nil {
			t.Fatal(err)
		}
		if on != tc.on || off == tc.on {
			t.Errorf("%s: partycycle_on.go compiled=%v, partycycle_off.go compiled=%v; want on=%v", tc.reason, on, off, tc.on)
		}
	}
}

// Only the dev box cycles: scripts/deploy-local.sh, which updates the dev box and nothing else, builds with the
// partycycle tag, and never with -tags dev (that would switch on the other test hooks on the dev box). Run
// without --dev-only it builds nothing. No release build script or workflow names the tag.
func TestOnlyDevOnlyDeployAddsPartyCycle(t *testing.T) {
	repo := filepath.Join("..", "..", "..")
	read := func(rel string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(repo, rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	deploy := read("scripts/deploy-local.sh")
	var code []string // the script without its comment lines
	for _, l := range strings.Split(deploy, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), "#") {
			code = append(code, l)
		}
	}
	builds := regexp.MustCompile(`(?m)^[^#\n]*go build[^\n]*$`).FindAllString(strings.Join(code, "\n"), -1)
	if len(builds) != 1 {
		t.Fatalf("deploy-local.sh: want exactly one go build line, found %d", len(builds))
	}
	if !strings.Contains(builds[0], "go build -tags partycycle -ldflags=") {
		t.Errorf("deploy-local.sh's go build must have the partycycle tag: %s", strings.TrimSpace(builds[0]))
	}
	all := strings.Join(code, "\n")
	if n := len(regexp.MustCompile(`(^|[^-])-tags\b`).FindAllString(all, -1)); n != 1 { // (git's --tags is another thing)
		t.Errorf("deploy-local.sh must name one build tag, partycycle, in one place; found -tags %d times", n)
	}
	if n := strings.Count(all, "partycycle"); n != 1 {
		t.Errorf("deploy-local.sh must name partycycle exactly once; found it %d times", n)
	}
	if strings.Contains(all, "GOFLAGS") {
		t.Error("deploy-local.sh must not set GOFLAGS: a build tag could hide there")
	}

	// Without --dev-only it builds nothing. Run as a copy, with nothing on PATH but stand-ins, which leave a mark.
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not found: the static checks above still ran")
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	script, ran := filepath.Join(dir, "deploy-local.sh"), filepath.Join(dir, "ran")
	if err := os.WriteFile(script, []byte(deploy), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"git", "go", "npm", "node", "ssh", "scp", "dirname", "python3"} {
		body := "#!" + bash + "\necho " + name + " >> '" + ran + "'\n"
		if err := os.WriteFile(filepath.Join(dir, "bin", name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(bash, script)
	cmd.Dir, cmd.Env = dir, []string{"PATH=" + filepath.Join(dir, "bin")}
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Errorf("deploy-local.sh without --dev-only ended as if it had done something: %s", out)
	}
	if !strings.Contains(string(out), "Nothing was changed.") {
		t.Errorf("deploy-local.sh without --dev-only doesn't say that nothing was changed: %s", out)
	}
	if b, err := os.ReadFile(ran); !os.IsNotExist(err) {
		t.Errorf("deploy-local.sh without --dev-only started %q (%v)", strings.Fields(string(b)), err)
	}

	for _, rel := range []string{"scripts/build.sh", "scripts/build-rc.sh", ".github/workflows/release.yml", ".github/workflows/ci.yml"} {
		if strings.Contains(read(rel), "partycycle") {
			t.Errorf("%s names the partycycle tag; only deploy-local.sh --dev-only may", rel)
		}
	}
}
