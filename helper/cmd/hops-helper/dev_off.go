//go:build !dev

package main

import (
	"flag"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/prompt"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/settings"
)

// Release builds have no test flags: everything here is a no-op.
type devOptions struct{}

func devFlags(*flag.FlagSet) *devOptions                  { return &devOptions{} }
func (*devOptions) check() error                          { return nil }
func (*devOptions) settingsPath() (string, func(), error) { return "", func() {}, nil }
func (*devOptions) applyFolder(*settings.Store) error     { return nil }
func (*devOptions) asker(real prompt.Asker) prompt.Asker  { return real }
func (*devOptions) timeScale() float64                    { return 1 }
func (*devOptions) announce()                             {}

// devBuild: this build has the dev test code, so it never installs itself.
const devBuild = false
