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
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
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

// Only the dev box cycles: scripts/deploy-local.sh adds the partycycle tag on its --dev-only path alone
// (DEV_ONLY=1), never in its normal mode (a prod deploy), and never -tags dev (that would switch on the
// other test hooks on the dev box). No release build script or workflow names the tag.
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
	const guarded = `[[ "$DEV_ONLY" == 1 ]] && BUILD_TAGS=(-tags partycycle)`
	var tagLines []string
	for _, l := range code {
		if strings.Contains(l, "partycycle") {
			tagLines = append(tagLines, strings.TrimSpace(l))
		}
	}
	if len(tagLines) != 1 || tagLines[0] != guarded {
		t.Errorf("deploy-local.sh must name partycycle exactly once, as %q; found %q", guarded, tagLines)
	}
	builds := regexp.MustCompile(`(?m)^[^#\n]*go build[^\n]*$`).FindAllString(strings.Join(code, "\n"), -1)
	if len(builds) != 1 {
		t.Fatalf("deploy-local.sh: want exactly one go build line, found %d", len(builds))
	}
	// ${BUILD_TAGS[@]+"${BUILD_TAGS[@]}"}: an empty array is safe under set -u on bash before 4.4 too.
	if !strings.Contains(builds[0], `go build ${BUILD_TAGS[@]+"${BUILD_TAGS[@]}"} `) || strings.Contains(builds[0], "-tags") {
		t.Errorf("deploy-local.sh's go build must take its tags only from BUILD_TAGS: %s", strings.TrimSpace(builds[0]))
	}
	if regexp.MustCompile(`-tags[ =]"?[^ ]*\bdev\b`).MatchString(strings.Join(code, "\n")) {
		t.Error("deploy-local.sh must never build with -tags dev")
	}

	// What the script's own lines give, run by bash: the tag with --dev-only, nothing for a prod deploy.
	var setup []string
	for _, l := range code {
		if strings.Contains(l, "BUILD_TAGS=") {
			setup = append(setup, l)
		}
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not found: the static checks above still ran")
	}
	for devOnly, want := range map[string]string{"1": "-tags partycycle", "0": ""} {
		script := "set -euo pipefail\nDEV_ONLY=" + devOnly + "\n" + strings.Join(setup, "\n") + "\nprintf '%s ' ${BUILD_TAGS[@]+\"${BUILD_TAGS[@]}\"}\n"
		out, err := exec.Command("bash", "-c", script).CombinedOutput()
		if err != nil {
			t.Fatalf("DEV_ONLY=%s: %v: %s", devOnly, err, out)
		}
		if got := strings.TrimSpace(string(out)); got != want {
			t.Errorf("DEV_ONLY=%s: build tags %q, want %q", devOnly, got, want)
		}
	}

	for _, rel := range []string{"scripts/build.sh", "scripts/build-rc.sh", ".github/workflows/release.yml", ".github/workflows/ci.yml"} {
		if strings.Contains(read(rel), "partycycle") {
			t.Errorf("%s names the partycycle tag; only deploy-local.sh --dev-only may", rel)
		}
	}
}
