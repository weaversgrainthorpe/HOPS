// Command iconminify decides, icon by icon, whether a minified Dashboard Icon
// (svgo's output) may replace the original: both are rendered with
// rsvg-convert at -size px and compared pixel by pixel. An icon whose
// minified copy draws differently beyond a tiny tolerance, fails to render,
// or isn't smaller keeps its original. It runs at build time only
// (scripts/minify-dashboard-icons.sh); nothing here is in the product.
//
//	go run ./tools/iconminify -orig <dir> -min <dir> -out <dir>
//
// Every .svg in -orig is written to -out: the minified copy when it passes,
// the original otherwise. A summary and the kept originals are printed.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// The tolerance: a pixel differs when any of its premultiplied RGBA channels
// moves by more than maxChannel (of 255); an icon differs when more than
// maxDiffPixels of its pixels differ. Path rounding moves anti-aliased edge
// pixels by a few levels; anything a person could see moves more.
const (
	maxChannel    = 24
	maxDiffPixels = 0.002 // 0.2 %: 8 pixels of a 64 × 64 rendering
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "iconminify:", err)
		os.Exit(1)
	}
}

type verdict struct {
	keepOriginal bool
	why          string
	origSize     int
	outSize      int
}

func run() error {
	origDir := flag.String("orig", "", "the original SVGs")
	minDir := flag.String("min", "", "svgo's minified copies, same names")
	outDir := flag.String("out", "", "where the chosen SVGs are written")
	size := flag.Int("size", 64, "render size in px")
	flag.Parse()
	if *origDir == "" || *minDir == "" || *outDir == "" {
		return errors.New("usage: iconminify -orig <dir> -min <dir> -out <dir> [-size 64]")
	}
	if _, err := exec.LookPath("rsvg-convert"); err != nil {
		return fmt.Errorf("rsvg-convert is needed (Debian/Ubuntu: apt install librsvg2-bin): %w", err)
	}
	entries, err := os.ReadDir(*origDir)
	if err != nil {
		return err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".svg") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		return fmt.Errorf("no SVG icons in %s", *origDir)
	}
	verdicts := make([]verdict, len(names))
	errs := make([]error, len(names))
	var wg sync.WaitGroup
	next := make(chan int)
	for w := 0; w < runtime.NumCPU(); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				verdicts[i], errs[i] = decide(filepath.Join(*origDir, names[i]), filepath.Join(*minDir, names[i]), filepath.Join(*outDir, names[i]), *size)
			}
		}()
	}
	for i := range names {
		next <- i
	}
	close(next)
	wg.Wait()

	var kept []string
	var before, after int
	for i, v := range verdicts {
		if errs[i] != nil {
			return fmt.Errorf("%s: %w", names[i], errs[i])
		}
		before += v.origSize
		after += v.outSize
		if v.keepOriginal {
			kept = append(kept, names[i]+": "+v.why)
		}
	}
	fmt.Printf("iconminify: %d icons, %d minified, %d kept as they were; %d -> %d bytes\n", len(names), len(names)-len(kept), len(kept), before, after)
	for _, k := range kept {
		fmt.Println("  kept:", k)
	}
	return nil
}

func decide(orig, min, out string, size int) (verdict, error) {
	ob, err := os.ReadFile(orig) // #nosec G304 -- a shipped icon's path
	if err != nil {
		return verdict{}, err
	}
	v := verdict{keepOriginal: true, origSize: len(ob), outSize: len(ob)}
	write := func(b []byte) (verdict, error) {
		v.outSize = len(b)
		return v, os.WriteFile(out, b, 0o644) // #nosec G306 -- a checked-in source file
	}
	mb, err := os.ReadFile(min) // #nosec G304 -- svgo's copy of it
	if err != nil {
		v.why = "svgo wrote no copy"
		return write(ob)
	}
	if len(mb) >= len(ob) {
		v.why = "not smaller minified"
		return write(ob)
	}
	oi, err := render(ob, size)
	if err != nil {
		v.why = "the original doesn't render here, so the copy can't be checked"
		return write(ob)
	}
	mi, err := render(mb, size)
	if err != nil {
		v.why = "the minified copy doesn't render"
		return write(ob)
	}
	if n, ok := differs(oi, mi); ok {
		v.why = strconv.Itoa(n) + " pixels differ at " + strconv.Itoa(size) + " px"
		return write(ob)
	}
	v.keepOriginal = false
	return write(mb)
}

// illustratorNS is an Adobe Illustrator namespace written as a relative
// address ("ns_sfw;"), which librsvg refuses; browsers ignore it (as in
// tools/iconlooks).
var illustratorNS = regexp.MustCompile(`"ns_([a-z_]+);"`)

func render(svg []byte, size int) (*image.NRGBA, error) {
	svg = illustratorNS.ReplaceAll(svg, []byte(`"urn:x-illustrator:$1"`))
	s := strconv.Itoa(size)
	cmd := exec.Command("rsvg-convert", "-w", s, "-h", s, "-a", "-f", "png") // #nosec G204 -- fixed arguments
	cmd.Stdin = bytes.NewReader(svg)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	b, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	bounds := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	for y := 0; y < bounds.Dy(); y++ {
		for x := 0; x < bounds.Dx(); x++ {
			out.Set(x, y, img.At(bounds.Min.X+x, bounds.Min.Y+y))
		}
	}
	return out, nil
}

// differs counts the pixels that moved by more than maxChannel and reports
// whether there are too many (or the two sizes differ).
func differs(a, b *image.NRGBA) (int, bool) {
	if a.Rect != b.Rect {
		return a.Rect.Dx() * a.Rect.Dy(), true
	}
	n := 0
	for i := 0; i < len(a.Pix); i += 4 {
		aa, ba := int(a.Pix[i+3]), int(b.Pix[i+3])
		far := abs(aa-ba) > maxChannel
		for c := 0; c < 3 && !far; c++ {
			// premultiplied, so a colour change under a transparent pixel doesn't count
			if abs(int(a.Pix[i+c])*aa/255-int(b.Pix[i+c])*ba/255) > maxChannel {
				far = true
			}
		}
		if far {
			n++
		}
	}
	return n, float64(n) > maxDiffPixels*float64(len(a.Pix)/4)
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
