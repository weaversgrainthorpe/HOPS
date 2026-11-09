package main

import (
	"os"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/install"
)

// TestMain makes run(nil) serve, as the installed copy does: the test
// binary is its own "install location", so it never installs itself.
func TestMain(m *testing.M) {
	newInstaller = func(v string) (*install.Installer, error) {
		self, err := os.Executable()
		return &install.Installer{Self: self, Target: self, Version: v}, err
	}
	os.Exit(m.Run())
}
