package install

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// runCommand runs name with args and returns what it printed.
func runCommand(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

// programVersion is what binary --version prints.
func programVersion(binary string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, binary, "--version").Output()
	return strings.TrimSpace(string(out)), err
}
