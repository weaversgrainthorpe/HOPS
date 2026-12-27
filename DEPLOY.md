# HOPS Installation & Deployment Guide

**Version 3.2.0**

This guide covers installing HOPS, running it as a service, upgrading it,
backing it up and removing it. For a step-by-step first install, see
[Zero to Dashboard Hero](QUICKSTART.md).

## Contents

- [Installation methods](#installation-methods)
- [Linux install script (install.sh)](#linux-install-script-installsh)
- [Proxmox container (hops-proxmox.sh)](#proxmox-container-hops-proxmoxsh)
- [Binary download](#binary-download)
- [Docker](#docker)
- [Build from source](#build-from-source)
- [Command-line options](#command-line-options)
- [Runtime configuration](#runtime-configuration)
- [Running as a system service](#running-as-a-system-service)
- [Reverse proxy](#reverse-proxy)
- [Upgrading](#upgrading)
- [Backup & restore](#backup--restore)
- [Uninstalling](#uninstalling)
- [Troubleshooting](#troubleshooting)
- [Security](#security)

## Installation methods

| Method | Best for |
|--------|----------|
| [Linux install script](#linux-install-script-installsh) | Linux and Raspberry Pi with systemd. Installs a service; re-run it to upgrade. |
| [Proxmox container](#proxmox-container-hops-proxmoxsh) | Proxmox VE. Creates a small Debian 12 container with HOPS in it. |
| [Binary download](#binary-download) | Any OS, including Windows. One self-contained file, nothing to install. |
| [Docker](#docker) | If you already run a Docker / Compose stack. |
| [Build from source](#build-from-source) | Contributors and custom builds. |

HOPS needs a **64-bit** OS. 32-bit systems are not supported, and the
original Raspberry Pi Zero / Zero W can't run a 64-bit OS. The smallest
machine HOPS is built for is a Raspberry Pi Zero 2 W running 64-bit
Raspberry Pi OS.

> **Raspberry Pi:** runs on 64-bit Raspberry Pi, Zero 2 W and up.
>
> **macOS:** tested on an Intel Mac with macOS 14. The build for Macs with an
> Apple chip comes from the same code but hasn't been tried yet. If you run
> it, please
> [report how it went](https://github.com/weaversgrainthorpe/HOPS/issues).

---

## Linux install script (install.sh)

On a Linux machine with systemd (Debian, Ubuntu, Raspberry Pi OS, a Proxmox
container), one script installs HOPS as a service, and re-running it upgrades:

```bash
curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash
```

- It checks your **userland**, not just the kernel (so 32-bit Raspberry Pi
  OS on a 64-bit kernel counts as 32-bit and is refused). It downloads the
  binary with `SHA256SUMS` and refuses to install on a checksum mismatch.
- Program: `/opt/hops/hops`. Data: `/var/lib/hops`. Service: `hops.service`,
  run as the `hops` system user with systemd hardening.
- It finishes only when `/api/health` answers, then prints the address to
  open; after a new install it also says how to sign in the first time (the
  password `admin`, then HOPS asks you to choose your own). A new install
  listens on port 8080; change the port in HOPS under
  **Settings › Global settings › Server › Port HOPS answers on**, then click
  **Restart HOPS** on that page.
- It needs root, `curl` or `wget`, `sha256sum` and systemd. It works out the
  architecture (`amd64` or `arm64`) by itself.
- If anything goes wrong it stops and says what. A failed new install is
  undone (the service is removed and the binary moved aside), so a re-run
  starts clean.
- Options go after `bash -s --`, for example
  `curl -fsSL <url>/install.sh | sudo bash -s -- --version 3.1.0`:

  | Option | Meaning |
  |--------|---------|
  | `--url <base>` | Download from this directory instead of the latest GitHub release. It must hold `hops-linux-<arch>` and `SHA256SUMS`. |
  | `--version <x.y.z>` | Install release `v<x.y.z>` (when `--url` is not given). HOPS must then report this version on `/api/health`, or the install counts as failed. |
  | `--port <n>` | The port to check health on. Default: the port HOPS last used, else 8080. This does **not** set HOPS's port (that is a Settings item); it must match it. |
  | `-h`, `--help` | Show the help. |

- **Upgrading:** run the same command again. The version you had is kept as
  `/opt/hops/hops.prev`, and its service file as
  `/etc/systemd/system/hops.service.prev`.
  - **While HOPS updates your data,** the script waits, for as long as it takes,
    and says how long it has been. If you stop the script (Ctrl+C), HOPS goes on
    by itself.
  - **If the new version can't start,** the script puts the old one back and
    says so. Your data was not changed.
  - **If it goes wrong after HOPS has begun to update your data,** the script
    leaves the new version in place, because the old one may not be able to read
    the data any more. It says what happened and where your safety backup is.
    Open HOPS's address and sign in there to see what to do next (see [HOPS isn't
    available right now](#hops-isnt-available-right-now)). To go back to 3.1.0
    instead, see [Rolling back from 3.2.0 to
    3.1.0](#rolling-back-from-320-to-310).
  - **If the upgrade is interrupted** (Ctrl+C, or your connection drops), the
    script puts the old version back if your data hasn't been touched yet.
    Otherwise the new one finishes by itself. What the script did is in
    `/opt/hops/install-interrupted.log`.
- **Customising the service:** do not edit `/etc/systemd/system/hops.service`.
  The installer rewrites it on every run and prints what it changed. If its
  `ExecStart` line was edited, the installer refuses to run until you move
  that change into a drop-in. Put local changes in a drop-in, which the
  installer never touches: `sudo systemctl edit hops`. To make HOPS answer
  only programs on this computer (a reverse proxy here), don't add
  `--host`: choose **This computer only** in **Settings › Global settings ›
  Server › Listen on** instead. An older drop-in that still passes
  `--host 127.0.0.1` keeps working (the health check follows it), and the
  settings page then says that `--host` decides.
- **Trust:** the checksum proves the download is intact, not who served it.
  Over `https://` (the default) the transport is authenticated and the
  script refuses redirects to plain http. A plain `http://` `--url` (for
  example a LAN test server) gives no such guarantee, and the script warns
  when you use one.

A v2 install that you set up yourself is not taken over by install.sh. See
[Upgrading from 2.x](#upgrading-from-2x).

---

## Proxmox container (hops-proxmox.sh)

Run this in the **Proxmox VE host shell** as root (the node's **Shell** in
the Proxmox web UI, or SSH to the host). It refuses to run anywhere else.

```bash
curl -fsSLO https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-proxmox.sh
bash hops-proxmox.sh            # asks: menus, or a y/N question without whiptail
bash hops-proxmox.sh --yes      # no questions: flags and defaults
bash hops-proxmox.sh --dry-run  # print what it would do, change nothing
```

Download it first rather than piping it to `bash`: the menus need the
terminal.

It creates an unprivileged Debian 12 LXC container (`nesting=1`, starts on
boot), downloading the Debian 12 template if it isn't there yet. It then
downloads `install.sh`, checks it against `SHA256SUMS`, runs it inside the
container, and waits until HOPS answers on `http://<container-ip>:8080`
from the host. It prints that address and the container ID.

| Option | Default |
|--------|---------|
| `--id <n>` | the next free ID |
| `--hostname <name>` | `hops` |
| `--cores <n>` | 1 |
| `--memory <MB>` | 256 |
| `--disk <GB>` | 2 |
| `--storage <name>` | `local-lvm` if present, else the first active storage that can hold containers |
| `--bridge <name>` | `vmbr0` (DHCP) |
| `--template-storage <name>` | `local` if it allows container templates, else the first storage that does (where the Debian 12 template is kept) |
| `--url <base>` | the latest GitHub release (passed through to install.sh) |
| `--version <x.y.z>` | none; when given, HOPS must report this version |
| `--ssh-key <file>` | none; a public key to allow root SSH into the container |
| `--yes` | off: it asks (menus, or y/N without whiptail). Needed when there is no terminal |
| `--dry-run` | off; prints every `pct`/`pveam`/`pvesm`/`pvesh` command instead |

- **No root password** is set in the container. Get a shell with
  `pct enter <ID>` on the host (or SSH with `--ssh-key`).
- **If a step fails**, the script stops with the reason. A container it
  already created is left in place for you to inspect (`pct enter <ID>`);
  the message tells you how to remove it (`pct destroy <ID> --purge --force`).
- Inside the container HOPS is an ordinary install.sh install: the program
  is `/opt/hops/hops`, the data `/var/lib/hops`.
- **Upgrading:** see [Proxmox container](#proxmox-container) under Upgrading.
- HOPS starts on port 8080. Change it in HOPS under Settings, then run
  `systemctl restart hops` in the container.

---

## Binary download

HOPS is a single program with no runtime dependencies: no database server,
no runtime environment, nothing else to install.

### 1. Download

Go to the [Releases](https://github.com/weaversgrainthorpe/HOPS/releases)
page and download the file for your platform:

- `hops-linux-amd64`: Linux x86-64
- `hops-linux-arm64`: Linux ARM64 (Raspberry Pi 3, 4, 5 or Zero 2 W running a 64-bit OS)
- `hops-darwin-amd64`: macOS Intel
- `hops-darwin-arm64`: macOS Apple Silicon
- `hops-windows-amd64.exe`: Windows x86-64

Each download is a single file with the web interface built in; there's
nothing to extract. A `SHA256SUMS` file is published alongside the binaries
if you want to verify the download.

From the command line (replace the file name with yours):

```bash
curl -LO https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-linux-amd64
```

### 2. Run

**Linux / macOS:**

```bash
chmod +x hops-linux-amd64
mkdir -p data
./hops-linux-amd64 --data ./data
```

**Windows** (PowerShell):

```powershell
curl.exe -LO https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-windows-amd64.exe
mkdir data
.\hops-windows-amd64.exe --data .\data
```

HOPS prints a line like
`msg="server starting" version="HOPS v3.2.0" addr=[::]:8080 data_dir=...` when
it is ready. Open **http://localhost:8080**, sign in with the password `admin`,
and set a new password when asked.

> On macOS, a file downloaded with a web browser may be blocked as "from an
> unidentified developer". Downloading with `curl` as above avoids that.

### The data folder

Everything HOPS keeps (dashboards, settings, backups, uploads) lives in one
folder, the **data folder**. Pass it with `--data`. If you leave `--data`
out, HOPS uses a folder called `data` **next to the HOPS program** (not the
folder you started it from), so the same data is found however you start it.
If that folder has no database but HOPS 2's default place (`../data`) does,
HOPS doesn't start with a new, empty one: a browser shows only *HOPS isn't
available right now*, and HOPS's log names the `--data` to start it with (see
[HOPS isn't available right now](#hops-isnt-available-right-now)). Nothing
is created. Giving `--data` explicitly is still the clearest choice for
a service.

The data folder can be on a network share (`\\server\share\…`). If the share
can't keep HOPS's database in its normal mode, which is slower, the log warns
and Settings shows a notice. On any system, a `?` or `#` in the folder's path
is fine. On Windows, don't end a path in quotes with a backslash:
`--data "C:\HOPS Data"`, not `--data "C:\HOPS Data\"`.

**Where is my data folder?**

| Installed with | Data folder |
|----------------|-------------|
| Linux install script (`install.sh`), Proxmox container | `/var/lib/hops` |
| Docker | `/app/data` inside the container, kept in the `hops-data` volume (see [Data persistence](#data-persistence)) |
| Binary download (Linux, Windows, macOS) | `data` next to the program, unless it was started with `--data` |

Signed in, **About HOPS** (the ⓘ button) shows the data folder of the HOPS
you are using.

```
data/
├── hops.db          # the SQLite database (with hops.db-wal / hops.db-shm while HOPS runs)
├── pictures/        # the icons and backgrounds you added, each kept once
├── backups/         # automatic and manual backups
├── reports/         # what each upgrade and restore did, as text files (once there has been one)
├── .last-port       # the port HOPS last used
└── .last-listen     # whether HOPS last answered every network connection or this computer only
```

HOPS names each file in `pictures/` with a code, not the name you gave the
picture. To copy your own icons and backgrounds to another HOPS, use an export
or a backup's **Download** (see [Backup & restore](#backup--restore)).

To run HOPS permanently, see [Running as a system service](#running-as-a-system-service).

---

## Docker

Docker is entirely optional: the binary download above needs nothing
installed. It's here for people who already run a Docker / Compose stack.

### 1. Get the compose file

A ready-to-use `docker-compose.yml` ships with each release. It pulls the
published multi-arch image (x86-64 and ARM64):

```yaml
services:
  hops:
    image: ghcr.io/weaversgrainthorpe/hops:latest
    container_name: hops
    ports:
      - "8080:8080"
    volumes:
      - hops-data:/app/data
    restart: unless-stopped

volumes:
  hops-data:
```

Each release is also tagged with its version (for example
`ghcr.io/weaversgrainthorpe/hops:3.1.0`) if you'd rather pin one and upgrade
on your own schedule. To build the image from source instead, replace the
`image:` line with `build: .` in a clone of the repository.

### 2. Start HOPS

```bash
docker compose up -d
```

### 3. Open HOPS

Open **http://localhost:8080**, sign in with the password `admin`, and set a
new password when asked.

### Customising the port

Change the port mapping in `docker-compose.yml`, not the port in Settings:

```yaml
ports:
  - "3000:8080"  # open HOPS on port 3000
```

### Data persistence

Your database, backups, uploaded backgrounds and icons are in the `hops-data`
volume, mounted at `/app/data`. It survives container restarts and image
updates.

Docker puts the name of the folder that holds `docker-compose.yml` in front
of the volume's name: from a folder called `hops`, `docker volume ls` shows
it as `hops_hops-data`. The commands below find it through the container, so
you don't need its name.

**To copy all of it to a file,** in the folder that holds
`docker-compose.yml`, run these one at a time (HOPS is stopped first, so the
database isn't being written):

```bash
docker compose stop
docker run --rm --volumes-from hops -v "${PWD}:/backup" alpine tar czvf /backup/hops-backup.tar.gz -C /app/data .
docker compose start
```

The second one lists every file it copies: check that `./hops.db` is there.
The file `hops-backup.tar.gz` is then in that folder. It holds your sign-in
as well as your data, so keep it somewhere private.

**To put that copy back,** put `hops-backup.tar.gz` in the same folder and
run these one at a time. They replace everything HOPS has now:

```bash
docker compose stop
docker run --rm --volumes-from hops -v "${PWD}:/backup" alpine sh -c "tar tzf /backup/hops-backup.tar.gz ./hops.db && find /app/data -mindepth 1 -delete && tar xzf /backup/hops-backup.tar.gz -C /app/data"
docker compose start
```

The second one checks that the copy holds a HOPS database before it removes
anything. If it says `not found in archive`, nothing was changed.

(Until 26 December 2026 this guide gave a different command, with
`-v hops-data:/data`. With the volume named as above, it made a file with
nothing in it. If you have a copy made that way, make a new one.)

### Network Discovery on Docker — important

If you plan to use **Network Discovery** from inside a container, be aware
of a Docker networking limit that's beyond HOPS's control.

By default, Docker puts containers on a **bridge network** behind NAT.
Bridge networks **don't pass multicast traffic** to or from the host LAN,
and the container's ARP table reflects its bridge, not your physical
network. So:

- **mDNS / Bonjour, UPnP / SSDP and ARP-table sweeps return nothing** when
  HOPS runs in a default-bridge container. Smart TVs, AirPlay receivers,
  Sonos speakers, HomeKit devices and routers that announce themselves
  won't appear from those sources.
- **Active TCP/HTTP scanning, forward DNS and SNMP still work.** They are
  unicast and pass through NAT normally.

For full discovery from Docker, switch the container to **host networking**
(Linux):

```yaml
services:
  hops:
    image: ghcr.io/weaversgrainthorpe/hops:latest
    container_name: hops
    network_mode: host
    # no `ports:` block: host mode binds directly on the host
    volumes:
      - hops-data:/app/data
    restart: unless-stopped

volumes:
  hops-data:
```

With host networking there is no port mapping: HOPS answers on port 8080 of
the computer Docker runs on. To use another port, change it in **Settings ›
Global settings › Server**, as on a computer without Docker. Port 8080 must
be free the first time HOPS starts; if another program has it, HOPS stops,
and `docker compose logs hops` says so.

Host mode shares the host's network stack: multicast works, ARP works, IPs
match. On Docker Desktop (macOS / Windows) `network_mode: host` works
differently: Docker Desktop runs Docker in a VM, so "host" is the VM, not
your machine. The native binary is the cleaner option there.

On a default-bridge container Discovery isn't broken, just thinner. Most
homelab services (Pi-hole, Plex, the *arr apps, NAS pages) answer HTTP on a
known port and are still found. See the
[Network Discovery chapter in the User Guide](USER_GUIDE.md#network-discovery).

---

## Build from source

Most people should use the [binary download](#binary-download): it needs
nothing installed and is the same program built here. Build from source if
you want to:

- **run unreleased changes**, such as a fix that hasn't shipped in a release yet;
- **target a platform not in [Releases](https://github.com/weaversgrainthorpe/HOPS/releases)**
  (for example Windows on ARM64);
- **apply your own changes**; or
- **compile it yourself** rather than trust a prebuilt binary.

You need Go 1.27.5 or later (the `go` line in `backend/go.mod`) and Node.js
24+ with npm.

```bash
git clone https://github.com/weaversgrainthorpe/HOPS.git
cd HOPS
./scripts/build.sh
```

This builds the web interface, embeds it in the program and compiles
`backend/hops`. Run it with:

```bash
./backend/hops --data ./data
```

See [CONTRIBUTING.md](CONTRIBUTING.md) for the development setup and tests.

---

## Command-line options

Only start-up options that are needed before HOPS can open its database are
flags. Everything else, the port included, is set in HOPS under
**Settings › Global settings** (see [Runtime configuration](#runtime-configuration)).

| Flag | Default | Description |
|------|---------|-------------|
| `--data <folder>` | a `data` folder next to the HOPS program | The data folder: database, backups and uploads. |
| `--host <address>` | _(not given)_ | Emergency override only: the address to listen on, in place of **Settings › Global settings › Server › Listen on** (use that setting instead). Kept so older service files with `--host 127.0.0.1` still work; while it is given, the Listen on row says so and can't be changed. Remove it from the service's command line to choose in Settings again. |

`hops --help` lists them, and the 2 commands: `reset-password` (below)
and `unpack-backup <file.db.gz>`, which unpacks a backup beside it, as
`unpacked-<its name>.db` (a name Settings › Backups doesn't list), so it can
be put back by hand (see [Database problems](#database-problems)). Any other flag is an error and HOPS will not
start. (In particular, `--frontend` from HOPS 2.1 and earlier no longer
exists; remove it from old service files.)

To reset a forgotten admin password, run the program with
`reset-password` on the computer that runs HOPS (for example
`sudo /opt/hops/hops reset-password`, or
`docker exec hops ./hops reset-password`). It finds the data folder
itself: next to the program, the `--data` of a running HOPS (Linux and
macOS), a systemd unit (with any `systemctl edit` override) or NSSM
service that runs HOPS, then `/var/lib/hops` and `/app/data`. If it finds
exactly one, it prints `Data folder:`, the folder and how it found it, then
a temporary password, and signs out every browser. On data an older version
left (2.2.1, 3.0.0, 3.0.1 or 3.1.0, such as a copy put back to go back to that
version), it also prints the user name that version asks for, and changes
nothing else, so that version still opens it; this HOPS upgrades it when it
starts. If it finds several or
none, or there is a folder it isn't allowed to look inside (run it with
`sudo` then), it changes nothing and lists what it found and where it
looked; then give the folder with `hops reset-password --data <folder>`.
Run as root on Linux or macOS, it makes the change as the user that owns
`hops.db`.

---

## Runtime configuration

Everything else is set in HOPS itself. Sign in and click the **gear**
(Settings) in the top bar, then **Global settings**. Each setting shows its
default and what it does, and the few that only apply after a restart are
marked **Applies after restart**. **Restart HOPS**, near the top of
the page, lists any saved setting HOPS isn't using yet, and its button
restarts HOPS (the same way a backup restore does); **Other ways to restart
HOPS** under it gives the command for each kind of install. Values are kept
in the database, so they survive upgrades.

The groups are:

- **Sign-in & security:** **Stay signed in for**, **Sign out when unused
  for**, **Failed sign-ins allowed per minute**, **Trusted proxy
  addresses** (applies after restart; see [Reverse proxy](#reverse-proxy)),
  and **Other names for HOPS** (applies at once; see
  [The name you open HOPS by](#the-name-you-open-hops-by)).
- **Look & motion:** **Animations**, **Moving folder backgrounds**, **Show
  the edit and Settings buttons to visitors**, **Keep the tabs and Recently
  used at the top while scrolling**, **Date and time style**.
- **Editing:** **Leave edit mode after**.
- **Status checks:** **Check whether tiles are up** (Off checks nothing),
  **Check every**, **Wait for an answer for**, **Treat a link as dead after**.
- **Discovery:** **Devices scanned at once**, **Time per port**, **Longest
  scan**.
- **Uploads:** **Largest background**, **Largest icon**,
  **Largest import file**, **Largest backup you can upload**.
- **Backups:** **Number of backups kept** (see [Backup & restore](#backup--restore)).
- **Server:** **Port HOPS answers on** and **Listen on** (both apply after
  restart; checked before saving, and read-only in a container), **How much
  HOPS writes to its log**.
- **Advanced** (collapsed): the 4 HTTP timeouts (apply after restart).
  Uploads and downloads of backups, imports, icons and backgrounds are not cut off by
  them: each gets the time its size needs.

The defaults suit a typical homelab.

---

## Running as a system service

### Linux (systemd)

Use the [Linux install script](#linux-install-script-installsh). It creates
`hops.service` (program `/opt/hops/hops`, data `/var/lib/hops`, the `hops`
system user, `Restart=on-failure`, systemd hardening), starts it, and waits
until HOPS answers. Re-running it upgrades HOPS. Put local changes in a
drop-in (`sudo systemctl edit hops`).

If you write your own unit instead, install.sh will not manage it later: it
refuses to touch a `hops.service` it did not write. Give your unit an
explicit `--data` and `Restart=on-failure` (or `always`). Restoring a backup
restarts HOPS: it normally starts itself again in place, and only if that
fails does it exit with code 75 for the service manager to restart it.

Check the service:

```bash
sudo systemctl status hops
```

View logs (they are also in HOPS under **Settings › Logs**):

```bash
sudo journalctl -u hops -f
```

### Windows (NSSM)

On Windows, run HOPS as shown in [Binary download](#binary-download), or
run it as a service so it starts at boot.

HOPS is a console program, not a native Windows service, so the Service
Control Manager can't run `hops-windows-amd64.exe` directly.
[NSSM](https://nssm.cc/) (the Non-Sucking Service Manager) is a small, free
wrapper that runs it as an auto-restarting service.

Assuming HOPS lives in `C:\hops` (the program plus a `data` folder):

> When you quote a folder path on Windows, leave off the final backslash:
> `--data "C:\hops test\data"`, not `--data "C:\hops test\data\"`. Windows
> reads `\"` as a quote that is part of the name, and HOPS stops with a
> "syntax is incorrect" error. Pressing Tab in PowerShell often adds that
> backslash. If the path ends in a stray quote mark, HOPS now stops
> before doing anything and says so, and tells you to remove the trailing
> backslash.

1. Download NSSM from [nssm.cc/download](https://nssm.cc/download), unzip
   it, and put `win64\nssm.exe` in `C:\hops`.

2. Open PowerShell as administrator (click **Start**, type `powershell`,
   click **Run as administrator** on the right, then click **Yes**), and use
   it for every command below. First, make the folder private:

   ```powershell
   icacls C:\hops /inheritance:r /grant "*S-1-5-18:(OI)(CI)F" "*S-1-5-32-544:(OI)(CI)F"
   ```

   Windows lets every account on the computer read and change the files in a
   new folder on `C:`. That would include HOPS's data and the program itself,
   which the service runs with full rights. After this line, only
   administrators and Windows itself can, and Windows asks for permission
   when you open the folder. If HOPS is already installed as a service, run
   the line too: HOPS keeps working, and nothing in it changes.

3. Create and configure the service:

   ```powershell
   C:\hops\nssm.exe install HOPS C:\hops\hops-windows-amd64.exe
   C:\hops\nssm.exe set HOPS AppParameters "--data C:\hops\data"
   C:\hops\nssm.exe set HOPS AppDirectory C:\hops
   C:\hops\nssm.exe set HOPS Start SERVICE_AUTO_START
   ```

4. (Optional) Keep HOPS's log output in a file as well. The first line makes
   its folder; without the folder, Windows writes no log and doesn't say so:

   ```powershell
   mkdir C:\hops\logs
   C:\hops\nssm.exe set HOPS AppStdout C:\hops\logs\hops.log
   C:\hops\nssm.exe set HOPS AppStderr C:\hops\logs\hops.log
   ```

5. Start it:

   ```powershell
   C:\hops\nssm.exe start HOPS
   ```

   *Unexpected status SERVICE_START_PENDING* only means it is still starting.
   `C:\hops\nssm.exe status HOPS` says `SERVICE_RUNNING` a few seconds later.

HOPS now starts at boot and restarts if it stops, which a backup restore
relies on: under a service manager, HOPS exits after a restore and NSSM
starts it again. Manage it with `C:\hops\nssm.exe stop HOPS`,
`C:\hops\nssm.exe restart HOPS` and `C:\hops\nssm.exe status HOPS`, or from the
**Services** app (click **Start**, type `services`).

Then open **http://localhost:8080** on that computer to check it's running.
For other computers to reach it, let HOPS's port through Windows Firewall
(if HOPS uses another port, put it in place of `8080`):

```powershell
New-NetFirewallRule -DisplayName "HOPS" -Direction Inbound -Protocol TCP -LocalPort 8080 -Action Allow -Profile Private
```

It covers networks Windows calls **Private**. To check yours, open **Settings
› Network & internet**, click your connection's **Properties**, and look at
**Network profile type**. To take the rule away again, run
`Remove-NetFirewallRule -DisplayName "HOPS"`.

**Following the README?** HOPS now starts with Windows. Next:
[Going further](README.md#going-further) →

### macOS (launchd)

On a Mac, run HOPS as shown in [Binary download](#binary-download), or run
it as a service, so it starts with the Mac (before anyone signs in) and
starts again if it stops.

Open **Terminal** (press **Cmd+Space**, type `terminal`, press **Return**),
signed in to the Mac as an administrator, and use it for every command below.
The first one asks for your Mac password; nothing shows as you type it.

1. Make HOPS's folder and download the program into it:

   ```bash
   sudo mkdir -p /usr/local/hops/data
   sudo curl -fL -o /usr/local/hops/hops https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-darwin-arm64
   ```

   That is for a Mac with an Apple chip. On an Intel Mac, put
   `hops-darwin-amd64` at the end instead of `hops-darwin-arm64`. To see which
   you have, open the Apple menu › **About This Mac**: it says **Chip Apple…**
   or **Processor … Intel**.

2. Let HOPS run as your account, and keep its folder to that account:

   ```bash
   sudo chown -R "$(whoami)" /usr/local/hops
   chmod 700 /usr/local/hops
   chmod +x /usr/local/hops/hops
   ```

   If you have been running HOPS by hand and want to keep what you made, stop
   it (**Control+C** in its window), then copy everything inside its data
   folder into `/usr/local/hops/data`.

3. Tell macOS about it. Paste all of this at once:

   ```bash
   sudo tee /Library/LaunchDaemons/lan.hops.plist >/dev/null <<EOF
   <?xml version="1.0" encoding="UTF-8"?>
   <!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
   <plist version="1.0">
   <dict>
     <key>Label</key><string>lan.hops</string>
     <key>UserName</key><string>$(whoami)</string>
     <key>ProgramArguments</key>
     <array>
       <string>/usr/local/hops/hops</string>
       <string>--data</string>
       <string>/usr/local/hops/data</string>
     </array>
     <key>RunAtLoad</key><true/>
     <key>KeepAlive</key><true/>
     <key>StandardErrorPath</key><string>/usr/local/hops/hops.log</string>
   </dict>
   </plist>
   EOF
   ```

4. Start it:

   ```bash
   sudo launchctl bootstrap system /Library/LaunchDaemons/lan.hops.plist
   ```

Then open **http://localhost:8080** on that Mac.

- **Stop it:** `sudo launchctl bootout system/lan.hops`. It starts again when
  the Mac does, or when you run the line in step 4.
- **Restart it:** `sudo launchctl kickstart -k system/lan.hops`
- **Its log:** `tail -n 100 /usr/local/hops/hops.log` shows the last 100
  lines. macOS never trims this file; to empty it, run
  `: > /usr/local/hops/hops.log`.
- **Update it:** see [Upgrading](#upgrading).

**If other computers can't open HOPS but the Mac itself can,** its firewall
may be blocking them. To see whether it is the cause, open **System Settings ›
Network › Firewall**, turn it off, and try again from the other computer. Then
turn it back on if you use it: on the Mac HOPS was tested on, turning it off
and on again let the other computers in. Apart from that, HOPS was tested with
the firewall off, as macOS comes.

**A sleeping Mac can't show HOPS.** On an iMac, Mac mini or Mac Studio, open
**System Settings › Energy Saver** and turn on **Prevent automatic sleeping
when the display is off**. On a MacBook, it is in **System Settings ›
Battery › Options**, and works while the MacBook is plugged in and open.

**Following the README?** HOPS now starts with your Mac. Next:
[Going further](README.md#going-further) →

---

## Reverse proxy

Proxy everything at the root of a host name (HOPS does not support being
served from a sub-path such as `/hops/`) to the HOPS port, 8080 by default.
Pass the name you open HOPS by on to HOPS unchanged (Caddy, Nginx Proxy
Manager and Traefik do this by default; the nginx example below does it with
`proxy_set_header Host $host`).

Then tell HOPS about the proxy: add its address under **Settings › Global
settings › Sign-in & security › Trusted proxy addresses** (for example
`192.168.1.5/32`, or `127.0.0.1/32` if the proxy runs on the same machine),
and click **Restart HOPS** on that page. Only then does HOPS believe the proxy's
`X-Forwarded-For` and `X-Forwarded-Proto` headers: for the per-client
sign-in limit, the logs, and marking its cookies `Secure` over HTTPS. Left
empty (the default), HOPS ignores those headers, so nobody can fake them.

For a proxy on the same machine, give it HOPS's address as `127.0.0.1`, as the
examples below do, not `localhost`: with `localhost` the proxy may reach HOPS
from `::1`, which `127.0.0.1/32` doesn't cover, and HOPS then doesn't believe
its headers. For a proxy on another computer, or in a container of its own, put
HOPS's own address in place of `127.0.0.1` in the examples.

If the proxy runs on the same machine, you can also make HOPS answer only
programs on that machine: open HOPS through the proxy, then choose **This
computer only** in **Settings › Global settings › Server › Listen on** and click **Restart HOPS**. Point the proxy
at `http://127.0.0.1:8080` (your port). HOPS refuses this choice when you
are using it from another device, which couldn't reach it afterwards. A
proxy running in a Docker container on the same machine usually can't reach
HOPS this way (to the container, 127.0.0.1 is the container itself): keep
**Every network connection** for it, and add the proxy under **Trusted proxy
addresses** instead.

### The name you open HOPS by

HOPS opens only by names it knows, so a website you visit can't use your
browser to reach HOPS. It always opens by an IP address (such as
`http://192.168.1.10:8080`), whichever one it is: such a website can only
use a name. It also always knows `localhost`, the name of the computer it runs
on (with and without `.local`), and the name in **Address computers use for
HOPS** on **Settings › HOPS helpers**. Add any other name you open HOPS by,
such as the proxy's `hops.example.lan` in the examples below, under
**Settings › Global settings › Sign-in & security › Other names for HOPS**:
type the name alone (no `https://`, no port), click **Add**, then **Save**.
It works at once, with no restart. In Docker it doesn't know the name of the
computer Docker runs on, so add that name too if you use it. To add every
name in a domain, type `*.example.lan`.

If you open HOPS by a name it doesn't know yet, it shows a page titled
**HOPS didn't open** instead. That page gives HOPS's own address to open,
with the steps to add the name. If there is no address you can open (HOPS
in Docker reached only through a proxy container, or **This computer only**
on a computer with no screen), sign in on that page instead: check that the
name it shows large is your own name for HOPS, type your HOPS password and
click **Add *name* and open HOPS**. HOPS adds that name, signs you in and
opens. The page adds only the name you opened it by, and it uses the same
sign-in, with the same limit on wrong passwords, as HOPS's own. A HOPS that
still has its first password (just installed) can't add a name this way:
open it by its address first, sign in and choose a password of your own.

**SSH script tiles.** The HOPS helper on each computer, and the run window
in the browser, keep a connection open to HOPS and stream over it. HOPS
asks nginx not to buffer these (`X-Accel-Buffering: no`), so the examples
below work as they are. A helper can't get past a sign-in proxy (one that
asks for a password before HOPS), so set **Address computers use for
HOPS** on **Settings › HOPS helpers** to an address that reaches HOPS
directly. See
[SSH script tiles](USER_GUIDE.md#ssh-script-tiles).

### Caddy

```
hops.example.lan {
    tls internal
    reverse_proxy 127.0.0.1:8080
}
```

Which certificate Caddy uses depends on the name:

- **A name only your home knows** (such as `hops.example.lan`): keep the
  `tls internal` line. Caddy then makes the certificate itself. Each browser
  warns that it doesn't trust the certificate until you tell the browser, or
  the computer or phone it runs on, to trust Caddy's root certificate: the
  file `pki/authorities/local/root.crt` in Caddy's data folder.
- **A real internet name that leads to Caddy** (such as `hops.example.com`):
  leave out the `tls internal` line. Caddy then gets a certificate that
  browsers already trust, and renews it, by itself.

### nginx

```nginx
server {
    listen 80;
    server_name hops.example.lan;
    client_max_body_size 0;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

Keep the `client_max_body_size 0;` line: without it, nginx refuses anything
over 1 MB, so larger backgrounds, backups and imports fail. HOPS has its own
limits, in **Settings › Global settings › Uploads**.

### Traefik

Add labels to your `docker-compose.yml`:

```yaml
services:
  hops:
    # ... existing config ...
    labels:
      - "traefik.enable=true"
      - "traefik.http.routers.hops.rule=Host(`hops.example.lan`)"
      - "traefik.http.services.hops.loadbalancer.server.port=8080"
```

### HTTPS

HOPS does not handle TLS itself. Use a reverse proxy (Caddy, nginx,
Traefik) for HTTPS. This is strongly recommended for anything reachable
from outside your home network.

HOPS's offline copy also needs HTTPS. It lets a browser open your dashboards
as last seen, with a warning, while the server is down. Browsers only allow it
on `https://` addresses and `localhost`, so on a plain `http://` address the
page simply won't open during an outage. **About** shows whether this browser
has the copy. If a sign-in proxy guards HOPS, the copy can't be saved until you
are signed in, and HOPS says so if it couldn't save it. A browser signed in
to HOPS keeps no copy, so the copy is there for visitors' browsers, and for
yours once you sign out. **About HOPS** says which applies.

---

## Upgrading

These steps take you from the HOPS you have now to the new one, with every
command you need: find HOPS, stop it, copy your data, put the new version in and
start it again.

- **Do I need to back anything up?** The steps do it: they copy HOPS's whole data
  folder first, so you can go back to exactly what you had. HOPS makes a backup
  of its own as well.
- **Do I need to stop anything?** Only HOPS, and the steps say when. Leave
  everything else running. Nobody can open HOPS for the few minutes it takes.
- **Will I lose anything?** No. Your dashboards, settings, icons, backgrounds and
  password stay. There is nothing to export or import.

Coming from HOPS 2? Read [Upgrading from 2.x](#upgrading-from-2x) first.

### 1. Find your HOPS

Open HOPS in your browser, sign in, and click **ⓘ** (About HOPS) in the top bar.
It shows the version you have and your **Data folder**. That folder tells you
which steps to follow:

| Data folder | Follow |
|-------------|--------|
| `/var/lib/hops` | [Linux, installed with the one line](#linux-installed-with-the-one-line), or [Proxmox container](#proxmox-container) if it runs in one |
| `/app/data` | [Docker](#docker-1) |
| Starts with a letter, such as `C:\Users\sam\hops\data` | [Windows](#windows) |
| On a Mac, such as `/Users/sam/hops/data` | [Mac](#mac) |
| Any other folder on Linux, such as `/home/sam/hops/data` | [Linux, a program you put there yourself](#linux-a-program-you-put-there-yourself) |

On Windows, a Mac and that last Linux one, you need **the folder the HOPS program
is in**. It is normally the one that holds the data folder: for
`C:\Users\sam\hops\data`, it is `C:\Users\sam\hops`. Use yours wherever the
steps say `C:\Users\sam\hops`, `/Users/sam/hops` or `/home/sam/hops`.

**No Data folder line (HOPS 2), or HOPS doesn't open?** Search for its database,
`hops.db`, on the computer HOPS runs on. It can take a few minutes. The folder it
finds the file in is your data folder.

- Linux or Mac, in a terminal: `sudo find / -name hops.db 2>/dev/null`
- Windows, in PowerShell:
  `Get-ChildItem C:\ -Filter hops.db -Recurse -ErrorAction SilentlyContinue | Select-Object FullName`

If it finds one under `/var/lib/docker/`, you have Docker.

### 2. Put the new version in

`3.1.0` in the commands is only a label for what you are leaving. If About HOPS
showed another version, put that instead.

#### Linux, installed with the one line

You can be in any folder.

1. Open a terminal on the computer HOPS runs on, or connect to it with SSH.
2. Stop HOPS, copy its data, and start it again:

   ```bash
   sudo systemctl stop hops
   sudo cp -a /var/lib/hops /var/lib/hops-3.1.0
   sudo systemctl start hops
   ```

3. Run the line you installed it with. It stops HOPS, puts the new version in and
   starts it:

   ```bash
   curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash
   ```

If the new version can't start, the line puts the old one back, unless HOPS has
already begun to update your data. It then tells you what to do instead.

Next: [What you'll see](#what-youll-see).

#### Proxmox container

1. In the Proxmox web page, click HOPS's container on the left and note its
   number, such as `105`. Then click your server's name, then **Shell**.
2. Go into the container, with your number in place of `105`:

   ```bash
   pct enter 105
   ```

3. Stop HOPS, copy its data, and start it again:

   ```bash
   systemctl stop hops
   cp -a /var/lib/hops /var/lib/hops-3.1.0
   systemctl start hops
   ```

4. Run this line. It stops HOPS, puts the new version in and starts it:

   ```bash
   curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | bash
   ```

5. Type `exit` to leave the container.

Next: [What you'll see](#what-youll-see).

#### Docker

These must be run in the folder that holds HOPS's `docker-compose.yml`.

1. Open a terminal on the computer Docker runs on, and find that folder:

   ```bash
   docker compose ls -a
   ```

   On HOPS's line, **CONFIG FILES** shows the file with its folder, such as
   `/home/sam/hops/docker-compose.yml`.
2. Go to the folder, using yours:

   ```bash
   cd /home/sam/hops
   ```

3. Stop HOPS and copy its data into a file in that folder. The second command
   lists what it copies: check that `./hops.db` is there.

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

Next: [What you'll see](#what-youll-see).

#### Windows

**If you start HOPS yourself, in a PowerShell window:**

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

**If HOPS is a service** (it starts with Windows, and has no window of its own):

1. Click **Start**, type `powershell`, click **Run as administrator**, then
   **Yes**. Go to HOPS's folder: `C:\hops`, if you followed this guide.

   ```powershell
   cd C:\hops
   ```

2. Download the new version beside the old one. If it shows an error, stop here:
   nothing has changed.

   ```powershell
   curl.exe -fL -o hops-new.exe https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-windows-amd64.exe
   ```

3. Stop HOPS, copy its data, put the new program in place of the old one, and
   start it:

   ```powershell
   .\nssm.exe stop HOPS
   Copy-Item data data-3.1.0 -Recurse
   Rename-Item hops-windows-amd64.exe hops-3.1.0.exe
   Rename-Item hops-new.exe hops-windows-amd64.exe
   .\nssm.exe start HOPS
   ```

   If Windows can't find `nssm.exe`, you put it in another folder. This shows
   where:
   `(Get-CimInstance Win32_Service -Filter "Name='HOPS'").PathName`

Next: [What you'll see](#what-youll-see).

#### Mac

These are for a Mac with an Apple chip. On an Intel Mac, type `amd64` wherever
they say `arm64`. (Apple menu › **About This Mac** says which you have.)

**If you start HOPS yourself, in a Terminal window:**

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

**If HOPS is a service** set up as in [macOS (launchd)](#macos-launchd), its
folder is `/usr/local/hops`:

1. Open Terminal, go there, and download the new version. If it shows an error,
   stop here: nothing has changed.

   ```bash
   cd /usr/local/hops
   curl -fL -o hops-new https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-darwin-arm64
   ```

2. Stop HOPS, copy its data, put the new program in place of the old one, and
   start it:

   ```bash
   sudo launchctl bootout system/lan.hops
   cp -a data data-3.1.0
   mv hops hops-3.1.0
   mv hops-new hops
   chmod +x hops
   sudo launchctl bootstrap system /Library/LaunchDaemons/lan.hops.plist
   ```

Next: [What you'll see](#what-youll-see).

#### Linux, a program you put there yourself

On a Raspberry Pi or another ARM computer, type `arm64` wherever these say
`amd64`.

1. Open a terminal on the computer HOPS runs on, and go to HOPS's folder, using
   yours:

   ```bash
   cd /home/sam/hops
   ```

2. Type `ls` to see what your HOPS program is called. If it isn't
   `hops-linux-amd64`, use its name in step 5.
3. Download the new version beside the old one. If it shows an error, stop here:
   nothing has changed.

   ```bash
   curl -fL -o hops-new https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-linux-amd64
   ```

4. Stop HOPS: press **Ctrl+C** in the window it runs in. If you made a service for
   it, run `sudo systemctl stop hops` instead.
5. Copy your data and put the new program in place of the old one:

   ```bash
   cp -a data data-3.1.0
   mv hops-linux-amd64 hops-3.1.0
   mv hops-new hops-linux-amd64
   chmod +x hops-linux-amd64
   ```

6. Start HOPS: `./hops-linux-amd64 --data ./data`, or
   `sudo systemctl start hops` if you made a service for it.

If your data folder isn't beside the program, `sudo systemctl cat hops` shows
both, on the line that starts with `ExecStart`.

Next: [What you'll see](#what-youll-see).

### What you'll see

Open HOPS in your browser, at the same address as before.

**1. HOPS makes a safety backup.** The first time a new version starts on your
data (for example, when you go from 3.1.0 to 3.2.0), it makes a backup before
it changes anything. You'll find it on **Settings › Backups**, named *Before
the upgrade to 3.2.0* (with the number of the version you upgraded to). It is
pinned, so HOPS never deletes it.

**2. A page may say *HOPS is updating*.** You see it if you open HOPS while it
is still updating your data. Leave it open: HOPS opens by itself when it's
ready. It is usually quick, but it can take several minutes on a small computer
or with a lot of dashboards. If the page says it is taking longer than usual,
HOPS's log shows what it is doing (see [Logs](#logs)).

**3. HOPS opens with your dashboards.** Sign in and open **Settings**: if the
upgrade changed anything of yours, a notice at the top says so, and **Show the
report** lists each thing and what to do about it, if anything.

**If you see *HOPS didn't open*,** you opened it by a name it doesn't know yet,
such as a reverse proxy's (`hops.example.lan`) or one from your router
(`myserver.lan`). From 3.2.0, HOPS opens only by names it knows. Check that the
name it shows large is yours, type your HOPS password and click **Add *name* and
open HOPS**. You do this once, and it then works for everyone. Its IP address,
`localhost` and the name of the computer it runs on always work (in Docker, not
the name of the computer Docker runs on). More in [The name you open HOPS
by](#the-name-you-open-hops-by).

**If you see *HOPS isn't available right now*,** the upgrade didn't
work. Your data has not been changed. Sign in on that page to see what went
wrong and what to do next (see [HOPS isn't available right
now](#hops-isnt-available-right-now)).

### Upgrading from 3.0.0, 3.0.1 or 3.1.0

Follow [the steps above](#upgrading). Your dashboards look as they did, except
that a few folders may be bigger. These are different afterwards:

- **Everyone is signed out, once.** Sign in again with the same password. HOPS
  no longer asks for a user name.
- **The report tells you what changed.** It is in the notice at the top of
  Settings. The user guide explains [each change it can
  list](USER_GUIDE.md#upgrading-from-300-301-or-310).
- **The data folder is tidier.** HOPS keeps its pictures in one new place,
  `pictures/`, and removes the old `icons/` and `backgrounds/` folders once it
  has checked its own copy of every picture. If it isn't sure about a file, it
  keeps it and lists it on **Settings › Backups** under *Old files HOPS no
  longer uses*, where you can delete it.

#### Rolling back from 3.2.0 to 3.1.0

3.1.0 can't open data that 3.2.0 has updated, so put your old data back as well as
the old program. (If you put back only the program, the browser can't connect
and HOPS keeps stopping. Your data is still fine, and 3.2.0 still opens it.)

**If you followed the steps above,** you have a copy of your data and of the old
program. Everything goes back to how it was, your password included. What you
have now is kept too, with `3.2.0` in its name.

*Linux, installed with the one line* (in a Proxmox container, without `sudo`):

```bash
sudo systemctl stop hops
sudo mv /var/lib/hops /var/lib/hops-3.2.0
sudo cp -a /var/lib/hops-3.1.0 /var/lib/hops
sudo cp /opt/hops/hops.prev /opt/hops/hops
sudo systemctl start hops
```

*Windows*, in HOPS's folder. Stop HOPS first, as you did to upgrade, and start it
again afterwards:

```powershell
Rename-Item data data-3.2.0
Copy-Item data-3.1.0 data -Recurse
Rename-Item hops-windows-amd64.exe hops-3.2.0.exe
Copy-Item hops-3.1.0.exe hops-windows-amd64.exe
```

*Mac, or a Linux program you put there yourself*, in HOPS's folder. Stop HOPS
first and start it again afterwards. Use your program's name: `hops` if it is a
Mac service.

```bash
mv data data-3.2.0
cp -a data-3.1.0 data
mv hops-linux-amd64 hops-3.2.0
cp -a hops-3.1.0 hops-linux-amd64
```

*Docker*: put `hops-3.1.0.tar.gz` back as in [Data
persistence](#data-persistence), using that name. Before the last command there,
write `image: ghcr.io/weaversgrainthorpe/hops:3.1.0` in `docker-compose.yml`, and
start HOPS with `docker compose up -d` instead.

**If you didn't,** use the backup HOPS took before the upgrade. It brings back
your dashboards and settings, but not the icons and backgrounds you added:
3.2.0 moved those to a place of its own that 3.1.0 doesn't know, so 3.1.0
shows an empty frame for each and you add them again. With Docker, follow
[Going back with Docker](#going-back-with-docker) instead of these steps.

The backup is in the `backups` folder of HOPS's data folder, named
`hops-backup-<date>_pre-upgrade-to-3.2.0.db.gz`. In the steps, `<its name>` is
that name without `.db.gz`.

1. Stop HOPS (see [Running as a system service](#running-as-a-system-service)).
2. Unpack the backup, with the 3.2.0 program still in place:

   | HOPS installed with | Run |
   |---------------------|-----|
   | Linux install script, Proxmox container | `sudo -u hops /opt/hops/hops unpack-backup /var/lib/hops/backups/<its name>.db.gz` |
   | Windows, in `C:\hops` | in PowerShell opened as administrator, `cd C:\hops`, then `.\hops-windows-amd64.exe unpack-backup data\backups\<its name>.db.gz` |
   | Mac service | `/usr/local/hops/hops unpack-backup /usr/local/hops/data/backups/<its name>.db.gz` |
   | A program you start yourself | in the folder the program is in, `./hops-linux-amd64 unpack-backup data/backups/<its name>.db.gz` (your program's name, and your `--data` folder in place of `data`) |

   It writes `unpacked-<its name>.db` in the same `backups` folder.
3. In the data folder, move `hops.db` aside, along with `hops.db-wal` and
   `hops.db-shm` if they are there.
4. Move `unpacked-<its name>.db` from `backups` into the data folder, and
   rename it `hops.db`.
5. A 3.2.0 backup never holds the admin password, so give the copy one: with
   the 3.2.0 program still in place, run it with `reset-password` (the commands
   are in the User Guide's [Password and
   sessions](USER_GUIDE.md#password-and-sessions)), and note the user name and
   temporary
   password it prints. It changes nothing else: the copy stays as 3.1.0 left
   it.
6. Put the 3.1.0 program in place of the 3.2.0 one, start it, and sign in
   with them; HOPS asks you to choose a new password.

Changes made under 3.2.0 are not carried back. Don't restore this backup from
the 3.2.0 Backups page: 3.2.0 would simply convert it again on its next start.
An export made by 3.2.0 can't be imported into 3.1.0: 3.1.0 says *Could not
detect the file format* and changes nothing.

#### Going back with Docker

In the folder that holds `docker-compose.yml`, with HOPS running, run these one
at a time:

```bash
docker compose exec hops ls data/backups
docker compose exec hops ./hops unpack-backup data/backups/<its name>.db.gz
docker compose stop
docker run --rm --volumes-from hops alpine sh -c "cd /app/data && mkdir from-3.2.0 && mv hops.db* from-3.2.0/ && mv 'backups/unpacked-<its name>.db' hops.db"
docker compose run --rm hops reset-password --data /app/data
```

The first lists the backups: take the name that ends in
`_pre-upgrade-to-3.2.0.db.gz`, and put it, without `.db.gz`, where the others
say `<its name>`. The fourth keeps 3.2.0's own database in a new folder,
`from-3.2.0`. The last prints a user name and a temporary password: note them.
Then write `image: ghcr.io/weaversgrainthorpe/hops:3.1.0` in
`docker-compose.yml`, run `docker compose up -d`, and sign in with them; HOPS
asks you to choose a new password.

### Upgrading from 2.x

Start HOPS 3 on your HOPS 2 data folder, and it moves your dashboards and
settings over by itself. There is nothing to export or import.

It makes a safety backup first, named *Before the upgrade to 3.2.0* on
**Settings › Backups** (with the number of the version you upgraded to). HOPS
never deletes it, and it is [your way back to
2.2.1](#rolling-back-from-3x-to-221). If the backup or the upgrade fails,
nothing is changed and 2.2.1 still opens your data.

Afterwards, HOPS checks the status of the same tiles as 2.2.1 did, and no
others. What else is different is in the user guide's [Upgrading from HOPS
2](USER_GUIDE.md#upgrading-from-hops-2).

**Check these first,** then follow [the steps for your
computer](#1-find-your-hops).

- **Keep the same data folder.** HOPS 2 used `../data` (relative to the
  folder it was started from) when `--data` was not given; HOPS 3 uses a
  `data` folder next to the program. If your 2.x start command or service
  had no `--data`, add one that points at your existing data folder. (If you
  forget and HOPS 3 finds your HOPS 2 database at `../data`, it won't start
  empty and creates nothing: a browser shows only *HOPS isn't available right
  now*, and HOPS's log names the `--data` to use. See [Logs](#logs) for where
  the log is.)
- **Remove `--frontend`.** Releases before 2.2.0 needed
  `--frontend <folder>`. HOPS 3 doesn't have that option and won't start
  with it; remove it from your service file or start command.
- **Docker** needs nothing special: the volume and its path are the same.
  Pull the new image and start it.

#### Upgrading from v2 with install.sh

install.sh refuses to touch a `hops.service` it did not write. A 2.x install
set up with `scripts/install-service.sh`, or with a hand-written unit, is
stopped with an error that names that unit, and nothing is changed.

Upgrade such an install **in place** first: stop it, replace its program
with the 3.x one (with the checks above), and start it again. HOPS 3
converts the data on its first start, after taking the backup.

To move it to the install.sh layout afterwards (optional):

1. Stop and remove the old service:
   `sudo systemctl disable --now hops && sudo rm /etc/systemd/system/hops.service && sudo systemctl daemon-reload`
2. Create the service user:
   `sudo useradd --system --user-group --home-dir /var/lib/hops --no-create-home --shell /usr/sbin/nologin hops`
3. Copy the data, then hand it to that user (`<old-data>` is the old
   `--data` folder):
   `sudo mkdir -p /var/lib/hops && sudo cp -a <old-data>/. /var/lib/hops/ && sudo chown -R hops:hops /var/lib/hops && sudo chmod 0750 /var/lib/hops`
4. Run install.sh. It refuses, with a `chown` hint, if any file under
   `/var/lib/hops` is not owned by `hops`.

#### Rolling back from 3.x to 2.2.1

HOPS 2 can't open data that HOPS 3 has updated, so put your old data back as well
as the old program.

**If you copied the whole data folder before you upgraded,** stop HOPS, put that
copy and the 2.2.1 program back, and start it. Everything is as it was.

Otherwise, use the backup HOPS took before the upgrade. It brings back your
dashboards and settings, but if the upgrade was to 3.2.0 or later, not the icons
and backgrounds you added: add them again in 2.2.1.

The backup is in the `backups` folder of HOPS's data folder:

- made by 3.2.0 or later: `hops-backup-<date>_pre-upgrade-to-<version>.db.gz`,
  which has to be unpacked;
- made by 3.0.0, 3.0.1 or 3.1.0: `hops-backup-<date>_pre-v3-migration.db`, used as it is.

To go back:

1. Stop HOPS.
2. If the backup ends in `.db.gz`, unpack it with the 3.x program still in
   place, as in step 2 of [Rolling back from 3.2.0 to
   3.1.0](#rolling-back-from-320-to-310), which has the command for each system.
   (With Docker, follow [Going back with Docker](#going-back-with-docker) for
   all of these steps, and put the image you used before in
   `docker-compose.yml`.)
3. In the data folder, move `hops.db` aside, along with `hops.db-wal` and
   `hops.db-shm` if they are there.
4. Move the unpacked file from `backups` into the data folder, and rename it
   `hops.db`. For a backup made by 3.0.0, 3.0.1 or 3.1.0, copy the `.db` file there as
   `hops.db` instead.
5. Give the copy an admin password: a copy made by 3.2.0 or later holds
   none, and neither does a 3.0.0, 3.0.1 or 3.1.0 copy once 3.2.0 has started on your
   data. Still with the 3.x program, run it with `reset-password` (the commands
   are in the User Guide's [Password and
   sessions](USER_GUIDE.md#password-and-sessions)), and note the user name
   and temporary password it prints. It changes nothing else: the copy
   stays as 2.2.1 left it.
6. Put the v2.2.1 program in place of the 3.x one, start it, and sign in
   with them; HOPS asks you to choose a new password.

Changes made under 3.x are not carried back. Don't restore this backup from
the 3.x Backups page: 3.x would simply convert it again on its next start.

---

## Backup & restore

> HOPS's database is HOPS's own. Don't change it with other tools (such as DB Browser for SQLite or the sqlite3 command): it can break your setup in ways HOPS can't always repair.

To keep a copy of your data, use HOPS's own backups (below) or a copy of the
whole data folder made while HOPS is stopped ([Manual backup](#manual-backup)).
To put one back, restore it on **Settings › Backups**, or by hand as
[Database problems](#database-problems) shows when HOPS can't start.

### Automatic backups

HOPS makes a backup by itself:

- when it starts (but not after **Restart HOPS**, which changes nothing);
- before every save;
- before a restore or a factory reset;
- before an upgrade changes anything.

Backups are in the `backups/` folder of the data folder. They are compressed,
so their names end in `.db.gz` (those made by 3.1.0 and older end in `.db`). A
backup never holds the admin password. HOPS checks each one as soon as it is
made, and **Check database** (**Settings › Database**) checks them all.

**If a backup fails,** Settings shows a warning, with the time and the reason,
until one succeeds. A save still goes ahead. An upgrade, a restore and a factory
reset don't: nothing is changed. After a failed upgrade, HOPS also doesn't open
your dashboards until the cause is put right (see [HOPS isn't available right
now](#hops-isnt-available-right-now)).

**How many are kept:** set **Number of backups kept** in **Settings › Global
settings › Backups** (100, unless you change it; from 3 to 1,000). HOPS keeps
that many of the newest, plus every backup that is pinned. It deletes the others
after each backup and once a day. **Clean up now** on the Backups page does it
at once, and shows you what it would delete first. HOPS never deletes a damaged
backup by itself, and doesn't count it.

**Pinned backups** are never deleted automatically and don't count towards the
number. These start pinned: the ones you create or add from a file, and the
safety backups HOPS makes before an upgrade, a restore or a factory reset. The
pin on the right of each row pins or unpins a backup.

**After an upgrade from 3.0.0, 3.0.1 or 3.1.0,** which had 3 backup settings, the number is
what your old HOPS kept, and the upgrade's report says what it is. The first
clean-up waits a day, so you have time to raise the number or pin backups. If
your old HOPS also kept backups by their age, that has gone, and the report says
so.

HOPS checks its database before every backup and never backs up a damaged
one; **Settings › Database** shows the last check and has **Check database**.

### The Backups page

On **Settings › Backups** you can:

- **Create backup** at any time.
- **Download** a backup: a `.zip` holding the database, the uploaded
  images it uses, and a manifest with each file's SHA-256. Keep a copy
  somewhere other than the HOPS machine.
- **Add a backup from a file**: a HOPS backup `.zip`, or a backup file from
  HOPS's `backups` folder (`.db.gz`, or an older plain `.db`; both accepted
  with a warning that they hold no pictures). It is checked and listed as
  *Added from a file* (`…_uploaded` in its file name), pinned; it is not restored until you click the circular-arrow button
  (**Restore**) on its row. Any password
  inside it is dropped.
- **Restore** a backup. The Restore dialog asks for a new admin password
  (twice): a backup never holds one, so the restored HOPS takes it. HOPS
  stays on the port it uses now, whatever port the backup was made on. HOPS
  takes a safety backup of the current data first, then restarts and
  applies the restore before it opens the database. Changes made in the few seconds before the restart are not
  included. If the restore can't be applied, HOPS keeps running on its
  current data and says so in a notice and on **Settings › Backups**, with
  why and what to do (**Settings › Logs** has the technical reason, until
  HOPS next restarts); the backup's unpacked copy (`hops.db.restore-failed`) is
  listed there as **Restore that failed kept from …**, with the down-arrow button (**Download**) and
  the bin button (**Delete**). A restore that is waiting for a restart can be undone with
  **Cancel the restore**.
- **Delete** backups you no longer need.

Images: when you delete an uploaded icon or background, HOPS keeps the file
as long as a backup still uses it, so restoring an older backup brings its
pictures back. **Clean up now** names those that go with the backups it
deletes.

**If HOPS is stopped partway through a restore,** the next start finishes the
restore or undoes it, and Settings says which. If HOPS can't tell which files are
safe to keep, it deletes nothing and doesn't open your dashboards: the browser
shows *HOPS isn't available right now*. Sign in there for the steps to put your
data back (see [HOPS isn't available right
now](#hops-isnt-available-right-now)).

### Manual backup

The simplest manual backup is a copy of the whole data folder, made while
HOPS is stopped (the database is written while HOPS runs):

```bash
sudo systemctl stop hops
sudo cp -a /var/lib/hops /var/lib/hops-backup-$(date +%Y%m%d)
sudo systemctl start hops
```

(For install.sh and Proxmox installs the data folder is `/var/lib/hops`;
otherwise use your `--data` folder.) Without stopping HOPS, use **Download**
on the Backups page instead.

To restore a whole-folder copy, stop HOPS, put the copied folder back in
place of the data folder, and start HOPS.

### Export and import

An export is a single JSON file holding one or all dashboards, with your
uploaded icons and backgrounds inside it, so it can be imported into another
HOPS. Use it to move dashboards between servers or share a setup. It is not
a backup: it holds dashboards only, not settings or your password.

Export one dashboard with the **Export** button next to it in **Settings ›
Dashboards**, or while editing with **Export dashboards** in the top bar
(which offers **Export all** and **Export one dashboard**). **Import** on the
same page
reads HOPS exports and Homer, Dashy and Heimdall files; see
[Import](USER_GUIDE.md#import) in the User Guide.

---

## Uninstalling

Copy anything you want to keep first (a backup **Download**, an export, or
the data folder).

**install.sh** (and inside a Proxmox container):

```bash
sudo systemctl disable --now hops
sudo rm -f /etc/systemd/system/hops.service /etc/systemd/system/hops.service.prev
sudo rm -rf /etc/systemd/system/hops.service.d   # your drop-ins, if any
sudo systemctl daemon-reload
sudo rm -rf /opt/hops
sudo rm -rf /var/lib/hops                         # your data: skip this to keep it
sudo userdel hops
```

**Proxmox container:** on the host, `pct stop <ID>` and then
`pct destroy <ID> --purge`. This deletes the container and everything in it.

**Docker:** `docker compose down` stops and removes the container. The
`hops-data` volume, with your data, is kept; `docker compose down -v` deletes
it too.

**Binary download:** stop HOPS and delete the program and its data folder.
On Windows with NSSM, first open PowerShell as administrator and run
`C:\hops\nssm.exe stop HOPS`, then `C:\hops\nssm.exe remove HOPS confirm`. If you
added the firewall rule, run `Remove-NetFirewallRule -DisplayName "HOPS"`.
As a Mac service, run these in Terminal instead:

```bash
sudo launchctl bootout system/lan.hops
sudo rm /Library/LaunchDaemons/lan.hops.plist
sudo rm -rf /usr/local/hops
```

The last line deletes your data as well as the program: to keep the data, copy
`/usr/local/hops/data` somewhere else first.

---

## Troubleshooting

### HOPS won't start

- Read its startup log (the terminal, `journalctl -u hops`, or
  `docker compose logs`). HOPS says why it stopped.
- Check the data folder exists and is writable by the user HOPS runs as.
- Check the port isn't already in use: `ss -tlnp | grep 8080` (or
  `lsof -i :8080`).
- `flag provided but not defined`: the start command has an option HOPS
  doesn't know, often an old `--frontend`. See
  [Command-line options](#command-line-options).

### HOPS starts but my dashboards are missing

HOPS is probably looking at a different data folder. The startup log line
`server starting ... data_dir=...` shows which one. Start it with `--data`
pointing at your real data folder. If you upgraded from HOPS 2 without
`--data` and HOPS finds your old database at `../data`, it doesn't start
empty: see the next section.

### HOPS isn't available right now

HOPS shows this page when it can't open your dashboards safely: an upgrade
failed or was refused, a restore was cut off partway, or HOPS found no
database where it looked. Your data is still there: HOPS deleted nothing.
Visitors see only this page. The reason is for you, the admin:

- **The page has a password box.** Type the HOPS password you had before. The
  page is then titled **HOPS can't start safely**, and says what happened and,
  under **To recover**, what to do, step by step.
- **The page has a Sign in button** (on a tablet or computer; not on a phone).
  Click it and sign in. HOPS then says **HOPS couldn't update your saved
  dashboards to this version**, with why and what to do. **Settings ›
  Backups** still opens.
- **The page says only *If you run this HOPS, its log says why.*** HOPS found no
  database, so it has no password to check. Look in HOPS's log (see
  [Logs](#logs)) for the line with *refusing to start*: it says why and what
  to do.

What it usually is:

- **The backup before an upgrade couldn't be made.** Nothing was converted.
  The cause is often a full disk, or HOPS not being allowed to write to the
  `backups` folder of its data folder. Put that right, then start HOPS again.
- **The upgrade itself failed.** Nothing was changed. Put the HOPS you had
  before back and start it: it opens your data as before. Then
  [report the problem](https://github.com/weaversgrainthorpe/HOPS/issues) with
  the lines from HOPS's log.
- **This data was last used by a newer HOPS.** Start the newer HOPS again.
- **HOPS 2 was started without `--data`.** HOPS 3 looks in a `data` folder next
  to its program and found none, but found HOPS 2's at `../data`. The log line
  names the `--data` to start HOPS with; for a service, add it to the command
  line in the service file.
- **A restore was cut off partway.** Follow the steps under **To recover**.

### Can't reach the web interface

- Check the port: HOPS logs it on startup (`addr=[::]:8080`: the number at the
  end).
- Check firewall rules, for example `sudo ufw allow 8080` with UFW.
- With Docker, check the port mapping in `docker-compose.yml`.
- If **Settings › Global settings › Server › Listen on** is **This computer
  only**, or HOPS was started with `--host 127.0.0.1`, it only answers on
  that machine.
- If the saved port couldn't be used when HOPS started, HOPS went back to
  the last port that worked and says so at the top of Global settings; its
  log says `could not listen on the saved address`.

### Database problems

Restore a backup from **Settings › Backups**. If HOPS can't start at all,
put a backup back by hand. The examples are for the Linux install script
and Proxmox installs (program `/opt/hops/hops`, data folder `/var/lib/hops`,
run as the `hops` user); with your own setup, use your program, your
`--data` folder and the user HOPS runs as.

1. Stop HOPS: `sudo systemctl stop hops` (for other setups, see [Running
   as a system service](#running-as-a-system-service)).
2. Pick a backup in the data folder's `backups/` folder. One ending in
   `.db.gz` must be unpacked first, as the user HOPS runs as:
   `sudo -u hops /opt/hops/hops unpack-backup /var/lib/hops/backups/<its name>.db.gz`
   writes `unpacked-<its name>.db` beside it. A `.db` one, from 3.1.0 or
   older, is used as it is.
3. In the data folder, move `hops.db`, `hops.db-wal` and `hops.db-shm` (if
   present) aside.
4. Move the unpacked file into the data folder as `hops.db`
   (`sudo -u hops mv /var/lib/hops/backups/unpacked-<its name>.db /var/lib/hops/hops.db`),
   or copy a `.db` one, so the backup stays in the list
   (`sudo -u hops cp /var/lib/hops/backups/<its name>.db /var/lib/hops/hops.db`).
5. A backup holds no admin password (3.2.0 removes it from the `.db` ones
   older versions made when it upgrades your data), so give it one: run
   `sudo /opt/hops/hops reset-password` (see [Command-line
   options](#command-line-options)) and note the temporary password it
   prints. For a backup in an older version's form (a `.db` one, or one
   named `…_pre-upgrade-to-<version>.db.gz`) it prints a user name too, which
   only that older version asks for; HOPS upgrades the data when it starts,
   and the temporary password still works.
6. Start HOPS (`sudo systemctl start hops`) and sign in with the temporary
   password; HOPS asks you to choose a new one.

Backups the one you put back doesn't know about, the one you used among them,
aren't lost. They are still in the `backups` folder, and **Settings › Backups**
lists them by file name below the others. To use one, download it and add it
again (see [Settings › Backups](USER_GUIDE.md#settings--backups)): HOPS still
has the icons and backgrounds it uses. While one of those files is there, HOPS
doesn't let you delete leftover pictures, as they may be that backup's. So
once you have added the ones you want, delete each of those files, then the
leftover pictures.

With no `hops.db` at all, HOPS starts fresh with the Sample dashboard and
the password `admin`, so keep the files you moved aside until you're sure.

### Logs

**Settings › Logs** shows what HOPS has been doing since it last started,
with **Copy**, **Download text** and **Download JSON** for when you ask for
help. It keeps the lines only until HOPS next restarts, and it can't be
opened when HOPS can't start. HOPS's log is also kept outside HOPS, where
you started it:

- **Linux install script, Proxmox container, or your own systemd unit:**
  on the computer that runs HOPS (in the Proxmox container: `pct enter <ID>`
  on the host first), open a terminal and run
  `journalctl -u hops --since today` (with `sudo` in front if you aren't
  root).
- **Docker:** in the folder with your `docker-compose.yml`, run
  `docker compose logs hops`.
- **Windows (NSSM):** the file you named with `AppStdout` (for example
  `C:\hops\logs\hops.log`). Without it, Windows keeps no copy: set it as in
  [Windows (NSSM)](#windows-nssm) step 4, then restart the service.
- **macOS (launchd):** `/usr/local/hops/hops.log`, as in
  [macOS (launchd)](#macos-launchd).
- **Run by hand:** the terminal window HOPS runs in.

When you report a problem, include the lines from around the time it
happened.

---

## Security

HOPS has one admin password. Anyone who can reach HOPS can view every
dashboard; signing in is only needed to change things. So:

- **Use HTTPS** through a reverse proxy if HOPS is reachable from outside
  your home network, and set **Trusted proxy addresses**.
- **Limit who can reach it** with firewall rules, a VPN, or an
  authenticating reverse proxy if your dashboards show anything you
  consider private.
- **Keep off-site copies** of your backups.
- **Keep HOPS updated.** Fixes ship through
  [GitHub Releases](https://github.com/weaversgrainthorpe/HOPS/releases).

See [SECURITY.md](SECURITY.md) for the security model, supported versions
and how to report a vulnerability.
