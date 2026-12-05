# TransReader puppy mark

![The pair](ref/pair.png)

The app ships two drawings of the same puppy:

- **Menu bar** — a white line-art glyph, thresholded to black + alpha at 36 px.
  MyGo scales it to 18 pt and macOS tints it.
- **Dock** — a flat-colour illustration, cropped and masked into the macOS
  squircle at 1024 px.

The drawings are in `ref/`. `build.py` installs them into `resources/`.
`vector.py` is the earlier hand-drawn vector puppy, kept as an alternative.

| File | What it is |
| --- | --- |
| `ref/line-source.jpeg` | 2048 px white-background line art: the menu bar source. |
| `ref/color-source.jpeg` | 2048 px flat-colour illustration: the Dock source. |
| `ref/install.py` | Cuts the line art to a template and the colour art to a squircle. |
| `ref/pair.png` | The two together, plus the 18 pt template on light and dark bars. |
| `puppy-symbol.svg` | The vector alternative, one black fill on transparent. |
| `app-icon.svg` | The vector alternative, cream coat on an ink-blue squircle. |
| `app-icon-emoji.svg` | The vector alternative, golden coat. |
| `vector.py` | Renders the vector alternatives into `vector/`. |

```bash
python3 build.py      # resources/tray.png and resources/icon.png
python3 vector.py     # vector/tray.png and vector/icon.png (not shipped)
```

## How the pair is made

- **Menu bar.** The line art is pure black on white, so a 50% threshold cuts it
  cleanly (no checkerboard to fight). It is trimmed, padded with transparency,
  fitted into a 34 px box and centred on a 36 × 36 canvas: content is 30 × 22,
  about 1.1 px per stroke at 36 px. No mouth is removed — it still reads.
- **Dock.** The colour art is cropped 1450 px square starting at (289, 305) to
  centre the head and keep the cast shadow, resized to 824, then clipped to the
  squircle (r 185, k 0.60) on 1024. A 2 px white rim at 12% catches the light.
  The head fills about 71% of the icon width.
- **Why not one drawing?** The menu bar needs a monochrome template that reads
  at 18 pt; the Dock can afford colour, shading and a muzzle. Trying to force
  one bitmap to do both is what made earlier drafts fail.

## Colour

| Role | Value |
| --- | --- |
| Line art ink | `#1C1C1C` |
| Face | `#F1B38C` |
| Muzzle | `#F7D2B5` |
| Ears | `#8E6758` |
| Background | `#E2C29C` |
| Vector ink / blue / gold | `#2C2A25` / `#3D6480` / `#EEC084` |

## The vector alternative

Drawn on a 96-unit grid: head 46 units wide, ears out to 82, eyes at 47.5,
nose at 58. The menu version is a filled silhouette with the eyes and nose cut
out; the Dock versions are the same silhouette in cream or gold on a slate
blue squircle. It remains in the repo as a fallback if the reference pair ever
needs replacing.
