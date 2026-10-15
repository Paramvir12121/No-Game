"""Draws the No-Game icon: a game controller struck through, on a violet tile.

Writes assets/icon.png (512), assets/icon-256.png, assets/icon-tray.png (64)
and assets/icon.ico. The small sizes (16-32 px, and the tray icon) use a
simpler drawing: a bigger controller, a thicker slash and fewer buttons, so
it still reads at taskbar and tray size. Needs Pillow:

    python3 build/icon/make_icon.py
    make resources   # puts the new icon in the Windows .exe
"""
import math
import os

from PIL import Image, ImageChops, ImageDraw, ImageFilter

S = 1024  # drawn at 1024 px, scaled down for smooth edges
INK = (250, 248, 255)
VIOLET_L = (160, 124, 240)
PINK = (236, 112, 176)
TILE_A, TILE_B = (84, 52, 140), (28, 16, 50)


def gradient(c1, c2, angle):
    """A linear gradient from c1 to c2 along angle (degrees)."""
    a = math.radians(angle)
    dx, dy = math.cos(a), math.sin(a)
    lo = min(0, dx * S) + min(0, dy * S)
    hi = max(0, dx * S) + max(0, dy * S)
    t = Image.new("L", (S, S))
    tp = t.load()
    for y in range(S):
        for x in range(S):
            tp[x, y] = int((x * dx + y * dy - lo) / (hi - lo) * 255)
    return Image.composite(Image.new("RGBA", (S, S), c2 + (255,)), Image.new("RGBA", (S, S), c1 + (255,)), t)


def rounded(pad, radius):
    m = Image.new("L", (S, S), 0)
    ImageDraw.Draw(m).rounded_rectangle((pad, pad, S - pad, S - pad), radius=radius, fill=255)
    return m


def paint(img, mask, fill):
    layer = fill if isinstance(fill, Image.Image) else Image.new("RGBA", (S, S), fill + (255,))
    img.paste(layer, (0, 0), mask)


def glow(img, mask, color, radius, strength):
    g = mask.filter(ImageFilter.GaussianBlur(radius)).point(lambda v: min(255, v * strength // 255))
    paint(img, g, color)


def tile(simple):
    pad = 16 if simple else 40
    radius = int((S - 2 * pad) * 0.235)
    img = Image.new("RGBA", (S, S), (0, 0, 0, 0))
    img.paste(gradient(TILE_A, TILE_B, 120), (0, 0), rounded(pad, radius))
    if not simple:
        # a faint glass sheen and rim, like the app's panels
        sheen = Image.new("L", (S, S), 0)
        ImageDraw.Draw(sheen).ellipse((-S * 0.2, -S * 0.75, S * 1.2, S * 0.45), fill=13)
        sheen = ImageChops.multiply(sheen, rounded(pad, radius))
        paint(img, sheen, INK)
        rim = Image.new("RGBA", (S, S), (0, 0, 0, 0))
        ImageDraw.Draw(rim).rounded_rectangle((pad + 2, pad + 2, S - pad - 2, S - pad - 2), radius=radius,
                                              outline=(255, 255, 255, 40), width=6)
        img = Image.alpha_composite(img, rim)
    return img


def icon(simple=False):
    img = tile(simple)
    k = 1.22 if simple else 1.0  # the small icon draws the controller bigger
    cx, cy = S / 2, S / 2 + 20 * k

    def P(x, y):
        return cx + x * k, cy + y * k

    body = Image.new("L", (S, S), 0)
    d = ImageDraw.Draw(body)
    d.rounded_rectangle((*P(-280, -150), *P(280, 90)), radius=int(130 * k), fill=255)
    d.ellipse((*P(-330, -90), *P(-110, 200)), fill=255)
    d.ellipse((*P(110, -90), *P(330, 200)), fill=255)

    holes = Image.new("L", (S, S), 0)
    h = ImageDraw.Draw(holes)
    arm, thick = (80, 28) if simple else (70, 22)
    px, py = P(-165, -25)
    h.rounded_rectangle((px - arm * k, py - thick * k, px + arm * k, py + thick * k), radius=int(10 * k), fill=255)
    h.rounded_rectangle((px - thick * k, py - arm * k, px + thick * k, py + arm * k), radius=int(10 * k), fill=255)
    buttons = ((165, -10),) if simple else ((165, -65), (225, -10), (105, -10), (165, 45))
    br = 46 if simple else 27
    for bx, by in buttons:
        x, y = P(bx, by)
        h.ellipse((x - br * k, y - br * k, x + br * k, y + br * k), fill=255)
    body = ImageChops.subtract(body, holes)

    # the slash, with a gap cut in the controller around it
    a, b = P(-270, -300), P(270, 270)
    width, gap = (96, 170) if simple else (62, 150)
    cut = Image.new("L", (S, S), 0)
    ImageDraw.Draw(cut).line((*P(-300, -330), *P(300, 300)), fill=255, width=int(gap * k))
    body = ImageChops.subtract(body, cut)
    paint(img, body, INK)

    slash = Image.new("L", (S, S), 0)
    sd = ImageDraw.Draw(slash)
    w = int(width * k)
    sd.line((a, b), fill=255, width=w)
    for x, y in (a, b):
        sd.ellipse((x - w / 2, y - w / 2, x + w / 2, y + w / 2), fill=255)
    if not simple:
        glow(img, slash, PINK, 26, 140)
    paint(img, slash, gradient(PINK, VIOLET_L, 45))
    return img


def main():
    root = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..")
    out = os.path.join(root, "assets")
    full, small = icon(False), icon(True)
    size = lambda im, n: im.resize((n, n), Image.LANCZOS)
    size(full, 512).save(os.path.join(out, "icon.png"), optimize=True)
    size(full, 256).save(os.path.join(out, "icon-256.png"), optimize=True)
    size(small, 64).save(os.path.join(out, "icon-tray.png"), optimize=True)
    ico = [size(small, n) for n in (16, 24, 32)] + [size(full, n) for n in (48, 64, 128, 256)]
    ico[-1].save(os.path.join(out, "icon.ico"), sizes=[im.size for im in ico], append_images=ico[:-1])


if __name__ == "__main__":
    main()
