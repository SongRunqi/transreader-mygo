#!/usr/bin/env python3
"""Install the chosen pair of reference drawings.

  resources/tray.png  the white line-art puppy, cut to a black+alpha template
                      at 36 px, 2x the 18 pt MyGo draws it at
  resources/icon.png  the flat colour puppy, cropped and masked into the
                      macOS squircle on a 1024 canvas
"""
import base64, os, subprocess, sys, tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
ART = os.path.dirname(HERE)
REPO = os.path.abspath(os.path.join(ART, "..", ".."))
sys.path.insert(0, ART)
import vector

def menu():
    subprocess.run([
        "magick", os.path.join(HERE, "line-source.jpeg"),
        "-colorspace", "gray", "-threshold", "50%", "-negate",
        "-morphology", "Dilate", "Disk:16",
        "-alpha", "copy", "-channel", "RGB", "-fill", "black", "-colorize", "100",
        "-trim", "+repage", "-bordercolor", "none", "-border", "60",
        "-resize", "34x34", "-background", "none", "-gravity", "center",
        "-extent", "36x36", "-colorspace", "sRGB", "-type", "TrueColorAlpha",
        os.path.join(REPO, "resources", "tray.png"),
    ], check=True)

def dock():
    work = tempfile.mkdtemp(prefix="transreader-icon-")
    crop = os.path.join(work, "dock-824.png")
    subprocess.run([
        "magick", os.path.join(HERE, "color-source.jpeg"),
        "-crop", "1450x1450+289+305", "+repage",
        "-resize", "824x824", crop,
    ], check=True)
    data = base64.b64encode(open(crop, "rb").read()).decode()
    sq = vector.squircle()
    svg = f'''<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">
  <defs><clipPath id="c"><path d="{sq}"/></clipPath></defs>
  <image href="data:image/png;base64,{data}" x="100" y="100" width="824" height="824"
         preserveAspectRatio="xMidYMid slice" clip-path="url(#c)"/>
  <path d="{sq}" fill="none" stroke="#FFFFFF" stroke-opacity="0.12" stroke-width="2"/>
</svg>'''
    wrap = os.path.join(work, "dock-wrap.svg")
    open(wrap, "w").write(svg)
    subprocess.run(["rsvg-convert", "-w", "1024", "-h", "1024", wrap,
                    "-o", os.path.join(REPO, "resources", "icon.png")], check=True)

def main():
    menu()
    dock()

if __name__ == "__main__":
    main()
