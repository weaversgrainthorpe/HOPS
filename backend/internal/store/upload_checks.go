package store

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"log/slog"
	"math"
	"net/http"
	"path"
	"strings"

	"golang.org/x/image/draw"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
)

// An upload's checks on a picture (tenet 12, one way): Upload on Settings › Icons and Settings › Backgrounds, From
// address, a page's own icon, and every picture an import brings in (phase 3.9 b12p) run these same checks, so a
// picture HOPS would refuse as an upload never comes in any other way. They were the api's (archive_images.go,
// icons_found.go, backgrounds_from_address.go); the store holds them so an import can call them.
//
// Before any decode the picture's size in pixels is read from its header and checked: a small file can claim a huge
// picture (a PNG of 65535×65535), whose decode would take more memory than a Pi Zero has (tenet 4).

const (
	// MaxImageSide and MaxImagePixels: a background's (and the archive path's) caps. A background is never decoded.
	MaxImageSide   = 16384
	MaxImagePixels = 40_000_000
	// MaxIconImageSide and MaxIconImagePixels: a raster icon is fully decoded (then shrunk to 128×128), so it gets a
	// much smaller cap: 2048×2048 is 16× the 128 px the icon is kept at, and its worst-case decode (16-bit RGBA, 8
	// bytes a pixel) is 32 MiB, which a Pi Zero (512 MB) can afford.
	MaxIconImageSide   = 2048
	MaxIconImagePixels = MaxIconImageSide * MaxIconImageSide
)

// iconDecodeSem lets one icon be decoded at a time, so parallel uploads (multi-upload, an import with many icons)
// can't multiply the peak memory.
var iconDecodeSem = make(chan struct{}, 1)

// ErrImageTooLarge marks a refusal for size: its message is already in words.
var ErrImageTooLarge = errors.New("its size")

// UnreadablePicture is the plain words for a file the image decoder refused; the decoder's own error goes to the log.
const UnreadablePicture = "the file is damaged or isn't a picture HOPS can read (PNG, JPEG, GIF, WebP, SVG or ICO)"

// CheckImageHeader reads only the picture's header (image.DecodeConfig) and refuses a decompression bomb before
// anything is decoded, with a background's caps. It returns the format's name ("png", "jpeg", ...).
func CheckImageHeader(data []byte) (string, error) {
	return checkImageHeaderMax(data, MaxImageSide, MaxImagePixels)
}

// CheckIconHeader is CheckImageHeader with the icon caps.
func CheckIconHeader(data []byte) (string, error) {
	return checkImageHeaderMax(data, MaxIconImageSide, MaxIconImagePixels)
}

func checkImageHeaderMax(data []byte, maxSide, maxPixels int) (string, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		slog.Warn("image header unreadable", "component", "images", "error", err)
		return "", errors.New(UnreadablePicture)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return "", fmt.Errorf("its size (%d×%d) is not a valid image size", cfg.Width, cfg.Height)
	}
	if cfg.Width > maxSide || cfg.Height > maxSide ||
		int64(cfg.Width)*int64(cfg.Height) > int64(maxPixels) {
		return "", fmt.Errorf("%w (%d×%d) is too large: at most %s pixels per side and %.1f megapixels",
			ErrImageTooLarge, cfg.Width, cfg.Height, counted.Text(maxSide), float64(maxPixels)/1_000_000)
	}
	return format, nil
}

// DecodeIconPNG decodes a raster icon whose header CheckIconHeader has accepted, shrinks it to fit 128×128 and
// returns it as PNG. Decodes take turns (iconDecodeSem), so peak memory stays bounded by one icon.
func DecodeIconPNG(data []byte) ([]byte, error) {
	iconDecodeSem <- struct{}{}
	defer func() { <-iconDecodeSem }()
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		slog.Warn("icon: decode failed", "component", "icons", "error", err)
		return nil, errors.New("it can't be read as a picture (it may be damaged)")
	}
	var b bytes.Buffer
	if err := png.Encode(&b, ResizeImage(img, 128, 128)); err != nil {
		slog.Warn("icon: re-encode failed", "component", "icons", "error", err)
		return nil, errors.New("HOPS couldn't convert it to PNG")
	}
	return b.Bytes(), nil
}

