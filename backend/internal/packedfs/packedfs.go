// Package packedfs reads and serves files that are stored gzip-compressed
// inside the HOPS binary (the Dashboard Icons and the UI's text files), so
// they take less room on disk, above all on a Pi Zero's SD card.
//
// A file is stored either as itself ("hops.svg") or compressed under its
// name plus ".gz" ("proxmox.svg.gz"). Readers never see the ".gz": FS lists,
// opens and reads "proxmox.svg" and gets the SVG text, so code that reads an
// icon (lookup, the import, Task 28's appearance table) needs no change.
// Serve sends the stored bytes as they are, with Content-Encoding: gzip, to a
// client that accepts gzip, and decompresses only for one that doesn't.
//
// Name rule: a stored "x.gz" is always the compressed "x"; it is never itself
// a readable file. None of HOPS' packaged files is named *.gz.
package packedfs

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// gzExt marks a stored, compressed file.
const gzExt = ".gz"

// FS presents a base filesystem with every "x.gz" read as "x".
type FS struct {
	base  fs.FS
	etags sync.Map // name -> ETag of its stored bytes (never changes while HOPS runs)
}

// New wraps base. base is normally an embed.FS (or fs.Sub of one); a
// directory on disk works too (os.DirFS), for dev builds.
func New(base fs.FS) *FS { return &FS{base: base} }

var (
	_ fs.ReadDirFS  = (*FS)(nil)
	_ fs.ReadFileFS = (*FS)(nil)
	_ fs.StatFS     = (*FS)(nil)
)

// Stored returns name's bytes as stored, and whether they are gzip-compressed.
// It is fs.ErrNotExist when name is neither stored plain nor compressed.
func (f *FS) Stored(name string) (data []byte, gzipped bool, err error) {
	if !fs.ValidPath(name) || strings.HasSuffix(name, gzExt) {
		return nil, false, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	if b, err := fs.ReadFile(f.base, name); err == nil {
		return b, false, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, false, err
	}
	b, err := fs.ReadFile(f.base, name+gzExt)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, false, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
		}
		return nil, false, err
	}
	return b, true, nil
}

// ReadFile returns name's contents, decompressed when stored compressed.
func (f *FS) ReadFile(name string) ([]byte, error) {
	data, gz, err := f.Stored(name)
	if err != nil || !gz {
		return data, err
	}
	b, err := gunzip(data)
	if err != nil {
		return nil, &fs.PathError{Op: "read", Path: name, Err: err}
	}
	return b, nil
}

func gunzip(data []byte) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	return io.ReadAll(zr)
}

// openStored opens name as stored, without copying it: the plain file, or
// else its ".gz". fs.ErrNotExist when it is neither.
func (f *FS) openStored(name string) (file fs.File, gzipped bool, err error) {
	if !fs.ValidPath(name) || strings.HasSuffix(name, gzExt) {
		return nil, false, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	file, err = f.base.Open(name)
	if err == nil {
		return file, false, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, false, err
	}
	file, err = f.base.Open(name + gzExt)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, false, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
		}
		return nil, false, err
	}
	return file, true, nil
}

// Open opens name; a compressed file reads as its decompressed contents,
// unpacked as it is read (nothing is copied whole).
func (f *FS) Open(name string) (fs.File, error) {
	file, gz, err := f.openStored(name)
	if err != nil {
		return nil, err
	}
	fi, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, err
	}
	if !gz {
		if fi.IsDir() {
			return &dirFile{File: file, fsys: f, name: name}, nil
		}
		return file, nil
	}
	size, err := unzippedSizeOf(file, fi.Size())
	if err != nil {
		file.Close()
		return nil, &fs.PathError{Op: "open", Path: name, Err: err}
	}
	zr, err := gzip.NewReader(file)
	if err != nil {
		file.Close()
		return nil, &fs.PathError{Op: "open", Path: name, Err: err}
	}
	return &gzFile{zr: zr, src: file, info: gzInfo{name: path.Base(name), size: size, base: fi}}, nil
}

// Stat describes name as a reader sees it (a compressed file's size is its
// decompressed size, read from the gzip trailer: nothing is unpacked).
func (f *FS) Stat(name string) (fs.FileInfo, error) {
	file, gz, err := f.openStored(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	fi, err := file.Stat()
	if err != nil || !gz {
		return fi, err
	}
	size, err := unzippedSizeOf(file, fi.Size())
	if err != nil {
		return nil, &fs.PathError{Op: "stat", Path: name, Err: err}
	}
	return gzInfo{name: path.Base(name), size: size, base: fi}, nil
}

// ReadDir lists dir with every "x.gz" shown as "x", sorted by name.
func (f *FS) ReadDir(name string) ([]fs.DirEntry, error) {
	entries, err := fs.ReadDir(f.base, name)
	if err != nil {
		return nil, err
	}
	plain := make(map[string]bool, len(entries))
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), gzExt) {
			plain[e.Name()] = true
		}
	}
	out := make([]fs.DirEntry, 0, len(entries))
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, gzExt) {
			out = append(out, e)
			continue
		}
		logical := strings.TrimSuffix(n, gzExt)
		if plain[logical] {
			continue // stored both ways: the plain one is what is read
		}
		out = append(out, gzEntry{fsys: f, dir: name, name: logical, base: e})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out, nil
}

