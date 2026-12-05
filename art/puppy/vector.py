#!/usr/bin/env python3
"""TransReader's vector puppy: the hand-drawn alternative to ref/.

Writes puppy-symbol.svg and the two app-icon variants beside this file, and
renders the alternates into vector/ so it never clobbers the shipped icons.

Run from this directory: python3 vector.py
"""
import math, os, subprocess

ROOT = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.abspath(os.path.join(ROOT, "..", ".."))

INK = "#2C2A25"
CREAM = "#FAF3E4"
CREAM_TOP = "#FFFCF4"
CREAM_BOTTOM = "#EFE1C9"
BLUE_TOP = "#3D6480"
BLUE_BOTTOM = "#20394A"
TERRACOTTA = "#D98052"
TERRACOTTA_DARK = "#C06438"
# the emoji-style puppy: golden fur, chocolate ears
GOLD_TOP = "#FDEBCB"
GOLD_BOTTOM = "#EEC084"
EAR_BROWN = "#9A633E"
FACE_DARK = "#33251A"
TONGUE_EMOJI = "#E8795C"

# --- the mark, on a 96 unit grid -------------------------------------------

HEAD = ("M 48 24 C 62 24 70 33 71 46 C 71.5 56 67.5 64 61 68.5 "
        "C 56.5 71.5 52.5 72.5 48 72.5 C 43.5 72.5 39.5 71.5 35 68.5 "
        "C 28.5 64 24.5 56 25 46 C 26 33 34 24 48 24 Z")

def ear(side):
    s = side
    return (f"M {48-17*s} 30 C {48-28*s} 25 {48-40*s} 32 {48-41.5*s} 44 "
            f"C {48-42.5*s} 54 {48-40*s} 66 {48-33.5*s} 73 "
            f"C {48-31.2*s} 76 {48-27.5*s} 75 {48-27*s} 71.5 "
            f"C {48-26.2*s} 64 {48-25*s} 54 {48-21*s} 46 "
            f"C {48-18.5*s} 41 {48-17*s} 35 {48-17*s} 30 Z")

EYES = ('<circle cx="39.5" cy="47.5" r="5.2"/>'
        '<circle cx="56.5" cy="47.5" r="5.2"/>')

NOSE = ('<path d="M 41.5 58 C 41.5 55.6 44 54.2 48 54.2 C 52 54.2 54.5 55.6 54.5 58 '
        'C 54.5 60.8 51.8 63.2 48 63.2 C 44.2 63.2 41.5 60.8 41.5 58 Z"/>')

MOUTH = ('<path d="M 48 63.4 L 48 66.6 M 48 66.6 C 45.4 69 42.8 68.6 41.8 67.2 '
         'M 48 66.6 C 50.6 69 53.2 68.6 54.2 67.2" stroke="currentColor" stroke-width="2.6" '
         'fill="none" stroke-linecap="round"/>')

TONGUE_D = ("M 43.4 64.6 C 43.4 64.6 43.4 77.4 48 77.4 "
            "C 52.6 77.4 52.6 64.6 52.6 64.6 Z")

def mark(fill, mouth=True, face_fill=None, eye_fill=None, tongue=None, ear_fill=None, muzzle=False, ids="k"):
    """The puppy as SVG.

    face_fill None cuts the eyes, nose and mouth out of the silhouette, the
    template style of the menu bar. A colour paints them on top instead, the
    way the app icon draws a face on the cream fur."""
    details = EYES + NOSE + (MOUTH if mouth else "")
    knock_detail = "" if face_fill else details
    knock = (f'<mask id="{ids}"><rect width="96" height="96" fill="white"/>'
             f'<g fill="black" color="black">{knock_detail}'
             f'<path d="{ear(1)}" fill="none" stroke="black" stroke-width="3.4"/>'
             f'<path d="{ear(-1)}" fill="none" stroke="black" stroke-width="3.4"/>'
             f'</g></mask>')
    body = (f'<g mask="url(#{ids})">'
            f'<g fill="{ear_fill or fill}"><path d="{ear(1)}"/><path d="{ear(-1)}"/></g>'
            f'<path d="{HEAD}" fill="{fill}"/></g>')
    overlay = ""
    if face_fill:
        overlay = f'<g fill="{face_fill}" color="{face_fill}">{details}</g>'
        if eye_fill:
            overlay += (f'<g fill="{eye_fill}">'
                        '<circle cx="37.7" cy="45.6" r="1.5"/>'
                        '<circle cx="54.7" cy="45.6" r="1.5"/></g>')
    t = ""
    if tongue:
        t = (f'<path d="{TONGUE_D}" fill="{tongue}"/>'
             f'<path d="M 48 68 L 48 74.6" stroke="{TERRACOTTA_DARK}" stroke-width="1.2" '
             f'stroke-linecap="round" opacity="0.55"/>')
    return knock + body + overlay + t

def symbol_svg():
    return f'''<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 96 96" width="96" height="96">
  <!-- TransReader puppy mark. Template image: one fill, transparent face. -->
  {mark("#000000", mouth=False)}
</svg>
'''

# --- app icon ---------------------------------------------------------------

