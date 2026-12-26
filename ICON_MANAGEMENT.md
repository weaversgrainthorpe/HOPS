# Icons in HOPS (v3.2.0)

Every tile, folder and tab can have an icon. About 16,940 icons are built
into HOPS: 2,296 app and service icons, about 7,450 Material Design icons,
about 3,470 Simple Icons, 2,060 Font Awesome Free icons and 1,671 Iconoir
icons. You can add your own too. The built-in icons and your own icons are
all kept inside HOPS, so they always show, with or without the internet.

![The icon picker](docs/screenshots/icon-picker.png)

## Where icons come from

| Source | What it is | Needs the internet? |
|--------|------------|---------------------|
| **Dashboard Icons** | 2,296 app and service logos (Plex, Proxmox, Home Assistant, …), some with light and dark versions, from the [Dashboard Icons](https://github.com/homarr-labs/dashboard-icons) collection. Built into HOPS and served by your HOPS server. | No |
| **Icon library** | Generic icons in the built-in categories (Containers, Media & Streaming, Networking, …). | No |
| **Font Awesome** | All 2,060 Font Awesome Free 6 icons: 1,402 solid, 163 regular and 495 brands (names such as `fa6-solid:gauge-high`, `fa6-regular:file-lines`, `fa6-brands:github`). Built into HOPS and served by your HOPS server; imports from Homer, Dashy and Heimdall use them. Icons by [Font Awesome Free](https://fontawesome.com/license/free) (Fonticons, Inc.), CC BY 4.0. | No |
| **Material Design** | All of [Material Design Icons](https://pictogrammers.com/library/mdi/) (about 7,450 everyday symbols, names such as `mdi:server`). Built into HOPS and served by your HOPS server. Icons by Pictogrammers, Apache License 2.0. | No |
| **Simple Icons** | All of [Simple Icons](https://simpleicons.org/) (about 3,470 brand logos, names such as `simple-icons:github`). Built into HOPS and served by your HOPS server. CC0 1.0; the logos are their owners' trademarks. | No |
| **Iconoir** | All 1,671 [Iconoir](https://iconoir.com/) icons (clean line symbols, names such as `iconoir:internet`). Built into HOPS and served by your HOPS server. Icons by Luca Burgio, MIT License. | No |
| **Your uploads** | PNG, JPG, GIF, WebP or SVG images you upload. Stored on your HOPS server. | No |

HOPS never needs the internet for an icon: every built-in icon is kept
inside HOPS and sent by your HOPS server, so they always show, with or
without the internet. A name from an icon set that isn't listed above can't
be used: the icon editor says so, and HOPS never fetches it. **Settings ›
Icons › All icons are inside HOPS** (at the bottom of the page) shows exactly
how many icons of each kind your HOPS has.

## Choosing an icon

In edit mode, open a tile, folder or tab dialog and click **Edit icon** (it
says **Choose an icon** while there is no icon yet). The **Edit icon**
dialog has:

- **The name field.** Type part of a name (`plex`, `router`, `mdi:server`)
  for suggestions. Use ↑ and ↓ to move and Tab or Enter to accept. The
  suggestions cover Dashboard Icons, your uploads, and every name in the
  Material Design, Simple Icons, Font Awesome and Iconoir sets. Each suggestion shows a
  preview, with or without the internet; one HOPS couldn't send says
  *Preview unavailable* rather than showing a blank.
- **Browse**, which opens the icon library (see below).
- **Upload**, to use an image of your own. It is stored in HOPS straight
  away and goes into the **Uploads** category, as the line under **Upload**
  says, so you can reuse it on other tiles. Rename, move or delete it in
  **Settings › Icons** (that line names the page as plain text: finish the
  dialog first, then open Settings from the gear, top right).
- **Icon background**, a colour behind the icon: pick a swatch, any colour,
  or none. It helps a dark logo stand out on a dark tile, or gives a
  transparent PNG a solid backing. The preview shows the result.

Click **Save** at the bottom of the **Edit icon** dialog to use what you
chose. **Cancel** (or the **×** at its top right, or Escape) closes it and
keeps the icon you had; an icon you uploaded stays in **Uploads** either
way. Then click **Save** in the tile, folder or tab dialog,
then **Save** in the editing toolbar. Like every edit, the icon change is
part of your draft until you save.

On a tile, **Icon opacity** (in the tile dialog) fades the icon on its own,
separate from the tile's background and text.

### The icon library

**Browse** opens **Choose an icon**, the same one list as **Settings ›
Icons** (below), with the same **Search**, **Source**, **Category** and
**Sort by**:

- **Search** looks through your own icons and every built-in icon at once:
  Dashboard Icons, the Icon library, Material Design, Simple Icons, Font
  Awesome and Iconoir. The same search finds the same icons as on **Settings › Icons**.
- Every built-in icon is kept inside HOPS, so any of them can be chosen, and
  it always shows, with or without the internet.
- **Upload icons** and **From address** add your own. They always go into
  **Uploads in Settings › Icons**, as the line under **Upload** says. To
  move an icon to another category, open **Settings › Icons** and use its
  **Edit…**. Categories are added, changed and deleted with **Manage
  categories** on **Settings › Icons**, as the line under **Category**
  says (a line, not a link, so your edit stays as it is).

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

It is **one list**: your own icons and every built-in icon, mixed
together. One toolbar at the top narrows it:

- **Search** finds an icon by its name or its category, and one of yours
  also by a tile or place that uses it; *Found n of m* beside it says
  how many match.
- **Source**: **All icons**, **Yours**, **All built-in**, or one built-in
  set (**Dashboard Icons**, **Material Design**, **Simple Icons**, **Font
  Awesome** or **Iconoir**), each with how many icons it holds.
- **Category**: one list, each category with how many icons it holds in
  the chosen Source. It lists HOPS's categories (**Uploads** and
  **Discovered** first, then the rest A to Z). When the Source is
  **Material Design**, **Font Awesome** or **Iconoir**, it lists that set's own
  categories instead, with *Other* last. A category with no icons in the
  chosen Source is left out.
- **Sort by**: **Name**, **Most used** or **Not used first**, and **Best
  match** while you type a search (it starts on it: the exact name first,
  then names that start with what you typed).

A long list pages, with **Rows per page** (25, 50, 100 or 200, remembered
in this browser). Each row says what it is: a built-in icon says
**Built-in** and its set (*Built-in · Material Design*), one of yours its
category and, where it isn't clear already, how it came in (**Uploaded**,
**Discovered**, **From an address**).

- **From address**: paste an icon's web address, check the preview, and
  click **Add**. HOPS keeps its own copy, so it works offline.

### Each icon

- **Upload icons**: choose one or several images. They go into **Uploads**,
  and each is named after its file. To rename one or move it to another
  category, click its **Edit…**.
- Each icon is a row: its thumbnail and name, then what it is, its
  category and how much it is used (*used by 3 tiles*). Click a cut name
  to see it whole.
- **Used-by rows.** Under each icon, every place that uses it has its own
  small line, for example *Home › Main › Media*: a tile, folder, tab or
  dashboard, and also a category or detector that shows
  the icon. Each line has **Locate** and, for a tile, **Edit…** to change
  its icon there. An icon used in more than 5 places lists the first
  5, then **Show all**.
- Each row's **Edit…** button lets you change the icon's **Name** and
  **Category**, a built-in icon's too. A built-in icon also has **Copy
  name**, to paste its name into **Edit icon**; only your own icons have
  **Delete**.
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

The 3 lists are separate: an icon category and a background category
can have the same name, and changing or deleting one leaves the other as it
is. Detectors and scan results share the Discovery categories.

The built-in categories, including **Uploads**, come with HOPS and can't be
changed or deleted, but your own icons can go in them.

### Built-in icons

Everything built into HOPS: Dashboard Icons, the Icon library, Material
Design, Simple Icons, Font Awesome and Iconoir, listed with your own icons. **Source**
narrows the list to one set; **Copy name** copies an icon's name to paste
into **Edit icon**. Every one of them is kept inside HOPS, so it always
shows, with or without the internet.

### All icons are inside HOPS

How many icons of each kind are built in. They and your own icons are all
kept inside HOPS, so they always show, with or without the internet.
The upload size limit is shown under **Upload**.

## Uploads

- Formats: PNG, JPG, GIF, WebP and SVG.
- Size limit: **Largest icon** in **Settings › Global settings ›
  Uploads** (2 MB by default). A bigger file is refused with a message
  saying so.
- PNG, JPG, GIF and WebP images are resized to 128×128 and stored as PNG.
  SVG files are kept as they are.
- Uploaded icons are stored in the `pictures/` folder inside HOPS's data
  folder, beside your own backgrounds. HOPS names each file there with a code,
  not the icon's name. They are included when you **Download** a backup, and
  the ones your dashboards use travel inside an export.
- For safety, HOPS serves uploaded files with a policy that stops them
  running scripts, so an SVG with a script in it can't do anything.

When you delete an uploaded icon, HOPS keeps the file for as long as a
backup still uses it, so restoring an older backup brings the icon back.

## Tips

- Looking for a service's logo? Type its name in **Edit icon** first:
  Dashboard Icons covers most homelab apps.
- Need a generic symbol (a server, a lamp, a camera)? Try a Material Design
  name such as `mdi:server`, `mdi:lightbulb` or `mdi:cctv`, or click
  **Browse** in **Edit icon** to look through them.
- A logo that disappears against your theme? Give it an **Icon background**.
