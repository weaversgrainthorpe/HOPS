package icodecode

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Hostile favicons (the review's crafted inputs, Task 28): the decoder reads
// untrusted network bytes, so every cap is pinned by a test. Run the fuzzer
// with: go test -run '^$' -fuzz FuzzDecode ./internal/icodecode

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

// seeds: the real favicons, then the crafted ones.
func seeds() [][]byte {
	var out [][]byte
	files, err := filepath.Glob("testdata/fav/*")
	if err != nil || len(files) == 0 {
		panic(fmt.Sprintf("fuzz seed favicons missing from testdata/fav (glob error %v, %d files)", err, len(files)))
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			panic(fmt.Sprintf("read fuzz seed %s: %v", f, err))
		}
		out = append(out, b)
	}
	out = append(out, manyEntries())
	out = append(out, icoWrap(hugePNG(), 0, 0), hugePNG())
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
			img, err := Decode(s[:n])
			if err == nil {
				b := img.Bounds()
				if b.Dx() > MaxSide || b.Dy() > MaxSide {
					t.Errorf("seed %d len %d: %v decoded", i, n, b)
				}
			}
		}
	}
	// A picture claiming 65535×65535 is refused from its header, before any decode.
	for name, data := range map[string][]byte{"PNG": hugePNG(), "PNG in an ICO": icoWrap(hugePNG(), 0, 0)} {
		if _, err := Decode(data); err == nil || !strings.Contains(err.Error(), "65535×65535") {
			t.Errorf("%s claiming 65535×65535: %v, want refused by size", name, err)
		}
	}
	// 65535 directory entries and no pictures: refused.
	if _, err := Decode(manyEntries()); err == nil {
		t.Error("an ICO of 65535 empty entries decoded")
	}
}

// FuzzDecode: whatever the bytes, Decode never panics and never returns a
// picture larger than MaxSide.
func FuzzDecode(f *testing.F) {
	for _, s := range seeds() {
		if len(s) < 200000 {
			f.Add(s)
		}
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		img, err := Decode(data)
		if err != nil {
			return
		}
		b := img.Bounds()
		if b.Dx() > MaxSide || b.Dy() > MaxSide {
			t.Fatalf("decoded %v", b)
		}
	})
}