def squircle(x=100, y=100, w=824, h=824, r=185, k=0.60):
    """macOS icon shape: a rounded square with a continuous, slightly
    squarer corner than a circular arc."""
    x2, y2 = x + w, y + h
    a = r * k
    return (f"M {x+r} {y} H {x2-r} "
            f"C {x2-r+a} {y} {x2} {y+r-a} {x2} {y+r} "
            f"V {y2-r} C {x2} {y2-r+a} {x2-r+a} {y2} {x2-r} {y2} "
            f"H {x+r} C {x+r-a} {y2} {x} {y2-r+a} {x} {y2-r} "
            f"V {y+r} C {x} {y+r-a} {x+r-a} {y} {x+r} {y} Z")

def app_icon_svg(emoji=False):
    sq = squircle()
    scale = 8.45
    tx = 512 - 48 * scale
    ty = 512 - 49.5 * scale      # optical centre a little below the middle
    return f'''<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1024 1024" width="1024" height="1024">
  <defs>
    <linearGradient id="bg" x1="0" y1="0" x2="0" y2="1">
      <stop offset="0" stop-color="{BLUE_TOP}"/>
      <stop offset="1" stop-color="{BLUE_BOTTOM}"/>
    </linearGradient>
    <radialGradient id="light" cx="0.3" cy="0.16" r="0.9">
      <stop offset="0" stop-color="#77A2BC" stop-opacity="0.32"/>
      <stop offset="0.55" stop-color="#77A2BC" stop-opacity="0.10"/>
      <stop offset="1" stop-color="#77A2BC" stop-opacity="0"/>
    </radialGradient>
    <linearGradient id="fur" x1="0" y1="0" x2="0" y2="1">
      <stop offset="0" stop-color="{GOLD_TOP if emoji else CREAM_TOP}"/>
      <stop offset="0.62" stop-color="{CREAM if not emoji else "#F4D3A0"}"/>
      <stop offset="1" stop-color="{GOLD_BOTTOM if emoji else CREAM_BOTTOM}"/>
    </linearGradient>
    <filter id="shadow" x="-40%" y="-40%" width="180%" height="180%">
      <feDropShadow dx="0" dy="2.6" stdDeviation="3.4" flood-color="#0A1720" flood-opacity="1"/>
    </filter>
    <filter id="soft" x="-60%" y="-60%" width="220%" height="220%">
      <feGaussianBlur stdDeviation="10"/>
    </filter>
    <path id="icon-shape" d="{sq}"/>
    <clipPath id="icon-clip"><use href="#icon-shape"/></clipPath>
  </defs>

  <g clip-path="url(#icon-clip)">
    <use href="#icon-shape" fill="url(#bg)"/>
    <rect width="1024" height="1024" fill="url(#light)"/>

    <!-- a faint halo keeps the face from floating on the flat gradient -->
    <circle cx="512" cy="500" r="330" fill="#F6EDDD" opacity="0.055"/>

    <g transform="translate({tx:.2f},{ty:.2f}) scale({scale})">
      <!-- shadow of the silhouette alone -->
      <g filter="url(#shadow)" fill="#0A1720" opacity="0.30">
        <path d="{ear(1)}"/><path d="{ear(-1)}"/><path d="{HEAD}"/>
      </g>
    </g>
    <g transform="translate({tx:.2f},{ty:.2f}) scale({scale})">
      {mark("url(#fur)", mouth=True, face_fill=(FACE_DARK if emoji else INK),
            eye_fill=("#FFF6E6" if emoji else CREAM),
            tongue=(TONGUE_EMOJI if emoji else TERRACOTTA),
            ear_fill=(EAR_BROWN if emoji else None), muzzle=emoji)}
      <!-- blush -->
      <ellipse cx="35" cy="56" rx="6.2" ry="4" fill="{(TONGUE_EMOJI if emoji else TERRACOTTA)}" opacity="0.22" filter="url(#soft)"/>
      <ellipse cx="61" cy="56" rx="6.2" ry="4" fill="{(TONGUE_EMOJI if emoji else TERRACOTTA)}" opacity="0.22" filter="url(#soft)"/>
    </g>

    <!-- inner rim light, the way macOS icons catch light at the top -->
    <use href="#icon-shape" fill="none" stroke="#FFFFFF" stroke-opacity="0.13" stroke-width="2"/>
  </g>
</svg>
'''

def main():
    sym = os.path.join(ROOT, "puppy-symbol.svg")
    app = os.path.join(ROOT, "app-icon.svg")
    emoji = os.path.join(ROOT, "app-icon-emoji.svg")
    open(sym, "w").write(symbol_svg())
    open(app, "w").write(app_icon_svg())
    open(emoji, "w").write(app_icon_svg(emoji=True))

    out = os.path.join(ROOT, "vector")
    os.makedirs(out, exist_ok=True)
    # menu bar: 36 px template image, 2x of the 18 points MyGo draws it at
    subprocess.run(["rsvg-convert", "-w", "36", "-h", "36", sym,
                    "-o", os.path.join(out, "tray.png")], check=True)
    # macOS app icon: 1024 px, the build turns it into AppIcon.icns.
    # The Dock icon wears the emoji coat; app-icon.svg keeps the cream one.
    subprocess.run(["rsvg-convert", "-w", "1024", "-h", "1024", emoji,
                    "-o", os.path.join(out, "icon.png")], check=True)

if __name__ == "__main__":
    main()
