#!/usr/bin/env python3
"""Generate every NetbirdWatcher icon from one vector definition.

Outputs:
  assets/logo.svg, assets/logo-appicon.svg          (source art)
  internal/icons/*.png                              (embedded tray icons)
  assets/appicon-1024.png, assets/NetbirdWatcher.icns  (macOS app icon; icns only on macOS)
  assets/netbirdwatcher.ico                            (Windows exe icon)

Requires rsvg-convert (librsvg). Run from the repo root: python3 scripts/gen-icons.py
"""
import os
import shutil
import struct
import subprocess
import sys
import tempfile

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
ASSETS = os.path.join(ROOT, "assets")
ICONS = os.path.join(ROOT, "internal", "icons")

# --- Geometry (64x64 grid, bird seen from the front holding binoculars to its eyes) ---
BODY = "M32 9 C46 9 53 21 53 36 C53 50 44 59 32 59 C20 59 11 50 11 36 C11 21 18 9 32 9 Z"
TUFT = "M28.5 11 C28 6 30 3 33 1.5 C32.5 4.5 34 7 36 10 Z"
WING_L = "M12.5 34 C7 39 7 47 13 53 C14 46 15 41 17 37 Z"
WING_R = "M51.5 34 C57 39 57 47 51 53 C50 46 49 41 47 37 Z"
BEAK = "M28.5 37.5 L35.5 37.5 L32 44 Z"
BELLY = "M32 40 C42 40 48 47 47 54 C44 60 38 61 32 61 C26 61 20 60 17 54 C16 47 22 40 32 40 Z"
FEET = "M26 58 L25 62.5 M28 58 L28 62.5 M36 58 L36 62.5 M38 58 L39 62.5"
LENS_L, LENS_R, LENS_Y, LENS_R_OUT, LENS_R_IN = 22, 42, 26, 10, 5.6
BRIDGE = (28, 22.5, 8, 7)  # x, y, w, h


def binocular_shapes(outset=0.0):
    """Binocular silhouette (two barrels + bridge), optionally grown by outset."""
    x, y, w, h = BRIDGE
    r = LENS_R_OUT + outset
    return (
        f'<circle cx="{LENS_L}" cy="{LENS_Y}" r="{r}"/>'
        f'<circle cx="{LENS_R}" cy="{LENS_Y}" r="{r}"/>'
        f'<rect x="{x - outset}" y="{y - outset}" width="{w + 2 * outset}" height="{h + 2 * outset}" rx="2"/>'
    )


def lens_holes_path():
    """Even-odd path: barrels with transparent glass (for monochrome icons)."""
    def circle(cx, cy, r):
        return f"M{cx - r} {cy} a{r} {r} 0 1 0 {2 * r} 0 a{r} {r} 0 1 0 {-2 * r} 0 Z"
    x, y, w, h = BRIDGE
    outer = circle(LENS_L, LENS_Y, LENS_R_OUT) + circle(LENS_R, LENS_Y, LENS_R_OUT)
    holes = circle(LENS_L, LENS_Y, LENS_R_IN) + circle(LENS_R, LENS_Y, LENS_R_IN)
    bridge = f"M{x} {y} h{w} v{h} h{-w} Z"
    return outer, holes, bridge


def mono_svg(color="#000", opacity=1.0, size=64, simple=False):
    """Single-colour silhouette. Glass, beak and a gap around the binoculars are transparent."""
    outer, holes, bridge = lens_holes_path()
    gap = 3.0 if simple else 2.2
    extras = "" if simple else f'<path d="{WING_L}"/><path d="{WING_R}"/>'
    feet = "" if simple else f'<path d="{FEET}" stroke="{color}" stroke-width="2.4" stroke-linecap="round" fill="none"/>'
    vb = "3.5 1 57 57" if simple else "0 0 64 64"
    return f'''<svg xmlns="http://www.w3.org/2000/svg" width="{size}" height="{size}" viewBox="{vb}">
<defs><mask id="m" maskUnits="userSpaceOnUse" x="0" y="0" width="64" height="64">
<rect width="64" height="64" fill="#fff"/>
<g fill="#000">{binocular_shapes(gap)}<path d="{BEAK}"/></g>
</mask></defs>
<g fill="{color}" opacity="{opacity}">
<g mask="url(#m)"><path d="{BODY}"/><path d="{TUFT}"/>{extras}</g>
<path fill-rule="evenodd" d="{outer}{holes}"/><path d="{bridge}"/>{feet}
</g></svg>'''


PAL = dict(
    body="#2E6F95", body_dark="#1F4E6B", belly="#E8F1F5", beak="#F5A623",
    bino="#20262E", bino_hi="#3A4552", glass="#7FD4FF", glint="#FFFFFF", feet="#F5A623",
)


