# Changelog

All notable changes to HOPS (Home Operations Portal System) will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [3.2.0] - Unreleased — Run scripts from a tile, tick many at once, and folders that open where they are

3.2 lets a tile run a script on one of your computers, with no SSH keys or
passwords kept in HOPS; lets you tick several tiles, folders and tabs and
act on them at once; opens a folder inside a folder where it sits; adds
5 tile sizes on a finer grid; and makes every list, dialog, icon and
background picker and message in HOPS look and read the same.

### Upgrading

- **Automatic.** Install 3.2 over 3.0 or 3.1 (or 2.x) with the same data
  folder and start it. Your dashboards move to the finer grid by themselves.
  A folder whose text colour your old HOPS kept but never showed may look
  different: HOPS 3.2 shows that colour, and the report names each such
  folder and where to check it. Importing an older export lists them the
  same way. A pinned copy is taken first (*Before the upgrade
  to 3.2.0* on Settings › Backups), and going back to 3.1 is a restore of it
  (see the [Installation & Deployment Guide](DEPLOY.md#upgrading-from-30-or-31)).
- **Everyone is signed out once,** so sign-ins kept in older backups can't
  be used.
- **If your old data had no admin account HOPS could keep,** the upgrade
  makes one, as a fresh install does: sign in with the password `admin`, and
  HOPS asks you to choose your own straight away. The report says so. A
  second user name an older HOPS had isn't kept: HOPS has one admin, and the
  report says whose password signs in.
- **Each picture is kept once.** Icons or backgrounds of yours that were the
  same picture become one, used everywhere the others were. The report names
  each place; nothing you see changes.
- **An old folder colour background becomes the folder's own colour,** under
  **Colour** in the folder dialog, by the upgrade and by an import of an
  older file. A folder that also had a colour of its own keeps that one, and
  the old background is removed. The report names each folder.
- **Settings your old HOPS kept but never showed are removed:** a value
  another of your choices hid, such as the pin of a note that isn't a pinned
  note, or a tile's status check settings while its status check was off.
  The report names each one; nothing you see changes.
- **The backups your older HOPS made lose your old admin password and
  sign-ins.** The upgrade removes them from the older version's own backups
  in the backups folder, so no backup can be used to sign in; everything
  else in them is kept, and the report says so. One it couldn't clean is
  named in the report, with how to delete it.
- **Going back to an older version needs no other program.** `hops reset-password`
  now also works on data an older version left (2.2.1, 3.0 or 3.1, such as
  the copy put back to go back): it gives a temporary password and the user
  name that version asks for, and changes nothing else, so that version
  opens it (see the [Installation & Deployment Guide](DEPLOY.md#rolling-back-from-32-to-310)).
- **Your earlier Discovery scans are cleared,** because HOPS 3.2 keeps only
  your latest scan or file check. Your detectors, and the tiles you added
  from scans, are unchanged, and the upgrade's report says so. To see
  what's on your network again, click **New scan** on Settings › Discovery.
- **Everything the upgrade did is in one report,** one notice dismissed
  once. It says how many things you may want to look at (*HOPS upgraded
  your data to 3.2.0 (…): 4 things to look at.*), or that there is nothing
  for you to do; click **Show the report** to see each thing, those first,
  under *You may want to look at*, and the rest under *Nothing to do*: each
  change, the dashboards it added, and any picture it couldn't keep.
  **Download** saves the report as a text file, and HOPS also writes it to
  the `reports` folder of its data folder
  (`hops-upgrade-report-<date>-<time>.txt`), which the notice names. Restoring
  a backup gives one report the same way (`hops-restore-report-…`), with
  everything the restore did. Each line says
  where (your dashboard and tab, or the Settings page), what happened to your
  things, and exactly where to click to change it, or *Nothing to do*.
  Settings still at an older default follow HOPS's new one (each listed, old
  value and new); settings you had changed yourself are kept, and one line
  says so. A detector of yours with its own picture keeps it, in your
  uploaded icons.
- **While HOPS upgrades, or applies a restore, as it starts,** a browser
  sees *HOPS is updating* and how long it has been updating, instead of a
  page that can't connect. It reloads by itself and opens HOPS once it is
  ready. A page waiting for HOPS to restart waits as long as HOPS says it is
  updating, and says so with how long so far. If that page couldn't read
  HOPS's saved port, a notice says which port it answered on, and whether a
  browser on HOPS's own port found nothing there meanwhile.
- **A 3.2 export can't be imported into 3.0 or 3.1.** They don't know its
  form, so they say *Could not detect the file format. Supported: HOPS,
  Homer, Dashy, Heimdall.* and change nothing. Import it into HOPS 3.2 or
  later.
- **An export carries what its dashboards use.** It is a JSON file with the
  dashboards and the icons and backgrounds of yours they use, with their
  categories, so they keep their names and categories in another HOPS.
- **An import's result says each thing once, by how much it matters.** It
  says what kind of file it was and what it did with each dashboard, then
  lists the rest under *Check these*, *You may want to look at* and *Nothing
  to do*, the headings the upgrade's list uses. Settings HOPS doesn't know,
  which the import doesn't keep (each named with its place, such as *"foo" (tab "Home",
  tile "Plex")*), HOPS 2 settings that
  change nothing you see, and what a Homer, Dashy or Heimdall file had that
  HOPS has no place for and that needs nothing from you no longer turn the
  result amber. Every line about another dashboard's file says what to do
  next, or *Nothing to do*. Before you import, each dashboard's row says
  what it will be called and where, and why. A dashboard put at another
  address because its own was taken says where, beside its name, and each
  picture that
  couldn't be added is its own line, saying which tiles, folders, tabs or
  dashboards used it, what they show now and what to do; one that nothing
  you imported shows is under *Nothing to do*. Before you import, *What it
  will leave out* also names the pictures the dashboards use that HOPS can't
  add, and says when the file's pictures can't be read.
- **A dashboard or tab name longer than 200 characters,** the most HOPS
  now allows, is kept whole by the upgrade and by an import of an older
  file, and listed with where to shorten it. Until it is shortened, the
  editor's **Save** and **Move or copy to…** refuse a change to that
  dashboard, name the dashboard or tab, and say where to change its name.
- The upgrade clears a few settings left over from HOPS 2 that nothing uses
  any more; nothing you see changes.
- **Backups keep one number.** The 3 backup settings become one,
  **Number of backups kept**: what your old install actually kept, its
  *Always keep the newest* (10 unless you changed it), no more than its
  *Never keep more than*. Keeping by age (*Also keep every backup newer
  than*) has gone, and the upgrade's list says so when it was on. Backups
  you made, added or that HOPS took before an upgrade, a restore or a
  factory reset start pinned and don't count. The
  first clean-up waits a day, so you can change the number first; until
  then the upgrade's list says until when, and how many backups that aren't
  pinned it would delete.
- **Older backups still work.** Backups made by 3.1 and older (plain `.db`
  files) are listed, restored, downloaded and checked as before, and their
  files are never changed. For each one that has a record of its pictures
  (3.1 kept one), the upgrade notes which version of each icon and
  background it used, so restoring it brings those back; for one without,
  the upgrade's list of changes says so. One HOPS can't read is listed as
  damaged, and the upgrade's list of changes says so too. Restoring one
  converts it to the form HOPS uses now, asks for a new admin password, as
  every restore does, and never uses the password inside it. Such a backup
  doesn't hold the backgrounds list, so after restoring it Settings ›
  Backgrounds keeps today's list, with any background its dashboards use
  added in the Uploads category, and the restore's report says so.
- **Service logs carry UTC.** Lines in HOPS's own service log (journalctl,
  docker logs) and in the HOPS helper's helper.log carry UTC, marked with a
  *Z*, where they were in the computer's own time zone.
- **Backup names now carry UTC,** marked with a *Z*
  (`hops-backup-2026-11-25_04-20-57Z_startup.db.gz`). Older backups keep their
  names, in the old server's clock, and work as before: nothing is lost.
- **Downloaded files are named in the HOPS time zone,** as the screen shows
  times: `hops-log-2026-11-22-054400.txt`, and a downloaded backup carries
  the time it was made, to the second, as its row shows it
  (`hops-backup-2026-12-05-062311.zip`).
- For scripts that call HOPS's server addresses directly: dashboards are
  read and saved in a new form. `GET /api/config` and
  `GET /api/config/dashboard/{id}` give them with `format: 1`, and
  `PUT /api/dashboards/{id}` takes one back as `{format: 1, dashboard,
  revision}`, with `dashboard` and `revision` as
  `GET /api/config/dashboard/{id}` gives them. A save in 3.1's form
  (`{schema: 3, dashboard, revision}`) is refused (409) and changes nothing:
  read the dashboard again and send it back in the new form.
  backend/README.md describes each address.

### Highlights

- **Run scripts from a tile.** Click an SSH script tile to restart a
  service, pull new images or check a disk on another computer, and watch
  what the script prints.
- **Tick many at once.** Tick tiles, folders or tabs and delete, move,
  resize or make a folder of them in one step, with one **Undo**.
- **Folders that open where they sit,** keep the size you gave them, and
  page what doesn't fit. **Fit to contents** makes a folder on a tab just
  big enough.
- **5 sizes**, from Small to Large, on a finer grid.
- **A new Sample** to explore: a calm Home tab of well-known sites, then tabs
  that show what HOPS can do, and a small Admin only dashboard. An upgrade
  adds them once, beside your own dashboards.
- **One way to choose an icon or a background.** One icon editor, one list for icons and
  one for backgrounds, **From address** for both, and your own categories.
- **All 16,900+ built-in icons now work with no internet.** Every Material
  Design and Simple Icons icon is now built into HOPS, like the Dashboard
  Icons and Font Awesome, so every icon shows on a network with no internet
  and HOPS never fetches an icon from anywhere else.
- **Iconoir is built in,** all 1,671 of its icons, beside Material Design,
  Simple Icons and Font Awesome: choose them by name (`iconoir:internet`) or
  in **Settings › Icons**, listed by Iconoir's own categories. An Iconoir icon
  you chose in an older HOPS (which fetched it from the internet) is kept when
  you upgrade, and now comes from HOPS itself.
- **Discovery recognises more,** by patterns and certificate names, can
  check every site listed in a file (your bookmarks, for example, internet
  sites included), and you can edit a result before adding it.
- **Admin only dashboards,** seen only by you, signed in, and **phones that
  show your dashboards only.**
- **Only one browser edits a dashboard at a time,** so nobody overwrites
  anyone.
- **Listen on** and **Port** are checked before they're saved, and **Restart
  HOPS** is in Settings.
- **Search every dashboard**, and every list says *Found n of m*.
- **A newer HOPS, when you ask.** About HOPS › **Check now** asks GitHub
  only when you click it. HOPS never checks by itself.
- **One time zone for everyone.** Every date and time HOPS shows is in one
  HOPS time zone, whichever phone or computer you look on, so a wall display,
  your phone and your laptop all show the same clock. HOPS takes it from the
  computer it runs on, and asks you to choose one if that computer is set to
  UTC or HOPS can't read it: **Settings › Global settings › Time zone**.
- **Pick your time zone on a world map:** in **Settings › Global settings ›
  Time zone**, click your time zone on the map (or its hour along the
  bottom); in a narrow window, choose its hour in the drop-down. Tick
  **Change the clock for summer time** under it if your clocks change, then
  click Save. The row says the hour (*UTC+1*) rather than a
  city's name, and HOPS keeps a real place's summer-time rules behind it.
  The row also says HOPS's time now in that zone (*UTC+1 · 14:02 now*).
  Point at an hour on the map to see the time there now.
  Where places on one hour change their clocks on different dates, a line
  under the tick box says so: click your own area on the map to get yours.
  The map is built into HOPS and works with no internet.

### SSH script tiles

- **Run a script on another computer from a tile.** A new tile type,
  **SSH script**, runs a script on one of your computers when you click it
  and shows what it prints, live. HOPS never holds an SSH key or a
  password. See [SSH script tiles](USER_GUIDE.md#ssh-script-tiles) in the
  User Guide, with example scripts.
- **One line to set up a computer.** **Settings › HOPS helpers › Add a
  computer** gives a line to paste on that computer (Linux, Windows or
  macOS). It installs the small **HOPS helper**, which starts with the
  computer, runs with nobody signed in and connects out to HOPS, so nothing
  on the computer listens on the network.
- **The folder is the list.** Every script in the computer's **HOPS
  actions** folder (`~/HOPS actions` on Linux and macOS, `Documents\HOPS
  actions` on Windows) can be picked in the tile dialog. Scripts run as the
  account that ran the line. A first install adds 4 harmless examples to
  try at once: *example-say-hello*, *example-system-info*,
  *example-slow-count* and *example-fails*. An update never puts back one
  you deleted.
- **The tile's settings:** **Computer**, **Script**, **When it's clicked**
  (*Run straight away*, or ask first), **Show what the script prints**,
  **Stop it after** a number of minutes or hours, and **Who can run it**.
- **Safe by default.** A new script tile starts on **Only people signed in
  to HOPS**; choose **Anyone who can see this dashboard** to let anyone who
  can open HOPS run it without signing in. A duplicate, a copy and a HOPS
  import keep the tile's setting, and a tile that doesn't say counts as
  signed-in only.
- **The run window** shows the output line by line with a timer and
  **Stop**, error lines marked, and a clear end: *Finished*, *Failed: the
  script ended with error code N*, *Stopped by you*, *Stopped after its time
  limit*, or why the end wasn't seen. Stop and the time limit end the whole
  script, including programs it started. The window keeps the last 2,000
  lines and says how much it trimmed; HOPS keeps 1 MB of each run for
  anyone who opens it later.
- **The tile shows its run:** a ring round its edge while it runs, a tick
  when it finishes, and a shake and a red edge when it fails (the red edge
  stays until the next run). Its dot shows whether its computer is
  connected, and changes within about 30 seconds without a reload.
- **Settings › HOPS helpers** shows each computer's state, system, helper
  version, account and folder, and its scripts (and the files it skips,
  with why). The scripts are asked from the computer itself, here and in
  the tile's **Script** list, and say when it answered (*as of …*); a
  computer HOPS can't reach says so, with what to do, never an old list.
  Rename or remove a computer, and copy lines to **update** the helper,
  **move** it when HOPS's address changes, or **uninstall** it (the HOPS
  actions folder is kept). A computer that tiles use can't be removed:
  **Remove from HOPS** names those tiles, each with **Locate**, so you can
  move them to another computer or delete them first. A computer added
  twice under one name is flagged on the older one.
- **Good to know:**
  - Scripts are their author's responsibility: HOPS only runs them and
    shows what they print.
  - On Windows the installing account must be an administrator, and
    scripts can't use that account's network-share passwords.
  - If the helper restarts during a run (an update, a reboot), the script
    ends with it.
  - On a Mac, keep the HOPS actions folder (and what scripts touch) out of
    Desktop, Documents, Downloads, iCloud Drive and other disks, or give the
    helper Full Disk Access. The install warns about such a folder.
  - On plain `http://` the install line and the helper's link to HOPS
    aren't encrypted, and every line says so: use `https://`, or a network
    you trust.

### Tick many at once

- **Tick boxes.** Point at a tile, note or folder in edit mode and a round
  tick box appears just inside its top-left corner, the same place on every one; on a
  touch screen they are always there. Once
  you tick one, all of them show. A plain click still selects just one, as
  before. **Tick** in a right-click menu ticks without Ctrl-click.
- **One editing bar, at the bottom.** Every editing control is in the one
  bar floating at the bottom of the screen. While something is ticked, a
  row above its usual buttons says how many and what (*3 ticked: 2 tiles
  and Services (and the 2 tiles in it)*) and offers
  **Cut**, **Copy**, **Paste**, **Move or copy to…**, **Make a folder**,
  **Size ▾**, **Status checks ▾**, **Fit to contents** (with a folder
  ticked), **Delete** and **Untick all (Esc)**. The top of the dashboard
  stays clear, nothing moves when the row appears, and its menus open
  upward.
- **Delete once.** One question names what goes, and one **Undo** brings
  it all back, ticked again, ready for your next action. Every bar action,
  and every group drop, is one **Undo** step.
