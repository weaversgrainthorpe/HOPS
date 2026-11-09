//go:build dev

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/link"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/settings"
)

// devOptions are the test-only flags of "hops-helper run", built only
// with -tags dev (the e2e tests use them):
//
//	--test-hops URL     pair with this HOPS at start and run in the
//	                    foreground; settings, lock and log live in a
//	                    temporary folder removed at exit (no service)
//	--test-code CODE    the pairing code for --test-hops
//	--test-folder DIR   the HOPS actions folder for that session
//	--test-time-scale N divide stopAfterSeconds by N (60: a minute is a second)
type devOptions struct {
	hops, code, folder string
	scale              float64
}

func devFlags(fs *flag.FlagSet) *devOptions {
	d := &devOptions{}
	fs.StringVar(&d.hops, "test-hops", "", "dev only: pair with this HOPS address and run in the foreground; settings are temporary")
	fs.StringVar(&d.code, "test-code", "", "dev only, with --test-hops: the pairing code")
	fs.StringVar(&d.folder, "test-folder", "", "dev only, with --test-hops: the HOPS actions folder")
	fs.Float64Var(&d.scale, "test-time-scale", 1, "dev only: divide stopAfterSeconds by this")
	return d
}

func (d *devOptions) check() error {
	if d.hops == "" && (d.code != "" || d.folder != "") {
		return errors.New("--test-code and --test-folder are only for test sessions: use them with --test-hops")
	}
	if d.hops != "" && d.code == "" {
		return errors.New("--test-hops needs --test-code (a pairing code from that HOPS)")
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

func (d *devOptions) configDir() (string, func(), error) {
	if d.hops == "" {
		return "", func() {}, nil
	}
	dir, err := os.MkdirTemp("", "hops-helper-test-")
	if err != nil {
		return "", nil, err
	}
	return dir, func() { os.RemoveAll(dir) }, nil
}

// link pairs with --test-hops and keeps the link in the temporary
// settings, with --test-folder as the actions folder.
func (d *devOptions) link(ctx context.Context, st *settings.Store, hello link.Hello) error {
	if d.hops == "" {
		return nil
	}
	if d.folder != "" {
		if err := st.SetFolder(d.folder); err != nil {
			return err
		}
	}
	hello.Folder = st.Folder()
	if hello.Folder == "" {
		def, err := settings.DefaultFolder()
		if err != nil {
			return err
		}
		hello.Folder = def
	}
	id, secret, err := link.Pair(ctx, d.hops, d.code, hello)
	if err != nil {
		return fmt.Errorf("pairing with %s: %w", d.hops, err)
	}
	return st.SetLink(d.hops, id, secret)
}

func (d *devOptions) timeScale() float64 { return d.scale }

func (d *devOptions) announce() {
	if d.hops != "" {
		log.Printf("TEST MODE (dev build): paired with %s for this session only; settings are temporary", d.hops)
	}
	if d.scale != 1 {
		log.Printf("TEST MODE (dev build): stopAfterSeconds are divided by %g", d.scale)
	}
}

// devBuild: this build has the dev test code, so it never installs itself.
const devBuild = true