def color_bird(p=PAL):
    return f'''
<path d="{FEET}" stroke="{p['feet']}" stroke-width="2.4" stroke-linecap="round" fill="none"/>
<path d="{WING_L}" fill="{p['body_dark']}"/><path d="{WING_R}" fill="{p['body_dark']}"/>
<path d="{TUFT}" fill="{p['body_dark']}"/>
<path d="{BODY}" fill="{p['body']}"/>
<clipPath id="bodyclip"><path d="{BODY}"/></clipPath>
<path d="{BELLY}" fill="{p['belly']}" clip-path="url(#bodyclip)"/>
<path d="{BEAK}" fill="{p['beak']}" stroke="#C77C0E" stroke-width="0.8" stroke-linejoin="round"/>
<g fill="{p['bino']}">{binocular_shapes()}</g>
<g fill="none" stroke="{p['bino_hi']}" stroke-width="1.2">
<circle cx="{LENS_L}" cy="{LENS_Y}" r="{LENS_R_OUT - 1.6}"/><circle cx="{LENS_R}" cy="{LENS_Y}" r="{LENS_R_OUT - 1.6}"/></g>
<circle cx="{LENS_L}" cy="{LENS_Y}" r="{LENS_R_IN}" fill="{p['glass']}"/>
<circle cx="{LENS_R}" cy="{LENS_Y}" r="{LENS_R_IN}" fill="{p['glass']}"/>
<circle cx="{LENS_L - 2}" cy="{LENS_Y - 2}" r="1.6" fill="{p['glint']}"/>
<circle cx="{LENS_R - 2}" cy="{LENS_Y - 2}" r="1.6" fill="{p['glint']}"/>'''


def color_svg(size=64):
    return f'<svg xmlns="http://www.w3.org/2000/svg" width="{size}" height="{size}" viewBox="0 0 64 64">{color_bird()}</svg>'


def appicon_svg(size=1024):
    # macOS-style rounded square: 824/1024 content box with 100px margin.
    return f'''<svg xmlns="http://www.w3.org/2000/svg" width="{size}" height="{size}" viewBox="0 0 1024 1024">
<defs><linearGradient id="bg" x1="0" y1="0" x2="0" y2="1">
<stop offset="0" stop-color="#9BE3F5"/><stop offset="1" stop-color="#2B8FB8"/></linearGradient></defs>
<rect x="100" y="100" width="824" height="824" rx="185" fill="url(#bg)"/>
<ellipse cx="512" cy="840" rx="250" ry="34" fill="#000" opacity="0.12"/>
<g transform="translate(192 168) scale(10)">{color_bird()}</g>
</svg>'''


def render(svg, out, size):
    with tempfile.NamedTemporaryFile("w", suffix=".svg", delete=False) as f:
        f.write(svg)
        tmp = f.name
    try:
        subprocess.run(["rsvg-convert", "-w", str(size), "-h", str(size), "-o", out, tmp], check=True)
    finally:
        os.unlink(tmp)


def write_ico(pngs, out):
    """ICO container with embedded PNG images (supported since Windows Vista)."""
    datas = [open(p, "rb").read() for _, p in pngs]
    header = struct.pack("<HHH", 0, 1, len(pngs))
    offset = 6 + 16 * len(pngs)
    entries = b""
    for (size, _), data in zip(pngs, datas):
        dim = 0 if size >= 256 else size
        entries += struct.pack("<BBBBHHII", dim, dim, 0, 0, 1, 32, len(data), offset)
        offset += len(data)
    with open(out, "wb") as f:
        f.write(header + entries + b"".join(datas))


def main():
    if not shutil.which("rsvg-convert"):
        sys.exit("rsvg-convert not found (brew install librsvg / apt install librsvg2-bin)")
    os.makedirs(ASSETS, exist_ok=True)
    os.makedirs(ICONS, exist_ok=True)

    open(os.path.join(ASSETS, "logo.svg"), "w").write(color_svg(512))
    open(os.path.join(ASSETS, "logo-appicon.svg"), "w").write(appicon_svg())
    open(os.path.join(ASSETS, "logo-mono.svg"), "w").write(mono_svg(size=512))

    # Tray icons. macOS uses template (alpha-only) images; others use colour.
    variants = {
        "template": mono_svg("#000", simple=True),
        "template-dim": mono_svg("#000", 0.7, simple=True),
        "color": color_svg(),
        "warn": mono_svg("#F59E0B", simple=True),
        "critical": mono_svg("#EF4444", simple=True),
        "inactive": mono_svg("#9CA3AF", simple=True),
    }
    for name, svg in variants.items():
        for size in (16, 32, 64):
            render(svg, os.path.join(ICONS, f"{name}-{size}.png"), size)

    render(appicon_svg(), os.path.join(ASSETS, "appicon-1024.png"), 1024)

    with tempfile.TemporaryDirectory() as td:
        ico_parts = []
        for s in (16, 32, 48, 64, 128, 256):
            p = os.path.join(td, f"ico-{s}.png")
            render(appicon_svg(), p, s)
            ico_parts.append((s, p))
        write_ico(ico_parts, os.path.join(ASSETS, "netbirdwatcher.ico"))

        if shutil.which("iconutil"):
            iconset = os.path.join(td, "NetbirdWatcher.iconset")
            os.makedirs(iconset)
            for s in (16, 32, 128, 256, 512):
                render(appicon_svg(), os.path.join(iconset, f"icon_{s}x{s}.png"), s)
                render(appicon_svg(), os.path.join(iconset, f"icon_{s}x{s}@2x.png"), s * 2)
            subprocess.run(["iconutil", "-c", "icns", iconset, "-o", os.path.join(ASSETS, "NetbirdWatcher.icns")], check=True)
    print("icons generated")


if __name__ == "__main__":
    main()
