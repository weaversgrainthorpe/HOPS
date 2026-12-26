# HOPS - Home Operations Portal System

**Version 3.2.0** · **[weaversgrainthorpe.github.io/HOPS →](https://weaversgrainthorpe.github.io/HOPS/)**

HOPS is a self-hosted homepage dashboard for your homelab: one page (or
several) of tiles that open your router, NAS, Proxmox, media server and
everything else you run. You build it by clicking and dragging in the
browser. There are no config files to write.

It's one program with its own database (SQLite) and web interface built in.
Download it, run it, open it in a browser. It runs on Linux, Windows, Docker
or a Proxmox container. Runs on 64-bit Raspberry Pi, Zero 2 W and up.

![HOPS demo](docs/screenshots/demo.gif)

**New to HOPS?** [Install it](#install) (a few minutes), then follow
**[Zero to Dashboard Hero](QUICKSTART.md)** to build your first live
dashboard in about 15 minutes. The [Guided tour](USER_GUIDE.md#guided-tour)
takes it from there, in about an hour and a quarter, in short parts you can
do in any order.

## Why another dashboard?

Yes, there are already plenty of homelab dashboards: Homer, Dashy, Heimdall,
Homepage, Organizr, Homarr, and more. If you're using one and happy with it,
stick with it. Seriously.

I created HOPS because none of them matched what I wanted:

- **100% GUI editing.** Click, drag, and configure everything in the
  browser. No YAML. No JSON. No "simple" config files that inevitably become
  not-so-simple. Even the server settings (port, log level, backups, rate
  limits) are set on the Settings page. If you enjoy hand-crafting config
  files, HOPS isn't for you.
- **One file.** A single binary plus a SQLite database. No runtime, no
  dependencies. Docker works too if that's your thing.
- **Power without complexity.** Multiple dashboards, tabs, folders inside
  folders, backgrounds, themes, status checks, and a network scan that adds
  the services you already run. All through the UI.

HOPS won't be for everyone. That's fine. But if you've been frustrated
editing YAML indentation at 11pm, or wished you could just *click* to add a
new bookmark, give it a try. Already on Homer, Dashy or Heimdall? HOPS can
import your existing setup, so trying it doesn't mean starting over.

## New in 3.2

- **Run scripts from a tile.** An **SSH script** tile runs a script on one
  of your computers and shows what it prints. Add the computer in
  **Settings › HOPS helpers** with one line; HOPS holds no SSH keys or
  passwords. A new script tile can be run only by someone signed in, unless
  you choose **Anyone who can see this dashboard**.
- **Tick many at once.** Tiles, folders and tabs have tick boxes, and one bar
  at the top deletes, moves, resizes or makes a folder of everything ticked.
- **5 sizes and a finer grid**, from Small to Large. Your 3.0 and 3.1
  dashboards move over by themselves and look as they did.
- **Folders that open where they sit.** A folder keeps the size you gave it
  and pages what doesn't fit. **Fit to contents** makes a folder on a tab
  just big enough.
- **Folders start the same for everyone.** A folder starts open or
  minimised as its **Starts** setting says, in every browser. Opening or
  minimising one while you look lasts for that visit, and edit mode shows
  the saved state.
- **Smarter status checks.** Each tile can have its own wait time, the
  answers that count as up, and text the page must contain. A failed check
  says why in plain words.
- **One way to choose an icon or a background.** One icon editor and one search, with
  **Cancel** and **Save**. Add icons and backgrounds by their web address
  (**From address**), and keep them in your own categories, each with its
  own icon (**Manage categories** on each Settings page). Every upload goes
  into **Uploads**. Every icon and background lists the places that use it, and
  deleting one in use names them all first, each with **Locate**.
- **Discovery knows more.** It recognises services by patterns and
  certificate names too, and you can **Edit…** a result before adding it.
  **Settings › Discovery** shows your latest scan itself, kept until you
  start another or click **Clear**, so you can pick from it when you like.
- **Sites from a file.** Give HOPS your browser's bookmarks, your reverse
  proxy's settings or an nmap file (**Settings › Discovery › Sites from a
  file**): it checks every address in it, on your home network or on the
  internet, and offers the sites that answer as tiles, with their names and
  their icons copied into HOPS.
- **Admin only dashboards.** Tick **Admin only** in a dashboard's settings
  and only you, signed in, can see it.
- **Phones show your dashboards only.** A phone gets a **☰** menu for text
  size and theme; Settings, editing and signing in need a tablet or
  computer.
- **A new Sample** shows off HOPS on 5 tabs (Home, Homelab, Tiles,
  Folders and Look), named **Sample 3.2**, with a small **Admin tools 3.2**
  dashboard beside it that only you see when signed in.
- **Search everything.** Search tabs, folders and tiles on every dashboard.
  Every list says *Found n of m* beside its **Search**.
- **One editor at a time.** 2 browsers never overwrite each other's work,
  and **Take over editing** ends an edit left open somewhere else.
- **Settings you'll use.** **Date and time style**, **Animations**, tabs that
  stay at the top while you scroll, **Restart HOPS**, and **Listen on** and
  **Port**, checked before they're saved. A setting changed in another
  browser tab shows up when you come back, with no reload.
- **Tab order** and dashboard order lists: tick rows, move them to the top,
  the bottom or a place you choose, or sort by name.
- **Add to HOPS** shows a tree of your dashboards, tabs and folders, so you
  pick where the new tile goes.
- **Dead links** remembers its last **Check all links now**, and you can
  filter and sort it. **Duplicates** shows what a merge keeps.
- **Imports say what they left out**, one line each, starting *Not brought
  in:*.
- **A newer version, when you ask.** **About HOPS › Check now** asks GitHub
  only when you click it. HOPS never checks by itself.
- **Safer by default.** Backups never hold a sign-in, people who aren't
  signed in aren't sent status-check reasons or script details, and request
  sizes are limited.
- **The same look everywhere.** Links are underlined, a yes/no question is a
  normal dialog, every setting has the same layout, and in a narrow window
  the edit toolbar folds to icons.

See the [Changelog](CHANGELOG.md) for everything.

## HOPS 3: the big rework

HOPS 3 is a big rework of how dashboards are laid out and edited.

- **Folders, and folders inside folders.** Tiles and folders sit anywhere on
  each tab's grid, in 5 sizes. A folder can hold tiles, other folders,
  or both. Folders page when they're full, can start minimised, and come in
  7 **Look**s: Rounded, Simple tab, and 5 folder shapes, with the
  tab on the left, centre or right.
- **A new drag-and-drop editor.** Drag tiles and folders around, drop a
  tile on another and hold to make a folder, or drag onto a tab's name to
  move it there. Tick several (tick boxes, or Ctrl-click) and act on them
  together. Right-click for **Edit**,
  **Duplicate**, **Cut**, **Copy**, **Move or copy to…** and more, and paste
  across tabs and dashboards. **Undo** and **Redo** step back through every
  change, and nothing is kept until you click **Save**.
- **Home and away addresses.** A tile can have an **Away address** for when
  you're out (Tailscale, VPN or a public address). A **Home** / **Away**
  button in the top bar picks which one tiles open, per browser.
- **Your view, your browser.** Home/Away, theme, text size and the optional
  **Recently used** row are remembered by each browser, so your phone and
  your desktop can differ, and nobody else's view changes. Folders start
  open or minimised as you set them, the same for everyone.
- **Status checks that stay quiet.** A tile's check is **On** or **Off**
  (Off by default). The global setting, dashboards, tabs and folders can
  each turn status checks **Off** for everything inside them. Checks accept self-signed HTTPS and count a login
  prompt as up. **Settings › Dashboards › Blocked status checks** lists
  tiles that are On but stopped that way.
- **Add to HOPS.** Drag a bookmark to your browser's bar. On any service's
  page, click it, and HOPS opens with the address, name and icon filled in;
  then pick where the tile goes in a tree of your dashboards, tabs and
  folders.
- **Dead links and duplicates.** One page lists tiles whose status check has
  been failing for a while; another finds tiles that point at the same
  address and merges them on your say-so.
- **Network Discovery** finds 90+ common homelab services, now including
  AI tools, and keeps your latest scan for you to pick from.
- **Backgrounds everywhere.** A background image, colour or slideshow behind the
  dashboard, behind each tab, or inside a folder.
- **SSH tiles.** Give a host, port and user. Clicking opens your computer's
  SSH app, and the status check is a TCP connect.
- **SSH script tiles.** Click a tile to run a script on another computer
  and watch what it prints. A small HOPS helper, set up with one line from
  **Settings › HOPS helpers**, runs the scripts in that computer's **HOPS
  actions** folder; HOPS stores no SSH keys or passwords. See
  [SSH script tiles](USER_GUIDE.md#ssh-script-tiles).
- **Note tiles** for headings, reminders and scratchpad text.
- **Imports** from Dashy, Homer and Heimdall, with a list of anything HOPS
  couldn't bring across.
- **Backups with retention.** HOPS backs itself up when it starts, before
  every save, and before a restore, reset or upgrade. You choose how many to
  keep. A backup download includes its images. Restoring takes a safety
  backup first, then HOPS restarts itself.
- **Automatic upgrade from v2.** See [Upgrading from HOPS 2](#upgrading-from-hops-2).
- **New ways to install:** a one-line Linux installer and a Proxmox VE
  container script.

3.1 added **Export all**, **Text colour**, folder descriptions and the
**offline copy** that opens your dashboards when HOPS can't be reached.

## Screenshots

<table>
  <tr>
    <td width="33%" valign="top" align="center">
      <a href="docs/screenshots/dashboard-hero.png"><img src="docs/screenshots/dashboard-hero.png" alt="The Sample dashboard on a desktop" /></a>
      <p align="center"><sub><b>Dashboard</b>: tiles and folders on a tab, with a background</sub></p>
    </td>
    <td width="33%" valign="top" align="center">
      <a href="docs/screenshots/folders.png"><img src="docs/screenshots/folders.png" alt="Open folders, folders inside folders, and folder shapes" /></a>
      <p align="center"><sub><b>Folders</b>: open, nested, and in 7 looks</sub></p>
    </td>
    <td width="33%" valign="top" align="center">
      <a href="docs/screenshots/edit-mode.png"><img src="docs/screenshots/edit-mode.png" alt="Edit mode with the editing toolbar and a selection" /></a>
      <p align="center"><sub><b>Edit mode</b>: drag and drop, undo and redo, save when you're done</sub></p>
    </td>
  </tr>
</table>

<table>
  <tr>
    <td width="25%" valign="top" align="center">
      <a href="docs/screenshots/icon-picker.png"><img src="docs/screenshots/icon-picker.png" alt="Icon picker" /></a>
      <p align="center"><sub><b>Icon picker</b>: about 16,940 built-in icons plus your own, all kept inside HOPS</sub></p>
    </td>
    <td width="25%" valign="top" align="center">
      <a href="docs/screenshots/settings.png"><img src="docs/screenshots/settings.png" alt="The Settings page" /></a>
      <p align="center"><sub><b>Settings</b>: dashboards, backups and every server setting, in the GUI</sub></p>
    </td>
    <td width="25%" valign="top" align="center">
      <a href="docs/screenshots/qr.png"><img src="docs/screenshots/qr.png" alt="A dashboard's QR code" /></a>
      <p align="center"><sub><b>QR codes</b>: open any dashboard on a phone, no typing</sub></p>
    </td>
    <td width="25%" valign="top" align="center">
      <a href="docs/screenshots/discovery.png"><img src="docs/screenshots/discovery.png" alt="Starting a Network Discovery scan" /></a>
      <p align="center"><sub><b>Network Discovery</b>: tell it where to look and how thoroughly</sub></p>
    </td>
  </tr>
</table>

<table>
  <tr>
    <td width="50%" valign="top" align="center">
      <a href="docs/screenshots/edit-tile.png"><img src="docs/screenshots/edit-tile.png" alt="The tile dialog" /></a>
      <p align="center"><sub><b>Tile dialog</b>: every option in one place, nothing hidden in config files</sub></p>
    </td>
    <td width="50%" valign="top" align="center">
      <a href="docs/screenshots/mobile.png"><img width="65%" src="docs/screenshots/mobile.png" alt="A dashboard on a phone" /></a>
      <p align="center"><sub><b>Phone</b>: the same dashboard, sized for a small screen</sub></p>
    </td>
  </tr>
</table>

## Install

Pick one. The **[Installation & Deployment Guide](DEPLOY.md)** has every
detail. Once HOPS is running, **[Zero to Dashboard Hero](QUICKSTART.md)**
builds your first dashboard with you.

**One-line installer** (Linux with systemd: Debian, Ubuntu, Raspberry Pi OS,
a Proxmox container). Installs HOPS as a service that starts on boot. Run it
again to upgrade; if the new version doesn't start, it puts the old one back.

```bash
curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash
```

**Proxmox VE container.** In the Proxmox host shell, this creates a small
Debian 12 container and installs HOPS in it:

```bash
curl -fsSLO https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-proxmox.sh
bash hops-proxmox.sh
```

**Docker** (x86-64 and 64-bit ARM). Use the
[`docker-compose.yml`](docker-compose.yml) in this repo (or the one in the
[Installation & Deployment Guide](DEPLOY.md)), then:

```bash
docker compose up -d
```

**Single binary** (Linux, macOS). Download one file and run it:

```bash
curl -LO https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-linux-amd64
chmod +x hops-linux-amd64
mkdir -p data
./hops-linux-amd64 --data ./data
```

On a Mac, use the `darwin` file for it (see [Platforms](#platforms)); to have
HOPS start with the Mac, see [macOS (launchd)](DEPLOY.md#macos-launchd).

**Windows** (PowerShell). The same single file; to run it as a service, see
[Windows (NSSM)](DEPLOY.md#windows-nssm).

```powershell
curl.exe -LO https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-windows-amd64.exe
mkdir data
.\hops-windows-amd64.exe --data .\data
```

If the data folder's path has spaces and you put it in quotes, don't end it
with a backslash: `--data "C:\HOPS Data"`, not `--data "C:\HOPS Data\"`.
HOPS says so if you do. A data folder on a network share
(`\\server\share\…`) works too. If the share can't keep HOPS's database in
its normal mode, which is slower, the log warns and Settings shows a notice.
On any system, a `?` or `#` in the data folder's path is fine.

Then open `http://<your-server>:8080` and sign in with the password `admin`.
HOPS makes you choose a new password straight away.

> HOPS's database is HOPS's own. Don't change it with other tools (such as DB Browser for SQLite or the sqlite3 command): it can break your setup in ways HOPS can't always repair.

Make every change in HOPS itself, and keep copies with **Settings ›
Backups** (see [Backup & restore](DEPLOY.md#backup--restore)).

### Platforms

| You have | Download |
|----------|----------|
| Linux, x86-64 | `hops-linux-amd64` |
| 64-bit ARM: Raspberry Pi 3, 4, 5 or Zero 2 W with a **64-bit** OS, and other ARM64 boards | `hops-linux-arm64` |
| macOS (Intel / Apple Silicon) | `hops-darwin-amd64` / `hops-darwin-arm64` |
| Windows, x86-64 | `hops-windows-amd64.exe` |

- HOPS needs a **64-bit** OS. 32-bit systems aren't supported, and the
  installer refuses them. The original Pi Zero / Zero W can't run a 64-bit
  OS; the smallest Pi HOPS is built for is a Zero 2 W with 64-bit Raspberry
  Pi OS.
- Linux (x86-64) and Windows are tested on real machines.
- **Raspberry Pi:** runs on 64-bit Raspberry Pi, Zero 2 W and up.
- **macOS:** tested on an Intel Mac with macOS 14. The Apple Silicon build
  is not yet tried. If you try it, please
  [tell us how it went](https://github.com/weaversgrainthorpe/HOPS/issues).

### Upgrading from 3.0 or 3.1

Install 3.2 over your 3.0 or 3.1 with the same data folder and start it.
HOPS takes a protected backup, then moves your dashboards to the finer 3.2
grid by itself; they look as they did. A 3.2 export can't be imported into
3.1. See [Upgrading from 3.0 or
3.1](DEPLOY.md#upgrading-from-30-or-31) and the User Guide's [Upgrading
from 3.0 or 3.1](USER_GUIDE.md#upgrading-from-30-or-31).

### Upgrading from HOPS 2

It's automatic. Install v3 over v2 with the same data folder and start it.
On its first start, HOPS 3 takes a protected backup of the whole v2 database
(pinned on Settings › Backups as *Before the upgrade to* that version) before it converts anything. If
that backup fails, it doesn't convert. The backup is never deleted
automatically, and it's your way back to 2.2.1. Ticked tiles are set to On and
unticked ones to Off, so exactly the tiles 2.2.1 checked are checked now. If you started HOPS 2 without `--data`, its data is in
`../data`, while HOPS 3 looks in a `data` folder next to the program. When
HOPS 3 finds HOPS 2's database there instead of its own, it shows a page
with the `--data` to use and creates nothing.

You don't need to export and import. See [Upgrading](DEPLOY.md#upgrading),
[Upgrading from v2 with install.sh](DEPLOY.md#upgrading-from-v2-with-installsh)
and [Rolling back from 3.x to 2.2.1](DEPLOY.md#rolling-back-from-3x-to-221).

## Features

### Layout and editing
- Multiple dashboards, each at its own address (`/home`, `/network`,
  `/media`); a new dashboard's path follows its name
- Tabs on each dashboard; tiles and folders on each tab's grid, in 5
  sizes: Small, Small+, Medium, Medium+ and Large
- Folders inside folders (up to 12 levels), paging when full, minimisable,
  in 7 looks with their own colours, text colour, description and
  **Contents size**
- A minimised folder shows a preview of the icons inside, or its own icon
  (**When minimised, show** in its dialog)
- A folder inside a folder opens where it sits, among the other tiles.
  Folders keep the size you gave them, and what doesn't fit goes on the next
  page. **Fit to contents** makes a folder on a tab just big enough
- Drag and drop for tabs, folders and tiles; hold a tile over another to make
  a folder; resize folders by their edges
- Tick several tiles and folders (their tick boxes, or Ctrl-click) and use
  the row that appears in the editing bar at the bottom: **Delete**, **Make a folder**, **Move or copy to…**,
  **Size ▾**, **Status checks ▾**; or drag them as one. Tick several tabs to
  move, duplicate or delete them together
- Copy, cut and paste, and **Move or copy to…** any dashboard, tab or folder
- Only one browser edits a dashboard at a time; **Take over editing** ends
  an edit left open somewhere else
- Right-click menus on tiles, folders, tabs and the empty space inside them
- **Duplicate** in the tile, folder and tab dialogs, as well as on
  right-click
- Undo / redo; edits are a draft until you click **Save**
- Edit mode switches itself off after a while with no activity, and never
  throws away unsaved changes
- Search (`/`) finds tabs, folders and tiles at any depth, on this
  dashboard or on all of them, and **Locate** shows you where each one
  lives. **Esc** closes it
- Arrow-key navigation between tiles
- Hover over a tile or folder (or move to it with the keyboard) to see its
  name, then its description

### Tiles
- **Link** (opens a URL), **SSH** (opens your SSH app), **SSH script**
  (runs a script on another computer through the HOPS helper) and **Note**
  (text only) tile types
- **When clicked, open**: In a new tab, In this tab, Inside HOPS (in a
  window over the dashboard), or Ask each time
- **Address** and optional **Away address**, with a per-browser Home / Away
  switch
- Status badge with response time; each tile's check On or Off, and Off
  for everything inside a dashboard, tab or folder, or everywhere. A tile
  can have its own wait time, answers that count as up, and text the page
  must contain
- Descriptions, custom colours, and separate background, text and icon
  opacity
- **Text colour** on tiles, folders and tabs: *Auto* picks whichever of
  black or white is easier to read on the colour, or choose *Light* or
  *Dark*. HOPS warns you if your choice would be hard to read

### Look
- 8 theme presets with Dark, Light and Auto modes, and 4 text sizes, chosen
  per browser
- Backgrounds on the dashboard, each tab and each folder: a colour, an
  image, or a slideshow with 18 transition effects
- About 90 built-in backgrounds that work offline; upload your own,
  or add one by its web address (**From address**)
- About 16,940 built-in icons, all kept inside HOPS, so they always show, with or without the internet: 2,296
  app and service icons (Dashboard Icons, some in light and dark versions),
  about 7,450 Material Design icons, about 3,470 Simple Icons, 2,060 Font
  Awesome Free icons and 1,671 Iconoir icons; your own uploads, or a picture copied in from a web
  address (**From address**). **Settings › Icons** lists them all, with where
  each is used and your own categories
- **Animations** (tiles flying into folders, spinners, pages gliding): On,
  Always or Off for everyone, in **Settings › Global settings › Look &
  motion**
- **Date and time style**: one of 4, for everyone, all in one HOPS time
  zone (taken from the computer HOPS runs on; change it in Settings ›
  Global settings › Time zone)
- An optional **Recently used** row, and tabs that stay at the top while you
  scroll
- Header with your own text and title
- Tabs with their own icon, colour, **Text colour** and background; a
  coloured tab shows hover with its border, so its text stays readable

### Network Discovery
- **Scan your network**: an IP range (`192.168.1.0/24`, `192.168.1.1-50`,
  single addresses, or a mix). Skip anything with a `!` prefix. HOPS scans
  only your home network, never the internet
- **Recognises 90+ common homelab services** with no setup: Pi-hole, Plex,
  Proxmox, Home Assistant, the *arr apps, UniFi, OPNsense/pfSense, TrueNAS,
  Synology, Vaultwarden, Immich, Grafana, Traefik, AI tools such as Open
  WebUI and ComfyUI, and many more
- **3 intensities**: *Listen only* finds devices that announce
  themselves on the network, without knocking on any ports. *Light* (the
  default) also knocks on about 65 common ports. *Thorough* knocks on about
  115
- **Sites from a file**: give it your browser's bookmarks, your reverse
  proxy's settings or an nmap results file, and it checks every address in
  it, on your home network or on the internet, so services behind a reverse
  proxy and the sites you have bookmarked aren't missed
- **Review before adding**: every scan is a draft. Tick what you want, edit
  names, addresses and icons, and HOPS files them into sensible folders
- **Your latest scan, kept**: **Settings › Discovery** shows your latest
  scan or file check until you start another or click **Clear**.
  **Re-scan** runs the same scan again
- **Add or tweak the recognisers yourself**, in the GUI. **Diagnostics**
  lists what HOPS saw but couldn't name, and turns one into a new detector

> **A reality check.** Discovery is a head start, not magic. What it finds
> depends on your network (Wi-Fi vs wired, guest networks that isolate
> devices), what's blocking it (firewalls, antivirus, services that only
> answer on localhost), and whether each service answers polite "are you
> there?" questions at all. Expect a few false matches and a few misses.
> That's why every scan is a **draft**, and nothing lands on your dashboard
> until you accept it. It also sees less from inside Docker; see
> [Network Discovery on Docker](DEPLOY.md#network-discovery-on-docker--important).

### Network Discovery and security software

A Light or Thorough scan checks many ports on each device in the range, so
firewalls and security software may treat it as a port scan. Some then block
the HOPS server's IP address.

**Symptom:** after a scan, one computer can't reach the HOPS server by ping,
SSH or web browser, but other devices still can.

**Before you scan**, do one of these:

- Allow the HOPS server's IP address in the firewall on any computer in the
  scan range. **Settings › Discovery › New scan** shows the address to allow.
- Leave those computers out of the scan: under **Addresses to scan**, add each
  one with `!` in front, such as `!192.168.1.50`.

**If a computer has already blocked HOPS**

1. On that computer, look in the security software's notifications for a "port
   scan blocked" message naming the HOPS server's IP address.
2. Add a firewall rule that allows that address for all applications, any
   protocol and both directions.
3. If it is still blocked, turn the firewall off and straight back on, or
   restart the computer. An existing block can remain after the rule is added.

These steps were tested with Bitdefender on Windows 11. Other products will
differ.

Allow only the HOPS server's address. Don't turn off port scan protection
altogether.

Only scan networks you own or have permission to scan.

### Settings (signed in)
- Create, duplicate, reorder, rename, export and delete dashboards; put each
  dashboard's tabs in order (**Tab order**); a **QR code** for each; mark a
  dashboard **Admin only** so only you, signed in, see it
- **Add to HOPS** bookmark, **Dead links**, **Duplicates** and **Blocked status
  checks**
- Export one dashboard, or every dashboard in one file with **Export all**.
  Exports hold dashboards only, with their uploaded icons and backgrounds;
  settings and the theme are in backups
- Import from Homer, Dashy, Heimdall and HOPS exports. Import lists the
  file's dashboards before it changes anything: one with a name you already
  have offers **Replace**, **Keep both** or **Skip**, and any other can be
  added or skipped, so you can take only part of a file. Settings HOPS doesn't
  know are listed, before and after. From Homer, Dashy and Heimdall,
  the result lists everything that wasn't brought in
- **Backups**: create, download, add from a file, restore and clean up.
  HOPS keeps every backup you pin, plus your newest **Number of backups
  kept** others. A failed backup shows a warning until one succeeds
- **Database**: **Check database** checks HOPS's database, your saved
  dashboards and pictures, and every backup, and says what to do about
  anything it finds; it never changes anything. **Removed pictures** lists
  the pictures from other sites HOPS couldn't copy in
- **Global settings**: every server setting, grouped, each with its default.
  Turn off **Show the edit and Settings buttons to visitors** for a
  tidier bar for people who only view; go to `/settings` on your HOPS
  address to sign in. An installed HOPS app always keeps the gear, since it
  has no address bar
- **Restart HOPS** on Global settings, which says whether everything you
  saved is in use; **Listen on** and **Port** are checked before saving
- **HOPS helpers**: the computers your SSH script tiles run on
- **Logs**, **Password** and **Factory reset** (which backs up first)

### Phones and tablets
- Responsive layout for phones and tablets
- Add HOPS to your home screen. On Android, open HOPS in Chrome, tap **⋮**,
  then **Add to Home screen** (or **Install app**). On an iPhone or iPad,
  open it in Safari (it must be Safari), tap **Share**, then **Add to Home
  Screen**
- Over `https://` (or behind a reverse proxy with a certificate), HOPS
  installs as a full-screen app and keeps an offline copy. Over plain
  `http://`, it's a home-screen shortcut that opens in a normal browser
  window, with no offline copy. See [HTTPS](DEPLOY.md#https)
- A phone (480 pixels wide or narrower) shows your dashboards only, with a
  **☰** menu for text size and theme. Settings, editing and signing in need
  a tablet or computer. Tablets and foldables can edit, though a mouse is
  easier

### Speed and offline
- Opening a dashboard loads that dashboard first. The others arrive in the
  background, and HOPS says if they can't be loaded, with **Retry**
- When HOPS can't be reached, a browser that has the offline copy still
  shows your dashboards as last seen, with a banner saying so. The page
  updates by itself when HOPS is back. Browsers only keep it on `https://`
  addresses and `localhost`
- To keep your admin settings off the device, a browser keeps no offline
  copy while you're signed in to it. Signed-out viewers keep theirs

### Security
- Anyone who can reach HOPS can view every dashboard. Changing anything,
  and running an SSH script tile (unless its admin allows visitors), needs
  the admin password
- Bcrypt password hashing, forced change of the default password on first
  sign-in
- Forgotten password: run the HOPS program with `reset-password` on the HOPS
  computer itself. It finds your data and prints a temporary password. For
  example `sudo /opt/hops/hops reset-password` (installer),
  `docker exec hops ./hops reset-password` (Docker),
  `./hops-darwin-arm64 reset-password` (macOS), or
  `.\hops-windows-amd64.exe reset-password` from the HOPS folder (Windows,
  as Administrator). Add `--data <folder>` if it can't find your data
- HttpOnly session cookies and CSRF protection
- Sign-in limits: 20 failed sign-ins a minute from one address, by default
- Browser security headers, checked uploads, and hardened outbound requests
  for status checks and discovery

See [SECURITY.md](SECURITY.md) to report a vulnerability.

## Keyboard shortcuts

| Shortcut | Action | Mode |
|----------|--------|------|
| `/` | Search (this dashboard or all of them) | Anywhere |
| `↑ ↓ ← →` | Move between tiles | Viewing |
| `Enter` | Open the highlighted tile | Viewing |
| `Escape` | Close a dialog, or search (wherever the focus is) | Anywhere |
| `Ctrl+S` | Save the draft | Edit |
| `Ctrl+Z` / `Ctrl+Shift+Z` or `Ctrl+Y` | Undo / redo | Edit |
| `Ctrl+C` / `Ctrl+X` / `Ctrl+V` | Copy / cut / paste | Edit |
| `Delete` | Delete what's selected (asks first) | Edit |
| `Shift+Arrow` | Resize the selected open folder | Edit |
| `Alt+←` / `Alt+→` | Move the focused tab | Edit |
| `Ctrl+Enter` | Save and close a dialog | Edit |

## Tech stack

- **Frontend**: SvelteKit 2 + Svelte 5 + TypeScript, built into the binary
- **Backend**: Go (pure Go, no CGO)
- **Database**: SQLite (modernc.org/sqlite)
- **Icons**: Dashboard Icons (homarr-labs) and Iconify; the icons the UI uses
  are bundled for offline use
- **Drag and drop**: HOPS's own

## Documentation

- **[Zero to Dashboard Hero](QUICKSTART.md)**: your first dashboard in about
  15 minutes, once HOPS is installed
- **[User Guide](USER_GUIDE.md)**: full feature reference
- **[Installation & Deployment Guide](DEPLOY.md)**: services, reverse
  proxies, HTTPS, backups and security
- **[Changelog](CHANGELOG.md)**: what changed in each release
- **[Roadmap](ROADMAP.md)**: ideas under consideration. Nothing on it is
  promised; HOPS is maintained in spare time

## Tips

- **Help** in the top bar lists the keyboard shortcuts

## Contributing

Contributions are welcome! See [CONTRIBUTING.md](CONTRIBUTING.md) for
development setup and guidelines.

**Found a bug or have an idea?** Please report it via
[GitHub Issues](https://github.com/weaversgrainthorpe/HOPS/issues). I
maintain this project in my limited spare time, so while I'll do my best to
review all feedback, I can't promise when (or if) I'll get to it. Your
patience is appreciated!

**Security issues?** See [SECURITY.md](SECURITY.md) for responsible
disclosure. Please don't open public issues for vulnerabilities.

## License

MIT
