package icodecode

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"  // favicons may be GIF
	_ "image/jpeg" // ... or JPEG
	"image/png"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

// MaxSide is the largest picture side decoded. Favicons are at most 512
// pixels in practice (ICO pictures at most 256); anything bigger is refused
// before it is decoded (a small file can claim a huge picture), keeping a
// decode under about 1 MB on a Pi Zero.
const MaxSide = 512

// ErrUnsupported is a picture HOPS doesn't compare (an SVG, or a type it
// can't read). It is not a failure: there is simply no appearance match.
var ErrUnsupported = errors.New("not a picture HOPS can compare")

// Decode reads a favicon's bytes: an ICO (its largest picture), PNG, GIF,
// JPEG, WebP or BMP. SVG is not decoded (no rasteriser at run time): it gives
// ErrUnsupported.
func Decode(data []byte) (image.Image, error) {
	switch {
	case len(data) == 0:
		return nil, errors.New("the picture is empty")
	case isICO(data):
		return decodeICO(data)
	case looksLikeSVG(data):
		return nil, fmt.Errorf("%w: it is an SVG", ErrUnsupported)
	}
	return decodeBounded(data)
}

// decodeBounded decodes a picture with Go's registered decoders after its
// header says it is at most MaxSide on each side.
func decodeBounded(data []byte) (image.Image, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnsupported, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxSide || cfg.Height > MaxSide {
		return nil, fmt.Errorf("the picture is %d×%d, outside 1–%d pixels", cfg.Width, cfg.Height, MaxSide)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	return img, err
}

func isICO(b []byte) bool {
	return len(b) >= 6 && b[0] == 0 && b[1] == 0 && b[2] == 1 && b[3] == 0
}

func looksLikeSVG(b []byte) bool {
	head := bytes.TrimLeft(b[:min(len(b), 512)], " \t\r\n\xef\xbb\xbf")
	return bytes.HasPrefix(head, []byte("<?xml")) || bytes.HasPrefix(head, []byte("<svg")) || bytes.Contains(head, []byte("<svg"))
}

// DecodeICO is an ICO file's largest picture (that is all there). A PNG picture is decoded as it
// is; a bitmap picture is read with its transparency (its alpha channel, or
// the AND mask stored below it when it has no alpha).
func DecodeICO(data []byte) (image.Image, error) {
	if !isICO(data) {
		return nil, errors.New("it is not an ICO file")
	}
	return decodeICO(data)
}

func decodeICO(data []byte) (image.Image, error) {
	n := int(binary.LittleEndian.Uint16(data[4:]))
	if n == 0 || len(data) < 6+16*n {
		return nil, errors.New("the ICO file has no pictures")
	}
	// The largest picture that is all there: a favicon read is capped, so a
	// big ICO may be cut off after its small pictures.
	best, bestArea := -1, -1
	for i := 0; i < n; i++ {
		e := data[6+16*i:]
		w, h := int(e[0]), int(e[1])
		if w == 0 {
			w = 256
		}
		if h == 0 {
			h = 256
		}
		size := int(binary.LittleEndian.Uint32(e[8:]))
		off := int(binary.LittleEndian.Uint32(e[12:]))
		if off < 0 || size <= 0 || off+size > len(data) || off+size < off {
			continue
		}
		if w*h > bestArea {
			best, bestArea = i, w*h
		}
	}
	if best < 0 {
		return nil, errors.New("the ICO file is cut off")
	}
	e := data[6+16*best:]
	size := int(binary.LittleEndian.Uint32(e[8:]))
	off := int(binary.LittleEndian.Uint32(e[12:]))
	pic := data[off : off+size]
	if bytes.HasPrefix(pic, []byte("\x89PNG\r\n\x1a\n")) {
		cfg, err := png.DecodeConfig(bytes.NewReader(pic))
		if err != nil {
			return nil, err
		}
		if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxSide || cfg.Height > MaxSide {
			return nil, fmt.Errorf("the ICO's picture is %d×%d, outside 1–%d pixels", cfg.Width, cfg.Height, MaxSide)
		}
		return png.Decode(bytes.NewReader(pic))
	}
	return decodeDIB(pic)
}

// decodeDIB reads an ICO bitmap: a BITMAPINFOHEADER, a palette for 1/4/8 bits
// per pixel, the colour rows (bottom-up, height doubled) and a 1-bit AND mask.
func decodeDIB(pic []byte) (image.Image, error) {
	if len(pic) < 40 {
		return nil, errors.New("the ICO picture is cut off")
	}
	hdr := int(binary.LittleEndian.Uint32(pic[0:]))
	w := int(int32(binary.LittleEndian.Uint32(pic[4:])))
	h := int(int32(binary.LittleEndian.Uint32(pic[8:]))) / 2
	bpp := int(binary.LittleEndian.Uint16(pic[14:]))
	compression := binary.LittleEndian.Uint32(pic[16:])
	colours := int(binary.LittleEndian.Uint32(pic[32:]))
	if hdr < 40 || hdr > len(pic) || w <= 0 || h <= 0 || w > 256 || h > 256 {
		return nil, errors.New("the ICO picture has an unreadable header")
	}
	if compression != 0 && compression != 3 {
		return nil, fmt.Errorf("%w: a compressed ICO bitmap", ErrUnsupported)
	}
	switch bpp {
	case 1, 4, 8:
		if colours == 0 || colours > 1<<bpp {
			colours = 1 << bpp
		}
	case 24, 32:
		colours = 0
	default:
		return nil, fmt.Errorf("%w: a %d-bit ICO bitmap", ErrUnsupported, bpp)
	}
	palOff := hdr
	if compression == 3 && hdr == 40 {
		palOff += 12 // BI_BITFIELDS: three colour masks follow a 40-byte header
	}
	pixOff := palOff + 4*colours
	stride := ((w*bpp + 31) / 32) * 4
	maskStride := ((w + 31) / 32) * 4
	maskOff := pixOff + stride*h
	if pixOff > len(pic) || maskOff > len(pic) {
		return nil, errors.New("the ICO picture is cut off")
	}
	hasMask := maskOff+maskStride*h <= len(pic)
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	anyAlpha := false
	for y := 0; y < h; y++ {
		row := pic[pixOff+(h-1-y)*stride:]
		for x := 0; x < w; x++ {
			var c color.NRGBA
			switch bpp {
			case 32:
				c = color.NRGBA{R: row[4*x+2], G: row[4*x+1], B: row[4*x], A: row[4*x+3]}
				if c.A != 0 {
					anyAlpha = true
				}
			case 24:
				c = color.NRGBA{R: row[3*x+2], G: row[3*x+1], B: row[3*x], A: 255}
			default:
				bit := x * bpp
				idx := int(row[bit/8]>>(8-bpp-bit%8)) & (1<<bpp - 1)
				if idx >= colours {
					idx = 0
				}
				p := pic[palOff+4*idx:]
				c = color.NRGBA{R: p[2], G: p[1], B: p[0], A: 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	// A 32-bit picture carries its own transparency; one whose alpha is all
	// zero (some old icons) and every other depth uses the AND mask.
	if hasMask && (bpp != 32 || !anyAlpha) {
		for y := 0; y < h; y++ {
			row := pic[maskOff+(h-1-y)*maskStride:]
			for x := 0; x < w; x++ {
				i := img.PixOffset(x, y)
				if row[x/8]&(0x80>>(x%8)) != 0 {
					img.Pix[i+3] = 0
				} else {
					img.Pix[i+3] = 255
				}
			}
		}
	}
	return img, nil
}
