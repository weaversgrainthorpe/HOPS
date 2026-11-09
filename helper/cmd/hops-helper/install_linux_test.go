//go:build linux

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/install"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/instance"
)

// buildHelper builds this command as a release binary stamped version.
func buildHelper(t *testing.T, version string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "hops-helper")
	cmd := exec.Command(filepath.Join(runtime.GOROOT(), "bin", "go"), "build", "-trimpath",
		"-ldflags", "-X main.version="+version, "-o", out, ".")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, b)
	}
	return out
}

// gone reports whether process pid has ended (or is only a zombie).
func gone(pid int) bool {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return true
	}
	f := strings.Fields(string(b)[strings.LastIndexByte(string(b), ')')+1:])
	return len(f) > 0 && f[0] == "Z"
}

func waitGone(pid int) bool {
	deadline := time.Now().Add(5 * time.Second)
	for !gone(pid) {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
	return true
}

// TestInstallIdempotent runs the real binary as a download, twice, in a
// temporary HOME with a fake systemctl first on PATH, then uninstalls it.
// It never touches the real account's config, autostart or user manager.
func TestInstallIdempotent(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the helper")
	}
	bin := buildHelper(t, "9.9.9-itest")
	for _, mode := range []string{"xdg", "systemd"} {
		t.Run(mode, func(t *testing.T) {
			home := t.TempDir()
			fake := t.TempDir()
			calls := filepath.Join(fake, "calls.log")
			script := "#!/bin/sh\necho \"$*\" >> \"" + calls + "\"\ncase \"$*\" in\n"
			if mode == "systemd" {
				script += "  *is-active*) echo active ;;\n" +
					"  *restart*) setsid \"$HOME/.local/bin/hops-helper\" >/dev/null 2>&1 </dev/null & ;;\n"
			} else {
				script += "  *is-active*) echo inactive; exit 3 ;;\n"
			}
			script += "esac\nexit 0\n"
			os.WriteFile(filepath.Join(fake, "systemctl"), []byte(script), 0o755)
			env := []string{"HOME=" + home, "PATH=" + fake + ":/usr/bin:/bin", "LANG=C.UTF-8"}

			dl := filepath.Join(home, "Downloads", "hops-helper-9.9.9-itest-linux-amd64")
			os.MkdirAll(filepath.Dir(dl), 0o755)
			b, _ := os.ReadFile(bin)
			os.WriteFile(dl, b, 0o755)

			cfg := filepath.Join(home, ".config", "hops-helper")
			target := filepath.Join(home, ".local", "bin", "hops-helper")
			folder := filepath.Join(home, "HOPS actions")
			entry := filepath.Join(home, ".config", "autostart", "hops-helper.desktop")
			if mode == "systemd" {
				entry = filepath.Join(home, ".config", "systemd", "user", "hops-helper.service")
			}
			example := filepath.Join(folder, "example-say-hello.sh")
			mine := "#!/bin/sh\necho mine\n"
			var pids []int
			t.Cleanup(func() {
				for _, p := range pids {
					syscall.Kill(p, syscall.SIGKILL)
				}
			})

			for i := 0; i < 2; i++ {
				ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				defer cancel()
				cmd := exec.CommandContext(ctx, dl)
				cmd.Env = env
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("run %d: %v\n%s", i+1, err, out)
				}
				if !strings.Contains(string(out), install.InstalledText) {
					t.Errorf("run %d said %q", i+1, out)
				}
				if st, err := os.Stat(target); err != nil || st.Mode().Perm()&0o100 == 0 {
					t.Fatalf("run %d: installed copy %v %v", i+1, st, err)
				}
				if _, err := os.Stat(folder); err != nil {
					t.Errorf("run %d: no HOPS actions folder: %v", i+1, err)
				}
				if _, err := os.Stat(entry); err != nil {
					t.Errorf("run %d: no start-at-login entry: %v", i+1, err)
				}
				info, err := instance.ReadInfo(filepath.Join(cfg, "helper.run"))
				if err != nil {
					t.Fatalf("run %d: %v", i+1, err)
				}
				pids = append(pids, info.PID)
				if i == 0 {
					// The first install puts the example in the new folder,
					// ready to run.
					st, err := os.Stat(example)
					if err != nil || st.Mode().Perm() != 0o755 {
						t.Fatalf("first install: example %v %v", st, err)
					}
					if out, err := exec.Command(example).Output(); err != nil || !strings.Contains(string(out), "Hello from the HOPS helper on ") {
						t.Errorf("the example printed %q, %v", out, err)
					}
					// The person edits it; the upgrade below must keep their copy.
					if err := os.WriteFile(example, []byte(mine), 0o755); err != nil {
						t.Fatal(err)
					}
				} else if b, _ := os.ReadFile(example); string(b) != mine {
					t.Errorf("the upgrade replaced the person's example: %q", b)
				}
				if lb, _ := os.ReadFile(filepath.Join(cfg, "helper.log")); !strings.Contains(string(lb), fmt.Sprintf("HOPS helper 9.9.9-itest on http://127.0.0.1:%d", info.Port)) {
					t.Errorf("run %d: helper.log lacks the start line: %q", i+1, lb)
				}
				if app, ver, err := install.Hello(info.Port); err != nil || app != "hops-helper" || ver != "9.9.9-itest" {
					t.Errorf("run %d: hello %q %q %v", i+1, app, ver, err)
				}
				if exe, _ := os.Readlink(fmt.Sprintf("/proc/%d/exe", info.PID)); exe != target {
					t.Errorf("run %d: the running helper is %s, not the installed copy", i+1, exe)
				}
				if i == 1 {
					if info.PID == pids[0] {
						t.Error("the second run didn't restart the helper")
					}
					if !waitGone(pids[0]) {
						t.Errorf("the old helper (%d) is still running", pids[0])
					}
				}
			}
			if mode == "systemd" {
				c, _ := os.ReadFile(calls)
				if !strings.Contains(string(c), "--user enable hops-helper.service") {
					t.Errorf("systemctl calls %q", c)
				}
			}

			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, target, "--uninstall")
			cmd.Env = env
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("uninstall: %v\n%s", err, out)
			}
			if !strings.Contains(string(out), install.UninstalledText+folder) {
				t.Errorf("uninstall said %q", out)
			}
			for _, p := range []string{target, entry, cfg} {
				if _, err := os.Stat(p); err == nil {
					t.Errorf("uninstall left %s", p)
				}
			}
			if _, err := os.Stat(folder); err != nil {
				t.Errorf("uninstall removed the HOPS actions folder: %v", err)
			}
			if !waitGone(pids[1]) {
				t.Errorf("the helper (%d) is still running after uninstall", pids[1])
			}

			// The person deletes the example, then installs again: the kept
			// folder is theirs, so the example doesn't come back.
			if err := os.Remove(example); err != nil {
				t.Fatal(err)
			}
			for _, args := range [][]string{{dl}, {target, "--uninstall"}} {
				ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				defer cancel()
				cmd := exec.CommandContext(ctx, args[0], args[1:]...)
				cmd.Env = env
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("%v: %v\n%s", args, err, out)
				}
				if info, err := instance.ReadInfo(filepath.Join(cfg, "helper.run")); err == nil {
					pids = append(pids, info.PID)
				}
				if _, err := os.Stat(example); err == nil {
					t.Fatalf("%v: the deleted example came back", args)
				}
			}
		})
	}
}
