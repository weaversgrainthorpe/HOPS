"""Original background pictures drawn by code (no photo, no outside source,
no text, no logo, no brand), for presets that never had a picture of their
own or whose photo didn't show their name. Imported by
scripts/presets/encode-presets.py; the same code always draws the same picture.
Needs Pillow (python3 -m pip install Pillow)."""
import math
import random

from PIL import Image, ImageChops, ImageDraw, ImageFilter

W, H = 1920, 1280


def _add(img, grain):
    """Adds fine grain (values around 124) so smooth gradients don't band
    after compression: img + grain - 124, clipped."""
    return ImageChops.add(img, grain, scale=1.0, offset=-124)


def _glow(size, centre, radius, colour, strength):
    """A soft radial glow (colour, alpha falling off from centre)."""
    layer = Image.new("RGBA", size, colour + (0,))
    mask = Image.new("L", size, 0)
    d = ImageDraw.Draw(mask)
    cx, cy = centre
    steps = 60
    for i in range(steps, 0, -1):
        r = radius * i / steps
        a = int(255 * strength * (1 - i / steps) ** 1.6)
        d.ellipse((cx - r, cy - r, cx + r, cy + r), fill=a)
    layer.putalpha(mask.filter(ImageFilter.GaussianBlur(radius / 12)))
    return layer


def orange_glow():
    """Orange glow: warm orange and amber light glowing out of a deep dark red."""
    base = Image.new("RGB", (W, H))
    d = ImageDraw.Draw(base)
    for y in range(H):  # deep plum-brown at the top to near black at the bottom
        t = y / H
        d.line([(0, y), (W, y)], fill=(int(46 - 30 * t), int(12 - 8 * t), int(18 - 10 * t)))
    img = base.convert("RGBA")
    img.alpha_composite(_glow((W, H), (W * 0.62, H * 0.58), 1250, (255, 92, 18), 0.95))
    img.alpha_composite(_glow((W, H), (W * 0.70, H * 0.66), 620, (255, 170, 60), 0.85))
    img.alpha_composite(_glow((W, H), (W * 0.18, H * 0.20), 700, (220, 50, 40), 0.35))
    return _add(img.convert("RGB"), _grain(5, 1))


def _grain(amount, seed):
    rnd = random.Random(seed)
    g = Image.new("L", (W, H))
    g.putdata([124 + rnd.randint(-amount, amount) for _ in range(W * H)])
    return g.convert("RGB")


