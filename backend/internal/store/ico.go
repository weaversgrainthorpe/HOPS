package store

import (
	"bytes"
	"image/png"

	"github.com/weaversgrainthorpe/HOPS/internal/icodecode"
)

// A Windows icon (.ico, "image/x-icon"), as an older HOPS kept a detector's own picture (a page's icon, inside the
// old data as a data: address). HOPS's picture door doesn't take icons, so the one-off upgrade keeps such a picture
// as a PNG of the icon's largest picture (owner, 2026-12-05, line 3: the upgrade keeps a detector's own picture),
// read by HOPS's one ICO reader (icodecode.DecodeICO, as api's icoImage does). One it can't read is false, and the
// detector shows the plain icon, said.

// icoToPNG is the icon's largest picture as a PNG, or false when b isn't an icon HOPS can read.
func icoToPNG(b []byte) ([]byte, bool) {
	img, err := icodecode.DecodeICO(b)
	if err != nil {
		return nil, false
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, false
	}
	return out.Bytes(), true
}