// unzippedSizeOf is the decompressed size gzip records in a stored file's
// last 4 bytes (modulo 4 GiB; packaged files are far smaller), read without
// copying the file (embed and os files are io.ReaderAt).
func unzippedSizeOf(file fs.File, storedSize int64) (int64, error) {
	if storedSize < 18 { // the smallest gzip stream
		return 0, errors.New("not a gzip file: too short")
	}
	var tail [4]byte
	if ra, ok := file.(io.ReaderAt); ok {
		if _, err := ra.ReadAt(tail[:], storedSize-4); err != nil {
			return 0, err
		}
		return int64(binary.LittleEndian.Uint32(tail[:])), nil
	}
	b, err := io.ReadAll(file) // not seen with embed or os files
	if err != nil {
		return 0, err
	}
	if len(b) < 4 {
		return 0, errors.New("not a gzip file: too short")
	}
	return int64(binary.LittleEndian.Uint32(b[len(b)-4:])), nil
}

type gzInfo struct {
	name string
	size int64
	base fs.FileInfo
}

func (i gzInfo) Name() string       { return i.name }
func (i gzInfo) Size() int64        { return i.size }
func (i gzInfo) Mode() fs.FileMode  { return i.base.Mode() }
func (i gzInfo) ModTime() time.Time { return i.base.ModTime() }
func (i gzInfo) IsDir() bool        { return false }
func (i gzInfo) Sys() any           { return nil }

type gzFile struct {
	zr   *gzip.Reader
	src  fs.File
	info gzInfo
}

func (g *gzFile) Stat() (fs.FileInfo, error) { return g.info, nil }
func (g *gzFile) Read(p []byte) (int, error) { return g.zr.Read(p) }
func (g *gzFile) Close() error {
	_ = g.zr.Close()
	return g.src.Close()
}

type gzEntry struct {
	fsys *FS
	dir  string
	name string
	base fs.DirEntry
}

func (e gzEntry) Name() string      { return e.name }
func (e gzEntry) IsDir() bool       { return false }
func (e gzEntry) Type() fs.FileMode { return e.base.Type() }
func (e gzEntry) Info() (fs.FileInfo, error) {
	return e.fsys.Stat(path.Join(e.dir, e.name))
}

// dirFile is an opened directory whose ReadDir shows logical names.
type dirFile struct {
	fs.File
	fsys    *FS
	name    string
	entries []fs.DirEntry
	read    bool
}

func (d *dirFile) ReadDir(n int) ([]fs.DirEntry, error) {
	if !d.read {
		es, err := d.fsys.ReadDir(d.name)
		if err != nil {
			return nil, err
		}
		d.entries, d.read = es, true
	}
	if n <= 0 {
		out := d.entries
		d.entries = nil
		return out, nil
	}
	if len(d.entries) == 0 {
		return nil, io.EOF
	}
	n = min(n, len(d.entries))
	out := d.entries[:n]
	d.entries = d.entries[n:]
	return out, nil
}

// ETag is a strong validator of name's stored bytes, worked out once (the
// file is hashed as it is read, not copied).
func (f *FS) ETag(name string) (string, bool) {
	if v, ok := f.etags.Load(name); ok {
		return v.(string), true
	}
	file, _, err := f.openStored(name)
	if err != nil {
		return "", false
	}
	defer file.Close()
	h := sha256.New()
	if _, err := io.Copy(h, file); err != nil {
		return "", false
	}
	tag := `"` + hex.EncodeToString(h.Sum(nil)[:12]) + `"`
	f.etags.Store(name, tag)
	return tag, true
}

// builtinTypes are the packed UI's file types, HOPS's own word on them: Go's
// table may lack one (it has no .webmanifest, and a minimal image such as the
// Docker one has no /etc/mime.types), or have it wrong from Windows' registry.
// net/http won't guess the type of a response that carries Content-Encoding,
// so a packed file must always be given one.
var builtinTypes = map[string]string{
	".webmanifest": "application/manifest+json",
	".map":         "application/json",
	".json":        "application/json",
	".txt":         "text/plain; charset=utf-8",
	".svg":         "image/svg+xml",
	".js":          "text/javascript; charset=utf-8",
	".mjs":         "text/javascript; charset=utf-8",
	".css":         "text/css; charset=utf-8",
	".html":        "text/html; charset=utf-8",
	".xml":         "text/xml; charset=utf-8",
}

