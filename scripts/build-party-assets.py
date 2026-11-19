#!/usr/bin/env python3
"""Make the party pictures (the edit-mode logo easter egg) from the owner's originals.

Inputs:  design/easter-egg/theme-<n>-<name>/ (local, never committed): each theme's backdrop.png,
         its bunny GIF, its hop GIF and, for the underwater theme, fronds.gif.
Outputs: frontend/static/party/<theme>/ (committed, embedded in the binary, never precached):
           backdrop.webp                      the full-screen scene (max 1920 px wide)
           bunny.webp / bunny-still.webp      the bunny animation and its first frame
           hop.webp / hop-still.webp          the hop animation and its first frame
           extra.webp / extra-still.webp      an extra layer, where the theme has one

Needs Pillow with animated WebP support (python3 -c "from PIL import features;
print(features.check('webp_anim'))"). Repeatable: every output is rewritten from the originals.

Usage: scripts/build-party-assets.py            (from anywhere)
"""

from __future__ import annotations

import collections
import io
import sys
from pathlib import Path

from PIL import Image, ImageChops, features

REPO = Path(__file__).resolve().parent.parent
SRC = REPO / "design" / "easter-egg"
OUT = REPO / "frontend" / "static" / "party"

# theme id -> (source folder, {output name: source file})
THEMES: dict[str, tuple[str, dict[str, str]]] = {
    "disco": ("theme-1-disco", {"bunny": "bunny.gif", "hop": "hop-cone.gif"}),
    "space": ("theme-2-space", {"bunny": "bunny-astronaut.gif", "hop": "hop-aliens.gif"}),
    "underwater": (
        "theme-3-underwater",
        {"bunny": "bunny-diver.gif", "hop": "hop-fish.gif", "extra": "fronds.gif"},
    ),
    "server-room": ("theme-4-server-room", {"bunny": "bunny-technician.gif", "hop": "hop-servers.gif"}),
    "high-seas": ("theme-5-high-seas", {"bunny": "bunny-pirate.gif", "hop": "hop-in-bottle.gif"}),
}

BACKDROP_MAX_WIDTH = 1920
BACKDROP_QUALITY = 80
ANIM_QUALITY = 75
STILL_QUALITY = 80
# The originals run at 20 frames a second (50 ms a frame). Every other frame of those is kept, each
# shown twice as long (10 a second): it halves the size, and the cartoons still move smoothly enough.
# Slower originals (the disco ones at 60 and 120 ms, the server rack) keep every frame.
THIN_BELOW_MS = 55


def _sub_blocks_end(d: bytes, pos: int) -> int:
    """The position just after a run of GIF data sub-blocks (ended by a zero-length block)."""
    while d[pos]:
        pos += d[pos] + 1
    return pos + 1


def frames_of(gif: Path) -> tuple[list[Image.Image], list[int]]:
    """Every frame composed the way a browser shows it, as RGBA, with its duration in ms.

    The GIF is split into single-frame GIFs and composed here, rather than with Pillow's own
    frame-by-frame reader: that reader drops the transparency of frames that carry their own colour
    table (the diver bunny came out on black from its second frame on). Disposal 2 clears the frame's
    area to transparent, as browsers do (they ignore the GIF's background colour).
    """
    d = gif.read_bytes()
    if d[:6] not in (b"GIF87a", b"GIF89a"):
        raise ValueError(f"{gif} is not a GIF")
    width, height = int.from_bytes(d[6:8], "little"), int.from_bytes(d[8:10], "little")
    pos = 13
    if d[10] & 0x80:
        pos += 3 * 2 ** ((d[10] & 7) + 1)
    head = d[:pos]  # header, screen descriptor and global colour table
    canvas = Image.new("RGBA", (width, height), (0, 0, 0, 0))
    frames, durations = [], []
    gce = b""
    while pos < len(d) and d[pos] != 0x3B:
        if d[pos] == 0x21:  # an extension
            end = _sub_blocks_end(d, pos + 2)
            if d[pos + 1] == 0xF9:
                gce = d[pos:end]
            pos = end
        elif d[pos] == 0x2C:  # an image: its descriptor, local colour table and data
            x, y = int.from_bytes(d[pos + 1 : pos + 3], "little"), int.from_bytes(d[pos + 3 : pos + 5], "little")
            packed = d[pos + 9]
            start = pos
            pos += 10
            if packed & 0x80:
                pos += 3 * 2 ** ((packed & 7) + 1)
            pos = _sub_blocks_end(d, pos + 1)  # +1: the LZW minimum code size
            # The frame alone, placed at 0,0 of a screen its own size.
            fw, fh = int.from_bytes(d[start + 5 : start + 7], "little"), int.from_bytes(d[start + 7 : start + 9], "little")
            one_head = head[:6] + fw.to_bytes(2, "little") + fh.to_bytes(2, "little") + head[10:]
            desc = d[start : start + 1] + b"\0\0\0\0" + d[start + 5 : pos]
            with Image.open(io.BytesIO(one_head + gce + desc + b"\x3b")) as one:
                piece = one.convert("RGBA")
            disposal = (gce[3] >> 2) & 7 if gce else 0
            before = canvas.copy() if disposal == 3 else None
            canvas.alpha_composite(piece, (x, y))
            frames.append(canvas.copy())
            delay = int.from_bytes(gce[4:6], "little") * 10 if gce else 100
            durations.append(max(20, delay or 100))
            if disposal == 2:
                canvas.paste((0, 0, 0, 0), (x, y, x + fw, y + fh))
            elif before is not None:
                canvas = before
            gce = b""
        else:
            raise ValueError(f"{gif}: unexpected GIF block 0x{d[pos]:02x} at {pos}")
    if not frames:
        raise ValueError(f"{gif} has no frames")
    return remove_matte(gif, repair_lost_transparency(gif, frames)), durations


