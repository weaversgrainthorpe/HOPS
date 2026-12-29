# Screenshots

These images are used by the project [README.md](../../README.md) and the
GitHub Pages site ([docs/index.html](../index.html)). Both reference them by
the exact file names below.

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

| File | What to capture | Shape | Size the script makes |
|------|-----------------|-------|----------------|
| `dashboard-hero.png` | The Sample's **Home** tab on a desktop, in view mode, with its folders, the note at the bottom, and the background picture. This is the main shot and the video poster. | 16:9 landscape | 1920×1080 |
| `folders.png` | Open folders, nesting and folder shapes: the Sample's **Folders** tab (every **Look**, tabs on the left, centre and right), and *Lab* opened where it sits inside *Projects*. | About 4:3 | 1600×1190 |
| `edit-mode.png` | A dashboard in edit mode: the **Editing** badge in the top bar, the toolbar at the bottom (**Save**, **Discard**, **Undo**, **Redo**, **Add tile**, **Add folder**, **Add tab**, **Dashboard**), and two or more tiles ticked, with the ticked row (*3 ticked: 3 tiles* and its actions) showing in that toolbar, above its usual buttons. | 16:9 landscape | 1920×1080 |
| `edit-tile.png` | The tile dialog alone: **Tile type**, **Address**, **Away address (optional)**, **Name**, **Description**, **Icon** and **Size** visible. | Portrait (the dialog) | About 560px wide |
| `icon-picker.png` | **Choose an icon** (from a tile's **Edit icon** › **Browse**): the Settings › Icons list, with a search typed (e.g. "prox"), *Found n of m* and the matches. | Portrait (the dialog) | About 1000px wide |
| `mobile.png` | The Sample on a phone: use browser DevTools device emulation (iPhone 12 Pro or Pixel 5). | 9:19 portrait | 780×1688 (390×844 at double sharpness) |
| `settings.png` | The Settings page, **Dashboards** open, showing the dashboard list with its buttons and the settings menu (Dashboards with Add to HOPS bookmark, Dead links, Duplicates and Blocked status checks; Icons, Backgrounds, Global settings, Discovery, HOPS helpers, Backups, Database, Logs, Password, Factory reset, Sign out), and each dashboard row's buttons, including Tab order and Duplicate. | 16:10 landscape | 1440×900 |
| `qr.png` | The QR code dialog for the Sample (**Settings › Dashboards**, the dashboard's QR button), with the dashboard name above the code and **Copy address**. | About 4:3 | 1280×900 |
| `discovery.png` | **New discovery scan**: the addresses to scan (only the example `192.168.1.0/24`) and **Before you scan**, naming the example address `192.168.1.10`. The page normally shows this computer's own network and address: never publish those (the script gives the page the example ones). No scan is started, so nothing on any network is probed. | 16:10 landscape | 1440×900 |

## How to capture

`scripts/demo-record/run.sh screenshots` (and `run.sh record` for the video)
captures every file above from a throwaway HOPS on the shipped Sample. To
capture by hand instead, at about the same sizes:

### Desktop shots

1. Open HOPS in a browser.
2. Resize the window to the size in the table.
3. Capture just the page, not the browser frame:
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

1. **0–5 s**: the Sample in view mode. Open a folder inside a folder on the
   **Folders** tab (it opens where it sits), then click its name to close it.
2. **5–15 s**: on the **Homelab** tab, click the pencil. Tick three tiles to show the ticked row in the editing bar at the bottom,
   then press Esc. Drag one tile onto another and hold to make a folder,
   then click **Save** in its dialog.
3. **15–35 s**: **Add tile**: type a name, an away address and an address,
   click **Edit icon**, pick one, click **Save** in the icon editor, click
   **Create**, then **Save** in the toolbar.
4. **35–45 s**: leave edit mode and flip **Home** / **Away**.

Use made-up addresses that never leave the machine (the recorder types
`.invalid` names and answers the tile dialog's address lookup itself).

`run.sh record` follows this storyboard. Keep the clip at 45 s or less.

### Capture tips

- **macOS**: `Cmd+Shift+5` → Record Selected Portion.
- **Linux**: [Peek](https://github.com/phw/peek) for GIF, [OBS](https://obsproject.com) for MP4.
- **Windows**: Xbox Game Bar (`Win+G`) or [ShareX](https://getsharex.com/).
- Hide the mouse cursor where you can, and cut dead time.
- Record large, then scale down and compress. Run the GIF through
  [gifski](https://gif.ski/).

## File size

Keep each PNG under about 500 KB (the GIF can go up to about 5 MB). Run PNGs
through `pngquant` or [TinyPNG](https://tinypng.com/).
