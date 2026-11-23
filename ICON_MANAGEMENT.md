# Icons in HOPS (v3.2.0)

Every tile, folder and tab can have an icon. About 15,440 icons are built
into HOPS. About 4,800 of them work with no internet connection: 2,297 app
and service icons, 2,060 Font Awesome Free icons and 468 bundled everyday
symbols. The other 10,600 or
so are marked **Online only**: each is fetched the first time you type or
pick it. You can add your own too.

![The icon picker](docs/screenshots/icon-picker.png)

## Where icons come from

| Source | What it is | Needs the internet? |
|--------|------------|---------------------|
| **Dashboard Icons** | 2,297 app and service logos (Plex, Proxmox, Home Assistant, …), some with light and dark versions, from the [Dashboard Icons](https://github.com/homarr-labs/dashboard-icons) collection. Built into HOPS and served by your HOPS server. | No |
| **Icon library** | Generic icons in the built-in categories (Containers, Media & Streaming, Networking, …). | No, for the ones in the offline bundle (below) |
| **Font Awesome** | All 2,060 Font Awesome Free 6 icons: 1,402 solid, 163 regular and 495 brands (names such as `fa6-solid:gauge-high`, `fa6-regular:file-lines`, `fa6-brands:github`). Built into HOPS and served by your HOPS server; imports from Homer, Dashy and Heimdall use them. Icons by [Font Awesome Free](https://fontawesome.com/license/free) (Fonticons, Inc.), CC BY 4.0. | No |
| **Offline bundle** | 468 Material Design and Simple Icons icons that HOPS uses itself and suggests, built into the web interface. | No |
| **Online only** | About 10,600 more Material Design and Simple Icons, listed under **Built-in icons**. | Yes: fetched from the Iconify service the first time you type or pick one |
| **Your uploads** | PNG, JPG, GIF, WebP or SVG images you upload. Stored on your HOPS server. | No |
| **Any other Iconify name** | Any of the 200,000+ icons at [iconify.design](https://icon-sets.iconify.design/), typed by name (for example `mdi:server`). | Yes: fetched from the Iconify service when first shown |

HOPS never needs the internet to run. The only time it reaches out for an
icon is when you type or pick one that isn't in its offline set (one marked
**Online only**, or any other Iconify name). If you want a fully offline HOPS, stick to Dashboard Icons, Font Awesome, the offline bundle and your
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
- **Upload**, to use an image of your own. It is stored in HOPS straight
  away and goes into **Your icons › Uploads**, as the line under **Upload**
  says, so you can reuse it on other tiles. Rename, move or delete it in
  **Settings › Icons** (the link in that line opens it in a new tab).
- **Icon background**, a colour behind the icon: pick a swatch, any colour,
  or none. It helps a dark logo stand out on a dark tile, or gives a
  transparent PNG a solid backing. The preview shows the result.

Click **Save** at the bottom of the **Edit icon** dialog to use what you
chose. **Cancel** (or the **×** at its top right, or Escape) closes it and
keeps the icon you had; an icon you uploaded stays in **Your icons ›
Uploads** either way. Then click **Save** in the tile, folder or tab dialog,
then **Save** in the editing toolbar. Like every edit, the icon change is
part of your draft until you save.

On a tile, **Icon opacity** (in the tile dialog) fades the icon on its own,
separate from the tile's background and text.

### The icon library

**Browse** opens **Choose an icon**, the same list as **Settings › Icons**
(below), with the same **Search**, **Category** and **Sort by**:

- **Search** looks through **Your icons** and every built-in icon at once:
  Dashboard Icons, the Icon library, Material Design, Simple Icons and Font
  Awesome. The same search finds the same icons as on **Settings › Icons**.
- An icon marked **Online only** isn't in HOPS's offline set: it is shown
  from the internet the first time, and won't show on a network with no
  internet. You can still choose it.
- **Upload icons** and **From address** add your own. They always go into
  **Your icons › Uploads**, here and on **Settings › Icons**, as the line
  under **Upload** says. To move an icon to another category, click its
  **Edit…** and choose the **Category**. To add, change or delete
  categories, click **Manage categories in Settings › Icons** (under
  **Category**): it opens that page in a new browser tab with its **Manage
  categories** dialog open.

Click **Choose** on an icon to use it. The **×** at the top right closes the
picker.

Folders, tabs, categories and detectors choose their icon
the same way: **Edit icon** (or **Choose an icon** when there is none yet) opens the
same icon editor as a tile's.

### Importing

When you import from Homer, Dashy, Heimdall or another HOPS, **Auto-match
icons** (ticked by default) picks icons from the tile names. Icons inside a
HOPS export come with it. Anything HOPS can't bring across is listed when the
import finishes.

## Settings › Icons

**Settings › Icons** is where you manage icons outside a dashboard.

One **Search**, **Category** and **Sort by** at the top of the page filter
both **Your icons** and **Built-in icons**; while they narrow the list,
*Found n of m in Your icons and Built-in icons* beside the box says how many
match. Search also finds an icon by a tile or place that uses
it. **Sort by** puts it in **Name**, **Most used** or **Not used first**
order. A long list pages, with **Rows per page** (25, 50, 100 or 200,
remembered in this browser).

- **From address**: paste an icon's web address, check the preview, and
  click **Add**. HOPS keeps its own copy, so it works offline.

### Your icons

- **Upload icons**: choose one or several images. They go into **Uploads**,
  and each is named after its file. To rename one or move it to another
  category, click its **Edit…**.
- Each icon is a row: its thumbnail and name, then its category, where it
  came from and how much it is used (*used by 3 tiles*). Click a cut name
  to see it whole.
- **Used-by rows.** Under each icon, every place that uses it has its own
  small line, for example *Home › Main › Media*: a tile, folder, tab or
  dashboard, and also a category or detector that shows
  the icon. Each line has **Locate** and, for a tile, **Edit…** to change
  its icon there. An icon used in more than five places lists the first
  five, then **Show all**.
- Each row's **Edit…** button lets you change the icon's **Name** and
  **Category**.
- Deleting an icon that's in use asks *Delete "Name"?* and lists every
  place that uses it: every dashboard, tab, folder and tile, every icon,
  background and Discovery category, and every detector, each with
  **Locate** (a category opens the **Manage categories** dialog of Settings ›
  Icons, Settings › Backgrounds or Settings › Discovery › Detectors, with
  that category marked; a detector opens Settings › Discovery ›
  Detectors).
  **Cancel** backs out; **Delete anyway** deletes it, and those places then
  show no icon. If HOPS couldn't check where it is used, it says so, and
  still refuses to delete an icon that is in use: the list then opens.
  Backgrounds are deleted the same way.

### Icon categories

To add, change or delete your own icon categories, click **Manage
categories** at the top of the page on **Settings › Icons** (beside **Upload
icons** and **From address**). It opens **Icon categories**: your own
categories, then the built-in ones, which can't be changed or deleted but
you can use. Every category can have its own icon (optional). Each change is
saved straight away; close it with the **×** at its top right. **Manage
categories** on Settings › Backgrounds and Settings › Discovery › Detectors
works exactly the same way:

- **Add a category**: type its **Name** and click **Add category** (beside
  the name). It starts with no icon. **Edit category** then opens for the
  new category, so you can choose an **Icon** (click **Choose an icon**) and
  click **Save**, or click **Cancel** to leave it with no icon.
- **Edit…** on a row opens **Edit category**, with **Name** and **Icon**.
  Change either and click **Save**. To remove a category's icon, click **No
  icon** (beside **Icon**), then **Save**.
- **Delete** asks where its icons should go (**Move its icons to**) first,
  so no icon is lost.

The three lists are separate: an icon category and a background category
can have the same name, and changing or deleting one leaves the other as it
is. Detectors and scan results share the Discovery categories.

The built-in categories, including **Uploads**, come with HOPS and can't be
changed or deleted, but your own icons can go in them.

### Built-in icons

Everything built into HOPS: Dashboard Icons, the Icon library, Material
Design, Simple Icons and Font Awesome. The **Source** buttons narrow it to one; **Copy
name** copies an icon's name to paste into **Edit icon**. An icon marked
**Online only** is shown from the internet.

### Offline

How many icons of each kind are built in, and which of them work offline.
The upload size limit is shown under **Upload**.

## Uploads

- Formats: PNG, JPG, GIF, WebP and SVG.
- Size limit: **Largest icon** in **Settings › Global settings ›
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
