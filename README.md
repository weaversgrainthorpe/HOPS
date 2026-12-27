# HOPS - Home Operations Portal System

**Version 3.2.0** · **[weaversgrainthorpe.github.io/HOPS →](https://weaversgrainthorpe.github.io/HOPS/)**

HOPS is a self-hosted homepage dashboard for your homelab: one page (or
several) of tiles that open your router, NAS, Proxmox, media server and
everything else you run. You build it by clicking and dragging in the
browser. There are no config files to write.

It's one program with its own database (SQLite) and web interface built in.
Download it, run it, open it in a browser. It runs on Linux, Windows, Docker,
a Mac or a Proxmox container, and even 64-bit Raspberry Pi, Zero 2 W. You get
the same HOPS with the same features on all of them, so choose whichever suits
the way you like to do things.

![HOPS demo](docs/screenshots/demo.gif)

## Find your way

This page follows the order you'll need it in. Start at the top, or join it
where you are:

| You are... | Start at |
|------------|----------|
| Looking round, and wondering if HOPS is for you | [1. Is HOPS for you?](#1-is-hops-for-you) |
| Ready to try it | [2. Install it](#2-install-it), a few minutes |
| Looking at a new HOPS, wondering what now | [3. Fill your first dashboard](#3-fill-your-first-dashboard), about 15 minutes |
| Happy with it, and want it to stay that way | [4. Keep it running](#4-keep-it-running) |
| Thinking of running scripts from tiles | [Running scripts from a tile](#running-scripts-from-a-tile) |
| Using an older version | [Already using HOPS?](#already-using-hops) |
| Stuck | [If something goes wrong](#if-something-goes-wrong) |

Where there is a choice, click the line that is yours (it starts with ▸) and
it opens there. The rest stay folded, so you only read what you need.

## 1. Is HOPS for you?

There are already plenty of homelab dashboards: Homer, Dashy, Heimdall,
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
  folders, backgrounds, themes, status checks, and a network scan that finds
  the services you already run. All in the browser.

HOPS won't be for everyone. That's fine. But if you've been frustrated
editing YAML indentation at 11pm, or wished you could just *click* to add a
new bookmark, give it a try. Already on Homer, Dashy or Heimdall? HOPS can
import your existing setup, so trying it doesn't mean starting over.

### What it looks like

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

**Next:** like what you see? [Install it](#2-install-it) →

Want every detail first? It's all under
[Everything HOPS can do](#everything-hops-can-do).

<a name="install"></a>

## 2. Install it

HOPS runs on one computer, best one that stays on. Everything else in your
home (computers, phones, tablets) opens it in a web browser, with nothing to
install on them.

That computer needs a **64-bit** operating system, as almost every one now
has. On a Raspberry Pi, that means a Pi 3, 4, 5 or Zero 2 W with the 64-bit
Raspberry Pi OS; the original Pi Zero and Zero W can't run it.

### Which computer will HOPS run on?

They all give you the same HOPS, so go with what you have, or what you like
best. Click yours and follow it to the end. (Done this before? The commands are
in the grey boxes.)

<details>
<summary><b>A Linux computer, a Raspberry Pi, or a Proxmox container you already have</b></summary>

For Debian, Ubuntu, Raspberry Pi OS and other Linux systems that use systemd.

1. Open a terminal on that computer, or connect to it from another one with
   SSH.
2. Paste this line and press **Enter**. If it asks for a password, type your
   Linux one; nothing shows as you type it.

   ```bash
   curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash
   ```

3. When it finishes, it shows the address to open. Keep it for *Open it and sign in*, below.

HOPS is now a service: it runs in the background and starts whenever the
computer does. If you see `sudo: command not found`, sign in as `root` and
use the line without the word `sudo`.

**Next:** [Open it and sign in](#open-it-and-sign-in) →

</details>

<details>
<summary><b>A Proxmox server, in a new container made for you</b></summary>

This makes a small Debian 12 container (1 core, 256 MB of memory and a 2 GB
disk, unless you change them) and installs HOPS in it.

1. In the Proxmox web page, click your server's name on the left, then
   **Shell**.
2. Paste these lines and press **Enter**. It shows its settings and asks
   before it makes anything.

   ```bash
   curl -fsSLO https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-proxmox.sh
   bash hops-proxmox.sh
   ```

3. When it finishes, it shows the address to open. Keep it for *Open it and sign in*, below.

**Next:** [Open it and sign in](#open-it-and-sign-in) →

</details>

<details>
<summary><b>A Windows PC</b></summary>

1. Click **Start**, type `powershell` and press **Enter**. A window opens for
   typing commands.
2. Paste these lines and press **Enter**. They make a folder called `hops` in
   your user folder, download HOPS into it and start it.

   ```powershell
   mkdir hops
   cd hops
   curl.exe -LO https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-windows-amd64.exe
   .\hops-windows-amd64.exe --data .\data
   ```

3. If Windows asks about its firewall, allow **private networks**, so your
   other computers and phones can open HOPS.

Keep that window open: HOPS runs until you close it. Once you've tried HOPS,
[Keep it running](#4-keep-it-running) has how to start it with Windows.

**Next:** [Open it and sign in](#open-it-and-sign-in) →

</details>

<details>
<summary><b>A Mac</b></summary>

1. Press **Cmd+Space**, type `terminal` and press **Return**. A window opens
   for typing commands.
2. Find out which Mac you have: open the Apple menu › **About This Mac**. It
   says **Chip Apple…** or **Processor … Intel**.
3. Paste the lines for yours and press **Return**. They make a folder called
   `hops` in your home folder, download HOPS into it and start it.

   Apple chip:

   ```bash
   mkdir hops
   cd hops
   curl -LO https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-darwin-arm64
   chmod +x hops-darwin-arm64
   ./hops-darwin-arm64 --data ./data
   ```

   Intel:

   ```bash
   mkdir hops
   cd hops
   curl -LO https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-darwin-amd64
   chmod +x hops-darwin-amd64
   ./hops-darwin-amd64 --data ./data
   ```

Keep that window open: HOPS runs until you close it. Once you've tried HOPS,
[Keep it running](#4-keep-it-running) has how to start it with the Mac.

HOPS is tested on Intel Macs. Nobody has told us yet how it runs on an Apple
chip; if you try it, please
[say how it went](https://github.com/weaversgrainthorpe/HOPS/issues).

**Next:** [Open it and sign in](#open-it-and-sign-in) →

</details>

<details>
<summary><b>Docker, if you already use it</b></summary>

For x86-64 and 64-bit ARM.

1. Open a terminal on the computer Docker runs on.
2. Paste these lines and press **Enter**. They make a folder called `hops`,
   download HOPS's [`docker-compose.yml`](docker-compose.yml) into it and
   start HOPS. (In Windows PowerShell, type `curl.exe` in place of `curl`.)

   ```bash
   mkdir hops
   cd hops
   curl -LO https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/docker-compose.yml
   docker compose up -d
   ```

HOPS starts again by itself whenever Docker does. A network scan
sees less from inside Docker; the [Deployment Guide](DEPLOY.md#network-discovery-on-docker--important)
says why and what to do.

**Next:** [Open it and sign in](#open-it-and-sign-in) →

</details>

### Open it and sign in

1. In a web browser, open the address the installer showed you. If it didn't
   show one, open **http://localhost:8080** on the computer HOPS runs on. From
   any other computer or phone, put that computer's address in place of
   `localhost`, for example `http://192.168.1.10:8080`. To find that
   address, type `hostname -I` (Linux), `ipconfig` (Windows, the line
   **IPv4 Address**) or `ipconfig getifaddr en0` (Mac) in the window you used
   above, or in a second one if HOPS is running in it.
2. HOPS opens on its Sample dashboard. Click the **gear** at the top right and
   type the password `admin`.
3. HOPS asks you to choose a password of your own, and then it is ready.

It doesn't open? See [If something goes wrong](#if-something-goes-wrong).

**Next:** you have HOPS, showing its Sample dashboard. Now make one of your
own: [Fill your first dashboard](#3-fill-your-first-dashboard) →

## 3. Fill your first dashboard

There are 3 ways to begin. Pick the one that suits you; you can use the others
later.

<details>
<summary><b>Show me how, step by step (best if you are new to HOPS)</b></summary>

**[Zero to Dashboard Hero](QUICKSTART.md)** is a guide of its own. In about 15
minutes you make a dashboard with your own tiles, a folder and live green
"it's up" dots, and open it on your phone.

**Next:** [Keep it running](#4-keep-it-running) →

</details>

<details>
<summary><b>Find what is already on my network</b></summary>

HOPS looks round your home network and offers a tile for each service it
finds.

1. Click the **gear**, then **Discovery** on the left, then **New scan**.
2. Read **Before you scan** at the top: some security software blocks a
   computer that scans, and it says how to avoid that.
3. HOPS has filled in your network. Click **Start scan**.
4. Tick what you want, and add it. Nothing goes on a dashboard until you do.

It's a head start, not magic: expect a few misses.

**Next:** [Keep it running](#4-keep-it-running) →

</details>

<details>
<summary><b>Bring in what I already have (Homer, Dashy, Heimdall, or my bookmarks)</b></summary>

- **From Homer, Dashy or Heimdall:** click the **gear**, then **Import** at
  the top right of the list of dashboards, and choose your file. HOPS shows
  what is in it before it changes anything, and lists whatever it couldn't
  bring across.
- **From your bookmarks or reverse proxy:** click the **gear**, then
  **Discovery** and **Sites from a file** on the left, and choose your file.
  HOPS checks each site and offers the ones that answer.

**Next:** [Keep it running](#4-keep-it-running) →

</details>

**When you want more,** the [Guided tour](USER_GUIDE.md#guided-tour) in
the User Guide shows you the rest in short parts, in any order: folders,
backgrounds, themes, scripts and more.

**Next:** a dashboard you like is worth looking after. [Keep it running](#4-keep-it-running) →

## 4. Keep it running

**Backups.** HOPS backs itself up, and **Settings › Backups** has the copies.
Now and then, click **Download** on one and keep it on another computer. Don't
change HOPS's database with other tools, such as DB Browser for SQLite or the
sqlite3 command: that can break your setup in ways HOPS can't always repair.

**Starting by itself.** On Linux, a Raspberry Pi, Proxmox and Docker, HOPS
already starts whenever the computer does. On the other two:

<details>
<summary><b>A Windows PC</b></summary>

**To start it by hand:** click **Start**, type `powershell`, press **Enter**,
and paste:

```powershell
cd hops
.\hops-windows-amd64.exe --data .\data
```

**To start it with Windows:** follow [Windows (NSSM)](DEPLOY.md#windows-nssm)
in the Deployment Guide. It runs HOPS from `C:\hops`. To keep the
dashboards you have made, first close HOPS's window and copy your whole `hops`
folder there.

**Next:** [Going further](#going-further) →

</details>

<details>
<summary><b>A Mac</b></summary>

**To start it by hand:** press **Cmd+Space**, type `terminal`, press
**Return**, and paste (on an Intel Mac, with `amd64` in place of `arm64`):

```bash
cd hops
./hops-darwin-arm64 --data ./data
```

**To start it with the Mac:** follow [macOS (launchd)](DEPLOY.md#macos-launchd)
in the Deployment Guide. It says when to copy across the dashboards you have
made.

**Next:** [Going further](#going-further) →

</details>

### Going further

That's the whole journey: HOPS is installed, filled and looking after itself.
From here, go where you like:

- **Do more with your dashboards:** the [Guided tour](USER_GUIDE.md#guided-tour),
  in short parts.
- **Run scripts on your computers from a tile:**
  [how it works, and why](#running-scripts-from-a-tile).
- **Open HOPS from outside your home, or by a name:** HTTPS and
  [reverse proxies](DEPLOY.md#reverse-proxy) in the Deployment Guide.
- **See the full list:** [Everything HOPS can do](#everything-hops-can-do).

## Running scripts from a tile

A tile can run a script on another of your computers: restart Plex, update
containers, check a disk. Here is how that works, and why it was built this
way.

**How it works**

1. You install a small program, the **HOPS helper**, on each computer that
   should run scripts. HOPS gives you the one command to paste.
2. That computer gets a folder called **HOPS actions**. You put your scripts in
   it.
3. You make a tile that names one of those scripts. Click it, and HOPS asks the
   helper to run it and shows you what it prints.

**Why not just let HOPS log in with SSH?** Then HOPS would have to keep the
keys or passwords to all your computers, and one break-in to HOPS would open
every one of them. So instead:

- **HOPS holds no SSH keys or passwords,** and can't log in anywhere.
- **It can only run scripts you put in the HOPS actions folder** on each
  computer. HOPS can't add a script to that folder, change one, or use a
  different folder: all of that is done on the computer itself.
- **Nothing on the computer listens on your network.** The helper connects out
  to HOPS, never the other way round.
- **Scripts run as your account, not as administrator.** The one exception is a
  Linux computer without `sudo`: there they run as `root`, and only if you say
  so when you install the helper.
- **Only people signed in to HOPS can run a script tile,** unless you choose to
  let everyone.

> **HOPS doesn't check your scripts.** It doesn't read them, test them or judge
> whether they are safe: it runs them and shows what they print. What a script
> does is down to whoever wrote it. Read any script you didn't write, and try
> each one by hand before you give it a tile.

**What to keep in mind**

- Anyone who can sign in to your HOPS can run any script in a computer's HOPS
  actions folder, so only put scripts there that you are happy for a tile to
  run.
- Over plain `http://`, what the helper and HOPS send each other isn't
  encrypted. Keep them on a network you trust, or
  [use HTTPS](DEPLOY.md#https).

**Next:** [SSH script tiles](USER_GUIDE.md#ssh-script-tiles) in the User Guide
takes you through your first one. The full reasoning is in
[SECURITY.md](SECURITY.md#the-hops-helpers-security-model).

<a name="upgrading"></a>

## Already using HOPS?

### What's new in 3.2.0

- **Run scripts from a tile.** Click a tile to run a script on another of
  your computers (Linux, Windows or Mac) and watch what it prints. Adding a
  computer takes one command, and HOPS holds no SSH keys or passwords.
  [How it works, and why](#running-scripts-from-a-tile)
- **Tick many at once.** Tick tiles, folders or tabs, then delete, move,
  copy or resize them all in one step, with one **Undo**.
- **Folders open where they sit** and keep the size you gave them. What
  doesn't fit goes on the folder's next page.
- **Every picture is inside HOPS.** About 16,940 built-in icons and about 90
  backgrounds work with no internet, and a picture you add is copied in, so
  your dashboards never have gaps when a website is down.
- **Turn your bookmarks into tiles.** Give HOPS your browser's bookmarks or
  your reverse proxy's settings: it checks each site and offers the ones that
  answer. [More](USER_GUIDE.md#sites-from-a-file)
- **Status checks that say why.** A tile that is down tells you the reason in
  plain words, and each tile can have its own rules for what counts as up.
- **Find anything.** Search tabs, folders and tiles on every dashboard at
  once.
- **Keep a dashboard to yourself.** Tick **Admin only** and only you, signed
  in, can see it.
- **Backups that look after themselves.** Each one is checked as it is made,
  takes about a sixth of the room, and can be pinned so it is never cleaned
  up.
- **Safer.** HOPS has been through a full security review: people who aren't
  signed in are sent less, backups never hold a sign-in, and HOPS opens only
  by names it knows.

The [Changelog](CHANGELOG.md) has everything, 3.2.0's changes and those before
it.

**Next:** [Upgrade to 3.2.0](#upgrade-to-320) →

### Upgrade to 3.2.0

Your dashboards, settings and pictures come with you. The first time the new
version starts, HOPS takes a backup, then moves everything over by itself.
There is nothing to export or import.

The steps stop HOPS, copy its data so you can go back, put the new version in
and start it again. Leave everything else running.

<details>
<summary><b>Coming from HOPS 2? Read this first</b></summary>

If HOPS 2 was set up as a Linux service, the Linux line stops and changes
nothing: follow [Upgrading from v2 with
install.sh](DEPLOY.md#upgrading-from-v2-with-installsh) in the Deployment Guide.

If you started HOPS 2 without `--data`, its data is in `../data`, while HOPS 3
looks in a `data` folder next to the program. HOPS 3 then doesn't start with an
empty one: the browser shows only *HOPS isn't available right now*, and HOPS's
log names the `--data` to start it with.

The backup HOPS takes first is pinned on Settings › Backups as *Before the
upgrade to* 3.2.0. It is never deleted automatically, and it's
[your way back to 2.2.1](DEPLOY.md#rolling-back-from-3x-to-221). If it can't be
made, nothing is converted. The tiles whose status 2.2.1 checked are checked
now, and no others.

**Next:** [How did you install HOPS?](#how-did-you-install-hops) →

</details>

#### How did you install HOPS?

Not sure? Open HOPS, sign in and click **ⓘ** in the top bar. It shows your **Data
folder**:

- `/var/lib/hops`: the Linux line, or the Proxmox script if HOPS runs in a
  container.
- `/app/data`: Docker.
- **Anything else:** a file you downloaded. The HOPS program is normally in the
  folder that holds that one: for `C:\Users\sam\hops\data`, that is
  `C:\Users\sam\hops`.

Click yours and follow it to the end. `3.1.0` in the commands is only a label for
the version you are leaving.

<details>
<summary><b>With the Linux line</b></summary>

1. Open a terminal on the computer HOPS runs on. Any folder will do.
2. Stop HOPS, copy its data, and start it again:

   ```bash
   sudo systemctl stop hops
   sudo cp -a /var/lib/hops /var/lib/hops-3.1.0
   sudo systemctl start hops
   ```

3. Paste the same line as when you installed it. It stops HOPS, puts the new
   version in and starts it:

   ```bash
   curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash
   ```

**Next:** [Open the new HOPS](#open-the-new-hops) →

</details>

<details>
<summary><b>With the Proxmox script</b></summary>

1. In the Proxmox web page, click HOPS's container on the left, and note its
   number (such as `105`). Then click your server's name, then **Shell**.
2. Type `pct enter 105`, with your container's number, and press **Enter**.
3. Stop HOPS, copy its data, and start it again:

   ```bash
   systemctl stop hops
   cp -a /var/lib/hops /var/lib/hops-3.1.0
   systemctl start hops
   ```

4. Paste this line. It stops HOPS, puts the new version in and starts it:

   ```bash
   curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | bash
   ```

**Next:** [Open the new HOPS](#open-the-new-hops) →

</details>

<details>
<summary><b>With Docker</b></summary>

1. In a terminal on the computer Docker runs on, find the folder that holds HOPS's
   `docker-compose.yml`. **CONFIG FILES** shows it:

   ```bash
   docker compose ls -a
   ```

2. Go to that folder, using yours:

   ```bash
   cd /home/sam/hops
   ```

3. Stop HOPS and copy its data into a file there. It lists what it copies: check
   that `./hops.db` is one of them.

   ```bash
   docker compose stop
   docker run --rm --volumes-from hops -v "${PWD}:/backup" alpine tar czvf /backup/hops-3.1.0.tar.gz -C /app/data .
   ```

4. See which version Docker is set to get:

   ```bash
   docker compose config --images
   ```

   If HOPS's line ends in `:latest`, there is nothing to change. If it ends in a
   version, such as `:3.1.0`, you chose that one yourself: put the new version in
   its place, on the `image:` line of `docker-compose.yml`.
5. Get the new version and start it:

   ```bash
   docker compose pull
   docker compose up -d
   ```

**Next:** [Open the new HOPS](#open-the-new-hops) →

</details>

<details>
<summary><b>By downloading one file, on Windows</b></summary>

1. Click **Start**, type `powershell` and press **Enter**. Go to HOPS's folder,
   using yours:

   ```powershell
   cd C:\Users\sam\hops
   ```

2. Download the new version beside the old one. If it shows an error, stop here:
   nothing has changed.

   ```powershell
   curl.exe -fL -o hops-new.exe https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-windows-amd64.exe
   ```

3. Stop HOPS: close the window it runs in.
4. Copy your data, put the new program in place of the old one, and start it:

   ```powershell
   Copy-Item data data-3.1.0 -Recurse
   Rename-Item hops-windows-amd64.exe hops-3.1.0.exe
   Rename-Item hops-new.exe hops-windows-amd64.exe
   .\hops-windows-amd64.exe --data .\data
   ```

Does HOPS start with Windows, with no window of its own? Then it is a service:
follow [Windows](DEPLOY.md#windows) in the Deployment Guide instead.

**Next:** [Open the new HOPS](#open-the-new-hops) →

</details>

<details>
<summary><b>By downloading one file, on a Mac</b></summary>

On an Intel Mac, type `amd64` wherever these say `arm64`.

1. Press **Cmd+Space**, type `terminal` and press **Return**. Go to HOPS's folder,
   using yours:

   ```bash
   cd /Users/sam/hops
   ```

2. Download the new version beside the old one. If it shows an error, stop here:
   nothing has changed.

   ```bash
   curl -fL -o hops-new https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-darwin-arm64
   ```

3. Stop HOPS: press **Control+C** in the window it runs in.
4. Copy your data, put the new program in place of the old one, and start it:

   ```bash
   cp -a data data-3.1.0
   mv hops-darwin-arm64 hops-3.1.0
   mv hops-new hops-darwin-arm64
   chmod +x hops-darwin-arm64
   ./hops-darwin-arm64 --data ./data
   ```

**Next:** [Open the new HOPS](#open-the-new-hops) →

</details>

<details>
<summary><b>By downloading one file, on Linux</b></summary>

Follow [Linux, a program you put there
yourself](DEPLOY.md#linux-a-program-you-put-there-yourself) in the Deployment
Guide, then come back here.

**Next:** [Open the new HOPS](#open-the-new-hops) →

</details>

#### Open the new HOPS

Open it in your browser at the same address as before. While it moves your
dashboards over, it says *HOPS is updating*, then opens by itself. Your
dashboards look as they did, and a new Sample shows what 3.2.0 can do.

**Does it say "HOPS didn't open"?** You opened it by a name, such as a reverse
proxy's `hops.example.lan`, and from 3.2.0 HOPS opens only by names it knows. Type
your HOPS password there and click **Add *name* and open HOPS**. It only asks
once.

**Want the old one back?** See [Rolling back from 3.2.0 to
3.1.0](DEPLOY.md#rolling-back-from-320-to-310).

**Next:** try [something new](#whats-new-in-320), or look over
[Keep it running](#4-keep-it-running). If it doesn't open, see
[If something goes wrong](#if-something-goes-wrong).

## If something goes wrong

<details>
<summary><b>HOPS doesn't open in the browser</b></summary>

- **On Windows or a Mac,** is the window HOPS runs in still open? If not, start
  it again: see [Keep it running](#4-keep-it-running).
- **Try `http://localhost:8080`** in a browser on the computer HOPS runs on. If
  that works, only other computers are being kept out, usually by that
  computer's firewall: let port 8080 through it.
- **Still nothing?** [Can't reach the web interface](DEPLOY.md#cant-reach-the-web-interface)
  in the Deployment Guide has the rest.

**It opens now?** Carry on at [Open it and sign in](#open-it-and-sign-in) →

</details>

<details>
<summary><b>It says "HOPS didn't open"</b></summary>

You opened HOPS by a name it doesn't know yet. Type your HOPS password on that
page and click **Add *name* and open HOPS**. It only asks once.

**It opens now?** Carry on at [Open it and sign in](#open-it-and-sign-in) →

</details>

<details>
<summary><b>I've forgotten the password</b></summary>

On the computer HOPS runs on, run the line for how you installed it. It prints
a temporary password; sign in with that and choose a new one.

| Installed with | Run |
|----------------|-----|
| The Linux line or Proxmox script | `sudo /opt/hops/hops reset-password` |
| Docker | `docker exec hops ./hops reset-password` |
| Windows, in HOPS's folder, in PowerShell opened as administrator | `.\hops-windows-amd64.exe reset-password` |
| Mac, in HOPS's folder (Intel: `amd64`, not `arm64`) | `./hops-darwin-arm64 reset-password` |

If it can't find your data, add `--data` and the data folder.

**You're in?** Carry on at [Fill your first dashboard](#3-fill-your-first-dashboard) →

</details>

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

**Sorted?** Carry on at [Fill your first dashboard](#3-fill-your-first-dashboard) →

### Anything else

The User Guide's [Troubleshooting](USER_GUIDE.md#troubleshooting) covers more.
Found a bug? [Tell me on GitHub](https://github.com/weaversgrainthorpe/HOPS/issues).

## Everything HOPS can do

The full list, by subject. Click one to open it. The
[User Guide](USER_GUIDE.md) explains each in full.

<details>
<summary><b>Layout and editing</b></summary>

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

</details>

<details>
<summary><b>Tiles</b></summary>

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

</details>

<details>
<summary><b>Look: themes, icons and backgrounds</b></summary>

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

</details>

<details>
<summary><b>Network Discovery</b></summary>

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

</details>

<details>
<summary><b>Settings, backups and import</b></summary>

- Create, duplicate, reorder, rename, export and delete dashboards; put each
  dashboard's tabs in order (**Tab order**); a **QR code** for each; mark a
  dashboard **Admin only** so only you, signed in, see it
- **Add to HOPS** bookmark, **Dead links**, **Duplicates** and **Blocked status
  checks**
- Export one dashboard, or every dashboard in one file with **Export all**.
  Exports hold dashboards only, with their uploaded icons and backgrounds.
  Your settings are in backups; the theme is in neither, as each browser
  keeps its own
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

</details>

<details>
<summary><b>Phones and tablets</b></summary>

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

</details>

<details>
<summary><b>Speed and offline</b></summary>

- Opening a dashboard loads that dashboard first. The others arrive in the
  background, and HOPS says if they can't be loaded, with **Retry**
- When HOPS can't be reached, a browser that has the offline copy still
  shows your dashboards as last seen, with a banner saying so. The page
  updates by itself when HOPS is back. Browsers only keep it on `https://`
  addresses and `localhost`
- To keep your admin settings off the device, a browser keeps no offline
  copy while you're signed in to it. Signed-out viewers keep theirs

</details>

<details>
<summary><b>Security</b></summary>

- Anyone who can reach HOPS can view every dashboard. Changing anything,
  and running an SSH script tile (unless its admin allows visitors), needs
  the admin password
- Bcrypt password hashing, forced change of the default password on first
  sign-in
- HttpOnly session cookies and CSRF protection
- Sign-in limits: 20 failed sign-ins a minute from one address, by default
- Browser security headers, checked uploads, and hardened outbound requests
  for status checks and discovery

See [SECURITY.md](SECURITY.md) to report a vulnerability.

</details>

<details>
<summary><b>Keyboard shortcuts</b></summary>

**Help** in the top bar lists them too.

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

</details>

**Next:** ready to try it? [Install it](#2-install-it) →

## All the guides

| Guide | What it's for |
|-------|---------------|
| [Zero to Dashboard Hero](QUICKSTART.md) | Your first dashboard, in about 15 minutes |
| [User Guide](USER_GUIDE.md) | Every feature explained, with a Guided tour at the end |
| [Installation & Deployment Guide](DEPLOY.md) | Services, HTTPS, reverse proxies, backups, going back, security |
| [Changelog](CHANGELOG.md) | What changed in each version |
| [Roadmap](ROADMAP.md) | Ideas under consideration. Nothing on it is promised; HOPS is maintained in spare time |

## For developers

- **Frontend**: SvelteKit 2 + Svelte 5 + TypeScript, built into the binary
- **Backend**: Go (pure Go, no CGO)
- **Database**: SQLite (modernc.org/sqlite)
- **Icons**: Dashboard Icons (homarr-labs) and Iconify; the icons the UI uses
  are bundled for offline use
- **Drag and drop**: HOPS's own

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
