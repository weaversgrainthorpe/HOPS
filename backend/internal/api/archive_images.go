package api

import (
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Images inside an uploaded backup archive get the same treatment as a
// normal upload of their kind:
//   - an icon PNG is decoded, resized to fit 128×128 and re-encoded, exactly
//     as handleUploadIcon does;
//   - any other raster image (an icon .jpg/.gif/.webp, every background) has
//     its header decoded (type matches the extension, dimensions bounded) but
//     is not fully decoded or re-encoded, like a normal background upload;
//   - an SVG icon is kept as is, like a normal SVG upload (served with the
//     strict asset CSP, so its script never runs).
//
// Before any decode the dimensions are checked (a small file can claim a
// huge image).

// The checks themselves are the store's (store/upload_checks.go), so an import runs exactly the same ones (tenet 12).
const maxIconImageSide = store.MaxIconImageSide

var (
	checkIconHeader = store.CheckIconHeader
	decodeIconPNG   = store.DecodeIconPNG
)

func processArchiveImage(kind, name string, data []byte) ([]byte, error) {
	ext := strings.ToLower(path.Ext(name))
	if ext == ".svg" {
		if kind != "icons" {
			return nil, errors.New("only icons may be SVG pictures")
		}
		return data, nil
	}
	check := checkImageHeader
	if kind == "icons" {
		check = checkIconHeader
	}
	format, err := check(data)
	if err != nil {
		return nil, err
	}
	if !formatMatchesExt(format, ext) {
		return nil, fmt.Errorf("it is really a %s picture, not what its name (%s) says", strings.ToUpper(format), ext)
	}
	if kind != "icons" || ext != ".png" {
		// Not re-encoded (like a normal upload of its kind): the header check
		// above is enough, and a full decode would cost a Pi Zero memory.
		return data, nil
	}
	return decodeIconPNG(data)
}

func formatMatchesExt(format, ext string) bool {
	switch ext {
	case ".png":
		return format == "png"
	case ".jpg", ".jpeg":
		return format == "jpeg"
	case ".gif":
		return format == "gif"
	case ".webp":
		return format == "webp"
	}
	return false
}

// checkImageHeader is the upload's header check with a background's caps (store.CheckImageHeader).
var checkImageHeader = store.CheckImageHeader

// errImageTooLarge marks a refusal for size: its message is already in words.
var errImageTooLarge = store.ErrImageTooLarge

// unreadablePicture is the plain words for a file the image decoder refused.
const unreadablePicture = store.UnreadablePicture

// formatMatchesContentType says whether a decoded format is what the upload's declared Content-Type claims.
var formatMatchesContentType = store.FormatMatchesContentType
