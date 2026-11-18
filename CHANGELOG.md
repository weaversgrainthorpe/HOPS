# Changelog

All notable changes to HOPS (Home Operations Portal System) will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### SSH script tiles

#### What you'll notice
- **Run a script on another computer from a tile.** A new tile type,
  **SSH script**, runs a script on one of your computers when you click it
  and shows what it prints, live. Restart a service, pull new images, check
  a disk: one click, no terminal, and HOPS never holds an SSH key or a
  password.
- **One line to set up a computer.** **Settings › HOPS helpers › Add a
  computer** gives a line to paste on that computer (Linux, Windows or
  macOS). It
  installs the small **HOPS helper**, which starts with the computer, runs
  with nobody signed in and connects out to HOPS, so nothing on the
  computer listens on the network.
- **The folder is the list.** Every script in the computer's **HOPS
  actions** folder (`~/HOPS actions` on Linux and macOS, `Documents\HOPS
  actions` on Windows) is an action; the tile dialog lists them. Scripts run as the
  account that ran the line.

#### Added
- **SSH script** tiles with **Computer**, **Script**, **When it's clicked**
  (*Run straight away*, or ask first), **Show what the script prints**,
  **Stop it after** a number of minutes or hours, and **Who can run it**.
  A new SSH script tile starts on **Only people signed in to HOPS**, so it
  is safe by default; choose **Anyone who can see this dashboard** to let
  anyone who can open HOPS run it without signing in. A duplicate, a copy
  and a HOPS import keep the tile's own setting, and a tile that doesn't
  say (in a file you import, say) counts as signed-in only.
- **The run window**: output line by line with a timer and **Stop**, error
  lines marked, and a clear end: *Finished*, *Failed: the script ended with error code N*, *Stopped by
  you*, *Stopped after its time limit*, or why the end wasn't seen. Stop and
  the time limit end the whole script, including programs it started. The
  window keeps the last 2,000 lines and says how much it trimmed; HOPS keeps
  1 MB of each run for anyone who opens it later.
- **The tile shows its run**: a ring round its edge while it runs, a tick
  when it finishes, a shake and a red edge when it fails (the red edge
  stays until the next run).
- **Settings › HOPS helpers**: each computer's state, system, helper
  version, account and folder; its actions (and the files it skips, with
  why); rename and remove; and lines to **update** the helper (keeping its
  pairing and folder), **move** it when HOPS's address changes, and
  **uninstall** it (the HOPS actions folder is kept). The list keeps itself
  up to date, and a failed first install takes its computer back out.
- A first install puts four harmless example scripts in the folder, the
  same on every computer, so there is something to try at once:
  *example-say-hello*, *example-system-info*, *example-slow-count* (live
  output, the timer and Stop) and *example-fails* (a failed run). An
  update never puts back one you deleted from the folder.
- **An SSH script tile shows whether its computer is connected** before you
  click it: the status dot link tiles use, green when connected, red when
  offline or not set up on this HOPS, and it changes within about 30
  seconds without a reload. A tile only for people signed in shows no dot
  to anyone who isn't.
- USER_GUIDE: a new section, [SSH script tiles](USER_GUIDE.md#ssh-script-tiles),
  with example scripts and why it works this way.

#### Good to know
- Scripts are their author's responsibility: HOPS only runs them and shows
  what they print.
- On Windows the installing account must be an administrator, and scripts
  run from a scheduled task with no stored password, so they can't use that
  account's network-share credentials.
- If the helper restarts during a run (an update, a reboot), the script
  ends with it.
- On a Mac, macOS keeps the helper out of Desktop, Documents, Downloads,
  iCloud Drive and other disks: keep the HOPS actions folder (and what
  scripts touch) elsewhere, or give the helper Full Disk Access. The
  install warns about such a folder.
- On plain `http://` the install line and the helper's link to HOPS aren't
  encrypted: use `https://`, or a network you trust.

### Multi-select in edit mode

#### What you'll notice
- **Act on many tiles and folders at once.** Deleting four tiles used to
  mean four rounds of select, delete and confirm. Now tick them and press
  **Delete** once: one question names what goes, and one **Undo** brings
  them all back.
- **Tick boxes show you can select.** Point at a tile or folder in edit
  mode and a round tick box appears in its corner; on a touch screen they
  are always there. Once you tick one, all of them show. A plain click still
  selects just one tile or folder, as before.
- **A bar of actions while you tick**: *N selected*, **Cut**, **Copy**,
  **Paste**, **Move or copy to…**, **Make a folder**, **Size ▾**, **Status
  checks ▾**, **Delete** and **Clear (Esc)**. Its right-click menu
  lists the same actions in the same order. It sits above the first row, so it never
  covers a tile and nothing moves when it appears; on a phone it scrolls
  sideways.
- **Drag them together.** Drag any ticked tile or folder and the rest come too, with
  a stacked ghost showing how many. Hold them on a tile to make a folder
  with that tile first.

#### Added
- **Select everything on …** (in … for a folder) on a folder's, a tab's and a tab's empty-space
  right-click menu ticks everything directly inside it. For a folder, it
  says how many of them aren't on screen (on another page, or in a
  minimised folder).
- **Make a folder** puts the ticked tiles and folders in a new folder where the first
  of them was, in reading order, with **Undo** in its message.
- **Move or copy to…** sends the ticked tiles and folders to the end of a tab, on this
  dashboard or another one, saving both at once. Pasting a copy onto
  another dashboard's tab puts the copies at the end of the tab too. After a
  move to another dashboard, **Undo** brings them back while that is safe
  (nothing changed on either dashboard since); otherwise HOPS says why,
  naming the dashboard, and changes nothing.