def repair_lost_transparency(gif: Path, frames: list[Image.Image]) -> list[Image.Image]:
    """A frame that lost its see-through background gets it back.

    Some originals (the diver bunny) are transparent in their first frame only: every later frame
    paints its background in one solid colour (black) instead, so in a browser the bunny swims in a
    black square. When the first frame is see-through, a later frame that is fully opaque has its
    corner colour keyed out, but only when the first frame never uses that exact colour (so nothing
    of the picture itself can vanish). A repair is printed, never silent.
    """
    if frames[0].getchannel("A").getextrema()[0] != 0:
        return frames  # an opaque original: nothing to repair
    out, repaired = [], 0
    for frame in frames:
        if frame.getchannel("A").getextrema()[0] != 255:
            out.append(frame)
            continue
        key = frame.getpixel((0, 0))[:3]
        if _exact_colour_mask(frames[0], key, opaque_only=True).getbbox() is not None:
            raise ValueError(f"{gif}: a later frame is opaque and its background colour {key} is also in the picture; fix the original")
        alpha = ImageChops.invert(_exact_colour_mask(frame, key))
        fixed = frame.copy()
        fixed.putalpha(alpha)
        out.append(fixed)
        repaired += 1
    if repaired:
        print(f"      (repaired the lost transparency of {repaired} frames of {gif.name})")
    return out


def _exact_colour_mask(img: Image.Image, rgb: tuple[int, int, int], opaque_only: bool = False) -> Image.Image:
    """255 where a pixel is exactly rgb (and, with opaque_only, fully opaque), else 0."""
    r, g, b, a = img.split()
    diff = ImageChops.lighter(
        ImageChops.lighter(r.point(lambda v: 0 if v == rgb[0] else 255), g.point(lambda v: 0 if v == rgb[1] else 255)),
        b.point(lambda v: 0 if v == rgb[2] else 255),
    )
    mask = diff.point(lambda v: 255 if v == 0 else 0)
    if opaque_only:
        mask = ImageChops.multiply(mask, a.point(lambda v: 255 if v == 255 else 0))
    return mask


# The matte: some originals (the technician, the pirate) were cut out with a ring of light grey left
# around their dark outline, which shows as a grey halo on any backdrop. Every sprite gets the same
# clean-up: from the see-through area inwards, opaque pixels that are grey (no colour: channels within
# MATTE_MAX_SPREAD of each other) and light-to-mid (MATTE_MIN..MATTE_MAX) are made see-through, up to
# MATTE_DEPTH pixels deep. The dark outline stops it, and so does pure white fur (above MATTE_MAX), so
# a sprite without a matte loses at most a few grey edge pixels.
MATTE_MIN = 140
MATTE_MAX = 232
MATTE_MAX_SPREAD = 24
MATTE_DEPTH = 14


