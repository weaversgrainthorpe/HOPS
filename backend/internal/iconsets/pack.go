package iconsets

import (
	"bytes"
	"compress/flate"
	"crypto/sha256"
	"fmt"
	"io"
	"strings"
	"sync"
)

// The HOPS icon pack, as frontend/scripts/iconPack.mjs writes it (every number here must agree with
// that file). Little-endian; see iconPack.mjs for the layout.
const (
	packMagic   = "HOPSICN1"
	packVersion = 1
	packHeader  = 84
	packEntry   = 12
	aliasBlock  = 0xFFFF
	flagHidden  = 1
	flagAlias   = 2
	// cacheBlocks bounds the unpacked blocks kept across every set (each at most about 32 KB).
	cacheBlocks = 8
	// maxBlockRaw refuses a block that claims to unpack bigger than the writer ever makes one.
	maxBlockRaw = 1 << 20
)

// pack is one set's pack, read in place from its embedded string.
type pack struct {
	prefix                       string
	data                         string
	width, height, visible       int
	entries, blocks              int
	namesOff, indexOff, tableOff int
	namesEnd                     int
}

type packEntryInfo struct {
	alias              bool
	hidden             bool
	block, off, length int
	target             int
}

// u16 and u32 read little-endian numbers straight from the string (no copy).
func u16(s string, at int) int { return int(s[at]) | int(s[at+1])<<8 }
func u32(s string, at int) int {
	return int(s[at]) | int(s[at+1])<<8 | int(s[at+2])<<16 | int(s[at+3])<<24
}

// openPack reads a pack's header and checks every bound a lookup relies on; with verify, the
// checksum of every byte after it too (Check, and a set's first use). A damaged pack is an error,
// never a panic or a partial set.
func openPack(prefix, data string, verify bool) (*pack, error) {
	damaged := func(why string) error {
		return fmt.Errorf("the %s icon pack is damaged in this build (%s)", prefix, why)
	}
	if len(data) < packHeader || data[:8] != packMagic {
		return nil, damaged("not an icon pack")
	}
	if verify {
		h := sha256.New()
		// Hashed in pieces, so nothing near the pack's size is ever copied.
		for i := 40; i < len(data); i += 64 << 10 {
			_, _ = io.WriteString(h, data[i:min(i+(64<<10), len(data))])
		}
		if !bytes.Equal(h.Sum(nil), []byte(data[8:40])) {
			return nil, damaged("its checksum doesn't match")
		}
	}
	if u32(data, 40) != packVersion {
		return nil, damaged("an unknown pack version")
	}
	p := &pack{
		prefix: prefix, data: data,
		width: u32(data, 44), height: u32(data, 48), visible: u32(data, 52),
		entries: u32(data, 56), blocks: u32(data, 60),
		namesOff: u32(data, 72), indexOff: u32(data, 76), tableOff: u32(data, 80),
	}
	po, pl := u32(data, 64), u32(data, 68)
	if po+pl > len(data) || data[po:po+pl] != prefix {
		return nil, damaged("it holds another set")
	}
	p.namesEnd = p.indexOff
	if p.namesOff > p.indexOff || p.indexOff+p.entries*packEntry != p.tableOff || p.tableOff+p.blocks*12 > len(data) || p.entries == 0 {
		return nil, damaged("its index is out of bounds")
	}
	for b := 0; b < p.blocks; b++ {
		at := p.tableOff + b*12
		off, plen, raw := u32(data, at), u32(data, at+4), u32(data, at+8)
		if off+plen > len(data) || raw > maxBlockRaw {
			return nil, damaged("a block is out of bounds")
		}
	}
	return p, nil
}

func (p *pack) entry(i int) packEntryInfo {
	at := p.indexOff + i*packEntry
	flags := int(p.data[at+5])
	e := packEntryInfo{alias: flags&flagAlias != 0, hidden: flags&flagHidden != 0}
	if e.alias {
		e.target = u32(p.data, at+8)
		return e
	}
	e.block, e.off, e.length = u16(p.data, at+6), u16(p.data, at+8), u16(p.data, at+10)
	return e
}

