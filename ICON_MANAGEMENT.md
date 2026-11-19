# Icons in HOPS (v3.2.0)

Every tile, folder and tab can have an icon. HOPS comes with about 2,300
app and service icons and a few hundred everyday symbols that work with no
internet connection. It lists about 11,000 more, marked **Online only**,
that are fetched the first time you use one, and you can add your own.

![The icon picker](docs/screenshots/icon-picker.png)

## Where icons come from

| Source | What it is | Needs the internet? |
|--------|------------|---------------------|
| **Dashboard Icons** | About 2,300 app and service logos (Plex, Proxmox, Home Assistant, …), some with light and dark versions, from the [Dashboard Icons](https://github.com/homarr-labs/dashboard-icons) collection. Built into HOPS and served by your HOPS server. | No |
| **Icon library** | Generic icons in the built-in categories (Containers, Media & Streaming, Networking, …). | No, for the ones in the offline bundle (below) |
| **Offline bundle** | The Material Design and Simple Icons icons HOPS uses itself and suggests, built into the web interface. | No |
| **Your uploads** | PNG, JPG, GIF, WebP or SVG images you upload. Stored on your HOPS server. | No |
| **Any other Iconify name** | Any of the 200,000+ icons at [iconify.design](https://icon-sets.iconify.design/), typed by name (for example `mdi:server`). | Yes: fetched from the Iconify service when first shown |

HOPS never needs the internet to run. The only time it reaches out for an
icon is when you choose an Iconify icon that isn't built in. If you want a
fully offline HOPS, stick to Dashboard Icons, the offline bundle and your
own uploads. **Settings › Icons › Offline** (at the bottom of the page)
shows exactly how many icons of each kind your HOPS has.

## Choosing an icon

In edit mode, open a tile, folder or tab dialog and click **Edit icon** (it
says **Choose an icon** while there is no icon yet). The **Edit icon**
dialog has:

- **The name field.** Type part of a name (`plex`, `router`, `mdi:server`)
  for suggestions. Use ↑ and ↓ to move and Tab or Enter to accept. The
  suggestions cover Dashboard Icons, your uploads, and every name in the
  Material Design and Simple Icons sets. Each suggestion shows a preview; one
  that can't be shown (for example because you're offline and it isn't
  built in) says *Preview unavailable* rather than showing a blank.
- **Browse**, which opens the icon library (see below).
- **Upload**, to use an image of your own. It is stored in HOPS and added to
  the **Uploads** category, so you can reuse it on other tiles.
- **Icon background**, a colour behind the icon: pick a swatch, any colour,
  or none. It helps a dark logo stand out on a dark tile, or gives a
  transparent PNG a solid backing. The preview shows the result.

Close the **Edit icon** dialog with the **×** at its top right (your choice
is kept), then click **Save** in the tile, folder or tab dialog, then
**Save** in the editing toolbar. Like every edit, the icon change is part
of your draft until you save.

On a tile, **Icon opacity** (in the tile dialog) fades the icon on its own,
separate from the tile's background and text.

### The icon library

**Browse** opens **Choose an icon**, the same list as **Settings › Icons**
(below), with the same **Search**, **Category** and **Sort by**:

- **Search** looks through **Your icons** and every built-in icon at once:
  Dashboard Icons, the Icon library, Material Design and Simple Icons. The
  same search finds the same icons as on **Settings › Icons**.
- An icon marked **Online only** isn't in HOPS's offline set: it is shown
  from the internet the first time, and won't show on a network with no
  internet. You can still choose it.
- **Upload icons** (into the category chosen in **Upload into**) and
  **From address** add your own; under **Add a category**, type a **Name**
  and click **Add category** to make a category to upload into. Renaming and deleting categories is done
  on **Settings › Icons**.

Click **Choose** on an icon to use it. The **×** at the top right closes the
picker.

Folders, tabs, detectors and icon fingerprints choose their icon the same
way: **Edit icon** (or **Choose an icon** when there is none yet) opens the
same icon editor as a tile's.

### Importing

When you import from Homer, Dashy, Heimdall or another HOPS, **Auto-match
icons** (ticked by default) picks icons from the tile names. Icons inside a
HOPS export come with it. Anything HOPS can't bring across is listed when the
import finishes.

## Settings › Icons

**Settings › Icons** is where you manage icons outside a dashboard.

One **Search**, **Category** and **Sort by** at the top of the page filter
both **Your icons** and **Built-in icons**; *Found n of m* beside the box
says how many match. Search also finds an icon by a tile or place that uses
it. **Sort by** puts it in **Name**, **Most used** or **Not used first**
order. A long list pages, with **Rows per page** (25, 50, 100 or 200,
remembered in this browser).

- **From address**: paste a picture's web address, check the preview, and
  click **Add**. HOPS keeps its own copy, so it works offline.

### Your icons

- **Upload icons**: choose one or several images, and the category they go
  in (**Upload into**). Each is named after its file; you can rename it later.
- Each icon is a row: its picture and name, then its category, where it
  came from and where it is used. Click a cut name to see it whole, and
  click *Used by …* to list every place (or Tab to it and press Enter).
  Each place has **Locate** and, for a tile, **Edit…** to change its icon
  there.
- Each row's **Edit…** button lets you change the icon's **Name** and
  **Category**.
- Deleting an icon that's in use asks *Delete "Name"?* and lists every
  dashboard, tab, folder and tile that uses it, and every detector category,
  detector and icon fingerprint that shows it, each with **Locate** (it opens
  Settings › Discovery › Detectors, or › Fingerprints for a fingerprint).
  **Cancel** backs out; **Delete anyway** deletes it, and those places then
  show no icon. If HOPS couldn't check where it is used, it says so, and
  still refuses to delete an icon that is in use: the list then opens.
  Background pictures are deleted the same way.

### Your icon categories

Laid out exactly like **Your background categories** and **Your detector
categories**. Add your own categories, and change their names (**Edit…**) or
delete them; an icon category has no icon of its own (only a detector
category does). Deleting a category asks where
its icons should go (**Move its icons to**) first, so no icon is lost.

The built-in categories, including **Uploads**, come with HOPS and can't be
changed or deleted, but your own icons can go in them.

### Built-in icons

Everything built into HOPS: Dashboard Icons, the Icon library, Material
Design and Simple Icons. The **Source** buttons narrow it to one; **Copy
name** copies an icon's name to paste into **Edit icon**. An icon marked
**Online only** is shown from the internet.

### Offline

How many icons of each kind are built in, and which of them work offline.
The upload size limit is shown under **Upload**.

## Uploads

- Formats: PNG, JPG, GIF, WebP and SVG.
- Size limit: **Largest icon picture** in **Settings › Global settings ›
  Uploads** (2 MB by default). A bigger file is refused with a message
  saying so.
- PNG, JPG, GIF and WebP images are resized to 128×128 and stored as PNG.
  SVG files are kept as they are.
- Uploaded icons are stored in the `icons/` folder inside HOPS's data folder.
  They are included when you **Download** a backup, and travel inside an
  export.
- For safety, HOPS serves uploaded files with a policy that stops them
  running scripts, so an SVG with a script in it can't do anything.

When you delete an uploaded icon, HOPS keeps the file for as long as a
backup still uses it, so restoring an older backup brings the icon back.

## Tips

- Looking for a service's logo? Type its name in **Edit icon** first:
  Dashboard Icons covers most homelab apps.
- Need a generic symbol (a server, a lamp, a camera)? Try a Material Design
  name such as `mdi:server`, `mdi:lightbulb` or `mdi:cctv`. Browse the set at
  [iconify.design](https://icon-sets.iconify.design/).
- A logo that disappears against your theme? Give it an **Icon background**.