// contentType is the Content-Type of name, by its extension: builtinTypes,
// else Go's table, else "" (a plain file is then sniffed by ServeContent).
func contentType(name string) string {
	ext := strings.ToLower(path.Ext(name))
	if ct := builtinTypes[ext]; ct != "" {
		return ct
	}
	return mime.TypeByExtension(ext)
}

// AcceptsGzip reports whether an Accept-Encoding header allows gzip (a
// "gzip;q=0" refuses it).
func AcceptsGzip(h string) bool {
	for _, part := range strings.Split(h, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		q := strings.ReplaceAll(strings.TrimSpace(params), " ", "")
		return q != "q=0" && q != "q=0.0" && q != "q=0.00" && q != "q=0.000"
	}
	return false
}

// Serve answers req with name. It returns fs.ErrNotExist, having written
// nothing, when there is no such file, so the caller chooses the answer.
//
// The caller sets Cache-Control (and Content-Type, when the extension's type
// isn't right). Serve sets an ETag of the stored bytes and answers a matching
// If-None-Match with 304.
//   - A plain file goes through http.ServeContent (ranges, HEAD, 304).
//   - A compressed file goes out as stored with Content-Encoding: gzip when the
//     client accepts gzip; otherwise it is decompressed on the fly, under its
//     own ETag (the two are different bytes). Ranges are not offered for a
//     compressed file: the whole file is sent (200), which HTTP allows.
func (f *FS) Serve(w http.ResponseWriter, req *http.Request, name string) error {
	file, gz, err := f.openStored(name)
	if err != nil {
		return err
	}
	defer file.Close()
	fi, err := file.Stat()
	if err != nil {
		return err
	}
	if fi.IsDir() {
		return &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	h := w.Header()
	if h.Get("Content-Type") == "" {
		if ct := contentType(name); ct != "" {
			h.Set("Content-Type", ct)
		} else if gz {
			h.Set("Content-Type", "application/octet-stream")
		}
	}
	tag, _ := f.ETag(name)
	if !gz {
		h.Set("ETag", tag)
		if rs, ok := file.(io.ReadSeeker); ok {
			http.ServeContent(w, req, name, time.Time{}, rs) // streamed from the embed, no copy
			return nil
		}
		b, err := io.ReadAll(file)
		if err != nil {
			return err
		}
		http.ServeContent(w, req, name, time.Time{}, bytes.NewReader(b))
		return nil
	}
	h.Add("Vary", "Accept-Encoding")
	h.Del("Accept-Ranges")
	zipped := AcceptsGzip(req.Header.Get("Accept-Encoding"))
	if !zipped {
		tag = strings.TrimSuffix(tag, `"`) + `-identity"`
	}
	h.Set("ETag", tag)
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		h.Set("Allow", "GET, HEAD")
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return nil
	}
	if noneMatch(req.Header.Get("If-None-Match"), tag) {
		h.Del("Content-Type")
		w.WriteHeader(http.StatusNotModified)
		return nil
	}
	if zipped {
		h.Set("Content-Encoding", "gzip")
		h.Set("Content-Length", strconv.FormatInt(fi.Size(), 10))
		w.WriteHeader(http.StatusOK)
		if req.Method != http.MethodHead {
			_, _ = io.Copy(w, file)
		}
		return nil
	}
	// A client without gzip: unpacked as it is sent. The gzip header is
	// checked before anything is written, so a broken packaged file (a broken
	// build) is a visible 500; one broken further in ends the response short
	// of its Content-Length, which the client reports as a failed load.
	size, err := unzippedSizeOf(file, fi.Size())
	var zr *gzip.Reader
	if err == nil {
		zr, err = gzip.NewReader(file)
	}
	if err != nil {
		http.Error(w, "HOPS couldn't unpack this file from its own program file: "+name, http.StatusInternalServerError)
		return nil
	}
	defer zr.Close()
	h.Set("Content-Length", strconv.FormatInt(size, 10))
	w.WriteHeader(http.StatusOK)
	if req.Method != http.MethodHead {
		_, _ = io.Copy(w, zr)
	}
	return nil
}

// noneMatch reports whether an If-None-Match header matches tag (weak
// comparison, as RFC 9110 asks for If-None-Match).
func noneMatch(header, tag string) bool {
	if header == "" {
		return false
	}
	want := strings.TrimPrefix(tag, "W/")
	for _, t := range strings.Split(header, ",") {
		t = strings.TrimSpace(t)
		if t == "*" || strings.TrimPrefix(t, "W/") == want {
			return true
		}
	}
	return false
}
