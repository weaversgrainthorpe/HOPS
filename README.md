# HOPS - Home Operations Portal System

**Version 3.2.0** · **[weaversgrainthorpe.github.io/HOPS →](https://weaversgrainthorpe.github.io/HOPS/)**

HOPS is a self-hosted homepage dashboard for your homelab: one page (or
several) of tiles that open your router, NAS, Proxmox, media server and
everything else you run. You build it by clicking and dragging in the
browser. There are no config files to write.

It's one program with its own database (SQLite) and web interface built in.
One command installs it on Linux, Windows or a Mac, and you open it in a browser.
It also runs in Docker or a Proxmox container, and even on a Raspberry Pi as small as
the Zero 2 W. You get the same HOPS on all of them, so choose whichever suits the way
you like to do things.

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

## 1. Is HOPS for you?

There are already plenty of homelab dashboards: Homer, Dashy, Heimdall,
Homepage, Organizr, Homarr, and more. If you're using one and happy with it,
stick with it. Seriously.

I created HOPS because none of them matched what I wanted:

- **100% GUI editing.** Click, drag, and configure everything in the
  browser. No YAML. No JSON. No HTML. No "simple" config files that
  inevitably become not-so-simple. Even the server settings (backups, log
  level, rate limits) are set on the Settings page. If you enjoy
  hand-crafting config files, HOPS isn't for you.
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
      <p align="center"><sub><b>Folders</b>: open, nested, and in the look you choose</sub></p>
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
      <p align="center"><sub><b>Icon picker</b>: thousands of built-in icons plus your own, all kept inside HOPS</sub></p>
    </td>
    <td width="25%" valign="top" align="center">
      <a href="docs/screenshots/settings.png"><img src="docs/screenshots/settings.png" alt="The Settings page" /></a>
      <p align="center"><sub><b>Settings</b>: dashboards, backups and every server setting, in the GUI</sub></p>
    </td>
    <td width="25%" valign="top" align="center">
      <a href="docs/screenshots/qr.png"><img src="docs/screenshots/qr.png" alt="A dashboard's QR code" /></a>
      <p align="center"><sub><b>QR codes</b>: open a dashboard on a phone, no typing</sub></p>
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

Want every detail first? It's all in the [User Guide](USER_GUIDE.md).

<a name="install"></a>

## 2. Install it

HOPS runs on one computer, best one that stays on. Everything else in your
home (computers, phones, tablets) opens it in a web browser, with nothing to
install on them.

Any computer with a 64-bit system will do, as almost every one has. An early
Raspberry Pi may be too old: [Where HOPS runs](DEPLOY.md#where-hops-runs) in the
Installation & Deployment Guide says which ones will do.

### Which computer will HOPS run on?

They all give you the same HOPS, so go with what you have, or what you like
best:

- **A Linux computer or Raspberry Pi**, or a Linux virtual machine
- **A Proxmox server**: in a new container made for you, or in one you already
  have
- **A Windows computer**
- **A Mac**
- **Docker**, if you already use it

The [Installation & Deployment Guide](DEPLOY.md) takes you through it in order,
with the systems side by side: [what to know before you
start](DEPLOY.md#1-before-you-start), [the install
command](DEPLOY.md#2-install-or-upgrade), and how to [open HOPS and sign
in](DEPLOY.md#3-open-it).

**Next:** you have HOPS, showing its Sample dashboard. Now make one of your
own: [Fill your first dashboard](#3-fill-your-first-dashboard) →

## 3. Fill your first dashboard

Pick the way to begin that suits you; you can use the others later.

- **Show me how, step by step** (best if you are new to HOPS). [Zero to
  Dashboard Hero](QUICKSTART.md) makes a dashboard with you: your own tiles, a
  folder and live green "it's up" dots, and the same page open on your phone.
- **Find what is already on my network.** HOPS looks round your home network
  and offers a tile for each service it finds. It's a head start, not magic, and
  nothing goes on a dashboard until you choose it. [Starting a
  scan](USER_GUIDE.md#starting-a-scan) in the User Guide takes you through it,
  and says what to do first about security software.
- **Bring in what I already have.** HOPS reads your setup from Homer, Dashy or
  Heimdall ([Import](USER_GUIDE.md#import)), and your bookmarks or your reverse
  proxy's settings ([Sites from a file](USER_GUIDE.md#sites-from-a-file)).

**When you want more,** the [Guided tour](USER_GUIDE.md#guided-tour) in
the User Guide shows you the rest in short parts, in any order: folders,
backgrounds, themes, scripts and more.

**Next:** a dashboard you like is worth looking after. [Keep it running](#4-keep-it-running) →

## 4. Keep it running

**Backups.** HOPS backs itself up. The one thing it can't do for you is keep a
copy on another computer, in case this one breaks:
[Backups](USER_GUIDE.md#backups) in the User Guide says how.

**Starting by itself.** HOPS starts whenever its computer does (with Docker,
whenever Docker does). To stop it, start it or check it yourself, see [Running as a
system service](DEPLOY.md#running-as-a-system-service) in the Installation &
Deployment Guide.

**Next:** [Going further](#going-further) →

### Going further

That's the whole journey: HOPS is installed, filled and looking after itself.
From here, go where you like:

- **Do more with your dashboards:** the [Guided tour](USER_GUIDE.md#guided-tour),
  in short parts.
- **Run scripts on your computers from a tile:**
  [what it is, and why it's safe to try](#running-scripts-from-a-tile).
- **Open HOPS from outside your home, or by a name:** [Reverse
  proxy](DEPLOY-DETAILS.md#reverse-proxy) in Installation & Deployment: the details
  has the steps, HTTPS included.
- **See what else there is:** [Everything HOPS can do](#everything-hops-can-do).

## Running scripts from a tile

A tile can run a script on another of your computers: restart Plex, update
containers, check a disk. You click it, and HOPS shows you what the script
prints. A small program on that computer, the **HOPS helper**, does the running.

HOPS holds no keys or passwords for your computers, and can't log in to them. [Why
it works this way](USER_GUIDE.md#why-it-works-this-way) says what it can do, and what
to check before you give a script a tile. [The HOPS helper's security
model](SECURITY.md#the-hops-helpers-security-model) says what protects your computers,
and the limits.

**Next:** [SSH script tiles](USER_GUIDE.md#ssh-script-tiles) in the User Guide
takes you through your first one.

<a name="upgrading"></a>

## Already using HOPS?

- **How do I upgrade?** [Install or upgrade](DEPLOY.md#2-install-or-upgrade) in the Installation &
  Deployment Guide has the steps for your computer, and [Rolling
  back](DEPLOY.md#rolling-back-to-the-version-you-had) is the way back if you need
  it. Your dashboards, settings, pictures and password come with you. HOPS lists any
  picture from another website that it couldn't copy.
- **What's new?** The [Changelog](CHANGELOG.md) lists what is new, better and gone in
  each version, and what to check after you upgrade.

## If something goes wrong

- **HOPS doesn't open, or a page says why it can't:**
  [If something goes wrong](DEPLOY.md#6-if-something-goes-wrong) in the Installation &
  Deployment Guide goes by what you see.
- **I've forgotten the password:** [Forgotten
  password](DEPLOY.md#forgotten-password) has the line to type for each system.

### Network Discovery and security software

**A computer can't reach HOPS any more after a network scan?** Its security
software may have taken the scan for an attack. [Network Discovery and security
software](USER_GUIDE.md#network-discovery-and-security-software) in the User Guide
says how to put that right, and how to avoid it.

### Anything else

The User Guide's [Troubleshooting](USER_GUIDE.md#troubleshooting) covers more.
Found a bug? [Tell me on GitHub](https://github.com/weaversgrainthorpe/HOPS/issues).

## Everything HOPS can do

In short:

- **Build by clicking and dragging** in [the editor](USER_GUIDE.md#the-editor).
  Several dashboards, each with its own tabs, tiles, notes, and folders inside
  folders. Undo and redo as you go, and click Save when you are done.
- **Make it yours.** Themes, colours, [backgrounds](USER_GUIDE.md#backgrounds) and
  slideshows, and thousands of built-in [icons](USER_GUIDE.md#icons) that work with no
  internet, or pictures of your own.
- **Fill it quickly.** [Scan your network](USER_GUIDE.md#network-discovery), check [the
  sites in your bookmarks](USER_GUIDE.md#sites-from-a-file), [bring in what you
  had](USER_GUIDE.md#import) in Homer, Dashy or Heimdall, or [add the page you are
  looking at](USER_GUIDE.md#add-to-hops-bookmark).
- **Find things fast.** [Search](USER_GUIDE.md#search) every dashboard, and open your
  tiles from the keyboard.
- **See what is up.** Quiet [status checks](USER_GUIDE.md#status-checks) on the tiles you
  choose, and a list of [the links that have died](USER_GUIDE.md#dead-links).
- **Run scripts** on your other computers [from a tile](USER_GUIDE.md#ssh-script-tiles).
- **Use it anywhere.** Open it [on your phone](USER_GUIDE.md#phones-tablets-and-touch)
  from a [QR code](USER_GUIDE.md#qr-codes), and give a tile [a second
  address](USER_GUIDE.md#home-and-away) for when you're away from home.
- **Share it, or keep it to yourself.** Anyone who can reach HOPS can look without
  signing in, but changing anything needs your password, and you can [hide a
  dashboard](USER_GUIDE.md#a-dashboards-own-settings) from everyone else.
  [SECURITY.md](SECURITY.md) says how HOPS protects itself.
- **Leave it running.** It [backs itself up](USER_GUIDE.md#backups), and sends nothing
  about you to anyone.

The [User Guide](USER_GUIDE.md) explains each one in full, with every
[keyboard shortcut](USER_GUIDE.md#keyboard-shortcuts).

**Next:** ready to try it? [Install it](#2-install-it) →

## All the guides

| Guide | What it's for |
|-------|---------------|
| [Zero to Dashboard Hero](QUICKSTART.md) | Your first dashboard, in about 15 minutes |
| [User Guide](USER_GUIDE.md) | Every feature explained, with a Guided tour at the end |
| [Installation & Deployment Guide](DEPLOY.md) | Installing and upgrading on your computer, stopping and starting, a forgotten password |
| [Installation & Deployment: the details](DEPLOY-DETAILS.md) | The cases most people never need: going back, HTTPS and reverse proxies, moving HOPS, uninstalling |
| [Changelog](CHANGELOG.md) | What changed in each version |
| [Roadmap](ROADMAP.md) | Ideas under consideration. Nothing on it is promised; HOPS is maintained in spare time |

## For developers

HOPS is a Go program with a Svelte web interface built into it.
[CONTRIBUTING.md](CONTRIBUTING.md) says how to build it, run the tests and find
your way round the code.

## Contributing

Thoughts, suggestions and bug reports are welcome!

**Found a bug or have an idea?** Please report it via
[GitHub Issues](https://github.com/weaversgrainthorpe/HOPS/issues). I
maintain this project in my limited spare time, so while I'll do my best to
review all feedback, I can't promise when (or if) I'll get to it. Your
patience is appreciated!

**Have a fix in mind?** HOPS's code is written by its maintainers, so
please describe the fix in an issue instead of sending a pull request.

**Security issues?** See [SECURITY.md](SECURITY.md) for responsible
disclosure. Please don't open public issues for vulnerabilities.

## License

[MIT](LICENSE)
