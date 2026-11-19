package api

import (
	"go/build"
	"os"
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
// -tags dev (local dev servers) and -tags partycycle (hops-staging, deploy-local.sh) compile partycycle_on.go.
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

// Only scripts/deploy-local.sh (hops-staging) adds the partycycle tag, and never -tags dev (that would switch
// on the other test hooks on hops-staging). No release build script or workflow names it.
func TestOnlyDeployLocalAddsPartyCycle(t *testing.T) {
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
	builds := regexp.MustCompile(`(?m)^[^#\n]*go build[^\n]*$`).FindAllString(deploy, -1)
	if len(builds) == 0 {
		t.Fatal("scripts/deploy-local.sh has no go build line")
	}
	for _, l := range builds {
		if !strings.Contains(l, "-tags partycycle") {
			t.Errorf("deploy-local.sh builds without -tags partycycle: %s", strings.TrimSpace(l))
		}
		if regexp.MustCompile(`-tags[ =]"?[^ ]*\bdev\b`).MatchString(l) {
			t.Errorf("deploy-local.sh must never build with -tags dev: %s", strings.TrimSpace(l))
		}
	}
	for _, rel := range []string{"scripts/build.sh", "scripts/build-rc.sh", ".github/workflows/release.yml", ".github/workflows/ci.yml"} {
		if strings.Contains(read(rel), "partycycle") {
			t.Errorf("%s names the partycycle tag; only deploy-local.sh may", rel)
		}
	}
}
