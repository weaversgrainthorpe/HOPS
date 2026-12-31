package discovery

// Reading a file for Sites from a file (phase 3.7c c2b): the file may be as big as the Largest import file setting
// (50 MB by default, 200 MB at most), so it is read lean enough for a Pi Zero (512 MB in all). The upload is read
// once, in pieces, into one copy of its text, never a second; a data: address (a bookmark's ICON="data:image/png;
// base64,…", a picture inside a page) is dropped as it is read, because it is a picture, never a site, and in a
// bookmarks export it is most of the file. While the text is read for addresses, the collector runs more often,
// so the work's leftovers never pile up to another copy of the file. One copy needs the upload's length up front
// (the browser always sends it); a body sent without one (a hand-made chunked request) grows its copy as it is
// read, so for a moment, as it grows, up to about twice its text is held (still within the size limit: the
// caller's http.MaxBytesReader).

import (
	"bufio"
	"encoding/binary"
	"io"
	"runtime/debug"
	"strings"
	"unicode/utf8"
)

// fileReadGCPercent is the collector's target while a file is read (Go's default is 100: leftovers up to the size
// of everything kept, here the whole file, before a collection). A var only so the memory test can look past the
// leftovers; HOPS never changes it.
var fileReadGCPercent = 20

// fileReadPiece is how much of the upload is read at a time.
const fileReadPiece = 64 << 10

// ReadAddresses reads a file's text from r (size: its length when known, else 0 or less) and picks out its
// addresses, as ExtractAddresses. A read error (the upload cut off, or over its limit: the caller's
// http.MaxBytesReader) is returned as it is, and nothing is read.
func ReadAddresses(r io.Reader, size int64) (Extracted, error) {
	text, err := readFileText(r, size)
	if err != nil {
		return Extracted{}, err
	}
	old := debug.SetGCPercent(fileReadGCPercent)
	defer debug.SetGCPercent(old)
	return ExtractAddresses(text), nil
}

// readFileText reads r into one string, a file in UTF-16 as UTF-8 (utf16Text), data: addresses dropped
// (dataURIDropper): made once at size when size is known, else grown as it is read (up to about twice the text while
// it grows).
func readFileText(r io.Reader, size int64) (string, error) {
	var out strings.Builder
	if size > 0 {
		out.Grow(int(size))
	}
	in := bufio.NewReader(r)
	r = in
	if mark, _ := in.Peek(2); string(mark) == "\xff\xfe" { // a read error comes again below
		r = utf16Text{in, binary.LittleEndian}
	} else if string(mark) == "\xfe\xff" {
		r = utf16Text{in, binary.BigEndian}
	}
	d := dataURIDropper{out: &out}
	buf := make([]byte, fileReadPiece)
	for {
		n, err := r.Read(buf)
		d.write(buf[:n])
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
	}
	d.flush()
	text := out.String()
	if size > 0 && len(text) < int(size)/2 {
		// Most of it was pictures: keep only what is left, not the room the whole upload needed.
		text = strings.Clone(text)
	}
	return text, nil
}

// utf16Text reads a file saved by Windows as "Unicode" (UTF-16: it starts with FF FE or FE FF) as the same text in UTF-8.
// A sign it writes in two halves (an emoji), never part of an address, is read as the sign for an unknown one.
type utf16Text struct {
	r     io.Reader
	order binary.ByteOrder
}

func (u utf16Text) Read(p []byte) (n int, err error) {
	for two := make([]byte, 2); n+utf8.UTFMax <= len(p); {
		if _, err := io.ReadFull(u.r, two); err != nil {
			return n, err
		}
		n += utf8.EncodeRune(p[n:], rune(u.order.Uint16(two)))
	}
	return n, nil
}

// dataURIDropper copies text to out without the data: addresses in it. One is "data:" just after a quote, a
// bracket or "=" (ICON="data:…", url(data:…), src=data:…) and then a letter, digit, ";" or ","; it is dropped up
// to its end (the same quote, the closing bracket, or for "=" a space, quote or ">"), and never past the end of
// its line, so a broken one can't swallow the rest of the file. What ends it is kept.
type dataURIDropper struct {
	out *strings.Builder
	// delim: the byte before a possible "data:" (0: none); pending: the bytes of "data:" seen so far after it.
	delim   byte
	pending []byte
	// skipping: inside a data: address, until end (or a line end).
	skipping bool
	end      byte
}

const dataScheme = "data:"

func (d *dataURIDropper) write(p []byte) {
	start := 0 // p[start:i] is still to be copied
	for i := 0; i < len(p); i++ {
		c := p[i]
		if d.skipping {
			if c == '\n' || c == '\r' || c == d.end || (d.end == ' ' && (c == '\t' || c == '"' || c == '\'' || c == '>')) {
				d.skipping = false
				start = i // the end is kept
			} else {
				start = i + 1
			}
			continue
		}
		if d.pending != nil {
			k := len(d.pending)
			switch {
			case k < len(dataScheme) && lower(c) == dataScheme[k]:
				d.pending = append(d.pending, c)
				start = i + 1
				continue
			case k == len(dataScheme) && (isAlnum(c) || c == ';' || c == ','):
				// a data: address: drop it, "data:" included
				d.pending = nil
				d.skipping = true
				start = i + 1
				continue
			}
			// not one: what was held back is copied, and c is looked at again
			d.out.Write(d.pending)
			d.pending = nil
			start = i
		}
		if d.delim != 0 && lower(c) == 'd' {
			d.out.Write(p[start:i])
			d.pending = append(make([]byte, 0, len(dataScheme)), c)
			d.end = closingOf(d.delim)
			d.delim = 0
			start = i + 1
			continue
		}
		d.delim = 0
		if c == '"' || c == '\'' || c == '(' || c == '=' {
			d.delim = c
		}
	}
	if !d.skipping && start < len(p) {
		d.out.Write(p[start:])
	}
}

// flush copies what is held back at the end of the file.
func (d *dataURIDropper) flush() {
	d.out.Write(d.pending)
	d.pending = nil
}

// closingOf is what ends a data: address that follows delim (" " for "=": a space or another end).
func closingOf(delim byte) byte {
	switch delim {
	case '(':
		return ')'
	case '=':
		return ' '
	}
	return delim
}

func lower(c byte) byte {
	if 'A' <= c && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
}

func isAlnum(c byte) bool {
	return ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z') || ('0' <= c && c <= '9')
}
