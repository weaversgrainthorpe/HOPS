# Screenshots

These images are used by the project [README.md](../../README.md), the [User
Guide](../../USER_GUIDE.md) and the GitHub Pages site ([docs/index.html](../index.html) and
[docs/compare.html](../compare.html)). All of them use the exact file names below.

## Capture from the Sample only

Every capture uses the **Sample** dashboard that a fresh install creates ([The
Sample](../../USER_GUIDE.md#the-sample) says what is on it, and how to get it back). Its addresses are
made-up (such as `nas.lan`) or well-known public sites, so there is nothing private to hide. Don't capture a real
dashboard.

Before capturing:

- Use a fresh install or a factory reset, signed in, with the default
  password already changed.
- Crop out the browser's address bar and tabs.
- Use the default theme unless a shot says otherwise.

## Files needed

A screenshot's caption is in both `README.md` and `docs/index.html`: change it in both, in the same words.

| File | What to capture | Shape |
|------|-----------------|-------|
| `dashboard-hero.png` | The Sample's **Home** tab on a desktop, in view mode, with its folders, the note at the bottom, and the background picture. This is the main shot and the video poster. | 16:9 landscape |
| `folders.png` | Open folders, nesting and folder shapes: the Sample's **Folders** tab (every **Look**, tabs on the left, centre and right), and *Lab* opened where it sits inside *Projects*. | About 4:3 |
| `edit-mode.png` | A dashboard in edit mode: the **Editing** badge in the top bar, the whole [toolbar](../../USER_GUIDE.md#the-toolbar) at the bottom, and two or more tiles ticked, with the ticked row (*3 ticked: 3 tiles* and its actions) showing in that toolbar, above its usual buttons. | 16:9 landscape |
| `edit-tile.png` | The tile dialog alone: **Tile type**, **Address**, **Away address (optional)**, **Name**, **Description**, **Icon** and **Size** visible. | Portrait (the dialog) |
| `icon-picker.png` | **Choose an icon** (from a tile's **Edit icon** › **Browse**): the Settings › Icons list, with a search typed (e.g. "prox"), *Found n of m* and the matches. | Portrait (the dialog) |
| `mobile.png` | The Sample on a phone ([Phone shot](#phone-shot-mobilepng) says how). | 9:19 portrait |
| `settings.png` | The Settings page, **Dashboards** open, showing the dashboard list with all its buttons, each row's included, and the whole [settings menu](../../USER_GUIDE.md#settings). | 16:10 landscape |
| `qr.png` | The QR code dialog for the Sample (**Settings › Dashboards**, the dashboard's QR button), with the dashboard name above the code and **Copy address**. | About 4:3 |
| `discovery.png` | **New discovery scan**: the addresses to scan (only the example `192.168.1.0/24`) and **Before you scan**, naming the example address `192.168.1.10`. The page normally shows this computer's own network and address: never publish those (the script gives the page the example ones). No scan is started, so nothing on any network is probed. | 16:10 landscape |

## How to capture

`scripts/demo-record/run.sh screenshots` (and `run.sh record` for the video)
captures every file above from a throwaway HOPS on the shipped Sample.
`scripts/demo-record/screenshots.mjs` holds the size of each picture. To
capture by hand instead, at about the same sizes:

### Desktop shots

1. Open HOPS in a browser.
2. Resize the window to the picture's size in `screenshots.mjs`.
3. Take the picture:
   - **macOS**: `Cmd+Shift+4`, then Space, then click the window.
   - **Linux GNOME**: `Shift+PrtScn` and drag, or use Flameshot.
   - **Windows**: `Win+Shift+S` and drag.

### Phone shot (`mobile.png`)

1. Open HOPS in Chrome or Firefox and open DevTools (F12).
2. Turn on the device toolbar (`Ctrl+Shift+M` / `Cmd+Shift+M`).
3. Pick iPhone 12 Pro or Pixel 5.
4. Capture just the device viewport.

## Demo recording

A short looping clip shows HOPS better than any still. The README uses the
GIF; the site uses the MP4 (with `dashboard-hero.png` as its poster).

| File | Format | Duration | Size |
|------|--------|----------|------|
| `demo.gif` | GIF, no audio | 30–45s | 720px wide, under about 5 MB |
| `demo.mp4` | MP4 (H.264), no audio | 30–45s | 1280×720 |

Both are the same recording, from the Sample.

### Suggested storyboard

What to show, in this order:

1. The Sample in view mode, with a folder opened inside another folder.
2. Edit mode: a few tiles ticked, then a folder made by dragging one tile
   onto another.
3. A tile added, with an icon chosen for it and an away address.
4. The dashboard saved, and **Home** / **Away** switched.

`run.sh record` plays these: each step and its timing is in
`scripts/demo-record/record.mjs`.

Use made-up addresses that never leave the machine (the recorder types
`.invalid` names and answers the tile dialog's address lookup itself).

### Capture tips

- **macOS**: `Cmd+Shift+5` → Record Selected Portion.
- **Linux**: [Peek](https://github.com/phw/peek) for GIF, [OBS](https://obsproject.com) for MP4.
- **Windows**: Xbox Game Bar (`Win+G`) or [ShareX](https://getsharex.com/).
- Hide the mouse cursor where you can, and cut dead time.
- Record large, then scale down and compress. Run the GIF through
  [gifski](https://gif.ski/).

## File size

Keep each PNG under about 500 KB. Run PNGs
through `pngquant` or [TinyPNG](https://tinypng.com/).