// name is entry i's name, sliced from the embedded data (no copy). "" when out of bounds.
func (p *pack) name(i int) string {
	if i < 0 || i >= p.entries {
		return ""
	}
	at := p.indexOff + i*packEntry
	o := p.namesOff + u32(p.data, at)
	n := int(p.data[at+4])
	if o+n > p.namesEnd {
		return ""
	}
	return p.data[o : o+n]
}

// find binary-searches the sorted index for name.
func (p *pack) find(name string) (int, bool) {
	lo, hi := 0, p.entries
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		switch c := strings.Compare(p.name(mid), name); {
		case c == 0:
			return mid, true
		case c < 0:
			lo = mid + 1
		default:
			hi = mid
		}
	}
	return 0, false
}

// body is an icon entry's JSON, copied out of its unpacked block.
func (p *pack) body(e packEntryInfo) ([]byte, error) {
	if e.alias {
		return nil, fmt.Errorf("the %s icon pack is damaged in this build (an alias where an icon should be)", p.prefix)
	}
	raw, err := blockCache.get(p, e.block)
	if err != nil {
		return nil, err
	}
	if e.off+e.length > len(raw) {
		return nil, fmt.Errorf("the %s icon pack is damaged in this build (an icon is out of its block)", p.prefix)
	}
	return append([]byte(nil), raw[e.off:e.off+e.length]...), nil
}

// unpack inflates block b.
func (p *pack) unpack(b int) ([]byte, error) {
	if b < 0 || b >= p.blocks {
		return nil, fmt.Errorf("the %s icon pack is damaged in this build (no block %d)", p.prefix, b)
	}
	at := p.tableOff + b*12
	off, plen, rawLen := u32(p.data, at), u32(p.data, at+4), u32(p.data, at+8)
	zr := flate.NewReader(strings.NewReader(p.data[off : off+plen]))
	defer zr.Close()
	raw := make([]byte, 0, rawLen)
	buf := bytes.NewBuffer(raw)
	if _, err := io.Copy(buf, io.LimitReader(zr, int64(rawLen)+1)); err != nil {
		return nil, fmt.Errorf("the %s icon pack is damaged in this build (block %d can't be unpacked: %w)", p.prefix, b, err)
	}
	if buf.Len() != rawLen {
		return nil, fmt.Errorf("the %s icon pack is damaged in this build (block %d is the wrong size)", p.prefix, b)
	}
	return buf.Bytes(), nil
}

// lruBlocks keeps the last cacheBlocks unpacked blocks across every set (the most recently used
// last), so a page of icons from one block unpacks it once, and memory stays bounded.
type lruBlocks struct {
	mu    sync.Mutex
	max   int
	order []blockKey
	raw   map[blockKey][]byte
}

type blockKey struct {
	prefix string
	block  int
}

var blockCache = &lruBlocks{max: cacheBlocks, raw: map[blockKey][]byte{}}

func (c *lruBlocks) get(p *pack, b int) ([]byte, error) {
	k := blockKey{p.prefix, b}
	c.mu.Lock()
	if raw, ok := c.raw[k]; ok {
		c.touch(k)
		c.mu.Unlock()
		return raw, nil
	}
	c.mu.Unlock()
	raw, err := p.unpack(b)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.raw[k]; !ok {
		c.raw[k] = raw
		c.order = append(c.order, k)
		for len(c.order) > c.max {
			delete(c.raw, c.order[0])
			c.order = c.order[1:]
		}
	}
	return raw, nil
}

func (c *lruBlocks) touch(k blockKey) {
	for i, o := range c.order {
		if o == k {
			c.order = append(append(c.order[:i:i], c.order[i+1:]...), k)
			return
		}
	}
}

// size is how many blocks the cache holds (tests).
func (c *lruBlocks) size() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.raw)
}