def _is_matte(p: tuple[int, int, int, int]) -> bool:
    r, g, b, a = p
    lo, hi = min(r, g, b), max(r, g, b)
    return a == 255 and hi - lo <= MATTE_MAX_SPREAD and lo >= MATTE_MIN and hi <= MATTE_MAX


def remove_matte(gif: Path, frames: list[Image.Image]) -> list[Image.Image]:
    """Every frame without the grey matte ring around its outline (see MATTE_*). Said, never silent."""
    out, removed = [], 0
    for frame in frames:
        img = frame.copy()
        px = img.load()
        w, h = img.size
        depth: dict[tuple[int, int], int] = {}
        queue: collections.deque[tuple[int, int]] = collections.deque()

        def visit(x: int, y: int, d: int) -> None:
            if 0 <= x < w and 0 <= y < h and (x, y) not in depth and _is_matte(px[x, y]):
                depth[(x, y)] = d
                queue.append((x, y))

        alpha = img.getchannel("A").load()
        for y in range(h):
            for x in range(w):
                if alpha[x, y] == 0:
                    visit(x + 1, y, 1)
                    visit(x - 1, y, 1)
                    visit(x, y + 1, 1)
                    visit(x, y - 1, 1)
        while queue:
            x, y = queue.popleft()
            d = depth[(x, y)]
            if d < MATTE_DEPTH:
                visit(x + 1, y, d + 1)
                visit(x - 1, y, d + 1)
                visit(x, y + 1, d + 1)
                visit(x, y - 1, d + 1)
        for xy in depth:
            px[xy] = (0, 0, 0, 0)
        removed += len(depth)
        out.append(img)
    if removed:
        print(f"      (cleaned {removed / len(frames):.0f} grey matte pixels a frame from {gif.name})")
    return out


def write_animation(gif: Path, anim: Path, still: Path) -> None:
    frames, durations = frames_of(gif)
    first = frames[0]
    if len(frames) >= 20 and max(durations) < THIN_BELOW_MS:
        frames = frames[::2]
        durations = [a + b for a, b in zip(durations[::2], durations[1::2] + [durations[-1]])]
    if len(frames) > 1:
        frames[0].save(
            anim,
            "WEBP",
            save_all=True,
            append_images=frames[1:],
            duration=durations,
            loop=0,
            quality=ANIM_QUALITY,
            method=6,
            minimize_size=True,
            allow_mixed=True,
        )
    else:
        frames[0].save(anim, "WEBP", quality=ANIM_QUALITY, method=6)
    first.save(still, "WEBP", quality=STILL_QUALITY, method=6)


def write_backdrop(png: Path, out: Path) -> None:
    with Image.open(png) as im:
        img = im.convert("RGB")
        if img.width > BACKDROP_MAX_WIDTH:
            h = round(img.height * BACKDROP_MAX_WIDTH / img.width)
            img = img.resize((BACKDROP_MAX_WIDTH, h), Image.Resampling.LANCZOS)
        img.save(out, "WEBP", quality=BACKDROP_QUALITY, method=6)


def main() -> int:
    if not features.check("webp_anim"):
        print("✗ This Pillow cannot write animated WebP (features.check('webp_anim') is False).", file=sys.stderr)
        return 1
    if not SRC.is_dir():
        print(f"✗ The originals are missing: {SRC} (the owner's local design folder).", file=sys.stderr)
        return 1
    total = 0
    for theme, (folder, parts) in THEMES.items():
        src = SRC / folder
        dest = OUT / theme
        dest.mkdir(parents=True, exist_ok=True)
        need = [src / "backdrop.png", *(src / f for f in parts.values())]
        missing = [str(p) for p in need if not p.is_file()]
        if missing:
            print(f"✗ {theme}: missing {', '.join(missing)}", file=sys.stderr)
            return 1
        write_backdrop(src / "backdrop.png", dest / "backdrop.webp")
        for name, file in parts.items():
            write_animation(src / file, dest / f"{name}.webp", dest / f"{name}-still.webp")
        size = sum(f.stat().st_size for f in dest.glob("*.webp"))
        total += size
        print(f"  {theme:12s} {size / 1024:8.1f} KB")
        for f in sorted(dest.glob("*.webp")):
            print(f"      {f.name:20s} {f.stat().st_size / 1024:8.1f} KB")
    print(f"  {'total':12s} {total / 1024:8.1f} KB")
    return 0


if __name__ == "__main__":
    sys.exit(main())