- **Select everything on …** (a tab's right-click menu) and **Select
  everything in …** (a folder's) tick everything directly inside it, and say
  how many of them aren't on screen.
- **Size ▾** and **Status checks ▾** act on every ticked tile, including the
  tiles inside a ticked folder, and say what they skipped and why.
- **Make a folder** puts the ticked tiles and folders in a new folder where
  the first of them was.
- **Move or copy to…** sends them to the end of a tab, on this dashboard or
  another one. After a move to another dashboard, **Undo** brings them back
  while nothing has changed on either dashboard since; otherwise HOPS says
  why and changes nothing.
- **Drag them together.** Drag any ticked tile or folder and the rest come
  too. Hold them on a tile to make a folder with that tile first.
- **Tick several tabs** and **Move or copy to…** another dashboard,
  **Duplicate** or **Delete** them together; **Select all tabs** ticks the
  rest.
- **Delete several dashboards at once.** On Settings › Dashboards, tick
  them and click **Delete 3 dashboards**. One question names them, and they
  are deleted together or not at all.
- **Only what you tick shows a tick,** so the ticks you see always match
  the count. A ticked folder carries everything inside it, which shows no
  tick of its own while the folder is ticked.
- **Good to know:** a ticked folder carries everything inside it. Switching
  tab clears the ticks, so an action only acts on what you can see. Holding
  **Ctrl** to copy works for a group drop, but not to make a folder.
- **Known limit:** on the narrowest screens, the smallest folders can't fit
  3 or more warnings in their title bar while editing.

### Folders and sizes

- **A folder inside a folder opens where it sits,** among the other tiles,
  with its own title bar, so you never lose your place. Click an open
  folder's name to close it. One folder is open at a time inside each
  folder.
- **Folders keep the size you gave them.** Opening a folder inside one
  never makes it bigger or moves what is around it, on any screen; what
  doesn't fit goes on the next page. To show more at once, make the folder
  bigger.
- **Tiles are the same size at every level.** A tile inside 3 folders
  is as big as the same tile on the tab.
- **Every folder pages, at any depth,** with one navigator (« ‹ 1 2 3 › »).
  On the narrowest phones a very deep folder says *More tiles: minimise a
  folder above to page this one*.
- **5 sizes on one slider:** Small, Small+, Medium, Medium+ and Large,
  for tiles and for the contents of folders. Folders can be placed and
  resized in smaller steps, so they line up more closely.
- **Fit to contents** (a folder's right-click menu, or the bar) makes an
  open folder on a tab just big enough for what's in it (a folder inside a
  folder already takes the size of its contents). Each contents size has a
  smallest folder; dragging below it stops there and says why in plain
  words.
- **The most a folder inside a folder shows:** 4 × 3 tiles by default, then
  it pages. In edit mode, drag the handles on its edge to change it.
- **Each tile at its own size, or all the same.** A folder's dialog has
  **When open, its tiles are**: *Each at its own size* or *All the same
  size*. Folders from 3.1 stay all the same size, so they look as before.
- **Closed folders look like what's inside:** a 2 × 2 or 3 × 3 preview of
  small tiles and folders, or **A folder icon**.
- **Size for new tiles and folders** (Edit dashboard › Settings).
- **Dragging:** hold a tile over a closed folder to open it and drop the
  tile exactly where you want it, at any depth; hold over a folder's ›
  arrow to turn its page. Tiles and folders moved aside go directly below,
  and a folder never refuses a drop for lack of room.
- **Wide notes, and notes with shapes.** In edit mode, drag a note's right
  edge to make it wider, up to the whole row; its height follows its text.
  A note's dialog has a **Look**: *Rounded*, *Speech bubble*, *Thought
  bubble*, *Sticky note*, *Pinned note*, *Taped note* or *Index card*.
  A pinned note can have a push pin, a round pin or a flat pin in any
  colour, or a brass or silver thumbtack; a taped note's tape can go across
  the top, the top corners or all 4 corners. You can also choose which
  side a bubble's tail or bubbles are on, where a pin goes (at the left or
  right, the note can droop from it), and which corner of a sticky note is
  folded.
  The Sample shows them on its Home and Look tabs.
- **Take everything out, then delete folder** on a folder's right-click
  menu, in one **Undo** step.
- **A folder that holds folders needs a little more room,** so any folder
  inside it can open with its title bar. On upgrade, such folders that were
  smaller are made bigger once, and a notice lists them.
- **Edit mode shows what viewers see,** with the same places and pages, and
  nothing moves when you start or stop editing.
- **Phones keep your sizes:** your tiles at their sizes in fewer columns,
  instead of one long column.
- A folder's tab shows its whole name while there is room.
- **Folders start the same for everyone.** Each folder starts open or
  minimised as its **Starts** setting says, in every browser. Opening or
  minimising one while you look lasts only for that visit, and edit mode
  shows the saved state. Browsers no longer remember folders on their own.

### Status checks

- **A tile's own rules.** Each tile can have its own **Wait for an answer
  for**, which answers count as up, and text the page must contain (under
  **Status check** in its dialog).
- **A failed check says why, in plain words,** for example *Offline: no
  answer in 10 s*.
- **Status words only say what happened.** A tile whose address HOPS
  doesn't check says *Not checked*, and a site that kept redirecting, sent
  HOPS somewhere it doesn't check, or stopped partway says so, signed in
  or not, instead of *couldn't connect*.
- **Blocked status checks** also lists tiles that have their own rules.
- **A failing tile is still checked at least once an hour** (or at its own
  interval, if that is longer).
- Status dots give names more room, and Small and Small+ tiles get a
  smaller dot.
- **Check all links now** (Settings › Dashboards › Dead links) tests every
  link tile once (SSH tiles by connecting to their port), whatever its
  status-check settings, lists the ones that didn't answer and why, and
  **Turn on status checks** turns them on for the ones you tick. The
  summary says what wasn't tested. Its last results stay until the next
  check or a restart, compared with your dashboards as they are now, and
  you can filter and sort them.
- **Report rows you can act on.** Rows on Dead links, Duplicates, Check all
  links and Blocked status checks have **Locate**, **Edit…**, **Open
  address** and **Delete**, and the row updates without running the report
  again. **Duplicates** shows what a merge keeps.

### Icons and backgrounds

- **One icon editor.** Every icon (tiles, folders, tabs and detectors) is
  chosen in the same editor. Its **Browse** list is
  **Settings › Icons** itself, so the same search finds the same icons,
  Material Design, Simple Icons, Font Awesome and Iconoir included, and every one of
  them works with no internet.
- **From address** adds an icon or a background by its web address. HOPS
  keeps its own copy, so it still shows if the website changes or goes
  away. An icon or background that arrives as a web address on another
  site (an import, a restored backup, or older data when HOPS is updated)
  is copied into HOPS **once**, as that data arrives (an imported Homer
  logo, a Dashy or Heimdall icon, an older tile's icon go into **Uploads
  in Settings › Icons**, backgrounds into **Uploads in Settings › Backgrounds**). If the address is one of
  the Dashboard Icons that come with HOPS, HOPS uses its own copy. One HOPS
  couldn't copy, or whose copy is damaged, is removed (an icon shows HOPS's plain icon, a background
  what's behind it), and HOPS never tries again by itself. After an update
  or a restore, its report names each one and each place that used it, and
  says its old address is on the new **Settings › Database › Removed
  pictures**. After an import, its result says so; when the admin next signs
  in, wherever that is, a short message says so with **Open the list**, and
  a notice in Settings says how many were copied and removed, with a link to
  that page. The page lists each removed picture's old address, why, and
  where it was used, with **Download text**, **Download CSV** and
  **Delete**. A save never keeps a picture at another site's address. An icon name must
  come from a set HOPS includes (Material Design, Simple Icons, Font
  Awesome, Iconoir). An icon from any other set, which an older HOPS fetched
  from the internet, now shows its plain icon, and the upgrade's report names each
  one.
- **An import never keeps a password or key from an address.** A tile's
  address, or a picture's, from a Homer, Dashy, Heimdall or HOPS file loses
  any `user:password@` and any part that carries a key or token (such as
  `?apikey=` or `?token=`). The import's result lists each tile and picture
  this happened to, so you can add it back by hand if an app needs it.
- **Settings › Backgrounds**, a new page for your backgrounds:
  upload, rename, move between categories and delete them. Under each
  background, every dashboard, tab and folder that uses it is listed, with
  **Locate** and **Edit…** (saved straight to that dashboard, without edit
  mode), each on its own small used-by row. The background picker is this
  same list.
- **One list of icons, one of backgrounds.** Settings › Icons, Settings ›
  Backgrounds and both pickers show your own pictures and the built-in ones
  in one list, with **Search**, **Source** (All icons or All backgrounds,
  Yours, All built-in or one set), **Category** (one list; with Material
  Design or Font Awesome as Source it shows that set's own categories),
  **Sort by** (with **Best match** while you
  search), each row marked as yours or *Built-in · its set*, and
  **Manage categories** on the page; every place that uses an icon, on its own small
  used-by row with **Locate** and, for a tile, **Edit…**; and a bigger icon when you point at, Tab to or
  tap one.
- **The Edit icon window has Cancel and Save,** so you can try icons and
  back out. An upload goes straight into the **Uploads** category, as the
  line under **Upload** says.
- **Every category can have its own icon (optional):** icon, background
  and Discovery categories alike, with **No icon** as for a tile. The icon
  categories (Settings › Icons), background categories (Settings ›
  Backgrounds) and Discovery categories (Settings › Discovery › Detectors)
  share one **Add a category** form (type a name, then **Add category**) and one **Edit…**
  dialog with **Name** and **Icon**, which opens straight after you add a
  category so you can choose an icon, or leave it with none; **Edit…** replaces *Rename…*. The 3 lists are separate from each
  other, and detectors and scan results share the Discovery
  categories. A Discovery category's icon shows on scan results and on the
  folder Add to dashboard makes.
- **Every upload goes into Uploads:** on **Settings › Icons**, **Settings ›
  Backgrounds** and in both pickers, **Upload** and **From address** always
  put the icon or background in its **Uploads** category, as the line under
  **Upload** says. To move one to
  another category, click its **Edit…**. You add, change and delete
  categories on the 2 Settings pages.
- **One Manage categories button:** at the top of **Settings › Icons**,
  **Settings › Backgrounds** and **Settings › Discovery › Detectors**, it
  opens one dialog to add, edit and delete that page's categories (the
  built-in ones are listed too); the **Manage categories** link in the
  pickers opens it straight away.
- **Deleting an icon or a background in use** names every place first, each with
  **Locate**, and says what they will show instead; for an icon that
  includes the categories and detectors that show it.
  Edit mode marks any place whose icon or background is missing.
- **The name and icon are suggested from the Address.** Type a link tile's
  address (`https://` is added for you) and HOPS suggests a name and an
  icon: a known app's, a built-in icon for a well-known public site, or the
  page's own icon (saved into **Discovered** when you make the tile), and
  the page's title as the name. It never replaces what you typed, and always
  says what it did. If HOPS couldn't get or read the site's icon, it says
  so.
- **Built-in icons use their light or dark version** to suit what's behind
  them: a dark logo on a dark tile shows its light version, on tiles,
  folders, tabs, the pickers and scan results. The icon you chose is kept.
- **No icon:** a link or SSH tile can be text only. **A note can have an
  icon.**
- **Categories renamed:** the background category *Uploaded* is now
  **Uploads**, as on Settings › Icons, and *Found on your network* is now
  **Discovered** (unless you had renamed them). A category of yours with
  the same name as a built-in one, or as another of yours in the same list,
  gets its release's number added (*Other apps 3.1*), or *(HOPS 2)* when
  it came from HOPS 2, and the upgrade's list says so.
- **Every uploaded icon is in your icons.** Icons that earlier versions
  didn't list are added to **Uploads** when HOPS starts, named after the
  tile that uses them (*Uploaded icon* when no tile does), and the tile
  dialog names the icon (*Uploaded icon: Plex*).
- **Folder and tab colours work like a tile's,** with text and icon opacity
  and **No icon**.

### Discovery

- **Your latest scan, on Settings › Discovery.** The page shows your latest
  scan or file check itself, with its results, while it runs and after. It
  is kept until you start another or click **Clear** (beside **New scan**;
  it asks first), so you can start a scan now and pick from it later.
  **Re-scan** and **Edit & re-scan** sit beside the scan's line. A result
  whose address, as HOPS found it, is a tile's is marked **Added** and isn't
  added twice. A bookmark to an older scan's page opens Settings › Discovery.
- **Sites from a file.** Already have a list of your sites? Upload or paste
  your bookmarks, your reverse proxy's or DNS server's settings, nmap
  results or any text with addresses on the new **Settings › Discovery ›
  Sites from a file** page, which lists what you can use. A file you choose
  shows its start, greyed out, so you can see it is the right one; then
  click **Check file**. HOPS checks every address in it, on your home
  network or on the internet: it opens each page to read its name and
  copies its icon into HOPS, and the results show on Settings › Discovery,
  ready to add as tiles. Each address that answers with a page is a result
  of its own, even several on one site; addresses that open the same page
  (one sends visitors to the other, or both to the same place) share one
  result, and the others are listed as the same page. It checks up to 1,000
  addresses from one file, and lists the rest as not checked. A file can be as big as **Largest import
  file** (Settings › Global settings › Uploads, 50 MB unless you changed
  it). An internet site is followed through up to 3 redirects, never into
  your home network, and its security certificate is checked: one that
  isn't valid is listed by its address, with nothing used from its page,
  and says so. From a bookmarks file (or a Windows .url favourite) HOPS
  reads only each bookmark's address, never its name, folder or notes; a
  bookmark that isn't a website, such as one that runs a script, is listed
  once under **Not checked**, with why. A name that doesn't exist and a
  name HOPS got no answer about are told apart, each with what to do.
  Words that only look like a site's name aren't read: a setting's name
  (such as `server.port`), a name a hosts file or an ad-block list blocks,
  a file's name, or a container image's registry. An address on a port
  that is never a web page (such as `nas.lan:22`) isn't checked: the note
  counts it, and says to write it with `http://` in front if it is a web
  page. Nor are the DNS
  servers a DNS server asks, or a DHCP pool's first and last address; from
  Pi-hole's settings file only its local DNS records and DHCP hosts are
  read. A site nginx serves itself on a port of its own is checked at that
  port. An address that means the computer the file was written on (such
  as `127.0.0.1`, `localhost` or `host.docker.internal`) is never opened,
  and a site turned off in your proxy's settings isn't checked: each is
  listed under **Not checked**, with why. An address your file has more
  than once is treated as one, and each copy is listed with what happened
  to the first.
  HOPS never keeps the file. A note says how many
  addresses your file had and where they went, naming only the groups that
  have some; when none became a result, it says so first, and why. Each
  group opens to show its addresses, with why.
- **Your domain, on New scan.** If you also reach your sites by name
  through your own domain (through a reverse proxy, for example), type it in
  **Your domain** on **Settings › Discovery › New scan**, such as
  `example.com`. For each machine the scan finds that has a name, HOPS tries
  `https://<its name>.<your domain>/`, and links the machine's row by that
  name only when it answers with the same app as the machine's address;
  otherwise the row keeps the address. A short line under the row's address
  says which, and **Use the address instead** switches it back. The next New
  scan starts with the domain your last scan used.
- **Patterns in detectors.** Detectors can match page text, titles and
  headers by pattern, so a renamed page still matches. Pi-hole is the first
  built-in to use this. A pattern that can't work is refused when you save,
  with the reason.
- **Certificate names.** A detector can match the name on a service's
  certificate.
- **Edit… on a result** opens the tile dialog, with all of a tile's
  settings, before you add it, and **Add *n* to dashboard** replaces
  *Promote*. When the site has its own icon and you choose another, **Use
  the page's own icon** puts it back. Each category's tiles go in a folder
  named after it.
- **Your own Discovery categories,** with **Manage categories** on Settings ›
  Discovery › Detectors. Deleting one that is in use first asks where its detectors
  and results go.
- **Customised built-ins aren't left behind.** If a release changes a
  built-in detector you customised, HOPS flags it, with **Compare**, **Keep
  mine** and **Reset to built-in**.
- A scan says *Checking 254 addresses…* and, in plain words, what it may
  have missed; it uses the icon a page names, and never uses a placeholder
  title such as *Loading..* as a name. Scans are quicker on big networks.
- **Only things you can open.** Discovery lists only web pages and sign-in
  pages, from a scan or from your file. An address that answers with
  anything else (an error, data such as JSON, or not as a web page at all)
  isn't listed. The scan's results say how many, and **Settings › Discovery ›
  Diagnostics** shows each one under **Not listed**, with why.
- **Scans check your router's page.** A Light or Thorough scan finds the
  gateway of the computer it runs on (such as `192.168.1.1`) and tries the
  ports routers use, 80 and 443 first, even when it is outside the range you
  scan. Its
  rows say *Your router (this computer's gateway)*, and Diagnostics says
  which ports answered, or why none did. In Docker, the gateway is the
  Docker host, and HOPS says so.
- **No router missed because its firewall stays silent.** A scan asks only
  the ports that answered, so a firewall that never replies on closed ports
  no longer uses up the time HOPS gives each machine. A machine that still
  takes too long is never dropped: its pages that answered are listed, every
  other open port is under **Not listed** in Diagnostics with why, and the
  scan's results say that HOPS ran out of time on some addresses. A page
  that sends visitors to the same machine on another port (such as `http`
  to `https://192.168.1.10`) now says so, not "another address".
- **Slow machines are checked in time.** HOPS checks a few apps on each
  machine at a time, asks each page once, and stops asking a port that has
  stopped answering, so a NAS or a mesh router that answers slowly no longer
  runs out of time. It no longer waits for the rest of a "page not found"
  answer it doesn't need, which some NAS boxes keep open for seconds. If one
  still does, the scan's results name it, with a
  link to Diagnostics › **Ran out of time or stopped answering**.
  **Clear** is off while a scan runs: cancel it first, then clear it.
  **Cancel scan** now works on a scan that is still starting, and a scan HOPS
  had stopped working on is marked as failed, so it never shows as running
  for ever.
- **Discovery recognises HOPS and PiGallery2,** on any port, and
  **Immich** by its own answer. A site behind a sign-in or error page is named after its host,
  never after the error (such as *401 Authorization Required*).
- **Unknown sites say their port.** A site HOPS can't name from its page is
  named after its machine and port, such as *home_assistant (port 1880)* or
  *192.168.1.11 (port 8000)*, so it no longer reads as if it were that app. A
  real page title still wins. The tile dialog's address lookup does the same.
- **TP-Link switches are no longer mistaken for Deco mesh nodes.** A TP-Link
  switch's sign-in page is named *TP-Link switch*; a page that only mentions
  TP-Link in its footer is named like any other unknown site.
- **OPNsense is recognised on any port.** An OPNsense sign-in page on a port
  such as 8443 is named *OPNsense* (Network), not just an unknown site.
- **Open sits inside the Tile address box on scan results.** The small open
  icon at the right end of the box opens the address in a new tab (a copy icon
  stands there for addresses a browser can't open), instead of a button below.
- **No more "This site's icon couldn't be read."** on scan results and in
  Diagnostics. A site with no icon is normal: its row shows a plain
  placeholder that says "This site has no icon" when you point at it.

### Search and lists

- **Search finds tabs, folders and tiles on every dashboard,** with a
  **This dashboard** / **All dashboards** switch and **All**, **Tabs**,
  **Folders** and **Tiles** chips with counts. A dashboard that couldn't be
  loaded is named, with its own **Retry**, so a search never looks complete
  when it isn't. **Locate** shows where each one lives.
- **Every list works the same way:** a search says **Found n of m** beside
  it; a long list pages once it holds more than 25, with **Rows per page**
  (remembered in this browser); a search with no results says *Nothing
  matches …* with **Clear search** or **Clear filters**; **Tick all** reads
  **Tick all shown** while the list is narrowed; and a long list of
  categories is a **Category** drop-down.

### Dashboards, editing and settings

- **Only one browser edits a dashboard at a time.** Another browser is told
  who has it (*'Lab' is being edited in another browser (Chrome on
  Windows, since 10:42). Save or discard there first.*). **Take over
  editing** takes a dashboard left open somewhere, and that browser keeps
  its unsaved changes. Restore and factory reset are refused, with the
  reason, while a dashboard is being edited.
- **Logs for your log tools.** Settings › Logs › **Download JSON**
  saves the lines as one JSON file, and **Send logs to a syslog server**
  (Settings › Global settings) sends them to your own syslog server over
  UDP, TCP or TLS, checking a TLS server's certificate (add your own
  server's certificate to the list to trust it). It is Off until you save
  a server and On while one is saved; clearing the server turns it Off.
  Until a server is saved, the other rows can't be changed, and their
  names say why.
  **Send a test line** is a row of its own, just under **Server**: it says
  whether it worked, and Settings › Logs says how sending is going. Secrets are never sent or saved, including a password
  or token inside a web address.
- **Default (…) and Reset to default.** On Settings › Global settings, a
  setting you have never changed says **Default (…)** beside its name, and
  gets a better default if a later HOPS has one. A value you save stays
  yours, even when it is the same number as the default. **Reset to
  default**, then **Save**, goes back to HOPS's default: nothing is saved
  for the setting, and it says **Default (…)** again. A setting you have
  changed or saved says **Changed (default …)** in the same place, so the
  default is always beside the name; the small print under a row gives only
  the range.
- **Restart HOPS** (Settings › Global settings) lists the saved settings it
  will put in use, restarts, and tells you whether everything you saved is
  now in use. **Other ways to restart HOPS** gives the command for the way
  you installed it.
- **Listen on** (*Every network connection* or *This computer only*) and
  **Port**: HOPS tries a new port before saving it, refuses one another
  program is using, and refuses a choice that would lock you out. If it
  can't use them when it starts, it goes back to the last ones that worked
  and says so.
- **Date and time style:** every date and time looks the same way (*18 Nov
  2026, 14:02*), in the HOPS time zone (Settings › Global settings › Time
  zone). Times are to the minute, except in Settings › Logs and for backups,
  which always show their seconds (*18 Nov 2026, 14:02:33*). Choose another for everyone in Settings › Global settings › Look &
  motion.
- **Check for a newer HOPS when you ask.** About HOPS › **Check now** asks
  GitHub (sending nothing about you), says what it found and when, and
  links to what's new. A dot on ⓘ tells a signed-in admin. It also says when
  this HOPS is newer than GitHub's latest.
- **The tabs stay at the top while you scroll,** with the Recently used row
  (only the tabs on a short screen). Turn it off in Settings › Global
  settings › Look & motion.
- **Animations** (Settings › Global settings › Look & motion: On, Always or
  Off, for everyone): tabs slide in, what changed after Undo glows briefly,
  tiles fly into folders, a copy pulls away from its original, and **Copy**
  buttons show a tick. They are slower and smoother, so you can follow what
  moved.
- **Dashboard order and Tab order** are lists: move buttons, drag, tick
  several (**Tick all**) and move them together, **Sort by name**, and one
  **Save**. Dashboards are ordered on Settings › Dashboards itself. **Tab
  order** is one dialog, from a dashboard's row in Settings › Dashboards or
  a tab's right-click menu in edit mode; in edit mode you stay editing and
  its Save is one step you can Undo.
- **Duplicate a whole dashboard** from Settings › Dashboards.
- **A numbered name always fits.** When **Save as a new dashboard**, or
  **Keep both** in an import, adds a number such as *(2)* to a name near
  the 200-character limit, HOPS shortens the name's own part so the number
  fits, as **Duplicate** does.
- **One Edit dashboard dialog** from Settings › Dashboards and from edit
  mode.
- **Add to HOPS** picks where the tile goes in a tree of your dashboards,
  tabs and folders, and its bookmark has its own page under Settings ›
  Dashboards.
- **Export says what it exports.** **Export dashboards** in edit mode and on
  Settings › Dashboards is the same dialog; it says your unsaved changes
  aren't included, and why an export failed.
- **Copies are named one way:** *<name> (Copy)*, then *(Copy 2)*. A move
  never renames. After **Duplicate** or **Paste**, the page scrolls to the
  copy and highlights it.
- **Cut shows what's cut**, dimmed with a dashed edge, and edit mode keeps
  your place when you turn it on or off.
- **Global settings, regrouped:** Server, Sign-in & security, Look &
  motion, Uploads, Editing, Status checks, Discovery, Backups and Advanced.
  A setting that can be turned off (**Sign out when unused for**, **Leave
  edit mode after**) is a tick box; your settings don't change. Units sit
  after the number.
- **Settings are picked up when you come back to a tab.** A setting saved in
  another tab or browser shows when you return, with no reload. If HOPS
  can't be asked at that moment, a note says the page may be out of date.
- **Phones show your dashboards only.** The top bar has a **☰** menu for
  text size, theme, Help and About HOPS; Settings, editing and signing in need a
  tablet or computer, and a phone that was signed in is signed out.
- **Help and About HOPS for everyone.** People who aren't signed in have
  **Help** and **About HOPS** in the top bar too. When the top bar runs out
  of room, a **☰** button holds Help and About, as on a phone, instead of
  hiding them. Newer versions (the line, **Check now** and the dot) and the
  data folder stay for the signed-in admin. If About can't reach HOPS, it
  says so with **Retry**.
- **Admin only dashboards.** Tick **Admin only** in Edit dashboard ›
  Settings, and HOPS never shows that dashboard, its tiles or its address
  to anyone who isn't signed in.
- **Text size and theme in Settings too,** and **Theme settings** previews
  each choice as you click it (**Cancel** puts back what you had).
- **After a restore, Settings › Backups shows what really happened,** and a
  restore that is still waiting has **Restart HOPS now** beside **Cancel the
  restore**.
- **HOPS checks its own database** when it starts and before every backup,
  and **Check database**, on its own page, **Settings › Database**, runs the
  full check. A damaged database is never backed up, and no older backup is
  deleted while it is damaged, so a good backup is always there to restore; a
  red notice says so and which backup to pick. Each problem in your saved
  dashboards is listed at its place (dashboard › tab › folder › tile), with
  **Locate** and **Edit…**, and says what it does and what to do: a tile or
  folder that overlaps another, for example, stops a change to that
  dashboard being saved until you move one of them; one that only a restore
  can put right says which backup to restore. Picture files nothing uses are
  counted, with **Delete leftover pictures** on Settings › Backups. What
  Settings › Backups lists for you to look at (a backup with no file, files
  in the backups folder that aren't in the list, copies of the database HOPS
  set aside, old files) is said in an information card: worth knowing,
  never a problem with your database. Files in HOPS's pictures folder that
  HOPS didn't make, and detectors you kept of a built-in this release
  doesn't have, are said on the saved-data line, with what to do, if
  anything. Check database never changes or deletes anything by itself.
  While **Check database** runs, a bar shows which part it is on,
  and under every result **What was checked** lists each part (the database
  file, HOPS's tables, the links between records and your saved data) with
  its own result and counts, such as how many dashboards, tabs, folders and
  tiles were checked.
- **Settings › Backups, made clear.** The page says in a few short lines
  what a backup holds (your dashboards, tabs, folders and tiles, your icons
  and backgrounds and their categories, Discovery and its categories, and
  every Global setting) and what it never holds (the admin password, who is
  signed in, or the theme, which each browser keeps), when HOPS takes one
  (when it starts, before each change is saved, and before an upgrade, a
  restore or a factory reset), and what the down-arrow button (**Download**) gives. Each backup's row
  shows when it was made, what made it in plain words (*When HOPS started*,
  *Before a change*, *You made it*, *Added from a file*, *Before a restore*,
  *Before a factory reset*, *Before the upgrade to 3.2.0*) and its size.
  Every upgrade backup has that one name; ones made by 3.0 and 3.1 read
  *Before the upgrade to HOPS 3* (the move from HOPS 2) and *Before the
  upgrade to 3.2*.
- **A safety backup before every upgrade.** The first time a newer HOPS
  release starts on your data (3.2.0 to 3.2.1 or 3.3.0; test builds of the
  same release don't count), it backs the data up before it changes
  anything, and pins that backup (*Before the upgrade to* the new release
  number). One upgrade makes one: when the data also needs converting (from
  HOPS 2, or a 3.0 or 3.1 layout), this is the backup before the
  conversion. If it can't be made, a notice says why, nothing is converted,
  and HOPS tries again each time it starts. Restarting the same release
  makes none.
- **Pin a backup to keep it.** "HOPS keeps every backup you pin, plus your
  newest N others", where N is **Number of backups kept** (100 by default).
  The pin on the right of each row keeps a backup until you delete it, and a
  pinned one doesn't count towards the number. A pinned backup says
  **Pinned** beside its time, and its pin button is filled in. Backups you make or add, and
  the safety backups before an upgrade, a restore or a factory reset, start
  pinned. A new backup is always made; **Clean up now** shows only when it
  would delete something, and says how many deleted pictures go with it.
- **A backup never holds the admin password.** **Restore** asks for a new
  one, twice, and the restored HOPS has it from its first moment. A backup
  added from a file loses any password it held.
- **Backups take about a sixth of the room:** new ones are stored
  compressed. To put one back by hand when HOPS can't start,
  `hops unpack-backup <file>` unpacks it beside itself, as
  `unpacked-<its name>.db`, which the Backups page doesn't list (see the
  Installation & Deployment Guide).
- **Backups carry the backgrounds list** (your backgrounds and their
  categories), and a restore puts it back.
- **A restore keeps today's list of backups and their pins,** and the icons
  and backgrounds you added since the backup: they stay on Settings › Icons
  and Settings › Backgrounds, in their categories. Ones you deleted since
  come back. Once HOPS is back, the restore's report names, in an upgrade
  report's words, each icon or background whose picture was in neither the
  backup nor HOPS's data folder (it is removed) and each tile, folder, tab and
  dashboard that used it, by dashboard, tab, folder and tile; it now shows the
  plain icon, or what's behind it for a background.
- **A deleted icon's or background's address answers "not found",** as in
  3.1, although HOPS keeps its file while a backup uses it; a restore that
  brings it back serves it again.
- **A restore that fails when HOPS restarts says which backup and which
  step,** and what to do (Settings › Logs has the technical reason), and HOPS
  goes on with the data it had. The backup's unpacked copy is listed on
  Settings › Backups as *Restore that failed kept from …*, with the down-arrow button
  (**Download**) and the bin button (**Delete**). Restoring a backup an older HOPS made says, while HOPS
  restarts, that converting it can take a few minutes. A restore goes ahead
  even when HOPS can't read today's admin name or list of backups, and says
  so.
- **Every backup is checked:** right after it is made (one that fails its
  check isn't kept, and the notice says so), and by **Check database**,
  whose **What was checked** list now has a fifth line, **Backups**. A
  damaged backup says so on its row, can't be restored or downloaded, and is
  never deleted by HOPS.
- **A download says what it holds:** the backup, and the icons and
  backgrounds you added that it uses; it also holds any password or key
  typed into a tile's address, so keep it private.
- **Add a backup from a file** (on **Settings › Backups**, where *Upload a
  backup* was) says plainly that it only adds the backup to the list:
  nothing is restored until you click the circular-arrow button
  (**Restore**) on its row. The backup it adds
  is pinned. A file holding the same data as a backup already in the list,
  whatever its name, is refused, naming that backup, and nothing is added.
  A `.zip` with a picture missing or broken is added without that picture,
  and says so; one whose data is missing or damaged is refused.
- **Nothing in the backups folder is hidden.** A backup file there that
  isn't in HOPS's list of backups is listed below the backups by its file
  name, with the down-arrow button (**Download**, to add it back with **Add a backup from a file**)
  and the bin button (**Delete**); a backup whose file isn't there says so on its row,
  and what to do if you only moved it; a missing backups folder is a notice
  at the top of the page; and a picture file HOPS couldn't delete is counted
  with the leftover pictures, which **Delete leftover pictures** removes in
  one go, saying any it couldn't and why.
- **Old files HOPS no longer uses are listed.** At the end of Settings ›
  Backups, *Old files HOPS no longer uses* lists each file an older HOPS
  kept in its data folder and each temporary copy HOPS couldn't remove, with
  its name, the folder it is in, its size and the bin button (**Delete**).
  HOPS never deletes them by itself, and every line of the upgrade's report
  about such a file points there. An old icon or background HOPS has no copy
  of its own is marked *may be the only copy*, with the down-arrow button
  (**Download**), so it can be added again with **Upload icons** or
  **Upload backgrounds**. The download is named after the picture's name
  where HOPS still knows it (*Router.png*); where it doesn't, its row says
  to rename it after uploading it. A picture only
  an older backup used has no **Download**: a restore never uses it.
  Deleting one that is already gone just takes it off the list; one that
  can't be deleted says why and what to do.
- **HOPS tidies up after itself.** A temporary file HOPS left in its
  backups, pictures or data folder when it stopped partway (through a
  backup, an upload or download, adding a picture, or a restore) is removed
  the next time it starts; nothing else there is touched. One it can't
  remove is a notice and a line on Settings › Backups, saying which folder
  and what left it, and HOPS tries again at the next start.
- **Each picture is kept once.** Uploading or adding an icon or background
  HOPS already has uses the one it has, and the message names it (*This
  picture is already in Settings › Backgrounds as "Lake"; HOPS used that
  one*).
- **A new Sample:** 2 dashboards, **Sample 3.2**, a tour of what HOPS 3.2
  can do on 5 tabs (Home, Homelab, Tiles, Folders and Look), and **Admin
  tools 3.2**, which only you see when signed in. A fresh install starts with
  them, an upgrade adds both once, beside your own (a name already taken
  gets the next free one, such as *Sample 3.2 (2)*), and says so in one line
  of its report; a factory reset brings them back. Their status checks are off for each whole
  dashboard, so the Sample contacts no site by itself; its notes say how to
  turn them on.
- **The new HOPS icon:** the HOPS rabbit under 3 hop cones. Reinstall
  HOPS on your phone to get it.
- **A smaller download:** about 62 MB instead of 91 MB (for a 64-bit PC).
- **Big transfers finish on slow links:** backups, imports, exports and
  icon and background uploads get the time their size needs.

### The same everywhere

- **Words:** plain sentences that say what happened and what to do, in
  HOPS's own words (dashboards, tabs, folders and tiles), never raw error
  text. Anything HOPS comes with is **Built-in**, anything you made is
  **Yours**, on and off is always **On** / **Off**, and failures start
  *Couldn't …*. **Locate** goes to a tile, folder or tab everywhere and marks
  where it landed.
- **Buttons:** **Edit…**, **Retry**, **Cancel**, **Save** and **Delete**
  each have one icon, word and look; a button you can't use is dimmed;
  **Cancel** comes before the action.
- **Dialogs:** one look with a title bar and an icon, closed with the **×**
  at the top right or Escape; 4 sizes; buttons at the foot. Every delete
  question is a normal dialog that names what goes (*Delete "Home"?*).
  Every edit dialog's title names what you are editing (*Edit dashboard:
  Sample*, *Edit tab: Home*, *Edit tile: Jellyfin*, *Edit note: About these
  tiles*, *Edit category: Servers*, *Edit icon: plex*, *Edit detector:
  Proxmox*); a long name is cut short with …, and pointing at it shows it all.
- **Fields:** one look, following your text size; the same colour
  swatches everywhere; a number out of range is refused with the range,
  never quietly changed.
- **Lengths of time** read one way everywhere, on screen and in HOPS's
  messages, largest unit first: *No reply in 15 seconds*, *1 minute 30
  seconds*, *1 day 6 hours*.
- **Links are underlined** everywhere.
- **Notices and errors** follow your theme. A list that can't be loaded
  says which and why, with **Retry**. *Can't reach the HOPS server* is one
  notice, and the connection dot shows *HOPS is slow to answer* in amber,
  with **Retry**, when HOPS answers late.
- **Settings pages** share one layout, and the browser tab names the page.
  Every setting, on Global settings and in Edit dashboard › Settings, has
  the same row: its name and what it does on the left, its control on the
  right. A setting you can't change for now stays readable: its box is
  dimmed, and its name says why (*Port — only used while sending is On*).
- **Sliders** are compact, with a word at each end and a hint close to the
  track, and every background option says what it does.
- **Editing and Settings need a window at least 720 px wide.** In a
  narrower window you stay signed in and see every dashboard, Admin only
  ones included; the pencil and the gear are hidden, and the greyed-out
  button in the pencil's place says *To edit or open Settings, make this
  window at least 720 px wide.* when you click, tap, point at or tab to it.
  An iPad mini held upright can still edit.

### Fixed

- **What a backup holds is said truly.** 3.1's notes and its export dialog
  said the theme is in a backup; it isn't: each browser keeps its own.
- **A backup that fails says which one,** in plain words, for every kind of
  backup. Before, a backup HOPS made by itself, or one added from a file,
  could show its file-name tag instead.
- **Imports from Homer, Dashy and Heimdall list everything they leave
  out,** one line each, starting *Not brought in:*, with what to do where
  there is something to do. Before, tags, themes, header links, Dashy's
  status checks and Heimdall's icons were dropped without a word. Folder
  icons HOPS can draw now come across, a closed Dashy section stays
  closed, and a Dashy tile of grouped links becomes a folder. A Dashy tile
  keeps its status check, **On** or **Off** as Dashy had it (**Off** where
  Dashy didn't say), and a Dashy icon such as *hl-pihole* finds HOPS's
  built-in one. Homer's and Dashy's tile colours come in as the tile's
  **Colour**, as Heimdall's do; a colour HOPS can't read, from any of the
  3, is listed with the tile or folder it was on.
- **A restore can't be undone by an old editor.** An edit left open in
  another browser before a restore or factory reset can no longer save over
  it.
- **No lost edits from Settings.** Saving a dashboard from Settings while it
  is open in edit mode is refused with the reason, and if the dashboard you
  are editing is deleted elsewhere, you can keep your changes as a new
  dashboard.
- **A good sign-in no longer counts against the limit:** only failed
  sign-ins count.
- **A new password is checked the same way on the page and by HOPS.** The
  page now counts its characters as HOPS does, so a password HOPS would
  refuse (4 emoji, say) is refused before you save, and the rule reads
  *8 to 72 characters (fewer if it has accents or emoji)*.
- **A link to a group on Global settings stays on that group** while the
  page finishes loading, instead of jumping away from it.
- **Built-in backgrounds** that showed another background or didn't match
  their names have their own, right backgrounds and clearer names. Places
  already using them are unaffected.
- **Slideshows saved by 3.0.0 with "fade"** no longer show a warning.
- **A scan interrupted by a restart** is marked failed instead of
  *Pending* for ever.
- **A broken custom detector** shows a warning on the scan instead of
  vanishing from it.
- **A built-in detector switched off is really off.** Before, scans used
  HOPS's own version of it instead. Every detector now has **Turn off** and
  **Turn on** on Settings › Discovery › Detectors, built-in ones too, and one
  that is Off is dimmed and marked **Off**. **Reset to built-in** and
  **Reset all to built-in** keep a detector you switched off Off.
- **A folder stored smaller than its contents need** no longer stops you
  saving other changes to its dashboard.
- **A selected tile's outline** shows on every theme, gradient ones too.
- **With a folder and a tile inside it both selected,** actions act on the
  folder once.
- **Locate in edit mode** no longer says a tile's tab is gone while the
  editor is loading, and **Duplicate in the tab dialog** can't drop changes
  you made in the dialog.

### Removed

- The icon picker's *Recently used* category: use **Search** or **Sort by**
  instead.
- The separate Dashboard order page: the Dashboards list orders them (its
  old address opens the list).
- Detectors no longer recognise a service by its site icon (the favicon
  hash). A detector of yours that matched only that says so on Settings ›
  Discovery › Detectors, and scans skip it until you add another rule.
- The list of past scans on Settings › Discovery, with each scan's
  **Label**, **Delete** (now **Clear**) and a re-scan's comparison with the
  scan before (*Since previous*, and **New or changed**, **All** and
  **Gone**). HOPS keeps your latest scan or file check, on Settings ›
  Discovery itself, and **Re-scan** shows what is on your network now.
- **Use as folder colour** in the folder dialog. The upgrade and every
  import turn an old folder colour background into the folder's own colour,
  so no folder has one to move. Choose a folder's colour under **Colour** in
  the folder dialog.
- Settings HOPS kept but never showed. A setting another of your choices
  hides (a note's pin once it isn't a pinned note, a header's own title text
  while the header shows the dashboard's name, a tile's status check
  settings while its status check is off) is no longer kept: **Save** leaves
  it out, and its message lists what it left out. Until you save, choosing
  the first option again, or **Undo**, brings it back.
- Scans no longer guess app names under your home domain: it made scans
  much slower and added almost nothing an address scan doesn't find. If your
  apps sit behind a reverse proxy, use Sites from a file.
- **Ctrl+]** and **Ctrl+[** (bring forward, send back) in edit mode. Tiles
  and folders never overlap, so there is nothing to bring forward or send
  back; the keys now do nothing in HOPS.
- For scripts that call HOPS's server addresses directly: the address that
  saved one dashboard's own settings (`PUT /api/dashboards/{id}/settings`)
  is gone. Send the setting changes with the dashboard instead, as `settings`
  in `PUT /api/dashboards/{id}` (backend/README.md shows how). Reading them
  (`GET`) still works.
- For scripts that call HOPS's server addresses directly: the address that
  added an icon from a JSON description (`POST /api/icons`) is gone. Add
  icons on Settings › Icons (upload one, or add one from an address), or
  with `POST /api/icons/upload`.
- For scripts that call HOPS's server addresses directly: the address that
  read one detector (`GET /api/discovery/detectors/{id}`) is gone. Use the
  list instead (`GET /api/discovery/detectors`), which has every detector.

### Security

Security fixes from a full security review of HOPS. Upgrading is
recommended.

- **Every request has a size limit**, and the sign-in form a small one.
- **People who aren't signed in see less.** A status check's reason is a
  short plain phrase without addresses, a tile's own status rules aren't
  sent to them, and for a signed-in-only script tile neither are its
  computer, script and time limit. With **Show what the script prints**
  off, a run's output is never sent to anyone. HOPS's notices are shown
  only to people signed in.
- **No private details in an offline copy.** A browser signed in to HOPS
  keeps no offline copy, and drops one it had; visitors' browsers keep
  theirs. About HOPS says *Off while you're signed in*.
- **The HOPS helper is harder to tamper with.** Installs and updates check
  the download before running it, in a folder only the administrator can
  change. On Linux and macOS the helper won't run a script, or use a HOPS
  actions folder, that other users can change, and it runs at most 16
  scripts at once.
- **Tighter limits.** One home network can't get round the sign-in limit by
  using many addresses, and the helper's install and uninstall lines, a
  helper's reports and the tiles' status dots now have limits too.
- **Errors in words.** Pages anyone can open answer a fault in words, never
  with internal error text.
- **Backups never hold a sign-in;** restoring one signs everyone out.
- **Built with Go 1.27.4**, which includes Go's own security fixes.

## [3.1.0] - 2026-11-04 — Move dashboards between installs, and one look everywhere

3.1 lets you move dashboards between HOPS installs in one file, choosing
what to import; choose the text colour on tiles and tabs; describe folders;
hide the edit buttons from visitors; and keep using HOPS when the server
can't be reached. It also makes the whole app look and read the same
everywhere, and turns many quiet failures into clear messages.

### What you'll notice
Most of this release is about making HOPS easier to read and quicker to
learn. A few things look different after upgrading, and each one is there
for a reason:
- **Text you can read on any colour.** Tiles, folders and tabs now use black
  or white text, whichever is clearer on the colour you picked, so a pale
  tile no longer has faint white text. Some of your coloured tiles and tabs
  may switch to black. If you'd rather keep white, set **Text colour** to
  *Light* in the tile's or tab's dialog.
- **Buttons you only learn once.** Save, Discard, Undo, Redo, Cancel and
  Delete look and read the same on every page, in every dialog and in the
  edit toolbar, and deleting is always red. Before, the same action could be
  "Revert" in one place and "Discard" in another, or "Save order" here and
  "Save changes" there.
- **Dialogs laid out the same way.** The tile, folder, tab and dashboard
  dialogs have the same sections, in the same order, with the same names.
  Once you know one, you know them all.
- **Export and backup each do one clear job.** Export (in the top bar or
  Settings › Dashboards) moves dashboards: it saves them with their pictures,
  ready to import elsewhere. A backup (Settings › Backups) saves everything,
  settings and theme included. The top bar's export used to blur the two.
- **You can see which tab you're on while hovering.** A coloured tab now
  shows hover with an outline instead of brightening, so it keeps its
  colour.
- **HOPS is easy to spot on your phone.** The home-screen and browser-tab
  icon now uses the same bunny and hop cones as the logo in the top bar.
  Reinstall HOPS on your phone to get the new icon.

### Added
- **Move all your dashboards to another HOPS in one go.** **Export all**
  saves every dashboard in one file, ready to import on another install. Find
  it on Settings › Dashboards, or in the top bar's export dialog, which now
  saves the same file. It holds dashboards only: for settings, icons and the
  theme, use a backup (Settings › Backups). Import reads this file as well as
  a single-dashboard export.
- **Choose what an import does before anything changes.** Import first lists
  the dashboards in the file. For one with the same name as one you have,
  pick **Replace** (yours is swapped for the file's), **Keep both** (the new
  one becomes "Name (2)") or **Skip**. Any other can be added or skipped, so
  you can take just part of a file. Replace keeps your dashboard's address, so
  links and bookmarks still work. Afterwards a summary says what was added,
  replaced, renamed and skipped.
- **Keep the top bar tidy for people who aren't signed in.** A new setting,
  **Show the edit and Settings buttons when signed out** (Settings › Global
  settings › General), is on by default. Turn it off and visitors don't see
  the pencil or the gear until you sign in. To sign in while they're hidden,
  go to `/settings` on your HOPS address, so bookmark it: it always asks for
  the password. An installed HOPS app always keeps the gear, since it has no
  address bar. If HOPS can't read the setting, the buttons show. This only
  hides buttons: who can sign in and what they can do stay the same.
- **A minimised folder can show its own icon.** In a folder's dialog,
  **When minimised, show** lets you choose **Icons inside** (a preview of
  what's in it, as before) or **Its own icon** (the icon you gave the folder).
  If the folder has no icon yet, it keeps showing the icons inside, and the
  dialog says so.
- **Choose the text colour on tiles and tabs,** as you already could on
  folders. **Text colour** in the tile and tab dialogs offers Auto, Light and
  Dark, and warns you when the text would be hard to read.
- **Give a folder a description,** as you can a tile. It shows when you hover
  over the folder.
- **Duplicate a tile from its dialog,** as you can a folder. In both dialogs,
  **Duplicate** waits until you've saved your changes, so the copy is never of
  a half-edited item.
- **See what you typed in a password box.** Every password box has an eye
  that shows or hides what you typed, in every browser. It goes back to dots
  when you submit.
- **Signing in asks only for the password.** HOPS has one admin, so the
  **Sign in** window, and the page HOPS shows when it can't start, ask only
  for the admin password: there is no user name to type, whatever your admin
  was called before. Your browser can still save and fill the password.
  `reset-password` prints just the temporary password.
- **Find out whether this browser can open HOPS when it's unreachable.**
  About now shows **Offline copy**: whether this browser holds a copy of HOPS
  for when the server can't be reached, and if not, why not. If the copy
  can't be saved, HOPS says so on screen instead of keeping quiet. Browsers
  only allow the copy on `https://` addresses and `localhost`; see HTTPS in
  DEPLOY.md.

### Changed
- **Buttons you only learn once.** Save, Discard, Undo, Redo, Cancel, Close,
  Delete, Duplicate and Reset to default each have one icon, one word and one
  style on every page, in every dialog and banner, and in the edit toolbar.
  Delete is the same red everywhere, disabled buttons look the same, and a
  hovered button stays readable in every colour theme. Tab order now says
  Undo, Discard, Save, and Global settings says Discard instead of Revert.
- **Save is always in the same place,** so you don't have to look for it:
  Cancel, then the main action, at the right-hand end. In the edit toolbar,
  the add buttons and Dashboard moved to the left and Save to the right. On a
  phone, Save stays in view while the toolbar scrolls. Each setting in
  Settings, the dashboard list, Add to HOPS and renaming an icon category
  follow the same layout.
- **Dialogs read the same everywhere, so there's less to learn.** The tile
  dialog now has the folder dialog's sections, order and words: Colour,
  Display, Status check, Move or copy. The tab dialog has a Colour section
  like theirs (Name, Icon, Background opacity). The same thing has the same
  name in each: "Subtitle/Description" is now "Description", a folder's
  "Opacity" is "Background opacity", the slider for a folder's background
  picture is "Picture opacity", and the colour picker is "Colour" in every
  dialog. Titles, buttons and labels are in sentence case throughout ("Add
  tile", "Export dashboards", "Text colour"). The top bar's export dialog is
  now "Export dashboards" and says what an export holds, and that settings
  and the theme are in Backups.
- **Text stays readable whatever colour you choose.** On a coloured tile,
  folder or tab, Auto now picks whichever of white or black is easier to
  read. Before, tiles and tabs always used white and folders used another
  rule, so the same colour could give different text. Some of your tiles and
  tabs now show black text; set **Text colour** to Light to keep white.
- **Hover over anything to see what it is.** Hovering a tile or folder, or
  moving to it with the keyboard, shows one popup: its name in larger text,
  then its description, then any notes such as the away address. Before,
  tiles showed the browser's small tooltip (the description, not the name)
  and folders showed nothing.
- **A dashboard opens sooner when you have many.** Opening a dashboard loads
  only that one; the others arrive in the background. HOPS shows that they
  are still loading, and if they can't be loaded it says so, with **Retry**.
  With 100 dashboards of 1,000 items each, the first tile appeared about 52%
  sooner on a mobile connection (1.2 s instead of 2.5 s), with 74% less to
  download first. With one dashboard, or a handful, it's as quick as before.
  Editing, exporting and the pencil wait until every dashboard has loaded,
  and say so.
- **Tiles make better use of their space.** The name sits at the top and the
  icon fills the rest, with room kept for one line of description, so tiles
  in a row line up whether or not they have one. Minimised folders follow the
  same rule and their icons fill the space. A minimised folder with a tab
  shows its name in the tab, as it does when open; a Rounded folder, or one
  too small for a readable tab (Small folders included), shows its name at
  the top like a tile. A long one-word name shrinks to fit, a joined-up name
  such as "HomeAssistant" breaks at its capital ("Home / Assistant") rather
  than mid-word, and small names can take two lines.
- **A folder inside a folder always opens fully.** Before, a sub-folder that
  didn't fit in its outer folder said "Not enough room", and someone just
  viewing couldn't fix that. Now the outer folder is drawn taller, up to about
  one screen, and whatever is below moves down; past that, the page bar pages
  through the rest. Only what you see changes: your saved layout stays as it
  is. An empty sub-folder now says "Empty folder".
- **Global settings are easier to scan.** Every setting has its description
  on the left, then the control, then Reset to default, Discard and Save
  beside it. Boxes are sized to what goes in them: the port box fits five
  digits.
- **Reordering works the same for dashboards and tabs.** Settings ›
  Dashboards and Tab order both have large, clear buttons to move to the top,
  up, down and to the bottom. Dashboards gained the top and bottom ones.
- **The tab bar is easier to use by touch and keyboard.** The `«` `‹` `›` `»`
  arrows are bigger (44 px) and easier to hit on a touch screen. The Tab key
  stops once on the row of tabs, then Left, Right, Home and End move between
  them, in edit mode too. While you drag, a tab near the end of the row can be
  held open.
- **A coloured tab keeps its colour when you hover over it.** It shows hover
  with its border instead of brightening, so its text stays readable. In edit
  mode, a tab colour HOPS can't read is marked, and a line under the tabs says
  which tab and why.
- **Closing search is quicker.** Esc closes it wherever you are in it, and the
  **Esc** hint in the search box is now a button you can click or tap.
- **Tab order is safer to use.** Settings › Dashboards › Tab order announces
  each move to screen readers, warns you once about unsaved changes when you
  leave, and checks the result when you save.
- **The app icon matches the logo.** The home-screen, browser-tab and iPhone
  icons now use the bunny and three hop cones from the logo in the top bar,
  instead of an older, simpler drawing. Reinstall HOPS on your phone to get
  it.

### Fixed

#### When HOPS can't be reached
- **HOPS opens even when the server can't be reached.** It used to show a
  bare white "Offline" page for any page the browser hadn't kept. Now it
  shows your dashboards as last seen, with a banner saying so, and updates
  by itself when HOPS is back (unless you are editing). The banner also comes
  up when HOPS is down but your own network is fine: before, old dashboards
  could show with no warning. Settings no longer asks you to sign in just
  because the server can't be reached.
- **A dashboard opens on a very slow connection.** If HOPS hasn't answered
  after 45 seconds and this browser has a saved copy, you get the copy with
  the banner, instead of an error at 60 seconds. HOPS's late answer still
  updates the copy. With no copy, it keeps waiting as before.
- **When the saved copy can't be updated, you're told why,** with **Retry**,
  instead of a general notice.
- **The saved copy says when it was taken,** for example *This is a saved
  copy from 14:05, and may be out of date*, so you can tell how old it is.
- **The status tick in the header now agrees with the offline banner,**
  instead of staying green for up to 30 seconds after HOPS went down.
- **A sign-in page from a proxy in front of HOPS can no longer be kept as the
  offline page.** HOPS checks that it really got its own page first.
- **Search is honest while dashboards are loading.** It says it searched "the
  loaded dashboards" until they have all arrived, and a failed retry no
  longer leaves "Loading the other dashboards" stuck on screen.
- **Add to HOPS shows one notice** when HOPS can't be reached, not a pile of
  them.

#### Importing, upgrading and backups
- **An import file with a broken dashboard no longer half-imports.** It used
  to import the rest without a word; now nothing is imported, and HOPS says
  which dashboard is broken and why. Importing a backup file says it is a
  backup and points you to Settings › Backups.
- **Import tells you what's wrong with a file it can't read.** A cut-off or
  damaged file, an empty file and an export from a newer HOPS are each named
  as such, instead of "Could not detect the file format". Choosing more than
  one file at once is refused, instead of quietly importing only the first.
- **Import tells you about parts of a dashboard HOPS doesn't recognise.**
  They are still imported, but HOPS lists them for each dashboard before and
  after the import, instead of keeping them without a word.
- **Upgrading from HOPS 2 tells you which settings didn't come across.** A
  light/dark mode, custom CSS, search shortcut or default dashboard you had
  changed has no HOPS 3 equivalent, and used to be dropped silently. A
  one-time notice now names each one and what to do instead, and importing a
  HOPS 2 file lists them too.
- **A backup with incomplete dashboards is refused instead of breaking
  HOPS.** Restored, such a file would have stopped your dashboards loading.
  HOPS now refuses it when you upload it and when you restore it, says why,
  and leaves your current data as it was. (HOPS itself never makes such a
  file.)
- **Very long descriptions are caught when you save or import.** Tile and
  folder descriptions are limited to 2,000 characters, and the message names
  the item. A longer one you already have is kept as long as you leave it
  unchanged.

#### Discovery
- **Discovery with an internal domain no longer lists services you don't
  have.** If your domain answers for any name you ask about, and your proxy
  replies to unknown names with an empty page, every name HOPS tried looked
  like a find. Now an empty page doesn't count, HOPS keeps only names whose
  page differs from that of a made-up name, and the scan says the domain
  answers every name.
- **Promote only adds the results you can see.** After a re-scan, the
  "selected" count and **Promote** also took in ticked results the filter
  hid, so Promote could add tiles you hadn't seen. Now only the rows shown
  count and are added. Ticks on hidden rows are kept, and a line says how
  many there are, with **Show all**.
- **A re-scan no longer calls names "changed" when they aren't.** Names found
  through your domain often share one proxy's address, and the comparison
  with the last scan mixed them up. Each name is now compared with itself.
  The filter is now called **New or changed**, and results already offered in
  the last scan are no longer ticked for you.
- **Every result shows while a scan runs.** A service found in the same
  second as the one before it could be missing until you reopened the page.
- **Discovery's filter buttons look like buttons.** On a re-scan (New or
  changed, All, Gone) and on Detectors (All, Bundled, User), the chosen one is
  filled and the others are outlined.

#### Installing and running HOPS
- **HOPS starts when its data folder's path has a `?` in it.** It used to
  fail to start; now it starts and keeps its database there.
- **On Windows, a data folder on a network share (`\\server\share\…`)
  works,** including backups and reset-password. If the share can't hold
  HOPS's database the usual way, the log warns and Settings shows a notice,
  instead of saying nothing.
- **On Windows, a data folder path ending in a backslash gets a clear
  message.** In PowerShell and cmd, `--data "C:\HOPS Data\"` passes a stray
  quote mark, and Windows only said the "syntax is incorrect". HOPS now tells
  you to remove the trailing `\`.

#### On screen
- **A folder opened inside another folder shows its icon again,** in its
  title bar, sized to fit.
- **An outlined folder no longer offers an opacity it can't use.** An
  outlined folder is see-through, so its colour only draws the outline.
  Background opacity is hidden for it, with a line saying why, and an opacity
  saved under another look no longer fades the outline. Its Text colour is
  used as you chose it.
- **Notices no longer cover Save.** They now sit above the edit toolbar.
- **Settings › Dashboards no longer runs off the right-hand edge** when a
  dashboard has a long name or address.
- **The white line along the tab bar in the light theme** is gone.

## [3.0.1] - 2026-10-30 — One row of tabs, and big setups that stay quick

After 3.0.0 shipped, we stress-tested it at its limits: 5,000 tiles on one
dashboard, 200 tabs, 100 dashboards, and folders 12 deep. It held up, with no
crashes and no lost data, but some things were slow or quiet when they should
have spoken up. This release fixes those and gives dashboards with many tabs a
tab bar that stays out of the way.

### Added
- **One row of tabs.** The tab bar never wraps any more. However many tabs a
  dashboard has, they sit on one row that scrolls sideways. `«` `‹` `›` `»`
  appear at the ends only when the tabs don't fit: `‹` `›` scroll the row, and
  `«` `»` jump to the first or last tab. None of them changes the open tab;
  clicking a tab does. Swipe the row on a touch screen. The open tab is always
  scrolled into view, and Left, Right, Home and End move between tabs.
- **The open tab stands out more:** bold, with a brighter outline, a thicker
  line along the top and a soft glow. A tab's own colour still shows.
- **Settings › Dashboards › Tab order.** A list of a dashboard's tabs for big
  rearrangements: drag rows, use ↑ ↓ ⤒ ⤓, type a position, tick several tabs
  to move them together, or **Sort A→Z**. Nothing changes until you click
  **Save order**. If the dashboard was changed somewhere else meanwhile, your
  order is kept and applied to the latest version, and HOPS says what changed.
- **Dragging along the tab row.** In edit mode, holding a dragged tab, tile or
  folder over the arrows scrolls the row, so you can drop it on a tab that was
  out of sight.
- **Largest backup upload** (Settings › Global settings › Uploads, 500 MB by
  default, up to 1024 MB). Backups no longer share the 50 MB import limit.
  A backup with its pictures is often bigger than that.

### Changed
- **Big setups load much faster.** HOPS now compresses what it sends to the
  browser. With 100 dashboards, each page view downloads 1.3 MB instead of
  18 MB; on a phone over mobile data, the first tile appears in about 3 s
  instead of 18 s.
- **Status checks keep up better.** Checks run 16 at a time, with the memory
  they use staying fixed. Results are saved as they come in, so badges fill in
  during a long round instead of all staying "unknown" until the end. When
  you're signed in, HOPS warns you if a round of checks takes longer than the
  check interval, or if results can't be saved. Both used to go only to the log.
- **Settings › Dashboards › Duplicates** shows "Finding duplicates…" while it
  works, then 50 groups at a time with **Show more**. Thousands of groups used
  to freeze the browser.

### Fixed
- **A slideshow could be invisible.** A transition name HOPS doesn't know
  (3.0.0's own Sample used "fade") left both pictures hidden. Unknown names now
  play as Crossfade; the background editor shows them that way, says so, and
  saves them that way. The Sample is fixed.
- **Search said nothing when it cut the list short.** It now says "Showing the
  first 50 of N matches".
- **Saving gave no sign of progress.** The Save button now says "Saving…" while
  a save is under way. On a small server, a big dashboard takes a few seconds.
- **Undo forgot old changes silently.** Undo keeps your last 100 changes; HOPS
  now says so the first time an older one drops off.
- **Exports too big to import back.** An export over the import limits
  (roughly 12,000 tiles in all, or bigger than **Largest import**) now says so
  when you download it, and points you to Backups, which move a setup of any
  size. The import limits stay as they are: importing 101,000 tiles needed
  358 MB of memory on a Pi-class machine.

### Internal
- npm dependencies updated within their ranges, and sharp to 0.35. There were
  16 advisories; the 7 left are low and need SvelteKit 3, a separate upgrade.
  `@iconify/svelte` is pinned at 5.1.0, because 5.2.3 drops the backup icon
  servers HOPS uses when the main one can't be reached.
- `tests/prerelease/stress/` holds the generators and scripts used for the
  stress test, to run by hand against a throwaway copy.

### Upgrading from 3.0.0
Replace the binary (or pull the new image) and restart. Nothing is converted.
The new **Largest backup upload** setting appears with its default.

## [3.0.0] - 2026-10-30 — Folders inside folders, a new editor, and Settings in one place

HOPS 3 is the biggest change since HOPS began. The way dashboards are laid out
has been rebuilt: folders can now hold other folders, every item edits the
same way, and nothing you change is kept until you click **Save**. The admin
page has become **Settings**, with a page for each job. Backups, status checks,
imports and Network Discovery have all been reworked so that when something
fails, HOPS tells you instead of carrying on quietly.

Upgrading from 2.x is automatic. HOPS takes a protected backup of your whole
v2 database first, and refuses to convert anything if that backup fails. See
**Upgrading from v2** below before you upgrade.

### Highlights
- **Folders inside folders.** A folder can hold tiles, other folders, or both,
  shown a page at a time when it's full. Open a sub-folder in place and climb
  back out with the path in its title bar. Seven folder **Look**s, from a
  plain rounded box to a cartoon folder with its tab on the left, centre or
  right.
- **A new editor.** Your changes are a draft until you click **Save**, with
  **Undo** / **Redo** for every drag, resize, delete and dialog. Drag items
  into folders, out of them, onto another tab, or hold one tile over another
  to make a folder. Right-click for a menu, **Move/Copy to…** any dashboard,
  tab or folder, and copy and paste with Ctrl+C / Ctrl+V.
- **Settings is the admin home.** The gear opens **Settings**, with separate
  pages for Dashboards, Icons, Global settings, Discovery, Backups, Logs,
  Password and Factory reset. `/` now opens your first dashboard.
- **Status checks that stay quiet.** A tile's check is **On** or **Off** (Off
  by default). The global setting, dashboards, tabs and folders are gates,
  **Enabled** or **Disabled**; a tile is checked only when it is On and every
  gate above it is Enabled, so one Disabled gate stops every check beneath it.
  Each editor says when a gate is blocking a tile.
- **Home and away addresses.** A tile can have an **Away address** (a VPN,
  Tailscale or public address). A **Home** / **Away** button in the top bar
  picks which one tiles open, separately in each browser.
- **Backups you can rely on.** Downloadable backups now include the images
  they use, you can upload one and restore it, and HOPS refuses a restore or
  factory reset it can't back up first.
- **A one-line installer for Linux and a Proxmox container script.**

### New
- **Sample dashboard** on a fresh install: three tabs that show tile sizes,
  nested and minimised folders, and every folder look. Its addresses are
  made-up `*.example.lan` names. Delete it whenever you like.
- **Forgotten password:** run the HOPS program with `reset-password` on the
  computer that runs HOPS. It finds the data folder itself (next to the
  program, a running HOPS, a service or the usual install places), and, run
  as root, makes the change as the database's owner. It prints a temporary
  password, signs out every browser and asks for a new password at the next
  sign-in. The sign-in dialog's **Forgot password?** link shows the steps,
  and **About HOPS** shows the data folder.
- **Tile types:** **SSH** tiles open your computer's SSH app (with a
  TCP status check), alongside **Link** and **Note** tiles.
- **Folder options:** **Contents size**, **Starts** expanded or collapsed,
  **Size when minimised**, **Show title bar**, a folder colour with opacity and
  **Text colour**, and a warning when text would be hard to read.
- **Minimise and open folders while viewing.** Each browser remembers what its
  viewer minimised and which page a folder was on.
- **Backgrounds at every level:** behind the dashboard, behind one tab, or
  inside one folder, each with its own opacity, darkness and blur. Folder
  slideshows follow the **Animated folder backgrounds** setting.
- **Animations** when tiles drop into folders, merge, open and close
  (Settings › Global settings › Look & motion: *On*, *Always* or *Off*). They
  respect your device's reduced-motion setting and never delay a change.
- **Add to HOPS bookmark:** drag it to your bookmarks bar, click it on any
  service's page, and HOPS opens with the tile filled in.
- **Dead links** (tiles whose status check has failed for more than a week,
  by default) and **Duplicates** (tiles with the same address, merged only
  when you confirm) under Settings › Dashboards.
- **Blocked status checks** page: lists tiles that are On but stopped by a
  Disabled gate, which gate it is, and a link to open the dashboard.
- **Search** reaches every folder at any depth on the dashboard you're on,
  shows where each result lives, and **Shift**+**Enter** takes you to it.
- **Show recently used** (Theme Settings): a row of the tiles you open most,
  kept in that browser only.
- **Settings › Icons:** browse and search the packaged icons, manage your
  uploads and categories, and see where each icon is used.
- **Settings › Logs:** recent log lines with **Copy** and **Download .txt**,
  with secrets left out.
- **Settings › Backups:** create, download, upload and restore backups, set
  how many to keep, and **Clean up now** with a preview of what it deletes.
  After a restore HOPS restarts itself.
- **Network Discovery:** more detectors (including an AI category), re-scans
  that show what's new, changed and gone since the last scan, and a clear
  message when ARP or another source couldn't run instead of an empty result.
- **QR codes** carry the HOPS bunny and the dashboard's name on the download.
- **Optional idle sign-out** (Settings › Global settings › Sign-in &
  security: **Sign out after being idle for**; off by default).
- **Mismatch banner:** a red banner when the page and the server are
  different versions.
- **Installers:** `install.sh` installs or upgrades HOPS as a systemd service,
  checks the download against `SHA256SUMS`, and puts the previous version back
  if the new one doesn't start. `hops-proxmox.sh` creates a small Debian
  container on a Proxmox VE host and installs HOPS in it. See
  [QUICKSTART.md](QUICKSTART.md) and [DEPLOY.md](DEPLOY.md).

### Changed
- **Layout:** a finer 24-column grid. Small, Medium and Large are clearly
  different sizes, and a folder grows to fit its contents instead of
  squashing them. Phones show items in reading order.
- **Edit mode keeps the view layout:** the toolbar floats at the bottom of the
  screen, so nothing moves when you start editing. Signing in from the pencil
  happens in place.
- **One dialog per dashboard** (**Header**, **Background**, **Settings**)
  replaces the separate header and background dialogs.
- **A new dashboard's URL path follows its name** as you type, skipping paths
  already taken and the ones HOPS uses itself (`/settings`, `/api`, …).
- **Global settings** are grouped (Server, Sign-in & security, Uploads,
  Editing, Look & motion, Status checks, Discovery), each showing its default.
- **Status checks** count self-signed HTTPS and a login prompt (401/403) as
  *Online*, retry with GET when an app refuses HEAD, and treat a 5xx or a
  proxy's 502/503/504 as *Offline*.
- The global **Status checks** setting (2.2.1's **Checks Enabled**) is now
  **Status monitoring**, **Enabled** or **Disabled**. Disabled still means
  nothing is checked anywhere.
- **Upload limits** are set in MB, with ceilings safe for small machines.
  Defaults: 25 MB for backgrounds, 2 MB for icons, 50 MB for imports.
- **Imports** from Homer, Dashy and Heimdall have been tested on real files.
  Anything HOPS can't bring across is listed, and imported dashboards are
  always added beside yours (a taken path gets a suffix).
- **Exports** use a new format that 2.x can't import.
- **Password** and **Backups** are pages in Settings, not pop-ups.
- **Default data folder:** without `--data`, HOPS now uses a `data` folder
  next to the program. 2.x used `../data`, relative to wherever it was started.
  If that leaves an existing HOPS database behind, HOPS 3 says where it is
  instead of starting empty.
- **Security:** browser security headers (a Content Security Policy and
  friends), tile addresses checked on the server, sessions ended on logout and
  password change, checks against image bombs in uploads, and tighter limits
  on what Discovery and status checks will connect to.
- New app icon and logo: three hop cones on a vine.

### Removed
- **The admin page at `/`.** Everything it did is in Settings. Old
  `/admin/discovery` links go to **Settings › Discovery**.
- **The `--frontend` flag.** The web UI has been built into the program since
  2.2.0; release builds no longer accept the flag at all.
- The dashboard's switch for per-tab backgrounds. Each tab now chooses
  **Same as the dashboard** or **Its own background**.

### Upgrading from v2
- **It's automatic.** Replace the program (or run the installer) and start
  HOPS with the same data folder. On first start, before converting anything,
  HOPS backs up the whole v2 database as
  `hops-backup-<date>_pre-v3-migration.db`. That backup is protected: it is
  never deleted automatically. **If the backup fails, HOPS doesn't convert
  anything** and shows a page saying why. The conversion itself is all or
  nothing: if any part of it fails, your data is left exactly as it was.
- **Status checks behave as before.** Tiles that had **Enable Status Check**
  ticked in 2.x are set to **On**; all others are set to **Off**, so exactly
  the tiles 2.2.1 checked are checked now. If you had checks turned off in
  2.2.1, HOPS still contacts nothing.
- **The admin page is now Settings.** The gear opens it at `/settings`, and
  `/` opens your first dashboard. Change your password under **Settings ›
  Password**.
- **Check your layout.** Tiles and folders keep their order, but each
  dashboard is laid out again on the new grid, so it may not look exactly the
  same. A tile whose size HOPS doesn't recognise becomes Medium, and any
  clashing ids are renamed; a notice lists both.
- **Tiles whose address uses a scheme HOPS 3 doesn't open** (`rdp:`, `vnc:`,
  `smb:` …) are kept as they are, and the rest of their dashboard can still
  be edited and saved. They can't be opened from HOPS until their address is
  changed; in edit mode such a tile says so.
- **Upload limits** still at the old defaults (50 MB for backgrounds, 8 MB for
  icons) move to the new ones, with a one-time notice. Limits you had changed
  are kept, unless they are above the new maximum (200 MB for imports, 100 MB
  for backgrounds, 10 MB for icons): then HOPS uses the maximum, and
  **Settings › Global settings** says so until you save that setting.
- **Started 2.x without `--data`?** Start 3.0 with `--data` pointing at the
  folder that holds your `hops.db`. If you forget, and HOPS 3 finds no
  database in its own default folder but finds one where HOPS 2 kept it, it
  doesn't start with an empty one: it shows a page with the exact `--data` to
  use, and creates nothing.
- **Still have `--frontend` in your service unit?** Remove it: 3.0 won't
  start with it.
- **Installed 2.x as a service yourself?** `install.sh` won't take over a unit
  it didn't write. Upgrade in place first; see
  [Upgrading from v2 with install.sh](DEPLOY.md#upgrading-from-v2-with-installsh).
- **Export/import is not the upgrade path**, and a 3.x export can't be
  imported into 2.x. To go back to 2.2.1, see
  [Rolling back from 3.x to 2.2.1](DEPLOY.md#rolling-back-from-3x-to-221).
- The checksum file is now `SHA256SUMS` (it was `SHA256SUMS.txt`).

### Known limitations
- The Raspberry Pi (Linux ARM64) and macOS builds are provided but have not
  been tried on real hardware. ARM64 has only been run under emulation. The
  Linux (x86-64) and Windows builds have been tested on real machines. If you
  run HOPS on a Pi or a Mac, please
  [tell us how it went](https://github.com/weaversgrainthorpe/HOPS/issues).
- 32-bit operating systems are not supported. `install.sh` refuses them, and
  the original Pi Zero / Zero W can't run HOPS. The smallest target is a Pi
  Zero 2 W on 64-bit Raspberry Pi OS.
- Network Discovery sees less from inside Docker unless the container uses
  host networking.
- Phones are for viewing: at 480 pixels wide or narrower, editing is hidden.

## [2.2.1] - 2026-10-17 — Status checks only go where you asked them to

A tile's **Enable Status Check** box did not do what it said. The tick decided
whether the tile *showed* a status badge, but the background checker never
read it: every tile with a URL got an HTTP `HEAD` request every check
interval, ticked or not. If you left a tile unticked precisely because you
didn't want HOPS touching that service, HOPS touched it anyway, every five
minutes, and gave you nothing on screen to connect the traffic back to it.
That is a real fault in a dashboard that sits on your LAN, and we're sorry.

This release makes the tick mean what it says, adds a master switch for all
status checks, and closes a trap in the v2.2.0 upgrade notes.

### Fixed
- **Tiles without "Enable Status Check" ticked are no longer contacted.** The
  checker now probes only ticked tiles. When a tile's check is switched off,
  or the tile is deleted, its last stored result is dropped too, so an old
  "up"/"down" can never resurface later as if it were current.
- **A stale web UI no longer passes silently.** v2.2.0 embeds the UI in the
  binary, but a service unit still carrying the pre-2.2.0 `--frontend …`
  argument kept serving the *old* UI from disk over the new binary, with no
  warning. The version chip showed the old version and newer settings rendered
  wrongly. HOPS now shows a red banner whenever the page's version doesn't
  match the server's, and logs a startup warning whenever it is serving the UI
  from disk.

### Added
- **Master switch for status checks** — Settings → Status checks →
  **Checks Enabled** (on by default). On: only ticked tiles are checked. Off:
  HOPS contacts nothing at all, stored results are cleared, and every status
  badge shows a grey "checks turned off" icon instead of a stale result.
  Toggling it takes effect immediately.
- Settings can now be simple On/Off switches (the first of these is the one
  above).

### Changed
- The v2.2.0 migration note about `--frontend` has been corrected (see below).

### Internal
- `scripts/deploy-local.sh` now also updates the persistent dev instance
  (same binary and UI build as prod, against dev's own data), and fails loudly
  if it doesn't come back healthy.

### Migration notes
- **Drop-in.** Replace the binary and restart. The new setting defaults to On,
  so behaviour is unchanged except that unticked tiles stop being contacted.
- **Upgrading from 2.1.x or earlier?** Remove `--frontend …` from your systemd
  unit (or start command) and delete the old `frontend/` folder. If you don't,
  2.2.1 will now tell you with a red banner rather than quietly serving the old
  interface.

## [2.2.0] - 2026-06-16 — One file, as promised: the web UI now ships inside the binary

HOPS has always billed itself as a "single binary — download, run, done."
For the web UI, that was never actually true: every public release
(v1.5.0 onward) shipped the executable **plus** a `frontend/` folder of
static files that had to sit beside it, which the server read from disk at
startup. Miss the folder and you got a working API with no interface.

This release makes the promise real. The entire web UI is now compiled into
the binary with `//go:embed` — the same mechanism that has carried the
bundled icons and background presets since v1.5.1. Each platform download is
now a single self-contained executable: nothing to extract, no companion
folder, no `--frontend` path to get right.

**An apology.** We're sorry. "Single file" was a core promise of HOPS and a
reason people chose it — and for the web UI we didn't keep it. The claim sat
in our README and deploy docs across every public release while the actual
download was a binary plus a folder. That's on us. It's fixed now, and we've
written our principles down ([TENETS.md](TENETS.md)) with checks so the gap
between what we promise and what we ship gets caught deliberately, not by
accident.

### Changed
- **The web UI is embedded in the binary.** Releases are now single
  per-platform executables (`hops-linux-amd64`, `hops-windows-amd64.exe`, …)
  attached directly to the release — no `.tar.gz`/`.zip` to unpack, no
  `frontend/build` folder. A `SHA256SUMS.txt` is published alongside.
- **`--frontend` is now an optional dev override** (defaults to empty = serve
  the embedded UI). Point it at a build dir only when iterating on the UI
  without rebuilding the binary.
- **The UI now renders fully offline.** The Iconify icons HOPS uses for its own
  chrome and for suggested service logos are embedded at build time, so the
  interface draws with no calls to `api.iconify.design`. (Manually typing an
  arbitrary Iconify icon name not in the bundled set still fetches that one icon
  on demand — the only piece that touches the internet.) Adds ~176 KB to the
  binary.
- Docker image and all install/run docs updated to the single-binary flow.

### Fixed
- The discovery UI referenced a non-existent `mdi:radar-scan` icon (it silently
  failed to render); corrected to `mdi:radar`.

### Removed
- The navbar **"DEV" badge**. It keyed off the browser hostname
  (`localhost`/`127.0.0.1`), so it mislabelled a production instance accessed
  locally as "DEV" — more misleading than useful.

### Migration notes
- **Drop-in.** Replace the old `hops-<platform>` binary and restart; you can
  delete the now-unused `frontend/` folder beside it. Running via systemd?
  **Remove the `--frontend …` argument from your unit.** *(Corrected in
  2.2.1 — this note originally said leaving it was harmless. It isn't: while
  the old `frontend/build` folder still exists, HOPS serves that old UI
  instead of the new embedded one.)*
- Binary grows by the UI bundle size (a few hundred KB). No data, schema, or
  settings changes.

## [2.1.3] - 2026-06-14 — Fix "Invalid JSON body" on every numeric setting

Hotfix for a latent bug surfaced as soon as anyone tried to actually
change a numeric setting via the GUI: every save attempt returned a
red "Invalid JSON body" error and the value never persisted. The
non-numeric settings (log level dropdown, proxy.trusted_cidrs chip
builder) were unaffected, which is why nobody noticed until now —
homelab setups generally don't tune the numeric defaults.

### Fixed
- **Numeric settings save failed with "Invalid JSON body".** Svelte's
  `bind:value` on `<input type="number">` writes a JavaScript number
  (or `null`) into the bound store regardless of TypeScript
  annotations, so `JSON.stringify({ value })` was serialising
  numeric settings as `{"value":28}` (JSON number) instead of
  `{"value":"28"}` (JSON string). The server's setting-update handler
  declares `Value string` and the JSON decoder refuses to coerce a
  number into a string field, returning a 400 with the confusing
  "Invalid JSON body" error. `updateSetting()` in the API client now
  coerces to string at the boundary via `String(value)` — also gives
  the empty-input case a sensible server-side validation error
  ("not an integer") instead of the cryptic decode failure.

### Migration notes
- Pure frontend fix. No schema or behaviour changes. Drop in the new
  binary + restart (or just deploy the new frontend bundle).

## [2.1.2] - 2026-06-14 — Session lifetime + edit-mode idle timeout

A focused bug-fix release addressing three related session/edit-mode
papercuts that came out of post-2.1.1 use:

1. **Frequent logouts that didn't match the Session Lifetime setting.**
2. **Logging in as admin landed you straight into edit mode.**
3. **Session-expiry bounced you all the way to the login screen, even
   though HOPS dashboards work fine anonymously.**

The underlying model has been simplified: **the login session no longer
auto-expires on a short timer — by default it lasts a full year and
HOPS keeps you signed in until you click Logout.** What auto-times-out
is **edit mode**, on its own idle clock, so leaving HOPS in edit mode
for hours no longer means losing unsaved work when you start typing
again.

### Added
- **New setting `editmode.idle_timeout_minutes`** (default 15) — how
  long edit mode stays on without activity before it switches itself
  back to view-only. You stay signed in; just the Edit toggle flips
  off. Set to 0 to disable the idle timer entirely. Lives in its own
  "Edit mode" group on the Settings page.
- **New frontend store `editModeIdleWatcher.ts`** listens for
  mouse / keyboard / scroll / touch events across the page. Activity
  resets the idle clock; only genuine inactivity for the configured
  window triggers the auto-flip. A toast explains what happened so
  you're not left wondering why your changes stopped saving.

### Changed
- **`auth.session_lifetime_hours` default raised from 24 to 8760**
  (1 year). The setting was already there but the description has been
  rewritten to make the intent explicit: "HOPS keeps you signed in
  until you click Logout. Lower this if you want signed-in admins to
  re-authenticate periodically." Maximum raised from 720 (30 days) to
  43800 (5 years).
- **Login as admin no longer auto-enables edit mode.** Opening a
  dashboard from the admin index used to silently flip edit mode on
  before navigating; that's gone. You land in view mode and toggle
  Edit from the navbar when you actually want to make changes — a
  stray click on a tile can't accidentally rewrite your dashboard.
- **Session-expiry no longer bounces you to `/`.** When a session does
  end (explicit logout, cookie cleared, server-side expiry), the
  current page stays in place if it works for anonymous users
  (dashboards), and the navbar flips to "Sign in". Only the genuinely
  admin-only paths (`/settings`, `/admin/*`) redirect to the dashboard
  root — sitting on a broken settings page with every API call 401-ing
  is a worse experience than dropping to read-only.
- **Toast wording softened** for sign-out scenarios: "You've been
  signed out — dashboards are still browseable. Click Sign in when
  you want to make changes" instead of the previous "Your session has
  expired" alarm.
- **The proactive auth-watcher (`authWatcher.ts`) is gone** — it
  existed to drop edit mode when a 24h session silently expired
  underneath the user. With sessions effectively persistent, that
  protection is moot; the new edit-mode idle watcher serves the same
  "don't let stale edit mode bite you" goal at a more useful layer.

### Fixed
- **Session lifetime setting was ignored by the server-side session
  row.** `auth.Service.Login` hardcoded a 24-hour DB expiry regardless
  of the `auth.session_lifetime_hours` admin setting. The cookie
  honoured the setting, the DB row didn't — so if you bumped the
  slider to 168 hours, the cookie lived a week but the server killed
  the session at 24h, kicking you out. Login now takes a
  `lifetimeHours` argument that the API layer derives from the
  setting; cookie MaxAge and DB `expires_at` are derived from the
  same value and can never drift again.

### Migration notes
- **Existing rows are preserved on upgrade** — if you already have
  `auth.session_lifetime_hours = 24` in your database, it stays at 24.
  The new 8760 default only applies to fresh installs. To pick up the
  new "stay signed in for a year" behaviour, bump the slider on the
  Settings page yourself (or run `sqlite3 ... "UPDATE app_settings
  SET value = '8760' WHERE key = 'auth.session_lifetime_hours'"` and
  log in again).
- **Currently-issued session cookies have the OLD lifetime baked in.**
  Log out and log back in once to pick up a new cookie with the
  configured lifetime.

## [2.1.1] - 2026-06-06 — UI/UX cleanup pass

A focused interior-design release: no new features, but the frontend
is meaningfully tidier underneath. Several months of small UI/UX
audit findings closed in one pass — shared table/empty/badge/lede
utilities replace per-page reimplementations, the shared `<Button>`
component reaches more sites, the Toast component now meets WCAG
2.2.1, and a long-running idle-mode papercut (lose your edits because
edit mode timed out while you were thinking) is finally fixed at the
session-watcher layer.

### Added
- **authWatcher proactive session check.** A new `authWatcher.ts`
  store revalidates the session whenever the tab regains visibility,
  regains focus, or every 5 minutes — and clears edit mode if the
  session has expired. Previously, leaving HOPS in edit mode for hours
  meant your eventual save attempt logged you out and threw away your
  in-flight edits. Now the timeout fires before you start editing,
  not after.
- **Shared `.data-table` utility** in `app.css` — replaces five
  near-identical per-page table chrome blocks across Discovery
  (scans, summary, detectors, diag, results). Pages keep their
  size-specific tweaks; the shared shell handles surface, border,
  radius, header row, and last-row border.
- **Toast pause/resume API** (`toast.pause(id)` / `toast.resume(id)`)
  wired to the Toast component's hover and focus handlers — meets
  WCAG 2.2.1 (Timing Adjustable).

### Changed
- **Reverse-proxy setting merged into Authentication.** The single
  `proxy.trusted_cidrs` setting didn't earn its own group heading and
  is conceptually an auth concern (it decides which X-Forwarded-For
  hops to trust during login). The "Reverse proxy" section heading
  is gone.
- **Group edit modal trimmed.** Text Color, Display Style, and Row
  Width collapsed into an `<details>Advanced</details>` disclosure so
  the primary fields (Name, Icon, Color, Opacity) breathe.
- **Discovery empty states** unified — every empty list/table now
  uses the `.empty-state` utility with a consistent icon size, dashed
  border, and centred layout. The shared rule drives the icon size
  via `--icon-empty`, eliminating the per-page `width="40"` vs `"48"`
  inconsistency.
- **Lede paragraphs** standardised. Local `.lede` / `.lede-aside`
  duplicates removed from three Discovery pages; the shared
  utilities in `app.css` own the styling now.
- **Restart-pill consolidated** with the badge taxonomy
  (`.badge.badge--warning.badge--pill`) — no more bespoke
  amber-on-amber pill CSS.
- **Discovery border-radius literals** (`0.25rem` → `0.75rem`)
  migrated to `var(--radius-{sm,md,lg,xl})` tokens.
- **Discovery bulk-action buttons** ("Select all", "Select none",
  "Select all high-confidence") use the shared `<Button>` component
  in ghost/small variant instead of bespoke `.bulk button` CSS.

### Fixed
- **Dev-badge contrast.** Navbar's "DEV" badge background moved from
  amber-700 (`#b45309`, 3.69:1 with white text — fails WCAG AA) to
  amber-800 (`#92400e`, 5.12:1 — passes).
- **aria-labels on icon-only action buttons** across Discovery (scan
  list, detector list) and IconPicker close button — screen readers
  now announce "Delete scan draft" instead of "button".

### Internal
- **Pre-push gate** runs version-source check + `go build` + CSS
  lint on every push (catches mismatched VERSION / `version.go` /
  `package.json` / doc surfaces before they ship — the failure mode
  that ate v2.0.0 and v2.0.1).

### Migration notes
- No schema changes, no config changes. Drop in the new binary +
  restart.

## [2.1.0] - 2026-05-29 — Install as an app, plain-English pass, polish

The headline addition is **Progressive Web App support**: visit HOPS
on a phone or tablet, "Add to Home Screen", and you get a full-screen
icon that opens HOPS without any browser tabs or address bar in the
way — ideal for wall-mounted dashboards. The release also includes a
broad plain-English pass across the docs and in-product help, a real
fix for a long-standing auth-state race in protected pages, the four
Discovery screenshots the marketing surfaces were missing, and a
fistful of small bug fixes.

### Added
- **Install as an app (PWA).** Web App Manifest, service worker that
  pre-caches the SPA shell, and selective runtime caching of the
  dashboard config + icons so the last-loaded dashboard keeps
  rendering when Wi-Fi blips. Includes iOS meta tags so Safari's
  "Add to Home Screen" gets the same full-screen treatment.
- **"You're offline" banner** that appears below the navbar when the
  HOPS server is unreachable (combines `navigator.onLine` with a 30 s
  heartbeat to `/api/version`). Shows how long since HOPS was last
  reachable.
- **Frozen status indicators when offline.** Tile status icons hold
  their last-known state rather than every tile turning red the
  moment Wi-Fi drops. A small "we can't tell right now" cloud-off
  icon signals the indicator isn't fresh.
- **Discovery screenshots in the README + landing page.** The scan
  list, curate UI, detector manager, and diagnostics view all now
  have a place in the marketing surfaces. A `scripts/demo-record/screenshots.mjs`
  generator script lives next to `record.mjs` so they can be
  refreshed alongside the demo video.
- **In-product help tooltips** for several Discovery invariants that
  previously required reading the source: status-checker backoff
  behaviour (on the Settings page), per-host probe budget (likewise),
  what "next scan" means for detector edits (Manage detectors lede),
  favicon-hash priority over the bundled corpus (DetectorEditModal),
  same-host-redirect handling (Diagnostics aside), and the
  forward-enum redirect/time budget (new-scan internal-domain hint).

### Changed
- **Plain-English pass.** README's Network Discovery section, the
  USER_GUIDE Discovery chapter, the in-app HelpModal card, six
  Settings descriptions, and the docs/index.html landing-page why-grid
  card all rewritten to drop jargon (no more "back off exponentially",
  "in-flight scan", "favicon-hash corpus", "5 same-host redirect
  hops", "deployment topology", "switched vs Wi-Fi VLAN segmentation").
  HOPS is for homelab users, not network engineers.
- **ROADMAP simplified.** Tier 1/2/3/4 jargon replaced with "Small
  things — could happen soon", "Medium things — would take a couple
  of weeks", "Bigger things", "Stretch things". Engineer-speak
  descriptions softened throughout.
- **DOCS-TODO retired.** Items that were done are not to-dos. The
  remaining outstanding work (API quirks worth flagging,
  test-scaffolding gotchas) is now inline as comments at the point
  someone refactoring would actually see it.

### Fixed
- **Auth-state race on protected pages.** `initAuth()` runs async at
  layout mount; protected pages were reading `$isAuthenticated` in
  their own `onMount` before that resolved, seeing the default
  `false`, and bouncing freshly-logged-in users back to the admin
  index. Affected all six protected routes (`/settings` and every
  `/admin/discovery/*` page). A new `waitForAuthChecked()` helper in
  the auth store gives pages a single line to block on.
- **`/api/icons` response shape pinned** by a new pre-release contract
  test. The bare-array vs `{icons: [...]}` shape mismatch had been
  causing intermittent breakage.

### Internal
- **Pre-release test suite expanded** with a Playwright `serviceWorkers: 'block'`
  setting so cross-test cache pollution from the new service worker
  can't poison E2E results.
- **API quirk comments** inlined at the affected routes in
  `backend/internal/api/router.go` — the deliberate restore-via-POST
  asymmetry on `/api/backups/{name}`, the `reset-bundled` sentinel
  inside `/api/discovery/detectors/`, the intentional public
  `/api/status/{id}` path, and the `?resultsSince` polling cursor on
  scan results.

### Migration notes
- **Clean upgrade from any v2.0.x.** No schema migrations beyond the
  additive ones the new release does on first boot. Existing
  dashboards, detectors, scans, settings — all preserved.
- **Service worker activates on first load** of v2.1.0; users who had
  v2.0.x open in another tab might need one reload to pick it up.
  No data implication.

## [2.0.2] - 2026-05-28 — Frontend version chip fix (take two)

The 2.0.1 release bumped the frontend `package.json` from `1.7.0` to
`2.0.0` instead of all the way to `2.0.1`, so the navbar chip still
read one version behind the backend. 2.0.2 brings VERSION, the Go
constants, and `frontend/package.json` into alignment for real.

### Fixed
- Frontend version chip now actually matches the running release.

## [2.0.1] - 2026-05-28 — Frontend version chip fix (partial)

The frontend `package.json` was not bumped in the 2.0.0 release, so the
navbar version chip read `v1.7.0`. 2.0.1 bumped it but to the wrong
value (`2.0.0`); see 2.0.2 for the proper fix.

### Fixed
- Frontend version chip bumped (incorrectly — superseded by 2.0.2).

## [2.0.0] - 2026-05-28 — Network Discovery, GUI-managed detectors, diagnostics

The largest release since 1.0. HOPS now actively discovers services on your
LAN and lets you bulk-promote them into dashboard tiles. A full Phase-4
detector framework with GUI-managed user detectors and bundled-detector
overrides closes the long tail without code changes. The release also
ships substantial reliability, observability, and accessibility
improvements from a pre-release audit.

The 2.0 major bump signals the scope of the change, not breaking
compatibility — **upgrade from any v1.x release is automated**: drop in
the new binary + restart. Schema migrations run on first boot, JSON
config exports from any v1.x version still import cleanly, and existing
SQLite backups can be restored at any time.

### Added — Network Discovery

- **Active LAN scan.** Admin-initiated scan (`/admin/discovery`)
  with three intensity levels (passive / light / full). Targets accept
  CIDRs (`172.16.0.0/24`), ranges (`172.16.0.1-50` or
  `172.16.0.1-172.16.0.50`), single IPs (`172.16.0.5`), comma-separated
  combinations, and per-target exclusions with `!` or `NOT`. The light
  default
  probes ~40 well-known homelab ports per host with a 15-second per-host
  budget; full extends to ~60 ports for broader coverage. SSRF-safe
  dialer enforced everywhere, with IP-range guards rejecting link-local,
  multicast, and unspecified addresses.
- **70 bundled HTTP fingerprint detectors** across 15 categories —
  Pi-hole, Proxmox, Home Assistant, Plex, Jellyfin, every *arr,
  Nginx Proxy Manager, Portainer, UniFi, OPNsense, pfSense, Frigate,
  TrueNAS/QNAP/Synology, Vaultwarden, Immich, Audiobookshelf, Mealie,
  Grafana, Prometheus, Alertmanager, Loki, Traefik, MinIO, Jenkins,
  GitLab, n8n, Apache Guacamole, File Browser, Netdata, ViewPower
  (UPS), pgAdmin / phpMyAdmin / Adminer, and more.
- **Passive discovery sources.** ARP table sweep, mDNS / Bonjour
  broadcast listener (catches HomeKit / AirPlay / Chromecast / Plex
  announcement), DNS PTR reverse-lookup enrichment, opportunistic
  AXFR (zone transfer attempt against the LAN resolver), UPnP/SSDP
  multicast (smart TVs, Sonos, Roku, IGD routers), and SNMP v2c
  (printers, managed switches, UPS units, BMCs).
- **Forward DNS enumeration.** When you supply an "internal domain"
  (e.g. `home.arpa`), HOPS queries a curated set of ~80 common
  subdomains (`sonarr.<domain>`, `proxmox.<domain>`, …) against the
  system resolver. Reverse-proxy-fronted services finally show up.
  Each forward-enum hit follows up to 5 same-host redirects, runs the
  bundled detectors against the final response, and the result wins
  over a direct-IP match for the same service (proxy URLs are usually
  the canonical dashboard tile).
- **Target exclusions.** Targets accept `!` or `NOT ` prefixes to
  exclude a CIDR, range, or single IP from a scan — e.g.
  `172.16.0.0/24, !172.16.0.50`. The form computes effective host count
  live and blocks submission when exclusions cover the whole include
  set.
- **Curate UI.** Reviewable draft per scan, per-result confidence and
  category, inline name / URL / category editing, select-all-high-
  confidence, bulk promote.
- **Auto-grouping on promote.** Selected results distribute into
  dashboard groups by category — Sonarr lands in "Downloads",
  Pi-hole in "Network", and so on. New dashboards and tabs can be
  created on the fly from the promote modal.
- **Live phase indicator** and recent-hosts feed on the draft page so
  the progress bar's non-linear pace ("0 / 254 for 8 seconds" while
  passive runs, then a sudden jump) is intelligible.
- **Edit & re-scan flow.** A draft's targets / intensity / domain can
  be cloned into a fresh scan with one click, pre-filled in the New
  Scan form so the admin can tweak (add an exclusion, change
  intensity) before launching the next pass.
- **Scan-level warnings** surface non-fatal passive-discovery failures
  (ARP / mDNS / SSDP / forward-enum) instead of silently completing.

> **Expectation-setting**: Discovery is a head-start, not a magic wand.
> Success depends on network topology (switched vs Wi-Fi, VLAN
> segmentation), what's blocking probes (firewalls, host-based AV,
> services bound to localhost), and whether services respond to
> unauthenticated requests. Some false positives and some missing
> services are normal — every scan is a reviewable draft you curate
> before promoting to tiles, and the diagnostics view turns "I see
> something HOPS missed" into a new detector in two clicks. Coverage
> grows release-over-release; Discovery is meant to bootstrap a
> dashboard, not replace knowing your own LAN.

### Added — Phase 4: GUI-managed user detectors

- **`/admin/discovery/detectors`** — list every detector (bundled +
  user), filter by source, sortable columns. Each user detector has
  enable/disable toggle, edit, and delete. Bundled detectors have a
  **Customize** action that creates an override.
- **Override system.** Customizing a bundled detector saves an
  override row that shadows the shipped definition on the next scan.
  A "modified" badge surfaces overridden bundles; **Reset to bundled
  defaults** removes the override. **Reset all customizations** in the
  page header bulk-clears every override at once.
- **Four-way match grammar.** Body substrings (case-sensitive), HTML
  title substrings (case-insensitive), HTTP header keys, and favicon
  MMH3 hashes (Shodan-compatible signed-int32). Any one match
  category satisfies the "at least one signature" rule — a detector
  declaring only a favicon hash is valid.
- **Bootstrap-from-result.** Any unidentified HTTP service in a scan
  (the generic `core/http-fallback` rows) and any unidentified row
  in the **Diagnostics** view gets a **+ Create detector** button that
  opens the detector form pre-filled with port + title + server
  header + favicon hash. Two clicks turn "I see something I don't
  recognise" into a working user detector.
- **Auto-extending port set.** Adding a user detector that targets
  port 8003 automatically gets 8003 probed on every host in the next
  scan — no need to also edit a bundled allowlist.
- **200-detector cap** (only counts `user/*` detectors; overrides are
  unlimited).

### Added — Diagnostics view

- **`/admin/discovery/diagnostics`** surfaces every HTTP service from
  past scans that no specific detector matched, deduplicated by
  `(host, port)`. Each row shows the favicon thumbnail, host, port,
  extracted title, server header, HTTP status, last-seen timestamp,
  and the favicon MMH3 hash.
- **Detection summary** above the unidentified table — count of
  detections grouped by detector, distinct hosts, and last seen.
  Useful for confirming "HOPS is finding what I expect" even when
  the unidentified table is empty.

### Added — Reliability / observability

- **SESSION_EXPIRED global interceptor.** Any 401 fires a single
  toast and redirects to login, instead of stranding the admin on a
  protected page with a raw "SESSION_EXPIRED" error.
- **Global panic-recover middleware.** Any panic in a handler logs
  `method + path + traceback` at ERROR and emits a clean JSON 500.
  Before this, a panic killed the goroutine silently.
- **Route-walker smoke tests** added to the Go test suite.
  `TestSmokeRoutesNoFiveHundred` hits every registered route as an
  authenticated admin; `TestSmokeUnauthenticatedRoutesReject`
  confirms protected routes 401 anonymously.
- **Cursor-based discovery polling.** `GET /api/discovery/scans/{id}`
  accepts a `resultsSince` cursor; the curate UI tracks the last
  observed timestamp and only fetches deltas during a running scan.
  Polling bandwidth drops ~95 % on large scans.
- **Status-checker exponential backoff.** An entry that fails 3
  consecutive HEAD checks backs off to 2× the interval, then 4×, 8×,
  16×, 32× (capped). On a successful check, the backoff clears. Down
  services stop hammering the network without forfeiting status
  monitoring entirely.
- **Async startup backup.** Server boot no longer blocks on the
  pre-flight backup — it runs in a background goroutine. Faster
  start on installs with large databases or slow disks.
- **Clean shutdown.** Session-cleanup and rate-limiter goroutines now
  exit gracefully on process stop instead of leaking past the DB
  close.

### Changed

- **HTTP fallback detector** now iterates every open port (not just
  80 / 443) and follows same-host redirects before deciding whether
  a response is noise. Services whose root `/` returns a 302 to
  `/dashboard` (Uptime Kuma, GitLab, …) now land in the unidentified
  table with their actual content, not the redirect stub.
- **Per-host probe budget** of 15× the per-request timeout (default
  15 seconds) added to the active probe pipeline. A single slow host
  can no longer drag scan completion out to minutes.
- **Backup-failure surfacing.** `PUT /api/config` returns a
  `warning` field when the pre-update backup fails, and the UI
  toasts it. Silent failures of the rollback safety-net are
  user-visible now.
- **Discovery target range validator** now requires `end ≥ start` —
  `10.0.0.50-10.0.0.10` is rejected at the API edge instead of
  silently producing an empty target list.

### Accessibility

- Global search input gets an explicit `aria-label`.
- Small badges (icon picker, background category counts) bumped from
  0.7 rem → 0.75 rem to meet the 12 px minimum readability target.

### Removed (internal)

- `Store.MigrateLegacyPromotedScans()` — a one-time helper for
  reopening pre-1.7.5 internal-development scans. Never present in
  any tagged release; safe deletion.
- `AsyncContent.svelte` component — declared but never imported.

### Migration notes

- **Upgrading from any v1.x → v2.0.0 is automated.** Schema
  migrations run on first boot via `CREATE TABLE IF NOT EXISTS` +
  idempotent `ALTER TABLE` helpers; no manual SQL or version-skip
  restrictions.
- **SQLite backups from any v1.x release are forward-compatible.**
  Restoring an old backup into the v2.0 binary triggers a graceful
  process exit (the running connection becomes stale against the
  newly-restored file); systemd / docker-compose auto-restart picks
  it back up and re-runs migrations on the restored DB.
- **JSON config exports from any v1.x version still import cleanly.**
  Exports never carried a HOPS version stamp; the importer parses
  whatever's there and merges with existing dashboards by path.
- Network Discovery data is naturally absent from old exports — run a
  fresh scan after import to populate it.

### Documentation

- README, USER_GUIDE, QUICKSTART, DEPLOY all updated for Network
  Discovery, Phase 4 detectors, Diagnostics view, target exclusions,
  and the v2.0 release framing.
- ROADMAP moves Network Discovery from Tier 4 wishlist to **Done**.
  Tier 4 retains widget framework and service-integration items.
- Landing page at `docs/index.html` updated with v2.0 capabilities.
- A new `Local launcher agent + per-device tiles` Tier 4 entry
  captures the post-2.0 product direction we discussed.

## [1.7.0] - 2026-05-25 — Note tiles, global search, keyboard nav, multi-column groups

Four roadmap Tier-1 features land together. All four are additive — existing
dashboards load and behave exactly as before; the new capabilities only
appear when you opt into them.

### Added

- **Note tiles.** A new tile *type* alongside the existing link tile,
  picked via a **Tile type** dropdown at the top of the tile edit modal.
  Notes render a name and an optional longer description, have no click
  action, and are excluded from status checks. Useful as section
  headings, layout breaks, scratchpad text, or stand-ins for services
  you haven't set up yet. The edit modal hides URL / icon / open-mode /
  status-check fields when **Note** is selected.
- **Global search.** Press `/` anywhere (outside text inputs) to open a
  search modal that indexes every tile across every dashboard. Filter
  by tile name, URL, or description; arrow keys to move through the
  result list, **Enter** to open the highlighted tile, **Esc** to close.
  Results show the dashboard → tab → group breadcrumb so it's obvious
  where each match lives. Notes jump to their parent dashboard since
  they have no URL of their own.
- **Keyboard tile navigation.** Arrow keys move focus between dashboard
  tiles in browse mode using spatial nearest-neighbour selection
  (off-axis distance weighted ×2, so up/down picks the column above and
  left/right picks the row's neighbour). Focused tiles get a blue halo.
  **Enter** activates the focused tile. Disabled in Edit Mode so it
  doesn't fight selection and drag.
- **Multi-column group layouts.** Each group has a new **Row Width**
  setting (Full / Half / Third), set via the group edit modal. Two Half
  groups sit side-by-side, three Third groups fit on a row, and any
  combination that doesn't fit cleanly wraps the over-sized group onto
  its own row. On narrow screens (below ~768 px) everything collapses
  back to full width regardless of setting. Width is a manual choice —
  drag-and-drop only reorders groups, it never changes widths.

### Documentation

- README, USER_GUIDE, QUICKSTART, DEPLOY, ICON_MANAGEMENT and the
  GitHub Pages landing page all updated for the four new features and
  bumped to v1.7.0. USER_GUIDE gains a dedicated **Tile types**
  subsection, a **Multi-column group layouts** subsection, and an
  expanded **Keyboard Shortcuts** chapter covering `/` search and
  arrow-key navigation.
- ROADMAP gained a new Tier 4 entry — **Network discovery + draft
  dashboard** — as the prerequisite for the widget framework and
  service-integration work that comes after it.

### Notes

No data migration needed. Configs from v1.6.x load as-is: tiles with no
`type` field are treated as links, groups with no `width` field render at
full width.

## [1.6.1] - 2026-05-24 — Settings page polish

A small follow-up to v1.6.0 — UX polish on the new Settings page, plus a
User Guide section. No data migration, no API or behaviour change.

### Changed

- **Navbar simplifies on `/settings`.** The dashboard tabs, font-size
  controls, theme picker, export/download icon, and Edit-mode toggle
  are hidden on the Settings page — none of them apply there. The
  logo, Help, About, the Settings cog itself, and login/logout
  remain. Normal full navbar returns the moment you navigate to an
  actual dashboard.
- **Reverse-proxy CIDR list is now a list-builder, not a JSON
  textarea.** Each configured CIDR shows as a removable chip; an input
  + Add button (or Enter) appends new entries. Client-side validation
  catches obvious typos before they leave the browser; the server
  still runs strict `net.ParseCIDR` on save. Empty state explains
  itself ("No CIDRs configured — HOPS will not honour forwarded
  headers"). The on-the-wire format is unchanged.

### Documentation

- New **Server Settings** section in [USER_GUIDE.md](USER_GUIDE.md)
  describing what the Settings page is, how to reach it, live vs
  restart-required, and the common reasons you might change a value
  (debug logging, reverse-proxy CIDRs, port changes, larger backgrounds,
  more aggressive status checks).

## [1.6.0] - 2026-05-24 — GUI-configurable runtime settings

A meaningful step in HOPS's GUI-first principle: all admin-tunable runtime
knobs now live in one place — the admin **Settings** page — and are no
longer scattered across CLI flags, environment variables, or hardcoded
constants. This is a breaking release for operators who use environment
variables or the `--port` flag.

### Added

- **Admin Settings page** at `/settings` (accessible from the Settings
  button next to Backups in the admin header). Lists every runtime knob
  with inline help, defaults, validation bounds, and a *Restart required*
  badge where applicable. Saves are validated server-side and stored in
  a new `app_settings` table in SQLite.
- **Live updates** for knobs that don't need a restart — change the log
  level, login rate limit, status-check interval/timeout, session
  lifetime, or upload caps in the GUI and the running server picks up
  the change immediately, no restart needed. Other knobs (port, trusted
  proxies, HTTP server timeouts) are marked *Restart required*.
- **Settings covered** (14 total): server port; log level; reverse-proxy
  trusted CIDRs; login rate limit per IP per minute; session lifetime
  hours; status-check interval and per-request timeout; per-endpoint
  upload caps (config import / background / icon); the four HTTP server
  timeouts (read-header / read / write / idle).
- New `/api/settings` admin endpoints — `GET` returns the full schema
  and current values; `PUT /api/settings/{key}` updates one with
  validation.

### Changed (breaking — operator-visible)

- **Removed the `--port` CLI flag.** The port is now stored in settings
  (default `8080`). Operators must remove `--port 8080` from their
  systemd unit / docker-compose / startup script — the new binary
  rejects the flag at startup. Change the port via the GUI thereafter.
- **Removed the `LOG_LEVEL` environment variable.** Set the log level
  via the GUI (Settings → Logging → Level).
- **Removed the `HOPS_TRUSTED_PROXIES` environment variable.** Set the
  trusted-proxy CIDR list via the GUI (Settings → Reverse proxy →
  trusted_cidrs); the input is a JSON array.
- The `config.Config` struct shrinks to just `DataDir` and `FrontendDir`
  (the two genuine bootstrap flags). Everything else moved to the
  settings service.

### Hardening

Also folded the remaining v1.5.6-planned hardening items into this release:

- **PopupModal tile-URL scheme validation** (LOW-5). The two "Open in…"
  anchors in the popup modal now route through `safeOpenUrl` and only
  accept the rendered `href` if `isValidUrl` passes — `javascript:` /
  `data:` / `vbscript:` schemes can no longer be opened from the popup,
  matching `Entry.svelte`'s existing behaviour.
- **Frontend dependency advisories** (LOW-6). Ran `npm audit fix` —
  `@sveltejs/kit` moved from 2.49.1 → 2.61.1 (and transitive bumps).
  Build + 163 test cases still pass. The remaining 4 low-severity
  advisories chain from `cookie <0.7.0`, which `@sveltejs/kit` pins as
  a sub-dependency; they are upstream-blocked until kit ships a release
  that bumps it. `npm audit fix --force` is **not safe** here — it
  proposes downgrading kit to a pre-release 0.0.30, which would nuke
  the app.
- **New `--host` CLI flag** for binding to a specific interface (e.g.
  `--host 127.0.0.1` for loopback-only when HOPS sits behind a same-host
  reverse proxy). Empty default preserves the historical "bind all"
  behaviour. This is a flag, not a setting, because restricting the
  bind interface must be possible without first reaching the GUI.

### Upgrade notes

For an existing v1.5.x install:

1. Edit the HOPS systemd unit (or docker-compose, or any other launcher)
   to remove the `--port 8080` argument from the ExecStart / command —
   the new binary will refuse to parse it.
2. If you had `LOG_LEVEL` or `HOPS_TRUSTED_PROXIES` set in the
   environment, note their values; they are now ignored. Set them in
   the GUI after the first boot.
3. Defaults are seeded automatically on first start, so a fresh
   `/api/settings` listing will already have sensible values.
4. The `data/` SQLite database gains a single new table (`app_settings`).
   The migration is idempotent; no manual step required.

## [1.5.5] - 2026-05-20 — Hardening follow-up

Low-severity hardening items from the v1.5.4 penetration test. No data
migration is required.

### Security

- **Request bodies are capped before they are read.** Config import,
  background upload, and icon upload now wrap the request body in
  `http.MaxBytesReader` (50 MB / 50 MB / 8 MB), so an oversized upload is
  rejected up front instead of being buffered into memory or spilled to
  disk.
- **Error messages no longer echo parser or filesystem internals.** The
  config-import / converter failures, the image-decode failure, and the
  backup list/create/restore/delete failures now return a generic message
  to the client; the underlying error is logged server-side instead.

## [1.5.4] - 2026-05-20 — Security hardening

A security-hardening release following a full penetration test of HOPS. No
data migration is required.

### Security

- **Forced password change is now enforced server-side.** Previously the
  "change the default password" gate was a frontend redirect only — every
  admin API endpoint was reachable while the flag was still set. The auth
  middleware now blocks all protected routes (except change-password and
  logout) until the password has actually been changed.
- **Login rate limiting can no longer be bypassed with a spoofed
  `X-Forwarded-For` header.** `X-Forwarded-For` / `X-Forwarded-Proto` are
  now honoured only from configured trusted proxies (new
  `HOPS_TRUSTED_PROXIES` environment variable — comma-separated CIDRs).
  Left unset, the headers are ignored and the rate limiter keys on the
  real connection address, so the 20/min login limit cannot be defeated.
- **SSRF hardening on the status checker.** Status-check requests are
  refused if the target resolves to a link-local address (the
  `169.254.0.0/16` range where cloud-metadata endpoints live), to a
  multicast or unspecified address, or uses a non-HTTP(S) scheme.
  Validation is applied at connection time, so it also covers redirects
  and DNS rebinding. LAN and loopback targets remain allowed — HOPS is a
  homelab dashboard and those are its legitimate monitoring targets.
- **Uploaded SVGs can no longer execute script.** Icon and background
  responses are served with a strict `Content-Security-Policy`
  (`default-src 'none'; sandbox`), so an SVG containing `<script>` cannot
  run even when opened directly. `<img>` embedding is unaffected.
- **A Content-Security-Policy is now sent on all app responses** —
  blocking external script loading, `<object>`/`<embed>` plugins,
  `<base>` hijacking, cross-origin form posts, and data exfiltration to
  hosts other than the Iconify icon CDNs.
- **Session cookies are marked `Secure`** when the request arrives over
  HTTPS (directly or via a trusted proxy that sets `X-Forwarded-Proto`).
- **All other sessions are invalidated when a password is changed**, so a
  session captured beforehand stops working.
- Bumped `golang.org/x/image` to v0.40.0, clearing a WEBP-decode panic
  advisory (GO-2026-4961) that affected 32-bit builds.

### Notes

- **All HOPS dashboards are public** — there is no per-dashboard privacy
  model. Anyone who can reach an instance can view every dashboard.
  SECURITY.md now states this explicitly; put HOPS behind an auth-aware
  reverse proxy or a restricted network if its contents are sensitive.
- The backend now builds with **Go 1.25** (required by the updated
  `golang.org/x/image`).

## [1.5.3] - 2026-05-19 — Modal backdrop escape via portal

### Fixed

- **Modal backdrops not covering the full viewport.** `TabPanel`'s `.tab-content-wrapper` uses `backdrop-filter: blur(...)` to dim the dashboard background, which CSS treats as a containing block for `position: fixed` descendants. Any modal opened from inside a tab (edit-tile, edit-group, icon picker, confirm dialogs) had its full-screen backdrop pinned to the tab content box instead of the viewport, leaving dashboard tiles visibly bleeding through on the sides. Fixed by adding a `portal` Svelte action ([`portal.ts`](frontend/src/lib/utils/portal.ts)) that mounts the modal backdrop directly onto `document.body`, escaping every ancestor stacking context. Applied to the shared `Modal` component, `IconPickerModal`, and `ConfirmModal`.
- The z-index bump from 1.5.2 is retained; together with the portal fix, nested modals now layer cleanly over their parents.

## [1.5.2] - 2026-05-19 — Icon picker z-index fix

### Fixed

- **Icon picker modal rendering behind its parent edit modal.** When opening the icon picker from the Tile/Group/Tab edit modal via the Browse button, the picker's backdrop sat at the same z-index as the parent modal, causing the parent form to bleed through and intercept clicks. Bumped `IconPickerModal` to `--z-modal-overlay` (1100), the same tier used by `PopupModal` and `IframeModal`, so child icon pickers always paint on top of the modal that opened them.

## [1.5.1] - 2026-05-19 — Bundled assets + accurate docs

This patch fixes a packaging gap in v1.5.0 where the bundled icons and background presets weren't actually shipped to end users, and corrects documentation claims that didn't match the running code.

### Fixed

- **Bundled icons and background presets now ship with the binary.** v1.5.0 documented "bundled icons and presets" but they were under `data/` (gitignored, not copied by Dockerfile, not included in release tarballs) — so fresh installs got no app/service icons and no preset backgrounds. The ~2,300 homarr-labs/dashboard-icons SVGs and ~90 curated background images are now embedded directly into the HOPS binary via `//go:embed` ([`backend/internal/assets/`](backend/internal/assets/)). Binary size grows from ~17MB to ~62MB but installs are now fully self-contained.
- **Removed undelivered feature claims.** The "Auto-fetch favicon" tile option was documented and had a UI checkbox but no implementation — checkbox and field removed, claim dropped from CHANGELOG/QUICKSTART/USER_GUIDE/docs site. ICMP status monitoring was documented but only HTTP is implemented — copy + dead `'icmp'` enum value removed. "Wide" tile size was listed in feature copy but the type only supports small/medium/large — listing corrected.
- **Inflated numeric claims corrected.** Bundled icons: `~7,000` → `~2,300` (actual file count). Background presets: `64` → `~90`. Generic Iconify seed icons: `1,900+` → `~155`. Iconify framing made explicit that the 200,000+ icons are loaded on demand from iconify.design rather than bundled.
- Migration comment in `database.go` no longer mentions ICMP.

### Notes

- No database migration is required. Existing installs will pick up the bundled icons/presets on next start via the existing idempotent seed path.
- The release artifact format is unchanged; only the binary contents grew.

## [1.5.0] - 2026-05-19 — Initial release

HOPS is a self-hosted homepage dashboard for your homelab, configured entirely through a GUI — no YAML or JSON files. v1.5.0 is the initial public release.

### Highlights

- **GUI-first editor** — Drag-and-drop tiles, groups, and tabs. Add anything by clicking, never by editing a config file. Cancel any edit and nothing changes — every action is committed only on Create/Save.
- **Multiple dashboards** at different URLs (`/home`, `/network`, `/media`, etc.) from one install. Each dashboard has its own tabs, groups, tiles, background, and theme.
- **Public dashboards, private admin** — `http://<host>:8080/<dashboard-path>` needs no login, so dashboards can be shared with family, pinned to wall tablets, or scanned via QR. The admin page at `/` is the only thing behind authentication.
- **Built-in QR code generator** — A scannable QR for any dashboard URL from the admin panel. Open dashboards on a phone without typing.
- **Single binary** + SQLite. No external runtime dependencies. Multi-arch Docker image at `ghcr.io/weaversgrainthorpe/hops:latest` (linux/amd64 + linux/arm64 — works on Raspberry Pi 3B+/4/5/Zero 2 W).
- **~2,300 bundled app/service icons** (homarr-labs/dashboard-icons collection) plus 18 curated categories of generic Iconify icons (Containers, Media, Networking, Audio, Cameras & Surveillance, Smart Home & Sensors, and more) plus access to 200,000+ Iconify icons by name (loaded on demand from iconify.design) plus custom image uploads (auto-resized to 128×128 PNG).
- **Move and copy** groups and tiles between tabs from the editor (in addition to drag-and-drop within a tab).
- **Background slideshow** with ~90 curated images, per-dashboard or per-tab. 18 transition effects (crossfade, slide, zoom, blur, flip, swirl, dissolve, glitch, kenburns, and more, plus a Random mode that picks a different one each slide).
- **Optional per-tile status checks** showing up/down indicators.
- **Imports your existing config** from Homer, Dashy, or Heimdall — try HOPS without redoing your bookmarks.
- **Built-in security**: forced password change on first login, bcrypt password hashing, CSRF protection on all mutations, HttpOnly session cookies, path-traversal hardening, rate limiting, security headers, graceful shutdown, SQLite foreign key enforcement.
- **Mobile-friendly** — responsive layout adapts at 480px / 768px / 1024px breakpoints. Editing is disabled on phone-sized screens; browsing and tile-opening work everywhere.
- **Robust save pipeline** — every mutation runs through a serialized queue that reads the latest state at execution time, eliminating the classic stale-snapshot races that can cause data loss when users drag, edit, and delete in rapid succession.

### Tech stack

- **Backend**: Go 1.24 (single static binary), `modernc.org/sqlite` (pure-Go, no CGO), stdlib `net/http`, `log/slog`
- **Frontend**: SvelteKit 2 + Svelte 5 (with runes), TypeScript, Vite 7
- **Storage**: SQLite with WAL mode, foreign key enforcement, idempotent migrations and icon seeds
- **Container**: Multi-stage Docker build, non-root user, multi-arch (linux/amd64 + linux/arm64)
- **License**: MIT

### Getting started

See the [Quick Start guide](QUICKSTART.md) for a full walkthrough, or jump straight in:

```yaml
# docker-compose.yml
services:
  hops:
    image: ghcr.io/weaversgrainthorpe/hops:latest
    ports: ["8080:8080"]
    volumes: [hops-data:/app/data]
    restart: unless-stopped
volumes:
  hops-data:
```

Then `docker compose up -d` and open `http://localhost:8080`. Default login `admin/admin` — you'll be forced to set a new password on first login.
