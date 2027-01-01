# HOPS - Home Operations Portal System

**Version 3.2.0** · **[weaversgrainthorpe.github.io/HOPS →](https://weaversgrainthorpe.github.io/HOPS/)**

**One page that opens everything you run at home.** HOPS is a self-hosted dashboard for your homelab: tiles for your
router, NAS, Proxmox, media server and everything else. You build it by clicking and dragging in the browser. There are
no config files to write.

![HOPS demo](docs/screenshots/demo.gif)

## What it does for you

- **Everything in one place.** No addresses and port numbers to remember: click a tile, and it opens. Or type part of a
  name, and HOPS finds it.
- **Laid out the way you think.** Make a dashboard for the homelab, one for the family and one for the kitchen tablet,
  each with its own tabs, folders, notes and background. Pick a theme you like for all of them.
- **Quick to fill.** HOPS scans your network and offers a tile for what it finds. It can also read a saved
  file of your browser's bookmarks, and your setup from Homer, Dashy or Heimdall.
- **You see what is up.** A small dot on the tiles you choose shows whether each one answers, and tells you why when
  it doesn't.
- **More than links.** Click a tile to restart Plex, update containers or check a disk: HOPS runs your own script on that
  computer, and shows you what it prints.
- **At home, away and on your phone.** A tile can have a second address for when you're out, and a QR code opens a
  dashboard on your phone.
- **Hard to break.** Nothing changes until you click **Save**, and you can undo as you go. HOPS backs itself up, and
  you can go back to an earlier backup in Settings.
- **Yours alone.** No account, nothing sent about you to anyone, and it works with no internet. Thousands of icons are
  built in.

## Is HOPS for you?

There are already plenty of homelab dashboards available: Homer, Dashy, Heimdall, Homepage, Organizr, Homarr, and more.
If you're already using one and happy with it, stick with it. Seriously.

I created HOPS because none of them matched what I wanted:

- **100% GUI editing.** Click, drag, and configure everything in the browser. No YAML. No JSON. No HTML. No "simple"
  config files that you forget the location of. Anything that can be set or changed is in HOPS itself. If you enjoy
  hand-crafting config files, HOPS isn't for you.
- **One file.** A single binary plus a SQLite database. No runtime, no dependencies.
- **Multiplatform.** The same HOPS, the same power and the same features on the platform you prefer. Deploy it how you
  want to, not how a tool forces you to: Linux, Windows, Mac, a virtual machine, Proxmox or Docker.
- **Power and flexibility without complexity.** A simple one-page set of links? Of course. Multiple dashboards, tabs,
  folders inside folders, backgrounds, themes, status checks, and a network scan that helps find the services you already
  run? Also there. All in the browser, with one look and feel. It's your dashboard: it should look how you want it to.

HOPS won't be for everyone. That's fine. But if you've been frustrated
editing YAML indentation at 11pm, or wished you could just *click* to add a
new bookmark, give it a try. Already on Homer, Dashy or Heimdall? HOPS can
import your existing setup, so trying it doesn't mean starting over.

**What it isn't:** a monitoring system (it has no alerts, graphs or history), or a place with user accounts. One person
looks after it, and everyone else at home just opens it.

## What it looks like

| | |
|---|---|
| ![The Sample dashboard on a desktop](docs/screenshots/dashboard-hero.png)<br>**A dashboard:** tiles and folders on a tab | ![Open folders, and folders inside folders](docs/screenshots/folders.png)<br>**Folders:** open, closed, and inside each other |
| ![Edit mode with the editing toolbar](docs/screenshots/edit-mode.png)<br>**Editing:** drag and drop, undo, then save | ![Starting a Network Discovery scan](docs/screenshots/discovery.png)<br>**Network Discovery:** finds what you already run |

## Get started

HOPS runs on Linux, Windows, a Mac, a Raspberry Pi (as small as the Zero 2 W), Proxmox or Docker. It is the same HOPS on
all of them.

1. **Install it:** the [Installation & Deployment Guide](DEPLOY.md) takes about 5 minutes. It also upgrades a HOPS you
   already have.
2. **Make your first dashboard:** [Zero to Dashboard Hero](QUICKSTART.md) does it with you, step by step.
3. **Go further:** the [User Guide](USER_GUIDE.md) explains every feature.

## More

| I want to | Go to |
|-----------|-------|
| See what is new | [Changelog](CHANGELOG.md) |
| Fix something that went wrong, or get in when I forgot my password | [If something goes wrong](DEPLOY-DETAILS.md#if-something-goes-wrong) |
| Know how HOPS protects itself | [SECURITY.md](SECURITY.md) |
| See what might come next | [Roadmap](ROADMAP.md) |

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

**Security issues?** [SECURITY.md](SECURITY.md#reporting-a-vulnerability) says how to
report one privately.

## License

[MIT](LICENSE)
