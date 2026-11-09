//go:build dev

package main

import (
	"errors"
	"flag"
	"log"
	"os"
	"path/filepath"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/prompt"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/settings"
)

// devOptions are the test-only flags, built only with -tags dev:
//
//	--test-auto-allow   allow every HOPS address without asking, and keep
//	                    settings in a temporary folder removed at exit
//	--folder <dir>      the HOPS actions folder for that test session
//	--test-time-scale N divide stopAfter by N (60: a minute is a second)
type devOptions struct {
	autoAllow bool
	folder    string
	scale     float64
}

func devFlags(fs *flag.FlagSet) *devOptions {
	d := &devOptions{}
	fs.BoolVar(&d.autoAllow, "test-auto-allow", false, "dev only: allow every HOPS address without asking; settings are temporary")
	fs.StringVar(&d.folder, "folder", "", "dev only, with --test-auto-allow: the HOPS actions folder")
	fs.Float64Var(&d.scale, "test-time-scale", 1, "dev only: divide stopAfter durations by this")
	return d
}

func (d *devOptions) check() error {
	if d.folder != "" && !d.autoAllow {
		return errors.New("--folder is only for test sessions: use it with --test-auto-allow")
	}
	if d.scale <= 0 {
		return errors.New("--test-time-scale must be more than 0")
	}
	if d.folder != "" {
		abs, err := filepath.Abs(d.folder)
		if err != nil {
			return err
		}
		d.folder = abs
	}
	return nil
}

func (d *devOptions) settingsPath() (string, func(), error) {
	if !d.autoAllow {
		return "", func() {}, nil
	}
	dir, err := os.MkdirTemp("", "hops-helper-test-")
	if err != nil {
		return "", nil, err
	}
	return filepath.Join(dir, "settings.json"), func() { os.RemoveAll(dir) }, nil
}

func (d *devOptions) applyFolder(st *settings.Store) error {
	if d.folder == "" {
		return nil
	}
	return st.SetFolder(d.folder)
}

func (d *devOptions) asker(real prompt.Asker) prompt.Asker {
	if d.autoAllow {
		return prompt.AutoAllow{Folder: d.folder}
	}
	return real
}

func (d *devOptions) timeScale() float64 { return d.scale }

func (d *devOptions) announce() {
	if d.autoAllow {
		log.Print("TEST MODE (dev build): every HOPS address is allowed without asking; settings are temporary")
	}
	if d.scale != 1 {
		log.Printf("TEST MODE (dev build): stopAfter durations are divided by %g", d.scale)
	}
}

// devBuild: this build has the dev test code, so it never installs itself.
const devBuild = true
