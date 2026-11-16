"""Original background pictures drawn by code (no photo, no outside source),
for presets that never had a picture of their own. Imported by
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


ORIGINALS = {
    "orange-glow": orange_glow,
    "raspberry-pi": raspberry_pi,
}