def raspberry_pi():
    """Raspberry Pi cluster: a stack of small green single-board computers on
    brass standoffs, network cables and status lights, drawn flat on a dark
    workbench."""
    rnd = random.Random(31415)
    img = Image.new("RGBA", (W, H))
    d = ImageDraw.Draw(img)
    for y in range(H):
        t = y / H
        d.line([(0, y), (W, y)], fill=(int(18 + 10 * t), int(22 + 12 * t), int(30 + 10 * t), 255))
    img.alpha_composite(_glow((W, H), (W * 0.5, H * 0.48), 1100, (60, 110, 170), 0.35))

    board_w, board_h = 980, 120
    x0 = (W - board_w) // 2 - 60
    tops = [300, 470, 640, 810]
    shadow = Image.new("RGBA", (W, H), (0, 0, 0, 0))
    sd = ImageDraw.Draw(shadow)
    for top in tops:
        sd.rounded_rectangle((x0 + 18, top + 26, x0 + board_w + 18, top + board_h + 26), 14, fill=(0, 0, 0, 150))
    img.alpha_composite(shadow.filter(ImageFilter.GaussianBlur(14)))

    lights = Image.new("RGBA", (W, H), (0, 0, 0, 0))
    ld = ImageDraw.Draw(lights)
    d = ImageDraw.Draw(img)
    for n, top in enumerate(tops):
        # standoffs between this board and the next
        for sx in (x0 + 40, x0 + board_w - 40):
            d.rectangle((sx - 9, top + board_h, sx + 9, top + board_h + 50), fill=(186, 150, 72, 255))
            d.rectangle((sx - 9, top + board_h, sx - 3, top + board_h + 50), fill=(222, 190, 110, 255))
        # the board
        d.rounded_rectangle((x0, top, x0 + board_w, top + board_h), 14, fill=(22, 112, 64, 255), outline=(14, 80, 44, 255), width=4)
        for k in range(26):  # traces
            ty = top + 14 + k * 4
            if ty > top + board_h - 14:
                break
            tx = x0 + 300 + rnd.randint(0, 120)
            d.line([(tx, ty), (tx + rnd.randint(60, 260), ty)], fill=(40, 140, 84, 255), width=1)
        # mounting holes
        for hx in (x0 + 40, x0 + board_w - 40):
            d.ellipse((hx - 11, top + board_h // 2 - 11, hx + 11, top + board_h // 2 + 11), fill=(196, 168, 96, 255))
            d.ellipse((hx - 6, top + board_h // 2 - 6, hx + 6, top + board_h // 2 + 6), fill=(20, 26, 34, 255))
        # processor, memory, GPIO header
        d.rounded_rectangle((x0 + 120, top + 24, x0 + 230, top + 96), 6, fill=(150, 156, 164, 255), outline=(110, 116, 124, 255), width=3)
        d.rectangle((x0 + 132, top + 36, x0 + 218, top + 84), fill=(176, 182, 190, 255))
        d.rectangle((x0 + 260, top + 34, x0 + 330, top + 86), fill=(28, 30, 34, 255))
        for p in range(20):
            px = x0 + 360 + p * 22
            d.rectangle((px, top + 14, px + 14, top + 28), fill=(30, 30, 34, 255))
            d.rectangle((px + 4, top + 18, px + 10, top + 24), fill=(214, 180, 90, 255))
        # ports on the right edge: USB pair and Ethernet
        d.rectangle((x0 + board_w - 250, top + 18, x0 + board_w - 170, top + 102), fill=(190, 196, 204, 255), outline=(140, 146, 154, 255), width=3)
        d.rectangle((x0 + board_w - 236, top + 34, x0 + board_w - 184, top + 52), fill=(30, 60, 140, 255))
        d.rectangle((x0 + board_w - 236, top + 66, x0 + board_w - 184, top + 84), fill=(30, 60, 140, 255))
        d.rectangle((x0 + board_w - 150, top + 18, x0 + board_w - 70, top + 102), fill=(196, 202, 210, 255), outline=(140, 146, 154, 255), width=3)
        d.rectangle((x0 + board_w - 138, top + 40, x0 + board_w - 82, top + 92), fill=(26, 28, 32, 255))
        # an Ethernet cable from each board, curving off to the right
        cable = [(x0 + board_w - 110, top + 66)]
        for s in range(1, 41):
            t = s / 40
            cable.append((x0 + board_w - 110 + t * 760, top + 66 + math.sin(t * math.pi) * (40 + n * 18) + t * (380 - n * 120)))
        colour = [(60, 140, 230), (240, 200, 60), (60, 140, 230), (230, 80, 90)][n]
        d.line(cable, fill=colour + (255,), width=16, joint="curve")
        d.line([(x, y - 4) for x, y in cable], fill=tuple(min(255, c + 60) for c in colour) + (255,), width=4, joint="curve")
        # status lights: red power, green activity
        for (lx, col) in ((x0 + 70, (255, 60, 60)), (x0 + 96, (90, 255, 120))):
            ld.ellipse((lx - 22, top + 18 - 22, lx + 22, top + 18 + 22), fill=col + (110,))
            d.ellipse((lx - 6, top + 12, lx + 6, top + 24), fill=col + (255,))
    img.alpha_composite(lights.filter(ImageFilter.GaussianBlur(10)))
    return _add(img.convert("RGB"), _grain(4, 2))


# --- Task 58 pictures -------------------------------------------------------
# Drawn at twice the size (K) in 1920 x 1280 coordinates and scaled down, so
# edges are smooth. Every picture is original: shapes and colours only, no
# outside source, no text, no logo, no brand.

K = 2


class _Pen:
    """ImageDraw in 1920 x 1280 coordinates on a K-times larger image."""

    def __init__(self, img):
        self.img = img
        self.d = ImageDraw.Draw(img)

    @staticmethod
    def _xy(xy):
        if xy and isinstance(xy[0], (tuple, list)):
            return [(x * K, y * K) for x, y in xy]
        return [v * K for v in xy]

    def __getattr__(self, name):
        fn = getattr(self.d, name)

        def call(xy, *a, **kw):
            for k in ("width", "radius"):
                if k in kw:
                    kw[k] = max(1, int(round(kw[k] * K)))
            return fn(self._xy(xy), *a, **kw)
        return call


def _canvas(top, bottom):
    """A K-size RGBA picture with a vertical gradient from top to bottom."""
    img = Image.new("RGBA", (W * K, H * K))
    d = ImageDraw.Draw(img)
    for y in range(H * K):
        t = y / (H * K)
        d.line([(0, y), (W * K, y)], fill=tuple(int(a + (b - a) * t) for a, b in zip(top, bottom)) + (255,))
    return img


def _kglow(img, centre, radius, colour, strength):
    """_glow in 1920 x 1280 coordinates on a K-size picture."""
    img.alpha_composite(_glow(img.size, (centre[0] * K, centre[1] * K), radius * K, colour, strength))


def _layer(img):
    return Image.new("RGBA", img.size, (0, 0, 0, 0))


def _blurred(img, layer, r):
    img.alpha_composite(layer.filter(ImageFilter.GaussianBlur(r * K)))


def _done(img, seed, grain=4):
    out = img.convert("RGB").resize((W, H), Image.LANCZOS)
    return _add(out, _grain(grain, seed))


def _mix(a, b, t):
    return tuple(int(x + (y - x) * t) for x, y in zip(a, b))


def _shade(c, f):
    return tuple(max(0, min(255, int(v * f))) for v in c)


def voice_assistant():
    """Voice assistant: a modern round smart speaker covered in soft grey
    fabric, a gentle cyan light ring at its base, on a calm dark table."""
    img = _canvas((24, 30, 40), (12, 14, 20))
    _kglow(img, (960, 520), 1100, (50, 70, 110), 0.55)
    p = _Pen(img)
    # the table: a slightly lighter band with a soft horizon
    table = _layer(img)
    tp = _Pen(table)
    for y in range(820, H):
        t = (y - 820) / (H - 820)
        tp.line([(0, y), (W, y)], fill=_mix((44, 48, 58), (20, 22, 28), t) + (255,), width=1.2)
    img.alpha_composite(table)
    cx, cy, r = 960, 600, 330
    base = int(cy + 0.80 * r)  # the sphere is cut flat here
    # shadow under the speaker
    sh = _layer(img)
    _Pen(sh).ellipse((cx - 360, base - 36, cx + 360, base + 50), fill=(0, 0, 0, 210))
    _blurred(img, sh, 24)
    # light ring glow spilling onto the table
    ring = _layer(img)
    _Pen(ring).ellipse((cx - 430, base - 60, cx + 430, base + 80), fill=(60, 200, 255, 110))
    _blurred(img, ring, 55)
    # body: a sphere with a flat base, lit from the upper left
    body = Image.new("L", img.size, 0)
    bp = _Pen(body)
    bp.ellipse((cx - r, cy - r, cx + r, cy + r), fill=255)
    bp.rectangle((0, base, W, H), fill=0)
    shade = Image.new("RGBA", img.size, (58, 62, 72, 255))
    shade.alpha_composite(_glow(img.size, ((cx - 120) * K, (cy - 140) * K), 520 * K, (176, 180, 188), 0.95))
    # the fabric: a fine regular weave of light and dark dots
    weave = ImageDraw.Draw(shade)
    for y in range((cy - r) * K, base * K, 6):
        off = 0 if (y // 6) % 2 else 3
        for x in range((cx - r) * K + off, (cx + r) * K, 6):
            weave.point((x, y), fill=(30, 32, 38, 150))
            weave.point((x + 1, y + 1), fill=(210, 212, 218, 60))
    shade = shade.filter(ImageFilter.GaussianBlur(0.7))
    edge = _layer(img)
    ep = _Pen(edge)
    ep.ellipse((cx - r, cy - r, cx + r, cy + r), outline=(0, 0, 0, 150), width=60)
    shade.alpha_composite(edge.filter(ImageFilter.GaussianBlur(30 * K)))
    img.paste(shade, (0, 0), body)
    # the light ring: a thin bright band just above the base
    hw = int((r * r - (base - cy - 14) ** 2) ** 0.5)
    glow = _layer(img)
    _Pen(glow).ellipse((cx - hw, base - 34, cx + hw, base + 6), outline=(90, 220, 255, 230), width=18)
    _blurred(img, glow, 12)
    band = _layer(img)
    _Pen(band).ellipse((cx - hw + 6, base - 30, cx + hw - 6, base + 2), outline=(170, 240, 255, 255), width=6)
    band.paste((0, 0, 0, 0), (0, 0, W * K, (base - 16) * K))
    img.alpha_composite(band)
    return _done(img, 58)


def _cloud(pen, cx, cy, s, fill, grow=0):
    """A soft cloud of overlapping circles, about 2*s wide, centred on cx, cy;
    grow widens every part by that much (for a rim)."""
    parts = [(-0.55, 0.12, 0.42), (-0.12, -0.22, 0.58), (0.42, -0.02, 0.48), (0.78, 0.22, 0.30), (-0.88, 0.30, 0.26)]
    for dx, dy, r in parts:
        x, y, rr = cx + dx * s, cy + dy * s, r * s + grow
        pen.ellipse((x - rr, y - rr, x + rr, y + rr), fill=fill)
    pen.rounded_rectangle((cx - 1.1 * s - grow, cy + 0.05 * s - grow, cx + 1.06 * s + grow, cy + 0.52 * s + grow),
                          radius=0.24 * s + grow, fill=fill)


def _cloud_mask(img, cx, cy, s):
    m = Image.new("L", img.size, 0)
    _cloud(_Pen(m), cx, cy, s, 255)
    return m


def _server_box(pen, x, y, w, h, body, led):
    pen.rounded_rectangle((x, y, x + w, y + h), radius=10, fill=body + (255,), outline=_shade(body, 1.35) + (255,), width=3)
    for i in range(3):
        yy = y + 18 + i * (h - 30) / 3
        pen.rounded_rectangle((x + 16, yy, x + w - 16, yy + (h - 30) / 3 - 10), radius=5, fill=_shade(body, 0.7) + (255,))
        pen.ellipse((x + w - 40, yy + 8, x + w - 28, yy + 20), fill=led + (255,))


def cloud_services():
    """Cloud services: a glowing cloud above three servers, joined by lines of
    light carrying data up and down, on deep navy."""
    img = _canvas((10, 18, 40), (6, 10, 22))
    _kglow(img, (960, 430), 1000, (40, 90, 200), 0.6)
    _kglow(img, (960, 420), 520, (90, 170, 255), 0.45)
    # the cloud: a soft glow, a filled body and a bright rim
    g = _layer(img)
    _cloud(_Pen(g), 960, 430, 380, (120, 200, 255, 140), grow=20)
    _blurred(img, g, 40)
    body = Image.new("RGBA", img.size)
    bd = ImageDraw.Draw(body)
    for y in range(H * K):
        bd.line([(0, y), (W * K, y)], fill=_mix((200, 232, 255), (70, 130, 220), min(1, max(0, (y / K - 180) / 420))) + (255,))
    img.paste(body, (0, 0), _cloud_mask(img, 960, 430, 380))
    # servers below, each joined to the cloud
    p = _Pen(img)
    lines = _layer(img)
    lp = _Pen(lines)
    xs = [520, 960, 1400]
    for x in xs:
        lp.line([(x, 640), (x, 870)], fill=(120, 210, 255, 255), width=5)
        for k in range(4):
            yy = 680 + k * 50
            lp.ellipse((x - 9, yy - 9, x + 9, yy + 9), fill=(200, 240, 255, 255))
    _blurred(img, lines, 8)
    img.alpha_composite(lines)
    for x in xs:
        _server_box(p, x - 150, 880, 300, 220, (34, 46, 76), (90, 230, 160))
    return _done(img, 59)


def _cylinder(pen, cx, top, w, h, side, cap, rim):
    """A database drum: a cylinder seen slightly from above."""
    eh = w * 0.28
    pen.rectangle((cx - w / 2, top + eh / 2, cx + w / 2, top + h), fill=side + (255,))
    pen.ellipse((cx - w / 2, top + h - eh / 2, cx + w / 2, top + h + eh / 2), fill=side + (255,))
    pen.ellipse((cx - w / 2, top, cx + w / 2, top + eh), fill=cap + (255,), outline=rim + (255,), width=4)


def cloud_storage():
    """Cloud storage: a cloud holding a stack of storage drums, with arrows of
    light for upload and download, in teal and violet."""
    img = _canvas((22, 12, 40), (8, 18, 30))
    _kglow(img, (700, 520), 900, (110, 60, 200), 0.5)
    _kglow(img, (1250, 760), 800, (20, 160, 160), 0.45)
    # the cloud: a glowing rim around a dark glassy inside
    g = _layer(img)
    _cloud(_Pen(g), 960, 540, 520, (120, 240, 230, 255), grow=14)
    _blurred(img, g, 22)
    rim = _layer(img)
    rp = _Pen(rim)
    _cloud(rp, 960, 540, 520, (170, 250, 240, 255), grow=6)
    _cloud(rp, 960, 540, 520, (26, 30, 58, 255))
    img.alpha_composite(rim)
    _kglow(img, (960, 560), 420, (60, 160, 200), 0.35)
    p = _Pen(img)
    # three drums
    for i in range(3):
        _cylinder(p, 960, 420 + i * 120, 330, 110, (30, 120, 130), (70, 200, 200), (150, 240, 230))
        p.ellipse((1084, 490 + i * 120, 1100, 506 + i * 120), fill=(160, 255, 200, 255))
    # upload and download arrows
    a = _layer(img)
    ap = _Pen(a)
    for x, up in ((560, True), (1360, False)):
        ap.line([(x, 500), (x, 740)], fill=(200, 160, 255, 255), width=14)
        tip = 460 if up else 780
        back = 530 if up else 710
        ap.polygon([(x, tip), (x - 46, back), (x + 46, back)], fill=(200, 160, 255, 255))
    _blurred(img, a, 10)
    img.alpha_composite(a)
    return _done(img, 60)


CONTAINER_COLOURS = [(178, 52, 44), (36, 92, 160), (214, 140, 40), (48, 120, 92), (120, 124, 132), (150, 60, 110),
                     (200, 196, 186), (30, 140, 170)]


def _container_side(pen, x, y, w, h, c, rib=14):
    """A shipping container's long side: a coloured box with ribs and rails."""
    pen.rectangle((x, y, x + w, y + h), fill=c + (255,))
    light, dark = _shade(c, 1.18), _shade(c, 0.72)
    xx = x + 10
    while xx < x + w - 10:
        pen.rectangle((xx, y + 8, xx + rib * 0.45, y + h - 8), fill=light + (255,))
        pen.rectangle((xx + rib * 0.45, y + 8, xx + rib * 0.6, y + h - 8), fill=dark + (255,))
        xx += rib
    pen.rectangle((x, y, x + w, y + 8), fill=_shade(c, 0.55) + (255,))
    pen.rectangle((x, y + h - 8, x + w, y + h), fill=_shade(c, 0.5) + (255,))
    pen.rectangle((x, y, x + 10, y + h), fill=_shade(c, 0.6) + (255,))
    pen.rectangle((x + w - 10, y, x + w, y + h), fill=_shade(c, 0.6) + (255,))


def _container_end(pen, x, y, w, h, c):
    """A container's door end: two doors with four locking bars."""
    pen.rectangle((x, y, x + w, y + h), fill=c + (255,), outline=_shade(c, 0.55) + (255,), width=max(2, w * 0.04))
    pen.line([(x + w / 2, y + 6), (x + w / 2, y + h - 6)], fill=_shade(c, 0.5) + (255,), width=max(2, w * 0.02))
    for k in (0.16, 0.38, 0.62, 0.84):
        bx = x + w * k
        pen.line([(bx, y + h * 0.08), (bx, y + h * 0.92)], fill=(205, 205, 200, 255), width=max(2, w * 0.022))
        pen.rectangle((bx - w * 0.03, y + h * 0.45, bx + w * 0.03, y + h * 0.55), fill=(170, 170, 165, 255))


def container_stack():
    """Container stack: a wall of shipping container door ends, stacked five
    high in many colours, under a clear evening sky."""
    rnd = random.Random(5803)
    img = _canvas((40, 70, 120), (230, 160, 110))
    _kglow(img, (1500, 1000), 900, (255, 190, 120), 0.6)
    p = _Pen(img)
    cw, ch = 300, 150
    for col in range(-1, 8):
        rows = 5 + (col % 3 == 1) - (col % 4 == 0)
        x = 30 + col * (cw + 14) - 120
        for r in range(rows):
            y = H - 40 - (r + 1) * (ch + 6)
            c = rnd.choice(CONTAINER_COLOURS)
            _container_end(p, x, y, cw, ch, _shade(c, 0.8 + 0.08 * r))
    p.rectangle((0, H - 40, W, H), fill=(40, 40, 44, 255))
    return _done(img, 61)


def _container_box(pen, x, y, w, h, d, c):
    """A shipping container drawn in oblique view: its long side (w x h) with
    ribs, its door end (depth d) on the right with locking bars, the roof on
    top, and grey corner castings at every corner."""
    side, end, roof = c, _shade(c, 0.72), _shade(c, 1.15)
    dx, dy = d * 0.55, -d * 0.4
    # roof
    pen.polygon([(x, y), (x + w, y), (x + w + dx, y + dy), (x + dx, y + dy)], fill=roof + (255,))
    # long side with vertical ribs
    pen.rectangle((x, y, x + w, y + h), fill=side + (255,))
    rib = max(10, w / 28)
    xx = x + rib * 0.6
    while xx < x + w - rib * 0.5:
        pen.rectangle((xx, y + h * 0.06, xx + rib * 0.42, y + h * 0.94), fill=_shade(c, 1.22) + (255,))
        pen.rectangle((xx + rib * 0.42, y + h * 0.06, xx + rib * 0.58, y + h * 0.94), fill=_shade(c, 0.6) + (255,))
        xx += rib
    pen.rectangle((x, y, x + w, y + h * 0.06), fill=_shade(c, 0.55) + (255,))
    pen.rectangle((x, y + h * 0.94, x + w, y + h), fill=_shade(c, 0.45) + (255,))
    # door end, with two doors and four locking bars
    pen.polygon([(x + w, y), (x + w + dx, y + dy), (x + w + dx, y + h + dy), (x + w, y + h)], fill=end + (255,))
    for k in (0.2, 0.4, 0.6, 0.8):
        bx = x + w + dx * k
        pen.line([(bx, y + dy * k + h * 0.08), (bx, y + dy * k + h * 0.92)], fill=(200, 200, 196, 255), width=max(2, d * 0.025))
    pen.line([(x + w + dx * 0.5, y + dy * 0.5 + 4), (x + w + dx * 0.5, y + dy * 0.5 + h - 4)], fill=_shade(c, 0.4) + (255,), width=max(2, d * 0.02))
    # corner castings
    cs = max(8, h * 0.09)
    for cx, cy in ((x, y), (x + w, y), (x, y + h), (x + w, y + h), (x + w + dx, y + dy), (x + w + dx, y + h + dy)):
        pen.rectangle((cx - cs / 2, cy - cs / 2, cx + cs / 2, cy + cs / 2), fill=(150, 150, 146, 255), outline=(90, 90, 88, 255), width=2)


def red_containers():
    """Red containers: a stack of red shipping containers in a port, seen
    from the side with their door ends, ribs and corner castings, a crane
    and a blue sky behind."""
    img = _canvas((52, 110, 190), (170, 205, 230))
    p = _Pen(img)
    # a crane far behind
    for x in (1500, 1640):
        p.rectangle((x, 160, x + 22, 760), fill=(140, 150, 166, 255))
    p.rectangle((1180, 150, 1900, 190), fill=(140, 150, 166, 255))
    p.line([(1400, 190), (1400, 420)], fill=(110, 118, 130, 255), width=4)
    # the quay
    p.rectangle((0, 1120, W, H), fill=(96, 96, 100, 255))
    reds = [(178, 44, 38), (160, 36, 34), (196, 60, 46), (150, 42, 40), (186, 52, 42)]
    cw, ch, d = 760, 230, 300
    # three tiers, back to front so the nearer ones overlap
    layout = [(-260, 1120, 3), (560, 1120, 4), (1360, 1120, 2)]
    k = 0
    for x0, base, tiers in layout:
        for t in range(tiers):
            y = base - (t + 1) * (ch + 6)
            _container_box(p, x0, y, cw, ch, d, reds[k % len(reds)])
            k += 1
    return _done(img, 62)


def _container_rows(pen, rnd, y0, rows, depth, cw, ch, x_from, x_to, scale):
    for r in range(rows):
        y = y0 - r * ch * scale
        x = x_from + rnd.randint(0, 40)
        while x < x_to:
            w = (cw if rnd.random() < 0.6 else cw / 2) * scale
            if rnd.random() < 0.9:
                c = _shade(rnd.choice(CONTAINER_COLOURS), 0.6 + 0.4 * depth)
                _container_side(pen, x, y - ch * scale, w - 4, ch * scale - 3, c, rib=max(6, 14 * scale))
            x += w


def container_yard():
    """Container yard: long rows of stacked containers in a port at dusk, a
    gantry crane over them and lights coming on."""
    rnd = random.Random(5804)
    img = _canvas((32, 36, 70), (236, 140, 90))
    _kglow(img, (1300, 760), 700, (255, 180, 110), 0.7)
    p = _Pen(img)
    p.rectangle((0, 760, W, H), fill=(50, 46, 52, 255))
    # three rows, far to near
    _container_rows(p, rnd, 800, 3, 0.25, 220, 70, -40, W + 40, 0.7)
    _container_rows(p, rnd, 960, 4, 0.55, 240, 80, -60, W + 60, 0.95)
    # a gantry crane over the middle rows
    crane = (40, 44, 56, 255)
    for x in (560, 1180):
        p.rectangle((x, 300, x + 28, 960), fill=crane)
    p.rectangle((520, 280, 1260, 330), fill=crane)
    p.rectangle((880, 330, 960, 380), fill=crane)
    p.line([(920, 380), (920, 640)], fill=(30, 30, 36, 255), width=5)
    # lights on the crane
    lt = _layer(img)
    lp = _Pen(lt)
    for x in (560, 760, 1000, 1240):
        lp.ellipse((x - 30, 300 - 30, x + 30, 300 + 30), fill=(255, 220, 150, 160))
    _blurred(img, lt, 12)
    for x in (560, 760, 1000, 1240):
        p.ellipse((x - 6, 294, x + 6, 306), fill=(255, 240, 200, 255))
    _container_rows(p, random.Random(5806), H + 10, 3, 1.0, 300, 130, -80, W + 80, 1.15)
    return _done(img, 63)


def ship_deck():
    """Ship deck: a container ship's deck seen from its bridge, rows of
    containers stretching to the bow, the sea and a hazy horizon beyond."""
    rnd = random.Random(5805)
    img = _canvas((120, 160, 200), (200, 214, 222))
    p = _Pen(img)
    # the sea
    for y in range(470, H):
        t = (y - 470) / (H - 470)
        p.line([(0, y), (W, y)], fill=_mix((70, 110, 140), (30, 60, 90), t) + (255,), width=1.2)
    # the hull, narrowing towards the bow (perspective): dark red sides, grey deck
    p.polygon([(60, H), (1860, H), (1150, 520), (770, 520)], fill=(120, 36, 34, 255))
    p.polygon([(180, H), (1740, H), (1120, 520), (800, 520)], fill=(92, 96, 102, 255))
    # rows of containers, smaller towards the bow, drawn far to near
    rows = []
    y = H + 60
    while y > 560:
        t = (H - y) / (H - 520)
        sc = max(0.12, 1 - 0.88 * t)
        rows.append((y, sc, t))
        y -= 260 * sc
    for y, sc, t in reversed(rows):
        ch = 200 * sc
        left = 180 + (800 - 180) * t + 30 * sc
        right = 1740 - (1740 - 1120) * t - 30 * sc
        bays = 7
        bw = (right - left) / bays
        for b in range(bays):
            hgt = 3 + (b in (2, 3, 4)) + rnd.randint(0, 1)
            for k in range(hgt):
                c = _shade(rnd.choice(CONTAINER_COLOURS), 0.7 + 0.3 * sc)
                _container_end(p, left + b * bw + 2, y - (k + 1) * ch * 0.55, bw - 4, ch * 0.55 - 3, c)
    # the bridge railing in the foreground
    for x in range(0, W, 60):
        p.rectangle((x, 1150, x + 8, H), fill=(220, 220, 214, 255))
    p.rectangle((0, 1140, W, 1158), fill=(236, 236, 230, 255))
    return _done(img, 64)


def _leds(img, pen, spots, r=5, halo=16):
    """Small status lights with a soft halo: spots is [(x, y, colour)]."""
    lt = _layer(img)
    lp = _Pen(lt)
    for x, y, c in spots:
        lp.ellipse((x - halo, y - halo, x + halo, y + halo), fill=c + (130,))
    _blurred(img, lt, halo / 2)
    for x, y, c in spots:
        pen.ellipse((x - r, y - r, x + r, y + r), fill=_mix(c, (255, 255, 255), 0.4) + (255,))


def network_equipment():
    """Network equipment: the front of a rack of network switches, every port
    with a patch lead plugged in, green and amber link lights, and a router
    at the top."""
    rnd = random.Random(5807)
    img = _canvas((14, 18, 28), (8, 10, 16))
    _kglow(img, (960, 640), 1000, (30, 70, 140), 0.45)
    p = _Pen(img)
    x0, x1 = 300, 1620
    p.rectangle((x0 - 70, 0, x1 + 70, H), fill=(24, 26, 32, 255))
    for x in (x0 - 50, x1 + 26):
        p.rectangle((x, 0, x + 24, H), fill=(46, 48, 56, 255))
        for y in range(20, H, 44):
            p.rectangle((x + 8, y, x + 16, y + 12), fill=(14, 14, 18, 255))
    spots = []
    y = 60
    plug = [(40, 110, 220), (40, 110, 220), (40, 110, 220), (230, 200, 60), (220, 60, 70), (220, 220, 220)]
    for unit in range(11):
        h = 96
        body = (196, 200, 206) if unit == 0 else (52, 56, 66)
        p.rounded_rectangle((x0, y, x1, y + h - 10), radius=6, fill=body + (255,))
        if unit == 0:
            # the router: a few ports and a row of status lights
            for k in range(6):
                px = x0 + 700 + k * 70
                p.rectangle((px, y + 26, px + 50, y + 66), fill=(30, 32, 36, 255))
            for k in range(8):
                spots.append((x0 + 80 + k * 40, y + 44, (60, 220, 130) if k != 6 else (80, 160, 255)))
        else:
            spots.append((x0 + 40, y + 24, (80, 160, 255)))
            colour = rnd.choice(plug)
            for b in range(3):
                bx = x0 + 110 + b * 420
                for k in range(12):
                    px = bx + k * 32
                    for row in (0, 1):
                        py = y + 12 + row * 38
                        p.rectangle((px, py, px + 26, py + 28), fill=(12, 13, 16, 255))
                        if rnd.random() < 0.85:
                            # a plugged-in lead: the clear plug and its boot in the lead's colour
                            p.rectangle((px + 3, py + 4, px + 23, py + 26), fill=(200, 210, 220, 255))
                            p.rectangle((px + 6, py + 14 + row * 0, px + 20, py + 28), fill=colour + (255,))
                            spots.append((px + 13, py + (-4 if row == 0 else 32), (60, 230, 120) if rnd.random() < 0.8 else (255, 170, 40)))
        y += h
    _leds(img, p, spots, r=3, halo=9)
    return _done(img, 65)


def server_aisle():
    """Server rack: an aisle between two rows of server racks, seen down its
    length, with blue lights on every server and a bright end."""
    rnd = random.Random(5808)
    img = _canvas((10, 14, 24), (16, 18, 26))
    p = _Pen(img)
    vx, vy = 960, 600   # vanishing point
    # floor tiles and ceiling
    p.polygon([(0, H), (W, H), (vx + 90, vy + 70), (vx - 90, vy + 70)], fill=(36, 40, 50, 255))
    for i in range(1, 12):
        t = i / 12
        y = vy + 70 + (H - vy - 70) * t ** 2
        hw = 90 + (W / 2 - 90) * t ** 2
        p.line([(vx - hw, y), (vx + hw, y)], fill=(48, 54, 66, 255), width=2)
    for i in range(-6, 7):
        p.line([(vx + i * 15, vy + 70), (vx + i * 160, H)], fill=(48, 54, 66, 255), width=2)
    p.polygon([(0, 0), (W, 0), (vx + 90, vy - 120), (vx - 90, vy - 120)], fill=(18, 20, 28, 255))
    # light at the end of the aisle
    _kglow(img, (vx, vy), 380, (140, 190, 255), 0.8)
    spots = []
    for side in (-1, 1):
        # rack fronts: a slanted wall from the near edge to the far end
        near = 0 if side < 0 else W
        far = vx + side * 90
        p.polygon([(near, -40), (far, vy - 120), (far, vy + 70), (near, H + 40)], fill=(22, 24, 32, 255))
        racks = 9
        for r in range(racks):
            t0, t1 = (r / racks) ** 0.6, ((r + 1) / racks) ** 0.6
            xa = near + (far - near) * t0
            xb = near + (far - near) * t1
            ta = 1 - t0
            # the gap between racks
            p.line([(xb, -40 + (vy - 120 + 40) * t1), (xb, H + 40 + (vy + 70 - H - 40) * t1)], fill=(8, 9, 12, 255), width=max(1, 6 * (1 - t1)))
            for u in range(14):
                f = (u + 0.5) / 14
                for x, tt in ((xa + (xb - xa) * 0.3, t0 + (t1 - t0) * 0.3), (xa + (xb - xa) * 0.6, t0 + (t1 - t0) * 0.6)):
                    top = -40 + (vy - 120 + 40) * tt
                    bot = H + 40 + (vy + 70 - H - 40) * tt
                    y = top + (bot - top) * f
                    if rnd.random() < 0.75:
                        c = (70, 150, 255) if rnd.random() < 0.85 else (90, 230, 160)
                        spots.append((x, y, c, max(1.2, 6 * (1 - tt))))
    lt = _layer(img)
    lp = _Pen(lt)
    for x, y, c, r in spots:
        lp.ellipse((x - r * 3, y - r * 3, x + r * 3, y + r * 3), fill=c + (120,))
    _blurred(img, lt, 6)
    for x, y, c, r in spots:
        p.ellipse((x - r, y - r * 0.6, x + r, y + r * 0.6), fill=_mix(c, (255, 255, 255), 0.45) + (255,))
    return _done(img, 66)


def nas():
    """NAS: a small four-bay network storage box on a shelf, its drive bays
    lit by status lights, a network lead plugged in at the side."""
    img = _canvas((26, 30, 38), (14, 16, 22))
    _kglow(img, (980, 560), 900, (70, 110, 170), 0.45)
    p = _Pen(img)
    # the shelf
    p.rectangle((0, 900, W, 960), fill=(92, 70, 52, 255))
    p.rectangle((0, 960, W, 990), fill=(60, 44, 34, 255))
    sh = _layer(img)
    _Pen(sh).rounded_rectangle((640, 860, 1320, 930), radius=30, fill=(0, 0, 0, 200))
    _blurred(img, sh, 20)
    # the box
    x0, y0, x1, y1 = 660, 360, 1260, 900
    p.rounded_rectangle((x0, y0, x1, y1), radius=36, fill=(36, 38, 44, 255))
    p.rounded_rectangle((x0 + 8, y0 + 8, x1 - 8, y0 + 60), radius=28, fill=(52, 54, 62, 255))
    spots = []
    for b in range(4):
        bx = x0 + 50 + b * 130
        p.rounded_rectangle((bx, y0 + 90, bx + 110, y1 - 70), radius=10, fill=(24, 26, 30, 255), outline=(70, 74, 84, 255), width=3)
        for g in range(14):
            p.line([(bx + 18, y0 + 130 + g * 22), (bx + 92, y0 + 130 + g * 22)], fill=(44, 46, 52, 255), width=5)
        p.rounded_rectangle((bx + 30, y1 - 130, bx + 80, y1 - 100), radius=8, fill=(60, 62, 70, 255))
        spots.append((bx + 55, y1 - 160, (60, 220, 130)))
    spots += [(x1 - 70, y1 - 40, (80, 170, 255)), (x1 - 110, y1 - 40, (60, 220, 130))]
    p.ellipse((x0 + 40, y1 - 58, x0 + 76, y1 - 22), outline=(120, 124, 134, 255), width=4)
    # a network lead out of the back
    pts = [(x1 - 10, 640 + i * 0) for i in range(1)]
    pts = []
    for i in range(31):
        t = i / 30
        pts.append((x1 - 10 + t * 700, 640 + math.sin(t * math.pi * 0.9) * 200 + t * 120))
    p.line(pts, fill=(40, 110, 220, 255), width=18, joint="curve")
    p.line([(a, b - 5) for a, b in pts], fill=(90, 160, 250, 255), width=5, joint="curve")
    _leds(img, p, spots, r=6, halo=18)
    return _done(img, 67)


def motherboard():
    """Motherboard: a dark circuit board seen from above, its processor
    socket, memory slots, expansion slots, capacitors and fine traces."""
    rnd = random.Random(5809)
    img = _canvas((20, 24, 30), (12, 14, 18))
    p = _Pen(img)
    bx0, by0, bx1, by1 = 160, 60, 1760, 1220
    p.rounded_rectangle((bx0, by0, bx1, by1), radius=20, fill=(26, 34, 40, 255))
    # traces
    tr = _layer(img)
    tp = _Pen(tr)
    for k in range(110):
        x = rnd.randint(bx0 + 20, bx1 - 20)
        y = rnd.randint(by0 + 20, by1 - 20)
        pts = [(x, y)]
        for s in range(rnd.randint(2, 5)):
            dx, dy = rnd.choice([(1, 0), (0, 1), (1, 1), (-1, 0), (0, -1)])
            L = rnd.randint(40, 220)
            x, y = x + dx * L, y + dy * L
            pts.append((x, y))
        tp.line(pts, fill=(60, 150, 140, 150), width=3)
        tp.ellipse((x - 5, y - 5, x + 5, y + 5), fill=(160, 170, 150, 200))
    board = Image.new("L", img.size, 0)
    _Pen(board).rounded_rectangle((bx0 + 10, by0 + 10, bx1 - 10, by1 - 10), radius=14, fill=255)
    img.paste(tr, (0, 0), ImageChops.multiply(tr.getchannel("A"), board))
    # processor socket and its cooler mounting
    p.rectangle((620, 300, 1020, 700), fill=(150, 154, 160, 255))
    p.rectangle((650, 330, 990, 670), fill=(196, 198, 202, 255))
    p.rectangle((700, 380, 940, 620), fill=(170, 172, 178, 255))
    for x, y in ((580, 260), (1060, 260), (580, 740), (1060, 740)):
        p.ellipse((x - 16, y - 16, x + 16, y + 16), fill=(190, 160, 90, 255))
    # memory slots
    for i in range(4):
        x = 1150 + i * 60
        p.rectangle((x, 220, x + 30, 860), fill=(40, 44, 52, 255), outline=(80, 86, 96, 255), width=3)
        p.rectangle((x + 8, 230, x + 22, 850), fill=(20, 22, 26, 255))
    # expansion slots
    for i in range(3):
        y = 880 + i * 100
        p.rectangle((300, y, 1300, y + 34), fill=(36, 40, 48, 255), outline=(90, 96, 108, 255), width=3)
        p.rectangle((310, y + 10, 1290, y + 24), fill=(16, 18, 22, 255))
    # chipset with a heatsink, and capacitors
    p.rounded_rectangle((1420, 900, 1640, 1120), radius=12, fill=(60, 66, 76, 255))
    for i in range(8):
        p.line([(1440, 920 + i * 25), (1620, 920 + i * 25)], fill=(90, 98, 110, 255), width=6)
    for i in range(16):
        x = 520 + (i % 8) * 70 if i < 8 else 1060 + (i % 2) * 40
        y = 220 if i < 8 else 300 + (i - 8) * 60
        p.ellipse((x - 22, y - 22, x + 22, y + 22), fill=(40, 40, 46, 255), outline=(160, 164, 170, 255), width=4)
        p.line([(x - 12, y), (x + 12, y)], fill=(120, 124, 130, 255), width=3)
    # the back panel connectors
    for i in range(6):
        p.rectangle((200, 160 + i * 80, 300, 220 + i * 80), fill=(140, 144, 150, 255))
        p.rectangle((215, 175 + i * 80, 285, 205 + i * 80), fill=(30, 32, 36, 255))
    _kglow(img, (820, 500), 700, (60, 140, 220), 0.25)
    return _done(img, 68)


def _cable(pen, pts, colour, width):
    pen.line(pts, fill=_shade(colour, 0.7) + (255,), width=width, joint="curve")
    pen.line([(x, y - width * 0.18) for x, y in pts], fill=colour + (255,), width=width * 0.55, joint="curve")
    pen.line([(x, y - width * 0.3) for x, y in pts], fill=_mix(colour, (255, 255, 255), 0.45) + (255,), width=max(2, width * 0.12), joint="curve")


def _curve(a, b, c, n=40):
    """Points on a quadratic curve from a to c, pulled towards b."""
    out = []
    for i in range(n + 1):
        t = i / n
        out.append(((1 - t) ** 2 * a[0] + 2 * (1 - t) * t * b[0] + t * t * c[0],
                    (1 - t) ** 2 * a[1] + 2 * (1 - t) * t * b[1] + t * t * c[1]))
    return out


def blue_cables():
    """Blue cables: a sweeping bundle of blue network cables, their clear
    plugs lined up at the ends, on a dark background."""
    rnd = random.Random(5810)
    img = _canvas((10, 16, 30), (6, 8, 16))
    _kglow(img, (900, 600), 1000, (30, 80, 170), 0.55)
    p = _Pen(img)
    for k in range(18):
        y0 = 120 + k * 58 + rnd.randint(-8, 8)
        pts = _curve((-60, y0), (700, y0 + 520 - k * 30), (1380, 260 + k * 46))
        shade = 0.6 + 0.4 * (k / 17)
        _cable(p, pts, _shade((40, 120, 230), shade), 30)
        ex, ey = pts[-1]
        # the plug: a clear block with gold contacts
        p.rounded_rectangle((ex - 4, ey - 20, ex + 90, ey + 20), radius=6, fill=(200, 220, 235, 230), outline=(230, 240, 250, 255), width=2)
        for c in range(6):
            p.rectangle((ex + 30 + c * 9, ey - 14, ex + 34 + c * 9, ey - 2), fill=(220, 180, 80, 255))
        p.rectangle((ex + 70, ey + 4, ex + 92, ey + 16), fill=(170, 190, 205, 255))
    return _done(img, 69)


def storage_cables():
    """Storage cables: flat drive data cables and power leads curving from a
    board to a row of drives' connectors, in red, black and yellow."""
    rnd = random.Random(5811)
    img = _canvas((22, 22, 28), (12, 12, 16))
    _kglow(img, (1000, 640), 900, (150, 60, 50), 0.35)
    p = _Pen(img)
    # the drives' backs on the right: a column of four with connectors
    for i in range(4):
        y = 140 + i * 260
        p.rounded_rectangle((1380, y, 1900, y + 200), radius=14, fill=(110, 114, 122, 255), outline=(150, 154, 162, 255), width=4)
        p.rectangle((1400, y + 70, 1470, y + 130), fill=(30, 30, 34, 255))   # data
        p.rectangle((1500, y + 70, 1640, y + 130), fill=(30, 30, 34, 255))   # power
        for k in range(10):
            p.rectangle((1406 + k * 6, y + 90, 1409 + k * 6, y + 110), fill=(200, 170, 70, 255))
    # the board on the left
    p.rounded_rectangle((-40, 220, 420, 1080), radius=14, fill=(24, 60, 44, 255))
    for i in range(6):
        p.rectangle((340, 300 + i * 120, 410, 360 + i * 120), fill=(30, 30, 34, 255))
    # data cables (red, flat) and power leads (yellow and black)
    for i in range(4):
        y_in = 330 + i * 120
        y_out = 240 + i * 260
        pts = _curve((410, y_in), (900, y_in + 260 - i * 60), (1400, y_out))
        _cable(p, pts, (200, 40, 40), 30)
        p.rectangle((1360, y_out - 26, 1420, y_out + 26), fill=(170, 30, 30, 255))
    for i in range(4):
        y_out = 240 + i * 260
        for j, c in enumerate([(230, 190, 40), (30, 30, 30), (30, 30, 30), (200, 40, 40)]):
            pts = _curve((900 + j * 10, H + 40), (1100 + j * 12, y_out + 200), (1520 + j * 30, y_out))
            _cable(p, pts, c, 12)
        p.rectangle((1500, y_out - 20, 1640, y_out + 20), fill=(235, 235, 230, 255))
    return _done(img, 70)


def _hexagon(cx, cy, r):
    return [(cx + r * math.cos(math.pi / 3 * i + math.pi / 6), cy + r * math.sin(math.pi / 3 * i + math.pi / 6)) for i in range(6)]


def microservices():
    """Microservices: many small services drawn as hexagons in a honeycomb,
    some lit, joined by lines along which messages travel."""
    rnd = random.Random(5812)
    img = _canvas((16, 12, 34), (8, 14, 28))
    _kglow(img, (700, 500), 900, (110, 50, 200), 0.45)
    _kglow(img, (1400, 800), 800, (20, 150, 170), 0.4)
    p = _Pen(img)
    r = 70
    cells = []
    for row in range(-1, 11):
        for col in range(-1, 15):
            cx = 120 + col * r * 1.8 + (row % 2) * r * 0.9
            cy = 80 + row * r * 1.56
            cells.append((cx, cy))
    lit = rnd.sample(range(len(cells)), 26)
    lines = _layer(img)
    lp = _Pen(lines)
    for i in lit[:18]:
        j = min(lit, key=lambda k: (k == i) * 1e9 + math.dist(cells[i], cells[k]))
        lp.line([cells[i], cells[j]], fill=(120, 220, 230, 200), width=4)
        t = rnd.random()
        mx = cells[i][0] + (cells[j][0] - cells[i][0]) * t
        my = cells[i][1] + (cells[j][1] - cells[i][1]) * t
        lp.ellipse((mx - 9, my - 9, mx + 9, my + 9), fill=(220, 250, 255, 255))
    for n, (cx, cy) in enumerate(cells):
        if n in lit:
            continue
        p.polygon(_hexagon(cx, cy, r - 8), fill=(30, 30, 52, 255), outline=(60, 62, 96, 255), width=3)
    _blurred(img, lines, 6)
    img.alpha_composite(lines)
    glow = _layer(img)
    gp = _Pen(glow)
    for n in lit:
        c = (150, 90, 255) if n % 3 else (40, 210, 210)
        gp.polygon(_hexagon(*cells[n], r), fill=c + (150,))
    _blurred(img, glow, 18)
    for n in lit:
        c = (150, 90, 255) if n % 3 else (40, 210, 210)
        p.polygon(_hexagon(*cells[n], r - 8), fill=_shade(c, 0.55) + (255,), outline=_mix(c, (255, 255, 255), 0.4) + (255,), width=4)
        p.ellipse((cells[n][0] - 14, cells[n][1] - 14, cells[n][0] + 14, cells[n][1] + 14), fill=_mix(c, (255, 255, 255), 0.6) + (255,))
    return _done(img, 71)


def api_services():
    """API services: a pair of large curly brackets with requests and replies
    flowing as dots of light between apps on the left and services on the
    right."""
    rnd = random.Random(5813)
    img = _canvas((8, 20, 30), (10, 12, 24))
    _kglow(img, (960, 640), 900, (20, 120, 140), 0.45)
    p = _Pen(img)

    def brace(x, y0, y1, d, colour, width):
        m = (y0 + y1) / 2
        pts = (_curve((x + d * 60, y0), (x, y0), (x, y0 + 80)) + _curve((x, m - 80), (x, m), (x - d * 50, m))[1:])
        pts2 = _curve((x - d * 50, m), (x, m), (x, m + 80)) + _curve((x, y1 - 80), (x, y1), (x + d * 60, y1))[1:]
        for seg in ((pts[:41], pts[40:]), (pts2[:41], pts2[40:])):
            for s in seg:
                p.line(s, fill=colour + (255,), width=width, joint="curve")
        p.line([(x, y0 + 80), (x, m - 80)], fill=colour + (255,), width=width)
        p.line([(x, m + 80), (x, y1 - 80)], fill=colour + (255,), width=width)

    g = _layer(img)
    gp = _Pen(g)
    gp.rectangle((700, 300, 740, 980), fill=(80, 220, 220, 180))
    gp.rectangle((1180, 300, 1220, 980), fill=(80, 220, 220, 180))
    _blurred(img, g, 30)
    brace(760, 300, 980, 1, (130, 235, 230), 22)
    brace(1160, 300, 980, -1, (130, 235, 230), 22)
    # apps on the left, services on the right, joined through the brackets
    for i in range(5):
        y = 360 + i * 140
        p.rounded_rectangle((180, y - 44, 460, y + 44), radius=18, fill=(26, 44, 60, 255), outline=(70, 120, 150, 255), width=3)
        p.rounded_rectangle((1460, y - 44, 1740, y + 44), radius=18, fill=(40, 30, 64, 255), outline=(130, 100, 200, 255), width=3)
        for k in range(3):
            p.rounded_rectangle((210 + k * 60, y - 12, 250 + k * 60, y + 12), radius=6, fill=(80, 150, 190, 255))
            p.rounded_rectangle((1490 + k * 60, y - 12, 1530 + k * 60, y + 12), radius=6, fill=(160, 130, 230, 255))
    dots = _layer(img)
    dp = _Pen(dots)
    for i in range(5):
        y = 360 + i * 140
        dp.line([(470, y), (1450, y)], fill=(90, 160, 190, 90), width=3)
        for k in range(4):
            x = rnd.randint(500, 1420)
            c = (120, 240, 230) if k % 2 else (190, 150, 255)
            dp.ellipse((x - 10, y - 10, x + 10, y + 10), fill=c + (255,))
    _blurred(img, dots, 3)
    img.alpha_composite(dots)
    return _done(img, 72)


def _monitor(pen, img, x, y, w, h, rnd, glow_colour):
    """A monitor on a stand showing a dashboard of coloured tiles."""
    pen.rounded_rectangle((x, y, x + w, y + h), radius=12, fill=(18, 18, 22, 255))
    sx0, sy0, sx1, sy1 = x + 14, y + 14, x + w - 14, y + h - 14
    pen.rectangle((sx0, sy0, sx1, sy1), fill=(22, 30, 46, 255))
    cols, rows = 5, 3
    tw = (sx1 - sx0 - 20) / cols
    th = (sy1 - sy0 - 50) / rows
    pen.rectangle((sx0, sy0, sx1, sy0 + 26), fill=(30, 40, 60, 255))
    for r in range(rows):
        for c in range(cols):
            tx = sx0 + 10 + c * tw
            ty = sy0 + 40 + r * th
            colour = rnd.choice([(70, 140, 220), (60, 190, 150), (230, 160, 60), (170, 100, 220), (220, 90, 100)])
            pen.rounded_rectangle((tx + 4, ty + 4, tx + tw - 6, ty + th - 6), radius=8, fill=_shade(colour, 0.5) + (255,))
            pen.ellipse((tx + tw / 2 - 16, ty + th / 2 - 22, tx + tw / 2 + 16, ty + th / 2 + 10), fill=colour + (255,))
    pen.rectangle((x + w / 2 - 20, y + h, x + w / 2 + 20, y + h + 90), fill=(40, 42, 48, 255))
    pen.rounded_rectangle((x + w / 2 - 120, y + h + 84, x + w / 2 + 120, y + h + 100), radius=6, fill=(48, 50, 56, 255))
    _kglow(img, (x + w / 2, y + h / 2), w * 0.8, glow_colour, 0.35)


def tech_desk():
    """Tech desk setup: two monitors showing dashboards on a desk in a dark
    room, a keyboard, a small plant and a warm lamp."""
    rnd = random.Random(5814)
    img = _canvas((22, 24, 34), (14, 14, 20))
    p = _Pen(img)
    # the wall light from a lamp at the right
    _kglow(img, (1780, 380), 700, (255, 170, 90), 0.45)
    _monitor(p, img, 330, 260, 640, 380, rnd, (70, 130, 230))
    _monitor(p, img, 1000, 260, 640, 380, rnd, (70, 130, 230))
    # the desk
    p.rectangle((0, 820, W, 900), fill=(70, 52, 40, 255))
    p.rectangle((0, 900, W, H), fill=(36, 28, 24, 255))
    p.rounded_rectangle((640, 840, 1280, 880), radius=8, fill=(40, 42, 50, 255))
    for r in range(3):
        for c in range(22):
            p.rectangle((656 + c * 28, 846 + r * 11, 678 + c * 28, 854 + r * 11), fill=(70, 74, 86, 255))
    p.rounded_rectangle((1330, 846, 1400, 878), radius=14, fill=(46, 48, 56, 255))
    # a plant at the left and a lamp at the right
    p.rounded_rectangle((160, 700, 260, 830), radius=10, fill=(170, 110, 80, 255))
    for a in range(9):
        ang = math.pi * (0.15 + 0.7 * a / 8)
        x2, y2 = 210 - math.cos(ang) * 150, 700 - math.sin(ang) * 190
        p.line(_curve((210, 700), ((210 + x2) / 2, y2 + 60), (x2, y2), 20), fill=(60, 140, 80, 255), width=14, joint="curve")
    p.line([(1840, 830), (1840, 520), (1760, 420)], fill=(60, 60, 66, 255), width=12, joint="curve")
    p.polygon([(1700, 380), (1820, 380), (1800, 450), (1720, 450)], fill=(70, 70, 76, 255))
    p.rounded_rectangle((1800, 816, 1880, 832), radius=6, fill=(60, 60, 66, 255))
    _kglow(img, (1760, 470), 260, (255, 210, 140), 0.7)
    return _done(img, 73)


def home_office():
    """Home office tech: a laptop on a wooden desk by a window at dusk, a
    small home server and router on a shelf beside it, a cup of coffee."""
    rnd = random.Random(5815)
    img = _canvas((40, 40, 50), (30, 28, 32))
    p = _Pen(img)
    # the window with an evening sky
    win = (180, 120, 980, 780)
    sky = _canvas((40, 60, 120), (240, 150, 100)).crop((0, 0, W * K, H * K))
    m = Image.new("L", img.size, 0)
    _Pen(m).rectangle(win, fill=255)
    img.paste(sky, (0, 0), m)
    hills = _layer(img)
    _Pen(hills).polygon([(180, 700), (400, 620), (640, 680), (860, 600), (980, 640), (980, 780), (180, 780)], fill=(40, 40, 60, 255))
    img.alpha_composite(hills)
    p.rectangle((win[0] - 20, win[1] - 20, win[2] + 20, win[1]), fill=(220, 216, 206, 255))
    p.rectangle((win[0] - 20, win[3], win[2] + 20, win[3] + 20), fill=(220, 216, 206, 255))
    p.rectangle((win[0] - 20, win[1], win[0], win[3]), fill=(220, 216, 206, 255))
    p.rectangle((win[2], win[1], win[2] + 20, win[3]), fill=(220, 216, 206, 255))
    p.rectangle(((win[0] + win[2]) / 2 - 10, win[1], (win[0] + win[2]) / 2 + 10, win[3]), fill=(220, 216, 206, 255))
    _kglow(img, (580, 600), 700, (255, 170, 110), 0.35)
    # a shelf on the right with a small server and a router
    p.rectangle((1180, 470, 1780, 500), fill=(120, 86, 60, 255))
    p.rounded_rectangle((1220, 300, 1420, 470), radius=10, fill=(40, 42, 48, 255))
    for g in range(6):
        p.line([(1240, 330 + g * 20), (1400, 330 + g * 20)], fill=(28, 30, 34, 255), width=6)
    p.rounded_rectangle((1480, 420, 1720, 470), radius=12, fill=(230, 230, 226, 255))
    for x in (1520, 1680):
        p.line([(x, 420), (x - 20, 320)], fill=(220, 220, 216, 255), width=10)
    spots = [(1390, 450, (60, 220, 130)), (1370, 450, (80, 160, 255))] + [(1540 + k * 30, 446, (60, 220, 130)) for k in range(5)]
    # the desk, the laptop and a cup
    p.rectangle((0, 860, W, 920), fill=(150, 104, 66, 255))
    p.rectangle((0, 920, W, H), fill=(70, 50, 36, 255))
    p.polygon([(1010, 520), (1470, 520), (1490, 840), (990, 840)], fill=(56, 58, 66, 255))
    p.polygon([(1024, 534), (1456, 534), (1474, 826), (1006, 826)], fill=(26, 40, 66, 255))
    for r in range(3):
        for c in range(4):
            p.rounded_rectangle((1040 + c * 104, 560 + r * 86, 1130 + c * 104, 632 + r * 86), radius=8,
                                fill=_shade(rnd.choice([(70, 140, 220), (60, 190, 150), (230, 160, 60), (170, 100, 220)]), 0.8) + (255,))
    p.polygon([(960, 840), (1520, 840), (1580, 880), (900, 880)], fill=(170, 172, 180, 255))
    _kglow(img, (1240, 680), 420, (90, 140, 230), 0.3)
    p.rounded_rectangle((600, 770, 690, 870), radius=12, fill=(230, 226, 216, 255))
    p.ellipse((680, 790, 730, 840), outline=(230, 226, 216, 255), width=10)
    _leds(img, p, spots, r=5, halo=14)
    return _done(img, 74)


def _house(pen, cx, base, w, h, colour, width):
    roof = base - h
    pen.line([(cx - w / 2, base), (cx - w / 2, roof + h * 0.42), (cx, roof), (cx + w / 2, roof + h * 0.42), (cx + w / 2, base), (cx - w / 2, base)],
             fill=colour + (255,), width=width, joint="curve")


def connected_living():
    """Connected living: a house drawn in light with a hub at its heart,
    linked to a lamp, a thermostat, a lock, a speaker, a camera and a phone."""
    img = _canvas((40, 26, 34), (20, 16, 26))
    _kglow(img, (960, 640), 900, (200, 110, 70), 0.4)
    p = _Pen(img)
    g = _layer(img)
    _house(_Pen(g), 960, 1060, 1000, 860, (255, 190, 120), 26)
    _blurred(img, g, 16)
    _house(p, 960, 1060, 1000, 860, (255, 220, 170), 10)
    hub = (960, 700)
    devices = [(700, 520), (1220, 520), (650, 860), (1270, 860), (960, 420), (960, 960)]
    lines = _layer(img)
    lp = _Pen(lines)
    for d in devices:
        lp.line([hub, d], fill=(255, 200, 140, 200), width=5)
    _blurred(img, lines, 4)
    img.alpha_composite(lines)
    gl = _layer(img)
    glp = _Pen(gl)
    for x, y in devices + [hub]:
        glp.ellipse((x - 90, y - 90, x + 90, y + 90), fill=(255, 170, 100, 110))
    _blurred(img, gl, 22)
    for x, y in devices + [hub]:
        r = 80 if (x, y) == hub else 62
        p.ellipse((x - r, y - r, x + r, y + r), fill=(60, 36, 44, 255), outline=(255, 210, 160, 255), width=6)
    ink = (255, 226, 190, 255)
    # lamp (bulb)
    x, y = devices[0]
    p.ellipse((x - 24, y - 34, x + 24, y + 14), outline=ink, width=6)
    p.rectangle((x - 12, y + 14, x + 12, y + 30), fill=ink)
    # thermostat (dial)
    x, y = devices[1]
    p.ellipse((x - 32, y - 32, x + 32, y + 32), outline=ink, width=6)
    p.line([(x, y), (x + 16, y - 18)], fill=ink, width=6)
    # lock
    x, y = devices[2]
    p.rounded_rectangle((x - 26, y - 6, x + 26, y + 34), radius=6, fill=ink)
    p.arc((x - 18, y - 36, x + 18, y + 4), 180, 360, fill=ink, width=7)
    # speaker (sound waves)
    x, y = devices[3]
    p.rounded_rectangle((x - 30, y - 16, x - 6, y + 16), radius=3, fill=ink)
    for k in (18, 34):
        p.arc((x - 10 - k, y - k, x - 10 + k, y + k), -45, 45, fill=ink, width=6)
    # camera
    x, y = devices[4]
    p.rounded_rectangle((x - 32, y - 20, x + 32, y + 22), radius=8, fill=ink)
    p.ellipse((x - 14, y - 12, x + 14, y + 16), fill=(60, 36, 44, 255))
    # phone
    x, y = devices[5]
    p.rounded_rectangle((x - 20, y - 34, x + 20, y + 34), radius=8, outline=ink, width=6)
    # hub: a ring of light
    x, y = hub
    p.ellipse((x - 34, y - 34, x + 34, y + 34), outline=ink, width=8)
    p.ellipse((x - 10, y - 10, x + 10, y + 10), fill=ink)
    return _done(img, 75)


def modern_smart_home():
    """Modern smart home: a calm living room at night, a wall panel showing
    the home's controls, a lit floor lamp, a sofa and a low table."""
    rnd = random.Random(5816)
    img = _canvas((48, 46, 52), (34, 32, 36))
    p = _Pen(img)
    # the floor
    p.rectangle((0, 900, W, H), fill=(78, 62, 50, 255))
    for x in range(-200, W + 200, 160):
        p.line([(x, 900), (x + (x - 960) * 0.6, H)], fill=(70, 55, 44, 255), width=4)
    # a strip of soft light along the ceiling
    _kglow(img, (960, -120), 1100, (255, 200, 140), 0.45)
    # floor lamp at the left
    _kglow(img, (420, 330), 520, (255, 200, 130), 0.75)
    p.line([(420, 900), (420, 380)], fill=(30, 30, 34, 255), width=10)
    p.polygon([(340, 260), (500, 260), (540, 380), (300, 380)], fill=(240, 220, 190, 255))
    p.ellipse((370, 890, 470, 910), fill=(30, 30, 34, 255))
    # the wall panel showing the home's controls
    px0, py0, px1, py1 = 1280, 300, 1560, 480
    _kglow(img, ((px0 + px1) / 2, (py0 + py1) / 2), 300, (90, 150, 230), 0.4)
    p.rounded_rectangle((px0, py0, px1, py1), radius=14, fill=(20, 22, 28, 255))
    for r in range(2):
        for c in range(3):
            colour = rnd.choice([(80, 150, 230), (240, 180, 80), (90, 200, 150)])
            x, y = px0 + 20 + c * 84, py0 + 20 + r * 74
            p.rounded_rectangle((x, y, x + 72, y + 62), radius=8, fill=_shade(colour, 0.45) + (255,))
            p.ellipse((x + 24, y + 14, x + 48, y + 38), fill=colour + (255,))
    # the sofa and a low table
    p.rounded_rectangle((640, 640, 1500, 820), radius=40, fill=(92, 104, 118, 255))
    p.rounded_rectangle((600, 720, 1540, 900), radius=40, fill=(104, 118, 134, 255))
    for k in range(3):
        p.rounded_rectangle((680 + k * 270, 730, 930 + k * 270, 800), radius=24, fill=(118, 132, 148, 255))
    p.rounded_rectangle((820, 960, 1300, 1000), radius=10, fill=(150, 112, 76, 255))
    p.rectangle((860, 1000, 880, 1080), fill=(120, 90, 62, 255))
    p.rectangle((1240, 1000, 1260, 1080), fill=(120, 90, 62, 255))
    # a small round speaker on the table with its light ring
    p.ellipse((1150, 900, 1230, 975), fill=(70, 72, 80, 255))
    _kglow(img, (1190, 968), 70, (80, 210, 255), 0.8)
    return _done(img, 76)


def server_room():
    """Server room: a row of tall server racks along one wall of a quiet room,
    their doors dark glass, green and blue lights behind, a tiled floor."""
    rnd = random.Random(5817)
    img = _canvas((30, 34, 42), (22, 24, 30))
    p = _Pen(img)
    p.rectangle((0, 980, W, H), fill=(58, 62, 70, 255))
    for x in range(0, W, 160):
        p.line([(x, 980), (x, H)], fill=(48, 52, 60, 255), width=3)
    p.line([(0, 1130), (W, 1130)], fill=(48, 52, 60, 255), width=3)
    p.rectangle((0, 120, W, 140), fill=(70, 74, 84, 255))
    _kglow(img, (960, 130), 900, (200, 220, 255), 0.3)
    spots = []
    for r in range(6):
        x = 70 + r * 300
        p.rectangle((x, 200, x + 270, 980), fill=(20, 22, 28, 255), outline=(70, 74, 84, 255), width=6)
        p.rectangle((x + 20, 220, x + 250, 960), fill=(30, 34, 44, 255))
        for u in range(22):
            yy = 236 + u * 32
            p.rectangle((x + 30, yy, x + 240, yy + 26), fill=(40, 44, 54, 255))
            if rnd.random() < 0.7:
                spots.append((x + 220, yy + 13, (80, 230, 140) if rnd.random() < 0.6 else (90, 160, 255)))
        # the glass door's reflection
        glare = _layer(img)
        _Pen(glare).polygon([(x + 30, 220), (x + 110, 220), (x + 40, 960), (x + 30, 960)], fill=(255, 255, 255, 18))
        img.alpha_composite(glare)
        p.rectangle((x + 240, 560, x + 252, 660), fill=(150, 154, 164, 255))
    _leds(img, p, spots, r=4, halo=10)
    return _done(img, 77)


def home_server_rack():
    """Home server rack: a small open rack on a wooden floor at home, a
    switch, a mini PC, a disk box and a power strip, a plant beside it and a
    warm lamp."""
    img = _canvas((70, 60, 56), (48, 42, 40))
    p = _Pen(img)
    _kglow(img, (1500, 300), 700, (255, 190, 120), 0.5)
    p.rectangle((0, 1000, W, H), fill=(122, 86, 58, 255))
    for y in range(1010, H, 46):
        p.line([(0, y), (W, y)], fill=(104, 72, 48, 255), width=3)
    # the rack: an open frame on castors
    x0, x1, top = 640, 1240, 340
    for x in (x0, x1 - 30):
        p.rectangle((x, top, x + 30, 980), fill=(30, 30, 34, 255))
    p.rectangle((x0, top, x1, top + 24), fill=(30, 30, 34, 255))
    p.rectangle((x0, 956, x1, 980), fill=(30, 30, 34, 255))
    for x in (x0 + 15, x1 - 15):
        p.ellipse((x - 18, 980, x + 18, 1016), fill=(20, 20, 22, 255))
    spots = []
    # switch
    p.rectangle((x0 + 30, 390, x1 - 30, 450), fill=(210, 212, 216, 255))
    for k in range(16):
        p.rectangle((x0 + 120 + k * 24, 404, x0 + 138 + k * 24, 424), fill=(30, 32, 36, 255))
        spots.append((x0 + 129 + k * 24, 436, (60, 220, 130)))
    # mini PCs on a shelf
    p.rectangle((x0 + 30, 560, x1 - 30, 574), fill=(50, 50, 56, 255))
    for k in range(3):
        bx = x0 + 70 + k * 170
        p.rounded_rectangle((bx, 490, bx + 150, 560), radius=10, fill=(60, 62, 70, 255))
        spots.append((bx + 20, 525, (80, 160, 255)))
    # a disk box
    p.rounded_rectangle((x0 + 60, 640, x1 - 60, 820), radius=12, fill=(36, 38, 44, 255))
    for k in range(5):
        bx = x0 + 90 + k * 90
        p.rounded_rectangle((bx, 660, bx + 76, 800), radius=6, fill=(26, 28, 32, 255), outline=(80, 84, 94, 255), width=3)
        spots.append((bx + 38, 780, (60, 220, 130)))
    # power strip
    p.rectangle((x0 + 30, 900, x1 - 30, 940), fill=(230, 230, 226, 255))
    spots.append((x1 - 60, 920, (255, 80, 60)))
    # a plant at the right
    p.rounded_rectangle((1420, 860, 1560, 1000), radius=14, fill=(200, 196, 186, 255))
    for a in range(11):
        ang = math.pi * (0.1 + 0.8 * a / 10)
        x2, y2 = 1490 - math.cos(ang) * 210, 860 - math.sin(ang) * 300
        p.line(_curve((1490, 860), ((1490 + x2) / 2, y2 + 90), (x2, y2), 20), fill=(70, 150, 80, 255), width=18, joint="curve")
    _leds(img, p, spots, r=4, halo=12)
    return _done(img, 78)


def cloud_infrastructure():
    """Cloud infrastructure: a cloud built from rows of small servers, each
    with its light, above the ground lines that feed it."""
    rnd = random.Random(5818)
    img = _canvas((8, 24, 34), (4, 12, 20))
    _kglow(img, (960, 560), 1000, (20, 130, 150), 0.5)
    mask = _cloud_mask(img, 960, 600, 560)
    servers = _layer(img)
    sp = _Pen(servers)
    spots = []
    for row in range(26):
        y = 220 + row * 32
        for col in range(36):
            x = 300 + col * 38
            if mask.getpixel((int((x + 15) * K), int((y + 12) * K))) == 0:
                continue
            sp.rounded_rectangle((x, y, x + 34, y + 26), radius=3, fill=(30, 70, 84, 255), outline=(70, 150, 160, 255), width=2)
            if rnd.random() < 0.5:
                spots.append((x + 26, y + 13, (90, 240, 200) if rnd.random() < 0.8 else (255, 190, 80)))
    img.alpha_composite(servers)
    rim = _layer(img)
    _cloud(_Pen(rim), 960, 600, 560, (90, 220, 210, 120), grow=26)
    rim.paste((0, 0, 0, 0), (0, 0), mask)
    _blurred(img, rim, 12)
    p = _Pen(img)
    # feeds from the ground
    lines = _layer(img)
    lp = _Pen(lines)
    for x in range(560, 1400, 120):
        lp.line([(x, 1000), (x, H)], fill=(90, 220, 210, 160), width=4)
    _blurred(img, lines, 4)
    img.alpha_composite(lines)
    _leds(img, p, spots, r=3, halo=8)
    return _done(img, 79)


def blue_server_lights():
    """Blue server lights: the fronts of servers up close in the dark, rows
    of small blue lights and their soft glow, the far ones out of focus."""
    rnd = random.Random(5819)
    img = _canvas((6, 8, 16), (4, 6, 12))
    # far, out of focus: big soft blue dots
    far = _layer(img)
    fp = _Pen(far)
    for _ in range(140):
        x, y, r = rnd.randint(0, W), rnd.randint(0, H), rnd.randint(14, 40)
        fp.ellipse((x - r, y - r, x + r, y + r), fill=(60, 120, 255, rnd.randint(40, 110)))
    _blurred(img, far, 10)
    p = _Pen(img)
    # near: three server fronts, slanted, with rows of sharp lights
    spots = []
    for s in range(3):
        y0 = 700 + s * 190
        p.polygon([(0, y0), (W, y0 - 260), (W, y0 - 120), (0, y0 + 150)], fill=(18, 20, 28, 255))
        for k in range(60):
            t = k / 59
            x = 60 + t * (W - 120)
            y = y0 + 40 - t * 250
            if rnd.random() < 0.75:
                spots.append((x, y, (70, 150, 255) if rnd.random() < 0.9 else (140, 230, 255)))
        for g in range(30):
            t = g / 29
            x = 40 + t * (W - 80)
            p.line([(x, y0 + 70 - t * 250), (x + 26, y0 + 70 - t * 250 - 3)], fill=(34, 38, 50, 255), width=4)
    _leds(img, p, spots, r=4, halo=14)
    return _done(img, 80)


def modern_data_center():
    """Modern data center: a bright, clean hall with long rows of white racks
    behind glass, light strips in the ceiling and a polished floor."""
    rnd = random.Random(5820)
    img = _canvas((214, 222, 230), (188, 196, 204))
    p = _Pen(img)
    vx, vy = 1500, 520   # vanishing point, off to the right
    # floor
    p.polygon([(0, 760), (vx, vy + 40), (W, vy + 60), (W, H), (0, H)], fill=(226, 230, 234, 255))
    for i in range(1, 16):
        x = -1600 + i * 300
        p.line([(vx, vy + 40), (x, H)], fill=(206, 212, 218, 255), width=2)
    # ceiling light strips
    for i in range(3):
        y = 60 + i * 120
        p.polygon([(0, y), (0, y + 30), (vx, vy - 200 + i * 20), (vx, vy - 204 + i * 20)], fill=(255, 255, 255, 255))
    # two rows of racks, receding to the vanishing point
    spots = []
    for row, (top0, bot0) in enumerate(((180, 820), (300, 700))):
        n = 12
        for r in range(n):
            t0, t1 = (r / n) ** 0.7, ((r + 1) / n) ** 0.7
            xa, xb = -40 + (vx - 40) * t0 if row == 0 else 900 + (vx - 900) * t0, -40 + (vx - 40) * t1 if row == 0 else 900 + (vx - 900) * t1
            ta = top0 + (vy - 160 - top0) * t0
            tb = top0 + (vy - 160 - top0) * t1
            ba = bot0 + (vy + 40 - bot0) * t0
            bb = bot0 + (vy + 40 - bot0) * t1
            if row == 1 and r == 0:
                pass
            p.polygon([(xa, ta), (xb, tb), (xb, bb), (xa, ba)], fill=(244, 246, 248, 255), outline=(170, 178, 188, 255), width=3)
            p.polygon([(xa + (xb - xa) * 0.1, ta + (tb - ta) * 0.1 + 14 * (1 - t0)), (xb - (xb - xa) * 0.1, tb - (tb - ta) * 0.1 + 14 * (1 - t1)),
                       (xb - (xb - xa) * 0.1, bb - 14 * (1 - t1)), (xa + (xb - xa) * 0.1, ba - 14 * (1 - t0))], fill=(40, 52, 66, 255))
            for u in range(10):
                f = (u + 0.5) / 10
                x = xa + (xb - xa) * 0.3
                y = ta + (ba - ta) * f
                if rnd.random() < 0.7:
                    spots.append((x, y, (60, 200, 255) if rnd.random() < 0.8 else (90, 230, 150)))
    _leds(img, p, spots, r=3, halo=8)
    return _done(img, 81)


ORIGINALS = {
    "orange-glow": orange_glow,
    "raspberry-pi": raspberry_pi,
    # Task 58: pictures that were a copy of another preset's picture
    "apps-api": api_services,
    "apps-cloud-services": cloud_services,
    "apps-microservices": microservices,
    "container-yard": container_yard,
    "motherboard": motherboard,
    "network-equipment": network_equipment,
    "ship-deck": ship_deck,
    "storage-cables": storage_cables,
    "storage-cloud": cloud_storage,
    "storage-server-rack": server_aisle,
    "tech-desk": tech_desk,
    # Task 58: photos that didn't show their name (or showed a brand)
    "blue-cables": blue_cables,
    "connected-living": connected_living,
    "container-stack": container_stack,
    "home-office": home_office,
    "red-containers": red_containers,
    "storage-nas": nas,
    "voice-assistant": voice_assistant,
    # Task 58: a new picture for "Modern smart home", which showed another preset's
    "modern-smart-home": modern_smart_home,
    # Task 58 fix round 1: entries that showed another entry's picture under
    # another name now have their own
    "blue-server-lights": blue_server_lights,
    "cloud-infrastructure": cloud_infrastructure,
    "home-server-rack": home_server_rack,
    "modern-data-center": modern_data_center,
    "server-room": server_room,
}
