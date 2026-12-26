# HOPS User Guide (v3.2.0)

This is the reference for HOPS 3: what every part of HOPS does, where to
find it, and what the defaults are. New to HOPS? Start with
[Zero to Dashboard Hero](QUICKSTART.md): your first dashboard in about 15
minutes. Then the [Guided tour](#guided-tour) at the end of this guide
shows the rest of HOPS, in about an hour and a quarter. Come back here when you want to
look something up.

For installing, running as a service, reverse proxies and HTTPS, see the
[Installation & Deployment Guide](DEPLOY.md).

![The Sample dashboard](docs/screenshots/dashboard-hero.png)

## Contents

1. [Addresses and signing in](#addresses-and-signing-in)
2. [Dashboards](#dashboards)
3. [Tabs](#tabs)
4. [Folders](#folders)
5. [Tiles](#tiles)
6. [SSH script tiles](#ssh-script-tiles)
7. [The editor](#the-editor)
8. [Backgrounds](#backgrounds)
9. [Header](#header)
10. [Home and away](#home-and-away)
11. [Status checks](#status-checks)
12. [Search](#search)
13. [QR codes](#qr-codes)
14. [Add to HOPS bookmark](#add-to-hops-bookmark)
15. [Dead links and duplicates](#dead-links-and-duplicates)
16. [Network Discovery](#network-discovery)
17. [Import and export](#import-and-export)
18. [Backups](#backups)
19. [Settings](#settings)
20. [Password and sessions](#password-and-sessions)
21. [Per-browser preferences](#per-browser-preferences)
22. [When HOPS can't be reached](#when-hops-cant-be-reached)
23. [Phones, tablets and touch](#phones-tablets-and-touch)
24. [Upgrading from 3.0 or 3.1](#upgrading-from-30-or-31)
25. [Upgrading from HOPS 2](#upgrading-from-hops-2)
26. [Troubleshooting](#troubleshooting)
27. [Appendix: Guided tour](#guided-tour)

---

## Addresses and signing in

| Address | What it shows | Sign-in needed? |
|---------|---------------|-----------------|
| `http://<server>:8080/` | Your first dashboard (the top one in **Settings › Dashboards**) | No |
| `http://<server>:8080/<path>` | The dashboard with that path, e.g. `/home` | No |
| `http://<server>:8080/settings` | Settings (opens on **Dashboards**) | Yes |
| `http://<server>:8080/add` | The **Add to HOPS** page (see [Add to HOPS bookmark](#add-to-hops-bookmark)) | Yes, to add |

Anyone who can reach HOPS can view its dashboards. You only sign in to
change things. That makes it easy to pin a dashboard on a wall tablet or
share a link with the household.

**Signing in.** Click the **pencil** in the top bar (*Sign in to edit this
dashboard*) or the **gear** (**Settings**). HOPS has one admin, so the
sign-in asks only for the password. The first one is `admin`, and HOPS
makes you **Set a new password** straight away (see
[Password and sessions](#password-and-sessions)). Wherever you type a password there is an
eye button (*Show password* / *Hide password*) to show what you typed; it
goes back to dots when you submit. Once signed in, a **Sign out** button
sits at the right of the top bar, and the gear has a small green dot to show
you're signed in; point at the gear and it says *Settings (you're signed
in)*.

**Hiding the buttons from visitors.** **Show the edit and Settings buttons
to visitors** (**Settings › Global settings › Look & motion**) is on by
default. Turn it off and people who aren't signed in see neither the pencil
nor the gear. To sign in while they're hidden, go to `/settings` on your
HOPS address (for example `http://<server>:8080/settings`), so bookmark it:
that address always asks for the password. An installed HOPS app (see [Open
HOPS like an app](#open-hops-like-an-app)) always keeps the gear, since it
has no address bar to type `/settings` into. If HOPS can't read the
setting, the buttons show. This only hides buttons: who can sign in and
what they can do stay the same.

Old addresses from HOPS 2 still work where it makes sense: anything under
`/admin/discovery` goes to the matching page under
`/settings/discovery`.

The port is 8080 unless you changed it (see [Changing the
port](#changing-the-port)).

---

## Dashboards

A dashboard is one page with its own path. Each dashboard has one or more
[tabs](#tabs); each tab holds [tiles](#tiles) and [folders](#folders).

```
Dashboard        one page with its own path, e.g. /home
└── Tab          the row of tabs across the top
    ├── Tile     a link, an SSH shortcut or a note
    └── Folder   a titled group of tiles, other folders, or both
        └── Tile / Folder ...
```

### Managing dashboards

Everything about the list of dashboards is on **Settings › Dashboards**:

- **New dashboard**: type a **Name**; the **Address** fills itself in from
  the name (`Home` becomes `/home`) and you can change it. Click **Create**.
  A new dashboard starts with one empty tab called *Home*. With no
  dashboards at all, the page shows **Create your first dashboard**
  instead.
- **Import** and **Export all**: see [Import and export](#import-and-export).
- **Dashboard order** (with 2 or more dashboards): the list itself sets
  it, with one **Save**; see [Dashboard order](#dashboard-order).
- Each dashboard in the list has these buttons (they work straight away;
  only the order waits for **Save**):
  - **To the top**, **Up**, **Down** and **To the bottom**: move it in the
    order (see [Dashboard order](#dashboard-order)).
  - **Edit dashboard** (the pencil): opens the same **Edit dashboard**
    dialog as edit mode, at its **Name** part (see
    [A dashboard's own settings](#a-dashboards-own-settings)). Here
    **Save** saves straight away and says so; if it can't, the dialog stays
    open with the reason. While the dashboard is being edited, here or in
    another browser, Save refuses and says so (see
    [While a dashboard is being edited](#while-a-dashboard-is-being-edited)). If the dashboard was changed somewhere
    else after you opened the dialog, Save refuses too, so it never puts
    old values back: close the dialog and open it again.
  - **Tab order**: opens a dialog for reordering that dashboard's tabs; see [Tab order](#tab-order).
    It is off for a dashboard with one tab (there is nothing to reorder).
  - **Duplicate**: makes a whole copy of the dashboard, with every tab,
    folder and tile, its header, background and its own settings. The copy
    is named "*name* (Copy)" (or "(Copy 2)" and so on: see [How copies are
    named](#cut-copy-and-paste)), gets an address made from that name
    that no other dashboard uses (`/home-copy`, `/home-copy-2`…), and goes
    right after the original in the list. A message names the copy and its
    path, with **Open** to go to it, and the new row is outlined briefly
    (still, with Animations off or reduced motion on). HOPS takes a backup
    first, as for any change. A dashboard being edited can still be
    duplicated: the copy is its last *saved* version, and if this browser
    has unsaved changes to it the message says they aren't in the copy. If
    the copy would go over one of HOPS's limits (tabs, tiles or folders in a
    dashboard), nothing is made and the message says which. With an
    unsaved order, the copy joins it right after the original and the
    order stays unsaved.
  - **Export**: download that dashboard as a HOPS JSON file (see
    [Export](#export)).
  - **Show QR code (scan with phone)**: see [QR codes](#qr-codes).
  - **Open**: opens the dashboard.
  - **Delete**: asks first. There is no undo, but HOPS takes a backup
    before the change, so restoring that backup brings the dashboard back
    (see [Backups](#backups)). While the dashboard is being edited, here or
    in another browser, Delete refuses and says so (see
    [While a dashboard is being edited](#while-a-dashboard-is-being-edited)).
- Click a dashboard's name to open it.

The [**Add to HOPS bookmark**](#add-to-hops-bookmark), **Dead links**,
**Duplicates** and **Blocked status checks** pages are
listed under **Dashboards** in the Settings sidebar (on a small tablet or
narrow window, as chips at the top of the page).

**Path rules.** A path is one word after its `/`, such as `/home` or
`/home-media`: a `/` in the middle (`/home/media`) can't be opened, so it
isn't kept. A path can't start or end with a space, can't contain a
backslash or control characters, and can't begin with a name HOPS uses for
its own pages: `/add`, `/admin`, `/settings`, `/api`, `/icons`,
`/backgrounds`, `/presets` or `/_app`.

### Tab order

For moving a tab a long way, or rearranging many, use the **Tab order**
dialog (dragging tabs on the dashboard is still the quick way for a small
move). It lists every tab with its position. It opens from 2 places, looks
and works the same in both, and only **Save** differs:

- **In edit mode**: right-click a tab and choose **Tab order…**. The dialog
  opens over the dashboard and you stay in edit mode. **Save** puts the tabs
  in your order on the dashboard you are editing and closes the dialog. It is
  one change: **Undo** in the bottom toolbar puts the old order back, and
  **Redo** brings yours back. Nothing is stored until you click **Save** in
  the bottom toolbar, as for any other change.
- **On Settings › Dashboards**: click the **Tab order** button on the
  dashboard's row. Nothing changes on the dashboard until you click **Save**
  in the dialog, which saves the new order straight away and closes the
  dialog.

- **Move a tab**: drag a row by its handle, or use the buttons on the row:
  **Up** and **Down** move it one place, **To the top** and **To the
  bottom** send it to either end.
  **Search** narrows the list by tab name; the numbers still show
  each tab's real position.
- **Move several together**: tick them (**Tick all** ticks every
  row, or every row shown while you search), then **Move ticked to top**,
  **Move ticked to bottom**, or type a position and click **Move**. Dragging
  any ticked row moves all the ticked rows. They keep their order relative
  to each other.
- **Sort by name** puts every tab in name order (capitals ignored, "Tab 2"
  before "Tab 10").
- **Undo** under the list takes back the last move in the dialog (a sort is
  one step). **Discard** goes back to the order the dialog opened with.
  **Save** saves it, as above. Closing the dialog (the **×** or **Esc**)
  without saving drops your changes.
- Each move is announced to screen readers.

On **Settings › Dashboards**, saving is refused, with the reason, while that
dashboard is being edited, here or in another browser (see [While a dashboard is being edited](#while-a-dashboard-is-being-edited)). Use **Tab order…** in edit mode in the browser that is editing it, or wait until that editing ends.
If the dashboard was changed somewhere else in the meantime, nothing is
saved; the dialog stays open, keeps your order, applies it to the latest
version (new tabs go at the end, tabs deleted elsewhere drop out, and both
are named) and asks you to check it and Save again. A dashboard with one tab
has nothing to reorder.

### Dashboard order

The list on **Settings › Dashboards** sets the order of the dashboards: in
the list, in the navbar's dashboard menu, and which one `/` opens (the top
one). It works the same way as [Tab order](#tab-order):

- **Move a dashboard**: drag its row by the handle on the left (only the
  handle drags, so you can still select a row's text), or use the
  buttons on the row: **Up** and **Down** move it one place, **To the top**
  and **To the bottom** send it to either end.
- **Move several together**: tick them (**Tick all** ticks every
  row, or every row shown while you search), then **Move ticked to top**,
  **Move ticked to bottom**, or type a position and click **Move**.
- **Delete several together**: tick them, then click **Delete 3
  dashboards** (the red button beside the move buttons; with one ticked it
  says **Delete**). One question names them and says that their tabs,
  folders and tiles go with them and that it can't be undone. It also says
  how many of them your search is hiding (they are deleted too), and when
  you have ticked every dashboard. They are
  deleted together or not at all: if HOPS refuses (one was changed or
  deleted somewhere else, or is being edited in another browser), nothing
  is deleted and the message says why. If no clear answer comes back (the
  connection drops), HOPS says it can't tell whether they were deleted and
  reads the list again, so it shows what is really there. The button is off while a ticked
  dashboard has unsaved changes in this browser; point at it to see which
  one, then save or discard those changes, or untick it.
- **Search** narrows the list by dashboard name; the numbers still show
  each dashboard's real position.
- **Sort by name** puts every dashboard in name order (capitals ignored,
  "Beta 2" before "Beta 10").
- **Undo** takes back the last move, **Discard** goes back to the saved
  order, and **Save** (under the list) saves it.

Nothing changes until you click **Save**; the page says **Unsaved changes**
until then, and leaving it with unsaved changes asks first. The other
buttons on a row (Edit dashboard, Tab order, Duplicate, Export, QR code,
Open, Delete), the ticked rows' **Delete**, and **New dashboard** and **Import** still work
straight away, and the unsaved order follows them: a dashboard you delete
drops out of it, a new or imported one joins its end, and a duplicate goes
right after its original. **Undo** follows the same changes, so it never
brings back a deleted dashboard or leaves out a new one. The page names each one under the
list, so you can check the order before you Save.

The order is not part of any dashboard's content, so a dashboard being
edited doesn't stop it. If a dashboard was added or deleted somewhere else
and your Save is refused because of it, HOPS reads the list again, keeps
your order with that change applied (a new dashboard at the end, a deleted
one taken out), names the change under the list, and asks you to check it
and Save again. If the list can't be read again either, it says so, keeps your
order, and you can click **Save** again or **Discard**. If the same dashboards were only put in another order
somewhere else, the last **Save** wins.

### The Sample

A fresh install opens on the **Sample 3.2** dashboard, a tour of what HOPS 3.2
can do, at the address `/sample-3-2`, with 5 tabs:

- **Home**: 5 tidy folders of well-known public sites (search, news,
  watch and listen, social, learning), a *My homelab* folder with made-up
  examples, and a note about the tiles.
- **Homelab**: a fuller homelab layout (media, network, storage,
  monitoring, smart home and alerts). Its addresses are made up (names
  ending `.lan`), so these tiles don't go anywhere.
- **Tiles**: all 5 sizes, tiles that open in a new tab, in this tab,
  inside HOPS or ask each time, [home and away](#home-and-away)
  addresses, an SSH tile and a script tile (both made up; a script tile
  needs a HOPS helper, see [SSH script tiles](#ssh-script-tiles)), and a
  few public sites in a *Status dots* folder.
  [Status checks](#status-checks) are off for the whole Sample dashboard,
  so HOPS doesn't contact any of its sites by itself. To see the dots in
  *Status dots*: click the pencil in the top bar, then **Dashboard** in the
  bar at the bottom, then **Settings**. Set **Status checks for tiles in
  this dashboard** to **On**, click **Save** in the dialog, then **Save**
  in the bar at the bottom.
- **Folders**: every folder look, folders inside folders, a folder that
  starts minimised, folder backgrounds and colours, and folders with pages.
- **Look**: a tab with its own background and its own colours.

A second, small dashboard, **Admin tools 3.2** (`/admin-tools-3-2`), is
marked **Admin only**, so only you see it, when signed in to HOPS.

Delete either from **Settings › Dashboards** when you're done with them. A
[factory reset](#factory-reset) brings them back.

**Upgrading to 3.2** adds these 2 dashboards once, beside your own, with
the same names, and the upgrade's report says so in one line. If you already
have a dashboard with one of those names or addresses, the new one gets the
next free one, such as *Sample 3.2 (2)* at `/sample-3-2-2`, and the same line
says so. Your own dashboards are not changed. If you delete them, they don't
come back, even when you restore a backup made before 3.2.

### Switching dashboards

- The dashboard's name in the middle of the top bar (with its **▾**) is a
  menu of the dashboards you can open, on a computer and on a phone. Signed
  in, that is all of them; signed out, Admin only dashboards are left out.
- For everyone, the left of the top bar links to your dashboards (unless
  the [header](#header) shows custom text there).
- Or go straight to the address, such as `http://<server>:8080/media`.

**The dashboard you open loads first.** HOPS loads only that dashboard
before showing it, so it appears quickly even in a big setup. The others
arrive in the background. Until they have, HOPS says *Loading the other
dashboards…* where it needs them (Search, for example, says it searched
"the loaded dashboards"). If they can't be loaded, it says so, with
**Retry**. Editing, exporting and the pencil wait until every dashboard has
loaded, and say so.

### A dashboard's own settings

In [edit mode](#the-editor), the **Dashboard** button in the toolbar opens
**Edit dashboard**; the pencil on **Settings › Dashboards** opens the same
dialog. It has 4 parts:

- **Name**: the dashboard's **Dashboard name** and its **Address** (the URL
  path, such as `/home`; see the path rules under
  [Managing dashboards](#managing-dashboards)). A name can be up to 200
  characters. A name or address that can't
  be kept is marked as you type, with the reason, and Save says so. Changing
  the address changes the dashboard's link: bookmarks and QR codes made with
  the old one stop working. If you are looking at the dashboard when its new
  address is saved, the browser moves to the new address.
- **Header**: see [Header](#header).
- **Background**: see [Backgrounds](#backgrounds).
- **Settings**: first **Size for new tiles and folders**, the size of the tiles and folders
  you add to this dashboard from now on (*Small* to *Large*; *Medium* by
  default). Tiles and folders you already have keep their size, and so do copies and
  pastes of them. Then **Admin only** (see below), then **Status checks
  for tiles in this dashboard** (an **On** / **Off** gate, described under
  [Status checks](#status-checks)), then per-dashboard versions of a few
  global settings. Each of those rows shows the global value (*Global
  setting: …*); tick **Different for this dashboard** to set this
  dashboard's own value, and untick it to go back to the global setting.

  | Row | Global setting it overrides |
  |-----|-----------------------------|
  | **Check every** (minutes) | Settings › Global settings › Status checks › **Check every** |
  | **Wait for an answer for** (seconds) | Settings › Global settings › Status checks › **Wait for an answer for** |
  | **Leave edit mode after** (a tick box, then minutes) | Settings › Global settings › Editing › **Leave edit mode after** |
  | **Moving folder backgrounds** | Settings › Global settings › Look & motion › **Moving folder backgrounds** |

**Admin only** (a tick box, **On** or **Off**; *Hidden from anyone not signed in.*): only you,
signed in, can see this dashboard. HOPS never sends it to anyone else, so for
them it isn't in the dashboard menu, `/` opens the first dashboard they can
see, and its address shows *There's no dashboard at this address, or it's
for the admin only.* with **See the dashboards you can open** (and **Sign
in**, except on a phone). If every dashboard is Admin only, they see
*Every dashboard here is for the admin only. Click Sign in to open them.* (on a
phone: *… To open them, sign in on a tablet or computer.*) Signed in, these
dashboards have a small *Admin only* mark in your dashboard
menu and in Settings › Dashboards. If you sign out while looking at one, HOPS
opens the first dashboard visitors can see. A visitor's page that is already
open loses the dashboard the next time it reads the dashboards again (for
example when they come back to the browser tab). Exports, duplicates and
backups keep the mark. On a screen 480 pixels wide or narrower, Admin only
dashboards are never shown, even to you (see [Phones, tablets and
touch](#phones-tablets-and-touch)).

Every row in **Settings** is this dashboard's own; none of them changes
another dashboard. In edit mode, **Save** in the dialog puts everything in
it (name, address, header, background, **Size for new tiles and folders**, **Admin only** and the
**Settings** rows, **Status checks for tiles in this dashboard** included)
into your edits as one step, so the toolbar's **Undo** and **Discard** take
them back together and nothing is saved until the toolbar's **Save**, as
for a tab, folder or tile. If the dashboard was changed somewhere else
while the dialog was open (and the editor moved to that newer version),
the dialog's Save refuses and says so: close it and open it again. From
**Settings › Dashboards**, the dialog's Save saves everything straight
away.

---

## Tabs

Tabs run across the top of a dashboard. Click one to switch to it.

When you scroll down a long dashboard, the tabs stay at the top, just under
the top bar, so you can switch tabs without scrolling back up. The
**Recently used** row stays above them too, except on a short screen (a
phone, or a window under about 700 px tall), where only the tabs stay and
Recently used scrolls away to leave room for your tiles. To let both scroll
away with the page, untick **Settings › Global settings › Look & motion ›
Keep the tabs and Recently used at the top while scrolling**.

The tabs always stay on one row. When they don't all fit, the row scrolls
sideways and 4 arrows appear at its ends: **«** and **»** jump to the
first and last tab, **‹** and **›** move about one screenful. The arrows only
scroll the row; they never change the open tab. You can also scroll with the
mouse wheel or by swiping, and the open tab is always scrolled into view.
The arrows are 44 pixels, so they are easy to hit on a touch screen.

Keyboard: the Tab key stops once on the row of tabs; then Left, Right, Home
and End move between them (in edit mode too).

A coloured tab shows hover with an outline instead of brightening, so it
keeps its colour and its text stays readable.

In edit mode:

- **Add tab** (toolbar) opens **New tab**.
- To change a tab, click the pencil next to its name, or right-click it
  (on a touch screen, press and hold it, then let go). The menu has
  **Edit…**, **Tick**, **Select everything on …**, **Select all tabs**, **Move or copy to…**,
  **Duplicate** and **Delete**.
- **Tick several tabs** to act on them together: point at a tab and a round
  tick box appears at the left of its name (always shown on a touch
  screen); click it, or Ctrl-click (Cmd-click on a Mac) the tab's name. The
  ticked row of the editing bar then says, for example, *2 ticked: 2 tabs*, with **Select all tabs**, **Move or
  copy to…**, **Duplicate** and **Delete 2 tabs**. See
  [Ticking tabs](#ticking-tabs).
- Drag a tab's name to reorder the tabs. Hold a dragged tile or folder over a tab's
  name, even one at the end of the row, to open that tab and drop it
  there.
- A tab colour HOPS can't read is marked, and a line under the tabs says
  which tab and why.

The tab dialog (**New tab**, or **Edit tab** with the tab's name, e.g.
**Edit tab: Home**) has:

| Part | Field | Notes |
|------|-------|-------|
| | **Name** | Required. Up to 200 characters. |
| | **Icon** | **Choose an icon** (**Edit icon** once it has one) opens the icon editor (see [Icons](#icons)). **No icon** (when it has one) removes it. |
| **Colour** | **Colour** | The tab's own colour. *None* uses the theme's. The same **Colour** part as the tile and folder dialogs. |
| | **Background opacity** | How see-through the tab's colour is. |
| | **Text colour** | *Auto* (default), *Light*, *Dark*. See [Text colour](#text-colour). |
| | **Text opacity** | Fades the tab's name. |
| | **Icon opacity** | Fades the tab's icon (shown when it has one). |
| | **Status checks for tiles in this tab** | **On** or **Off**. Off stops every check on the tab. See [Status checks](#status-checks). |
| | **Background…** | **Same as the dashboard** or **Its own background**. See [Backgrounds](#backgrounds). |

An existing tab's dialog also has **Move or copy to…**, which opens the
same **Move or copy** dialog as for tiles and folders, with dashboards to
choose from (see [Move or copy to…](#move-or-copy-to)).

The dialog's footer has **Delete** and **Duplicate** for an existing tab,
then **Cancel** and **Create** (new tab) or **Save**. **Duplicate** waits
until you have saved the dialog's changes (*Save your changes before
duplicating.*), so the copy is never of a half-edited tab and nothing you
typed is lost.

A dashboard holds at most 200 tabs.

Tabs and folders are both ways to organise. Some people give each area its
own tab; others keep one tab and use folders; many mix both.

---

## Folders

A folder has a title bar and holds tiles, other folders or both. It sits on
a tab, or inside another folder.

![Open folders, nesting and folder looks](docs/screenshots/folders.png)

### Making folders

- **Add folder** in the toolbar, or **Add folder here** when you right-click
  inside a folder or on a tab's empty space.
- Drag one tile onto the middle of another and hold it there for half a
  second: the cue says *Hold to make a folder*, then *Make a folder*. Let
  go, and the new folder's dialog opens.

Step by step: [Make a folder](QUICKSTART.md#step-6-make-a-folder).

### The folder dialog

**Edit folder** (with the folder's name, e.g. **Edit folder: Media**; or
**New folder**) has these parts:

| Part | Field | Choices and defaults |
|------|-------|----------------------|
| | **Name** | Required. |
| | **Description** | Optional. Shown when you hover over the folder (see [The hover popup](#the-hover-popup)). Up to 2,000 characters. |
| | **Icon** | **Choose an icon** (**Edit icon** once it has one) opens the icon editor (see [Icons](#icons)). **No icon** (when it has one) removes it. |
| | **When minimised, show** | *Icons of what's inside, 2 × 2* (default) or *3 × 3*: the folder tile previews what is inside, each tile a small copy of how it looks in the open folder — a tile in its own colour with its status dot, a folder inside it in its colour and shape with its own first tiles and folders (or its own icon). *A folder icon*: it shows the folder's own **Icon** instead; with no icon set, it shows a plain folder icon, and the dialog says so. |
| **Look** | (the shape) | *Rounded*, *Simple tab*, *Folder (flat)*, *Folder with paper*, *Folder (outlined)*, *Folder (cartoon)*, *Folder (open flap)*. Each has a live preview. A folder you make with **Add folder** starts as *Folder (flat)*. |
| | **Tab position** | *Left*, *Centre*, *Right*. Every look except Rounded has a tab. |
| **Colour** | **Colour** | A swatch, **Custom** (any colour), or *None* for the theme's colour. |
| | **Background opacity** | How see-through the folder is. An outlined folder is see-through, so its colour draws only the outline: Background opacity is hidden for it, and the dialog says why. |
| | **Text colour** | *Auto* (default), *Light*, *Dark*. See [Text colour](#text-colour). |
| | **Text opacity** | Fades the folder's name. |
| | **Icon opacity** | Fades the folder's own icon (shown when it has one, or shows *A folder icon* when closed). The icons of what's inside are never faded. |
| **Display** | **Starts** | *Open* or *Minimised*: how a folder on a tab looks when anyone opens the page (opening or minimising it while you look lasts that visit only). |
| | **Size when minimised** | The 5 sizes, as for a tile: its folder tile's size on the tab, and inside a folder whose tiles are each at their own size. |
| | **When open, its tiles are** | *Each at its own size*: every tile and folder inside keeps its own **Size**. *All the same size*: every tile inside is shown at the **Contents size** below. A folder you make starts with each at its own size; a folder from 3.1 or earlier keeps all the same size, so it looks as it did. |
| | **Contents size** | The 5 sizes. Used when everything inside is the same size. |
| | **Title bar** | A tick box, **On** or **Off**. Untick it for a folder without a title bar. |
| | **Status checks for tiles in this folder** | **On** or **Off**. Off stops every check inside. See [Status checks](#status-checks). |
| **Background** | **Background…** | A background or slideshow inside the folder. See [Folder backgrounds](#folder-backgrounds). |
| **Move or copy** | **Move or copy to…** | See [Move or copy to…](#move-or-copy-to). |

The footer has **Delete** and **Duplicate** for an existing folder, then
**Cancel** and **Create** or **Save**. **Duplicate** waits until you have
saved the dialog's changes (*Save your changes before duplicating.*), so
the copy is never of a half-edited folder.

A closed folder shows its name in its tab, as it does when open. A
*Rounded*, or a folder too small for a readable tab, shows its name at
the top, like a tile.

### Open and minimised

A folder on a tab is either open (showing its contents) or minimised
(a single folder tile).

- The **minimise** button on the title bar shrinks it to a folder tile, and
  so does a click on the folder's name (or Enter on it). Click the folder
  tile to open it again.
- Outside edit mode this lasts for **this visit only**: reload the page,
  or come back later, and every folder is as it starts for everyone. To
  change how a folder starts, set **Starts** in its dialog.
- In edit mode you see the saved layout, as a reload shows it: every
  folder you opened or minimised outside edit mode, folders inside folders
  too, goes back to how it starts when you click the pencil (a folder on a
  tab keeps the page it was on). There, **Minimise** and **Open**
  in a folder's right-click menu, and a click on an open folder's name,
  change its saved **Starts** setting (and can be undone). To move an open
  folder, press its name and drag: a drag never minimises it. A double-click on
  the name opens its dialog.

### Folders inside folders

A folder inside a folder shows as its folder tile. Click it and it opens
**where it sits**, among the other tiles and folders, with its own title bar, so you
never lose your place. If there isn't room there, it opens at the first
place after it where it fits, and the tiles and folders after it move along.

- **One open at a time** in each folder: opening another closes the first.
- **Click its name to minimise it** (or press Enter on it), the same as its
  **Minimise** button and the **Minimise** menu item. Minimising a folder
  also minimises every folder open inside it.
- **Tiles keep their size at every level.** A Medium tile 3 folders
  down is as big as a Medium tile on the tab.
- **It takes only the room it needs.** A folder inside a folder shows at
  most 4 × 3 of its tiles at a time (its *maximum*, which you can change; see
  [Size and pages](#size-and-pages)). With fewer, it opens smaller: a folder
  of 2 tiles opens as a small folder of 2. With more, it pages, with
  its page arrows in its title bar.
- **An open folder takes one place in the folder it is in.** If it doesn't fit
  on its folder's page after the tiles and folders before it, it is on the next page,
  and that page is shown. The page bar takes you back to the tiles and folders before
  it. If the folder around it is smaller than its maximum, it is drawn at
  that folder's size and pages.
- Which folders inside folders are open isn't kept: after a reload, or
  in another browser, they are closed. An empty folder says *Empty folder*.

Folders nest up to 12 levels deep. Every level is one more click to reach
a tile, so we suggest no more than 3; [Search](#search) finds things at
any depth, and opens the folders and pages that hold what you picked.

### Size and pages

**A folder on a tab** is the size you give it. Make it bigger or smaller by
dragging its edges in edit mode, or select it and press **Shift**+arrow
keys (see [Resizing](#resizing)). Opening a folder inside it never makes it
bigger and never moves what is around it.

It can't be smaller than its title bar and one tile: the handles
stop there. A folder that holds folders needs a little more room, so that
any of them can open inside it with its title bar and a row of tiles: at
least 13 half-steps across, and a little more for each level of folders inside
it. When the handles stop, the note says why, naming the folder inside that
needs the room.

**Fit to contents** makes an open folder on a tab the smallest size that
shows everything inside at its size, by the same rule. In edit mode,
right-click the open folder and choose **Fit to contents** (or tick several
folders and choose it in the ticked row), or use the button in the
folder's dialog. It changes the folder straight away; **Undo** (Ctrl+Z) puts
it back. A minimised folder isn't fitted: open it first (click it, or choose
**Open** in its menu). With several ticked, a minimised one is left as it is,
and HOPS names it.

**A folder inside a folder** has a maximum: how many of its tiles it shows
across and down at most (4 × 3 unless you change it). In edit mode, open it:
its edge is dashed, its title bar shows its maximum (for example *max 4 ×
3*), and it has handles on its right edge, bottom edge and corner. Drag a
handle to change the maximum by whole tiles. While you drag, a dashed
outline and a label show the new maximum. You can also focus a handle and
use the arrow keys. The handles stop at one of its tiles (or room for a
folder inside it) and at the size of the folder around it. Undo and Redo
work as for any change.

**Pages.** When a folder holds more than it can show, at any level, it shows
one page at a time. A folder on a tab has a page bar at the bottom; a folder
inside a folder has its page arrows in its title bar. The navigator is the
same in both: **«** **‹** the page numbers **›** **»**, with **…** for
pages in between. In a narrow folder it drops parts until only **‹** the
page **›** are left (or just **‹** **›**), but it never disappears. A
bigger folder shows more on each page. The page you move to lasts for this
visit (edit mode included); a reload starts every folder on its first page.

**Edit mode shows the folders as viewers see them**: the same sizes, the
same places, the same pages, on every screen. A folder is always drawn at
the size you gave it. On a smaller screen, what doesn't fit goes onto its
next page, and anything that can't be shown at its full size is shown
smaller, with a red note naming it. In edit mode, a folder too small for
what's in it has a red mark in its title bar and a **Make this folder big
enough** button next to it (in a narrow folder, click the red mark to see the
note and the button). The folder's right-click menu has **Make this folder
big enough** too. Every tile and folder has its pencil, at any depth,
so you can edit whatever you can see.

---

## Tiles

A tile sits on a tab or in a folder.

![The tile dialog](docs/screenshots/edit-tile.png)

### Tile types

**Tile type** is at the top of the tile dialog:

| Type | What a click does | Needs |
|------|-------------------|-------|
| **Link — opens a web address when clicked** | Opens the **Address** (see [When clicked, open](#open-modes)). | **Name**, **Address** |
| **SSH — opens your computer's SSH app** | Opens an `ssh://` link, which your computer hands to its SSH app. | **Name**, **Host** |
| **SSH script — runs a script on a computer with the HOPS helper** | Runs a script on another computer and shows what it prints. See [SSH script tiles](#ssh-script-tiles). | **Computer**, **Script**, **Name** |
| **Note — text only, no link** | Nothing. A heading and some **Body text**. | **Name** |

On Windows you may need to set up an SSH app first (for example PuTTY or
Windows Terminal) before SSH tiles open anything.

### The tile dialog

| Field | Types | Notes |
|-------|-------|-------|
| **Address** | Link | The home address, e.g. `http://192.168.1.1`. HOPS says under the field if it can't open what you typed. It comes first, so HOPS can suggest the name and icon (see below). |
| **Away address (optional)** | Link | See [Home and away](#home-and-away). |
| **Name** | all | Required. For a Note, the heading. |
| **Description** | Link, SSH | Small text under the name, also shown in the [hover popup](#the-hover-popup). Up to 2,000 characters. For a Note this field is **Body text**. |
| **Host**, **Port**, **User** | SSH | **Port** is 22 if left blank; **User** is optional. |
| **Away host (optional)**, **Away port** | SSH | See [Home and away](#home-and-away). |
| **Icon** | all | **Edit icon** (**Choose an icon** while there is none); see [Icons](#icons). **No icon** draws the tile as text only (below). Optional for a Note. |
| **Look** | Note | The note's shape: *Rounded* (default), *Speech bubble*, *Thought bubble*, *Sticky note*, *Pinned note*, *Taped note* or *Index card*; for a pinned note its pin, pin colour, pin position and droop, for a taped note where its tape goes, for a speech or thought bubble which side its tail or bubbles are on, and for a sticky note which corner is folded. See [Note tiles](#note-tiles). |
| **Colour** › **Colour** | all | A swatch, **Custom**, or *None* for the theme's colour. On a Note this section is called **Note colour**: the note's own colour, not its pin's. |
| **Colour** › **Background opacity** | all | Fades the tile's background only. |
| **Colour** › **Text colour** | all | *Auto* (default), *Light*, *Dark*. See [Text colour](#text-colour). |
| **Colour** › **Text opacity** | all | Fades the text. |
| **Colour** › **Icon opacity** | Link, SSH | Fades the icon. The status badge is never faded. |
| **Size** | all | A slider with 5 stops: *Small*, *Small+*, *Medium* (default), *Medium+*, *Large* (under **Icon**; on an SSH tile it is under **Display**). See [Sizes and the grid](#sizes-and-the-grid). |
| **Display** › **When clicked, open** | Link | See [When clicked, open](#open-modes). SSH tiles always open in your SSH app. |
| **Status check** | Link, SSH | **On** or **Off** (Off by default). See [Status checks](#status-checks). |
| **Move or copy** › **Move or copy to…** | all | See [Move or copy to…](#move-or-copy-to). |

Greyed italic text in an empty field is only an example, not a value.

**Name and icon filled in for you.** When you type a link tile's
**Address** and move on (Tab, Enter or clicking elsewhere), HOPS visits the
address and suggests a **Name** and an **Icon**:

- an app it recognises (the same way [Network
  Discovery](#network-discovery) does) gets the app's name and icon;
- a public site it doesn't recognise as an app, such as `google.com` or
  `youtube.com`, gets the site's icon from HOPS's built-in icons when it has
  one (an address on your own network never gets a guessed icon);
- otherwise the page's own icon is offered (it is added to **Settings ›
  Icons › Discovered** only when you make the tile with it), and the page's
  own title is the name. With no title, the name is the machine's name with
  the port, as the address spells it (`http://nas.lan:8080` becomes
  *nas (port 8080)*), or the address with the port (*10.0.0.5 (port 80)*),
  so it never reads as if it were an app's name. Discovery names unknown
  sites the same way.

Type an address without https:// and HOPS adds it for you.

HOPS never replaces a name you typed or an icon you picked, only an empty
field or one it filled in itself. A line under the **Address** always says
what happened: what was filled in and from where, that the address was
reached but not recognised, or that it couldn't be reached (and why), so you
can fill them in yourself. This also happens when you change an existing
tile's address.

**No icon.** In the **Icon** row, **No icon** draws a link or SSH tile as
text only: its name and description, centred. It still opens its address.
Choose an icon again to undo it. A tile with no icon chosen shows the
default icon, as before.

**Notes with an icon.** A note can have an icon. Without one it looks as
before: a heading and its text. With one, it looks like a link tile: the
name at the top, the icon in the middle and as much of the text as fits
below; hover over it (or focus it) to read all of it. Clicking a note still
does nothing.

The tile dialog has the same sections, in the same order, as the folder
dialog (Colour, Display, Status check, Move or copy).

The footer has **Delete** and **Duplicate** for an existing tile, then
**Cancel** and **Create** (new tile) or **Save**. **Duplicate** waits until
you have saved the dialog's changes (*Save your changes before
duplicating.*), so the copy is never of a half-edited tile.

On a tile, the name sits at the top and the icon fills the rest, with room
kept for one line of description, so tiles in a row line up whether or not
they have one. A long one-word name shrinks to fit, and a joined-up name
such as "HomeAssistant" breaks at its capital rather than mid-word.

### Text colour

Tiles, folders and tabs all have the same **Text colour** choice:

- **Auto** (the default): whichever of black or white is easier to read on
  the colour you picked. With no colour, the theme's text is used.
- **Light** or **Dark**: always white, or always black. If that would be
  hard to read on the colour, the dialog warns you (*Light text is hard to
  read on this colour…*) and suggests Auto or another colour.

Upgraded from HOPS 3.0? Some coloured tiles and tabs may now show black
text, because Auto picks the more readable one. Set **Text colour** to
*Light* to keep white.

### The hover popup

Hover over a tile or folder, or move to it with the keyboard, and a popup
shows its name in larger text, then its description, then any notes (such
as its away address). It is hidden while you drag in edit mode.

### Note tiles

A note is a heading and some **Body text**, with an optional icon. Clicking
it does nothing.

**Wide notes.** A note on a tab can be as wide as you like, up to the whole
row: in edit mode, drag its right edge (or select it and press Shift+Right
or Shift+Left). Its height follows its text: HOPS makes it just tall enough
for its heading and text, with a little room to spare, so that it fits on
any computer screen down to 1,280 px wide. On a computer the text-size
buttons don't change a wide note's text, as for other tiles, so it fits for
everyone who views it. The height changes again when you change the note's
width, text, icon or look. To make a wide note square again, pick a
**Size** in its dialog. Inside a folder a note is a normal square tile, and
on a phone a wide note is the full width of the screen.

**Text that doesn't fit.** If a note's text doesn't fit its tile (a small
note, or a narrow screen), the text fades out at the bottom and **More…**
appears in the note's corner: click it to read all of the text.

**Shapes.** Under **Look** in the note's dialog, pick how the note looks:

- **Rounded**: a rectangle with rounded corners, the same as a folder's Rounded look (default);
- **Speech bubble**: a rectangle with rounded corners and a tail at the bottom left;
- **Thought bubble**: a cloud with 2 small circles trailing below it;
- **Sticky note**: yellow paper (or the note's colour) with a folded corner;
- **Pinned note**: paper with a pin pushed into it at the top;
- **Taped note**: paper held on with see-through tape;
- **Index card**: a white card (or the note's colour) with ruled lines.

Every shape works at every size, wide notes too, and takes the note's
colour, opacity and text colour (set under **Note colour**, after **Look**).

**Pins and tape.** When you pick **Pinned note**, a **Pin** choice appears
just below the shapes:

- **Push pin** (the default), **Round pin** or **Flat pin**: pick the pin's
  colour under **Pin colour** (red unless you choose another);
- **Thumbtack**: a low metal dome, in **Brass** or **Silver**.

When you pick **Taped note**, a **Tape** choice appears instead: **Top** (one
strip across the top, the default), **Top corners** (a short strip across
each top corner) or **All corners** (a strip across each of the 4
corners).

The pin or tape sits across the note's top edge, partly above it, as a
real one would; the note's text always starts below it.

**Which side.** Some shapes let you choose where things go, just below the
shapes:

- **Tail** (Speech bubble): the tail at the bottom **Left** (the default),
  **Centre** or **Right**.
- **Bubbles** (Thought bubble): the small circles below the **Left** (the
  default), **Centre** or **Right**.
- **Pin position** (Pinned note): the pin at the top **Centre** (the
  default), **Left** or **Right**. It always keeps clear of the note's
  tick box and pencil while you edit.
- **Droop** (Pinned note, with the pin at the Left or Right): **Droops**
  tilts the whole note a little, hanging from its pin as paper does.
  **Straight** (the default) keeps it level. It hangs the same way while
  you edit, so nothing moves.
- **Fold** (Sticky note): the folded corner at the bottom **Right** (the
  default) or **Left**.

If you give the note another shape later, HOPS remembers its pin, tape and
these choices, so they are still there when you switch back.

### Sizes and the grid

Every tile and folder has one of 5 sizes, chosen on a single slider in
its dialog: *Small*, *Small+*, *Medium*, *Medium+* and *Large*. They are
square, and each step is a little bigger than the last (a Large is 4
times as wide as a Small). Inside a folder, each tile and folder keeps its own size,
or all of them are shown at the folder's **Contents size** (see **When
open, its tiles are** in [The folder dialog](#the-folder-dialog)). To make a
tile bigger or smaller, change its **Size**; tiles have no resize handles,
except that a note on a tab can be made wide (see [Note tiles](#note-tiles)).

The grid is twice as fine as in earlier versions, so you can place and
resize folders in half-steps. Your existing dashboards look as they did.

Tiles and folders never overlap. When you drop or resize something over other tiles and folders,
each one it covers moves down to sit directly below it, and anything
underneath moves down to make room, so everything keeps its order and
nothing jumps to the bottom of the tab. One Undo puts it all back.

<a id="open-modes"></a>
### When clicked, open

**When clicked, open** decides what clicking a Link tile does:

- **In a new tab** (default): opens the address in a new browser tab.
- **In this tab**: replaces HOPS with the service.
- **Inside HOPS (in a window over the dashboard)**: shows the service in a
  window on top of HOPS. Some sites refuse to be shown inside another page;
  use In a new tab for those.
- **Ask each time (new tab or this tab)**: asks first, with **Open in new
  tab** and **Open in this tab**.

### Icons

**Edit icon** (or **Choose an icon**, on a tab, folder or note with no icon
yet) opens the icon editor:

- Type a name for suggestions (↑/↓ to move, Tab or Enter to accept), for
  example `mdi:server`. Only names from the icon sets that come with HOPS
  work: they start `mdi:` (Material Design Icons), `simple-icons:` (Simple
  Icons), `fa6-solid:`, `fa6-regular:` or `fa6-brands:` (Font Awesome), or
  `iconoir:` (Iconoir).
  A name from any other icon set is refused, with that list.
- **Browse** opens **Choose an icon**: the same list as **Settings › Icons**,
  with the same **Search**, **Source**, **Category** and **Sort by**. A search looks
  through your own icons and every built-in icon at once (Dashboard Icons,
  the Icon library, Material Design, Simple Icons, Font Awesome and Iconoir), so the
  picker finds exactly what **Settings › Icons** finds. Click **Choose** on an
  icon to use it; the **×** at the top right closes the picker without
  choosing. Every built-in icon is kept inside HOPS, so they always show,
  with or without the internet.
  You can manage your own icons right there, the same way as in **Settings ›
  Icons**: **Edit…** renames an icon or changes its category, and
  **Delete** deletes it (if it is used somewhere, every place is listed
  first: tiles, folders, tabs and dashboards, and any icon, background or
  Discovery category or detector that shows it, each with
  **Locate**, and *If you delete it:* says what they will show instead; you choose **Delete anyway** or **Cancel**). **Upload icons**
  and **From address** always put the icon in the **Uploads** category, as
  the line under **Upload** says. To move one to another category, click its
  **Edit…**. Categories are added, changed (**Edit…**) and deleted in
  **Settings › Icons › Manage categories**, as the line under **Category**
  says. It is a line, not a link, so following it can't take you away from
  what you are editing.
- **From address** (in the picker, and in **Settings › Icons**) adds an
  icon from the web: in your browser, right-click the icon and choose
  **Copy image address**, paste it, click **Preview**, then **Add and use**
  in the picker (or **Add** in **Settings › Icons**).
  HOPS fetches the icon once and keeps its own copy, so the tile never
  depends on that website.
- The **×** beside the icon means **No icon**: it removes the icon.
- **Upload** adds your own image (PNG, JPG, GIF, WebP or SVG; up to 2 MB
  by default, set under **Settings › Global settings › Uploads › Largest
  icon**). It goes straight into the **Uploads** category, as the
  line under **Upload** says, named after the file: you'll find it in **Settings › Icons**
  and in the picker, ready to use on other tiles.
- **Icon background** puts a colour behind the icon.
- Click **Save** to use what you chose. **Cancel** (or the **×** at its
  top right, or Escape) closes it and keeps the icon the tile had. An
  icon you uploaded stays in **Uploads** either way: rename,
  move or delete it in **Settings › Icons**.
- If you delete, in **Browse**, the icon the tile was using, the tile's
  editor says *Icon deleted*: choose another icon, or **No icon**.

The tile's editor names the icon it uses, for example *Uploaded icon:
Plex*. A built-in icon says *Dashboard icon: …*, and an icon from
the web says which site it comes from.

**Light and dark versions.** Many built-in icons come in a light and a
dark version. HOPS picks the one that shows up best against what's behind
it, so a dark logo on a dark tile switches to its light version. On a
tile, folder or tab that is its **Colour** (or its **Icon background**
when it has one); with no colour, or a see-through one, it is the theme.
This happens even when you chose a version by name: *github-light* on a
light tile is drawn as *github*. The name you chose is kept, and your own
icons are never changed. The pickers still list every version.

![The icon picker](docs/screenshots/icon-picker.png)

**All icons are inside HOPS.** About 16,940 icons are built into HOPS: 2,296
app and service icons (the Dashboard Icons set: logos for homelab apps, some
with light and dark versions), about 7,450 Material Design icons, about 3,470
Simple Icons (brand logos), all 2,060 Font Awesome Free icons (solid, regular
and brands) and all 1,671 Iconoir icons (clean line symbols). The built-in
icons and your own icons are all kept inside HOPS, so they always show, with or without the internet; HOPS never fetches an icon from
the internet. Uploaded icons are stored on your HOPS server. A
picture you add is always kept in HOPS. Upload one and it is uploaded and
used. Add one **From address** and HOPS fetches it once and keeps its own
copy. When an icon arrives as a web address on another site (an imported
Homer, Dashy, Heimdall or HOPS file, a restored backup, or a tile, folder,
tab, detector or category icon saved by an older HOPS), HOPS tries **once**
to copy it into your icons (category **Uploads**) and uses that copy: an
import does it as the file comes in, and older data is done once, on the
first start after HOPS is updated or a backup is restored, before it starts
showing pages. The same picture twice is one icon. If the address is one of
the Dashboard Icons that come with HOPS, HOPS uses its own copy. One HOPS
couldn't copy (the site said it isn't there, HOPS couldn't reach the site,
it isn't a picture, it is too large, or the time ran out) is **removed**:
a tile shows HOPS's plain icon, and a folder, tab or category has
no icon. HOPS never tries again by itself. See
[Pictures HOPS removed](#pictures-hops-removed). To use the picture again,
copy it in with **From address**, then choose it.
**All icons are inside HOPS**, on **Settings › Icons**, shows the counts. The
largest icon file you
can upload is said under the **Upload** button.

**Settings › Icons** is one list: your own icons and every built-in icon,
mixed together, with one row of controls at the top. The icon picker
(**Browse** in the icon editor) is this same list.

- **Search** finds an icon by its name or its category's name, and one of
  your icons by the name of a tile, dashboard, tab or folder that uses it
  (type *Media* to find the icons used on your Media tab). A built-in icon
  is also found by its full name, such as *mdi:server*. The count beside
  **Search** says how many match (*Found n of m*).
- **Source** chooses whose icons are listed: **All icons** (to start with),
  **Yours**, **All built-in**, or one built-in set (**Dashboard Icons**,
  **Material Design**, **Simple Icons**, **Font Awesome** or **Iconoir**),
  each with how many icons it holds.
- **Category** lists HOPS's categories with how many icons each holds in
  the chosen Source, for example *Media & Streaming (14)*: **Uploads** and
  **Discovered** first, then the rest A to Z, your own categories
  included. Every app icon (Dashboard Icons) is in one of them: the
  Dashboard Icons project's own category where it clearly fits one, else
  HOPS's own list of app names, else **Other apps**; an app's light and
  dark versions go with it. HOPS also puts some Material Design and Font
  Awesome icons in its categories (an icon can be in 2, such as a
  database in both *Databases* and *Storage*). A category with no icons
  in the chosen Source is left out of the list; **Uploads** and
  **Discovered** always show under **All icons** and **Yours**.
- **Sort by**: **Name**, **Most used** or **Not used first**. While you type
  a search it also offers **Best match** and starts on it: the exact name
  first, then names that start with what you typed, then the rest.

When nothing matches, the list says so (*Nothing matches "plex" in Media &
Streaming.*), with **Clear search** (or **Clear filters**, when you chose a
category or source too) to show everything again.

Each icon has its own group, laid out like the **Duplicates** report. Its
top line shows the icon, the name, and a small line with what it is and
how much it is used (*used by 3 tiles*, or *not used*). A built-in icon
says **Built-in** and its set, for example *Built-in · Material Design*;
one of yours says its category, and how it came in when that isn't
already clear (see below). On the right: **Edit…** (rename it, or move
it to another category; a built-in icon too), **Copy name** on a built-in
icon (to type it in where an icon's name is asked for), and **Delete** on one of yours.
Under that line, every place that uses the icon is always listed, each on
its own small used-by line: a tile shows its name in bold and where it is
(*Home › Main › Media*), with **Locate** (go to it on its dashboard) and
**Edit…** (the tile's own dialog, the same as in the reports; change its
icon there and the tile moves under its new icon). A folder, tab or
dashboard says what it is, with **Locate**. So does a category (icon,
background or Discovery) or a detector that shows the
icon: its **Locate** opens the Settings page where it is listed (for a
category, that page's **Manage categories** dialog, with it marked). An icon used in more than 5
places lists the first 5, then **Show all 12** (and **Show fewer**). If
HOPS couldn't work out where icons are used, a red message says so at the
top, each icon says *where used: unknown*, and nothing is listed. An icon
whose file HOPS couldn't check says *Couldn't check the file*.

A name too long for the line ends in "…" (point at it, or click it, to see
it all), and an upload saved without a name shows only the start of its
long code name. Without a mouse, Tab to a cut name and press Enter to show
it whole. **A bigger icon:** point at an icon's thumbnail, or Tab to
it, to see it large with its name and where it comes from; on a phone, tap
it (tap again, or press Escape, to close it). **Edit…** shows the icon
large at the top of its dialog too.

**Upload icons** (one or several at a time), or add one **From address**.
Both always go into **Uploads**, as the line under **Upload** says: *Uploads
go into Uploads in Settings › Icons. To move one, open Settings › Icons and
use its Edit…*. A line there reminds you to add only pictures you have the right to use; HOPS keeps its own copy (the same line is wherever you add a picture, in the pickers too).

Material Design, Font Awesome and Iconoir sort their own icons into categories,
such as *Weather* or *Animals*. When **Source** is **Material Design**,
**Font Awesome** or **Iconoir**, **Category** lists that set's categories instead of
HOPS's: A to Z, each with how many icons it holds, for example
*Weather (159)* in Material Design, ending with *Other* (that set's icons
in none of its categories). Pick one to show only those icons; it works
together with **Search**. Font Awesome's solid, regular and brands icons
share one list: *Animals* holds the animals of every style. Pick another
Source and **Category** goes back to **All categories**; so does **Clear
filters**. The categories come with HOPS, so they work with no internet.

To add, change or delete your own icon categories, click **Manage
categories** at the top of the page (beside **Upload icons** and **From
address**). It opens **Icon categories**, which lists your own categories,
then the built-in ones (which can't be changed or deleted, but you can use
them). Every category can have its own icon (optional), shown on its row; a
category with no icon shows just its name. Each change is saved straight
away; close the dialog with the **×** at its top right.

- **Add a category**: type its **Name** and press **Add category** (beside
  the name). A name must be new in this list. It starts with no icon.
  **Edit category** then opens for the new category, so you can choose an
  **Icon** (click **Choose an icon**) and click **Save**, or click **Cancel**
  to leave it with no icon.
- **Edit…** on a row opens **Edit category**, with **Name** and **Icon**.
  Change either and click **Save**. To remove a category's icon, click **No
  icon** (beside **Icon**), then **Save**.
- **Delete** asks where its icons should go first, so no icon is lost.

**Manage categories** on Settings › Backgrounds and on Settings › Discovery ›
Detectors works the same way. The 3
lists are separate: an icon category and a background category can share a
name, and changing or deleting one leaves the others as they are.

**Rows per page.** A long list shows one page at a time, with the same
page buttons as a folder (« ‹ 1 2 3 › », the page you're on in bold), how
many it is showing (*Showing 51–100 of 7,421*) and **Rows per page**:
25, 50, 100 or 200 (50 to start with). Each list remembers your choice in
this browser. Every list follows one rule: it pages once it shows more
than 25. **Settings › Discovery › Detectors** and **Settings ›
Backgrounds** page the same way.

**Found n of m.** Every list with a **Search** (Settings › Icons,
Backgrounds, Detectors, the latest scan's results, Check all links,
the dashboard and tab order lists, and the icon and background pickers)
says how many are left beside **Search** while the search, a category or a
filter narrows it: *Found 12 of 2,309*. With nothing left it says *Found 0
of …* beside the "Nothing matches …" line and its **Clear** button.

**Where icons from your devices go.** When you save a tile with a device's
own icon (the one its web page shows in your browser's tab), HOPS saves a
copy in your icons, in **Discovered in Settings › Icons** (called *Found on
your network* before 3.2; HOPS renames it when it starts, unless you gave
it another name). Nothing is saved if you cancel the tile's dialog. You
find them in **Settings › Icons** and in the icon picker: choose
**Discovered** in **Category** to show only those. An icon filed somewhere other than
where it would normally go has a small tag saying where it came from:
**Uploaded**, **Discovered** or **From an address** (an upload in
**Uploads** needs no tag: the category already says it). Icons added
**From address** go in **Uploads** (on **Settings › Icons** and in the icon
picker), tagged **From an address**.
If the same icon arrives both ways, HOPS keeps the first one and its tag.

Every uploaded image is listed there. Icons that earlier versions of HOPS
didn't list (uploaded from a tile before 3.2, or brought in by an import
or a restored backup) are added to **Uploads** when HOPS starts, named
after the first tile that uses them, or after the file if nothing does.
If one can't be added, a notice says which file and why.

---

## SSH script tiles

An **SSH script** tile runs a script on another computer when you click
it, and shows you what the script prints. Restart Plex on the media
server, pull new container images, check the disk on the NAS: each one is
a tile, and a click is all it takes. You don't need to open a terminal or
type a password, and HOPS never holds an SSH key.

It works through the **HOPS helper**, a small program you install once on
each computer that should run scripts. The helper connects out to HOPS
and runs a script only when one of your tiles asks for it.

### Adding a computer

**Settings › HOPS helpers** starts with how it works, in 3 steps: add a
computer, put scripts in its HOPS actions folder, make a tile.

Click **Add a computer**. It goes step by step:

1. **Which system.** HOPS picks the kind of computer you're browsing from
   (Linux, Windows or macOS; Linux for anything else, such as a phone).
   Click another one to switch.
2. **The command.** HOPS says where to paste it and which account to be
   signed in as, then shows the command, with **Copy**. Paste it on the
   computer that should run the scripts and press Enter. It downloads the
   HOPS helper from your HOPS, sets it up to start when the computer starts,
   and links it to HOPS.
3. **Waiting.** HOPS waits for the computer to connect. When it does, the
   steps fold back to the **Add a computer** button, and the new computer's
   entry in **Your computers** is highlighted (and scrolled into view) with
   *"…" is connected*, who the scripts run as, **Next:** where to put them,
   and **Add another computer**, with the **×** at its top right to close it. If the
   computer is removed before you close it, the steps come back, done, and say so; the
   command that was used is never offered again. **Cancel** closes the
   steps at any time.

- **Linux.** Paste the command in a terminal, signed in as the account the
  scripts should run as. It asks for your sudo password. It downloads with
  `curl`, or `wget` if there's no `curl`, and says so if the computer has
  neither. It needs `sudo`, systemd (version 235 or later) and `groupadd`,
  which most distributions have. On a computer without `sudo`, the command
  says how to run it as root instead (the scripts then run as root, and
  you add `--as-root` to say that's what you want). The helper's log is
  `/var/lib/hops-helper/helper.log` (also in `journalctl -u hops-helper`).
- **macOS.** Paste the command in Terminal, signed in as the account the
  scripts should run as. It asks for your password (the account must be
  an administrator, as for any `sudo`). It works on Intel Macs and on
  Apple silicon (M1 and later), and needs nothing extra: you don't need to
  turn on Remote Login, because nothing on the Mac listens on the network.
  The helper starts when the Mac starts, before anyone signs in. Scripts
  find programs in `/opt/homebrew/bin` and `/usr/local/bin` (Homebrew,
  Docker Desktop) and then the system folders; give anything else by its
  full path. They run with the group `hops-helper` as their main group
  (rather than `staff`), which matters only to a script that checks it.
  The helper's log is `/Library/Logs/HOPS helper/state/helper.log` (also
  in the Console app, under Log Reports); anything it says before that log
  opens, or a crash, goes to `/Library/Logs/HOPS helper/stderr.log`.
- **Windows.** Signed in to the account the scripts should run as, open
  PowerShell as administrator: click **Start**, type *powershell*, click
  **Run as administrator** on the right, then click **Yes**. Paste the
  command there. In an ordinary PowerShell it installs nothing and says how
  to open the right one. The account must be an administrator on that
  computer. If Windows asks for a name and password instead of **Yes**, it
  isn't one: click **No**, or the scripts would run as the account whose
  password you type. The helper's log is
  `C:\ProgramData\HOPS helper\state\helper.log` (ProgramData is hidden:
  paste the folder's path in File Explorer's address bar and press Enter).

Each command works once, for 1 hour, and says how long it has left. Once it
expires it is struck through and can't be copied: **Get a new command**
gives a fresh one. If a first install fails, it takes its computer back out
of HOPS, so you can simply run a new command.

**If security software stops the install.** The command downloads a new
program, sets it to start with the computer, and that program runs scripts.
Some security software takes that for an attack. If the install stops part
way, look at the software's notifications to see what it stopped. HOPS can't
take its computer back out then, so the computer stays in the list with a
note that its helper *has never connected*. Once the install works, remove
that entry if the same computer is listed twice.

**Options** (folded away under the command; most people never need them):

- **Scripts folder on that computer (optional)** puts the scripts somewhere
  other than the default folder (below). The folder can only be chosen on
  the computer itself, with the command: HOPS can show it but never change
  it.
- **Computers reach HOPS at …** is the address the helper uses to reach
  HOPS. It starts as the address you're browsing HOPS on; click **Change**
  if the other computer reaches HOPS by another name. Use HOPS's own
  address, not one through a sign-in proxy.

With no computers yet, the page shows one **Add a computer** button and
nothing else.

### Your computers

Each computer is listed with what HOPS knows about it, and the list keeps
itself up to date (there's nothing to refresh):

- Its name: type a new one and choose **Save** (or press Enter) to rename the
  computer; **Cancel** puts the saved name back. A name you haven't saved
  says *Not saved yet*, and leaving the page asks first. Then a dot and its state:
  *Online*, *Offline · last seen …*, *Online · update needed*, or *Helper
  uninstalled*.
- One line with its system, who **scripts run as**, its helper version and
  the day it was added, then when the computer last said them (*as of its
  last hello, 13 Nov 2026, 06:12*: the helper says them each time it
  connects). If something it sent was too long or partly unreadable, a
  line says HOPS shortened it.
- When 2 computers have the same name and system (for example after you
  uninstall the helper and add the computer again), the older one says
  *Another computer named "…" was added after this one (on 13 Nov 2026,
  06:08). If it's the same computer, this one is out of date: remove it.*,
  with **Remove this one**. HOPS never removes it by itself, because 2
  computers can share a name.
- Its scripts, asked from the computer itself when the page opens (and
  again when it connects or disconnects), with the folder they're in and
  when it answered: *3 scripts in ~/HOPS actions, as of 13 Nov 2026,
  06:12* (in the [Date and time style](#dates-and-times)), or *No scripts
  in ~/HOPS actions yet, as of …*. Files it doesn't use are listed with the
  reason. When HOPS can't reach the computer, it says so instead, with what
  to do (*Couldn't reach "…" — it isn't connected to HOPS. Check it is
  switched on and the HOPS helper is running.*), and shows no list;
  **Retry** under it asks again. When its helper was uninstalled, it says so
  instead, and **Manage ▾** holds only **Remove from HOPS**. When the helper can't read the folder, it
  says why and what to do.
- When it was added but its helper *has never connected*, a banner says so
  from 2 minutes after it was added: the install probably didn't finish on
  that computer. It says where to look and what to do next.
- When its helper is older (or newer) than HOPS, a banner says so, with
  **Show how**. A helper too old for this HOPS gets no runs.

Once a computer is added:

- It starts with the computer and runs with nobody signed in, so headless
  servers work. After a reboot it shows as *Online* again on its own
  (about 20 to 25 seconds after the restart in our tests).
- Nothing on that computer listens on the network: the helper connects out
  to HOPS. If the computer gets a new address from DHCP, it keeps working.

**Manage ▾** on each computer holds the jobs you do now and then. Each one
says when you'd use it, and opens its command only when you choose it:

- **Update the helper**: after you update HOPS. It keeps the computer's
  pairing and its folder. If the helper is already this HOPS's version, it says
  so, and there is nothing to do. The update command works for 1 hour.
- **HOPS has a new address**: for when HOPS moves (a new server, a new
  name). Change the address computers use for HOPS first, then run this
  command on each computer. It keeps the computer and its tiles. When you
  change the address, the page reminds you that the computers still use
  the old one.
- **Uninstall the helper from** *its name*: takes the HOPS helper off that
  computer (not the one you're browsing on).
  The HOPS actions folder and your scripts are kept. On Linux and macOS it
  uses `sudo`, which asks for your password. On Windows, open PowerShell as
  administrator (click **Start**, type *powershell*, click **Run as
  administrator** on the right, then click **Yes**, or enter an
  administrator's name and password if it asks) and paste the short command: it
  fetches the uninstall from HOPS (so that computer must reach HOPS at the
  address you saved for helpers), runs it and says what happened. In an
  ordinary PowerShell it changes nothing and says how to open the right one.
  If the helper isn't installed there, it says *The HOPS helper isn't
  installed here* and changes nothing. If that computer can't reach HOPS,
  the command says *Couldn't get the uninstall from HOPS, so nothing was
  changed* and why; you can still uninstall directly by opening PowerShell
  as administrator and running
  `& 'C:\Program Files\HOPS helper\hops-helper.exe' uninstall`. Over plain
  http, anyone on the network could change the uninstall the command
  fetches (it runs as administrator), so on a network you don't
  trust use that direct command, or an https address.
  It ends by saying whether HOPS still lists the computer. HOPS keeps a
  computer that has ever linked, so you usually remove it here too with
  **Remove from HOPS**: until you do, a copy of its old pairing still
  works.
- **Remove from HOPS**: takes the computer out of HOPS, after asking. Its
  helper can no longer reach HOPS. A computer that SSH script tiles use
  can't be removed: HOPS says *Can't remove "…" from HOPS yet*, lists those
  tiles (dashboard › tab › folder › tile, each with **Locate**; see
  [Locate](#locate)) and says to choose another computer for each of them
  first (in edit mode: the tile's **Edit…** › **Computer**), or delete
  them; its only button is **Cancel**. With no tile using it, the question
  says *No tile uses it.*; if the dashboards couldn't be read it says so,
  and HOPS checks as it removes and refuses, naming the tiles, if any use
  it. Afterwards the uninstall command is shown, with where and how to run
  it (not when the helper was already uninstalled), and the computer stays
  in the list until you click **Dismiss**.

  To run the helper program itself by hand to uninstall it, it must run with
  administrator rights. It says so if it doesn't: on Linux and macOS
  *This needs administrator rights…* (run the same command with `sudo` in
  front); on Windows it says how to open PowerShell as administrator.

### The folder is the list

Each computer has a **HOPS actions** folder. Every script in it can be run
by a tile, named after its file without the extension (`restart-plex.sh` is
*restart-plex*). There is no list to keep anywhere else: add a file and
it's a script you can pick, delete it and it's gone.

| Computer | Folder | What counts as a script |
|----------|--------|-------------------------|
| Linux | `~/HOPS actions` (in the home folder of the account that ran the command) | A `.sh` file, or any file marked executable (its `#!` line is used) |
| macOS | `~/HOPS actions` (in the home folder of the account that ran the command) | As on Linux, and a `.command` file too |
| Windows | `Documents\HOPS actions` | `.bat`, `.cmd`, `.ps1` and `.exe` |

A `.sh` or `.command` file that isn't marked executable is run by `sh`,
whatever its `#!` line says. To have its `#!` line used (zsh, bash,
python), mark it executable: `chmod +x file`.

Hidden files are skipped, and so are 2 files with the same name (for
example `backup.sh` and `backup.bat`): the computer's entry under **Your
computers** says why.

The first install puts 4 example scripts in a folder it makes, so you
have something to try at once. They have the same names on every computer
(`.sh` on Linux and macOS; `.bat` or `.ps1` on Windows), and none of them
changes anything:

| Script | What it shows |
|--------|---------------|
| *example-say-hello* | A greeting naming the computer and the account the script runs as |
| *example-system-info* | The computer's name, its system and version, how long it has been up, and the free space on its main disk (Windows: the system drive) |
| *example-slow-count* | Counts from 1 to 10, one a second: live output, the timer and **Stop** |
| *example-fails* | Prints an error and exits with code 3: what a failed run looks like |

They are made only in a folder an install makes itself (the first
install, or a later one given a folder that isn't there yet). An update
never puts back one you deleted from your folder and never changes one you
edited, so delete them or copy them to make your own. If one couldn't
be written, the install says which and why, and running the install
command again tries that one again.

### Who the scripts run as

Scripts run as **the account that ran the install command**, with that
account's files, SSH keys and settings, and with nobody signed in.

- They are not run as administrator. On Linux and macOS, `sudo` in a
  script works only for commands that account may run without a password
  (a `NOPASSWD` rule), because nobody is there to type one. On Windows, a
  script gets the account's ordinary rights, not the elevated ones, even
  though that account is an administrator. So it can't do what Windows
  would ask you to allow, such as restarting a Windows service or changing
  files in `C:\Program Files`.
- **Windows: no network-share credentials.** The helper runs from a
  start-at-boot scheduled task that stores no password ("S4U"). That's
  safer, but it means a script can't use that account's saved credentials
  for network shares or mapped drives. Reach other machines over SSH
  instead (see the examples).
- **Linux and macOS: the actions folder must be yours alone.** Other users
  must not be able to change the HOPS actions folder or the scripts in it.
  If they can, the helper won't run them: the folder shows *Other users can
  change the HOPS actions folder …, so the helper won't run anything from
  it*, and such a script is listed as ignored with *other users can change
  it, so the helper won't run it*. Make it yours alone (for example
  `chmod go-w` on the folder or the script), then press **Refresh**. The
  helper also runs at most 16 scripts at once; a 17th ends as *Couldn't
  start* until one finishes.
- **macOS: some folders are off limits.** macOS keeps background
  programs such as the helper out of Desktop, Documents, Downloads, iCloud
  Drive and other disks, even though the account itself can open them. So
  keep the HOPS actions folder outside those (the default, `~/HOPS
  actions`, is fine); the install warns if you choose one of them, and the
  computer's entry under **Your computers** says *The HOPS helper can't
  read the HOPS actions folder …*, with what to do. The same
  goes for what a script touches: a script that reads or writes in those
  folders is refused there. If a script really needs them, give
  `/Library/Application Support/HOPS helper/hops-helper` **Full Disk
  Access** (System Settings › Privacy & Security › Full Disk Access, **+**,
  then Cmd-Shift-G to type the path), and check it again after updating
  the helper. Helpers before 3.2 were in `/usr/local/bin/hops-helper`: the
  update moves the program to its new folder, which only an administrator
  can change, so give Full Disk Access again to the program at its new
  place.
- A script can't ask you anything: there is nobody to type a password or
  answer a question. Use options that fail instead of waiting, such as
  `ssh -o BatchMode=yes` or `plink -batch`.

### Making a tile

In edit mode, add a tile and set **Tile type** to **SSH script — runs a
script on a computer with the HOPS helper**.

The settings come in labelled groups:

| Group | Setting | Notes |
|-------|---------|-------|
| **What it runs** | **Computer** | Required. The computers in Settings › HOPS helpers, offline ones marked. If none has the helper yet, the dialog links there. |
| | **Script** | Required. The scripts in that computer's HOPS actions folder. Choosing one fills an empty **Name**. The list is asked from the computer as you choose it, and says when it answered (*as of …*). If HOPS can't reach the computer, it says so, with what to do, and you type the script's name instead. |
| **Name** | **Name**, **Description** | As for other tiles. |
| **When it's clicked** | **Run straight away** or **Ask "Run …?" first** | Run straight away is the default. Asking first, HOPS asks *Run "name" on computer?* before it runs. |
| **While it runs** | **Show what the script prints** | On (the default): a window opens and shows what the script prints, as it prints it. Off: you only get a message when it starts and when it ends. Errors always show. Off also keeps what the script prints from anyone who isn't signed in: they get only how it ended. |
| | **Stop it if it's still running after** | Tick it and give minutes or hours: HOPS stops the script if it's still running then. |
| **Who can run it** | **Anyone who can see this dashboard** or **Only people signed in to HOPS** | A new SSH script tile starts on **Only people signed in to HOPS**: signed-out visitors see the tile but not its computer or script, can't run it, and see nothing of its runs. Choose **Anyone who can see this dashboard** only when anyone who can open HOPS may run the script, without signing in. Duplicating or copying a tile keeps its choice. An imported SSH script tile always starts on **Only people signed in to HOPS**, even from a HOPS export; the import's list names each one the file let anyone run. |

Under the groups, **In short** says in one sentence what a click on the
tile will do (which script, on which computer, as which account, and how),
and changes as you edit.

SSH script tiles have no status check. A tile names its computer, so a
dashboard exported to another HOPS needs that computer added there; until
then the tile says its computer isn't set up on this HOPS.

### Is its computer connected?

An SSH script tile shows whether its computer is connected before you
click it, with the same dot in the same corner as a link tile's status
check, in edit mode too. Point at the dot to see what it means:

| Dot | Meaning |
|-----|---------|
| Green | *"…" is connected.* A click runs the script now. |
| Red | *"…" is offline: this tile can't run until it connects.* Check the computer is on and its helper is running. |
| Red | *The HOPS helper was uninstalled from "…"…* Choose another computer in the tile, or add that one again (Settings › HOPS helpers) and choose it. |
| Red | *This tile's computer isn't set up on this HOPS.* Choose a computer in the tile, or add it in Settings › HOPS helpers. |
| Red | *The HOPS helper on "…" is too old for this HOPS…* Update it (Settings › HOPS helpers). |
| Grey | HOPS couldn't say, with the reason (for example HOPS can't be reached). Never shown as green. |

The dot changes within about 30 seconds of the computer going offline or
coming back, without reloading the page (and at once when you come back to
a tab that was in the background), and pulses when it does (as the
[Animations](#animations) setting allows). It comes from the helper's own
connection to HOPS, so it isn't a status check: SSH script tiles never
appear in Dead links or failure history.

A tile set to **Only people signed in to HOPS** shows no dot to someone
who isn't signed in: they see the tile, but nothing of its computer or
script.

In edit mode the dot is about the saved tile. If you add a script tile or
choose another computer for one, its dot is grey and says *Save the
dashboard to see whether "…" is connected.* until you save.

### Running a script

Click the tile. With **Show what the script prints** on, the run window
opens. Under its title it says which computer the script runs on, once HOPS
has named it. One coloured bar at the top always says how it's going: it
starts with **Running** and a timer, with **Stop** beside it, and ends with
how it ended (below).

- What the script prints appears line by line. Lines the script writes as
  errors are marked in the error colour. What it prints and its errors reach
  HOPS separately, so when a script writes both within a few thousandths of a
  second, the errors can show above or below the lines printed beside them.
  Lines of the same kind always keep their order.
- **Stop**, and **Stop it if it's still running after**, end the whole
  script, including any programs it started.
- The **×** at the top right closes the window; while the script runs, the window
  says *Closing this leaves the script running*, and the script carries on.
  Click the tile again to open its window: one run per tile at a time, so a
  click while it's running shows that run instead of starting another.
- Once the run is over, **Run again** runs the same tile again, just as a
  click on it would (asking first if the tile asks first).
- For very long output, the window keeps the last 2,000 lines and says how
  much it trimmed. HOPS itself keeps the last 1 MB of each run, for anyone
  who opens it later, for 10 minutes after the run ends.

The tile shows its run too, window or not: a ring travels round its edge
while it runs, a tick when it finishes, and a shake with a red edge when it
fails. The red edge stays until the next run. (The ring, tick and shake
follow the [Animations](#animations) setting; the red edge always shows.)

How a run ends, as the run window's bar says it:

| Message | Meaning |
|---------|---------|
| **Finished** *in 5 seconds. It worked.* | The script ended with exit code 0. A run shorter than a second says *in under a second*. |
| **Failed** *after 5 seconds: the script ended with error code 3.* | The script ended with an exit code other than 0 (here 3). If it wrote errors, the bar adds *Its error messages are marked in red below.* |
| **Stopped** *by you after 5 seconds.* | Someone clicked **Stop**. |
| **Stopped** *after its time limit (10 minutes).* | **Stop it if it's still running after** ended it. |
| **Couldn't start.** *…* | The helper couldn't start it, with the reason. |
| **Couldn't start.** *This computer's HOPS actions folder has no script called "…".* | The file was renamed or deleted. |
| **Ended early.** *The helper on "…" restarted, which stops a running script.* | The helper restarted during the run (an update, a reboot, a crash). |
| **Ended early.** *"…" stopped answering while "…" ran; its end wasn't seen.* | The computer went offline during the run. |
| **Ended early.** *"…" was removed from HOPS during this run; its end wasn't seen.* | Someone removed the computer in Settings. |
| **Lost contact.** *"…" didn't answer Stop, so HOPS can't tell whether the script stopped. Look on that computer.* | You clicked **Stop** and heard nothing back for 2 minutes. The script may still be running. |
| **Lost contact.** *HOPS restarted while "…" ran; its end wasn't seen.* | HOPS itself restarted. |
| **Lost contact.** *…* | This page stopped getting the run's output (for example the connection dropped). The script may still be running. |

When a tile can't run at all, the bar says **Couldn't run.** and why:

| Message | What to do |
|---------|-----------|
| *"…" isn't connected to HOPS right now, so "…" can't run. Check it is switched on and the HOPS helper is running.* | Switch the computer on, or start its helper (it starts with the computer). |
| *The HOPS helper was uninstalled from "…", so "…" can't run…* | Add the computer again (Settings › HOPS helpers › Add a computer), then choose it in the tile. |
| *This tile's computer isn't set up on this HOPS.* | Choose a computer in the tile, or add it in Settings › HOPS helpers. |
| *The HOPS helper on "…" is too old for this HOPS…* | Update it: **Manage › Update the helper** (Settings › HOPS helpers). |
| *"…" runs only for people signed in to HOPS. Sign in to run it.* | The tile is set to **Only people signed in to HOPS**. |
| *Too many runs started from here in the last minute. Wait a moment.* | A limit against runaway clicking. |
| *Too many run outputs are open from here at once. Close some and try again.* | One network address can have 8 run windows open at once. People behind one router share an address. |
| *HOPS is holding as much script output as it can (8 MB). Try again when a run ends.* | Many long runs are going at once. |

**If the helper restarts during a run** (an update, a reboot or a crash),
the script is ended along with it, on Linux and on Windows, and the run
says *The helper on "…" restarted*. On macOS the helper ends its scripts
itself as it stops (for an update or a reboot), and if it was killed or
crashed, it stops what was left running as soon as it starts again (a few
seconds later; its log says what it stopped). Don't update a helper while
a long script is running on it.

**If HOPS restarts during a run,** the script goes on running on its
computer, but HOPS doesn't show how it ends. **Restart HOPS**, **Restore** and
**Factory reset** name the scripts that are running before you go ahead.

### Example scripts

Scripts are yours: HOPS doesn't check them. Test each one by hand first,
as the account the helper runs as. Some starting points (the names are
examples; use your own):

**Linux: a command on this computer** (`~/HOPS actions/pull-images.sh`):

```sh
#!/bin/sh
# Pull new images for the media stack and restart what changed.
set -e
cd ~/media-stack
docker compose pull
docker compose up -d
```

The account needs to be allowed to use Docker (for example, in the
`docker` group).

**Linux: a command on another machine over SSH**
(`~/HOPS actions/restart-plex.sh`):

```sh
#!/bin/sh
# Restart Plex on the media server, with this account's SSH key.
ssh -o BatchMode=yes admin@media.example.lan 'sudo systemctl restart plexmediaserver'
```

`BatchMode=yes` makes ssh fail at once instead of waiting for a password.
Connect once by hand as the same account first, so the server's key is
already known. On the server, `admin` needs a `NOPASSWD` sudo rule for that
one command.

**Windows: a command on another machine with PuTTY's plink**
(`Documents\HOPS actions\Restart Samba.bat`):

```bat
@echo off
rem Restart file sharing on the NAS, with a PuTTY key.
plink -batch -i "%USERPROFILE%\.ssh\nas.ppk" admin@nas.example.lan "sudo systemctl restart smbd"
```

`-batch` makes plink fail instead of asking a question. Connect once by
hand first so the NAS's key is known. Windows' own `ssh` works the same
way: `ssh -o BatchMode=yes admin@nas.example.lan "..."`.

**Windows: PowerShell** (`Documents\HOPS actions\Disk space.ps1`):

```powershell
# Show how full each drive is.
Get-PSDrive -PSProvider FileSystem |
  Select-Object Name, @{n='Used GB';e={[math]::Round($_.Used/1GB,1)}}, @{n='Free GB';e={[math]::Round($_.Free/1GB,1)}} |
  Format-Table -AutoSize
```

PowerShell scripts run without changing your execution policy.

**Names on Windows.** A `%` in a `.bat` or `.cmd` file's name is fine. A
script whose own name contains `&` must put its name in quotes if it
prints it, for example `echo "%~nx0"`, or Windows reads the `&` as a
second command.

### Plain http

The install commands, and the helper's link to HOPS, use HOPS's address
exactly as given. On plain `http://`, the download and the link are not
encrypted, so anyone who can watch that network could read or change
them. Use an `https://` address (for example behind a reverse proxy with
a certificate), or keep HOPS and its helpers on a network you trust.

### Why it works this way

Scripts are their author's responsibility: HOPS only runs them and shows
what they print. What a script does, and that it is safe, correct and
robust, is up to whoever wrote it.

- HOPS stores no SSH keys or passwords and can't log in anywhere. It can
  only ask a paired helper to run a script that the computer's owner put
  in its HOPS actions folder, and that a tile names.
- The folder is chosen on the computer, never from HOPS, so HOPS can't
  turn an ordinary system program into a script a tile can run.
- Nothing on the computer listens on the network: the helper connects out
  to HOPS.
- The install and update commands check the helper they download before
  they run it.
- HOPS doesn't log in to your machines over SSH itself, and has no web
  terminal: that would mean keeping keys on the HOPS server, where one
  break-in would reach every machine.

The honest limits:

- Someone who controls your HOPS can run the scripts its tiles name. Put
  only scripts in the folder that you're happy for a tile to run.
- A tile set to **Anyone who can see this dashboard** can be run by
  anyone who can open HOPS, without signing in. New SSH script tiles start
  on **Only people signed in to HOPS**; keep that for anything risky.
- On Windows, the Yes/No prompt during the install protects against
  someone else installing as you, not against malware already running as
  you.

---

## The editor

![Edit mode, with the toolbar and a selection](docs/screenshots/edit-mode.png)

Click the **pencil** in the top bar (*Enter edit mode*) to start editing the
dashboard you're on. It turns into an **Editing** badge; click it again to
leave edit mode. Step-by-step introduction: [Zero to Dashboard Hero](QUICKSTART.md).

### The toolbar

Pinned to the bottom of the screen while you edit, from left to right:

| Button | What it does |
|--------|--------------|
| **Add tile**, **Add folder**, **Add tab** | Adds to the tab (or the open folder) you're looking at, at the dashboard's **Size for new tiles and folders** (see [A dashboard's own settings](#a-dashboards-own-settings)). If it doesn't fit on a folder's page, it goes on the next page, and that page is shown. |
| **Dashboard** | **Edit dashboard**: the dashboard's **Name** (and address), **Header**, **Background** and **Settings**. |
| *Unsaved changes* | Shows while your draft differs from what is saved. |
| **Undo** (Ctrl+Z) / **Redo** (Ctrl+Shift+Z or Ctrl+Y) | One step at a time: a drag, a resize, a delete, or everything changed in one dialog. |
| **Discard** | Throws away everything since the last save. Asks first (*Discard changes?*); **Keep editing** backs out. |
| **Save** (Ctrl+S) | Stores your draft. A *Saved "…"* message, with the dashboard's name, confirms it. |

Save is always at the right-hand end, as in every dialog (Cancel, then the
main action). In a narrow window (640 px and narrower) the toolbar's buttons
show only their icons (point at one, or hold it, for its name), except
Save, which keeps its word. The toolbar wraps onto a second row rather
than scrolling, so every button, Save above all, stays in view. Notices
sit above the toolbar, so they never cover Save.

On a Mac, use Cmd where this guide says Ctrl.

While editing, an **Export dashboards** button also appears in the top bar
(see [Export](#export)).

### Selection

Select several tiles and folders and act on them all at once: delete,
put them in a folder, move them to another dashboard, copy them, set their
size or status checks, or drag them together.

- Click a tile or folder to select it. A plain click selects just that
  one tile or folder.
- **Tick boxes.** Point at a tile, note or folder and a round tick box appears
  in the same place on every one: just inside its top-left corner, never
  over the tile next to it. Nothing moves to make room for it (it may sit over the first letter
  of a long name). Click it to add the tile or folder to the selection, or take
  it out, without losing the others. Once something is ticked, every
  tile's and folder's tick box shows, so you can go on ticking. On a touch screen the
  tick boxes are always shown: tap one to tick it.
- Ctrl-click (Cmd-click on a Mac) adds a tile or folder to the selection, or takes
  it out, the same as its tick box.
- **Select everything.** Right-click a folder, a tab's name, or empty space on a
  tab, and choose **Select everything in …** (a folder) or **Select everything on …**
  (a tab) to tick everything directly inside it (not what its folders hold: a ticked folder brings its contents
  anyway). If some of the ticked tiles and folders aren't on screen (on another page of
  the folder, or inside a minimised folder), HOPS says how many and why.
- Ticked tiles and folders have a clear outline in your accent colour.
- **Escape**, or **Untick all (Esc)** in the editing bar, unticks
  everything. Switching tab, leaving edit mode or going to another dashboard
  clears it too, so an action only ever acts on tiles and folders you can see. (**Select
  everything on …** in another tab's menu, and an **Undo** that brings ticked tiles and folders
  back on another tab, show that tab with the tiles and folders still ticked.)

Tiles and folders can be mixed. Only what you tick shows a tick, so the
ticks you can see always match the count. A ticked folder carries
everything inside it: while it is ticked, the tiles and folders in it show
no tick box of their own (the folder's outline covers them), and they can't
be ticked on their own (Ctrl-click on one says so). A folder you only
clicked (nothing ticked) doesn't do this: ticking something inside it
starts ticking with just that. Untick the folder and
their tick boxes come back, unticked. If you tick a folder after ticking
things inside it, their own ticks go: they are now included with the
folder, and HOPS says so. Actions take the tiles and folders in reading
order: tab by tab, then row by row, left to right.

The ticked row of the editing bar and the right-click menu on a ticked tile or folder offer the same
actions, in the same order, with the same names (see below). **Ctrl+C**,
**Ctrl+X**, **Delete** and **Shift**+arrow resizing work on the selection
too.

### The ticked row

All the editing controls are in one bar, floating at the bottom of the
screen. As soon as you tick a tile or folder (or select 2 or more), a
second row appears in that bar, **above** its usual row (**Add tile** …
**Save**). It starts with how many are ticked, always the same as the
ticks you can see, then what they are: *3 ticked: 3 tiles*, *1 ticked:
Services (and the 2 tiles in it)*, *3 ticked: 2 tiles and Services (and
the 2 tiles in it)*, or *3 ticked: 1 tile and 2 folders (and what's in
them)*. A single ticked folder is named. On a narrow screen the end of it
may be cut short with …; the number always shows, and pointing at it shows
it all. These actions follow. The top of the dashboard stays clear. The right-click menu on a ticked tile or folder (or on any single tile or folder) has
exactly the same list, after its own actions such as **Edit…**: what
you can do to a selection never depends on where you ask.

| Action | What it does |
|--------|--------------|
| **Cut** | Cuts the ticked tiles and folders to the HOPS clipboard: **Paste** then moves them. **Ctrl+X** does the same. |
| **Copy** | Copies the ticked tiles and folders to the HOPS clipboard. **Paste** puts them all where you paste, in the same order, and selects them. **Ctrl+C** does the same. |
| **Paste** | Pastes beside the first ticked tile or folder, or into it when it is a folder (in the menu: beside the tile or folder you right-clicked, or into it). On a tab, "beside" means the nearest free space to that tile or folder; in a folder, right after it. Tiles and folders copied on another dashboard go to the end of the tab or folder instead. Hover over it to see where. Greyed out, saying why, while there is nothing to paste, and on the very tiles and folders you just cut (right-click where they should go instead, or press **Ctrl+V**). |
| **Move or copy to…** | Opens the **Move or copy** dialog: any tab or folder, on this dashboard or another. See [Move or copy to…](#move-or-copy-to). |
| **Make a folder** | Puts the ticked tiles and folders in a new folder, where the first of them was, in reading order. A message offers **Undo**. On a tab the folder has the dashboard's **Size for new tiles and folders**; inside a folder, it follows the folder's sizes, as when you drag a tile onto another. |
| **Size ▾** | Sets every ticked tile, and every tile inside a ticked folder, to one of the 5 sizes. The folders keep their own size, and tiles in a folder whose tiles are all the same size stay as they are; the message says how many were left and why. Tiles and folders next to them move aside, as when you edit one tile. In the menu, **Size** opens its sizes in place (**Back** returns). |
| **Status checks ▾** | **On** or **Off** for every ticked tile with a link, and every tile with a link inside a ticked folder. Notes, SSH script tiles, tiles without a link and empty folders are skipped, and the message counts them; with nothing else ticked, it isn't offered. A folder's own **Status checks for tiles in this folder** setting is left as it is. If a folder, tab or dashboard (or the global setting) still stops a check, the message says so. |
| **Delete** | Asks once, naming what goes: *Delete these 4 tiles?* with their names (the first 5, then *and N more*), and how many tiles any ticked folders hold. One **Undo** brings them all back, and the message after it offers **Undo** too. The **Delete** key does the same. With several ticked it says what goes, for example **Delete 2 tiles** or **Delete 1 tile and 1 folder**. |
| **Untick all (Esc)** | Unticks everything. Your changes stay: it is not **Discard**, which throws away unsaved changes. |

Every action is one step for **Undo**, and every tile or folder it skips is named in
its message, so nothing is left out quietly. If nothing can be changed (for
example **Size** on empty folders only), nothing happens and HOPS says why.

Nothing on the dashboard moves when the ticked row appears: the bar grows
upward, and the page leaves room under the last row so you can always scroll
it clear of the bar. **Size ▾** and **Status checks ▾** open upward. On a
narrow screen the ticked row stays one row: the count always shows in full,
and the buttons after it scroll sideways; small arrows show which side has
more buttons. On a touch screen its buttons are a little taller, for a
finger. With the keyboard, Tab reaches the ticked row first (once), then the
usual row; in the ticked row the arrow keys move along it, and
**Home**/**End** jump to the ends.

After an **Undo** of a group delete or of **Make a folder**, the tiles and folders come
back ticked (as after an **Undo** of a move to another dashboard), ready for
your next action.

### Ticking tabs

Tabs can be ticked too, to move, copy, duplicate or delete several at
once. Tabs are ticked on their own: ticking a tab unticks any tiles and
folders, and ticking a tile or folder unticks any tabs (HOPS says which
went), so the bar is always about one kind.

- Point at a tab: a round tick box appears at the left of its name. Click
  it to tick the tab, or untick it. Ctrl-click (Cmd-click on a Mac) on the
  tab's name does the same, without switching to that tab. On a touch
  screen the tick boxes are always shown; or press and hold a tab and choose
  **Tick**.
- Ticked tabs have the same accent outline as ticked tiles. Switching the
  tab you are looking at keeps them ticked.
- The ticked row says *2 ticked: 2 tabs* and offers only what applies to
  tabs: **Select all tabs** (until every tab is ticked), **Move or copy to…**, **Duplicate** and **Delete 2 tabs**, then
  **Untick all (Esc)**. The right-click menu on a ticked tab shows exactly the
  same. **Cut**, **Copy**, **Paste**, **Make a folder**, **Size** and
  **Status checks** are for tiles and folders, so they aren't offered for
  tabs (**Ctrl+C** and **Ctrl+X** say so).
- **Duplicate** puts a copy of each ticked tab at the end of the tab row,
  named "… (Copy)" (or "(Copy 2)" and so on: see [How copies are
  named](#cut-copy-and-paste)), shows the first copy and ticks the copies; the message
  offers **Undo**, which removes them. **Duplicate** in a tab's menu or its
  dialog is the same action (an unticked tab's copy isn't ticked).
- **Delete** (or the **Delete** key) asks once, naming the tabs and counting
  what is on them, for example *"Media", "Tools": 2 tabs, with 24 tiles and
  5 folders.* (one tab: *"Media" holds 12 tiles.*). One **Undo** brings
  them back, ticked again if they were ticked. A dashboard needs at
  least one tab, so with every tab ticked **Delete** is greyed out and says
  why.
- **Escape** or **Untick all (Esc)** unticks them.

On the narrowest screens, the smallest folders can't fit 3 or more
warnings in their title bar while editing: the last one runs past the
folder's edge. Widen the folder, or the window, to see them all.

### Drag and drop

- Drag a tile or folder to move it around the grid. Others move aside to
  make room.
- The others keep their places when one leaves: after you move a tile or
  folder away (into a folder, or to another tab) or delete it, its space
  stays empty, and nothing slides up to fill it. Empty spaces are fine;
  to close one up, drag a tile or folder into it.
- Drop it on a closed folder to put it in at the end (the cue says *Into
  "…"*). Drop it on an open folder's title bar to put it at the end of that
  folder.
- **Hold it over a closed folder to open it.** Over the middle of a closed
  folder, a bar fills with *Hold to open*. Keep holding for a moment and the
  folder opens where it is, so you can drop the tile or folder exactly where you want
  it among its tiles. This works on the tab and inside open folders, at any
  depth. Move away and it closes again; nothing is saved by opening it this
  way. If you drop inside it, it stays open, as if you had clicked it.
- Drop into an open folder at any depth: the line shows where the tile or folder
  will go between the tiles. It moves once you pause over a place, not while
  you pass over tiles; if you let go before it catches up, the tile or folder still
  lands where you let go. Dropping below the tiles puts it at the end of the
  page shown. To put it on another page, hold it over the folder's **›**
  arrow until the page turns. A folder never refuses a drop for lack of
  room: the extra tiles and folders go to its next page.
- Hold a dragged tile over the middle of another tile to make a new folder
  of the two (see [Making folders](#making-folders)).
- **Drag several at once.** Drag any ticked tile or folder and all the ticked tiles and folders
  go with it (the ghost is stacked and shows how many). They land together,
  in reading order, wherever one tile or folder could: in a gap, into a folder, or on
  another tab's name. Held over a tile, they make a new folder with that
  tile first, then the ticked tiles and folders. Hold **Ctrl** (Cmd on a Mac) at the
  drop to copy them instead. A copy can't make a folder on a tile: with
  Ctrl held over a tile, the drop is refused and the cue says *Release
  Ctrl/Cmd to make a folder*; let go of Ctrl to make the folder by moving
  them. Dragging a tile or folder that isn't ticked drags just that one.
- A group dropped where it already is changes nothing, and adds no **Undo**
  step.
- Hold a dragged tile or folder over another tab's name to switch to that tab, and
  drop it there.
- Drag a tab's name to reorder the tabs.
- **Escape** while dragging cancels the drag and leaves everything as it
  was.

Every drop can be undone.

### Context menus

Right-click in edit mode (on a touch screen, press and hold; see [Touch
editing](#touch-editing)):

| On | Menu |
|----|------|
| A tile | **Edit…**, **Duplicate**, **Tick** (ticks it, when nothing is ticked yet), then the [selection's actions](#the-ticked-row): **Cut**, **Copy**, **Paste** (beside it), **Move or copy to…**, **Make a folder**, **Size**, **Status checks** (only on a tile with a link), **Delete** |
| A folder | **Edit…**, **Open** (if closed) or **Minimise** (if open inside another folder), **Duplicate**, **Tick** (ticks it, when nothing is ticked yet), **Select everything in …**, **Take everything out, then delete folder** (if it holds anything), **Minimise** (if open on a tab), then the selection's actions (**Paste** goes into it) |
| Any of several selected tiles and folders | The selection's actions, the same as the ticked row's: they act on the whole selection |
| Any other tile or folder while something is ticked (one inside a ticked folder too) | 2 headed parts, and nothing is unticked. Under its name (*"Kilo"*): **Edit Kilo…**, **Open**/**Minimise** for a folder, **Copy Kilo**, **Size of Kilo**, **Status checks for Kilo**, **Tick Kilo** (not for one inside a ticked folder: it goes with its folder) and **Delete Kilo**; these act on it alone and leave the ticks as they are. Under *The 2 ticked: …*: **Cut the 2 ticked**, **Copy the 2 ticked**, **Move or copy the 2 ticked…**, **Make a folder of the 2 ticked**, **Size of the 2 ticked**, **Status checks for the 2 ticked**, **Delete the 2 ticked** and **Untick all** |
| Empty space on a tab | **Add tile here**, **Add folder here**, **Paste here**, **Select everything on …** (the tab) |
| Empty space inside an open folder | **Add tile here**, **Add folder here**, **Paste here** (into the folder), then the folder's own actions and the selection's actions, without a second **Paste** |
| A tab's name | **Edit…**, **Tick** (ticks it, when no tab is ticked yet), **Select everything on …**, **Select all tabs** (unless every tab is ticked), then the tabs' actions: **Move or copy to…**, **Duplicate**, **Delete** |
| Any of several ticked tabs | The tabs' actions, the same as the ticked row's: **Move or copy to…**, **Duplicate**, **Delete N tabs** |
| Another tab's name while tabs are ticked | 2 headed parts, and nothing is unticked. Under its name (*"Home"*): **Edit Home…**, **Tick Home**, **Delete Home** (a dashboard always keeps at least one tab). Under *The 2 ticked: 2 tabs*: **Move or copy the 2 ticked tabs…**, **Duplicate the 2 ticked tabs**, **Delete the 2 ticked tabs** and **Untick all** |

**Take everything out, then delete folder** moves everything in the folder out to where the
folder sits (its tab, or the folder around it), then deletes the empty
folder. It's one step for **Undo**, so there's no question first. If there
isn't room for the tiles and folders, nothing changes and HOPS says so.

Every tile and folder, at any depth, also has a small **pencil** that opens its
dialog, or you can double-click it.

### Cut, copy and paste

- **Ctrl+C** / **Copy** copies the selected tiles and folders. **Ctrl+X** / **Cut**
  cuts them. A copy is a snapshot: changing the originals later doesn't
  change what you paste.
- **Ctrl+V** pastes into the open folder (or the tab). **Paste** in the
  ticked row or on a tile's or folder's menu pastes beside that tile or folder, in the nearest
  free space (into it, for a folder); **Paste here** on empty space pastes exactly where you
  right-clicked.
- Pasting a copy makes new tiles and folders (with everything inside a folder). Pasting
  a cut moves the originals. Several tiles and folders are pasted in the order they
  were copied, as one **Undo** step, and stay selected for your next
  action.
- A **copy** lasts while the page is open, so you can paste it on another
  dashboard. Pasting on a different dashboard is saved straight away, so
  HOPS asks you to save or discard your changes first. Pasted onto a tab
  there, the tiles and folders go to the end of the tab, below everything already on
  it.
- A **cut** waits (the tiles and folders are drawn dimmed) until you paste it or press
  Escape, and it ends when you leave edit mode (with the
  pencil, saving or discarding if asked): the tiles and folders return to normal and nothing moves. To move tiles and folders to
  another dashboard, use **Move or copy to…**.
- If text is selected on the page, Ctrl+C copies the text instead.

**How copies are named.** One rule for tiles, folders, tabs and whole
dashboards (**Duplicate** in Settings › Dashboards):

- **Duplicate** always names the copy "*name* (Copy)". If that name is
  already used in the same place (the same tab, folder or tab row; for a
  dashboard, by any dashboard), it is
  "*name* (Copy 2)", then 3, and so on. Duplicating "Router (Copy)" gives
  "Router (Copy 2)", not "Router (Copy) (Copy)".
- **Paste** after **Copy**, **Copy** in **Move or copy to…**, and a copy
  made by dragging with Ctrl held keep the name, unless the place you
  paste into already has a tile (or folder, or tab) with that name; then
  the copy gets "(Copy)" in the same way.
- **Cut** and **Paste**, and **Move**, never rename anything.
- Tiles and folders inside a copied folder keep their names.
- A dashboard's or tab's name stays within 200 characters: on a long name,
  the end of the name is shortened so that "(Copy 2)" always fits.

**Finding the new copy.** After **Duplicate** or **Paste** (and **Copy**
in **Move or copy to…**), HOPS takes you to the copy:

- If it isn't fully on screen, the page scrolls to it. The keyboard focus
  moves to it, and every new copy gets a brief outline (about 1.5 s). With
  **Animations** off in Settings, or reduced motion on your device, the
  outline stays still and the page jumps instead of gliding.
- If the copy went into a folder that is minimised (or not open), that
  folder is outlined instead; nothing is opened for you.
- If it went to another tab, you stay where you are, and a message names the
  tab, with **Show**: that switches to the tab and outlines the copy.
- If it went to another dashboard, the message says so, with **Show**:
  that opens the dashboard and outlines the copy there.
- A duplicated tab is shown, and its tab is outlined and focused.

### Move or copy to…

**Move or copy to…** is the same everywhere: in the ticked row, on the
right-click menu, and in a tile or folder dialog. It opens one dialog,
**Move or copy**, with a tree of every dashboard, tab and folder. Pick the
destination and click **Copy** or **Move**.

- On the same dashboard, it's an ordinary edit: part of your draft, and one
  undo step.
- To another dashboard, it is saved straight away (both dashboards at
  once), so it needs your changes saved first. The dialog says *Save your
  changes first:* with a **Save** button; once saved, **Move** and **Copy**
  work.
- Onto a tab, on this dashboard or another, the tiles and folders go to the end of the
  tab, below everything already on it; into a folder, at the end of the
  folder.
- A place the tiles and folders can't go is marked, for example *Already here (copy
  only)*. A place that would break a dashboard's limits (too many tiles and folders, or
  folders too deep) says so as soon as you pick it, before anything is
  sent.
- A dashboard that is being edited somewhere else (in another browser tab,
  or a draft kept from earlier) is marked *Being edited* and takes nothing
  until that is saved or discarded; choosing it says so. One being edited
  in another browser or on another device isn't marked, but the move is
  refused and nothing moves; the message says where it is being edited and
  offers **Take over editing** (then try again).
- After a move, the selection clears and the keyboard focus goes to the
  nearest tile or folder that stayed, so you can carry on from where the tiles and folders were.

**Tabs.** For tabs (from the ticked row with tabs ticked, a tab's
right-click menu, or the tab dialog), the dialog lists dashboards only: the
tabs go to the end of the chosen dashboard's tab row.

- **Copy** to this dashboard is the same as **Duplicate**. **Move** to it
  is greyed out (*Already here (copy only)*).
- To another dashboard, it is saved straight away on both, like tiles and folders: it
  needs your changes saved first (**Save** is offered), a dashboard being
  edited elsewhere is marked *Being edited*, and one that would end up with
  more than 200 tabs (or too many tiles and folders) says so before anything is sent.
  Copies are new tabs, with new tiles and folders.
- A dashboard needs at least one tab, so moving every one of its tabs away
  is refused, saying why; copying them is fine.
- The message says where the tabs went, for example *Moved the 2 tabs to
  ‘Lab’ (at the end of its tabs) and saved both dashboards.*, with **Undo**,
  which puts both dashboards back and ticks the tabs again.

#### Moving to another dashboard, and its Undo

A move to another dashboard (**Move** in the **Move or copy** dialog; a cut
ends when you leave edit mode, so it can't carry tiles and folders across) saves both
dashboards in one go: the tiles and folders are never in both
places, or in neither. If they don't fit the other dashboard's limits,
nothing moves and HOPS says why.

While the move (or a copy) is on its way, the toolbar says, for example,
*Moving to ‘Lab › Main’…* and editing waits for it. If HOPS gets no answer
within 20 seconds, or the answer is an error that didn't come from HOPS
itself (for example from a proxy in front of it), HOPS says it can't tell
whether the tiles and folders moved and reloads the dashboards to show where they are
now. That move has no Undo.

You can undo the move from the editor you made it in, with **Undo**,
**Ctrl+Z** or the **Undo** in its message, as long as undoing it is safe:

- **Nothing changed on this dashboard since.** If you edited after the
  move, **Undo** takes those edits back first, one at a time; then it
  undoes the move. (The message's **Undo** says to undo or discard them
  first.)
- **Nothing changed on the other dashboard since**, from anywhere.
- **This dashboard hasn't been saved, reloaded or left since.**

The Undo puts both dashboards back as they were before the move, again in
one write. On the dashboard they came from, the tiles and folders come back ticked.
There is no **Redo** of a move: move them again instead.

If undoing isn't safe any more, HOPS refuses and says why, naming the
dashboard, for example *Can't undo the move: ‘Lab’ was changed after it.
The 2 tiles are still on Lab › Main.* Nothing is changed; move them back by
hand if you want them here.

While the Undo is on its way, the toolbar says *Undoing the move…* and
editing waits for it. If HOPS gets no answer within 20 seconds, or an error
that didn't come from HOPS itself, it stops waiting, says it can't tell whether the move was undone, and reloads the
dashboards to show where the tiles and folders are now. That move's Undo isn't offered
again.

A copy to another dashboard has no Undo there: the copies are new tiles and folders, so
delete them if you don't want them.

### Resizing

Open folders have resize handles. On a tab, drag the right edge, the
bottom edge or the corner, or select the folder and press **Shift**+arrow
keys to grow or shrink it one step at a time. Inside a folder, the handles
set the open folder's maximum (see [Size and pages](#size-and-pages)).
Tiles take the space of their **Size**; a closed folder is opened first.
Resizing needs a wider screen: it isn't available narrower than 768 pixels.

### Deleting

**Delete** in a menu, a dialog or the ticked row, or press **Delete**
(or Backspace) with tiles and folders selected. HOPS asks once, naming what goes, and
how many tiles any folders among them hold. A deleted folder takes
everything inside it with it. Undo brings it back until you leave edit
mode.

### Limits

Each dashboard holds at most:

- **200 tabs**;
- **5,000 tiles and folders** (at any depth);
- **12 levels** of folders inside folders.

HOPS refuses a change that would go past a limit when you make it, and says
why, rather than when you click Save.

### Saving and drafts

While you edit, you are changing a **draft** of one dashboard. Nobody else
sees it, and nothing is stored until you click **Save**.

- In a dialog, **Create** or **Save** puts that dialog's changes into your
  draft; **Cancel** throws away just that dialog's changes.
- Leaving edit mode with unsaved changes asks **Save**, **Discard** or
  **Keep editing**. Closing or reloading the page makes the browser ask
  before you lose them.
- **Idle timeout.** Edit mode switches itself off after 15 minutes without
  activity (**Settings › Global settings › Editing › Leave edit mode
  after**, a tick box you can untick to turn it off; a dashboard can override it). With
  unsaved changes it never throws them away: it asks **Save**, **Discard**
  or **Keep editing**, and waits.
- **Changed elsewhere.** If the dashboard was saved from another browser or
  tab while you were editing, your save is refused and a banner says *This
  dashboard was changed somewhere else, so your changes were not saved*.
  Choose **Save my version as a new dashboard** (your changes are kept as a
  new dashboard, with a numbered name such as *Lab (2)* if its name is
  taken, and the other change is left alone), **Reload (lose my changes)** or
  **Keep editing**.
- **Deleted elsewhere.** If the dashboard was deleted from another browser
  while you were editing, a banner says so (at your Save: *Not saved: '…'
  was deleted somewhere else, so these changes have nowhere to go.*; or as
  soon as HOPS notices). It stays until you choose: **Save as a new
  dashboard** keeps your changes as a new dashboard and opens it;
  **Leave edit mode** drops them.
- **Being edited elsewhere.** Clicking **Edit** on a dashboard that is open
  in edit mode in another browser or on another device doesn't start edit
  mode, and says where and since when. If that happens while you are
  already editing (after HOPS restarted, for example), a banner says so and
  keeps your changes. See
  [While a dashboard is being edited](#while-a-dashboard-is-being-edited).
- **Saving as a new dashboard.** While it runs, the toolbar says *Saving
  your changes as a new dashboard…* and editing waits, so nothing you do
  meanwhile is lost. If HOPS can't tell whether it was saved (no answer),
  the banner says so: check **Settings › Dashboards** before trying again;
  trying again looks for the copy first, so it never makes a second one. If
  it was saved but can't be opened, a message that stays says what it was
  saved as, and edit mode ends.
- **Signed out while editing.** Unsaved changes are kept while the page
  stays open. A banner says so; sign in, open that dashboard and click Edit
  to get them back, or click **Discard** in the banner.
- HOPS takes a backup before every save (see [Backups](#backups)).
- **Settings another choice hides.** A save keeps only what shows. A
  setting that another of your choices hides is left out when you save:
  for example a note's pin once the note isn't a pinned note, a header's own
  title text while the header shows the dashboard's name, or a tile's status
  check settings while its status check is off. Until you save, choosing
  the first option again (or **Undo**) brings it back. After the save, the
  message lists what was left out (*Saved. HOPS left out settings that other
  choices hide, so they no longer apply: …*).
- **Settings HOPS doesn't know.** HOPS keeps only the settings it knows,
  so a dashboard never holds one it doesn't. If a save sends one (from a
  page left open across an upgrade, say), nothing is saved and the message
  names the setting and where it is: reload the page, then make your change
  again. Settings HOPS doesn't know in an upgrade or an import aren't kept,
  and HOPS lists them as they come in (see [Import](#import)).

### While a dashboard is being edited

HOPS itself knows which dashboards are open in edit mode, in any browser on
any device. While one is, these are refused from anywhere else, and nothing
is changed:

- on **Settings › Dashboards**: **Save** in the **Edit dashboard** dialog
  (a new name, for example), **Delete** and **Tab order**;
- **Merge, keeping the selected tile…** on **Duplicates**, **Turn on status
  checks** on **Dead links**, a report row's **Edit…** and **Delete** (see [Row
  actions](#row-actions)), and **Add** tiles into it from Network Discovery;
- **Import** with **Replace** for it;
- moving or copying tiles into it from another dashboard's edit mode;
- clicking **Edit** on it: edit mode doesn't start;
- **Restore** a backup and **Factory reset** (any dashboard being edited
  stops them).

The message says where and since when, in your own clock:

> *'Lab' is being edited in another browser (Chrome on Windows, since
> 10:42). Save or discard there first.*

Restore and Factory reset name the first dashboard and count the rest:
*Nothing was restored: 'Lab' is being edited in another browser (Chrome on
Windows, since 10:42), and so is 1 other dashboard. Save or discard there
first.*

Save or discard there, and leave edit mode, then try again. Edit mode with
no unsaved changes counts too. It stops counting by itself:

- within 2 minutes when that tab is closed, the computer goes to sleep,
  or that browser signs out (a sign-out frees it at once);
- when nothing has been changed there for longer than the dashboard's edit
  idle timeout (**Leave edit mode after**), even with the tab still
  open; with that timeout off, after an hour without a change. A change
  made there afterwards takes it back, unless someone else took it first.

**Take over editing.** The message offers **Take over editing**, for a
browser you can't get to (left open at work, for example). It asks first:
*'Lab' is being edited in another browser (Chrome on Windows, since 10:42).
Take over? Changes not saved there stay there: when that browser saves, it
is told the dashboard changed and can keep its changes as a new
dashboard.* Taken over from **Edit**, edit mode starts here; taken over
from anything else, the dashboard is free and you try again. The other
browser is told *Editing 'Lab' was taken over in another browser (…). Your
changes here were not saved there.*, keeps its changes, and offers **Save
my version as a new dashboard**.

In this browser, a dashboard open in edit mode or with changes kept from a
sign-out, in this tab or another tab, is refused even before anything is
sent, with *… "Lab" has unsaved changes in this browser. Open it, click Save
or Discard in the bottom toolbar, then …*.

**Add to HOPS** in the same browser never refuses: with unsaved changes it
adds the tile to them; with none, it saves the tile and that tab moves to
the new version by itself.

If HOPS restarts while you edit (an update, for example), it notes your
edit again within a minute. If another browser started editing the same
dashboard in between, a banner says so in the same words. Your changes are
kept: **Save my version as a new dashboard**, or **Leave edit mode (lose my
changes)**. The banner goes once the dashboard is yours again. With no
unsaved changes, edit mode simply ends and says why. If HOPS can't be
reached to note your edit, a message says so; your changes are kept, and
HOPS keeps trying every minute.

### Keyboard shortcuts

**Help** in the top bar lists these too.

| Keys | Where | Does |
|------|-------|------|
| `/` | anywhere | Opens [Search](#search). |
| Arrow keys | viewing | Move between tiles; the focused tile has an outline in your accent colour. |
| Enter | viewing | Opens the focused tile. |
| Ctrl+S | editing | Save. |
| Ctrl+Z | editing | Undo. |
| Ctrl+Shift+Z or Ctrl+Y | editing | Redo. |
| Ctrl+C / Ctrl+X / Ctrl+V | editing | Copy / cut / paste. |
| Delete or Backspace | editing | Delete the selection (asks first). |
| Shift+arrow keys | editing | Resize the selected open folder by one step. |
| Alt+← / Alt+→ | editing | Move the focused tab left or right. |
| Escape | editing | Untick everything (the same as **Untick all**); cancel a drag; close a dialog. |
| Ctrl+Enter | in a dialog | Save and close the dialog. |

### Animations

Folders opening and closing, page turns and deletes are animated, so you
can see what changed. In edit mode, a tile dropped into a folder flies into
it, 2 tiles merged into a folder are drawn together, and **Duplicate**
splits the tile or folder into 2: it pinches in the middle and the copy pulls
away into its place (if the copy lands on another page of a folder, the
folder turns to that page). Animations take about 1.5 to 2 seconds, slow
enough to follow. A few small ones are quicker: switching tabs slides
the new tab in from the side you moved towards; after **Undo** or **Redo**,
each tile or folder the step changed glows briefly where it is; an [SSH
script tile](#ssh-script-tiles) shows its run on its edge; in **Settings ›
HOPS helpers** a computer that comes online pulses, a new one slides in,
and a **Copy** button shows a tick once it has copied. **Settings › Global settings › Look & motion ›
Animations** is *On* (the default: plays them unless your device asks for
reduced motion), *Always* or *Off*; with them off, the change just appears.
They never delay your change.

### Dates and times

Every date and time in HOPS looks the same way: on the Backups list, in
Logs, in Discovery, in About HOPS and in every message. A date reads
*18 Nov 2026*, a date and time *18 Nov 2026, 14:02*, and a time on its own
*14:02*. Seconds show in 2 places only, and always there: each line in
**Settings › Logs** shows its time with seconds (*14:02:33*), with its date
in front when it isn't from today; and a backup's time always has its
seconds (*18 Nov 2026, 14:02:33*), wherever it is said: its row on
**Settings › Backups**, the messages about it, **Clean up now**'s list and
**Check database**'s list. Everything else is to the minute. Lengths of time read in words (*1 minute 5 seconds*, *9 days 2
hours*), and a time HOPS doesn't know reads *an unknown time*.

**One time zone.** Every date and time HOPS shows is in the HOPS time
zone, for everyone who opens it, whatever the time zone of the phone or
computer they are looking on. HOPS fills it in from the computer it runs
on (the zone its TZ variable names, as Docker and systemd set it; else the
computer's own setting, Windows included). To check or change it, open **Settings › Global settings**, go to
**Time zone**. The row shows the hour of the time zone in use, never a place's
name, and HOPS's own time now there, moving on each minute (for example *UTC+1 ·
14:02 now*). Until you save one, a note on the row says where it
came from: *Taken from the computer HOPS runs on*. Once you have saved one, the
note says where the default would come from: *The default is the time zone of
the computer HOPS runs on*. Under the row is a world map (on a wide window it
stops growing, so it never fills the whole page)
with a thin line down the sea at each hour's edge and the hours along the bottom
(*-11* … *UTC* … *+12*, with *+13* and *+14* above *-11* and *-10*). The time
zone in use is shaded: its column, and all the land on that hour. Point at the
map or at an hour and that hour is shaded grey, and a small label by the pointer
says the time there now (*UTC+1 · 14:02*, or *UTC+1 · 14:02 (15:02 where summer
time is on)* when only some of its places are on summer time); click anywhere in it, on land
or sea, or click its hour along the bottom, to choose it. The row shows it is not
saved yet (an edge in the accent colour down its left side). Under the map is a
tick box, **Change the clock for summer time**: France and Nigeria are both
UTC+1, but only France changes its clocks in summer. A click on your own area
sets the tick box as that place does (and keeps that place's own summer dates);
a click on the sea or on an hour starts from the rules most places on that hour
use, and you can tick or untick it. Where every place on an hour does the same,
the tick box shows that, dimmed, and says why (*No place on UTC+5:30 changes the
clock for summer time.*). Where places on one hour change their clocks on
different dates (UTC+2, for example: Europe, Egypt and Israel), the tick box
gives the dates most of them use, and a line under it says *Places on this
hour change their clocks on different dates. If yours is wrong, click your own
area on the map.* With the keyboard, Tab to the map and use **Left** and
**Right** to choose the next hour west or east (a screen reader says the hour and
its time now); Tab on to the tick box. In a
window too narrow for the hours along the map's bottom to be read (under about
1,000 px wide at the usual text size), the map isn't shown and the row's value
is a drop-down of the hours (*UTC-11* … *UTC* … *UTC+5:30* … *UTC+14*), with
HOPS's time now beside it (*· 14:02 now*):
choosing one does what clicking that hour does, and the tick box stays under
the row. Where places on that hour change their clocks on different dates, the
line under it says to set it from a wider window, where you can click your own
area on the map.
Then click **Save** on the row; **Discard** goes back to the saved zone,
and **Reset to default** goes back to the time zone of the computer HOPS
runs on. At the very bottom is the map's credit (*Map: © OpenStreetMap
contributors (ODbL)*). If the map can't load, it says so in its place, with **Retry**,
and the time zone stays as saved. If the
computer is set to UTC, or HOPS can't read its time zone (some
containers), HOPS uses UTC, the row's note says which, and HOPS shows a
notice at the top of every page you see while signed in, asking you to
choose: choose yours, or click **Save** to keep UTC, and the notice goes.
A change shows on every page that is opened or reloaded after it, and on
pages already open the next time they read from HOPS. Log lines sent to a
syslog server are the one exception: they carry UTC, as syslog servers
expect. Lines in HOPS's own service log (journalctl, docker logs) and in
the HOPS helper's helper.log carry UTC too, marked with a *Z*.

To choose another look, open **Settings › Global settings**, go to **Look &
motion**, pick one under **Date and time style**, and click **Save** on its
row. Each choice shows the time now in that style: *18 Nov 2026, 14:02*
(the default), *18/11/2026 14:02*, *2026-11-18 14:02*, or *Nov 18, 2026,
2:02 PM* (a 12-hour clock). It applies to everyone who opens HOPS, signed in
or not. A downloaded file's name always uses *2026-11-18*, so the files sort
in date order; a name that also carries a time, such as a downloaded log's,
gives it in the HOPS time zone, as on screen (*2026-11-18-140233*). A
downloaded or
copied log gives each line's full time in the HOPS time zone with its offset
from UTC (*2026-11-18T14:02:33.123+00:00*), whichever style is chosen.

---

## Backgrounds

A background can go behind the whole dashboard, behind one tab, or inside
one folder. Each is part of your draft like any other change: save the
dialog, then click **Save** in the toolbar. Step by step: [Themes and
backgrounds](#tour-5-themes-and-backgrounds) in the Guided tour.

| Level | Where | First choice |
|-------|-------|--------------|
| Dashboard | **Dashboard › Background** | **Show background** on or off |
| Tab | Tab dialog › **Background…** | **Same as the dashboard** or **Its own background** |
| Folder | Folder dialog › **Background…** | **No background of its own — show what's behind** or **Its own background** |

Turning a background off keeps its settings, so you can turn it on again
later.

### Background types

**Background type**:

- **None**: no background (dashboard and tab).
- **Colour**: one plain colour (dashboard and tab; a folder's colour is
  set in the folder dialog).
- **Image**: one background.
- **Slideshow**: several backgrounds in turn.

For backgrounds:

- The backgrounds to choose from are the same list as **Settings ›
  Backgrounds**: your own backgrounds and the built-in ones (in
  categories such as Network, Servers, Homelab and Space; they work with no
  internet connection) in one list, with the same **Search**, **Source**,
  **Category** and **Sort by**. Click **Choose** on a background (for a slideshow, **Add to slideshow**
  or **Remove from slideshow**). Point at a background, or tap it, for a
  bigger view.
- **Upload backgrounds**: your own JPEG, PNG, GIF or WebP, up to 25 MB by
  default (**Settings › Global settings › Uploads › Largest background**). An upload, and **From address**, always go into
  **Uploads in Settings › Backgrounds**, as the line under **Upload** says. Another line asks you to add only pictures you have the right to use; HOPS keeps its own copy. Each file's
  result is listed. To move a background to another category, click its
  **Edit…**. You add, change and delete categories on **Settings ›
  Backgrounds**.
- **From address**: copy a background's address in your browser
  (right-click the background › **Copy image address**), paste it, click
  **Preview**, then **Add and use**. HOPS fetches it once and keeps its own
  copy in **Uploads**, so it shows with no internet. (The same
  **From address** is on **Settings › Backgrounds**.)
- At the top of the dashboard's Background tab, and under the gallery's
  **Category** in the tab and folder pickers, a line says where background
  categories are added, changed (**Edit…**) and deleted: **Categories are
  managed in Settings › Backgrounds › Manage categories.** It is plain
  text, not a link, so this dialog and your edit stay as they are. The
  picker chooses, uploads, edits and deletes backgrounds. The same kind of
  line sits under **Category** in the icon picker, in the **Edit…** dialog
  of a picture in either picker, and in the detector dialog (Settings ›
  Discovery › Detectors). HOPS never opens its own pages in a new browser
  tab.
- In a picker, deleting a picture that is in use lists the places that use
  it by name, with no **Locate**: Locate would leave what you are editing.
  On Settings › Icons and Settings › Backgrounds, each place has **Locate**.
- Every background is kept in HOPS. Upload one and it is uploaded and
  used. Add one **From address** and HOPS fetches it once and keeps its own
  copy. When a background arrives as a web address on another site (in an
  imported file, a restored backup, or saved by an older HOPS), HOPS tries
  **once** to copy it into your backgrounds (category **Uploads**) and
  uses that copy: an import does it as the file comes in, and older data is
  done once, on the first start after HOPS is updated or a backup is
  restored, before it starts showing pages. The same address twice is one
  copy.
- A background HOPS couldn't copy is **removed**: a single background goes
  back to what's behind it, and a slideshow keeps playing the rest of its
  backgrounds (one left with none shows what's behind it). HOPS never tries
  again by itself. See [Pictures HOPS removed](#pictures-hops-removed).
- **Background fit**: *Cover* (fills the whole area, keeps the background's shape,
  so its edges may be cut off), *Contain* (shows the whole background, keeping
  its shape, with empty space at the sides or top) or *Fill* (stretches the
  background to fill the area exactly, so it may look squashed or stretched).
- **Overlay darkness**: a dark layer over the background so tiles and text stay
  easy to read; higher is darker. **Overlay blur**: blurs the background behind
  the tiles so a busy background doesn't distract; None keeps it sharp.
- **Background opacity**: fades the background itself.

For a slideshow, click backgrounds to add them to **Selected backgrounds**, then
set:

- **Rotation interval**: how many seconds each background shows, from 5 to
  3,600 (a number outside that is refused, and HOPS says the range);
- **Transition effect**: Crossfade, Slide, Slide up, Slide down, Zoom in,
  Zoom out, Fade black, Blur, Flip, Swirl, Wipe, Curtain, Circle, Diamond,
  Dissolve, Flash, Glitch, Ken Burns, Instant, or Random;
- **Transition duration**: how long the change from one background to the
  next takes (it does not apply to Instant).

Click **Save**.

### Settings › Backgrounds

**Settings › Backgrounds** (the gear, then **Backgrounds**, under **Icons**)
shows every background and where it is used, so you can tidy up
without opening each dashboard. It is laid out and works like **Settings ›
Icons**.

- **One list**: your own backgrounds and the built-in ones, mixed
  together, with one toolbar at the top: **Search** (a background's name,
  its category, or the name of a place that uses it; *Found n of m* beside
  it while it narrows the list; **Sort by** offers **Best match** while you
  type), **Source** (**All backgrounds**, **Yours** or **All built-in**, each with how
  many it holds), **Category** and **Sort by** (*Name*, *Most used*, *Not
  used first*). **Category** shows how many backgrounds each category holds
  in the chosen Source, with **Uploads** first and the rest A to Z. With
  nothing that matches, the list says *Nothing matches …*, with **Clear
  search** (or **Clear filters**).
- Each background has its own group, laid out like the **Duplicates**
  report. Its top line shows a small background, the name, and a small
  line with what it is (**Built-in** for one that comes with HOPS), its
  category, its file size and background size (for example *1.2 MB,
  1920×1080*) and how much it is used (*used by 1 dashboard and 1 folder*,
  or *not used*), with **Edit…** on the right, and **Delete** on one of
  yours. If HOPS couldn't read a background's size in pixels, or couldn't
  check its file, the line says so. Under that line, every dashboard, tab and folder
  that uses the background is always listed, each on its own small used-by
  line (*Home*, *Home › Media*, *Home › Media › Services*) with **Locate**
  and **Edit…**. More than 5 places:
  the first 5, then **Show all 12** (and **Show fewer**). If HOPS
  couldn't work out where backgrounds are used, a red message says so and each
  background says *where used: unknown*.
- **Upload backgrounds** (the same button as **Upload icons**) adds one or
  several backgrounds into **Uploads**, with the same size limit and checks as
  the gallery's Upload. To move one to another category, click its
  **Edit…**. A file that can't be added says why. HOPS keeps each picture
  once: one that is already in your backgrounds isn't added again, and the
  message names the one HOPS used (*This picture is already in Settings ›
  Backgrounds as "Lake"; HOPS used that one*). Icons work the same way.
- **The bigger background.** Point at, Tab to or tap a background's thumbnail to
  see it large (about 320 pixels wide, in its own proportions) with its
  name, its background size and its file size. **Escape** closes it.
- **Locate**, on a place's row, goes there: the dashboard, or the tab
  (switched to), or the folder (opened and marked).
- **Edit…**, on a place's row (a dashboard, a tab or a folder alike), opens
  that place's background picker, the same one as in edit mode. **Save**
  saves it straight to that dashboard; you don't need edit mode. The place
  then moves under its new background (or leaves the list, if it no longer
  shows one). If the dashboard was changed somewhere else meanwhile, a red
  message at the top of the page says so, the list is brought up to date,
  and the picker opens again with your choice kept: check it, then click
  **Save** again. If the tab or folder was deleted meanwhile, a red message
  at the top of the page says so and nothing is changed. These messages
  stay until you click **Dismiss**. If someone is editing that dashboard,
  the picker says so and HOPS offers **Take over editing**, as the Settings
  › Dashboards reports do. For a folder whose moving backgrounds are off,
  the picker's link opens that dashboard's settings.
- **Edit…** on one of your backgrounds renames it or moves it to another
  category, and shows the background large at the top.
- **Delete** asks first. If the background is in use, the question names every
  place and says what they show afterwards: a dashboard a plain dark
  background, a tab a plain colour (its tab colour, if it has one), a folder
  what is behind it, and a slideshow its other backgrounds. Each of those is
  marked *Background couldn't be loaded* in edit mode until you choose
  another background. The deleted file is kept with the deleted backgrounds your
  backups may still need.
- **Edit…** on a built-in background renames it or moves it to another
  category too; a built-in background can't be deleted.
- **Rows per page.** Each list pages once it shows more than 25, with the
  same page buttons and **Rows per page** as Settings › Icons, remembered
  per list in this browser.
- **Manage categories**: click it at the top of the page (beside the upload
  buttons). It opens **Background categories**, which works like **Icon
  categories** (see [Icons](#icons)): every category can have its own icon
  (optional). **Add a category** asks for its **Name**, then **Edit
  category** opens so you can choose an **Icon**, or leave it with none;
  **Edit…** opens the same **Edit category**, with **Name** and **Icon**
  (**No icon** removes it); **Delete** asks
  where its backgrounds should go. Built-in categories can't be changed or
  deleted, but you can use them.

### Folder backgrounds

A folder's colour and opacity are set in the folder dialog under
**Colour**; **Background…** is for backgrounds only. A folder slideshow plays
only while **Moving folder backgrounds** is on (the default; **Settings ›
Global settings › Look & motion**, or per dashboard in **Dashboard ›
Settings**). At most 4 folders animate at once, the ones taking up most
of the screen. On a device that asks for reduced motion, slideshows show
their first background, still.

### A word of caution

Backgrounds can go on the dashboard, every tab and every folder, each with its
own opacity, darkness and blur, and slideshows can play in several places
at once. It's easy to end up with a busy, hard-to-read screen. A good start
is one background behind the dashboard, plain colours on tabs and folders, and
backgrounds only where they help you find things.

If a background can't be loaded (for example after it was deleted
in Settings › Backgrounds), edit mode says *Background couldn't be
loaded*: in the edit toolbar for the dashboard or the tab, and on the folder
itself for a folder.

---

## Header

**Dashboard › Header** controls the top bar's left and centre:

- **Show left section**, with **Custom text (optional)**. Empty shows the
  HOPS logo, name and version, with a small connection dot: green when HOPS
  answers, red when it can't be reached, and amber when it answered with an
  error or hasn't answered within 15 seconds (*HOPS is slow to answer*).
  Hover over or tap the dot for details and **Retry**. Without the logo (the
  section hidden, or custom text), the dot stays out of the way while HOPS
  can reach its server, and appears if it can't or isn't answering.
- **Show centre title**, with **Custom title (optional)**. Empty shows the
  dashboard's name.

The right of the top bar is always there. From left to right it can hold
(on a phone, the ones marked "in ☰ on a phone" are in the **☰** menu
instead, and the rest aren't there; see
[Phones, tablets and touch](#phones-tablets-and-touch)):

| Button | Shown | Does |
|--------|-------|------|
| **Home** / **Away** | when the dashboard has a tile with an away address | See [Home and away](#home-and-away). |
| **Search** | always | See [Search](#search). |
| **Decrease text size** / **Increase text size** (the two **A** buttons) | always (in ☰ on a phone) | *Small*, *Medium*, *Large*, *Extra Large*. Dashboards and Settings both follow it. Kept in this browser. |
| **Theme settings** | always (in ☰ on a phone) | **Brightness mode** (*Dark*, *Light*, *Auto*), **Theme preset** (Default, Metallic, Modern, Subtle, Cyberpunk, Sunset, Ocean, Forest), **Show recently used** and **Clear history**. The page shows each mode and preset as you click it; click **Save** to keep it, or **Cancel** to put back what you had. Dashboards and Settings pages, the Settings menu included, follow it. Kept in this browser. |
| **Export dashboards** | while editing, in a window at least 720 px wide | Opens **Export dashboards**: every dashboard, or any one. See [Export](#export). |
| **Help** | always (in ☰ on a phone, or when the top bar runs out of room) | Keyboard shortcuts and features. |
| **About HOPS** | always (in ☰ on a phone, or when the top bar runs out of room) | The version; signed in, also whether a [newer HOPS](#newer-versions) is out (a dot on the button when there is) and the data folder; whether this browser has an [offline copy](#when-hops-cant-be-reached), and what HOPS can do. |
| **pencil** / **Editing** | on dashboards (signed out, unless hidden by the setting below), not on phones; signed in, only in a window at least 720 px wide (narrower, a greyed-out button in its place says so when you click, tap or point at it) | Sign in, or enter and leave edit mode. |
| **Settings** (gear) | always, unless hidden while signed out by **Show the edit and Settings buttons to visitors** (an installed HOPS app always keeps it); only in a window at least 720 px wide | Settings (asks you to sign in). Signed in, it has a small green dot to show you're signed in. |
| **Sign out** | signed in, not on phones | Signs this browser out. |

**Show recently used** adds a row above the tabs with the tiles you open
most on that dashboard, in this browser. While you scroll, it stays at the
top with the tabs on a screen at least 700 px tall (see [Tabs](#tabs)).

---

## Home and away

At home you might open your NAS at `http://192.168.1.10`; away from home,
through Tailscale, a VPN or a public address. A tile can hold both:

- Link tiles: **Address** (home) and **Away address (optional)**.
- SSH tiles: **Host** and **Port** (home), and **Away host (optional)** and
  **Away port**.

Once a dashboard has at least one tile with an away address, a **Home** /
**Away** button appears in the top bar. Click it to switch which address
tiles open.

- The choice is kept in **this browser only**, signed in or not. Your
  phone can be on Away while your desktop stays on Home. It starts on Home.
- On Away, a tile without an away address opens its home address.
- [Status checks](#status-checks) always use the home address (HOPS runs
  them from the server, which is at home).
- [Search](#search) (**Enter** on a result) opens the same address a click would.

---

## Status checks

A status check asks a tile's service, every few minutes, whether it is up,
and shows a small badge on the tile: *Online* (with the response time),
*Offline* or *Answering with an error*. Hover over the badge to see why, in
plain words (for example *Offline: the site didn't answer, as nothing is listening at that address*).

- **What counts as up.** The check asks whether the service is reachable
  and answering. Self-signed HTTPS certificates (Proxmox, UniFi, TrueNAS and
  the like) are fine. A service that answers with a login prompt (HTTP 401
  or 403) is *Online*. *Answering with an error* means another 4xx answer such as 404 (often
  a wrong path). *Offline* means it couldn't be reached, or answered with a
  5xx server error.
- **SSH tiles** get a connection check on their host and port.
- **Note tiles** and **SSH script tiles** have no status checks.
- Checks run from the HOPS server and always use the tile's home address.
- A tile that keeps failing is checked less often, so it doesn't slow the
  others down, but at least once an hour (or at its dashboard's **Check every**,
  if that is longer). As soon as it answers again it goes back to normal.
- People who aren't signed in see whether a tile is up and why, but never
  its address or the tile's own rules (below).

### Rules for one tile

Some services need more than the default check. When a tile's **Status
check** is **On**, its dialog shows 3 optional settings. Leave them
alone and the tile is checked exactly as described above.

- **Wait for an answer for** (in seconds). For a service that is slow to
  answer. Enter 1 to 120. Empty uses the dashboard's **Wait for an answer for**
  value. Example: a NAS that wakes its disks on first contact can be given
  30.
- **Counts as up.** **Normal** means any working answer counts, including a
  answer that asks for a sign-in. **Only these answer codes** lets you list the codes that
  count, for example `200-299, 404`. That list replaces the default
  entirely: 401 and 403 count as up only if you list them, and anything
  not listed shows as down, or as an error for a 4xx code. An empty list is the same as **Normal**.
- **Page must contain.** Text the page has to include, for example
  `Welcome`. Capitals don't matter. Setting it makes HOPS fetch the page
  itself rather than just ask for its headers, and it looks only at the
  first 256 KB of the page (a quarter of a megabyte), so text that appears
  only further down isn't found.

SSH tiles only get the timeout.

When a check fails, hover over the tile's badge to see why, and what you could check (when you are signed in), for
example *Offline: no answer in 10 s; check that the service is running, or give it longer (edit the tile › Status
check › Wait for an answer for)*:

| It says | It means |
|---|---|
| *Offline: no answer in 10 s* | No answer within the timeout. |
| *Offline: HOPS can't reach that address from the computer it runs on* | The computer HOPS runs on has no way through to that address: the computer there may be switched off, or on a network HOPS's computer can't reach. |
| *Answering with an error: page not found (404)* | The service answered with a code that doesn't count as up. |
| *it answered 404, which isn't in this tile's "Only these answer codes" list* | The code isn't on the tile's own list. |
| *the page doesn't contain the text this tile looks for* | The page loaded, but your text wasn't in its first 256 KB. |
| *the page started to load, then the connection broke* | The connection worked, but the page couldn't be read. |
| *it kept sending HOPS on to another page, too many times* | The address sends HOPS from page to page without end, often a sign-in page sending it back. |
| *it sent HOPS on to an address that isn't a web address, which HOPS can't check* | The address sends HOPS on to something other than a web page. |
| *couldn't connect. Settings › Logs has the technical reason, until HOPS next restarts* | Something else went wrong: **Settings › Logs** has the technical reason, until HOPS next restarts. |

Anyone who isn't signed in sees only the cause, without what to check, when it holds no
address (*no answer in 10 s*, *page not found (404)*, *the site didn't
answer, as nothing is listening at that address*…), *Not checked: HOPS
doesn't check this tile's address.* for a tile HOPS didn't contact, and
*couldn't connect* for anything else, so addresses and
error text never reach people viewing the dashboard. When the page didn't
contain your text, they see only *Offline*: your text and your list of
codes are never shown to anyone who isn't signed in.

Changing a tile's rules rechecks it at the next pass, so you don't wait
for the old result to expire. If a stored rule is invalid (for example a
code list that was edited by hand before an import), the dialog explains
the problem and won't let you save until it is fixed.

### Tiles and gates

HOPS is not a monitoring tool, so checks are quiet by default. Only tiles
are checked, and everything above a tile is a gate:

- A tile's **Status check** is **On** or **Off**. A new tile is **Off**.
- A dashboard, tab or folder has **Status checks for tiles in this
  dashboard** (or tab, or folder): **On** or **Off**. New ones
  are On. The dashboard's is in **Dashboard › Settings**.
- The global setting is **Settings › Global settings › Status checks ›
  Check whether tiles are up** (**On** by default). Off means HOPS checks
  nothing, on any dashboard.
- A tile is checked only when it is **On** and every gate above it (global,
  dashboard, tab, then each folder) is **On**. One gate set to **Off**
  stops every check beneath it, whatever the tiles say.

An editor says so when a gate above blocks it, for example *Not checked:
status checks are Off for tab Media*.

Timing is under **Settings › Global settings › Status checks**: **Check
every** (default 5 minutes) and **Wait for an answer for** (default 10
seconds). A dashboard can override both. A tile that keeps failing is
checked less and less often, but HOPS never waits more than an hour
between its checks (or the **Check every** time, if that is longer), so a
service you fix shows as up again within an hour at most.

### Blocked status checks

**Settings › Dashboards › Blocked status checks** lists tiles that are **On**
but stopped by a gate set to **Off**: the tile, where it lives (dashboard ›
tab › folder), what blocks it (the outermost gate set to Off, with *+n more*
if there are others) and the [row actions](#row-actions) (**Locate**,
**Edit…**, **Open address**, **Delete**), with a link to open that dashboard.
Fix a tile by enabling the gate in its dashboard, tab or folder, or turn the
tile's own check Off with **Edit…** (its row then goes). If **Check whether
tiles are up** is Off, the page says only *Status checks are Off in
Settings › Global settings, so nothing is checked.*, with a link to that
setting. When nothing
is blocked it says *No blocked status checks.*

Below that, **Tiles with their own status rules** lists every tile that has
a timeout, a list of codes or required text of its own, so you can see at a
glance which tiles don't follow the default.

After an upgrade or import from HOPS 2, tiles that had status checks ticked
are **On** and all other tiles are **Off**, so exactly the tiles 2.2.1 checked
are checked now (none, if checks were switched off).

---

## Search

Click **Search** or press `/`.

- The title at the top of the search window always says what it searches:
  **Search this dashboard**, **Search all dashboards**, or **Search the
  loaded dashboards** (see below). It stays while you type.
- On a dashboard, a switch at the top of the search window, above where you
  type, picks where to search: **This dashboard** (until you pick another)
  or **All dashboards**. Click it, or
  press **Shift**+**Tab** from where you type, past the type chips (below),
  to reach it and **Enter** to choose. What you typed stays, and the results change at once. This
  browser remembers your choice for next time (it is not shared with other
  browsers or people). Anywhere else (Settings, for example) search always
  covers all dashboards, and there is no switch.
- In **All dashboards**, each result names its dashboard. The best matches
  come first; among equally good matches, the dashboard you are on comes
  first, then the other dashboards in their usual order. **Enter** and **Shift**+**Enter** work for results on other
  dashboards too: HOPS goes to that dashboard.
- It finds tabs by name, and tiles and folders at any depth, by name,
  description, address or host name. A tab result shows the tab icon and
  its dashboard (for example **Sample 3.2 › Folders**); on **This dashboard**
  it shows just the tab's name.
- Under the switch, chips pick what to show: **All**, **Tabs**,
  **Folders** and **Tiles**. Each chip shows how many results match what
  you typed, even while it is off. Click **Tabs**, **Folders** or
  **Tiles** to turn it on or off; **All** turns all 3 on. One stays
  on: you can't turn off the last one (its tooltip says so). The chips
  are buttons, so **Tab** and **Shift**+**Tab** reach them, and **Space**
  or **Enter** turns one on or off; you are then back where you type.
  This browser remembers your choice. When nothing matches but a type
  you turned off would match, search says so, for example: *No tiles
  match "folders" — 1 tab matches (Tabs is off).*
- **Click a result** (or press **Shift**+**Enter**) to see where it is:
  HOPS switches to its tab, opens the folders around it and marks it (see
  [Locate](#locate)); for a tab, it switches to it and marks the tab
  briefly. A click never opens the tile, so this works the same on a phone.
- ↑ and ↓ move through the results. **Enter** opens the tile (as clicking
  it on the dashboard would, including [Home/Away](#home-and-away)), or
  switches to the tab (on another dashboard, HOPS goes there and opens that
  tab).
- **Esc** closes search wherever you are in it, and so does the **×** at its
  top right, the same close button every dialog has.
- While the other dashboards are still loading (see [Switching
  dashboards](#switching-dashboards)), searching all dashboards says it
  searched "the loaded dashboards", names them, and names the dashboards it
  has not searched yet. If the other dashboards couldn't load, search says
  so with **Retry**, and names each dashboard it couldn't search. A single
  dashboard that couldn't load is named with its own **Retry**.

---

## QR codes

On **Settings › Dashboards**, click a dashboard's QR button (*Show QR code
(scan with phone)*). The **QR code** dialog shows:

- a code to scan with a phone's camera;
- the full address, with **Copy address**;
- **Download QR code**: saves the code, with the dashboard's name above it,
  as a picture you can print.

![A dashboard's QR code](docs/screenshots/qr.png)

The code holds the address you are using HOPS on right now plus the
dashboard's path. So it works whether you reach HOPS by IP address, a
`.local` name or a reverse proxy, but make the code from an address the
phone can reach too: an address on your home network only works on your
home network. A reverse proxy's name works because HOPS already opened by
it, so it is in [Other names for HOPS](#other-names-for-hops).

---

## Add to HOPS bookmark

A bookmark that adds the page you're on to HOPS as a tile.

1. Open **Settings › Dashboards › Add to HOPS bookmark** (in the Settings
   sidebar, under **Dashboards**; in a narrow window, the chips at the top), and drag the
   **Add to HOPS** button to your browser's bookmarks bar. If your browser
   won't let you drag it, make a new bookmark and paste the code shown
   below it (**Copy** copies it).
2. On any service's web page, click the bookmark. HOPS opens its **Add to
   HOPS** page with the page's **Name**, **Address** and **Icon** filled in,
   the same name and icon the tile dialog suggests for that address. To
   choose another, click **Edit icon**: the same icon editor as the tile
   dialog (**Browse**, upload, or **From address**).
3. Under **Where it goes**, open a dashboard (click its arrow, or press the
   right arrow key) and click a tab, or open the tab and click a folder in
   it. This is the same list as **Move or copy**. It opens on the dashboard
   you are editing, or the tab you last looked at, or the place you last
   added to. If nothing is chosen, **Add** says *Choose where it goes: …*
   under the list.
4. Click **Add**.

Nothing is added until you click **Add**, and you must be signed in. If that
dashboard is open in edit mode, the tile goes into your draft there (save
it in that tab to keep it). Otherwise it is saved straight away.

Clicked on a page of the HOPS it was made for, the bookmark opens **Add to
HOPS** in that same tab, so an edit in progress there is kept. A bookmark
always adds to the HOPS it was made for: clicked on a page of another HOPS,
it opens its own HOPS's **Add to HOPS** in a new tab, as on any site.

It works in desktop browsers. A few sites block bookmarks like this.

---

## Dead links and duplicates

Both pages are under **Settings › Dashboards**.

### Dead links

Lists tiles whose status check has failed without a break for longer than
**Treat a link as dead after** (**Settings › Global settings › Status
checks**; default 1 week). Each row says since when it has failed, and why
in the same words as its status badge, with what to check (*Last error: Offline: the site
didn't answer, as nothing is listening at that address; check that the service is running, and the port in the
tile's address*). Each has the
[row actions](#row-actions):
**Locate**, **Edit…** (fix its address, or turn its status check off),
**Open address** and **Delete**. A tile whose address you change stays
listed until its next status check answers, and its row says so.

It only watches tiles that have status checks on, and says so when none
do.

**Check all links now** tests every link tile's address once, whatever its
status-check settings (on or off for the tile, its folder, tab, dashboard or
**Settings › Global settings › Status checks**), so you can find dead tiles without waiting a week. A bar
shows how far it has got (*Checked 40 of 120 tiles…*); **Cancel** stops it,
and so does leaving the page.

- It uses the same rules as status checks: each dashboard's timeout and a
  tile's own status-check rules. SSH tiles (`ssh://`) are tested by
  connecting to their port, as status checks do. It only tests the main
  address, never the away address.
- The summary always says what was and wasn't tested, for example
  *Checked 118 tiles (4 of them SSH, tested by connecting to their port): 6
  didn't answer. Not checked: 3 SSH script tiles, 2 notes, 1 blocked.*
  **Blocked** means an address HOPS never contacts (link-local, cloud
  metadata and similar): a fixed safety rule, not a setting.
- Each tile that didn't answer shows where it lives, its address and why,
  in the same words as its status badge, with what to check (*Offline: the site didn't answer,
  as nothing is listening at that address; check that the service is running, and the port in the tile's
  address*, *Answering with an error: page not found (404); edit the tile and check its address*…), with the
  [row actions](#row-actions). A tile whose
  address you change with **Edit…** says so (check again to test the new
  one); a deleted one leaves the list.
- A long list can be narrowed and sorted. Filter by **Dashboard**, then
  **Tab** (the chosen dashboard's) and **Folder** (the chosen tab's; a folder
  includes the folders inside it), by **Reason** (*Timed out*, *Couldn't
  connect*, *Answered with an error (404, 403…)*, *Service problem (500,
  502…)*, *Other*; each row still shows its exact reason), with **Only tiles
  that can be turned on**, or by searching names and addresses.
  **Sort by** *Where it is* (dashboards, tabs and folders in reading order,
  the default), *Name*, *Address* or *Reason*. Beside **Search**,
  **Found 40 of 743** says how many are left, and **Clear filters** shows
  them all again.
  Your filters and sort are remembered in this browser only.
- Tick the ones you want HOPS to keep an eye on and click **Turn on status
  checks**: their status checks are turned on (saved like any dashboard
  change), so a link that stays down appears in the Dead links list below.
  Tiles whose status check is already on are marked **Status check on**. A tile under a dashboard, tab or folder whose status
  checks are **Off** (or with status checks off in **Settings › Global settings › Status checks**) is
  marked **Can't turn on** and says where to turn them on first. **Tick all**
  ticks only the rows shown. Rows you ticked and then hid with a filter stay
  ticked, and the page says so (*1 ticked row is hidden by the filters*):
  **Turn on status checks** and **Delete** include them. **Delete** (it
  says **Delete 3 tiles** with several ticked, as the bar in edit mode does)
  deletes the ticked tiles instead, after one confirmation that names each
  one and where it is, and says how many of them the filters hide.
- It sends a request to every link tile, including ones whose status checks
  are off. If a tile's address *does* something when opened (a smart plug's
  toggle, a webhook), keep that in mind before you click.
- The latest results stay until you run the next check or HOPS restarts,
  so coming back to Dead links shows them with when they are from (*Results
  of the check at 10:42 today (12 minutes ago)*; a check that was cancelled
  or stopped says its results are partial), and the button reads **Check
  again**. After a restart the page says *No check since HOPS started*.
- Kept results are compared with your dashboards as they are now: a tile
  deleted since is marked **Deleted** (there is nothing to locate, edit,
  delete or watch), one
  moved since says where it is now (**Locate** goes there), and one whose
  address changed says so (check again to test the new one).
- The results are not failure history and don't start the dead-link clock.

### Duplicates

Lists tiles that point at the same address. Addresses are compared without
case in the scheme and host, without a default port and without a trailing
slash; away addresses are ignored.

- **Show**: *All* (across all dashboards), *Dashboard*, *Tab* or *Folder*
  (within the same one).
- Each copy has the [row actions](#row-actions) (**Locate**, **Edit…**,
  **Open address**, **Delete**).
- Pick the tile to keep and click **Merge, keeping the selected tile…**. It
  shows exactly what it would keep and delete before you confirm.

### Row actions

Every row about a tile on these pages (Dead links, Check all links now,
Duplicates and Blocked status checks) looks the same: the tile's icon, its
name, where it is (dashboard › tab › folder), then that page's details. It
has the same buttons, in the same order, followed by that page's own (**Merge** on Duplicates, **Turn on status checks**
and **Delete** for the ticked tiles on Check all links now):

- **Locate** takes you to the tile (see [Locate](#locate)).
- **Edit…** opens the tile's dialog right there. **Save** saves the
  change straight to its dashboard; you don't need edit mode.
- **Open address** opens the tile's address.
- **Delete** asks first, naming the tile and where it is (dashboard › tab ›
  folder), then deletes it.

**Edit…**, **Delete** (one tile or the ticked ones) and **Merge** save straight away,
as a normal edit of the dashboard. **There is no Undo.** The way back is the
backup HOPS takes of all your dashboards just before every save:

1. Open **Settings** (the gear) › **Backups**.
2. Find the first backup taken at the time of the change (the message after
   the save gives the time, for example *Restore the first backup from
   14:05*), and click the circular-arrow button (**Restore**) on its row.
3. Restoring puts back **every** dashboard as it was then, so any other
   changes made since are lost too.

HOPS keeps your newest 100 backups that aren't pinned unless you change it
(**Settings › Global settings › Backups**; the Delete question says how many
yours keeps), so older ones are deleted as more changes are saved. Restore
soon if you need to, or pin that backup (its pin, on the right of its row, on
**Settings › Backups**) so it is kept until you delete it.

They are refused, with the reason on the row, while the dashboard is being
edited ([While a dashboard is being edited](#while-a-dashboard-is-being-edited)).
Another browser's edit is shown in a message with **Take over editing**.

If the dashboard was changed somewhere else since the page showed it, nothing
is saved and the page catches up first: Dead links reads its list again,
Check all links now marks tiles deleted or moved since, Duplicates and Blocked
status checks follow the dashboards. Then the row says so; check it and try
again. If the dialog was open, it carries on from the tile as it is now with
your changes on top when nothing you changed was changed there too;
otherwise it closes and says *Someone else changed this dashboard. Click
Edit… again to see its latest version.*

The row changes or goes at once after a save: you don't need to run the page
again. A tile no longer where the row says (deleted, or moved to another
dashboard) is named, with where it went.

### Locate

**Locate** (in Dead links, Check all links now, Duplicates and Blocked status
checks, and **Shift**+**Enter**, **Shift**-click or **Ctrl**/**Cmd**-click in
search: Help lists it too) takes you to a tile or folder: HOPS opens its
dashboard and tab, opens the folders around it in place and marks it so you
can spot it on a busy dashboard. The mark is an accent ring that pulses twice
while the tile grows a little and settles, about 2 seconds. With
**Animations** off (or your device asking for reduced motion and Animations
set to *On*), it is a thick, still outline for 3 seconds instead.

---

## Network Discovery

HOPS can scan your network for services with a web page and add the ones
you pick as tiles. Open **Settings › Discovery**. It has 4 pages:
**Discovery** (your latest scan or file check, and its results), **Sites
from a file**, **Detectors** and **Diagnostics**.

![Network Discovery](docs/screenshots/discovery.png)

Discovery only lists things you can open in a browser: a web page, or a
sign-in page. Anything else that answers, such as an error, a device's data
port or a port that isn't a web server, isn't listed. Each of those shows in
**Diagnostics** under **Not listed**, with why. Discovery is a head start,
not magic.

A Light or Thorough scan also checks your router's own page, even when the
router isn't in the range you scan: HOPS asks the computer it runs on for its
gateway (such as `192.168.1.1`) and tries the ports routers use, starting with
80 and 443. The **Start scan** count includes it. Its rows say *Your router
(this computer's gateway)*, and **Diagnostics** says which of its ports
answered, or why none did. A Listen only scan, and a scan of this computer
only (`127.0.0.1`), don't check it.

### What to expect first

What it finds depends on:

- **Your network**: Wi-Fi or wired, guest networks that keep devices
  apart, gear that blocks some kinds of traffic.
- **What's blocking it**: firewalls and security software (Windows
  Defender, ufw and the like) can quietly shut probes out.
- **How your services are set up**: an app that only answers on
  `localhost` can't be reached from another machine; an app behind a
  reverse proxy looks like the proxy. Give HOPS your proxy's or DNS
  server's settings in **Settings › Discovery › Sites from a file** (see
  [Sites from a file](#sites-from-a-file)): they say exactly which name goes
  to which app.
- **Whether each service answers polite "are you there?" questions**: some
  slam the door (`401 Unauthorized`) before HOPS sees enough to identify
  them.
- **Where HOPS runs**: see the Docker note below.

You will likely see:

- a few **false matches** (HOPS thought it saw Plex, but it was something
  with a similar answer);
- a few **missed services** (unusual ports, apps that don't speak HTTP,
  apps that rate-limit anything that pokes them);
- a few generic **"Web service on …"** rows (a web page HOPS can't name
  yet).

That's why you review every scan's results: nothing is added to a
dashboard until you choose it. The **Diagnostics** page helps you turn
"HOPS missed this" into a working detector.

### Running HOPS in Docker?

By default Docker puts each container on its own private network. The
container can talk to your home network, but it doesn't *see* it the way
your other machines do: the broadcasts that smart TVs, speakers and
AirPlay devices use to announce themselves don't reach it. This is how
Docker works, not something HOPS can change.

| Source | Works in a default container? | Why |
|--------|-------------------------------|-----|
| Port scanning | Mostly | Normal connections work through Docker's network. |
| Recognising web services | Yes | Normal connections. |
| Device names from DNS | Yes | DNS works as usual. |
| SNMP (printers, switches, UPSes) | Yes | Normal connection. |
| **mDNS** (AirPlay, Chromecast, HomeKit) | No | Broadcasts don't cross Docker's network boundary. |
| **UPnP / SSDP** (smart TVs, Sonos, Roku, routers) | No | Same broadcast limit. |
| **Neighbour-table sweep** | No (empty) | The container's address book is its own private network. |

When a passive source comes back empty, **Settings › Discovery** shows a
warning above the scan's results, so you can see what fell short.

In a default container, the gateway HOPS sees is the computer Docker runs on,
not your router: its rows say *This computer (Docker host)*, and
**Diagnostics** says so. Add your router's address (such as `192.168.1.1`) to
the scan range to include it. With host networking (below), HOPS finds your
router as usual.

For full coverage, either:

1. **Use host networking** (Linux only): in `docker-compose.yml`, add
   `network_mode: host` to the `hops` service and remove its `ports:`
   block. The container then sits directly on your home network. Docker
   Desktop on macOS and Windows runs containers inside a VM, so "host" there
   isn't really your machine, and results vary. See [Network Discovery on
   Docker](DEPLOY.md#network-discovery-on-docker--important).
2. **Run HOPS without Docker**: it's a single file with no dependencies.

If your homelab is mostly things like Pi-hole, the *arr apps, a NAS and
Proxmox, a default Docker setup finds them without trouble. What you'd miss
are the broadcast-discovered ones (TVs, speakers, some smart-home devices).

### Starting a scan

**Settings › Discovery › New scan** opens **New discovery scan**:

- **Addresses to scan**: add one or more of:
  - **CIDRs**: `192.168.1.0/24` (anything from /16 to /32);
  - **ranges**: `192.168.1.1-50` (last-octet shorthand) or
    `192.168.1.1-192.168.1.50`;
  - **single IPs**: `192.168.1.5`;
  - **exclusions**: put `!` or `NOT ` in front of any of the above to skip
    those addresses, e.g. `!192.168.1.50`. Useful for a printer that hangs
    when probed. You need at least one target that isn't an exclusion.

  HOPS suggests your own network. The **Start scan** button shows how many
  addresses the scan will check, after exclusions.

  HOPS scans only your home network: private addresses (such as
  `192.168.x.x` or `10.x.x.x`), Tailscale ones, and any network the computer
  it runs on is connected to. It refuses an address on the internet, and says
  which one, so a mistyped number never scans strangers' computers. To add
  internet sites, use [Sites from a file](#sites-from-a-file).
- **Your domain (optional)**: the domain your sites are also reached by,
  for example `example.com` (see [Your domain](#your-domain) below). It
  starts filled with the domain your last scan used; leave it empty for no
  links by name.
- **Scan intensity**:
  - **Listen only**: mDNS, UPnP, the ARP cache, DNS names and an SNMP
    query. No web-port probes. Finds things that announce themselves.
  - **Light (default)**: passive plus a check of about 65 ports
    (well-known homelab ports plus every port a detector knows). Fast, and
    finds most things.
  - **Thorough**: a wider sweep of about 115 ports. Slower and noisier,
    and it can upset some IoT devices. Use it when you suspect something is
    on an unusual port.

**Before you scan**, at the top of the page, names the HOPS server's address.
Security software on a computer in the range may take a Light or Thorough scan
for an attack and block that address: that computer then can't reach HOPS,
while your other devices still can. Allow the address in that computer's
firewall, or leave the computer out with `!`. If a computer has already
blocked HOPS, see [Network Discovery and security
software](README.md#network-discovery-and-security-software).

Click **Start scan**. HOPS opens **Settings › Discovery**, where the scan's
results fill in while it runs. HOPS runs the scan itself, so you can leave
the page and come back. A new scan replaces your latest scan or file check:
HOPS keeps only one. While a scan or a check runs, another can't start: wait
for it to finish, or click **Cancel scan** (or **Cancel check**) on
Settings › Discovery first.

Scan speed and limits are under **Settings › Global settings › Discovery**:
**Devices scanned at once** (default 128), **Time per port** (default 1 second;
try 2 or 3 on slow Wi-Fi) and **Longest scan** (default 30 minutes). A
scan, or a check of a file, that reaches the longest time stops, keeps what
it found, and is marked as stopped early.

#### Your domain

If you also reach your sites by name through your own domain (for example
through a reverse proxy with a proper certificate), type that domain in
**Your domain** on **Settings › Discovery › New scan**, for example
`example.com`. Type the domain only: no `https://`, no `/` and no port. If
it isn't one HOPS can use, HOPS says what is wrong under **Your domain** and the scan doesn't
start. Leave it empty for no links by name in that scan. The next New scan
starts filled with the domain your last scan used (empty if it had none),
and the scan's line on **Settings › Discovery** ends with *Your domain:
example.com*.

A scan then tries `https://<machine name>.<your domain>/` for each machine it
found that has a name: a machine named `proxmox.internal` gets
`https://proxmox.example.com/` tried. HOPS uses that link only when it answers
and it is the same app as on the machine's address; otherwise the row keeps
its address. Each machine only ever gets its own name, so 2 machines
running the same app keep their own links. Under each such row's address a
short line says what happened (for example *proxmox.example.com: same app,
using it*, *no answer (your DNS server says the name doesn't exist), using the
address*, or *sends visitors to auth.example.com, which HOPS doesn't follow*,
which is usual when the proxy asks you to sign in first), and a note above
the list counts them; when no machine had a name, the note says so. A
machine whose app HOPS doesn't recognise, or a device that only announced
itself, isn't tried, because HOPS can't tell whether it is the same app; its
row says so. If 2 machines turn out to have the same name, neither gets
the link, and only one row per machine does. When the row uses
the name, **Use the address instead** switches
it back (and **Use *name* instead** switches it again).

### Your latest scan

**Settings › Discovery** shows your latest scan or file check, and its
results, on the page itself. HOPS keeps only that one: it stays until you
start another scan or check, or click **Clear**, so you can start one now
and pick from it later.

At the top are **Sites from a file**, **Detectors**, **Diagnostics**,
**Clear** and **New scan**. Under the page's introduction, a line says what
the latest one was: the addresses scanned, the kind of scan and when it
started (for example *192.168.1.0/24 · Light scan · 12 Dec 2026, 10:02*), or
*From your file* and when it started for a check of a file. Beside it:

- while it runs, **Cancel scan** (or **Cancel check**) stops it, and keeps
  what it found so far;
- once a network scan has finished, **Re-scan** runs the same scan again,
  and **Edit & re-scan** opens **New scan** filled in with its addresses,
  intensity and Your domain, so you can add an exclusion or change the
  intensity first. A check of a file has neither: to check a file again,
  click **Sites from a file** at the top.

The page keeps itself up to date while a scan runs. A scan HOPS stopped
working on before it finished (after a restart, for example) says so
above its results, with why and what to do.

**Clear** empties the latest scan or check: click it, then **Clear** in
the question (*Clear the latest scan?*). Its results go, and nothing else
changes: your tiles stay as they are. This can't be undone. The page then
says *No scan yet, or you cleared the last one*, and **Diagnostics** is off
until there is a scan again. While a scan or check runs, **Clear** is off:
pointing at it says *Cancel the scan first, then clear it.*

<a id="reviewing-a-draft"></a>
### Reviewing a scan's results

The results are on **Settings › Discovery**, under the latest scan's line.
While a scan runs, the page shows what HOPS is doing and which addresses it
is checking. If a passive source failed (mDNS blocked by a managed switch,
or SSDP filtered by a Wi-Fi access point), the page lists the warnings. The
active part still ran.

Each row shows its **Address** (with the machine's name under it), **Port**,
**How sure** (*High* or *Medium*), **Category**, **Name** and **Tile
address**, with the service's own icon where it has one. A site HOPS
doesn't recognise, or one behind a sign-in or error page, is named after
its machine and port (*192.168.1.11 (port 8000)*), never after the error. You
can change any name, Tile address or category before adding it.

- **Search** (above the list): name, address or category. Beside it,
  **Found n of m** says how many rows are left.
- **Tick all** (a tick box) ticks or unticks every row shown; while the
  search hides rows it reads **Tick all shown**. **Tick all likely
  matches** is a good start.
- The ticked count and **Add** only take in the rows you can see. Ticks on
  rows the search hides are kept, and a line beside **Tick all** says how
  many there are and that they won't be added, with **Show all**.
- A site is already on your dashboards when a tile there has the same web
  address. Web addresses are the same when they have the same scheme,
  name, port and path: capitals in the scheme and name, the usual port (80
  for `http://`, 443 for `https://`), a final `/` and the part after `?`
  don't count. The address a proxy forwards to, or the one behind a name,
  doesn't count either: a tile cares only about the address in its own
  address field. Such a row is marked **Added** or **Already a tile**:
- **Added**: a tile on one of your dashboards has the address HOPS found
  for the row (a row you have just added without changing its **Tile
  address**, for example). The row has a tick mark instead of a tick box
  and the mark **Added**, its fields can't be changed, and it won't be
  added again. Pointing at **Added** says so. The count of them shows
  beside the ticked count (*1 already added*).
- **Already a tile (n)**: a tile matches the row in another way: the
  address you typed as its **Tile address** (in the list or in its
  **Edit…**) is a tile's address, one of the row's **Other addresses**
  (other pages HOPS found on the site) is a tile's address, or a tile's away address is
  the row's address. A row you added after changing its **Tile address**
  is marked this way too. HOPS compares the row's **Tile address** as it
  shows it, so if you type another one, or switch it to the address or the
  name, the mark follows. Such a row can still be changed, and
  stays in its place in the list, with this mark under its address. The
  number is how many tiles use it. Click the mark to open the list of
  those tiles: each shows its dashboard, tab and folders, how it matched
  (*another page of the site (/admin)*, *its away link*, or *same address*
  for the address you typed), and **Locate**, which opens that dashboard and
  highlights the tile, as Locate does in Dead links and Duplicates. These
  rows aren't ticked, and **Tick all** and **Tick all likely matches** leave
  them out; tick one by hand only if you want a second tile (one whose
  **Tile address** is a tile's own address can't be added: **Add** says
  so, and you can give it another address first). A line above
  the list says how many there are. If HOPS can't read your dashboards, it
  says so, and no row is marked or ticked for you.
- Each row can copy its address or open it in a new tab.
- **Edit…** on a row opens **Edit the tile to add**: the same dialog as
  editing a tile on a dashboard, with all its settings (away address,
  description, icon, colours, size, how it opens, status check and the
  rest), so the tile is made just as you want it. The row is then marked
  **Edited**. When the site has its own icon and you choose another, **Use
  the page's own icon** (beside **No icon**, under **Icon**) puts the site's
  icon back.
- **Create detector**, on a row HOPS didn't recognise, starts a detector
  from what HOPS saw there (see [Detectors](#detectors)).

Click **Add *n* to dashboard**. **Where should the tiles go?**

- **A tab or folder**: pick it under **Destination**;
- **A new tab on an existing dashboard**: pick the **Dashboard** and type a
  **New tab name**;
- **A new dashboard**: type a **New dashboard name** (the path is made from
  it). Like any new dashboard, it starts with one tab called **Home**; rename
  it later if you like.

Into a tab, each category becomes a folder (an existing top-level folder
with the same name is reused). Into a folder, all the tiles go into it.
Click **Add**. A dashboard being edited, here or in another browser, is
refused, and HOPS says so: save or discard those changes first, or pick
another place (see [While a dashboard is being edited](#while-a-dashboard-is-being-edited)).

### Sites from a file

**Already have a list of your sites somewhere?** Give HOPS the file and it
checks every address in it, the same way a scan does. A new check replaces
your latest scan or check; its results show on **Settings › Discovery**.
HOPS never keeps the file itself: to check again later, give it the file
again. A file can hold sites a scan can't find, such as `/grafana` behind
your proxy, or the internet sites you have bookmarked.

What you can use:

- **Browser bookmarks:** Chrome, Edge or Firefox: Bookmarks › Export (an
  .html file), or a Windows favourite (a .url file). HOPS reads only each
  bookmark's address, never its name, its folder or its notes. A bookmark
  that isn't a website (one that runs a script, a page or list of the
  browser's own such as *Most visited*, a file, or an e-mail address) is
  listed once under **Not checked**, by its name, with why.
- **Reverse proxy settings:** Caddy (a Caddyfile or its JSON config), an
  nginx .conf, Traefik rules or Traefik labels in a Docker Compose file, an
  HAProxy or Apache config, an Nginx Proxy Manager export.
- **Local DNS or DHCP lists:** a hosts file, Pi-hole or AdGuard local DNS
  records, Pi-hole's settings file (`pihole.toml`), an Unbound or dnsmasq
  config, your router's DHCP list (only its IP addresses
  are read, each tried on ports 80 and 443).
- **nmap results:** the file from `-oX` or `-oG`.
- **Anything else:** any text with addresses in it, e.g. a notes file or a
  spreadsheet saved as CSV.

Any text file up to the size set in **Largest import file** (50 MB unless
you change it, on **Settings › Global settings › Uploads**). HOPS checks
every web address in it, on your home network (such as
`nas.lan` or `192.168.1.20:8080`) or on the internet (such as
`https://example.com`): it opens each page to read its name and copies its
icon into HOPS (not from an internet site whose security certificate isn't
valid: see below). It checks up to 1,000 addresses from one file and lists
the rest as not checked. Each address that answers with a page is a result
of its own, even when several are on one site (your bookmarks of 2 Grafana
dashboards are 2 results). Addresses share one result only when HOPS sees
they open the same page: one sends visitors to the other, or both send them
to the same place. Behind a reverse proxy, a site's name is used, not the
address it forwards to. Words that only look like a site's name aren't
read: a setting's name (such as `server.port` or `light.kitchen`), a name
a hosts file or an ad-block list blocks (`0.0.0.0 ads.example.net`), a
file's name, or a container image's registry. An address on a port that is
never a web page (such as `nas.lan:22` for SSH or `1.1.1.1:53` for DNS)
isn't checked: the note counts it, and says to write it with `http://` in
front if it is a web page, then check the file again. The DNS
servers a DNS server asks (such as AdGuard Home's `upstream_dns` or
`bootstrap_dns`) and a DHCP pool's first and last address aren't read, and
from Pi-hole's settings file (`pihole.toml`) only its local DNS records and
DHCP hosts are. A site nginx serves itself on a port of its own
(`listen 8080`) is checked at that port. From an nmap file, a printer's
printing port (jetdirect, 9100) isn't checked; its CUPS page (631) is.

1. Open **Settings › Discovery › Sites from a file**.
2. Click **Upload a file** and choose the file: its name and size show
   beside the button (click its **×** to remove it), and the space below shows
   the start of the file, greyed out, so you can see it is the right one.
   **Check file** reads all of it. Or, with no file chosen, paste the text
   there. Then click **Check file**. A big file can take a few
   minutes to read on a small computer, such as a Raspberry Pi: keep the
   page open until it's done.
3. HOPS opens **Settings › Discovery**, where the latest scan's line says
   *From your file*. While the check runs, it shows its progress: first the
   names it looks up, then the addresses it checks.
4. When the check ends, a note says how many addresses your file had, and
   where they went, naming only the places that have some (for example
   *Your file had 3 addresses: 1 became a result and 2 had a name HOPS
   couldn't open.*). When none became a result, the note starts
   with that, and why. The places add up to that number:
   - sites in the list. The note also says how many of them are already
     on your dashboards: those are left unticked and marked **Already a
     tile**, or **Added** when a tile has the address HOPS found (see
     [Reviewing a scan's results](#reviewing-a-scans-results));
   - **Same page as another address in your file**: an address that opens
     the same page as another one (it sends visitors there, or both send
     them to the same place) shares that one's result, and says which. The
     result uses the address that is the page itself when your file has it,
     else the first of them in your file. Addresses HOPS couldn't follow to
     their page (no answer, or a certificate that isn't valid) are never
     put together. An address your file has more than once is treated as one,
     and each copy is listed in the same place as the first, saying so
     (here, when the first became a result);
   - **Behind your proxy**: the address a name forwards to (from a
     Caddy, nginx, Traefik or Nginx Proxy Manager file). The name's row
     is used, and says *behind your proxy: 192.0.2.10:8003*. If the name
     gives no site (say it doesn't answer), HOPS checks the address itself
     instead, and says so. An address your proxy forwards to
     that is a container name (like `sonarr:8989`) or the proxy's own
     computer (`localhost`, `127.0.0.1` or `::1`) means something only to
     the proxy, so HOPS doesn't check it: the check's warnings say how many
     sites forward only somewhere HOPS can't open from here, which HOPS
     checked by their names only. If no address is found at all, the
     answer on the Sites from a file page says the same;
   - **Names HOPS couldn't open**, each with why and what to do: no site
     has the name, so check it's spelt right if it's one of your sites (if
     it's just a word in your file, such as a setting, there's nothing to
     do); HOPS asked for the name's address but got no answer, so check
     the network settings of the computer HOPS runs on and check the file
     again; the name leads to no address; the check stopped before the name
     was looked up; or the name leads only to kinds of address HOPS never
     connects to, for safety;
   - **Didn't answer**, and **Answered, but not with a page you can open**,
     each with why;
   - **Not checked** (the check stopped first, the address is past the
     first 1,000 addresses in your file, a bookmark isn't a website, a site
     is turned off in your proxy's settings, or the address means the
     computer the file was written on, such as `127.0.0.1`, `localhost` or
     `host.docker.internal`: a tile for it wouldn't open the same thing for
     everyone, so use that computer's network address in your file
     instead), and
     **Not read** (past the most HOPS reads from one file, such as 10,000
     addresses), with why.

   Click a group to open it. Anything that went wrong is in the warnings,
   as on a scan.
5. Tick the sites you want and click **Add *n* to dashboard**.

If HOPS can't start the check (nothing found in the file, or a network scan
or another check is running), it stays on **Sites from a file** and says
why there. Nothing is kept: wait for the other scan or check to finish (or
click **Cancel scan** or **Cancel check** on Settings › Discovery), then
click **Check file** again.

What HOPS keeps and checks:

- **Never the file.** HOPS keeps no list of addresses between checks: the
  latest check keeps only its own results and groups, like any scan, until
  you start another scan or check, or click **Clear** on Settings ›
  Discovery. A user name, password or the part after `?` in an address is
  dropped and never kept.
- **Every address is checked, at home or on the internet.** HOPS opens
  each site's page to read its name, and copies its icon into HOPS, so a
  tile can be made for it. It never connects to the kinds of address that
  are never a site (such as link-local or cloud-metadata addresses), or to
  an address that means the computer the file was written on (such as
  `127.0.0.1`, `localhost` or `host.docker.internal`), and lists each of
  those with why.
- **An internet site isn't followed into your home network.** HOPS
  follows up to 3 redirects from an internet site, each to another internet
  address. One to the computer HOPS runs on, to a private address (such as
  192.168.1.20), or to any network that computer is connected to
  (including the public IPv6 addresses your internet provider gives it)
  isn't followed, and the site is listed under **Answered, but not with a
  page you can open** with why. HOPS can't recognise your home's public
  IPv4 address (only the internet could tell it, and HOPS never asks), or
  a public IPv6 network of your home that its computer isn't connected to:
  a redirect there goes through your router like any internet address, and
  reaches whatever your router lets HOPS's computer reach there, such as
  the services you've opened to the internet or the router's own pages. A
  site on your home network is followed through 1 redirect, on the same
  name only.
- **An internet site's security certificate is checked.** HOPS checks the
  certificate of every internet site, as your browser does, and of every
  site it redirects to. If one isn't valid, the site is still listed, but
  HOPS uses nothing from its page: the row is named by its address, gets
  no icon from the site, and says *Its security certificate isn't valid,
  so HOPS didn't use its name or icon. Check the site before adding it.*
  Open its address in your browser to see what is wrong before you tick
  it; if you add it, give it a name and an icon in its **Edit…**. A site
  on your home network's certificate isn't checked: home sites often use
  certificates they made themselves.
- **Backups.** A backup keeps the latest check whole, like a scan: its
  results and every group.
- **Big files take a while.** HOPS asks your DNS server at most 15
  questions a second (2 per name), so it doesn't trip Pi-hole's limit:
  about 7 names a second, so the names of 1,000 addresses take about 2
  minutes. The page counts the names looked up so far. Names not reached
  before **Longest scan** (Settings › Global settings › Discovery, 30
  minutes unless you change it) are listed with why.
- **Paths from the file are tried.** When a site's main page isn't found
  and no other address of that site in your file gives a page, HOPS tries
  the paths the file names (like `/grafana`) on it; the note says how many
  it found that way. When it finds more than one, the result offers the
  others under its **Tile address** (**Other addresses**).
- **For nmap results**, only web ports are checked; the note says how many
  other open ports there were.

### Diagnostics

**Settings › Discovery › Diagnostics** shows what your latest scan or file
check found, the only one HOPS keeps. With no scan (none run yet, or you
cleared the last one), the **Diagnostics** button at the top of Settings ›
Discovery is off, and pointing at it says why. It has these parts:

- **Detection summary**: for each detector that matched in the latest
  scan or check, how many times it matched (**Detections**) and on how many devices
  (**Devices**).
- **Unrecognised services**: every web service in the latest scan or
  check that no detector recognised, one row per host and port, with its title,
  web server, answer code and site icon (the small picture a site shows
  in the browser tab). Many sites have no icon: their row shows a plain
  placeholder, which says "This site has no icon" when you point at it.
- **This computer's gateway**: for a network scan, the gateway HOPS found
  (usually your router), the ports it tried and which answered, or why it
  found none: for example *HOPS couldn't find this computer's gateway.*
- **Ran out of time or stopped answering**: shown only when the scan had
  any. Such a machine is never dropped: what it answered is listed. For each machine HOPS ran out of time on, or whose ports stopped
  answering, what HOPS couldn't finish: for example *192.168.1.13
  (qnap.lan): HOPS ran out of time before every app check had run, so an
  app here may be listed under a general name.* and *Port 8080 stopped
  answering, so HOPS stopped asking it for more pages, and an app on it may
  be listed under a general name.* The warnings on Settings › Discovery
  name the same machines, with a link to this part.
- **Addresses from your file**: for a check of your file, a link to its
  results on Settings › Discovery, which list every address of the file and
  where it went.
- **Not listed (n)**: every address that answered but not with a web page
  you can open, one row per address, port and path, with why: for example
  "Answered, but not with a web page (405 Method Not Allowed)" or
  "Answered with data, not a web page". It starts folded: click it to open
  it. Settings › Discovery says how many answers weren't web pages, with a
  link to this list. The list goes when you click **Clear** or start
  another scan or check.

Click **Create detector** on a row: the detector form opens filled in with
the port, title (when the page has one) and server, and the site icon as
the detector's icon.
Adjust the things to match and click **Create**: your next scan or file check
uses it.

### Detectors

**Settings › Discovery › Detectors** (or **Detectors** at the top of
Settings › Discovery) lists every detector, with a **Search** (name, category or port), filtered
by **All**, **Built-in** (comes with HOPS) or **Yours**, and sorted by
**Sort by** (*Name*, *Category*, *Ports* or *Source*). It pages like the
other long lists, with **Rows per page**.

- **Built-in detectors can be changed.** Click **Edit…** (the pencil) on a
  built-in detector. Saving a change (anything but **On**) creates your own
  version, which replaces the shipped one from the next scan, and the row is
  marked **Customised**. **Reset to built-in** drops your version and puts
  HOPS's own back, On or Off as yours was. **Reset all to built-in** resets
  every one.
- **Any detector can be switched off,** built-in or yours: click **Turn off**
  on its row (or untick **On** in its **Edit…**). A detector that is Off is
  dimmed and marked **Off**; it stays in the list, but scans don't use it, and
  for a built-in HOPS doesn't use its own version instead either. Click
  **Turn on** (or tick **On** in its **Edit…**) to use it again. Switching a
  built-in off or on changes nothing else: one you haven't changed stays
  HOPS's own (never marked **Customised**) and keeps getting HOPS's updates.
  **Reset to built-in** and **Reset all to built-in** leave a detector you
  changed and switched off still Off; their questions say so.
- **Add detector** makes your own. A detector has a **Name**, an optional
  **Description**, a **Category**, an **Icon**, its **Ports**, a **Page
  to open**, optional **Extra pages to check (one per line)**, a **Confidence** (*High*
  results are ticked for you in the scan results; *Medium* are not) and
  **On**.
- It recognises a service by any one or more **Things to match**:
  - **Page text contains (one per line)**: text in the page that is unique to
    that service (case-sensitive);
  - **Title contains (one per line)**: text in the page's title (not
    case-sensitive, at least 3 characters);
  - **Response headers present (one per line)**: a response header that gives the
    service away (for example a custom `X-…` header);
  - **Page text patterns, Title patterns and Header patterns**: the same
    idea, but each line is a case-insensitive regular expression, so a
    renamed page or a slightly different title still matches. Write a
    header pattern as `name: pattern`.
  - **Certificate names and Certificate patterns**: text (or a pattern)
    to look for in the name on the service's certificate. A certificate
    match on its own gives *Medium* confidence; if the page matches too,
    the detector's own confidence applies. A detector can use certificate
    names alone. For example, `unifi` finds services whose certificate
    mentions it.

Patterns are checked when you save, and a refused one tells you why. A
pattern is refused if it isn't a valid regular expression, if it would
match an empty piece of text, if it is shorter than 4 characters or longer
than 200, or if a list has more than 20.

**Updated in this version since you customised it.** If a new version of
HOPS changes a built-in detector you had customised, the row says so. Your
customised copy keeps working and is not changed for you. Click **Compare**
to see the 2 side by side, **Keep mine** to dismiss the notice, or **Reset
to built-in** to take the new built-in version. Editing the detector does
not clear the notice.

**Nothing to match.** Detectors no longer recognise a service by its site
icon. A detector of yours that matched only on site icons says, under its
**Things to match**: "This detector has nothing to match any more: site
icons are no longer used. Add another thing to match, or delete it." Scans skip it
and say so in the scan's warnings. Click **Edit…** to add something to match (page
text, a title, a header, a pattern or a certificate name), or **Delete**
to delete it. You can also turn it off with **Turn off**. **Turn on** is
refused until it has something to match.

If HOPS can't read a detector, the page says it couldn't load the
detectors, with **Retry**, rather than showing only some of them. A scan
then uses all of HOPS's built-in detectors, including any you switched off,
and its warnings say so. If a custom detector is broken, scans show a
warning instead of quietly skipping it.

Changes apply to the next scan or file check you start.

#### Discovery categories

Every result has a category, and **Add *n* to dashboard** puts the tiles in
one folder per category, named from it. HOPS has 16 built-in categories (AI,
Media, Network and so on), each with its own icon. To add your own, click
**Manage categories** at the top of **Settings › Discovery › Detectors**
(beside **Add detector**). It opens **Discovery categories**, which looks and
works exactly like **Manage categories** on Settings › Icons and on Settings ›
Backgrounds: your own categories, the add form, then the built-in ones. Each
change is saved straight away; close it with the **×** at its top right.
A detector category can have its own icon (optional). Its icon shows on the
category's row, on scan results and on the folder **Add *n* to dashboard**
makes; a category with no icon makes a folder with no icon. Detectors and
scan results share these Discovery categories; the icon and background
category lists are separate from them.

- **Add a category**: type its **Name** and press **Add category** (beside
  the name). A name must be new, ignoring capitals, and can't be a built-in
  category's name. It starts with no icon. **Edit category** then opens for
  the new category, so you can choose an **Icon** (click **Choose an icon**:
  search, **Browse**, or **Upload** your own, which goes in **Uploads**)
  and click **Save**, or click **Cancel** to leave it with no
  icon. **No icon** (beside **Icon**) in **Edit…** removes an icon.
- Each row says how many **detectors** and **scan results** (in your
  latest scan or file check) use it. Its buttons are **Edit…** and
  **Delete**.
- **Edit…** opens one dialog with its **Name** and **Icon**. Change either
  and click **Save**, or **Cancel** to leave it as it was.
- **Delete** asks first. If anything uses the category, choose where those
  detectors and scan results go (**Other** is offered
  first). HOPS moves them all at once, then deletes the category. While a
  scan or a file check is running, Delete is refused: delete the category
  when it finishes.
- **Built-in categories** can't be changed or deleted, but you can use them.

Your categories appear in every Category list: a detector's and each scan
result's. Each list has **Other** first, then the
rest A–Z. If something's category no longer exists (for example a detector
from a backup made on another HOPS), it shows as **Other** with a note saying
so. It isn't moved until you choose a category.

---

## Import and export

Export and import move dashboards between HOPS installs, or bring them in
from another dashboard app. They hold dashboards only. To save or move
your settings and all your icons and backgrounds as well, use
[Backups](#backups).
Neither holds the theme, which each browser keeps for itself, or your
password.

### Export

- **Export all**, at the top of **Settings › Dashboards**, saves every
  dashboard in one file.
- **Export** next to a dashboard on **Settings › Dashboards** saves just
  that one.
- **Export dashboards** in the top bar, while editing, opens **Export
  dashboards**, with **Export all** and **Export one dashboard**. It saves
  the same files. An export is always the **saved** version: with unsaved
  changes, the dialog says *Your unsaved changes aren't in the export. Save
  first to include them.*, with a **Save** button right there.

If an export fails, HOPS says why (*Couldn't export: …*), the same from
either place.

An export is a HOPS JSON file holding the dashboards with their tabs,
folders and tiles, and the icons and backgrounds of yours they use, with
their categories, so it can be imported into another HOPS. If a picture of
yours can't go in the file, the export still downloads and HOPS names each
one and says what to do. Settings, the theme and the
icons library are not included: they are in a backup (**Settings ›
Backups**). The theme is in neither: each browser keeps its own. An export is
not a backup.

An export holds any password or key you typed into a tile's address, and
isn't encrypted: keep it somewhere private.

Exporting waits until every dashboard has loaded (see [Switching
dashboards](#switching-dashboards)).

A very large setup (more than about 12,000 tiles in all, or bigger than
**Largest import file**) can't be imported back as one file, so that a small
machine such as a Pi Zero isn't run out of memory. The export still
downloads, and HOPS says so. To move a setup that big to another HOPS, use
[Backups](#backups): they move a setup of any size.

### Import

On **Settings › Dashboards**, click **Import**. The **Import dashboards**
dialog reads:

| Format | File | How it comes in |
|--------|------|-----------------|
| **HOPS export** (HOPS 3) | **Export all**, or a single-dashboard export | As it was. |
| **HOPS export** (HOPS 2) | An export from HOPS 2 | Converted: each group becomes a folder (see [What changes](#what-changes)). |
| **Homer** | Homer's `config.yml` | One dashboard; each Homer service group becomes a folder. Homer's message (with the subtitle as its first line) becomes a note at the top of the tab, in a *Message* folder, and the header links become tiles in a *Links* folder. |
| **Dashy** | Dashy's `conf.yml` | One dashboard; each section becomes a folder, and a tile that groups links (sub-items) becomes a folder of those links, after its section. The page description becomes a note in a *Subtitle* folder at the top of the tab, then the header links become tiles in a *Links* folder. |
| **Heimdall** | Heimdall's list of apps (Heimdall 2.5.4 or later: signed in to Heimdall, open `http://<your-heimdall>/api/item` and save the page as a `.json` file), or Heimdall's database, `app.sqlite` (any version: stop Heimdall and copy the file from its `www` folder, for example `/config/www/app.sqlite` in the Docker image) | A dashboard called *Heimdall*, laid out as Heimdall shows it: pinned apps with no tag in a *Home* folder, a folder for each tag (an app in several tags is in each), and apps that aren't pinned in a *Not pinned in Heimdall* folder, in Heimdall's order. Each app gets its built-in icon where HOPS has one. |

HOPS works out the format by itself.

1. Click **Select file** and choose one file. (Choosing more than one at
   once is refused, rather than quietly importing only the first.) The
   file shows by its name and size; **×** removes it, and **Choose another
   file** picks a different one.
2. HOPS reads the file at once and shows what it makes of it. **Nothing is
   imported yet.**
   - **What kind of file it is**: *A Homer file*, *A Dashy file*, *A
     Heimdall export*, *A Heimdall database (app.sqlite)* or *A HOPS
     export*. If HOPS can't import it, it says why instead, and **Import**
     stays off.
   - **What it will bring in**: the dashboards by name, how many tabs,
     folders and tiles (and notes), the header links that become a *Links*
     folder, and the icons: how many came across as Font Awesome, how many
     as they were, and how many tiles get the plain icon.
   - **What it will leave out**: one line for each kind of thing, the same
     lines the import lists when it finishes (a picture whose copy in the
     file is damaged is found only as it imports), those that need something
     from you first and those that need nothing last.
   - If HOPS couldn't make this reading (it couldn't be reached, say), it
     says so, and **Import** stays on: HOPS checks the file again as it
     imports.
3. **Auto-match icons** (ticked by default) finds icons from the tile names
   for tiles whose icon HOPS can't use.
4. Choose what happens to each dashboard:
   - One with the same name as a dashboard you have: **Replace** (yours is
     swapped for the one in the file), **Keep both** (the new one gets a
     number, like "Home (2)") or **Skip**. Replace keeps your dashboard's
     address, so links and bookmarks to it still work. Replace refuses, and
     says so, while that dashboard is being edited, here or in another
     browser (see
     [While a dashboard is being edited](#while-a-dashboard-is-being-edited)).
   - Any other: **Add** or **Skip**. So you can take just part of an
     **Export all** file. If its name or address is already taken (or its
     address is one of HOPS's own pages), the dialog says what it will be
     called and where, and why.

   If every dashboard is set to Skip, there is nothing to import, and the
   dialog says so.
5. Click **Import**. A summary says what was added, replaced, renamed and
   skipped.

Good to know:

- **Nothing is half-imported.** If any dashboard in the file is broken,
  nothing is imported, and HOPS says which dashboard and why.
- **A file HOPS can't read is named for what it is.** A cut-off or damaged
  file, an empty file, and an export from a newer HOPS each get their own
  message, saying what to do (export it again, or update HOPS). A file that
  isn't YAML or JSON at all names the line HOPS couldn't read; a file with
  PowerShell's `@'` and `'@` lines around it (from copying a sample out of
  a PowerShell script) says to delete those 2 lines; and a file HOPS can
  read that isn't a dashboard file says what HOPS looked for. A Homer, Dashy or
  Heimdall file with nothing in it to import (no services, sections or apps
  with tiles) says it is empty, and **Import** stays off.
- **A backup file is not imported here.** HOPS says it is a backup and
  points you to **Settings › Backups**, where you restore it.
- **Settings HOPS doesn't know.** If a HOPS file has settings this HOPS
  doesn't know (from a newer or changed version, say), they aren't kept.
  HOPS lists them for each dashboard before the import, as settings it won't
  keep, and again in the result: nothing you see changes.
- **Names and addresses.** A Homer or Dashy dashboard is named by the
  file's title, and its address is made from that name as a new
  dashboard's is: "Messy lab" comes in at `/messy-lab`. Kept where they are free. If the name or the
  address is already taken, by a dashboard you have or by another dashboard
  in the file, the new one gets the next free number on both: "Home" at
  `/home` becomes "Home (2)" at `/home-2`. The dialog says so before you
  import, and the result says so beside its name, with the reason:
  *"Home (2)" (at /home-2, because /home is already taken by your dashboard
  "Main"; its name has the same number)*. An address with a `/` in the
  middle, which HOPS can't open, comes in as one word, each `/` made `-`:
  `/home/media` becomes `/home-media` (then `/home-media-2` if that is
  taken), and the result says why. A HOPS 2 dashboard, which had no
  address of its own, comes in at the address it opened at in HOPS 2: `/`
  followed by its id.
- **What couldn't come across** is listed when the import finishes, so
  nothing is lost silently. Most lines start *Not brought in:* and name
  the tiles, folders or apps it is about. For example:
  - Font Awesome icons come across as the same icons: Font Awesome Free is
    built into HOPS, so they show with no internet. Old Font Awesome names
    are read as their new ones. A regular-style icon that Font Awesome Free
    has only in solid uses the solid one, and the result counts them. A Font
    Awesome Pro icon (or an unknown name) gets the plain icon and is named;
  - icons HOPS can't draw (emoji, an image on the old dashboard's own
    server) get the plain icon (or a matched one);
  - a Heimdall icon you uploaded to Heimdall (its file is beside the
    database, not in it), and an app HOPS has no built-in icon for;
  - tags (Homer and Dashy: HOPS has no tags; to keep a tag's tiles
    together, make a folder for each tag in edit mode), Homer's smart
    cards, Dashy's status check settings other than On or Off (each tile's
    status check is **On** or **Off** as Dashy had it, and **Off** where
    Dashy didn't say), a tile colour HOPS can't read, and Dashy's text
    colours (HOPS picks a tile's text colour itself, so it reads well on
    the tile's colour). A tile colour written as a code such as `#1e90ff`
    (Homer's *background*, Dashy's *backgroundColor*, Heimdall's colour)
    comes in as the tile's **Colour**; one written another way, such as a
    colour name, a gradient or a see-through colour, is listed. A Heimdall
    tag's colour, from Heimdall's database, comes in as its folder's
    **Colour** by the same rule, and one HOPS can't read is listed with the
    folder's name (a Heimdall export doesn't hold tag colours);
  - folder icons HOPS can't draw (those it can draw are brought in), and
    Dashy's section display settings other than *collapsed*;
  - the other dashboard's theme, colours, logo (a HOPS dashboard has no
    logo) and footer (to choose a HOPS theme in this browser, click **Theme
    settings** (the sun, moon or half-and-half button in the top bar), choose
    a **Theme preset**, and click **Save**), a header link to another page of the old dashboard, and
    a Homer message read from an address;
  - any other setting HOPS doesn't know, by its name in the file;
  - Dashy widgets are left out (a section with only widgets is not
    imported), and tiles that opened another way in Dashy open in a new
    tab;
  - Dashy pages kept in other files must be imported one by one;
  - Heimdall "enhanced app" settings (which can hold API keys) are never
    imported;
  - a password or key in a tile's or picture's address. HOPS takes out the
    login part (`name:password@`) and any setting after "?" that holds a
    key, token or password (such as `?apikey=` or `?X-Plex-Token=`), and
    keeps the rest of the address. The result names each tile, so you can
    put the key back by hand if an app needs it. HOPS can't spot a key
    written into the address's path itself (such as
    `/api/webhook/<key>`): check those addresses yourself;
  - HOPS 2 settings with no HOPS 3 equivalent (see [What
    changes](#what-changes)).
  - an icon or background at a web address on another site that HOPS
    couldn't copy in. HOPS tries once to copy each one into HOPS as the
    file comes in; one it can't is removed, said with why, and listed on
    **Settings › Database › Removed pictures** (see [Pictures HOPS
    removed](#pictures-hops-removed)).
- **The result.** When the import finishes, HOPS says *Imported*, what kind
  of file it was and what it did with each dashboard (*From a HOPS 3.2 export:
  added 1 dashboard, "Garage"; skipped 1 dashboard, "Home".*), then lists the
  rest in up to 3 groups: *Check these* (what didn't come across, such as
  a picture it couldn't add, each on its own line saying which tiles, folders,
  tabs or dashboards used it, what they show now and what to do),
  *You may want to look at* (what changed with nothing lost, such as a tile
  whose size became Medium or a folder made bigger) and *Nothing to
  do* (settings HOPS doesn't know, which it doesn't keep, HOPS 2 settings that
  change nothing you see, and a picture in the file that couldn't be added
  but that nothing you imported shows). If only part of a file could be
  imported, the result is shown in amber and says *Imported, but not everything
  succeeded*.
- **Status checks.** Tiles imported from Homer and Heimdall arrive with
  status checks **Off**. A Dashy tile's status check is **On** or **Off**
  as Dashy had it, and **Off** where Dashy didn't say. HOPS 2 tiles that had checks ticked are
  **On**, the rest **Off** (see [Blocked status
  checks](#blocked-status-checks)). A HOPS 3 export keeps its own settings.
- **Size.** Files up to 50 MB are accepted by default (**Settings › Global
  settings › Uploads › Largest import file**). Very deeply nested files, or
  files with an enormous number of entries, are refused with a reason.
  Tile and folder descriptions longer than 2,000 characters are refused,
  and the message names the tile or folder.

Import is **not** the way to upgrade from HOPS 2: see [Upgrading from HOPS
2](#upgrading-from-hops-2).

---

## Backups

A backup holds your dashboards, tabs, folders and tiles, your icons and
backgrounds and their categories, Discovery and its categories, and every
Global setting. It never holds the admin password, who is signed in, or the
theme (each browser keeps its own).

![Settings](docs/screenshots/settings.png)

### When HOPS makes one

HOPS takes a backup:

- when it starts (not after **Restart HOPS**, which changes no data);
- the first time a new version starts on your data (for example, when you go
  from 3.1.0 to 3.2.0), before it changes anything. This one is pinned and
  named *Before the upgrade to 3.2.0* (with the number of the version you
  upgraded to), and it takes the place of that start's usual backup;
- before each change is saved (a save, an import, a delete);
- before a restore;
- before a factory reset;
- and when you click **Create backup**.

A save goes ahead even if its backup fails, and the warning says so. An
upgrade, a restore and a factory reset **don't**: if their backup fails,
nothing is changed. After a failed upgrade backup, HOPS doesn't open your
dashboards until the cause is put right, and tries again each time it starts:
see [HOPS isn't available right now](DEPLOY.md#hops-isnt-available-right-now).

Each backup is checked as soon as it is made (that the file opens, passes
SQLite's quick check, and has the tables HOPS needs). One that fails is not
kept, and the usual backup-failed notice says so. Backups are stored
compressed, so each takes about a sixth of the room. Backups made by HOPS
3.1 and older keep their own form, and HOPS lists, restores, downloads
and checks them in the same way. The upgrade to 3.2 removes the old admin
password and sign-ins from each of them and changes nothing else in them
(see [Password and sessions](#password-and-sessions)). When HOPS
is updated, it notes, for each one that has a record of its pictures (3.1
kept one), which version of each icon and background it used, so restoring
it brings those back; for one without, the list of what the update changed
says so. One it can't read is listed as damaged (it can't be restored), and
that list says so too.

### Settings › Backups

The page starts with what a backup holds, when HOPS takes one, what
the down-arrow button (**Download**) gives, the rule it keeps backups by, and what **Add a backup from
a file** does. Then each backup has its own row: when it was made, what made
it (*When HOPS started*, *Before a change*, *You made it*, *Added from a file*,
*Before a restore*, *Before a factory reset*, *Before the upgrade to* and the
release number; ones made by
3.0 or 3.1 read *Before an upgrade*), and
its size. On the right are **Download** (the down-arrow button), **Restore** (the circular-arrow button),
**Delete** (the bin button) and the pin; each shows only its icon, and its name when you hold the
pointer over it.

- **Create backup**: make one now.
- The down-arrow button (**Download**) gives one file with the backup and the icons and backgrounds
  you added that it uses (the built-in ones are part of HOPS), named with
  the time the backup was made, to the second, as its row shows it
  (`hops-backup-2026-12-05-062311.zip` beside *5 Dec 2026, 06:23:11*). It holds any
  password or key you typed into a tile's address, and isn't encrypted: keep
  it somewhere private, away from the HOPS computer.
- **The pin**: a pinned backup says **Pinned** beside its time, and its pin
  button is filled in (pressed). It is kept until you delete it, and doesn't
  count towards **Number of backups kept**. Click the pin to pin or unpin a
  backup. Backups you make or add from a file, and the safety
  backups before an upgrade, a restore or a factory reset, start pinned; the
  automatic ones (when HOPS starts, before a change) start unpinned. An
  unpinned backup of any kind takes its turn with the others (see
  [Retention](#retention)).
- **Add a backup from a file**: a `.zip` downloaded from HOPS, or a backup
  file from HOPS's `backups` folder (`.db.gz`, or an older plain `.db`; both
  accepted with a warning that they hold no pictures). It is checked and
  added to the list, pinned; nothing is restored until you click the
  circular-arrow button (**Restore**) on its row. A file holding the same data as a backup already in the list,
  whatever its name, isn't added again: HOPS says there is nothing to do, and which one
  in the list it is (for example *the one from 5 Dec 2026, 06:23:11 (You made it)*). Backups the same thing made in the
  same second say which they are, the oldest first (*1 of 2 made in that second*). Files bigger than **Largest backup you can upload** (500 MB by
  default) are refused, and so is a `.db.gz` that unpacks to more than that; that is the one size limit, and a
  picture inside a backup is never refused for its size. A `.zip` with a picture missing from inside it, or
  something in it that isn't a whole picture, is added without that picture, and says so (for example *1 picture
  it uses was missing or damaged in the file, so HOPS kept the backup without it.*): if you restore it, a tile
  that used that picture shows HOPS's plain icon, anything else that used it as its icon has no icon, and where it was
  the background, what's behind it shows. The restore's report names each one. A `.zip` whose data is missing or damaged, or that can't be unpacked, is refused and nothing is added:
  use an undamaged copy, for example download it again from the HOPS it came from. A backup with a password in it (from
  HOPS 3.1 or older) is accepted, and its password is dropped.
- **Restore** opens a dialog. A backup never holds the admin password, so it
  asks for the password to sign in with afterwards, twice (8 to 72
  characters, fewer if it has accents or emoji); **Restore** stays dimmed until both match. Its *Also
  affected* line says who else is signed in and what is being edited. HOPS
  takes a safety backup of the current data (if that fails, nothing is
  restored), then restarts to apply the restore, with the new password from
  its first moment. Restoring a backup made by HOPS 3.1 or older works the
  same way: the password it holds is never used. While any dashboard is being
  edited, here or in another browser, Restore refuses and says so (see [While
  a dashboard is being edited](#while-a-dashboard-is-being-edited)). Changes
  made in the next few seconds won't be included. While HOPS restarts, the
  page says **Restoring…**; for a backup an older HOPS made, it also says
  that HOPS converts it first and fetches any pictures it used from other
  addresses, which can take a few minutes. The page waits as long as HOPS
  says it is updating, and says so with how long so far (for example
  "HOPS is updating (3 minutes so far)."), and up to 5 minutes with no
  answer from HOPS. A
  browser that opens HOPS meanwhile sees **HOPS is updating**, which reloads
  by itself until HOPS is ready. A restore signs everyone out: once HOPS is
  back, the page asks you to sign in (with the new password), then opens
  **Settings › Backups** again with the restored backups. HOPS stays at the
  address it has now: **Port HOPS answers on** and **Listen on** (**Settings ›
  Global settings › Server**) don't change, whatever the backup held. If the
  page doesn't see HOPS come back and can't reach it, it says so: wait a
  minute, then reload the page. If HOPS doesn't
  restart within a minute, the page says "HOPS didn't restart, so the restore
  is still waiting." and shows the waiting restore under **Restart HOPS**
  near the top of the page, with **Restart HOPS** (which restarts HOPS and finishes the restore; it
  isn't offered while a dashboard is being edited, and changes made since you
  clicked Restore aren't included) and **Cancel the restore**. Under them,
  **Other ways to restart HOPS** lists the commands for your install.
  Everything you made goes back to the backup's: dashboards, settings (but
  not the port and **Listen on**, above), and
  the icons and backgrounds the backup holds, with their categories. Icons
  and backgrounds you added after that backup was made stay on **Settings ›
  Icons** and **Settings › Backgrounds**, in their categories (where the
  backup has a category of the same name, capitals aside, they go into that
  one); the restored dashboards just don't use them. One you deleted after the backup comes
  back. Until then its address answers "not found", although HOPS keeps its
  file while a backup uses it. The list of backups and their pins stay as
  they are now. A backup made by HOPS 3.1 or older is converted to the form
  HOPS uses now as it is restored, the way an update converts your data. It
  doesn't hold the backgrounds list, so **Settings › Backgrounds** keeps
  today's list, and any background its dashboards use that isn't in it is
  added in the **Uploads** category. On
  its first start after a restore, HOPS tries once to copy into HOPS any
  icon or background in the restored data that is at a web address on
  another site, and removes the ones it can't (see [Pictures HOPS
  removed](#pictures-hops-removed)). Once HOPS is back, one notice at the top of
  every Settings page says what the restore did, for example *HOPS restored a
  backup (…): 2 things to look at.*, or *nothing for you to do*. Click **Show
  the report** in it to see each thing, under *You may want to look at* and
  *Nothing to do*: for a backup an older HOPS made, each change converting it
  made; each icon or background whose picture was in neither the backup nor
  HOPS's data folder, which is removed from **Settings › Icons** or
  **Settings › Backgrounds**, and each tile, folder, tab or dashboard that used
  it, by dashboard, tab, folder and tile name, naming which of your icons or
  backgrounds it used and what it shows now (HOPS's plain icon on a tile, no
  icon on a folder or tab, or what's behind it for a background), with the
  clicks to choose another, in the same words as an upgrade's report (one nothing used is under *Nothing to do*); anything of today's HOPS couldn't
  carry over; and any damage the data had before the restore. Only this
  restore's report is shown: an upgrade's report the backup holds isn't. **Download** saves the same report as a
  text file, and HOPS also writes it to the `reports` folder of its data
  folder (**About HOPS** shows where that is), named like
  `hops-restore-report-2026-12-08_10-15-00Z.txt`; the notice
  names the file, or says HOPS couldn't save it there (the report on screen is
  whole either way). Backups don't hold these report files. If HOPS couldn't
  read its list of backups from the data it had, the report says so, and the
  backup files are listed at the bottom as files that aren't in the list (see
  below). If the restore
  can't be put in place when HOPS starts, HOPS goes on with the data it had;
  a notice says so, and **Settings › Backups** says *Couldn't restore the
  backup from* (its time) *when HOPS restarted*, why and what to do;
  **Settings › Logs** has the technical reason, until HOPS next restarts. The backup's unpacked copy is listed with the damaged
  copies as **Restore that failed kept from** (its time), with the down-arrow button (**Download**)
  and the bin button (**Delete**); the next restore that fails replaces it.
- **Clean up now** shows only when it would delete something: the unpinned
  backups older than your newest **Number of backups kept** (see
  [Retention](#retention)), for example after you lower the number. It shows
  exactly what it would delete first, and how many pictures you deleted go
  with them. (Clean-up also runs by itself after every backup and once a
  day.) While HOPS's database is damaged, nothing is cleaned up (see
  [Checking the database](#checking-the-database)).
- **A damaged backup** (found by **Check database**, see [Checking the
  database](#checking-the-database)) says *This backup is damaged and can't
  be restored.* on its row. Its **Restore** and **Download** are dimmed; HOPS
  never deletes it by itself, and it doesn't count towards the number.
  Delete it when you no longer want it.

When you delete an icon or a background that a backup uses, HOPS keeps its
file, so restoring that backup brings it back. The file goes once no backup
uses it; **Clean up now** says how many such pictures go with the backups it
deletes. Pictures in HOPS's folder that no dashboard or backup uses are
counted with **Delete leftover pictures**, which first says how many it would
delete and their size in all, then deletes them in one go and says any it
couldn't, and why. While the folder holds a backup file that isn't in the
list (below), they can't be deleted yet, as that backup may need them: the
line says so, and what to do first.

Nothing in the `backups` folder is hidden. A backup file there that isn't in
HOPS's list of backups (one you copied in by hand, say) is listed below the
backups by its file name, with the down-arrow button (**Download**) and the bin button (**Delete**): HOPS can't
restore it as it is and never deletes it by itself. To use it, click the down-arrow
button (**Download**) on its row, then add the file with **Add a backup from a file**: HOPS adds it with the icons and
backgrounds it uses that are still in HOPS's folder. The file you downloaded it from stays below
the list until you delete it. A backup whose file isn't in the folder stays
in the list and says so; its **Restore**, **Download** and pin are dimmed.
If you moved the file, put it back and reload the page; if it is gone for
good, the bin button (**Delete**) on its row takes it off the list. If the whole `backups` folder is
missing (say the disk it is on isn't connected), a notice at the top of the
page says so. A backup added from a file shows the time it was made, and
when you added it; if HOPS can't tell when it was made, its row says so,
and the clean-up counts it as the oldest.

At the end of the page, **Old files HOPS no longer uses** lists the files an
older HOPS kept in its data folder (its old icons and backgrounds folders,
for example) and any temporary copy HOPS couldn't remove, each with its
name, the folder it is in, its size and the bin button (**Delete**). HOPS no
longer uses them and never deletes them by itself. Most only take disk
space, but an old icon or background HOPS has no copy of its own (the upgrade kept it
because HOPS's copy was missing or damaged, or the file had changed) is
marked *may be the only copy*. To keep one, click the down-arrow button
(**Download**) on its row, then add the downloaded file on Settings › Icons
with **Upload icons** (or Settings › Backgrounds with **Upload
backgrounds**). Where HOPS still knows the picture's name, its row shows it
beside the file's name, *Router (3fa9c0e1….png)*, and the download is named
after it, *Router.png*, so the upload names it as before. Where HOPS doesn't,
its row says so: the download keeps the file's own name, so after uploading
it, rename it with its **Edit…**. Its **Delete** question says the same. A picture only an
older backup used is marked *only an older backup used this* and has no
**Download**: a restore never uses that file, so deleting it changes
nothing. A link in an old folder is listed as a link, and its **Delete**
removes only the link. An old folder that is a link HOPS can't follow is
listed without **Delete**; its row says why and what to do, then reload the
page. **Delete** asks first, then removes that one file (or empty folder).
When a line of an upgrade's or a restore's report says a file was left in
place, this is where it is. If the list can't be read, the page says so,
with **Retry**; if a file can't be deleted, the page says
which, where, why and what to do. The heading shows only when there is
something to list.

If a backup ever fails, HOPS shows a warning in Settings until one
succeeds.

**HOPS's own temporary files.** While HOPS makes a backup, takes an upload
or a download, adds a picture or applies a restore, it writes temporary
files of its own in its backups folder, its pictures folder or its data
folder, and removes them when it is done. One left behind (because HOPS
stopped partway, say) is removed the next time HOPS starts; nothing else in
those folders is touched. If HOPS can't remove one, a notice and **Settings ›
Backups** say which folder it is in and what left it. It takes room but
changes nothing, and HOPS tries again at the next start; if the notice stays,
check that HOPS can use its data folder (**About HOPS** shows where it is).

Each backup's file name in HOPS's own backups folder carries the time it was
made, in UTC, with a *Z* after it: `hops-backup-2026-11-25_04-20-57Z_startup.db.gz`.
A file you download from HOPS is named in the HOPS time zone instead, as
the screen shows it. Backups made by
HOPS 3.1 and older have names without the *Z*, in the clock of the
computer HOPS ran on then, and end in `.db`. HOPS still lists, restores and
cleans up those in the same way, and nothing in them is lost: the date the
Backups list shows comes from the file itself, in the HOPS time zone.

### Checking the database

> HOPS's database is HOPS's own. Don't change it with other tools (such as DB Browser for SQLite or the sqlite3 command): it can break your setup in ways HOPS can't always repair.

Every change goes through HOPS itself (the dashboards, Settings and the
other pages), which checks it before it is saved. To keep a copy, use
**Settings › Backups**; to put one back, **Restore** it there.

HOPS checks its own database when it starts and before every backup, in
3 ways: that the file itself can be read, that its records still point
at each other, and that your saved dashboards pass the same checks a save
does. The check has its own page, **Settings › Database** (in the Settings
menu, under **Backups**). **Check database** there, beside the line that
says when it last checked, runs the full check now, which reads every page
of the file and checks every backup file too. The line beside it says when the last check ran and which
kind it was (when HOPS started, before a backup, after a save, or Check
database), and when the last full check ran. After a save that fixes a
problem, HOPS checks again at once, so its notice goes. A check never
changes or deletes anything: what to do about each thing it finds is a
button you click yourself, on the page it names.

What you may see:

- **No problems found**, with the date and time of the check.
- **Things worth knowing**, in an information card: *Settings › Backups
  lists things for you to look at*, for example a backup that has no file
  (so it can't be restored), a file in the backups folder that isn't in the
  list, a copy of the database HOPS set aside, or old files HOPS no longer
  uses (and how many of them may be the only copy of one of your pictures).
  None of them is a problem with your database. Each is listed on
  **Settings › Backups** with what to do, and HOPS never deletes them by
  itself.
- **A list of problems** in your saved dashboards, each with where it is
  (dashboard › tab › folder › tile, by name), what it does and what to do.
  For example: a tile or folder that overlaps another, or a folder smaller
  than its contents need (until it is put right, HOPS can't save a change
  to that dashboard; the line says the change to make); an icon or
  background that is no longer in HOPS (choose another); a link tile with no
  address (give it one with **Edit…**, or delete it); or a picture whose
  file has gone from HOPS's data folder. A problem that only a restore can
  put right says which backup to restore. A tile has **Locate** and
  **Edit…**; a dashboard, tab or folder has **Locate**. A few need nothing
  from you, and say so: a size HOPS has stored for a folder or a note
  inside a folder, which HOPS doesn't use and the next save removes, or a
  temporary file HOPS left in its pictures folder when it stopped while
  adding a picture, which it removes the next time it starts. Picture files
  that nothing uses (HOPS couldn't delete them when they stopped being used)
  are deleted with **Delete leftover pictures** on **Settings › Backups**. An
  amber notice in Settings says how many problems there are and when HOPS
  found them (*HOPS found 2 problems in your saved data on 9 Dec 2026, 10:15.
  HOPS changed nothing and keeps making backups.*), with where to see them.
  When HOPS finds them as it starts after an update or a restore, they are
  a line of that report instead.
- **A backup is damaged**, in a warning card: *HOPS's database is sound, but
  1 backup is damaged and can't be restored*. It is marked in the list on
  **Settings › Backups**: delete it there. HOPS never deletes a damaged
  backup by itself.
- **A red notice: HOPS's database is damaged.** HOPS keeps running, but it
  makes no new backups and deletes no old ones, so a damaged copy never
  pushes out a sound one. Restore a recent backup: on **Settings › Backups**,
  pick one from before the time the notice gives, and click the circular-arrow
  button (**Restore**) on its row. The
  notice links to **Settings › Backups** and **Settings › Database**. In place of the
  safety backup, HOPS keeps a copy of the damaged database in its data
  folder. It is listed on **Settings › Backups** as *Damaged copy kept from*
  the time it was made, with the down-arrow button (**Download**) and the bin button (**Delete**, which asks first).
  HOPS never deletes it by itself. Its download leaves out its sign-in
  records and secret keys, as every backup does, when the damage allows; when
  it doesn't, HOPS says so first, because that copy still holds them: keep it
  to yourself. After a factory reset over a damaged database, HOPS also makes
  new secret keys and signs everyone out, so the ones in the copy no longer
  work. The page says so as soon as the reset is done; sign in again. A HOPS
  helper's update command copied before then no longer works: get a new one
  on **Settings › HOPS helpers** (**Manage › Update the helper** on that
  computer's row; paired helpers keep working). If HOPS couldn't make new
  keys, the page says so, and so does a notice at the top of Settings: the
  copy then still holds keys that work, which would let anyone who has it
  download the HOPS helper from this HOPS without signing in, so don't share
  it. SQLite's own
  report of the damage is in **Settings › Logs**, until HOPS next restarts.
- **HOPS couldn't check its database**, with why (for example it was busy,
  or the check took too long). That is never "no problems": click **Check
  database** to try again. Backups and their clean-up go on as always. When
  it was the file itself that couldn't be checked, each backup made meanwhile
  says, on its row in **Settings › Backups** (and **Create backup** in its
  message), that it was made while HOPS couldn't check its database, so it
  may hold the same damage; a download keeps that note, an upload brings it
  back, and **Restore** asks with it said (HOPS checks a backup before
  restoring it and refuses one that is damaged). When only part of your
  saved data couldn't be checked, the file was checked and is sound.

Under the result, always, **What was checked** says which check it was
(full or quick), when it ran and how long it took, then one line for each
part, with its own result: the database file (its size, and whether the
whole file was read or only a quick check of it), HOPS's tables, the links
between records, and your saved data (how many dashboards, tabs, folders
and tiles it checked, how many of the tiles are notes, and how many
different icons and pictures they show). That line also says, when there
are any, the files in HOPS's pictures folder that HOPS didn't make (HOPS
doesn't use them and leaves them where they are: nothing to do), and the
detectors you kept of a built-in this release of HOPS doesn't have (your
changed copy still applies to scans: if you no longer want it, click
**Delete** on its row on **Settings › Discovery › Detectors**; one you
switched off does nothing). After **Check database** a fifth
line, **Backups**, says how many backup files it checked and how many are
damaged (for example *23 checked, 1 damaged: it is marked in the list on
Settings › Backups*). A part that couldn't run says why, and one that wasn't
run because the file is damaged says so.

While a check runs, a bar shows which part it is on (for example
*Checking your saved data (part 4 of 5)…*), and **Check database** shows
that it is busy; clicking it again starts no second check.

### Pictures HOPS removed

HOPS shows only its own copy of a picture. When older data arrives (the
first start after an update or a restore, or an import), HOPS tries once
to copy each icon or background at a web address on another site into
HOPS, and never again by itself. The ones it couldn't copy are removed and
listed on **Settings › Database › Removed pictures** (in the Settings menu,
under **Database**).

- **After an update or a restore**, its report names each picture HOPS
  couldn't keep and each place that used it, and says that the picture's
  old address is on **Removed pictures**. A picture it copied in has its
  own line saying HOPS now keeps its own copy.
- **After an import**, its result says so straight away. The next time you
  sign in, wherever you are, a short message says so, with **Open the
  list**. In Settings, a notice says how many were copied in (and where
  they went) and how many were removed, with a link straight to that page;
  dismiss it once read. When the import only copied pictures in and removed
  none, the notice says so (with links to **Settings › Icons** or
  **Settings › Backgrounds**, where the copies are) and nothing is added to
  the list.

If HOPS can't finish (for example, the disk is full), it changes nothing and
a notice says so, and what, if anything, it couldn't undo. It tries once
more at the next start, and after that never fetches them again by itself:
the ones it still couldn't copy are removed and listed here. A list HOPS can't read is shown as damaged, with **Delete**; the others
are shown as usual.

The page has one list for each time it happened, newest first: when, and
what brought it (*When HOPS was updated*, *When a backup was restored*, *When
"home.json" was imported*). Each
picture shows its old address (any password or key in it is left out), why
it was removed, and where it was used (dashboard › tab › folder › tile, a
background, an icon category or a detector). A place that is still there is
named as it is now, with **Locate** (and **Edit…** for a tile or a
background); a place deleted since is named as it was then, with nothing to
locate. The reasons are
plain: *The site said this picture isn't there*, *Couldn't reach the site*,
*That address isn't a picture*, *It is bigger than the largest … allowed*,
or *Ran out of time*.

- **Download text** and **Download CSV** save every list as a file
  (`hops-removed-pictures-<date>.txt` or `.csv`), with each time in UTC.
- **Delete** on a list asks first, then deletes that list (it changes
  nothing else). HOPS never deletes one by itself, and a newer list never
  replaces an older one.
- To use a picture again, copy it in with **From address** on
  **Settings › Icons** or **Settings › Backgrounds**, then choose it.

### Retention

HOPS keeps every backup you pin, plus your newest **Number of backups
kept** others. The number is in **Settings › Global settings › Backups**
(the Backups page links to it):

| Setting | Default | Range | What it does |
|---------|---------|-------|--------------|
| **Number of backups kept** | 100 backups | 3–1,000 | How many backups that aren't pinned HOPS keeps. |

- A pinned backup is never deleted by HOPS and doesn't count towards the
  number, however many you pin.
- Every backup that isn't pinned counts, whatever made it: one you unpin
  takes its turn with the automatic ones.
- A new backup is always made: the number never stops one.
- After each backup (and in the daily clean-up, and when you click **Clean
  up now**), HOPS deletes the unpinned backups older than the newest ones it
  keeps.
- A damaged backup doesn't count and is never deleted by HOPS.
- While HOPS's database is damaged, no backup is deleted at all (see
  [Checking the database](#checking-the-database)).

The Backups page says it in one sentence with your number, for example:
"HOPS keeps every backup you pin, plus your newest 100 others."

If HOPS can't use the saved number, it uses 100, and both the Backups page and a
notice say so in the same words (*HOPS can't use the saved value of "Number of
backups kept", so it uses its default, 100.*). Choose a number again in
**Settings › Global settings › Backups** and click **Save**.

**Upgrading from HOPS 3.0 or 3.1.** Those had 3 backup settings
(*Always keep the newest*, *Also keep every backup newer than* and *Never
keep more than*), which only counted automatic backups. HOPS now keeps what
your old install actually kept: **Number of backups kept** is your *Always
keep the newest* (10 unless you changed it), no more than your *Never keep
more than*. HOPS 3.2 doesn't keep backups by age, so if *Also keep every
backup newer than* was on, older backups beyond that number will be deleted;
pin any you want to keep. (Backups you pin don't count towards the number.)
The upgrade's report (in its notice, under **Show
the report**) says the 3 became one, the number, and that keeping by age
has gone when it was on. That first clean-up
waits a day after the upgrade, so you can raise the number, pin backups, or
download them, first. Until then the list says until when the first clean-up
waits and how many of the oldest backups that aren't pinned it would delete
as things are now (each backup made before then can add one more), and the
Backups page says the first clean-up is waiting, and until when. **Clean up
now** works at any time. If HOPS couldn't read your old *Always keep the
newest*, it uses the old default, 10, and the list says so.

A save never waits long for a backup: if another backup is still running
after about 10 seconds, the save goes ahead without its own backup, and its
message and a notice say so. The next save makes one.

---

## Settings

The **gear** in the top bar opens Settings. Signed out, any Settings page
asks for the password first. Settings needs a window at least 720 px
wide: in a narrower one it says *To edit or open Settings, make this window
at least 720 px wide.*, and on a phone *Settings needs a bigger screen* (see
[Phones, tablets and touch](#phones-tablets-and-touch)).

| Section | Address |
|---------|---------|
| **Dashboards** (with **Add to HOPS bookmark**, **Dead links**, **Duplicates**, **Blocked status checks**) | `/settings/dashboards` |
| **Icons** | `/settings/icons` |
| **Backgrounds** | `/settings/backgrounds` |
| **Global settings** | `/settings/global` |
| **Discovery** (with **Discovery**, **Sites from a file**, **Detectors**, **Diagnostics**) | `/settings/discovery` |
| **HOPS helpers** | `/settings/helpers` |
| **Backups** | `/settings/backups` |
| **Database** | `/settings/database` |
| **Logs** | `/settings/logs` |
| **Password** | `/settings/password` |
| **Factory reset** | `/settings/reset` |

Notices (for example after an upgrade, or a failed backup) appear at the
top of Settings until you deal with them.

**Changed in another browser tab?** You don't need to reload. When you come
back to a HOPS tab, it picks up settings saved in another tab or browser
meanwhile (for example the **Date and time style**). On **Global settings**,
anything you have typed and not saved yet is kept, and a line says *These
settings were changed in another tab. Reload to see them.*, with **Reload
settings**. If HOPS can't be asked at that moment, nothing is changed: a
message says so, and a note at the top of the page stays until the settings
are read again. Reload the page (F5) to update them.

**Dashboards**: see [Managing dashboards](#managing-dashboards), [Add to
HOPS bookmark](#add-to-hops-bookmark), [Dead links and
duplicates](#dead-links-and-duplicates) and [Blocked status
checks](#blocked-status-checks).

**Icons**: see [Icons](#icons).

**Discovery**: see [Network Discovery](#network-discovery).

**HOPS helpers**: see [SSH script tiles](#ssh-script-tiles).

**Backups**: see [Backups](#backups).

**Password**: see [Password and sessions](#password-and-sessions).

### Global settings

Every server setting, on one page, in groups. The settings sidebar (or the
chips in a narrow window) jumps to each group. A setting saved in another
browser shows here when you come back to this browser tab. Each setting shows its default and
its allowed range, with units. Most apply as soon as you save; the few
marked **Applies after restart** apply the next time HOPS starts. A few
settings are only what each dashboard starts from; their description says
*A dashboard can choose differently in its settings.*

Each setting has its description on the left, then the control, then
**Reset to default**, **Discard** and **Save** beside it. To change one:
type the new value, click **Save**. **Discard** drops an unsaved change.
An invalid value is refused with a reason and the saved value stays as it
was. A setting you can't change for now is dimmed, its
name says why (for example *Port — only used while sending is On*), and a
note on its row says what to do.

Every setting says its default in a tag beside its name. A setting you
have never changed says **Default (…)**, for example
*Default (100 backups)*: nothing is saved for it, so HOPS uses its own
default, and if a later HOPS has a better default you get it. Once you
change it or save a value, even the same number as the default, the tag
says **Changed (default …)**, for example *Changed (default 100 backups)*:
a saved value is yours and stays as you saved it. To go back, click
**Reset to default** (the default shows in the row, not saved yet), then
**Save**: the setting is no longer saved at all and says **Default (…)**
again. The small print under the description gives only the range the
setting can be set to.

**Restart HOPS.** Near the top of the page, **Restart HOPS** lists
every saved setting HOPS isn't using yet (it asks HOPS, so it is still
right after you reload the page), and each such row says what HOPS still
uses until then. Click **Restart HOPS**, then **Restart HOPS** again in the
question (its last line, *Also affected*, says who else is signed in, any
dashboard being edited whose unsaved changes would be lost, any script that is
running, and that anyone viewing a dashboard sees it reload): HOPS stops and starts again in a few
seconds, and the page says when it is back. While HOPS finishes a step as it
starts (such as applying a waiting restore), the page says "HOPS is updating"
and for how long so far, and waits until it is done. A restart from this button takes no start-up backup (it
changes no data), so it never pushes older automatic backups out. If you changed the port, the page gives you the new
address instead. **Other ways to restart HOPS** under the button lists the
commands for the system HOPS runs on. It names the service HOPS really runs
as (for example `sudo systemctl restart hops` for an install.sh install);
when HOPS can't tell, it shows `<service name>` and how to find it.

| Group | Setting | Default | Notes |
|-------|---------|---------|-------|
| **Server** | **Port HOPS answers on** | 8080 | **Applies after restart.** See [Changing the port](#changing-the-port). |
| | **Listen on** | Every network connection | Or **This computer only**, for a reverse proxy on the same machine. **Applies after restart.** See [Listen on](#listen-on). |
| | **How much HOPS writes to its log** | Normal | Everything, Normal, Warnings and errors, Errors only. Choose **Everything** for a while when tracking down a problem (it writes much more). |
| **Sign-in & security** | **Stay signed in for** | 365 days | Hours or days. A change applies the next time you sign in. |
| | **Sign out when unused for** | Off | A tick box; tick it, then set hours or days. Only things you do count, such as saving; viewing pages and status dots don't. |
| | **Failed sign-ins allowed per minute** | 20 sign-ins | Wrong passwords only, per device. Behind a reverse proxy, add it under **Trusted proxy addresses**, or every device shares one allowance. |
| | **Trusted proxy addresses** | none | The address of a reverse proxy in front of HOPS, e.g. `192.168.1.5/32`. **Applies after restart.** See [Reverse Proxy](DEPLOY.md#reverse-proxy). |
| | **Other names for HOPS** | none | Names you open HOPS by besides its addresses, `localhost` and its computer's name, e.g. `hops.example.lan`. Applies at once. See [Other names for HOPS](#other-names-for-hops). |
| **Look & motion** | **Animations** | On | Off, On, Always. See [Animations](#animations). |
| | **Moving folder backgrounds** | On | A dashboard can choose differently in its settings. See [Folder backgrounds](#folder-backgrounds). |
| | **Show the edit and Settings buttons to visitors** | On | Off hides the pencil and the gear from people who aren't signed in. See [Hiding the buttons from visitors](#addresses-and-signing-in). |
| | **Keep the tabs and Recently used at the top while scrolling** | On | On a short screen (a phone, or a window under about 700 px tall) only the tabs stay; Recently used scrolls away to leave room for your tiles. Off: both scroll away with the page. See [Tabs](#tabs). |
| | **Date and time style** | 18 Nov 2026, 14:02 | Or 18/11/2026 14:02, 2026-11-18 14:02, or Nov 18, 2026, 2:02 PM (each choice shows the time now). Every date and time in HOPS follows it, for everyone, in the HOPS time zone. See [Dates and times](#dates-and-times). |
| **Time zone** | **Time zone** | The time zone of the computer HOPS runs on (UTC if it can't be read) | Click your time zone on the map under the row (or its hour along the bottom; in a narrow window, choose it in the drop-down there), set **Change the clock for summer time** under the map if it is offered, then click **Save**. Every date and time HOPS shows is in it, for everyone. See [Dates and times](#dates-and-times). |
| **Uploads** | **Largest background** | 25 MB | Up to 100 MB. Backgrounds inside an import or a backup aren't limited by this. |
| | **Largest icon** | 2 MB | Up to 10 MB. Icons inside an import or a backup aren't limited by this. |
| | **Largest import file** | 50 MB | Up to 200 MB. Also the largest file **Sites from a file** reads (Settings › Discovery › Sites from a file). |
| | **Largest backup you can upload** | 500 MB | Up to 1,024 MB. Backups with icons and backgrounds are often over 50 MB; if one of yours is refused as too big, raise this. |
| **Editing** | **Leave edit mode after** | 15 minutes | A tick box; untick it to stay in edit mode until you leave it. Unsaved changes are never thrown away: HOPS asks whether to save them, discard them or keep editing. A dashboard can choose differently in its settings. |
| **Status checks** | **Check whether tiles are up** | On | Off: nothing is checked, whatever the dashboards, tabs, folders and tiles say. |
| | **Check every** | 5 minutes | A tile that keeps failing is checked less often, but never waits more than an hour between checks (or this long, if longer). A dashboard can choose differently in its settings. |
| | **Wait for an answer for** | 10 seconds | A dashboard can choose differently in its settings, and a tile can set its own wait when you edit it. |
| | **Treat a link as dead after** | 7 days | Hours or days. See [Dead links](#dead-links). |
| **Discovery** | **Devices scanned at once** | 128 devices | 64–256 suits most home networks. |
| | **Time per port** | 1 second | How long a scan waits for each service on each device. |
| | **Longest scan** | 30 minutes | |
| **Backups** | **Number of backups kept** | 100 backups | See [Retention](#retention). |
| **Advanced** (collapsed: click **Show the 4 advanced settings**) | **Wait for a browser to start sending** | 10 seconds | **Applies after restart.** You shouldn't need to change these 4. |
| | **Longest time for a browser to send** | 1 minute | **Applies after restart.** Uploads of backups, imports, icons and backgrounds get the time their size needs instead. |
| | **Longest time to send a reply** | 2 minutes | **Applies after restart.** Backup downloads and exports get the time their size needs instead. |
| | **Keep an idle connection open for** | 2 minutes | **Applies after restart.** |

A setting with a fixed unit shows it after the amount (for example **Check
every** `5` minutes). A setting that can be turned off (**Sign out when
unused for**, **Leave edit mode after**) is a tick box: tick it to turn it on, and the amount appears;
untick it to turn it off. The amount has to be more than 0.

If the data folder is on a network share that can't keep HOPS's database
in its normal (WAL journal) mode, Settings shows a notice and the log
warns. HOPS still works, but it is slower and can pause while it saves.
Keep the data folder on a local disk if you can.

### Changing the port

HOPS listens on port 8080. To use another port:

1. **Settings › Global settings › Server › Port HOPS answers on**: type
   the new port and click **Save**. HOPS first checks the port is free and
   allowed on this computer; if not, it says why and saves nothing (1024
   to 65535 always works; lower numbers need special permission). The row
   is marked **Applies after restart**.
2. Click **Restart HOPS** near the top of the page (or see **Other ways to
   restart HOPS** there). The page gives you the new address. If HOPS
   restarts there but can't start safely (a restore that was waiting
   failed, say), the page says so: open the new address and sign in there
   to see what happened and what to do.
3. Open HOPS on the new port, and update your bookmarks.

If, when HOPS starts, the saved port still can't be used (another program
took it meanwhile), HOPS goes back to the last port that worked, so you can
still reach it, and says so at the top of Global settings and in a notice
on every Settings page: which port it uses, and why.

In Docker or Podman the port and **Listen on** are read-only: change the
`ports:` line in `docker-compose.yml` instead (see [Customising the
port](DEPLOY.md#customising-the-port)). With host networking there is no
`ports:` line, and you change both here.

If you used the install script, pass the new port when you next upgrade, so
its health check looks in the right place:
`curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash -s -- --port 8181`
(it also finds the port by itself if HOPS was last running on it).

### Listen on

**Settings › Global settings › Server › Listen on** decides who can reach
HOPS directly:

- **Every network connection** (the default): any device that can reach
  this computer can open HOPS.
- **This computer only**: only programs on
  this computer, such as a reverse proxy running here, can. Point the proxy
  at `http://127.0.0.1:8080` (your port). Choose it only once you open HOPS
  through that proxy: from another device, HOPS refuses this choice, since
  that device couldn't reach HOPS after the restart. A proxy running in a
  Docker container (Nginx Proxy Manager, for example) usually can't reach
  it either, since to the container 127.0.0.1 is the container itself: keep
  **Every network connection** for that.

It applies after a restart. If HOPS was started with `--host` (an older
service file, see [DEPLOY.md](DEPLOY.md#command-line-options)), that decides
instead: the row says so and can't be changed until you remove `--host`.

### Other names for HOPS

HOPS opens only when you reach it by a name it knows, so a website you visit
can't use your browser to reach HOPS. It always opens by an IP address (like
`http://192.168.1.10:8080`), whichever one it is: such a website can only use
a name. It also always knows `localhost`, the name of the computer it runs on
(with and without `.local`), and the name in **Address computers use for
HOPS** on **Settings › HOPS helpers**. In Docker it doesn't know the name of
the computer Docker runs on, so add that name too if you use it. If you open
HOPS by any other name,
such as a reverse proxy's name like `hops.example.lan`, add it in
**Settings › Global settings › Sign-in & security › Other names for HOPS**:
type the name alone, click **Add**, then **Save**. To add every name in a
domain, type `*.example.lan`. A name you add works at once.

When HOPS turns a visit away, it shows a page titled **HOPS didn't open**
instead, and lists the name under **Names HOPS turned away** on that
setting, with an **Add** button. The page gives HOPS's own address to open,
with the steps. If you can't open HOPS by an address (for example, HOPS runs
in Docker and you reach it only through a proxy container), sign in on the
page itself: check that the name shown large is your own name for HOPS,
type your HOPS password and click **Add *name* and open HOPS**. HOPS adds
that name and opens, signed in. If you didn't type that name, or don't know
it, close the page instead. The page adds only the name you opened it by;
a wrong password counts toward **Failed sign-ins allowed per minute**, as
at HOPS's own sign-in. A HOPS that still has its first password (just
installed) can't add a name there: open it by its address first, sign in and
choose a password of your own.

### Logs

**Settings › Logs** shows what HOPS has been doing, newest last. Choose how
many **Lines** and the lowest **Level** to show, then **Refresh**, or tick
**Auto-refresh every 5 seconds** (paused while the page is hidden). **Copy** and
**Download text** are for when you ask for help. For more detail, set
**Settings › Global settings › Server › How much HOPS writes to its log**
to *Everything* for a while, then back to *Normal*.

**Download JSON** saves the same lines (the **Lines** and **Level** you
chose) as one JSON file, for a log tool or any JSON viewer. Its `notes`
say what the file holds and what is missing from it (lines from before
HOPS started, lines dropped, levels not recorded, or that there are no
lines), the same as the text file's `#` lines. Its `lines` hold one entry
per line, with `time` (the full date and time), `level`, `message` and
each detail of the line as its own field. The file is named like
`hops-log-2026-11-22-054400.json` (the date and time in its name are in the
HOPS time zone, as the screen shows them). Passwords, sign-in
cookies, tokens and other secrets are hidden in both files, as on the page,
including a password or token written inside a web address.

The page shows each line's time in the HOPS time zone. The same lines in
HOPS's own service log (`journalctl -u hops`, `docker logs hops`) carry UTC,
marked with a *Z* (`time=2026-11-25T04:20:57.123Z`), as do the lines in the
HOPS helper's `helper.log` on each computer.

#### Send logs to a syslog server

If you collect logs in one place (OPNsense, pfSense, a Synology NAS,
rsyslog, Graylog…), HOPS can send its log there too. It is **Off** until you
save a server, and HOPS sends only to the server you type; nothing else ever
receives your log. There is no separate switch: sending is **On** exactly
while a server is saved, and the **Server** row says which.

1. Open **Settings › Global settings › Send logs to a syslog server**
   (just below Server).
2. **Server:** type the syslog server's address, for example `192.168.1.5`,
   or its name. Press **Save** on the row. This turns sending **On** (to
   port 514 over UDP until you choose otherwise), and the rows below can
   now be used; until a server is saved they are dimmed and each
   name says why (*only used while sending is On*).
3. **Port** and **Protocol:** choose what your server listens on and press
   **Save** on each row:
   - **UDP** (usually port 514) is what most servers take, but UDP can't
     tell whether a line arrived: if the server is down or a firewall drops
     it, the line is lost and HOPS can't know.
   - **TCP** (usually port 514): HOPS notices when the server can't be
     reached, says so, and keeps up to 1,000 lines waiting until it can
     (older ones are dropped and counted). If the server restarts, HOPS
     notices before the next line and sends it again on a new connection.
     A line sent at the very moment the server stops can still be lost.
   - **TLS** (usually port 6514) is TCP, encrypted. HOPS checks the
     server's certificate. Most homelab servers have their own certificate,
     which this computer doesn't trust yet: paste it into **Server
     certificate** (from `-----BEGIN CERTIFICATE-----` to
     `-----END CERTIFICATE-----`), press **Add**, then **Save**. The
     certificates are a list: each saved one is shown by the name it was
     issued to and its last day, with a button to remove it, and you can
     add more than one. Get it from the
     server's own settings (OPNsense: **System › Trust › Certificates**,
     export the certificate), or on any computer run
     `openssl s_client -connect your-server:6514 -showcerts` and copy the
     first certificate. If you paste the server's own certificate, HOPS
     trusts exactly that certificate, even if it names something else or
     has expired; when the server gets a new certificate, paste the new
     one. Never paste a private key; HOPS refuses one. There is no way to
     switch the check off.
4. **Lowest level to send:** *Normal and above* suits most people. HOPS
   only sends lines it records (**Server › How much HOPS writes to its
   log**), so a lower choice here sends nothing more.
5. Press **Send a test line** on its row, just under **Server**. Save any
   change in this group first (the row says so until you do). It sends one
   line to the saved server and says what happened: *Sent a test line to
   192.168.1.5:514 (TCP)*, or exactly why not, for example *Couldn't connect
   to 192.168.1.5:514: nothing is listening at that address.* (in the same
   words a tile's status badge uses for the same cause). Look for "HOPS
   test line" on
   your syslog server.
6. Changes apply at once; there is no need to restart HOPS. To stop
   sending, clear **Server** and press **Save** (or **Reset to default**,
   then **Save**): sending is **Off**, and the port, protocol, level and
   certificates saved for that server are cleared with it.

Each line is standard syslog (RFC 5424) from the app `hops` with this
computer's name, its level as the syslog severity, and the line's details
as `key=value`, the same as Settings › Logs shows. TCP and TLS use the
usual octet-counted framing. Secrets are never sent.

**Settings › Logs** says how sending is going, for example *Sending to
192.168.1.5:514 (TLS). Last sent 05:52:24.* When HOPS can't send, it says
since when and why (*Can't reach 192.168.1.5:514 since 05:40 (nothing is
listening at that address). 120 lines waiting, 35 dropped.*), and a warning shows at the top
of Settings once it has lasted 15 seconds, until it works again. HOPS
keeps trying by itself. With UDP, a server that is down refuses only every
other line, so HOPS keeps saying it can't reach it until no line has been
refused for 10 seconds, and counts the lines that may not have arrived.

When HOPS starts with sending on, it also sends the lines it wrote while
starting (before it could connect). When it stops, it spends up to 2
seconds sending what is still waiting; anything it couldn't send is noted
in its own log on this computer. Lines from before you turn sending on are
not sent.

Backups keep these settings, including the pasted certificate (a
certificate is public). Restoring a backup taken while sending was on
turns sending on again when HOPS restarts. Dashboard exports don't include them.

### Newer versions

Signed in, **About HOPS** (the ⓘ in the top bar, or in its ☰ menu) says, under the
version, whether a newer HOPS was out the
last time you pressed **Check now**. HOPS never checks by itself, so until you press it About
HOPS says: *HOPS doesn't check by itself. Check now asks GitHub for the
latest version; it sends nothing about you, and GitHub sees this server's IP
address.* After a check it says what was found and when:

- **A newer HOPS is available:** and its version number, with a **What's new
  and how to upgrade →** link to that release's page on GitHub (it opens in a new
  tab). A small dot on ⓘ (or on ☰, when About HOPS is in its menu) says the same, for you only: people
  who aren't signed in never see it.
- **You have the latest HOPS (checked 10:42).**
- **You're running HOPS 3.2.0, newer than the latest release on GitHub (3.1.0). Checked 10:42.** You are
  running a version GitHub's latest full release hasn't reached (a test or
  pre-release build). There is no dot for this.
- **Couldn't check GitHub for a newer HOPS:** and the reason (for example
  *couldn't reach GitHub (couldn't look up api.github.com)*, or *GitHub
  answered 403 (rate limit)*), and when HOPS tried. Press **Check now**
  to try again. If HOPS had an answer before, it is shown below as **Last known**, with its date,
  marked *(old)*.

**Check now** asks GitHub (at most once a minute). It is the only thing
that does: HOPS never asks GitHub on its own, not at start-up, not on a
timer, and not when someone who isn't signed in opens a page. The dot
shows only while your last check found a newer version. People who aren't signed in see
only which version this is: nothing about newer versions.

**What is sent.** The number of HOPS's latest full release is requested
(never a test version). The request names only the HOPS version
(`HOPS/3.2.0`); nothing about you, your dashboards or your network is sent.
GitHub sees this server's IP address, as with any website it visits.

### Factory reset

**Settings › Factory reset** deletes every dashboard, tab, folder and tile,
and puts the [Sample 3.2](#the-sample) and **Admin tools 3.2** dashboards back. It asks first (**Reset
all dashboards**; its *Also affected* line says who else is signed in, what
is being edited and which scripts are running). A pinned safety backup, *Before a factory reset* on
**Settings › Backups**, is taken first; if that fails, nothing is reset. To
get your dashboards back, restore it. Your password, settings, icons and
backgrounds (with their categories), detectors, scans and backups are not
touched. While any dashboard is being edited, here or in another browser,
the reset refuses and says so (see [While a dashboard is being edited](#while-a-dashboard-is-being-edited)).

---

## Password and sessions

**First sign-in.** The sign-in asks only for the password: HOPS has one
admin, so there is no user name to type. The first password is `admin`, as the sign-in
itself says.
HOPS asks you to **Set a new password** straight away, and you
can't do anything else until you do: type `admin` as the **Current
password**, then your new one twice, and click **Set password**.

**Changing the password.** **Settings › Password**: **Current password**,
**New password** and **Confirm new password**, then **Change password**.
The new one must be 8 to 72 characters (fewer if it has accents or emoji) and different from the current one.
Changing it signs out every other browser that was signed in.

Wherever you type a password, an eye button shows or hides what you typed, in
every browser. It goes back to dots when you submit.

**Forgotten password.** On the computer that runs HOPS, run the HOPS
program with `reset-password`:

| HOPS installed with | Run |
|---------------------|-----|
| Linux install script, Raspberry Pi | `sudo /opt/hops/hops reset-password` |
| Proxmox container | inside the container: `/opt/hops/hops reset-password`; or from the Proxmox host shell: `pct exec <id> -- /opt/hops/hops reset-password` |
| Docker | `docker exec hops ./hops reset-password` (use your container's name if it isn't `hops`) |
| Windows | `.\hops-windows-amd64.exe reset-password` in the HOPS folder, from an Administrator PowerShell |
| macOS, or a program you started yourself | the same program with `reset-password`, for example `./hops-darwin-arm64 reset-password` |

It finds the data folder itself (next to the program, a running HOPS, a
service, or where the installer puts it), prints `Data folder:` and the
folder, then a temporary password, and signs out every browser. On data an
older version left (2.2.1, 3.0 or 3.1, such as a copy put back to go back
to that version), it also prints the user name that version asks for, and
changes nothing else. Run as root, it does the change as the user that owns the
database. Sign in with the temporary password and HOPS asks you to **Set a
new password**, as on first sign-in. HOPS can keep running while you do
this.

If it finds HOPS data in more than one folder, or in none, or can't look
inside a folder (then run it with `sudo`), it changes nothing and lists
what it found and where it looked; run it again with
`--data <folder>` to say which folder. **About HOPS** (the ⓘ in the top bar, or in its ☰ menu; signed
in) shows the data folder of the HOPS you are using. The sign-in dialog's
**Forgot password?** link shows the same steps.

**Sessions.**

- A sign-in lasts until you click **Sign out**, or until **Stay signed in
  for** runs out (365 days by default). A change to it applies the next
  time you sign in; browsers already signed in keep the time they had.
- **Sign out when unused for** (a tick box, unticked by default) signs
  out a browser you haven't used for that long once you tick it and set
  the time.
- **Failed sign-ins allowed per minute** (20 by default) slows down
  password guessing. Only wrong passwords count.
- Signing out while editing keeps your unsaved changes while the page stays
  open (see [Saving and drafts](#saving-and-drafts)).
- HOPS stores each sign-in only in a scrambled form, and backups leave
  sign-ins and the admin password out, so a copy of HOPS's data can't be
  used to sign in. Restoring a backup asks for a new admin password and
  signs everyone out.
- Upgrading to 3.2 signs everyone out once, and removes the admin password
  and sign-ins from the backups older versions made in HOPS's backups
  folder, so none of them can be used to sign in. Once you sign in again,
  the upgrade's report says so.

HOPS has one admin account. There are no other user accounts or roles:
anyone who can reach HOPS can view every dashboard. Changing anything, and
running an SSH script tile (unless its admin chose **Anyone who can see
this dashboard**), needs the admin password.

For HTTPS and other security advice, see the
[Installation & Deployment Guide](DEPLOY.md#security).

---

## Per-browser preferences

These are kept in each browser, not on the server. Each person and each
device can choose their own, signed in or not, and they never change what
anyone else sees:

- theme (**Brightness mode** and **Theme preset**);
- text size;
- **Home** / **Away**;
- **Show recently used**, and the recently used tiles themselves (**Clear
  history** empties them);
- in search, **This dashboard** or **All dashboards**, and which of
  **Tabs**, **Folders** and **Tiles** are on;
- the filters and sort on Check all links now, and **Rows per page** on
  long lists.

Clearing the browser's site data resets them. In a private window they
last only until it is closed.

Folders are not on this list: every folder starts as its **Starts** setting
says, for everyone (see [Open and minimised](#open-and-minimised)). Opening,
minimising or paging one while you look lasts only for that visit.

---

## When HOPS can't be reached

A browser that has opened HOPS before keeps an **offline copy** of it. If
HOPS can't be reached (the server is down, or your phone is away from
home), that browser still opens your dashboards as last seen, with a banner
saying so: *Can't reach the HOPS server*, or *This is a saved copy from
14:05, and may be out of date*, with the time the copy was taken (in the HOPS
time zone). **Retry** looks again at once. Tiles show their last known status. When HOPS is back, the page
updates by itself, unless you are editing. The status tick in the header
agrees with the banner.

- **Not while you're signed in.** This keeps your admin settings off the
  device: while you are signed in, the browser keeps no offline copy of
  your dashboards (and drops one it had), so during an outage it won't
  open them. Signed-out viewers keep theirs as usual, and so does this
  browser again once you sign out.
- **https or localhost only.** Browsers only allow the offline copy on
  `https://` addresses and on `localhost`. Over plain `http://` there is no
  copy, and HOPS simply won't open during an outage. See
  [HTTPS](DEPLOY.md#https) in the deployment guide.
- **Is it there?** **About HOPS** has an **Offline copy** line under the
  version. As you are signed in to open it, it says *off while
  you're signed in*, or why the copy can't work in this browser at all (for
  example *Browsers only keep an offline copy of a site opened with
  https://*, with a link to how to set that up). A copy that couldn't be
  saved or updated is shown in red, and HOPS also says so on screen when it
  happens; reload the page to try again.
- **On a very slow connection**, if HOPS hasn't answered after 45 seconds
  and this browser has a copy, you get the copy with the banner. HOPS's late
  answer still updates it.
- **Behind a sign-in proxy**, the copy can't be saved until you are signed
  in to the proxy. HOPS checks that it got its own page, so the proxy's
  sign-in page is never kept as the offline copy.
- Settings doesn't ask you to sign in just because the server can't be
  reached.

---

## Phones, tablets and touch

![HOPS on a phone](docs/screenshots/mobile.png)

### Layouts

- Narrower than 768 pixels, a tab keeps your tiles' sizes and fits them
  into fewer, narrower columns. On a phone a Medium tile is a third of the
  screen's width and a Large one two thirds. Tiles and folders keep their order, reading
  across and then down. A closed folder is a tile of its size.
- An open folder takes the whole width, on its own row, at every level. A
  folder on the tab is as tall as you made it; a folder inside a folder is
  as tall as its maximum. If what's inside doesn't all fit, use its page arrows to
  see the rest, as on a bigger screen.
- Each level open inside another is a little narrower. On the narrowest
  phones, a folder open more than about 7 levels deep has no room left
  in its bar for its page arrows. If it has more tiles than it shows, its
  bar says **› More tiles: minimise a folder above to page this one** instead.
  Tap the note to see its next page (after the last, it goes back to the
  first), or minimise a folder above it to get its arrows back.
- A few levels deeper still (from 10 on a 320-pixel phone), there is no
  room to show a folder at all. Tapping it doesn't open it; HOPS says
  *Too many folders open to show this one here. Minimise one above it.*
  A folder that was open that deep (for example on a wider screen) is
  closed with the same message.
- How wide the window is decides what you can do:

  | Window width | What you get |
  |---|---|
  | 480 px or narrower (a phone) | Your dashboards only, as below. |
  | 481 to 719 px | You stay signed in and can open every dashboard, **Admin only** ones too, but you can't edit or open Settings. The pencil and the gear are hidden; signed in, a greyed-out button sits in the pencil's place. Click or tap it (or point at it, or tab to it) to read *To edit or open Settings, make this window at least 720 px wide.* Settings and **Add to HOPS** say the same. Signed out, the pencil is still there to sign in with. |
  | 720 px or wider | Everything, editing and Settings included. An iPad mini held upright (744 px) can edit. |

  Make the window wider and the pencil and gear come back. If you were
  editing when the window got too narrow, HOPS asks once whether to save
  your changes (**Keep editing** keeps them until the window is wide
  enough again).
- On a phone, HOPS shows your dashboards. To change them, use a tablet or
  computer. At 480 pixels wide or narrower the top bar keeps Search and a
  **☰** button: tap **☰** for **Text size**, **Theme**, **Help** and
  **About HOPS**. Settings shows
  *Settings needs a bigger screen*, and there is no editing or signing in.
  A phone that was signed in is signed out automatically, with a message
  saying why. At 480 pixels wide or narrower, HOPS never shows a
  dashboard marked **Admin only**, signed in or not: it isn't in the
  dashboard menu or in **Search**, `/` opens the first other dashboard,
  and its address shows *There's no dashboard at this address, or it's
  for the admin only.*

### Open HOPS like an app

A [QR code](#qr-codes) saves typing the address. Then put HOPS on the
home screen:

- **Android**: open HOPS in Chrome, tap the **⋮** menu, then **Add to Home
  screen** (on some phones it says **Install app**).
- **iPhone or iPad**: open HOPS in Safari (it must be Safari: other
  browsers on iOS can't do this), tap the **Share** button, then **Add to
  Home Screen**.

What you get depends on the address:

- Over `https://` (for example behind a reverse proxy with a certificate),
  HOPS installs as a full-screen app with its own icon, and keeps an
  [offline copy](#when-hops-cant-be-reached).
- Over plain `http://`, it's a home-screen shortcut that opens in a normal
  browser window, with no offline copy.

In a window at least 720 px wide, an installed HOPS app always shows
the gear (Settings), even when
[the buttons are hidden for visitors](#addresses-and-signing-in), because
it has no address bar for typing `/settings`.

Installed HOPS before 3.2? Reinstall it to get the new icon (the HOPS
rabbit under 3 hop cones, as in the logo).

### Touch editing

On tablets and other touch screens wider than a phone, editing works, but
dragging and the bigger dialogs are fiddly, so a computer with a mouse is
recommended.

- **Press and hold** a tile or folder for a moment until it is ready, then move
  your finger to drag it.
- Press and hold, then let go without moving, to open its menu.
- Press and hold empty space on a tab or in a folder for its menu (**Add
  tile here**, **Add folder here**, **Paste here**).
- Each tile's and folder's pencil and tick box are always shown on touch screens. Tap
  a tick box to tick the tile or folder; press and hold a ticked tile or folder, then move, to
  drag all the ticked tiles and folders.
- Tabs have a tick box too, at the left of the name. Press and hold a tab,
  then let go without moving, to open its menu (**Edit…**, **Tick**, **Select everything on …**,
  **Move or copy to…**, **Duplicate**, **Delete** …); hold and move to drag
  it to a new place in the row.
- Narrower than 768 pixels, resizing isn't available (*Resizing needs a
  wider screen*).

---

## Upgrading from 3.0 or 3.1

**First, if you open HOPS by a name** (a reverse proxy's, or one from your
router or DNS server), read *Do you open HOPS by a name, not an address?* in
the Installation & Deployment Guide's [Upgrading](DEPLOY.md#upgrading). From
3.2, HOPS opens only by names it knows, so you may need to add that name once.
An IP address, `localhost` and the name of the computer HOPS runs on work as
before.

**The upgrade is automatic.** Start HOPS 3.2 on your 3.0 or 3.1 data and it
brings your dashboards to the finer grid on its first start. Your
dashboards look as they did: every folder and tile is in the same place at
the same size, and your folders keep showing their tiles and folders all at the same
size. The folders that were open inside other folders are closed (in 3.1
they always showed as their folder tile anyway). A few things do change, and
**one notice, the upgrade's report, says everything the upgrade did**, at the
top of every Settings page (the gear) once you sign in. It says how many
things you may want to look at, for example *HOPS upgraded your data to
3.2.0 (…): 4 things to look at.*, with the upgrade's date and time in the
brackets, or *nothing for you to do*. Click **Show the report** in it to see
each thing: the ones you may want to look at come first, under *You may want
to look at*, and the rest under *Nothing to do*. The report also names the
dashboards the upgrade added (see [The Sample](#the-sample)) and
any picture it couldn't keep. **Download** saves the same report as a text
file, and HOPS also writes it to the `reports` folder of its data folder
(**About HOPS** shows where that is), with the same words and times as on
screen, named like `hops-upgrade-report-2026-12-08_17-53-02Z.txt` (the time in
UTC, as in a backup's file name); the notice names the
file, or says HOPS couldn't save it there (the report on screen is whole
either way, and HOPS tries again when it next starts). Backups don't hold
these report files. Each line starts with where (*Dashboard "Home", tab "Apps"*,
*Settings*, *Discovery*, *Backups*), says what happened to your things, and
then says exactly where to click to change it, or *Nothing to do.* Each
line is in plain words only; the technical words behind it were written to
HOPS's log when HOPS made the change (**Settings › Logs** shows them until
HOPS next restarts; the computer's own system log, and your syslog server if
HOPS sends its logs to one, keep them). The notice stays until you dismiss
it, across restarts.

- **A folder that holds folders may be made bigger, once.** It needs room
  for a folder to open inside it (see [Size and pages](#size-and-pages)).
  Any that were smaller, minimised ones included, are enlarged, the tiles and folders
  next to them move down as when you resize in edit mode, and the upgrade's
  list names each one.
- **Settings still at an older release's default** follow HOPS's default now,
  and the list names each one whose default changed, with the old and the new
  value. Settings you had changed yourself are kept. One line of the list
  says so for all your settings, and needs nothing from you.
- **A detector of yours with its own picture keeps it.** The picture is
  added to your uploaded icons (**Settings › Icons**), and the detector still
  uses it. If HOPS can't read the picture, the detector shows the plain icon
  and the list says how to pick another.
- **The 3 backup settings become one**, keeping what your old install
  kept (see [Retention](#retention)).
- **The page navigator** of a folder that pages has the new look
  (« ‹ 1 2 3 › »).
- **Settings left over from HOPS 2** that nothing uses any more are
  cleared; nothing you see changes, and the protected backup below keeps
  the originals.
- **Sample 3.2 and Admin tools 3.2**, 2 dashboards, are added once, beside
  your own dashboards, and the report says so in one line (see [The
  Sample](#the-sample)).
- **Everyone is signed out once**, and the backups your old HOPS made lose
  the old admin password and sign-ins (see [Password and
  sessions](#password-and-sessions)). A backup HOPS couldn't clean is a line
  of the report, with how to delete it.
- **If your old data had no admin HOPS could keep,** sign in with the
  password `admin`: HOPS asks you to choose your own straight away. HOPS has
  one admin, so a second user name isn't kept, and the report says whose
  password signs in.
- **A dashboard or tab name over 200 characters** is kept and listed. Until
  it is shortened, a change to that dashboard can't be saved, and **Save**
  says where to change the name. An import keeps and lists one the same way.
- **The icon category *Found on your network* is now *Discovered*,** and
  the background category *Uploaded* is now *Uploads*, unless you had
  renamed them (see [Icons](#icons)). A category of yours with the same name as a built-in
  one, or as another of yours in the same list, gets its release's number
  added (*Other apps 3.1*), or *(HOPS 2)* when it came from HOPS 2
  (*Other apps (HOPS 2)*); the upgrade's list says so.
- **Icons and backgrounds at web addresses on other sites** are copied into
  HOPS once, on that first start, or removed if HOPS can't copy them; a
  notice says how many and links to the list (see [Pictures HOPS
  removed](#pictures-hops-removed)).
- **Each picture is kept once.** Icons or backgrounds of yours that were
  the same picture become one, used everywhere the others were, and the
  report names each place. Nothing you see changes. Iconoir icons you use
  are kept, now from HOPS's own copy.
- **Your earlier Discovery scans are cleared.** HOPS keeps only your latest
  scan or file check (see [Your latest scan](#your-latest-scan)). Your
  detectors, and the tiles you added from scans, are unchanged. To see
  what's on your network again, click **New scan** on **Settings ›
  Discovery**.
- **An old folder colour background becomes the folder's own colour**
  (set under **Colour** in the folder dialog). A folder that had a colour
  of its own as well keeps its own, and the old background is removed. The
  report names each folder. An import does the same.
- **An icon from a set HOPS doesn't include** goes: a tile shows HOPS's plain
  icon, a folder or tab has no icon, and the report names each place: choose
  another in the icon editor (see [Icons](#icons)).
- **An icon's own colour goes.** HOPS 3.1 showed it only in its icon
  picker, never on a tile, so your tiles look the same; the report names
  each icon. An import does the same, in one line.
- **Settings your old HOPS kept but never showed** (a value another choice
  hid, such as the pin of a note that isn't a pinned note) are removed, as
  a save removes them (see [Saving and drafts](#saving-and-drafts)).
  The report says how many, and on which dashboards and tabs; nothing you
  see changes.
- **Old files your old HOPS kept in its data folder** (its icons and
  backgrounds folders, for example) are removed once HOPS has its own copy
  of each picture. One it couldn't remove, or that may be the only copy of
  a picture, is listed at the end of **Settings › Backups** under *Old
  files HOPS no longer uses*, and the report says so.

Before it changes anything, HOPS takes a **protected backup**, pinned in
**Settings › Backups** as *Before the upgrade to 3.2.0*. It is never deleted
automatically. If that backup can't be made, or the conversion itself fails,
nothing is changed and HOPS 3.1 opens your data as before. HOPS then shows
*HOPS isn't available right now*: sign in there to see why and what to do (see
[HOPS isn't available right now](DEPLOY.md#hops-isnt-available-right-now)). A
restart doesn't pile
up more copies: when the newest such copy already holds the same
dashboards and settings as your current data, HOPS reuses it. If that copy
can't be read, HOPS takes a new one and notes it in the log.

While the upgrade runs, a browser that opens HOPS sees **HOPS is updating**
and how long it has been updating. The page reloads by itself and opens HOPS
once it is ready. If the upgrade fails, *HOPS isn't available right now* takes
its place. Past 10 minutes, the page says that the HOPS log says what it is
doing. The page answers on the port saved in your settings; if it couldn't
read that port, it answers on the port HOPS last used, and a notice at the
top of the Settings pages says so once HOPS is up.

To go back to 3.1.0, put that backup back by hand (steps in [Rolling back
from 3.2 to 3.1.0](DEPLOY.md#rolling-back-from-32-to-310)). Changes made
under 3.2 are not carried back. An export made by 3.2 can't be imported into
3.1: 3.1 says *Could not detect the file format* and changes nothing. If you might go back, export
from 3.1 first.

---

## Upgrading from HOPS 2

HOPS 3 converts your HOPS 2 dashboards **automatically** the first time it
starts with your existing data folder. You don't need to export or import
anything.

**First, if you open HOPS by a name** (a reverse proxy's, or one from your
router or DNS server), read *Do you open HOPS by a name, not an address?* in
the Installation & Deployment Guide's [Upgrading](DEPLOY.md#upgrading): you may
need to add that name once.

1. Before it converts anything, HOPS takes a **protected backup** of the
   whole HOPS 2 database, pinned in **Settings › Backups** as *Before the
   upgrade to* that version. It is never deleted
   automatically, and it is your way back to HOPS 2.
2. If that backup fails, HOPS **refuses to convert**, and if the conversion
   itself fails, nothing is changed either. Both ways your HOPS 2 data is left
   exactly as it was, and HOPS 2.2.1 opens it as before. HOPS shows *HOPS isn't
   available right now*: sign in there with your HOPS 2 password to see why and
   what to do (see [HOPS isn't available right
   now](DEPLOY.md#hops-isnt-available-right-now)).
3. **Started HOPS 2 without `--data`?** HOPS 2 kept its data in `../data`
   (from the folder it was started in); HOPS 3 uses a `data` folder next to
   the program. If HOPS 3 finds no database in its own data folder but finds
   HOPS 2's at `../data`, it does not start with a new, empty one, and creates
   nothing. A browser shows only *HOPS isn't available right now*; HOPS's log
   names the `--data` to start it with (see [Logs](DEPLOY.md#logs) in the
   Installation & Deployment Guide).

How to upgrade depends on how you installed HOPS; see
[Upgrading](DEPLOY.md#upgrading),
[Upgrading from v2 with install.sh](DEPLOY.md#upgrading-from-v2-with-installsh)
and [Rolling back from 3.x to 2.2.1](DEPLOY.md#rolling-back-from-3x-to-221).

### What changes

- **Groups become folders.** Each HOPS 2 group becomes an open folder on
  its tab, with its tiles in the same order. Groups that sat side by side
  still do. A group drawn as a folder tab becomes a *Folder (flat)*; the
  others become *Rounded*.
- **Row widths** (Full, Half, Third) are gone: a folder's size on the grid
  sets it.
- **Tiles** keep their name, address, icon, colour, size and open mode. A
  tile size HOPS doesn't recognise becomes *Medium*, and you are told which.
- **Status checks**: ticked tiles are set to **On** and unticked tiles to
  **Off**, so exactly what 2.2.1 checked is still checked. The global
  setting carries over.
- **Settings** (port, log level, uploads and so on) carry over. Upload
  limits still at the old HOPS 2 defaults move to the new ones (25 MB for
  backgrounds, 2 MB for icons); limits you had changed are kept. The
  upgrade's report, the one notice at the top of every Settings page (the gear)
  once you sign in, lists each limit it moved, from what to what, and one line
  says there were no other changes to your settings: click **Show the report**
  in it.
- **Settings with no HOPS 3 equivalent** (a light/dark mode, custom CSS,
  search shortcut or default dashboard you had changed) can't come across.
  The same list names each one and what to do instead: the light/dark mode
  and colours are chosen in each browser, in **Theme settings** (the sun,
  moon or half-and-half button in the top bar), and your custom CSS is still
  in the protected backup above. Importing a HOPS 2 file lists them too.
- **The admin pages** moved into **Settings** (the gear). Discovery is at
  **Settings › Discovery**.

---

## Troubleshooting

**I can't see the edit button.**
Sign in first (the pencil asks you to). On a phone (480 pixels wide or
less) there's no editing: use a tablet or computer. If there's no pencil at
all, the buttons are hidden from visitors (**Settings › Global settings ›
Look & motion › Show the edit and Settings buttons to visitors**): type
`/settings` after your HOPS address to sign in.

**My changes disappeared.**
Changes are a draft until you click **Save** in the toolbar. A dialog's
**Save** or **Create** only puts the change into your draft. If edit mode
timed out, HOPS asked before leaving and kept your changes until you
chose.

**"This dashboard was changed somewhere else".**
It was saved from another browser or tab while you edited. **Save my
version as a new dashboard** keeps your changes as a copy; **Reload (lose
my changes)** starts from the saved version; **Keep editing** lets you look
first. To avoid it, edit a dashboard in one place at a time.

**"'Lab' is being edited in another browser (…)".**
Edit mode is open on that dashboard somewhere else: the message names the
browser and since when. Save or discard there and leave edit mode, then
try again. A closed tab or a sleeping computer stops counting within 2
minutes. See [While a dashboard is being edited](#while-a-dashboard-is-being-edited).

**A change is refused with "Too deep" or "at most".**
You hit a [limit](#limits): 12 levels of folders, 5,000 tiles and folders, or 200
tabs per dashboard.

**A tile doesn't open, or opens a blank window.**
Check the **Address**. If **When clicked, open** is **Inside HOPS**, the site may
refuse to be shown inside another page; use **In a new tab**. If you're away
from home, check the **Home** / **Away** button.

**A status badge says Offline or Error, but the service works.**
*Answering with an error: page not found (404)* means the address answers with 404: check the path.
*Offline* means the HOPS server couldn't reach it: HOPS checks from the
server, using the home address, so the server must be able to reach that
address. For a slow service, raise **Wait for an answer for** in the
tile's dialog (under **Status check**), or for the whole dashboard.

**Status checks stopped.**
Check that the tile's **Status check** is **On**, that **Settings › Global
settings › Status checks › Check whether tiles are up** is **On**, and that
the dashboard, tab and folders are **On**. **Settings › Dashboards ›
Blocked status checks** lists tiles that are On but blocked.

**A background doesn't show.**
The edit toolbar says when one can't be loaded. Choose another under
**Background**, or add the background again with **From address** (**Settings
› Backgrounds**): HOPS keeps its own copy, so uploaded, From-address and
built-in backgrounds all show with no internet.

**An icon shows HOPS's plain icon.**
Every built-in icon is kept inside HOPS, so a missing one is never about
the internet. HOPS shows its plain icon when the name isn't one of the sets
that come with HOPS (the icon editor says which sets can be used), or when
HOPS couldn't send the icon (reload the page; if it keeps happening, please
report it in **About HOPS › Report issue**, with what **Settings › Logs**
shows). Click **Edit…** on the tile and pick another icon from **Browse**, or
upload your own.

**An import failed.**
Check the file is one of the [formats HOPS reads](#import). The message
says what is wrong: a cut-off or damaged file, an empty file, an export
from a newer HOPS, a backup file (restore it in **Settings › Backups**),
more than one file chosen, or a broken dashboard (then nothing is
imported). A file larger than **Largest import file** (50 MB by default) is
refused. If part of a file was imported, HOPS lists what was left out.

**HOPS can't be reached, and the page won't open at all.**
Only a browser on an `https://` address or `localhost` keeps an offline
copy; see [When HOPS can't be reached](#when-hops-cant-be-reached).

**A notice says HOPS is running slower than it should.**
The data folder is probably on a network share. HOPS still works, but more
slowly, and pages can wait while it saves. To fix it: stop HOPS, move the
data folder to a disk in the computer that runs HOPS, and start HOPS with
its new place (see [The data folder](DEPLOY.md#the-data-folder) and
[Running as a system service](DEPLOY.md#running-as-a-system-service) in the
Installation & Deployment Guide).

**The data folder path has odd characters.**
A `?` or `#` in the path is fine. On Windows, a data folder on a network
share (`\\server\share\…`) works. In PowerShell or cmd, don't end a quoted
path with a backslash: `--data "C:\HOPS Data"` works, but
`--data "C:\HOPS Data\"` passes a stray quote mark, and HOPS tells you to
remove the trailing `\`.

**Discovery finds little or nothing.**
See [What to expect first](#what-to-expect-first) and [Running HOPS in
Docker?](#running-hops-in-docker). Try **Thorough**, raise **Time per
port** on Wi-Fi, and use **Diagnostics** to create detectors for
what it missed.

**A setting didn't take effect.**
Settings marked **Applies after restart** apply the next time HOPS starts:
click **Restart HOPS** in **Settings › Global settings**.

**"HOPS isn't available right now", "HOPS can't start safely" or "HOPS couldn't
update your saved dashboards to this version".**
Your data is still there. Sign in on that page to see what happened and what
to do. If it has no way to sign in, HOPS's log says why. [HOPS isn't available right
now](DEPLOY.md#hops-isnt-available-right-now) explains each case.

**I've lost the password.**
Reset it from the computer that runs HOPS; see
[Password and sessions](#password-and-sessions).

**HOPS won't start, or the page won't load.**
See [Troubleshooting](DEPLOY.md#troubleshooting) in the deployment guide.
**Settings › Logs**, or the terminal or service log, says why.

### Getting help

- [Zero to Dashboard Hero](QUICKSTART.md): your first dashboard, step by step.
- [Guided tour](#guided-tour): the rest of HOPS, step by step.
- [Installation & Deployment Guide](DEPLOY.md): installing, services,
  reverse proxies, HTTPS, backups and security.
- [Issues on GitHub](https://github.com/weaversgrainthorpe/HOPS/issues):
  report a problem or ask a question. **Settings › Logs › Download text**
  helps.

---

## Guided tour

*Appendix. About 75–90 minutes in all, in 12 short parts.*

This tour picks up where [Zero to Dashboard Hero](QUICKSTART.md) stops,
with *My start page* (a Large *Router* tile and a *Watch and read*
folder). Each part says what you'll get, takes 3 to 20 minutes, and
stands on its own, so do them in any order and stop whenever you like.
Each one links to the full reference above.

| Part | What you get | Minutes |
|---|---|---|
| [1](#tour-1-the-sample) | A feel for what HOPS can do, from the Sample | 5–8 |
| [2](#tour-2-tabs) | A second tab, and a tile moved onto it | 4 |
| [3](#tour-3-tick-many-tiles-at-once) | Many tiles changed in one step, and undone | 6–8 |
| [4](#tour-4-all-5-sizes) | All 5 sizes, and new tiles at the size you want | 5–6 |
| [5](#tour-5-themes-and-backgrounds) | Your own colours and a background | 6 |
| [6](#tour-6-network-discovery) | HOPS finding the services on your network for you | 10–15 |
| [7](#tour-7-import) | A dashboard brought in from a file | 5 |
| [8](#tour-8-ssh-script-tiles) | A tile that runs a script on another computer | 15–20 |
| [9](#tour-9-dead-links) | Every link tested in one click | 3 |
| [10](#tour-10-backups) | A backup of everything, kept somewhere safe | 3 |
| [11](#tour-11-on-your-phone) | HOPS on your phone's home screen | 5 |
| [12](#tour-12-the-32-extras) | Dates in the style you like, the 3.2 lists and chooser, and your sites from a file | 5 |

Sign in first (the **gear**, or the **pencil** on a dashboard). Unless a
part says otherwise, remember that in edit mode nothing is kept until you
click **Save** in the toolbar, and **Undo** (Ctrl+Z) takes back one step at
a time.

### Tour 1: The Sample

*About 5–8 minutes. You get: a feel for what HOPS can do.*

Open **Sample 3.2** (the dashboard name in the middle of the top bar is a
menu of your dashboards).

1. **Home** tab: well-known public sites in 5 tidy folders, and a *My
   homelab* folder of made-up examples. The note says how to find your own
   sites.
2. **Homelab** tab: what a fuller homelab looks like. Its addresses are made
   up, so these tiles don't go anywhere; just look.
3. **Tiles** tab: all 5 sizes, and tiles that open in different ways.
   Click *Inside HOPS* to open a map in a window over the dashboard. The
   Sample's status checks are off for the whole dashboard. To see the dots
   in *Status dots*: click the pencil in the top bar, then **Dashboard** in
   the bar at the bottom, then **Settings**. Set **Status checks for tiles
   in this dashboard** to **On**, click **Save** in the dialog, then
   **Save** in the bar at the bottom.
4. **Folders** tab: every folder **Look**. *Starts closed* is a single
   folder tile: click it and it opens in place. In *Projects*, open *Lab*
   and then *Old kit*: folders inside folders. *Bookmarks* has more tiles
   than fit: use its page arrows.
5. **Look** tab: its own background and warm colours.
6. Point at any tile to see its name and description in a larger popup.
7. Click **Search** (or press `/`) and type part of a name: it finds
   tiles and folders at any depth on this dashboard. Press **Enter** to
   open one.
8. Open the dashboard menu again: **Admin tools 3.2** has a small *Admin only*
   mark. Only you see it while you're signed in; visitors never do (see
   [A dashboard's own settings](#a-dashboards-own-settings)).

Done with them? Delete Sample 3.2 and Admin tools 3.2 on **Settings ›
Dashboards**, or keep them to look back at. A [factory reset](#factory-reset)
brings them back. More: [The
Sample](#the-sample).

### Tour 2: Tabs

*About 4 minutes. You get: a second tab, and a tile moved onto it.*

1. Open *My start page* and click the **pencil** to edit.
2. Click **Add tab** in the toolbar. Type the **Name** `Home lab`, pick a
   **Colour** if you like, and click **Create**.
3. Click the *Home* tab. Drag your *Router* tile up onto the *Home lab*
   tab's name and hold it there: the tab opens. Drop the tile on it.
4. Drag a tab by its name to change the order of the tabs.
5. Click **Save**.

Some people give each area its own tab; others keep one tab and use
folders; many mix both. More: [Tabs](#tabs).

### Tour 3: Tick many tiles at once

*About 6–8 minutes. You get: several tiles changed in one step, and undone.*

Add 2 or 3 more tiles first (any sites you like, as in the quick
start), so there is something to tick.

1. In edit mode, point at a tile: a round **tick box** appears on its
   top-left corner. Click it. Tick 2 more tiles.
2. A row appears in the editing bar at the bottom, above its usual buttons,
   saying how many are ticked. Click **Size ▾** and choose
   **Small**: every ticked tile shrinks in one step.
3. Click **Undo** in the toolbar. They come back as they were.
4. Tick them again and click **Make a folder**: they go into a new folder,
   where the first of them was. A message offers **Undo**.
5. Right-click empty space on the tab and choose **Select everything on …** to
   tick everything on it. Press **Escape** to clear the ticks.
6. Click **Save**, or **Discard** to throw all of it away.

Ctrl-click (Cmd-click on a Mac) ticks too, and you can drag all the ticked
tiles together. More: [Selection](#selection) and [The ticked
row](#the-ticked-row).

### Tour 4: All 5 sizes

*About 5–6 minutes. You get: all 5 sizes side by side, and new tiles at
the size you want.*

1. In edit mode, open a tile (its **pencil**, or right-click › **Edit…**).
2. Move the **Size** slider (under **Icon**) through its 5 stops:
   *Small*, *Small+*, *Medium*, *Medium+* and *Large*. Each step is a
   little bigger; a Large is 4 times as wide as a Small. Click **Save**.
3. Do the same for 4 more tiles, so you have one of each.
4. Folders have a size too: open a folder's dialog and try **Size when
   minimised**.
5. Click **Dashboard** in the toolbar, open **Settings**, and set **Size for new
   tiles and folders**, for example to *Small*. Tiles and folders you add from now
   on start at that size. Click **Save** in the dialog, then **Save** in the
   toolbar.

More: [Sizes and the grid](#sizes-and-the-grid) and [A dashboard's own
settings](#a-dashboards-own-settings).

### Tour 5: Themes and backgrounds

*About 6 minutes. You get: your own colours and a background.*

1. Click **Theme settings** in the top bar. Choose a **Brightness mode**
   (*Dark*, *Light* or *Auto*) and one of the looks under **Theme preset**
   (the page shows each one as you click it), then click **Save**. The two **A** buttons make the text smaller
   or larger. Both are kept in this browser only, so each person and device
   chooses their own.
2. Edit *My start page*, click **Dashboard** in the toolbar and open
   **Background**. Turn on **Show background**, set **Background
   type** to **Image**, and click **Choose** on a background in the list (or
   **Upload backgrounds** your own). Try **Overlay darkness** if the tiles get hard to
   read.
3. Click **Save** in the dialog, then **Save** in the toolbar.
4. Give a tile a **Colour** in its dialog. **Text colour** stays on *Auto*,
   which picks black or white, whichever is easier to read.

A tab can have its own background (**Background…** in its
dialog), and so can a folder (**Background…**). A **Slideshow** cycles
through several. More: [Backgrounds](#backgrounds) and [Text
colour](#text-colour).

### Tour 6: Network Discovery

*About 10–15 minutes, most of it waiting. You get: HOPS finding the services
on your network, ready to add as tiles.*

1. Go to **Settings › Discovery** and click **New scan**.
2. **Addresses to scan** suggests your own network, for example
   `192.168.1.0/24`. Leave **Scan intensity** on **Light (default)**. Click
   **Start scan**.
3. HOPS opens **Settings › Discovery**. A home network usually takes a few
   minutes; the page shows what HOPS is doing while it runs, and the results
   fill in under the scan's line. You can carry on with something else.
4. When it's done, click **Tick all likely matches**. Change any name or
   category you don't like.
5. Click **Add *n* to dashboard**. Under **Where should the tiles go?**
   choose **A new tab on an existing dashboard**, pick *My start page*, type
   the **New tab name** `Found`, and click **Add**.
6. Open *My start page*: the new tab has a folder for each category.

Expect a few misses and a few false finds. Running HOPS in Docker? It sees
less of your network from there; see [Running HOPS in
Docker?](#running-hops-in-docker). More: [Network
Discovery](#network-discovery).

### Tour 7: Import

*About 5 minutes. You get: a dashboard brought in from a file, without
losing the one you have.*

Coming from Homer, Dashy or Heimdall? Use your own file (Homer's
`config.yml`, Dashy's `conf.yml`, or Heimdall's app list or `app.sqlite`; see
[Import](#import)). Otherwise, try it with a copy of *My start page*:

1. On **Settings › Dashboards**, click the **Export** button (the arrow
   leaving a tray; its tooltip says Export) in *My start page*'s row.
   HOPS downloads it as a file.
2. Click **Import**, then **Select file**, and choose that file (or your
   Homer, Dashy or Heimdall file). Leave **Auto-match icons** ticked.
3. HOPS reads the file at once: what kind of file it is, what it will
   bring in and what it will leave out, then the dashboards in it.
   **Nothing is imported yet.** *My start page* is already there, so
   choose **Keep both**.
4. Click **Import**. The copy arrives as *My start page (2)*.
5. Delete the copy when you're done.

More: [Import and export](#import-and-export).

### Tour 8: SSH script tiles

*About 15–20 minutes. You get: a tile that runs a script on another
computer and shows you what it prints.*

You need a second computer (Linux, Windows or macOS) where you can run a
command as an administrator. The scripts run as the account that runs it.

1. Go to **Settings › HOPS helpers** and click **Add a computer**.
2. HOPS picks the kind of computer you're browsing from; click another if
   the script computer is different. Click **Copy** to copy the command.
3. On the script computer, signed in as the account the scripts should run
   as, paste the command and press Enter: in a terminal, or Terminal on a
   Mac, where it asks for your password; or on Windows in PowerShell opened
   as administrator (click **Start**, type *powershell*, click **Run as
   administrator** on the right, then click **Yes**). It installs the
   **HOPS helper**.
4. Back in HOPS, wait until it says the computer *is connected*, then close
   that note with the **×** at its top right. The install has put 4 example scripts in the computer's
   **HOPS actions** folder.
5. Edit *My start page*. Click **Add tile** and set **Tile type** to **SSH
   script — runs a script on a computer with the HOPS helper**. Choose the
   **Computer**, then the **Script** *example-say-hello*. The **Name** fills
   itself in. Under **Who can run it**, the tile starts on **Only people
   signed in to HOPS**: visitors can't run it. Choose **Anyone who can see
   this dashboard** only for a script that is safe for everyone. Click
   **Create**, then **Save** in the toolbar.
6. The tile's dot turns green when its computer is connected. Leave edit
   mode and click the tile. A window opens and shows what the script
   prints: a greeting naming the computer and the account.
7. Try *example-slow-count* to see the timer and **Stop**, and
   *example-fails* to see a failed run.

Your own scripts go in the same folder (`~/HOPS actions` on Linux and
macOS, `Documents\HOPS actions` on Windows): add a file and it's a script
you can pick. HOPS never holds an SSH key. More: [SSH script
tiles](#ssh-script-tiles).

### Tour 9: Dead links

*About 3 minutes. You get: every link on every dashboard tested in one
click.*

1. Go to **Settings › Dashboards › Dead links** (in the Settings sidebar).
2. Click **Check all links now**. A bar shows how far it has got.
3. The summary says what was and wasn't tested. Each tile that didn't
   answer shows where it lives, its address and why, for example *Offline: no
   answer in 10 s*.
4. Click **Locate** on one: HOPS takes you to the tile.

The **Duplicates** page next to it finds tiles that point at the same
address. More: [Dead links and duplicates](#dead-links-and-duplicates).

### Tour 10: Backups

*About 3 minutes. You get: a copy of everything, kept off the HOPS
machine.*

HOPS backs itself up already: when it starts, before every save, before a
restore and before a factory reset.

1. Go to **Settings › Backups**. The list shows the backups HOPS has made.
2. Click **Create backup** to make one now.
3. Click **Download** on it and keep the file somewhere other than the HOPS
   machine. It includes the icons and backgrounds you added that it uses.
4. Its row says **Pinned**: a backup you make is kept until you delete it. The
   pin on the right of each row pins or unpins a backup.

**Restore** puts a backup back, after taking a safety backup of what you
have now. Unlike an export, a backup holds the whole app: dashboards,
settings, your icons and backgrounds, and Discovery, but never the admin
password (**Restore** asks for a new one) or a sign-in.
More: [Backups](#backups).

### Tour 11: On your phone

*About 5 minutes. You get: HOPS on your phone's home screen, one tap away.*

1. On **Settings › Dashboards**, click the QR button in *My start page*'s
   row (its tooltip says *Show QR code (scan with phone)*) and scan it with the phone's camera. (Make the code from an
   address your phone can reach, not `localhost`.)
2. Put it on the home screen:
   - **Android**: in Chrome, tap the **⋮** menu, then **Add to Home
     screen** (or **Install app**).
   - **iPhone or iPad**: in Safari (it must be Safari), tap **Share**, then
     **Add to Home Screen**.
3. Open it from the home screen. Your tiles keep their sizes in fewer
   columns, and an open folder takes the whole width.

Over `https://`, HOPS installs as a full-screen app and, while you aren't
signed in, keeps an offline copy, so your dashboards still open when the
server is down (not while you're signed in). Over plain
`http://`, it's a home-screen shortcut with no offline copy. On a phone,
HOPS shows your dashboards. To change them, use a tablet or computer.
Tablets can edit too, though a mouse is easier. More: [Phones, tablets and
touch](#phones-tablets-and-touch) and [When HOPS can't be
reached](#when-hops-cant-be-reached).

### Tour 12: The 3.2 extras

*About 5 minutes. You get: dates in the style you like, a look at how
3.2's lists and chooser work, and your own sites found from a
file.*

1. Open **Settings › Global settings** and go to **Look & motion**. Under
   **Date and time style**, pick another style (each choice shows the time
   now in that style) and click **Save** on its row. Open **Settings ›
   Backups**: every date there now uses it, for everyone who opens HOPS.
2. Open **Settings › Icons** and type `prox` in **Search**. Beside
   **Search**, *Found n of m* says how many icons match. Every list with a
   search in HOPS says the same.
3. Edit *My start page*, click a tile's small **pencil**, and click **Edit
   icon** in its dialog, then **Browse**. It is the same list as Settings ›
   Icons, with the same **Search**, **Category** and **Sort by**, and **From
   address** adds an icon by its web address. Close the list with its
   **×**, click **Cancel** in the Edit icon dialog, then **Cancel** in the
   tile dialog, and leave edit mode.
4. Open **Settings › Discovery › Sites from a file**. If you have your
   browser's bookmarks saved as a file (or your reverse proxy's settings
   file), click **Upload a file**, choose it, then click **Check file**. HOPS
   checks every address in it, on your home network or on the internet, and
   shows what it found on **Settings › Discovery** (in place of your latest
   scan): tick the new ones and click **Add *n* to dashboard** to add them
   as tiles. Sites already on your dashboards are marked **Already a tile**
   (or **Added**) and not ticked. A site is already on your dashboards when
   a tile there has the address HOPS found for it (its row is marked
   **Added**), or has the address you typed as its **Tile address**,
   another page of the site or the same address as its away address
   (marked **Already a tile**).

More: [Dates and times](#dates-and-times), [Icons](#icons) and [Sites from
a file](#sites-from-a-file).

That's the tour. Everything else is in the sections above; the
[Contents](#contents) at the top lists them all.
