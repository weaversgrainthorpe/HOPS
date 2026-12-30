package api

import (
	"bytes"
	"encoding/binary"
	"image/color"
	"image/png"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The icon order of every "new tile from an address" route ends with the
// page's own icon: a candidate until a tile is made, then saved once (by its
// bytes) into the icon library's "Discovered", and the tile uses
// the library's address, never the device's.

// ico is an ICO file holding one picture, w × h.
func ico(pic []byte, w, h byte) []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.LittleEndian, []uint16{0, 1, 1})
	b.Write([]byte{w, h, 0, 0})
	_ = binary.Write(&b, binary.LittleEndian, []uint16{1, 32})
	_ = binary.Write(&b, binary.LittleEndian, []uint32{uint32(len(pic)), 22})
	b.Write(pic)
	return b.Bytes()
}

// ICO favicons (the usual kind), through the upload's checks a found icon runs (store.IconAsUploaded): a PNG inside
// is used as it is, a bitmap is read.
func TestFoundIcon_ICO(t *testing.T) {
	inner := solidPNG(t, color.RGBA{0, 0, 255, 255})
	if got, err := store.IconAsUploaded("image/x-icon", ico(inner, 16, 16)); err != nil || !bytes.Equal(got, inner) {
		t.Fatalf("PNG in ICO: %v", err)
	}
	// A 2×2 32-bit bitmap (BITMAPINFOHEADER, height doubled, then the AND mask).
	var dib bytes.Buffer
	_ = binary.Write(&dib, binary.LittleEndian, []int32{40, 2, 4})
	_ = binary.Write(&dib, binary.LittleEndian, []uint16{1, 32})
	_ = binary.Write(&dib, binary.LittleEndian, []uint32{0, 16, 0, 0, 0, 0})
	for i := 0; i < 4; i++ {
		dib.Write([]byte{0, 255, 0, 255})
	}
	dib.Write(make([]byte, 8)) // AND mask: 2 rows of 4 bytes
	out, err := store.IconAsUploaded("image/vnd.microsoft.icon", ico(dib.Bytes(), 2, 2))
	if err != nil {
		t.Fatalf("bitmap in ICO: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil || img.Bounds().Dx() != 2 || img.Bounds().Dy() != 2 {
		t.Fatalf("decoded %v %v", img, err)
	}
	if _, err := store.IconAsUploaded("image/x-icon", []byte("not an icon")); err == nil {
		t.Fatal("garbage accepted")
	}
}
