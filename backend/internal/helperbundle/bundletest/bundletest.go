// Package bundletest makes synthetic HOPS helper bundles for tests (imported
// only by _test.go files, so it is never part of a HOPS binary).
package bundletest

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing/fstest"

	"github.com/weaversgrainthorpe/HOPS/internal/helperbundle"
)

// Content is the synthetic bytes used for a target unless the caller gives its own.
func Content(t helperbundle.Target) []byte {
	return []byte("synthetic HOPS helper for " + t.OS + "/" + t.Arch + " (test bytes, not a program)\n")
}

// MapFS returns a complete bundle for version: the seven targets, each with
// contents[target] (or Content(target)), gzipped, plus manifest.json.
func MapFS(version string, contents map[helperbundle.Target][]byte) fstest.MapFS {
	fsys := fstest.MapFS{}
	type file struct {
		OS     string `json:"os"`
		Arch   string `json:"arch"`
		Name   string `json:"file"`
		Size   int64  `json:"size"`
		SHA256 string `json:"sha256"`
	}
	var files []file
	for _, t := range helperbundle.Targets {
		b, ok := contents[t]
		if !ok {
			b = Content(t)
		}
		name := helperbundle.FileName(version, t)
		var gz bytes.Buffer
		zw, _ := gzip.NewWriterLevel(&gz, gzip.BestCompression)
		_, _ = zw.Write(b)
		_ = zw.Close()
		fsys[name+".gz"] = &fstest.MapFile{Data: gz.Bytes()}
		sum := sha256.Sum256(b)
		files = append(files, file{t.OS, t.Arch, name, int64(len(b)), hex.EncodeToString(sum[:])})
	}
	m, _ := json.Marshal(map[string]any{"version": version, "files": files})
	fsys["manifest.json"] = &fstest.MapFile{Data: m}
	return fsys
}
