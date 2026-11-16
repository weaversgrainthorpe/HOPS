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

// Open opens name; a compressed file reads as its decompressed contents.
func (f *FS) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) || strings.HasSuffix(name, gzExt) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	file, err := f.base.Open(name)
	if err == nil {
		fi, serr := file.Stat()
		if serr == nil && fi.IsDir() {
			return &dirFile{File: file, fsys: f, name: name}, nil
		}
		return file, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	data, gz, err := f.Stored(name)
	if err != nil {
		return nil, err
	}
	if !gz { // appeared between the two looks; never happens with an embed
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: err}
	}
	gi, err := fs.Stat(f.base, name+gzExt)
	if err != nil {
		return nil, err
	}
	return &gzFile{zr: zr, info: gzInfo{name: path.Base(name), size: unzippedSize(data), base: gi}}, nil
}

// Stat describes name as a reader sees it (a compressed file's size is its
// decompressed size).
func (f *FS) Stat(name string) (fs.FileInfo, error) {
	file, err := f.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return file.Stat()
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

// unzippedSize is the decompressed size gzip records in its last 4 bytes
// (modulo 4 GiB; packaged files are far smaller).
func unzippedSize(gz []byte) int64 {
	if len(gz) < 4 {
		return 0
	}
	return int64(binary.LittleEndian.Uint32(gz[len(gz)-4:]))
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
	info gzInfo
}

func (g *gzFile) Stat() (fs.FileInfo, error) { return g.info, nil }
func (g *gzFile) Read(p []byte) (int, error) { return g.zr.Read(p) }
func (g *gzFile) Close() error               { return g.zr.Close() }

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

// ETag is a strong validator of name's stored bytes, worked out once.
func (f *FS) ETag(name string) (string, bool) {
	if v, ok := f.etags.Load(name); ok {
		return v.(string), true
	}
	data, _, err := f.Stored(name)
	if err != nil {
		return "", false
	}
	sum := sha256.Sum256(data)
	tag := `"` + hex.EncodeToString(sum[:12]) + `"`
	f.etags.Store(name, tag)
	return tag, true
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
	data, gz, err := f.Stored(name)
	if err != nil {
		return err
	}
	h := w.Header()
	if h.Get("Content-Type") == "" {
		if ct := mime.TypeByExtension(path.Ext(name)); ct != "" {
			h.Set("Content-Type", ct)
		}
	}
	tag, _ := f.ETag(name)
	if !gz {
		h.Set("ETag", tag)
		http.ServeContent(w, req, name, time.Time{}, bytes.NewReader(data))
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
		h.Set("Content-Length", strconv.Itoa(len(data)))
		w.WriteHeader(http.StatusOK)
		if req.Method != http.MethodHead {
			_, _ = w.Write(data)
		}
		return nil
	}
	plain, err := gunzip(data)
	if err != nil {
		// A packaged file that doesn't decompress is a broken build: say so.
		http.Error(w, "HOPS couldn't unpack this file from its own program file: "+name, http.StatusInternalServerError)
		return nil
	}
	h.Set("Content-Length", strconv.Itoa(len(plain)))
	w.WriteHeader(http.StatusOK)
	if req.Method != http.MethodHead {
		_, _ = w.Write(plain)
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
