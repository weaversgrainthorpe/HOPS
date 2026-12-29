package icodecode

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Hostile favicons (the review's crafted inputs, Task 28): the decoder reads
// untrusted network bytes, so every cap is pinned by a test. Run the fuzzer
// with: go test -run '^$' -fuzz FuzzDecodeICO ./internal/icodecode

// icoWrap is a one-picture ICO holding pic, its directory saying w×h.
func icoWrap(pic []byte, w, h byte) []byte {
	ico := make([]byte, 22)
	binary.LittleEndian.PutUint16(ico[2:], 1)
	binary.LittleEndian.PutUint16(ico[4:], 1)
	ico[6], ico[7] = w, h
	binary.LittleEndian.PutUint32(ico[14:], uint32(len(pic)))
	binary.LittleEndian.PutUint32(ico[18:], 22)
	return append(ico, pic...)
}

// hugePNG is a 1×1 PNG whose header (with a valid CRC) claims 65535×65535.
func hugePNG() []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewGray(image.Rect(0, 0, 1, 1)))
	d := b.Bytes()
	binary.BigEndian.PutUint32(d[16:], 65535)
	binary.BigEndian.PutUint32(d[20:], 65535)
	binary.BigEndian.PutUint32(d[29:], crc32.ChecksumIEEE(d[12:29]))
	return d
}

// dib is an ICO bitmap header (and extra zero bytes) with the given fields.
func dib(w, h int32, bpp uint16, hdr uint32, colours uint32, extra int) []byte {
	d := make([]byte, 40+extra)
	binary.LittleEndian.PutUint32(d[0:], hdr)
	binary.LittleEndian.PutUint32(d[4:], uint32(w))
	binary.LittleEndian.PutUint32(d[8:], uint32(h))
	binary.LittleEndian.PutUint16(d[14:], bpp)
	binary.LittleEndian.PutUint32(d[32:], colours)
	return d
}

// manyEntries is an ICO directory of 65535 entries pointing nowhere.
func manyEntries() []byte {
	many := make([]byte, 6+16*65535)
	binary.LittleEndian.PutUint16(many[2:], 1)
	binary.LittleEndian.PutUint16(many[4:], 65535)
	return many
}

// realIconsDir holds real sites' own icons, so it is kept out of the repository (owner, 2026-12-29): a
// maintainer's tree has it (a link, which git ignores), and there the `local-test-data` guard fails when it is
// missing. Anywhere else the crafted inputs still run, and TestRealSiteIcons says the real ones were NOT RUN.
const realIconsDir = "testdata/fav"

// realIcons: the real site icons, and whether the folder is in this tree at all. A folder that is there but
// empty or unreadable is a broken tree, never "not here".
func realIcons() (icons [][]byte, here bool) {
	if _, err := os.Stat(realIconsDir); errors.Is(err, fs.ErrNotExist) {
		return nil, false
	}
	files, err := filepath.Glob(realIconsDir + "/*")
	if err != nil || len(files) == 0 {
		panic(fmt.Sprintf("the real site icons are missing from %s (glob error %v, %d files)", realIconsDir, err, len(files)))
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			panic(fmt.Sprintf("read the real site icon %s: %v", f, err))
		}
		icons = append(icons, b)
	}
	return icons, true
}

// seeds: the real site icons (where this tree has them), then the crafted ones.
func seeds() [][]byte {
	out, _ := realIcons()
	out = append(out, manyEntries())
	out = append(out, icoWrap(hugePNG(), 0, 0))
	for _, bpp := range []uint16{1, 4, 8, 24, 32, 16, 0} {
		out = append(out, icoWrap(dib(16, 32, bpp, 40, 0, 2000), 16, 16))
		out = append(out, icoWrap(dib(256, 512, bpp, 40, 1<<31, 10), 0, 0))
		out = append(out, icoWrap(dib(-16, -32, bpp, 0xffffffff, 7, 100), 16, 16))
		out = append(out, icoWrap(dib(16, 32, bpp, 2000, 300, 100), 16, 16))
	}
	return out
}

// TestCraftedInputs: every crafted input, whole and cut at several lengths, is
// refused or decodes within MaxSide, with no panic.
func TestCraftedInputs(t *testing.T) {
	for i, s := range seeds() {
		for _, n := range []int{len(s), len(s) / 2, 23, 7, 6} {
			if n > len(s) {
				continue
			}
			img, err := DecodeICO(s[:n])
			if err == nil {
				b := img.Bounds()
				if b.Dx() > MaxSide || b.Dy() > MaxSide {
					t.Errorf("seed %d len %d: %v decoded", i, n, b)
				}
			}
		}
	}
	// A picture claiming 65535×65535 is refused from its header, before any decode.
	if _, err := DecodeICO(icoWrap(hugePNG(), 0, 0)); err == nil || !strings.Contains(err.Error(), "65535×65535") {
		t.Errorf("a PNG in an ICO claiming 65535×65535: %v, want refused by size", err)
	}
	// 65535 directory entries and no pictures: refused.
	if _, err := DecodeICO(manyEntries()); err == nil {
		t.Error("an ICO of 65535 empty entries decoded")
	}
}

// TestRealSiteIcons: every real site icon, whole and cut short, is refused or decodes within MaxSide, with no panic
// (TestCraftedInputs runs them too, through seeds). Where the folder isn't, it says so: the real icons were not run.
func TestRealSiteIcons(t *testing.T) {
	icons, here := realIcons()
	if !here {
		t.Skip("NOT RUN: " + realIconsDir + " (real sites' icons) is kept out of the repository. A maintainer's tree has it; there the local-test-data guard fails when it is missing.") // weakened-test: allow other projects' icons stay on the maintainers' computer (owner, 2026-12-29); the local-test-data guard fails there when the folder is missing
	}
	for i, s := range icons {
		for _, n := range []int{len(s), len(s) / 2, 23, 7, 6} {
			if n > len(s) {
				continue
			}
			if img, err := DecodeICO(s[:n]); err == nil {
				if b := img.Bounds(); b.Dx() > MaxSide || b.Dy() > MaxSide {
					t.Errorf("real icon %d len %d: %v decoded", i, n, b)
				}
			}
		}
	}
}

// FuzzDecodeICO: whatever the bytes, DecodeICO never panics and never returns
// a picture larger than MaxSide.
func FuzzDecodeICO(f *testing.F) {
	for _, s := range seeds() {
		if len(s) < 200000 {
			f.Add(s)
		}
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		img, err := DecodeICO(data)
		if err != nil {
			return
		}
		b := img.Bounds()
		if b.Dx() > MaxSide || b.Dy() > MaxSide {
			t.Fatalf("decoded %v", b)
		}
	})
}