// ResizeImage fits src within maxWidth × maxHeight, keeping its shape (a side is never less than 1 pixel); a smaller
// picture is never made bigger.
func ResizeImage(src image.Image, maxWidth, maxHeight int) image.Image {
	srcBounds := src.Bounds()
	scale := float64(maxWidth) / float64(srcBounds.Dx())
	if s := float64(maxHeight) / float64(srcBounds.Dy()); s < scale {
		scale = s
	}
	if scale > 1 {
		scale = 1
	}
	side := func(n int) int { return max(1, int(math.Round(float64(n)*scale))) }
	dst := image.NewRGBA(image.Rect(0, 0, side(srcBounds.Dx()), side(srcBounds.Dy())))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, srcBounds, draw.Over, nil)
	return dst
}

// FormatMatchesContentType says whether a decoded format is what the declared type claims.
func FormatMatchesContentType(format, contentType string) bool {
	switch contentType {
	case "image/png":
		return format == "png"
	case "image/jpeg":
		return format == "jpeg"
	case "image/gif":
		return format == "gif"
	case "image/webp":
		return format == "webp"
	}
	return false
}

// ContentTypeWord names a declared picture type as a person would ("JPEG" for image/jpeg).
func ContentTypeWord(ct string) string {
	t := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(ct)), "image/")
	switch t {
	case "jpeg", "jpg", "pjpeg":
		return "JPEG"
	case "svg+xml":
		return "SVG"
	case "":
		return "nothing"
	}
	return strings.ToUpper(t)
}

// IconKind is the kind of icon data IS, told from its bytes, never from the type its sender claims (R3.4 review S4):
// PNG, JPEG, GIF, WebP, SVG or ICO ("image/x-icon"); "" for anything an icon can't be (no picture, a video).
func IconKind(data []byte) string {
	switch kind := pictureKind(data); kind {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/svg+xml":
		return kind
	case "":
		if t := http.DetectContentType(data); t == "image/x-icon" || t == "image/vnd.microsoft.icon" {
			return "image/x-icon"
		}
	}
	return ""
}

// ErrIconUnreadable marks an icon the checks couldn't read as a picture (the decoder's words are in the log only).
var ErrIconUnreadable = errors.New("unreadable icon")

// IconAsUploaded is an icon of kind (as IconKind tells it, or as a caller was told it) as an upload keeps it: an SVG
// as it is (the door checks it can be read), an ICO's largest picture, and any raster picture checked by its header
// first (CheckIconHeader: ErrImageTooLarge, already in words) and then made a 128×128 PNG. A picture that can't be
// read is ErrIconUnreadable. The size limit of the upload setting is the caller's (an import has its own).
func IconAsUploaded(kind string, data []byte) ([]byte, error) {
	switch kind {
	case "image/svg+xml":
		return data, nil
	case "image/x-icon", "image/vnd.microsoft.icon":
		raster, ok := icoToPNG(data)
		if !ok {
			return nil, ErrIconUnreadable
		}
		data = raster
	}
	if _, err := CheckIconHeader(data); err != nil {
		if errors.Is(err, ErrImageTooLarge) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: %v", ErrIconUnreadable, err)
	}
	out, err := DecodeIconPNG(data)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrIconUnreadable, err)
	}
	return out, nil
}

// BackgroundTypes is the kinds of picture a background upload takes, by type, with the ending HOPS gives the file.
var BackgroundTypes = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/gif":  ".gif",
	"image/webp": ".webp",
}

// BackgroundUnreadable is the words for a file that isn't a picture a background can be.
const BackgroundUnreadable = "it is damaged or isn't a picture a background can be (JPEG, PNG, GIF or WebP)"

// CheckBackground runs a background upload's checks on data that claims to be of type ct: its type, its header, and
// that it is what it claims. The error is words that follow "That picture can't be used: " (what is wrong with it).
// It answers the ending HOPS gives the file.
func CheckBackground(ct string, data []byte) (string, error) {
	ext, ok := BackgroundTypes[ct]
	if !ok {
		// A picture a background can be, said to be another kind (a PNG named .svg): what is really wrong is the
		// name, never the kind (pen test C5).
		if real := pictureKind(data); BackgroundTypes[real] != "" && strings.HasPrefix(ct, "image/") {
			return "", &MislabelledPicture{Real: real, Said: ct}
		}
		return "", fmt.Errorf("it is of a type a background can't be (%s); a background can be a JPEG, PNG, GIF or WebP picture", ContentTypeWord(ct))
	}
	format, err := CheckImageHeader(data)
	if err != nil {
		if err.Error() == UnreadablePicture {
			return "", errors.New(BackgroundUnreadable)
		}
		return "", err // its size, already in words
	}
	if !FormatMatchesContentType(format, ct) {
		// The bytes say one type, the picture claims another.
		return "", &MislabelledPicture{Real: "image/" + format, Said: ct}
	}
	return ext, nil
}

