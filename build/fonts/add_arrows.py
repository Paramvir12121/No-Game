#!/usr/bin/env python3
"""Adds the arrows No-Game's text uses (← ↑ → ↓) to its copies of Atkinson
Hyperlegible, which has none.

Why: with Atkinson as the app font, Fyne draws a missing arrow from its
symbol font, and the space after it too, which that font lacks: "45 → 30"
showed as "45 →� 30". With the arrows in Atkinson, nothing falls back.

The arrows are IBM Plex Sans's (assets/fonts, the matching weight and
slant), scaled from its cap height to Atkinson's so they sit with its
letters, without its hinting. (The files shipped got Inter's, the app's
font then; Inter is no longer in assets/fonts.) Both fonts are under the
SIL Open Font License 1.1, and Atkinson has no Reserved Font Name, so the
result keeps Atkinson's name and stays under the OFL
(assets/fonts/AtkinsonHyperlegible-OFL.txt). Only Atkinson is changed:
Plex's name is reserved, but its outlines may be used.

Run from the repository root; it changes assets/fonts in place, and a
font that has the arrows already is left as it is:

    pip install fonttools
    python3 build/fonts/add_arrows.py
"""

import copy
import os
import sys

from fontTools.ttLib import TTFont
from fontTools.ttLib.tables import ttProgram

ARROWS = {0x2190: "arrowleft", 0x2191: "arrowup", 0x2192: "arrowright", 0x2193: "arrowdown"}

# Each Atkinson style and the IBM Plex Sans style its arrows come from.
PAIRS = {
    "AtkinsonHyperlegible-Regular.ttf": "IBMPlexSans-Regular.ttf",
    "AtkinsonHyperlegible-Bold.ttf": "IBMPlexSans-SemiBold.ttf",
    "AtkinsonHyperlegible-Italic.ttf": "IBMPlexSans-Italic.ttf",
    "AtkinsonHyperlegible-BoldItalic.ttf": "IBMPlexSans-SemiBoldItalic.ttf",
}

FONTS = os.path.join("assets", "fonts")


def add_arrows(dst_path, src_path):
    dst, src = TTFont(dst_path), TTFont(src_path)
    cmap = dst.getBestCmap()
    todo = [cp for cp in ARROWS if cp not in cmap]
    if not todo:
        print(f"{dst_path}: has the arrows already")
        return
    scale = dst["OS/2"].sCapHeight / src["OS/2"].sCapHeight
    src_cmap = src.getBestCmap()
    order = dst.getGlyphOrder()
    for cp in todo:
        name = ARROWS[cp]
        while name in order:
            name += ".ng"
        g = copy.deepcopy(src["glyf"][src_cmap[cp]])
        if g.isComposite():
            sys.exit(f"{src_path}: U+{cp:04X} is a composite glyph; this script copies simple ones")
        g.coordinates.scale((scale, scale))
        g.coordinates.toInt()
        g.program = ttProgram.Program()  # the source's hints don't fit the new outline
        g.program.fromBytecode(b"")
        order.append(name)
        dst.setGlyphOrder(order)
        dst["glyf"][name] = g
        g.recalcBounds(dst["glyf"])
        advance = round(src["hmtx"][src_cmap[cp]][0] * scale)
        dst["hmtx"][name] = (advance, g.xMin)
        for table in dst["cmap"].tables:
            if table.isUnicode():
                table.cmap[cp] = name
    dst["maxp"].numGlyphs = len(order)
    dst.save(dst_path)
    print(f"{dst_path}: added {' '.join(chr(cp) for cp in todo)} (scale {scale:.3f})")


def main():
    for dst, src in PAIRS.items():
        add_arrows(os.path.join(FONTS, dst), os.path.join(FONTS, src))


if __name__ == "__main__":
    main()