- **Size ▾** sets every ticked tile to one size; **Status checks ▾** turns
  checks **On** or **Off** for every ticked tile with a link. Each says what
  it skipped and why (folders, tiles in a folder whose tiles are all the
  same size, notes, SSH script tiles, tiles without a link).
- **Copy** and paste of several tiles and folders keeps them in reading order, as one
  **Undo** step, and leaves the pasted tiles and folders selected.
- USER_GUIDE: [Selection](USER_GUIDE.md#selection), the new [The selection
  bar](USER_GUIDE.md#the-selection-bar), dragging several at once, and
  [Moving to another dashboard, and its
  Undo](USER_GUIDE.md#moving-to-another-dashboard-and-its-undo).

#### Good to know
- A ticked folder carries everything inside it: a tile inside a ticked
  folder counts once, with its folder.
- Every bar action, and every group drop, is one **Undo** step. After an
  **Undo** of a group delete, **Make a folder** or a move to another
  dashboard, the tiles and folders come back ticked, ready for your next action.
- Switching tab clears the selection, so an action only ever acts on tiles and folders
  you can see. **Select everything on …** on another tab, and an **Undo** that
  ticks tiles and folders on another tab, show that tab with them still ticked.
- A move to another dashboard has no **Redo**, and a copy to another
  dashboard has no **Undo** there (the copies are new tiles and folders). While a move,
  or its Undo, is on its way, the editor waits (*Moving to ‘Lab › Main’…*,
  *Undoing the move…*); with no answer in 20 seconds, or an error from a
  proxy rather than from HOPS, HOPS says it can't tell and reloads to show
  where they are.
- **Delete** (of one tile or folder, or many) offers **Undo** in its message, like the
  bar's other actions. **Select** in a tile's or folder's right-click menu
  ticks it without Ctrl/Cmd-click (handy on a touch screen).
- Holding **Ctrl** to copy works for a group drop, but not over a tile:
  making a folder there is refused until you let go of Ctrl, and then
  moves them.

#### Fixed
- A selected tile's outline showed on every theme: on themes with a
  gradient accent it used to disappear.
- With a folder and something inside it both selected, the right-click
  menu, **Move or copy to…** and **Delete** act on the folder once, instead of
  counting (or refusing) the tile inside it.
- Every **Delete**, from a menu, a dialog, the bar or the key, asks with the
  same words.

#### Known limits
- On the narrowest screens, the smallest folders can't fit three or more
  warnings in their title bar while editing: the last one runs past the
  folder's edge.

### Smaller changes

- **One way to choose a picture**: every icon (tiles, folders, tabs, detectors, icon fingerprints and Discovery
  categories) is chosen in the same icon editor, and its **Browse** list is **Settings › Icons** itself, so the
  same search finds the same icons, Material Design and Simple Icons included (one that needs the internet is
  marked **Online only**). The background picker is **Settings › Backgrounds**' list, with its search, sorting,
  pages and bigger previews; **From address** copies a picture into HOPS for backgrounds as it does for icons
  (a background still pointing at another site says **Online only** and offers **Copy into HOPS**), and both
  pickers add a category with the same form as Settings.
- **Plainer words everywhere**: when something fails, HOPS says what happened and what to do, in one sentence when
  it has no reason to give (*HOPS didn't say why. Try again; if it keeps happening, see Settings › Logs.*), never
  *Invalid JSON*, *Config unavailable* or a raw network error; **Check all links now** describes each failure in the
  tile badge's own words and its button is **Turn on status checks**; a scan says *Checking 254 addresses…* and
  what may be missing instead of naming ARP or mDNS; a refused setting names the setting by its label and says the
  allowed range; **About HOPS** shows one **Version** line; the log level choices are *Everything*, *Normal*,
  *Warnings and errors* and *Errors only*; **Edit dashboard › Settings** names its rows like Global settings;
  the restore question is three short sentences; and **Hide recently used** says how to show it again.
- **Restarting, errors and notices look and read the same everywhere**: **Restart HOPS** is one box on Global settings
  and for a restore waiting on **Backups**; Restart HOPS, Restore and Factory reset end with an *Also affected* line
  (who else is signed in, a dashboard being edited and its unsaved changes, and that viewers see a reload); messages
  that say to restart HOPS say where (**Settings › Global settings › Restart HOPS**), and when the server answers
  with errors Settings lists the other ways to restart it; every *Couldn't load …* has **Retry**; information and
  warning notes take the theme's colours; pickers and dialogs link to the Settings page that manages their
  categories (the background picker's own **Add category** moved there); **Backups**' buttons are in its title
  row; the upload size limit sits under **Upload** on Icons and Backgrounds; **Remove from HOPS** asks the same
  question as deleting an icon in use; a tab's right-click menu has **Tab order…**; and Recently used's **⋯**
  button reads on any background picture.
- **Dialogs and buttons work the same way everywhere**: every pop-up closes with the **×** at its top right
  (no second **Close** at the bottom); a dialog's buttons sit at its foot, with **Cancel** beside the action;
  deleting a background picture HOPS couldn't check now stops if the picture is in use and lists where, as icons
  do, each place with **Locate**; **Edit…** on an icon and on a background is one dialog; every upload, **Dismiss**,
  **Rename…** and busy button looks the same; the editing toolbar fits a phone screen with **Save** always in view;
  Detectors' and Fingerprints' buttons sit on their own line under each row; and badges say *Built-in* as written.
- **Lists work the same way everywhere**: a long list pages once it shows more than 25 (now Detectors too);
  each list has one count (its heading's total, and *Showing 3 of 12* while a search or filter is on); a search
  with no results says *Nothing matches …* with **Clear search** or **Clear filters**; **Built-in icons**'
  Source is a row of buttons with counts; and Detectors sorts with **Sort by**, like Icons and Backgrounds.
- **One set of words for the same things**: anything HOPS comes with is **Built-in** and anything you made is
  **Yours** (Detectors, Fingerprints, icons); on and off is always **On** / **Off** with a **Turn off** /
  **Turn on** button; messages say what happened with the name in quotes (`Renamed "Old" to "New"`); errors say
  "Couldn't …"; and a category that no longer exists is explained the same way everywhere.
- **Plainer wording throughout**: buttons, labels, messages and errors say what
  they do for you, where to look and what to do next, in HOPS's own words
  (dashboards, tabs, folders and tiles); no raw error text or internal ids.
- **The new HOPS icon**: the HOPS rabbit under three hop cones, on every
  icon, the browser tab and the logo. Reinstall HOPS on your phone to get
  it.
- **Take everything out, then delete folder** on a folder's right-click menu moves everything in
  it out to where the folder sits, then deletes the folder, in one undo
  step.
- **Five small animations**: switching tabs slides the new tab in; after
  Undo or Redo, what changed glows briefly; an SSH script tile shows its run
  on its edge; in Settings › HOPS helpers a computer that comes online
  pulses and a new one slides in; and a **Copy** button shows a tick once it
  has copied. They follow the **Animations** setting and reduced motion.
- **Text size and theme in Settings too**: the **A** buttons and **Theme
  settings** are in the top bar on every page, and Settings follows the text
  size and theme you choose, as dashboards do.
- **Nothing moves when you start or stop editing**: folder names, their
  icons and buttons, tile names and the Recently used row stay exactly where
  they are; edit mode's tick boxes, handles and notes are drawn over or
  beside them. A folder too narrow for its **−** is minimised by clicking
  its name, in both modes.
- **Every Settings page is laid out the same way**: the same title, a short
  introduction under it and the same sub-headings, the sidebar names each
  page by its own title, the browser tab says which settings page is open (for example **Icons —
  HOPS**), and the pages that aren't in the sidebar (Tab order, a scan's
  results, New discovery scan) have a **‹** link back at the top.
- **Lists look and work the same everywhere**: every row about a tile on
  Dead links, Check all links now, Duplicates and Blocked status checks
  (and the places in Settings › Icons and Backgrounds) shows the tile's
  icon, its name and where it is, then its details and the same buttons. A
  short filter (such as Duplicates' **Show**) is one row of chips with their
  counts, a long list of categories is a **Category** drop-down (now in the
  icon picker and a dashboard's background gallery too), every search box
  is called **Search**, an empty list says so in one way, and loading just
  says **Loading…**.
- **One control for each kind of input, one look for each kind of thing**:
  links are underlined everywhere; dialogs come in four sizes; the delete
  question is a normal dialog with its × at the top right; field labels are
  bold, hints sit under any error; every slider, number with a unit, search
  box, Tick all, progress bar, Copy and download works the same way; a
  number out of range is refused with the range, never quietly changed; a
  search says **Found n of m** beside the box; Add to HOPS picks where a
  tile goes in the same tree as Move or copy; importing fingerprints shows
  what will happen before anything is imported; the three **Your …
  categories** sections are one and the same (no category icon to choose);
  and every animation follows **Animations** (Settings › Global settings ›
  Look & motion).
- **Same words, same colours**: notices across the top of the page (offline,
  unsaved changes kept, a newer HOPS, a save conflict, HOPS's own notices)
  follow your theme preset like every other notice; a folder's size notes
  say in plain words what isn't shown at full size, with no grid sizes, and
  grow with the text size; its fix is a plain **Make this folder big
  enough** button beside the one red mark; **Theme settings** shows each
  mode and preset as you click it (**Cancel** puts back what you had);
  search closes with the same **×** as every dialog; and the Factory reset
  page says a safety backup is taken first and where to restore it.
- **After a restore, Settings › Backups shows what really happened**: it
  says **Restoring…** while HOPS restarts, then asks you to sign in and opens
  Backups again. If HOPS didn't restart, it says so, and a restore that is
  still waiting has a **Restart HOPS now** button beside **Cancel the
  restore**. **Other ways to restart HOPS** names the service HOPS really runs
  as, and lists only the ways for its own system.
- A folder's tab shows its whole name while there is room, instead of
  cutting it short at a fixed width.
- A script run's result and error lines are readable on dark themes.
- **Check all links now** on Settings › Dashboards › Dead links tests every
  link tile's address once (SSH tiles by connecting to their port),
  whatever its status-check settings, lists the ones that didn't answer and
  why, and **Watch these** turns status checks on for the ones you tick. The
  summary always says what wasn't tested (SSH script tiles, notes, addresses
  HOPS never contacts…).

### Folders that open where they are

#### What you'll notice
- **A folder inside a folder opens where it sits.** Click it and it opens
  among the other tiles, with its own title bar, so you never lose your
  place. Before, it replaced its parent's contents and you climbed back out
  through a path in the title bar.
- **Click an open folder's name to close it,** on the tab or inside a
  folder, in edit mode too. One folder is open at a time in each folder.
- **Tiles are the same size at every level.** A tile inside three folders is
  as big as the same tile on the tab; nothing is shrunk to fit.
- **Folders keep the size you gave them.** Opening a folder inside one never
  makes it bigger or moves what is around it. What doesn't fit goes on the
  next page. On a smaller screen too: 3.1 drew a folder taller on a laptop or
  tablet when its tiles didn't fit; now it stays the size you gave it, in view
  and edit mode alike. Its tiles go onto its next pages, and any tile shown
  smaller is named in a note on the folder. To show more at once, make the
  folder bigger in edit mode.
- **Every folder pages, at any depth,** with one navigator (« ‹ 1 2 3 › »).
  A folder inside a folder has its page arrows in its title bar. In a narrow
  folder the navigator drops parts, but it never disappears.
- **Edit mode shows what viewers see,** with the same places and the same
  pages, and every tile and folder has its pencil, however deep it is.
- **Phones keep your sizes.** A phone shows your tiles at their sizes in
  fewer columns (a Medium is a third of the screen, a Large two thirds)
  instead of one long column. An open folder takes the full width, at the
  height you gave it, and pages the rest.
- **Slower, smoother animations** (about 1.5 to 2 seconds), so you can follow
  what moved. **Duplicate** now splits the tile in two, and the copy
  pulls away into its place.

#### Added
- **A maximum for folders inside folders.** A folder inside a folder shows at
  most 4 × 3 of its tiles, then pages; with fewer, it opens smaller. In edit
  mode, open it and drag the handles on its edge to change the maximum, in
  whole tiles (its title bar shows it, for example *max 4 × 3*). The handles
  stop at one tile and at the size of the folder around it.
- **Hold over a folder to open it while dragging.** Hold a dragged tile over
  a closed folder and it opens where it is, so you can drop the tile exactly
  where you want it among its tiles, at any depth. Move away and it closes
  again. If you drop inside it, it stays open.
- **Drop into open folders at any depth,** on any page: hold over a folder's
  › arrow to turn its page. A folder never refuses a drop for lack of room;
  the extra tiles go to its next page.
- **Each tile at its own size, or all the same.** A folder's dialog has
  **When open, its tiles are**: *Each at its own size* or *All the same size*
  (at its **Contents size**). New folders keep each tile's size; folders
  from 3.1 stay all the same size, so they look as before.
- **A 3 × 3 preview, or a folder icon.** **When minimised, show** offers *Icons of what's inside, 2 × 2*
  or *Icons of what's inside, 3 × 3*, or *A folder icon* (its own icon, or a
  plain folder icon when it has none).
- **Size for new tiles and folders** (Edit dashboard › Settings): the size of the tiles and
  folders you add to that dashboard from now on. Tiles and folders you already have keep
  their size.
- **The name and icon are suggested from the Address.** Type a link tile's
  address and HOPS suggests a name and an icon: from a known app, the site's
  icon for public sites such as google.com, or the page's title. It never
  replaces what you typed or picked, and always says what it did. The
  tile dialog now asks for the Address first.
- **No icon.** A link or SSH tile can be text only: its name and description,
  centred.
- **A note can have an icon,** drawn like a link tile; without one it looks
  as before.

#### Changed
- **Tiles and folders moved aside go directly below.** When you drop or resize something
  over other tiles and folders, each one moves down to sit directly below it, and what
  is underneath moves down too, so nothing jumps to the bottom of the tab.
- **A folder that holds folders needs a little more room** (at least 13
  half-steps across), so any folder inside it can open with its title bar.
  On upgrade, such folders that were smaller are made bigger once, the tiles and folders
  next to them move down, and a notice lists them.
- Adding, duplicating, moving or copying into a folder is never refused for
  room: neighbours are pushed below, and tiles that don't fit go on the next
  page, which is shown.
- Which folders inside folders are open isn't kept after a reload; folders
  on the tab are remembered as before.

#### Fixed
- **Every uploaded icon is in your icons.** An icon uploaded from a tile
  is now always listed in **Settings › Icons** and under **Your icons** in
  the picker, so you can find it, use it again, see where it's used and
  manage it. Icons that earlier versions didn't list are added to
  **Uploads** when HOPS starts, named after the tile that uses them; if
  one can't be added, a notice says which and why. The tile's editor names
  the icon (*Uploaded icon: Plex*) instead of *Custom uploaded icon*. Restoring an older backup keeps the icons
  you uploaded since: they stay in **Uploads**, named after their file.
- **No hidden pages on the narrowest phones.** A folder open more than
  about seven levels deep has no room for its page arrows on a 320-pixel
  phone. Its bar now says *More tiles: minimise a folder above to page this
  one*, and tapping the note shows its next page. A few levels deeper,
  where there's no room to show a folder at all, tapping it says *Too many
  folders open to show this one here. Close one above it.* instead of
  opening an empty sliver.
- **The connection dot says when HOPS isn't answering.** A check that gets no
  reply in 15 seconds shows the dot in amber as *Backend not answering*, with
  **Retry**: a state of its own, not "offline" and not an error.

### Five sizes and a finer grid

#### What you'll notice
- **Five sizes on one slider.** Small, Small+, Medium, Medium+ and Large,
  for tiles and for the contents of folders. Your existing sizes look the
  same as before.
- **An automatic, reversible upgrade.** Your 2.x, 3.0 and 3.1 dashboards
  upgrade on first start and look the same. A protected copy
  (`pre-3.2-upgrade`, or `pre-v3-migration` for 2.x) is taken first, and
  going back to 3.1.0 is a restore of it (see DEPLOY.md).

#### Added
- **A finer grid.** Folders can be placed and resized in half-steps.
- **Folder minimum sizes.** Each contents size has a smallest folder (for
  example 6 × 8 half-steps for Medium); dragging below it stops there.

#### Changed
- **The connection dot stays out of the way when the logo is hidden.** On a
  dashboard whose left section is hidden or shows custom text, the dot is
  hidden while HOPS can reach its server and appears (red or amber) the
  moment it can't, or when HOPS stops answering. With the logo shown nothing
  changes.
- **Settings that can be turned off are a tick box.** **Sign out after
  being idle for**, **Edit mode times out after**, **Also keep backups
  newer than**, and a dashboard's own edit-mode timeout are a tick box that
  turns them on, with the amount (and hours or days) shown only when
  ticked. Unticked is stored as 0, as before; no setting changes.
- **Units sit after the box.** Settings in seconds, minutes, hours or days
  show the unit after the box (like MB for uploads) instead of in the
  label, and it follows the value (1 hour, 24 hours).
- The upgrade clears settings left over from HOPS 2 that nothing uses any
  more (an old folder's `collapsed`, `displayStyle` and `width`, a tile's
  `_sourceGroupId`), so they are not listed as unrecognised.
- The list of unrecognised settings in edit mode is one line, with the
  details under **Show which**.
- A 3.2 export can't be imported into 3.1 (3.1 says it is from a newer HOPS).

### Smarter status checks, and saves that never hide settings
- Status checks can now be tuned per tile: its own timeout, which answers count as up, and text the page must contain.
- A failed status check now says why on the tile (timed out, unexpected answer, text not found).
- Saving a dashboard with fields HOPS doesn't recognise is now refused and names them, instead of keeping them silently. Fields already stored from an older import don't block saving; the editor lists them once and can remove them.
- Settings › Dashboards › Blocked status checks also lists tiles that have their own status rules.

### Discovery: better recognition

Network Discovery names more of what it finds, and you can teach it the
rest yourself, from the screen, without waiting for a release.

#### What you'll notice
- **Services that change a little still match.** Detectors can now match on
  patterns instead of exact text, so a renamed page or a slightly different
  title is still recognised. Pi-hole is the first built-in to use this.
- **Fewer unknown icons.** A new list of icon fingerprints names favicons
  that no detector claims, and a scan result you don't recognise can be
  added to it in one click.
- **Your customised detectors are not left behind.** If a release changes a
  built-in detector you had customised, HOPS tells you and lets you compare,
  keep yours or go back to the new built-in.

#### Added
- **Patterns in detectors.** In Manage detectors, add body, title and header
  patterns (case-insensitive regular expressions). A pattern that doesn't
  compile, would match an empty piece of text, or is too short or too long is
  refused when you save, with the reason.
- **Certificate names.** A detector can match the name on a service's
  certificate, by name or by pattern. A certificate match alone gives
  medium confidence; with a page match as well, the detector's own
  confidence applies. A detector can use certificates alone.
- **Icon fingerprints** (Settings › Discovery › Icon fingerprints). Browse,
  filter, add, edit and delete your own favicon-to-name entries, and switch
  built-in ones off.
- **Import and export of fingerprints** as CSV, with a report that says what
  was added, skipped and refused, and why. Fingerprints are included in
  backups.
- **Recognise this icon…** on a scan result: pre-filled from the page's favicon, and
  shows "Known as ..." when HOPS already knows it.
- **Updated-built-in notice.** A customised built-in detector that a release
  has since changed is flagged, with **Compare**, **Keep mine** and **Reset
  to built-in**. Detectors whose stored record is damaged are now listed, so
  you can delete them.

#### Changed
- Pi-hole is recognised by pattern, so renamed pages still match.
- A detector's own favicon hashes are checked first; the fingerprint list is
  the fallback, at medium confidence.

#### Fixed
- A broken custom detector now shows a warning on the scan instead of
  silently vanishing from it.
- Scans no longer reload every detector for each host, so they do less
  redundant work.

### New

- **One look for dates and times.** Every date and time in HOPS now looks the
  same way (*18 Nov 2026, 14:02*), in each viewer's own time zone, with
  seconds only in Settings › Logs. Choose another look for everyone in
  Settings › Global settings › Look & motion › **Date and time style**:
  *18/11/2026 14:02*, *2026-11-18 14:02* or *Nov 18, 2026, 2:02 PM*.
- **A newer HOPS is easy to spot.** About HOPS says whether a newer HOPS is
  on GitHub (as of your last Check now), with a link to what's new and how to upgrade, and a dot on the
  ⓘ button tells a signed-in admin. HOPS never checks by itself: only an
  admin pressing Check now in About HOPS asks GitHub (it sends nothing about
  you), and About HOPS says when it last checked.
- **Settings › Backgrounds.** One page for your background pictures: upload
  them, rename them, move them between categories and delete them. Laid out
  like the Duplicates report, and working like Settings › Icons: one
  **Search**, **Category** and **Sort by** at the top for both your
  pictures and the built-in ones, the same **Upload** button, pages with
  **Rows per page**, and a bigger picture (with its picture and file size)
  when you point at, Tab to or tap one. Under each picture, every
  dashboard, tab and folder that uses it is listed by name (*Home › Media ›
  Services*), each with **Locate** to take you there and **Edit…** to
  choose its background, saved straight to that dashboard without edit
  mode. Search finds a picture by a place that uses it too. Deleting a picture
  that is in use names every place first and says what they will show
  instead, and edit mode marks any place whose picture is missing. The
  built-in pictures are listed too, with where they are used. The
  background picker links to the page.
- **Only one browser edits a dashboard at a time.** While a dashboard is
  open in edit mode, HOPS stops every other browser and device from
  changing it, and says who has it: *'Lab' is being edited in another
  browser (Chrome on Windows, since 10:42). Save or discard there first.*
  A forgotten browser never locks you out: **Take over editing** takes the
  dashboard, and the other browser is told and keeps its unsaved changes.
  An edit left idle past the dashboard's edit-mode timeout stops blocking
  others. Restore and factory reset are refused, with the reason, while
  any dashboard is being edited.
- **Restart HOPS from Settings.** **Settings › Global settings › Restart
  HOPS** lists the saved settings it will put in use, restarts, waits for
  HOPS to answer again and tells you whether everything you saved is now
  in use. **Other ways to restart HOPS** gives the command for each way of
  installing it.
- **Choose where HOPS listens, safely.** **Listen on** (Settings › Global
  settings › Server) is *Every network connection* or *This computer only*
  (for a reverse proxy on the same machine). HOPS tries a new **Port**
  before saving it and refuses one another program is using, and refuses a
  choice that would lock you out: *This computer only* from another device,
  either setting inside a container, or **Listen on** while HOPS was
  started with `--host`. If HOPS can't use the saved port or address when
  it starts, it goes back to the last one that worked and says so at the
  top of Global settings.
- **Fit to contents.** In edit mode, a folder's right-click menu and the
  selection bar make the folder just big enough for what's in it. It never
  happens on its own, and it never goes below the folder's smallest size.
  When a folder stops getting narrower, its handles say why.
- **Closed folders look like what's inside.** A closed folder's preview
  draws its tiles as small tiles, and a folder inside it as a small copy of
  that folder, in its own colour and shape.
- **Tick several tabs.** In edit mode, tick tabs in the tab strip, then
  **Move or copy to…** another dashboard, **Duplicate** or **Delete** them
  together; **Select all tabs** ticks the rest. With one tab ticked, the
  bar also offers **Edit** and **Select everything on** that tab, as its
  right-click menu does.
- **Duplicate a whole dashboard** from Settings › Dashboards. The copy is
  named *(Copy)* and goes right after the original.
- **Order dashboards in the Dashboards list.** Settings › Dashboards orders
  your dashboards itself, like Tab order: move buttons, drag, tick several
  and move them together, **Sort by name**, **Undo**, and one **Save**. The
  separate Dashboard order page is gone; its old address opens the list.
- **Search finds tabs, on every dashboard.** Search has a title, a **This
  dashboard** / **All dashboards** switch, and **All**, **Tabs**,
  **Folders** and **Tiles** chips, each showing how many it matched. A
  dashboard that couldn't be loaded is named, with its own **Retry**, so a
  search never looks complete when it isn't.
- **An icon from any picture's address.** The icon picker's **From
  address**: paste a picture's web address, check the preview, and **Add**
  saves it to your icons once. The tile then uses HOPS's own copy, so it
  still shows if the website changes or goes away.
- **The same icon tools everywhere.** The icon picker offers what Settings ›
  Icons does: edit and delete your icons (seeing where each is used first),
  add, rename and delete categories, and upload into a category. Every
  category chip shows how many icons it holds, and **Your icons** shows
  every icon you uploaded or HOPS found, with where it came from when its
  category doesn't already say so. Settings › Icons lays them out like the
  Duplicates report: under each icon, every tile, folder, tab and dashboard
  that uses it is listed, a tile with **Locate** and **Edit…** (change its
  icon there and it moves under its new icon). Search finds an icon by a
  tile or place that uses it too.
- **Settings › Icons: one search for everything.** One **Search**,
  **Category** and **Sort by** at the top filter both **Your icons** and
  **Packaged icons**, and each heading counts its matches. **Category**
  shows how many icons each category holds, with **Uploads** and
  **Discovered** first and the rest A to Z (the icon picker and **Upload
  into** use the same order). Point at, Tab to or tap an icon's picture
  to see it large with its name and source; **Edit…** shows it large too.
- **Rows per page.** Packaged icons, Your icons (over 50), Icon
  fingerprints and Settings › Backgrounds page with a folder's page buttons (« ‹ 1 2 3 › »), *Showing
  x–y of n*, and **Rows per page** 25, 50, 100 or 200, remembered per list
  in this browser.
- **The background category "Uploaded" is now "Uploads",** the same as
  on Settings › Icons. It is renamed when HOPS starts, unless you had given
  it another name or one of your own categories is already called Uploads.
- **"Found on your network" is now "Discovered".** The built-in category
  for icons HOPS saves from your devices' pages is renamed when HOPS
  starts, unless you had given it another name.
- **Services recognised by how their icon looks.** When no app claims a
  page, HOPS compares the page's icon with the icons it ships with; a close
  match names the service and says *Matched by its icon*. Discovery, the
  tile dialog and **Add to HOPS** all use it.
- **A small, checked list of built-in icon fingerprints.** HOPS now knows
  the favicons of 16 apps (Sonarr, Radarr, Uptime Kuma, Proxmox and others),
  each checked against what the real app serves; switch any off on
  Settings › Discovery › Icon fingerprints.
- **Your own Discovery categories.** Add, rename, re-icon and delete your
  own categories under **Your categories** at the bottom of Settings ›
  Discovery › Detectors, as on Settings › Icons and Settings › Backgrounds.
  Detectors, icon fingerprints and scan results can use them, and
  **Add *n* to dashboard** names each new folder and gives it its icon from
  the category. Deleting one that is in use first asks where its detectors,
  fingerprints and results go (Other first). The built-in categories stay
  as they are.
- **A page's own icon, kept once.** When HOPS knows no icon for an address,
  a new tile gets the page's own icon, saved once into **Discovered** in
  your icons; the same picture is never saved twice.
- **Act on report rows.** Rows on Dead links, Duplicates, Check all links
  and Blocked status checks have **Locate**, **Edit…**, **Open address** and
  **Delete**, and the report updates the row without being run again.
- **Edit Discovery results before adding them.** **Edit…** on a scan result
  opens the tile dialog; **Add *n* to dashboard** replaces *Promote*.
- **One Edit dashboard dialog.** The pencil in Settings › Dashboards and the
  **Dashboard** button in edit mode open the same dialog, which now starts
  with the dashboard's name and address.
- **The Add to HOPS bookmark has its own page** under Settings › Dashboards.
- **The Sample shows all five tile sizes.**
- **The tabs stay at the top while you scroll.** On a long dashboard the
  tab bar stays just under the top bar, and so does the Recently used row,
  except on a short screen (a phone, or a window under about 700 px tall),
  where only the tabs stay. It is on by default; turn it off in **Settings ›
  Global settings › Look & motion › Keep the tabs and Recently used at the
  top while scrolling**.
- **A party.** In edit mode, triple-click the HOPS logo for a dancing bunny
  under shimmering hops, until you press Escape (or tap, on a touch
  screen). The old Konami code is gone.

### Improved

- **Copies are named one way.** **Duplicate** always names the copy
  *<name> (Copy)*, then *(Copy 2)* and so on. **Paste** and **Move or copy
  to…** add *(Copy)* only when the name is already taken where the copy
  lands, and a move never renames. After **Duplicate** or **Paste**, the
  page scrolls to the new copy and highlights it.
- **Edit mode keeps your place.** Turning edit mode on or off no longer
  jumps back to the top of the dashboard, and nothing moves sideways.
- **What you can't use looks it.** A button you can't use right now is
  dimmed everywhere (it used to keep its look with a dashed edge), and the
  selection bar is easier to read.
- **Cut shows what's cut.** Cut tiles and folders are dimmed with a dashed
  edge, and the bar says how to paste them. A cut ends when you leave edit
  mode; a copy stays.
- **Status dots give names room.** A tile's name uses the space the status
  dot doesn't need, and Small and Small+ tiles get a smaller dot.
- **Type an address without https://.** In the tile dialog, an address such
  as `nas.lan` gets `https://` added when you leave the field or press
  Enter, then HOPS looks it up.
- **Every bar action reaches inside ticked folders.** **Size ▾** and
  **Status checks ▾** now include the tiles inside a ticked folder, as the
  guide says.
- **Global settings, regrouped.** Server, Sign-in & security, Look & motion,
  Uploads, Editing, Status checks, Discovery, Backups and Advanced (folded
  away), in plainer words, with a unit on every number and one badge for
  settings that apply after a restart.
- **Big transfers finish on slow links.** Backup uploads and downloads,
  imports, exports and picture uploads get the time their size needs,
  instead of being cut off by the general time limits.
- **A good sign-in no longer counts against the limit.** Only failed
  sign-ins count toward **Failed sign-ins allowed per minute**.
- **A failing tile is still checked at least once an hour** (or at its own
  interval, if that is longer), however long it has been failing.
- **Pictures inside imports and backups** are limited by the largest size
  HOPS allows, not by your current upload settings. In an uploaded backup, a
  picture that is still too big is left out and named, and the rest of the
  backup is kept.
- **Folder and tab colours work like a tile's.** Their dialogs have the
  tile's **Colour** section, with text and icon opacity, and **No icon**.
- **One word for each action** across the app (for example **Minimise**,
  **Edit dashboard**, **Background…**), and icons that mean the same thing
  everywhere: import, export, upload and download each have their own.
- **Buttons look and read the same everywhere.** **Edit…**, **Retry**,
  **Cancel**, **Close** and **Delete** each have one icon, word and look
  (no more "Try again", "Reload", "OK" or "Done" for the same thing), the
  rows on Dashboards, Backups and Discovery share one button style, Cancel
  always comes before the action, and dialogs that keep a change end with
  **Save**. In a scan's results, an address that isn't a web page has a
  visible **Copy** button.
- **Problems look the same everywhere.** When a list can't be loaded, every
  page says which list and why, in the same red notice, with **Retry**; if an
  older copy is still shown, it is dimmed and says it may be out of date.
  "Can't reach the HOPS server" is one notice, on dashboards and in
  Settings, in your theme's colours, with **Retry**. In Search, a failure no
  longer looks like "no matches". Error words are easier to read on dark
  themes, messages say "Couldn't …", and messages after you delete, save or
  copy something name it (for example *Deleted "Home"*).
- **Dialogs look and work the same everywhere.** About, Help, Theme
  settings, the icon picker and the background picker now share every
  other dialog's look, title bar with an icon, close button and Escape;
  windows that only show information end with **Close**. Every delete
  question names what goes (*Delete "Home"?*) and says *This can't be
  undone.* where it can't, and deleting a background picture from a
  dashboard, tab or folder dialog lists where it is used first, as
  **Settings › Backgrounds** does. **About HOPS** says in plain words what
  the **Offline copy** is for and whether it is working.
- **Fields and settings work the same everywhere.** Text fields and drop-down lists in
  every dialog have one look and follow your text size (never so small that a
  phone zooms in). A **Colour** background is picked from the same swatches
  as tile, folder, tab and icon colours; a colour you saved that isn't a
  swatch keeps a swatch of its own, so it is never changed unless you pick
  another. **Show background picture** is a tick box with *On*/*Off*, like
  every other on/off. In **Settings › HOPS helpers**, renaming a computer or
  changing HOPS's address takes **Save** (**Cancel** puts it back), says
  *Not saved yet* until then, and leaving the page asks first. The icon
  upload names every picture type it takes.
- **A smaller download**: about 62 MB instead of 91 MB (amd64). Pictures
  and icons are stored compressed, and the background presets are smaller
  files that look the same.
- **Settings › HOPS helpers.** **Remove from HOPS** lists the tiles that use
  the computer, each with **Locate**. A computer added twice under one name
  is flagged on the older one. The "connected" message shows on the
  computer it added. The Windows uninstall line is short (HOPS serves the
  uninstall), asks for administrator rights itself, and says plainly when
  you click No.
- **Discovery reads a page the way the tile dialog does.** A scan uses the
  icon the page names (not only `/favicon.ico`), and a placeholder page
  title such as *Loading..* is never used as a name.

### Fixed

- **Imports from Homer, Dashy and Heimdall list everything they leave
  out.** Before, tags, Homer's theme, header links and smart cards, Dashy's
  status checks and app settings, every Heimdall icon, and settings HOPS
  doesn't know were dropped without a word. Now each is listed when the
  import finishes, starting *Not brought in:* and naming the tiles,
  folders or apps it is about, with what to do where there is something
  to do (choose an icon under **Icon** in the tile's dialog, turn on a
  **Status check**, pick a theme in **Theme settings**). Folder icons HOPS
  can draw now come across, a closed Dashy section stays closed, and a
  Dashy tile of grouped links becomes a folder of those links.
- **The note when you drag a folder smaller than it can go** is now short and in plain words ("It can't be any shorter: it needs room for its title, one tile and the page bar."), with no grid numbers.
- **"Orange glow" and "Raspberry Pi cluster" backgrounds** showed another
  preset's picture; each now has its own.
- **Built-in backgrounds that didn't match their names** have been put right.
  Every built-in picture is now different from all the others and has a
  name of its own. Pictures that were copies of another, or showed something
  else (a piggy bank as "Connected living", for example), have new pictures,
  and "Voice assistant" shows a modern speaker. Others have clearer names,
  such as "Blue abstract", now "Pink to orange", and "Smooth blue", now
  "Amber to red". A few have moved to a better category, such as "Warehouse
  shelves" to Storage. Dashboards, tabs and folders already using them are
  unaffected.
- **Slideshows saved by HOPS 3.0.0 with the "fade" transition** no longer
  show a warning: "fade" is read as Crossfade and saved that way.
- **The Category list** on Settings › Icons and Settings › Backgrounds now
  shows a clear "Other categories" heading below Uploads and Discovered.
- **A scan interrupted by a restart** no longer shows *Pending* for ever: it
  is marked failed, and the scan list says why.
- **A folder stored smaller than its contents need** no longer stops you
  saving other changes to its dashboard (an edit from a report, Duplicate,
  a move or copy onto it). Only a save that makes a folder too small is
  refused.
- **A folder inside a folder** no longer jumps bigger than the folder
  around it when you start to resize it.
- **Locate in edit mode** no longer says a tile's tab is gone while the
  editor is still loading.
- **Duplicate in the tab dialog** can't drop changes you made in the dialog:
  it waits until you save them, and says so.
- **No lost edits from Settings.** Saving a dashboard from Settings ›
  Dashboards while it is open in edit mode, or has unsaved changes, is
  refused with the reason. If the dashboard you are editing is deleted
  elsewhere, the editor says so and lets you keep your changes as a new
  dashboard.
- **Dragging a tile into a folder** animates in the right order: the tile
  moves, then appears in the folder.
- **On Windows, the HOPS helper** no longer leaves a folder behind in
  Windows' temporary folder when installed from an ordinary window, and its
  messages say network failures in words.

### Security

Security fixes from an independent review. Upgrading is recommended.

- **Every request has a size limit**, and the sign-in form a small one.
- **Signed-out viewers see less.** A status check's reason is a short plain
  phrase without addresses or replies, and a tile's own status rules are
  not sent to them. For an SSH script tile only people signed in to HOPS
  may run, its computer, script and time limit aren't sent either. With
  **Show what the script prints** off, a run's output is never sent to
  anyone. HOPS's notices are shown only to people signed in.
- **No private details in an offline copy.** A browser signed in to HOPS
  keeps no offline copy of your dashboards, and drops one it had;
  signed-out viewers keep theirs. About HOPS says *Off while you're signed
  in*.
- **The HOPS helper is harder to tamper with.** Installs and updates check
  the download as administrator before running it, and prepare it in a
  folder only the administrator can change, on Linux, macOS and Windows. On Linux and
  macOS the helper won't run a script, or use a HOPS actions folder, that
  other users can change, and it runs at most 16 scripts at once.
- **Warnings for plain http://.** The helper's install, update, move and
  uninstall lines warn when HOPS's address isn't `https://`.
- **Tighter limits.** Rate limits treat a whole IPv6 network as one
  address. The helper install and uninstall scripts, a helper's reports and
  the status dots' read now have limits too.
- **Errors in words.** Pages anyone can open answer a fault in words, never
  with internal error text.
- **Backups never hold a sign-in;** restoring one signs everyone out.
- **Upgrading to 3.2 signs everyone out once,** so sign-ins kept in older backups can't be used.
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