// MislabelledPicture: a picture a background can be (Real, its type by its bytes) said to be another type (Said, by
// its name or the type it was sent with). Its words follow "That picture can't be used: " wherever a background's
// reason is said (an import's list, From address); an upload, which knows the file's name, says it as the name
// (UploadWords).
type MislabelledPicture struct{ Real, Said string }

func (e *MislabelledPicture) Error() string {
	return fmt.Sprintf("it's really %s but says it is %s", withArticle(ContentTypeWord(e.Real)), withArticle(ContentTypeWord(e.Said)))
}

// UploadWords is the reason for an uploaded file: its name says one kind, the file is another, and how to put it
// right.
func (e *MislabelledPicture) UploadWords() string {
	return fmt.Sprintf("its name says it is %s picture, but the file is %s picture. Rename the file to end in %s, then "+
		"upload it again", withArticle(ContentTypeWord(e.Said)), withArticle(ContentTypeWord(e.Real)), BackgroundTypes[e.Real])
}

// withArticle is a type's word with "a" or "an" as it is said ("an SVG", "a PNG"): a capital letter whose name starts
// with a vowel sound takes "an".
func withArticle(word string) string {
	if word != "" && strings.ContainsRune("AEFHILMNORSX", rune(word[0])) {
		return "an " + word
	}
	return "a " + word
}

// asUploaded is a picture an import brings in as list's ("icons" or "backgrounds") through exactly an upload's
// checks: the bytes HOPS keeps (an icon as an upload keeps it), or the upload's reason, in words that follow
// `couldn't be added: `. claim is the type the file says it is (by its name's ending, or the entry's kind); "" when it
// says none, and its bytes then say. A video as an icon goes on to the door, which refuses it in its own words, as an
// upload's does.
func asUploaded(list, claim string, b []byte) ([]byte, error) {
	if list == "icons" {
		kind := IconKind(b)
		if kind == "" {
			if pictureKind(b) != "" {
				return b, nil
			}
			return nil, errors.New(iconUnreadable)
		}
		if kind == "image/svg+xml" && svgReadable(b) != nil { // the door's check, here for the true reason
			return nil, errors.New(iconUnreadable)
		}
		out, err := IconAsUploaded(kind, b)
		if errors.Is(err, ErrImageTooLarge) {
			return nil, err
		}
		if err != nil {
			return nil, errors.New(iconUnreadable)
		}
		if keptAsItIs(kind, b) {
			// Already what an upload keeps (a PNG of at most 128×128): its own bytes stay, so a picture that goes from
			// one HOPS to another by export and import stays the same picture (one picture, one fingerprint), never a
			// second copy each time it is made again.
			return b, nil
		}
		return out, nil
	}
	if claim == "" {
		if claim = pictureKind(b); claim == "" {
			return nil, errors.New(BackgroundUnreadable)
		}
	}
	if _, err := CheckBackground(claim, b); err != nil {
		return nil, err
	}
	return b, nil
}

// keptAsItIs: b, of kind, is already what an icon upload keeps: a PNG of at most 128×128 (an SVG is kept as it is).
func keptAsItIs(kind string, b []byte) bool {
	if kind == "image/svg+xml" {
		return true
	}
	if kind != "image/png" {
		return false
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(b))
	return err == nil && cfg.Width <= 128 && cfg.Height <= 128
}

// iconUnreadable is the icon upload's words for a file it can't read as a picture (api's unreadable, of "it").
const iconUnreadable = "it isn't a picture HOPS can read (PNG, JPEG, GIF, WebP, SVG or ICO)"

// claimedType is the type a picture's address says it is, by its name's ending; "" when the ending says none.
func claimedType(ref string) string {
	ref = strings.TrimSpace(ref)
	if rest, ok := strings.CutPrefix(ref, "data:"); ok { // a picture inside its address says its type there
		if i := strings.IndexAny(rest, ";,"); i >= 0 {
			return strings.ToLower(rest[:i])
		}
		return ""
	}
	if i := strings.IndexAny(ref, "?#"); i >= 0 {
		ref = ref[:i]
	}
	switch strings.ToLower(path.Ext(ref)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	case ".mp4":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".ico":
		return "image/x-icon"
	}
	return ""
}
