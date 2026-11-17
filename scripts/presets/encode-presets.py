#!/usr/bin/env python3
"""Makes the background presets HOPS ships (backend/internal/assets/presets/)
from their originals, as WebP at quality 80, and writes the name map the
server uses (backend/internal/assets/preset_names_gen.go).

    python3 scripts/presets/encode-presets.py

- The photo originals are the JPEGs as they shipped up to HOPS 3.1, one per
  picture, kept in scripts/presets/jpeg-originals/ (outside the Go module, so
  never embedded; the same blobs git already held, so they cost no repo size),
  so the output is the same every time and needs no git history.
- Every preset has a picture of its own (Task 58): the ones that were copies
  of another preset's picture, or whose photo didn't show their name, are
  drawn by scripts/presets/originals.py. ALIASES (a name sent to another
  preset's picture) is kept for the server's map, and is empty.
- Every saved layout keeps its URL (/presets/<name>.jpg): the server finds the
  picture by name through the generated map, whatever its file is called.

Prints each preset's size before and after, and the PSNR of the WebP against
its original (higher is closer; above about 38 dB the difference is hard to
see). Needs Pillow with WebP (python3 -m pip install Pillow).
"""
import io
import math
import os
import sys

try:
    from PIL import Image, ImageChops, ImageStat, features
except ImportError:
    sys.exit("encode-presets: Pillow is needed: python3 -m pip install Pillow")
if not features.check("webp"):
    sys.exit("encode-presets: this Pillow has no WebP support")

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import originals  # noqa: E402

REPO = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
PRESETS = os.path.join(REPO, "backend", "internal", "assets", "presets")
GO_OUT = os.path.join(REPO, "backend", "internal", "assets", "preset_names_gen.go")
ORIGINALS_DIR = os.path.join(os.path.dirname(os.path.abspath(__file__)), "jpeg-originals")
QUALITY = 80

# The 90 presets HOPS has offered since 1.5, plus six drawn in 3.2 so that
# every entry in frontend/src/lib/constants/backgrounds.ts has its own picture.
PRESET_COUNT = 96
# name -> the preset whose picture it is. Empty since Task 58: no two presets
# share a picture.
ALIASES = {}


def jpeg(name):
    with open(os.path.join(ORIGINALS_DIR, name + ".jpg"), "rb") as fh:
        return fh.read()


def psnr(a, b):
    diff = ImageChops.difference(a, b)
    mse = sum(v * v for v in ImageStat.Stat(diff).rms) / 3
    return 99.0 if mse == 0 else 10 * math.log10(255 * 255 / mse)


def looks(img):
    """A small fingerprint for near-identical pictures: a 16x16 difference hash
    (light and dark layout) and the 8x8 colours."""
    g = img.convert("L").resize((17, 16), Image.LANCZOS)
    px = list(g.getdata())
    bits = [px[r * 17 + c] > px[r * 17 + c + 1] for r in range(16) for c in range(16)]
    return bits, list(img.convert("RGB").resize((8, 8), Image.LANCZOS).getdata())


def near(a, b):
    """Near-identical: the same layout (at most 10 of 256 bits differ) and
    nearly the same colours (mean difference under 20 of 255). Gradients with
    the same direction but other colours are not near."""
    d = sum(x != y for x, y in zip(a[0], b[0]))
    c = sum(abs(x - y) for p, q in zip(a[1], b[1]) for x, y in zip(p, q)) / (64 * 3)
    return d <= 10 and c < 20


def main():
    have = sorted(f[:-4] for f in os.listdir(ORIGINALS_DIR) if f.endswith(".jpg"))
    names = sorted(set(have) | set(ALIASES) | set(originals.ORIGINALS))
    if len(names) != PRESET_COUNT:
        sys.exit(f"encode-presets: expected the {PRESET_COUNT} presets, found {len(names)} "
                 f"({len(have)} originals, {len(ALIASES)} aliases, {len(originals.ORIGINALS)} drawn)")
    for a, k in ALIASES.items():
        if k not in have or k in ALIASES:
            sys.exit(f"encode-presets: bad alias {a} -> {k}")
    for n in originals.ORIGINALS:
        if n in have:
            sys.exit(f"encode-presets: {n} is both drawn and a photo original")

    out = {}
    rows = []
    seen = {}
    prints = {}
    for n in names:
        if n in ALIASES:
            rows.append((n, 0, 0, f"same picture as {ALIASES[n]}"))
            continue
        if n in originals.ORIGINALS:
            jpg = b""
            img = originals.ORIGINALS[n]()
            note = "new picture (drawn by originals.py)"
        else:
            jpg = jpeg(n)
            img = Image.open(io.BytesIO(jpg)).convert("RGB")
            note = ""
        buf = io.BytesIO()
        img.save(buf, "WEBP", quality=QUALITY, method=6)
        webp = buf.getvalue()
        back = Image.open(io.BytesIO(webp)).convert("RGB")
        if back.size != img.size:
            sys.exit(f"encode-presets: {n}: the WebP is {back.size}, the original {img.size}")
        if webp in seen:
            sys.exit(f"encode-presets: {n} is the same picture as {seen[webp]}")
        seen[webp] = n
        fp = looks(back)
        for other, ofp in prints.items():
            if near(fp, ofp):
                sys.exit(f"encode-presets: {n} looks the same as {other}")
        prints[n] = fp
        out[n] = webp
        rows.append((n, len(jpg), len(webp), note or f"PSNR {psnr(img, back):.1f} dB"))

    # Stale-data rule: the old files go before the new ones are written.
    for f in os.listdir(PRESETS):
        if f.endswith((".jpg", ".webp")):
            os.remove(os.path.join(PRESETS, f))
    for n, b in out.items():
        with open(os.path.join(PRESETS, n + ".webp"), "wb") as fh:
            fh.write(b)

    lines = [f'\t"{a}": "{k}",' for a, k in sorted(ALIASES.items())]
    with open(GO_OUT, "w") as fh:
        fh.write("// Code generated by scripts/presets/encode-presets.py; DO NOT EDIT.\n\n"
                 "package assets\n\n"
                 "// presetAliases sends a preset that was a byte-identical copy of another\n"
                 "// to the one whose picture is stored.\n"
                 "var presetAliases = map[string]string{" + ("\n" + "\n".join(lines) + "\n" if lines else "") + "}\n")

    before = sum(r[1] for r in rows)
    after = sum(r[2] for r in rows)
    print(f"{'preset':28} {'JPEG':>10} {'WebP':>10}  note")
    for n, b, a, note in rows:
        print(f"{n:28} {b:>10} {a:>10}  {note}")
    print(f"{'total':28} {before:>10} {after:>10}  {len(out)} files for {len(names)} presets")


if __name__ == "__main__":
    main()
