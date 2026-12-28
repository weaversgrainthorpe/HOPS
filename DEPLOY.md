# HOPS Installation & Deployment Guide

**Version 3.2.0**

This is the guide to go to when you want to do something with HOPS itself:
upgrade it, back it up, start it with the computer, open it by a name, or move or
remove it. Each part starts at the beginning and gives you every command.

New to HOPS? The [README](README.md#2-install-it) takes you through installing it,
one step at a time. What you can do inside HOPS is in the [User
Guide](USER_GUIDE.md), and what is different in each version is in the
[Changelog](CHANGELOG.md).

## Find your way

| I want to... | Go to |
|--------------|-------|
| Install HOPS for the first time | [Install it](README.md#2-install-it) in the README |
| Choose where or how it is installed | [Installing: the details](#installing-the-details) |
| Start HOPS with the computer | [Running as a system service](#running-as-a-system-service) |
| Open HOPS by a name, or with HTTPS | [Reverse proxy](#reverse-proxy) |
| Move to a newer version, or back to an older one | [Upgrading](#upgrading) |
| Keep my dashboards safe, get them back, or move them | [Backup & restore](#backup--restore) |
| Take HOPS off a computer | [Uninstalling](#uninstalling) |
| Get in again: I've forgotten the password | [Forgotten password](#forgotten-password) |
| Fix something that isn't working | [Troubleshooting](#troubleshooting) |
| Keep other people out | [Security](#security) |

---

## Installing: the details

There are 5 ways to install HOPS. They all give you the same HOPS.

| Way | Good for |
|-----|----------|
| [Linux install script](#linux-install-script-installsh) | A Linux computer, virtual machine or Raspberry Pi. HOPS starts with the computer. |
| [Proxmox container](#proxmox-container-hops-proxmoxsh) | A Proxmox server. It makes a small container with HOPS in it. |
| [Binary download](#binary-download) | Windows, a Mac, or anything else. One file, nothing to install. |
| [Docker](#docker) | You already use Docker. |
| [Build from source](#build-from-source) | You want to change HOPS, or build it yourself. |

HOPS needs a **64-bit** operating system. The smallest computer it is built for is
a Raspberry Pi Zero 2 W with 64-bit Raspberry Pi OS. (The original Pi Zero and
Zero W can't run a 64-bit system.) It is tested on an Intel Mac with macOS 14. The
version for Macs with an Apple chip comes from the same code but hasn't been tried
yet: if you run it, please
[say how it went](https://github.com/weaversgrainthorpe/HOPS/issues).

### Linux install script (install.sh)

This one command installs HOPS on Linux, and upgrades a HOPS that is there already.
It is for Linux with systemd, such as Debian, Ubuntu or Raspberry Pi OS. Type it in a
terminal, in any folder.

On a computer, a virtual machine or a Raspberry Pi:

```bash
curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash
```

In a Proxmox container, where you are `root`:

```bash
curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | bash
```

It does this:

1. It looks for a HOPS on this computer, wherever that is and however it is started.
   If it finds 2 or more, it asks which one you mean.
2. It shows what it found and what it will do, and asks. Nothing changes until you type
   `y`.
3. It stops the old HOPS and copies its data. The old one is kept, so you can [go
   back](#go-back-linux).
4. It puts the new HOPS in, starts it, and checks that it opens.
5. If anything fails, or you press **Ctrl+C**, it puts the old HOPS back, starts it, and
   says why.

You then have:

| What | Where |
|------|-------|
| The program | `/opt/hops/hops` |
| Your data | `/var/lib/hops` |
| The service, which starts HOPS with the computer | `hops.service`, run by a user of its own, `hops` |

**Upgrading?** Follow [Steps for Linux](#steps-for-linux).

**To use another port,** change it in HOPS: **Settings › Global settings › Server ›
Port HOPS answers on**, then click **Restart HOPS** on that page.

#### What you'll see: a new install

This is an example. Before it changes anything:

```
No HOPS was found on this computer, so this installs a new one. If you do have one here,
answer n, start it, and run this command again.

This will:
  1. Put HOPS 3.2.0 in /opt/hops, and its data in /var/lib/hops
  2. Start HOPS, now and whenever this computer starts
  3. Check that it opens

Go ahead? [y/N]
```

Type `y` and press **Enter**. When it is done, it says *HOPS 3.2.0 is installed and running*,
and shows the address to open.

#### If something goes wrong

- **It couldn't install HOPS.** It says why, and what to do.
- **You closed the window, or lost the connection.** The work goes on to its end. Type the
  install command again: it says that it is still running, or that HOPS is installed.
- **The computer went off or restarted before the end.** Type the install command again: it
  puts things right.

All that it shows from the moment you answer `y` is also in the file
`/var/log/hops-install.log`.

#### Options

They go at the end of the command, after `bash -s --`. For example, this installs the
version you choose, and not the newest one.

**Change `<version>`** to the one you want, such as `3.2.0`:

```bash
curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash -s -- --version <version>
```

| Option | Meaning |
|--------|---------|
| `--yes` | Don't ask, go ahead. What it isn't sure about is still not done. |
| `--from <folder>` | The data folder of the HOPS to upgrade: the one with the file `hops.db` in it. |
| `--host <address>` | Have HOPS answer on this address only. Without it, it is as **Settings** in HOPS says. |
| `--port <number>` | Go ahead only if this is the port that HOPS answers on. It doesn't change the port. |
| `--version <version>` | Install this version, and not the newest one. It can't be older than 3.2.0. |
| `--url <address>` | Download from this folder on a web server, and not from GitHub. It must hold `SHA256SUMS` and the program for this computer, such as `hops-linux-amd64`. |
| `--help` | Show the help, and do nothing. |

**In a script of your own,** where nobody can answer, it goes ahead with a new install and
with an upgrade of the HOPS in `/opt/hops`. To move a HOPS from another place, it needs
`--yes`.

#### Changing the service

Don't edit `/etc/systemd/system/hops.service`: each install writes that file again. Put your
changes in a file of their own, which stays as it is. This opens it:

```bash
sudo systemctl edit hops
```

To let only programs on this computer reach HOPS, such as a reverse proxy, you
don't need to change the service: choose **This computer only** in **Settings › Global
settings › Server › Listen on**.

**Did you write the service of your old HOPS yourself?** The command turns it off and makes
its own, `hops`. If yours has lines that aren't carried over, it lists them before it asks.

#### What the script checks

- It needs root, systemd, `sha256sum`, and `curl` or `wget`. It refuses a 32-bit
  system.
- It checks the download against the release's `SHA256SUMS`, and refuses one that
  doesn't match. That proves the file arrived whole; HTTPS is what proves it came
  from GitHub. With `--url` and a plain `http://` address you don't have that proof,
  and the script says so.
- It installs HOPS 3.2.0 and newer, and never puts an older version over a newer one.

### Proxmox container (hops-proxmox.sh)

Run this in the **Proxmox VE host shell** as root (the node's **Shell** in
the Proxmox web UI, or SSH to the host). It refuses to run anywhere else.

```bash
curl -fsSLO https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-proxmox.sh
bash hops-proxmox.sh
```

It shows its settings and asks before it makes anything. To see what it would do and
change nothing, run `bash hops-proxmox.sh --dry-run`. To use the settings below without
being asked, run `bash hops-proxmox.sh --yes`.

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
| `--url <base>` | the latest GitHub release. It must hold HOPS 3.2.0 or newer |
| `--version <x.y.z>` | the newest one. It can't be older than 3.2.0 |
| `--ssh-key <file>` | none; a public key to allow root SSH into the container |
| `--yes` | off: it asks (menus, or y/N without whiptail). Needed when there is no terminal |
| `--dry-run` | off; prints every `pct`/`pveam`/`pvesm`/`pvesh` command instead |

- **No root password** is set in the container. Get a shell on the host with
  `pct enter <container_number>` (or SSH with `--ssh-key`).
  **Change `<container_number>`** to the ID the script printed, such as `105`.
- **If a step fails**, the script stops with the reason. A container it
  already created is left in place for you to inspect; the message gives you the
  command to go into it, and the one to remove it.
- Inside the container HOPS is an ordinary install.sh install: the program
  is `/opt/hops/hops`, the data `/var/lib/hops`.
- **Upgrading:** see [Steps for Linux](#steps-for-linux).
- HOPS starts on port 8080. To change it, use **Settings › Global settings ›
  Server › Port HOPS answers on**, then click **Restart HOPS** on that page.

### Binary download

HOPS is a single program with no runtime dependencies: no database server,
no runtime environment, nothing else to install.

#### 1. Download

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

From the command line, **change `<file_name>`** to yours from that list:

```bash
curl -LO https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/<file_name>
```

#### 2. Run

**Linux / macOS.** **Change `<file_name>`** to the file you downloaded, such as
`hops-linux-amd64`:

```bash
chmod +x <file_name>
mkdir -p data
./<file_name> --data ./data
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

HOPS runs until you close that window. To have it start with the computer, see
[Running as a system service](#running-as-a-system-service).

### Docker

Docker is entirely optional: the binary download above needs nothing
installed. It's here for people who already run a Docker / Compose stack.

#### 1. Get the compose file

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

#### 2. Start HOPS

```bash
docker compose up -d
```

#### 3. Open HOPS

Open **http://localhost:8080**, sign in with the password `admin`, and set a
new password when asked.

#### Customising the port

Change the port mapping in `docker-compose.yml`, not the port in Settings.

**Change `<port>`** to the port you want to open HOPS on, such as `3000`, and leave
`8080` as it is:

```yaml
ports:
  - "<port>:8080"
```

#### Data persistence

Your database, backups, uploaded backgrounds and icons are in the `hops-data`
volume, mounted at `/app/data`. It survives container restarts and image
updates.

Docker puts the name of the folder that holds `docker-compose.yml` in front
of the volume's name: from a folder called `hops`, `docker volume ls` shows
it as `hops_hops-data`.

**To copy all of it to a file, or put it back,** see [Copy the whole data
folder](#copy-the-whole-data-folder). **To upgrade,** see
[Upgrading](#upgrading).

#### Network Discovery on Docker — important

If you plan to use **Network Discovery** from inside a container, be aware
of a Docker networking limit that's beyond HOPS's control.

By default, Docker puts containers on a **bridge network** behind NAT.
Bridge networks **don't pass multicast traffic** to or from the host LAN.
So:

- **mDNS / Bonjour and UPnP / SSDP return nothing** when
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

Host mode shares the host's network stack: multicast works and IPs
match. On Docker Desktop (macOS / Windows) `network_mode: host` works
differently: Docker Desktop runs Docker in a VM, so "host" is the VM, not
your machine. The native binary is the cleaner option there.

On a default-bridge container Discovery isn't broken, just thinner. Most
homelab services (Pi-hole, Plex, the *arr apps, NAS pages) answer HTTP on a
known port and are still found. See the
[Network Discovery chapter in the User Guide](USER_GUIDE.md#network-discovery).

### Build from source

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

## The data folder

Everything HOPS keeps is in one folder: your dashboards, settings, icons,
backgrounds and backups.

| Installed with | Data folder |
|----------------|-------------|
| Linux install script, Proxmox container | `/var/lib/hops` |
| Docker | `/app/data` inside the container, kept in the `hops-data` volume |
| Binary download | `data`, beside the program, unless you started it with another `--data` |

**Not sure?** Sign in and click **ⓘ** (About HOPS) in the top bar: it shows the
data folder of the HOPS you are using.

```
data/
├── hops.db          # your dashboards and settings (with hops.db-wal and hops.db-shm while HOPS runs)
├── pictures/        # the icons and backgrounds you added, each kept once
├── backups/         # automatic and manual backups
├── reports/         # what each upgrade and restore did
├── .last-port       # the port HOPS last used
└── .last-listen     # whether HOPS last answered every network connection or this computer only
```

Leave the files in it to HOPS. To take your icons and backgrounds to another HOPS,
use [an export or a backup](#backup--restore): the files in `pictures/` are named
with codes, not the names you gave them.

**Choosing another folder.** Start HOPS with `--data` and the folder. It can be on a
network share (`\\server\share\…`); on some shares HOPS is slower, and a notice in
Settings says so. On Windows, don't end a path in quotes with a backslash: type
`--data "C:\HOPS Data"`, not `--data "C:\HOPS Data\"`.

---

## Running as a system service

A service starts HOPS with the computer, before anyone signs in, and starts it again
if it stops. The Linux install script, the Proxmox container and Docker already do
this. On Windows and a Mac, you set it up once.

### Linux (systemd)

The [Linux install script](#linux-install-script-installsh) makes the service for
you.

**Do you start HOPS yourself now, in a terminal window?** Follow [Steps for
Linux](#steps-for-linux) while it is running: the command makes a service of it, with your
dashboards.

If you write your own instead, give it an explicit `--data` and
`Restart=on-failure` or `Restart=always`. HOPS needs that to come back after you
restore a backup.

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

These steps use the folder `C:\hops`, so the commands work as they are. Put HOPS there
first:

- **You have been running HOPS in a window?** Close that window, or the service can't start.
  Then copy its folder, with your dashboards, to `C:\hops`. Click **Start**, type
  `powershell` and press **Enter**.

  **Change `<hops_folder>`** to the folder HOPS is in now. If you followed the README, it is
  `C:\Users\` and your user name, then `\hops`:

  ```powershell
  Copy-Item "<hops_folder>" C:\hops -Recurse
  ```

- **New to HOPS?** This makes the folder and downloads HOPS into it:

  ```powershell
  mkdir C:\hops\data
  curl.exe -fL -o C:\hops\hops-windows-amd64.exe https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-windows-amd64.exe
  ```

If `C:\hops` already exists, use the first only after you have renamed the old one:
otherwise the copy goes inside it.

> If a path in quotes has spaces, leave off the last backslash:
> `--data "C:\hops test\data"`, not `--data "C:\hops test\data\"`. Pressing Tab in
> PowerShell often adds one, and HOPS then can't start.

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
For other computers to reach it, let HOPS's port through Windows Firewall.

**Change `<port>`** to HOPS's port: `8080`, unless you chose another:

```powershell
New-NetFirewallRule -DisplayName "HOPS" -Direction Inbound -Protocol TCP -LocalPort <port> -Action Allow -Profile Private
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

1. Make HOPS's folder and download the program into it. To see which chip your Mac
   has, open the Apple menu › **About This Mac**: it says **Chip Apple…** or
   **Processor … Intel**.

   **Change `<chip>`** to `arm64` for an Apple chip, or `amd64` for Intel:

   ```bash
   sudo mkdir -p /usr/local/hops/data
   sudo curl -fL -o /usr/local/hops/hops https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-darwin-<chip>
   ```

2. Let HOPS run as your account, and keep its folder to that account:

   ```bash
   sudo chown -R "$(whoami)" /usr/local/hops
   chmod 700 /usr/local/hops
   chmod +x /usr/local/hops/hops
   ```

   **Have you been running HOPS in a window?** Stop it first (**Control+C** in that window),
   or the service can't start. Then copy the dashboards you made.

   **Change `<hops_folder>`** to the folder HOPS was in. If you followed the README, it is
   `~/hops`:

   ```bash
   cp -a <hops_folder>/data/. /usr/local/hops/data/
   ```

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

## Runtime configuration

There is no settings file. Everything is set in HOPS: sign in, click the **gear**
in the top bar, then **Global settings**. The port, the network connections HOPS
answers, sign-in limits, upload sizes and how much it logs are all there. Each
setting says what it does, and the few that need a restart say so. The User Guide's
[Global settings](USER_GUIDE.md#global-settings) explains each one.

---

## Reverse proxy

You need this chapter if you want to open HOPS by a name such as
`hops.example.lan`, with HTTPS, or from outside your home. If you open it by its
address, such as `http://192.168.1.10:8080`, you don't.

A reverse proxy is a program that answers for HOPS and passes everything on to it.
HOPS doesn't do HTTPS by itself: the proxy does. It takes 3 steps.

### Step 1: Set up the proxy

Use the example for yours: [Caddy](#caddy), [nginx](#nginx) or
[Traefik](#traefik). In Nginx Proxy Manager, add a proxy host for the name, with
HOPS's address and port. In each:

- **HOPS's port** is 8080, unless you changed it.
- **HOPS's address** is `127.0.0.1` if the proxy runs on the same computer (not
  `localhost`, which can lead HOPS to distrust it). If the proxy is on another
  computer, or in a container of its own, use the address of the computer HOPS
  runs on.
- **Make the name lead to the proxy.** In your router's local DNS settings, or Pi-hole's if
  you use it, add the name with the address of the computer the proxy runs on. Until you do,
  the browser says it can't find the site.
- **Give HOPS a name of its own.** It can't be a folder under another name, such as
  `example.lan/hops/`.

### Step 2: Tell HOPS the name

Open HOPS by the new name. You see a page titled **HOPS didn't open**, because HOPS
only opens by names it knows. Check that the name it shows large is yours, type your
HOPS password and click **Add *name* and open HOPS**. You do this once. More in [The
name you open HOPS by](#the-name-you-open-hops-by).

### Step 3: Tell HOPS to trust the proxy

1. Go to **Settings › Global settings › Sign-in & security › Trusted proxy
   addresses** and add the proxy's address: `127.0.0.1/32` if it runs on the same
   computer, or its own, such as `192.168.1.5/32`. If the proxy or HOPS runs in Docker,
   add `172.16.0.0/12` instead: the addresses Docker normally gives out.
2. Click **Restart HOPS** on that page.

HOPS then knows who is really connecting, and that you use HTTPS. Until you do this,
it treats everyone who comes through the proxy as one person, so one of them typing
a wrong password too often blocks the others for a minute.

**Want HOPS to answer only through the proxy?** If both are on the same computer,
open HOPS through the proxy, choose **This computer only** in **Settings › Global
settings › Server › Listen on**, and click **Restart HOPS**. Don't do this if the
proxy runs in a Docker container: it usually can't reach HOPS that way.

### The name you open HOPS by

HOPS opens only by names it knows. This stops a website you visit from using your
browser to reach HOPS.

**It always knows:**

- any IP address, such as `http://192.168.1.10:8080`;
- `localhost`;
- the name of the computer it runs on, with or without `.local` (in Docker, not the
  name of the computer Docker runs on);
- the name in **Address computers use for HOPS** on **Settings › HOPS helpers**.

**To add any other name,** open HOPS by it and use the page titled **HOPS didn't
open**, as in [step 2](#step-2-tell-hops-the-name). Or add it in **Settings › Global
settings › Sign-in & security › Other names for HOPS**: type the name alone (no
`https://`, no port), click **Add**, then **Save**. It works at once. To add every
name in a domain, type `*.example.lan`.

A new HOPS that still has its first password can't add a name on that page. Open it
by its address first, sign in, and choose your own password.

### SSH script tiles behind a proxy

These work as they are with the examples below. If your proxy asks for a password of
its own before it lets anyone reach HOPS, your other computers' HOPS helpers can't get
past it: set **Address computers use for HOPS** on **Settings › HOPS helpers** to an
address that reaches HOPS directly. See [SSH script
tiles](USER_GUIDE.md#ssh-script-tiles).

### Caddy

**Change `<hops_name>`** to the name you want to open HOPS by, such as
`hops.example.lan`. **Change `<hops_address>`** to HOPS's address from [step
1](#step-1-set-up-the-proxy), such as `127.0.0.1`:

```
<hops_name> {
    tls internal
    reverse_proxy <hops_address>:8080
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

**Change `<hops_name>`** to the name you want to open HOPS by, such as
`hops.example.lan`. **Change `<hops_address>`** to HOPS's address from [step
1](#step-1-set-up-the-proxy), such as `127.0.0.1`:

```nginx
server {
    listen 80;
    server_name <hops_name>;
    client_max_body_size 0;

    location / {
        proxy_pass http://<hops_address>:8080;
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

Add labels to your `docker-compose.yml`.

**Change `<hops_name>`** to the name you want to open HOPS by, such as
`hops.example.lan`:

```yaml
services:
  hops:
    # ... existing config ...
    labels:
      - "traefik.enable=true"
      - "traefik.http.routers.hops.rule=Host(`<hops_name>`)"
      - "traefik.http.services.hops.loadbalancer.server.port=8080"
```

### HTTPS

Use HTTPS for anything people can reach from outside your home. The proxy provides
it: Caddy does by itself, and nginx and Traefik need a certificate set up.

**It also gives you the offline copy.** Browsers then keep a copy of your dashboards
and show it, with a warning, when HOPS can't be reached. They only do this on
`https://` addresses and `localhost`. A browser that is signed in keeps no copy, so
nothing private is stored. **About HOPS** says whether this browser has one.

---

## Upgrading

These steps take you from the HOPS you have now to the new one. On Linux, one command
does it all. With Docker, on Windows and on a Mac, you have every command you need: find
HOPS, stop it, copy your data, put the new version in and start it again.

- **Do I need to back anything up?** No, that is part of it: HOPS's whole data folder is
  copied first, by the command on Linux and by the steps elsewhere, so you can go back to
  exactly what you had. HOPS makes a backup of its own as well.
- **Do I need to stop anything?** Only HOPS. On Linux the command does it; elsewhere the
  steps say when. Leave everything else running. Nobody can open HOPS for the few minutes
  it takes.
- **Will I lose anything?** No. Your dashboards, settings, icons, backgrounds and
  password stay. There is nothing to export or import.

Coming from HOPS 2? On Linux, follow the same steps. Elsewhere, read [Upgrading from
2.x](#upgrading-from-2x) first.

### 1. Find your HOPS

**On Linux,** there is nothing to find: the command does that. Go to [Steps for
Linux](#steps-for-linux).

**With Docker, on Windows or on a Mac,** open HOPS in your browser, sign in, and click
**ⓘ** (About HOPS) in the top bar. It shows the version you have and your **Data folder**.
Write the folder down: you need it below. It also tells you which steps to follow:

| Where HOPS is, or its Data folder | Follow |
|-------------|--------|
| Linux without Docker: a computer, a virtual machine, a Raspberry Pi or a Proxmox container, however HOPS was installed | [Steps for Linux](#steps-for-linux) |
| `/app/data` | [Steps for Docker](#steps-for-docker) |
| Starts with a letter, such as `C:\Users\sam\hops\data` | Steps for Windows, [when you start HOPS yourself](#steps-for-windows-when-you-start-hops-yourself) or [when it is a service](#steps-for-windows-when-hops-is-a-service) |
| On a Mac, such as `/Users/sam/hops/data` | Steps for a Mac, [when you start HOPS yourself](#steps-for-a-mac-when-you-start-hops-yourself) or [when it is a service](#steps-for-a-mac-when-hops-is-a-service) |

**HOPS runs in a virtual machine,** on Proxmox or anything else? Follow the steps for
the system inside it, as if it were a computer of its own.

**On Linux, and not sure whether HOPS is in Docker?** Follow [Steps for
Linux](#steps-for-linux). If it is in Docker, the command says so and changes nothing.

**On Windows or a Mac, with no Data folder line (HOPS 2), or HOPS doesn't open?** Search for
its database, `hops.db`, on the computer HOPS runs on. It can take a few minutes. The folder
it finds the file in is your data folder.

- Mac, in Terminal: `sudo find / -name hops.db 2>/dev/null`
- Windows, in PowerShell:
  `Get-ChildItem C:\ -Filter hops.db -Recurse -ErrorAction SilentlyContinue | Select-Object FullName`

### 2. Put the new version in

**Follow only the steps the table sent you to,** and skip the others. Each set has a
heading that begins **Steps for**, and ends at **Next**.

**Anything in `<angle brackets>` is for you to change,** brackets included. The line
above each command says what to put there. If a command has none, use it as it is.

---

### Steps for Linux

These are for every HOPS on Linux that isn't in Docker, HOPS 2 included.

1. **Connect.** Open a terminal on the computer HOPS runs on, or connect to it with SSH. If
   you start HOPS yourself, leave it running.

   **Is HOPS in a Proxmox container** (not a virtual machine)? In the Proxmox web page, find
   the container on the left: its number is in front of its name. Then click your server's
   name, then **Shell**, and go into the container.

   **Change `<container_number>`** to its number, such as `105`:

   ```bash
   pct enter <container_number>
   ```

   If it says a configuration file *does not exist*, that number is not a container:
   HOPS is probably in a virtual machine.
2. **Type the install command.**

   On a computer, a virtual machine or a Raspberry Pi. If it asks for a password, type your
   Linux one; nothing shows as you type it:

   ```bash
   curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash
   ```

   In a Proxmox container:

   ```bash
   curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | bash
   ```

3. **Read what it found, and answer.** Nothing has changed yet. If it is right, type `y` and
   press **Enter**. If it isn't, press only **Enter**: then nothing is changed.

   Here is an example of a HOPS that is upgraded where it is:

   ```
   Found HOPS 3.1.0 in /opt/hops
     It runs as the service hops, and its data is in /var/lib/hops

   This will:
     1. Stop HOPS. Your dashboards can't be opened until step 5 is done.
     2. Copy your data to /var/lib/hops.previous (24 MB)
     3. Put HOPS 3.2.0 in /opt/hops
     4. Start HOPS, now and whenever this computer starts
     5. Check that it opens
   The HOPS you have now is kept, with that copy of its data, so you can go back. If one is
   kept from an earlier upgrade, it is deleted once the new one works.

   Go ahead? [y/N]
   ```

   And one of a HOPS in another folder, which is moved to `/opt/hops`:

   ```
   Found HOPS 3.1.0 in /home/sam/HOPS/backend
     It runs as the service hops, and its data is in /home/sam/HOPS/data

   This will:
     1. Stop HOPS. Your dashboards can't be opened until step 5 is done.
     2. Copy your data to /var/lib/hops (2 MB)
     3. Put HOPS 3.2.0 in /opt/hops
     4. Start HOPS, now and whenever this computer starts
     5. Check that it opens
   Your old HOPS and its data stay where they are, so you can go back.

   Go ahead? [y/N]
   ```

   If something is in the way that you have to do yourself, it changes nothing and shows you
   what to type. If it says that this computer doesn't use systemd, nothing is changed either:
   follow [Steps for Linux without systemd](#steps-for-linux-without-systemd).
4. **Wait for the end.** It can take less than a minute, or a few minutes on a small computer or
   with a lot of data. It is done when it says:

   ```
   HOPS 3.2.0 is installed and running, with all your data.
   ```

   Below that is the address to open, and where your old HOPS is kept.
5. **In a Proxmox container,** type `exit` to leave it.

**If it couldn't install HOPS 3.2.0,** it puts your old HOPS back, with all your data. It says
why, and what to do. All that it showed from your answer on is also in the file
`/var/log/hops-install.log`.

**If you closed the window or lost the connection,** the work goes on to its end. Do steps 1
and 2 again: it says that it is still running, or that HOPS 3.2.0 is installed.

**If the computer went off or restarted before the end,** do steps 1 to 3 again: it puts things
right.

**What it keeps of your old HOPS:**

| Your HOPS was | What is kept |
|---------------|--------------|
| Upgraded where it was | The old program in `/opt/hops/previous`, and a copy of your data from just before the upgrade in `/var/lib/hops.previous`. The next upgrade replaces both. |
| Moved | The old HOPS and its data, where they were. It is turned off. If its program was `/opt/hops/hops`, that is now in `/opt/hops/previous`. |

From now on, use this command to upgrade. If HOPS was moved, a new program that you put in the
old folder does nothing.

Next: [What you'll see](#what-youll-see).

---

### Steps for Linux without systemd

Follow these only if the install command said that this computer doesn't use systemd. They are
for a HOPS that you start yourself. Sign in as the user you start it with.

1. **Write down 3 things.** Open HOPS in your browser, sign in, and click **ⓘ** (About HOPS) in
   the top bar: it shows the version you have and your **Data folder**. (HOPS 2 doesn't show the
   folder: it is the one with the file `hops.db` in it.) The third is your HOPS program: what
   you type to start HOPS, with its folder in front, such as `/home/sam/hops/hops-linux-amd64`.
2. **Download the new version.** The last command shows its version.

   **Change `<chip>`** to `amd64` for an Intel or AMD computer, or `arm64` for a
   Raspberry Pi or another ARM one:

   ```bash
   cd ~
   curl -fL -o hops-new https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-linux-<chip>
   chmod +x hops-new
   ./hops-new --version
   ```

   **If you see an error, stop here:** your HOPS hasn't changed.
3. **Stop HOPS:** press **Ctrl+C** in its window.
4. **Copy your data and the old program, and put the new program in.**

   **Change `<data_folder>`** to your Data folder, such as `/home/sam/hops/data`, with no `/` at
   the end. **Change `<program>`** to your HOPS program, such as
   `/home/sam/hops/hops-linux-amd64`. **Change `<old_version>`** to the version you have now,
   such as `3.1.0`:

   ```bash
   mkdir <data_folder>-<old_version> &&
   cp -a <data_folder>/. <data_folder>-<old_version>/ &&
   cp -a <program> <program>-<old_version> &&
   mv ~/hops-new <program>
   ```

   **If you see an error, don't go on:** start HOPS again the way you always do. It hasn't
   changed. If it says `File exists`, a copy with that name is there from an earlier try: use
   another name in place of `<old_version>`, such as `3.1.0-b`.
5. **Start HOPS** the way you always do.

Next: [What you'll see](#what-youll-see).

---

### Steps for Docker

1. **Find HOPS's folder.** Open a terminal on the computer Docker runs on:

   ```bash
   docker compose ls -a
   ```

   On HOPS's line, **CONFIG FILES** shows its `docker-compose.yml` with its folder, such
   as `/home/sam/hops/docker-compose.yml`.
2. **Go to that folder.** The other steps only work there.

   **Change `<compose_folder>`** to the folder the file is in, such as
   `/home/sam/hops`:

   ```bash
   cd <compose_folder>
   ```

3. **Back up.** This stops HOPS, and copies its data into a file in that folder.

   **Change `<old_version>`** to the version you have now, such as `3.1.0`:

   ```bash
   docker compose stop
   docker run --rm --volumes-from hops -v "${PWD}:/backup" alpine sh -c "test ! -e /backup/hops-<old_version>.tar.gz && tar czvf /backup/hops-<old_version>.tar.gz -C /app/data ."
   ```

   It lists what it copies: check that `./hops.db` is there. **If you see an error,**
   don't go on: start HOPS again with `docker compose start`. If it lists nothing, a copy
   with that name is there from an earlier try: use another name in place of
   `<old_version>`, such as `3.1.0-b`.
4. **See which version Docker is set to get:**

   ```bash
   docker compose config --images
   ```

   If HOPS's line ends in `:latest`, there is nothing to change. If it ends in a
   version, such as `:3.1.0`, you chose that one yourself: put the new version in
   its place, on the `image:` line of `docker-compose.yml`.
5. **Upgrade.** Get the new version and start it:

   ```bash
   docker compose pull
   docker compose up -d
   ```

Next: [What you'll see](#what-youll-see).

---

### Steps for Windows, when you start HOPS yourself

These are for a HOPS that runs in a PowerShell window. If it starts with Windows and has
no window of its own, follow [Steps for Windows, when HOPS is a
service](#steps-for-windows-when-hops-is-a-service).

1. **Open PowerShell.** Click **Start**, type `powershell` and press **Enter**.
2. **Go to HOPS's folder.**

   **Change `<hops_folder>`** to the folder your Data folder is in. For
   `C:\Users\sam\hops\data`, it is `C:\Users\sam\hops`:

   ```powershell
   cd "<hops_folder>"
   dir
   ```

   You should see `data` and `hops-windows-amd64.exe`. If yours have other names, use
   those in the steps below.
3. **Download the new version** beside the old one. The last command shows its version.

   ```powershell
   curl.exe -fL -o hops-new.exe https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-windows-amd64.exe
   .\hops-new.exe --version
   ```

   **If you see an error, stop here:** your HOPS hasn't changed.
4. **Stop HOPS:** close the window it runs in.
5. **Back up.** Copy HOPS's data.

   **Change `<old_version>`** to the version you have now, such as `3.1.0`. If
   the list in step 2 already has a `data-` folder with that version, from an earlier try,
   use another name, such as `3.1.0-b`:

   ```powershell
   Copy-Item data "data-<old_version>" -Recurse
   ```

   **If you see red text, don't go on:** start HOPS again the way you always do. It hasn't
   changed.
6. **Upgrade.** Keep the old program under another name, put the new one in its place, and
   start it.

   **Change `<old_version>`** as in step 5:

   ```powershell
   Rename-Item hops-windows-amd64.exe "hops-<old_version>.exe"
   Rename-Item hops-new.exe hops-windows-amd64.exe
   .\hops-windows-amd64.exe --data .\data
   ```

Next: [What you'll see](#what-youll-see).

---

### Steps for Windows, when HOPS is a service

These are for a HOPS that starts with Windows and has no window of its own.

1. **Open PowerShell as administrator.** Click **Start**, type `powershell`, click **Run
   as administrator**, then **Yes**.
2. **Go to HOPS's folder.**

   **Change `<hops_folder>`** to the folder your Data folder is in. For
   `C:\hops\data`, it is `C:\hops`:

   ```powershell
   cd "<hops_folder>"
   dir
   ```

   You should see `data`, `hops-windows-amd64.exe` and `nssm.exe`. If `nssm.exe` isn't
   there, this shows where it is. Copy it into this folder before you go on:

   ```powershell
   (Get-CimInstance Win32_Service -Filter "Name='HOPS'").PathName
   ```

3. **Download the new version** beside the old one. The last command shows its version.

   ```powershell
   curl.exe -fL -o hops-new.exe https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-windows-amd64.exe
   .\hops-new.exe --version
   ```

   **If you see an error, stop here:** your HOPS hasn't changed.
4. **Stop HOPS:**

   ```powershell
   .\nssm.exe stop HOPS
   ```

5. **Back up.** Copy HOPS's data.

   **Change `<old_version>`** to the version you have now, such as `3.1.0`. If
   the list in step 2 already has a `data-` folder with that version, from an earlier try,
   use another name, such as `3.1.0-b`:

   ```powershell
   Copy-Item data "data-<old_version>" -Recurse
   ```

   **If you see red text, don't go on:** start HOPS again with `.\nssm.exe start HOPS`. It
   hasn't changed.
6. **Upgrade.** Keep the old program under another name, put the new one in its place, and
   start it.

   **Change `<old_version>`** as in step 5:

   ```powershell
   Rename-Item hops-windows-amd64.exe "hops-<old_version>.exe"
   Rename-Item hops-new.exe hops-windows-amd64.exe
   .\nssm.exe start HOPS
   ```

Next: [What you'll see](#what-youll-see).

---

### Steps for a Mac, when you start HOPS yourself

These are for a HOPS that runs in a Terminal window. If it starts with the Mac, follow
[Steps for a Mac, when HOPS is a service](#steps-for-a-mac-when-hops-is-a-service).

To see which chip your Mac has, open the Apple menu › **About This Mac**: it says
**Chip Apple…** or **Processor … Intel**.

1. **Open Terminal.** Press **Cmd+Space**, type `terminal` and press **Return**.
2. **Go to HOPS's folder.**

   **Change `<hops_folder>`** to the folder your Data folder is in. For
   `/Users/sam/hops/data`, it is `/Users/sam/hops`:

   ```bash
   cd "<hops_folder>"
   ls
   ```

   You should see `data` and a program whose name starts with `hops-darwin-`. If yours have
   other names, use those in the steps below.
3. **Download the new version** beside the old one. The last command shows its version.

   **Change `<chip>`** to `arm64` for an Apple chip, or `amd64` for Intel:

   ```bash
   curl -fL -o hops-new https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-darwin-<chip>
   chmod +x hops-new
   ./hops-new --version
   ```

   **If you see an error, stop here:** your HOPS hasn't changed.
4. **Stop HOPS:** press **Control+C** in the window it runs in.
5. **Back up.** Copy HOPS's data.

   **Change `<old_version>`** to the version you have now, such as `3.1.0`:

   ```bash
   mkdir data-<old_version> &&
   cp -a data/. data-<old_version>/
   ```

   **If you see an error, don't go on:** start HOPS again the way you always do. It hasn't
   changed. If it says `File exists`, a copy with that name is there from an earlier try: use another
   name in place of `<old_version>`, such as `3.1.0-b`, here and in the next steps.
6. **Upgrade.** Keep the old program under another name, put the new one in its place, and
   start it.

   **Change `<old_version>`** as in step 5. **Change `<chip>`** to `arm64` for an Apple chip, or `amd64` for Intel:

   ```bash
   mv hops-darwin-<chip> hops-<old_version> &&
   mv hops-new hops-darwin-<chip> &&
   ./hops-darwin-<chip> --data ./data
   ```

Next: [What you'll see](#what-youll-see).

---

### Steps for a Mac, when HOPS is a service

These are for a HOPS set up as in [macOS (launchd)](#macos-launchd), in the folder
`/usr/local/hops`. If you wrote the service yourself, use its name in place of `lan.hops`,
and your own folder and file names.

To see which chip your Mac has, open the Apple menu › **About This Mac**: it says
**Chip Apple…** or **Processor … Intel**.

1. **Open Terminal.** Press **Cmd+Space**, type `terminal` and press **Return**.
2. **Download the new version.** The last command shows its version.

   **Change `<chip>`** to `arm64` for an Apple chip, or `amd64` for Intel:

   ```bash
   cd /usr/local/hops
   curl -fL -o hops-new https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-darwin-<chip>
   chmod +x hops-new
   ./hops-new --version
   ```

   **If you see an error, stop here:** your HOPS hasn't changed.
3. **Stop HOPS:**

   ```bash
   sudo launchctl bootout system/lan.hops
   ```

4. **Back up.** Copy HOPS's data.

   **Change `<old_version>`** to the version you have now, such as `3.1.0`:

   ```bash
   mkdir data-<old_version> &&
   cp -a data/. data-<old_version>/
   ```

   **If you see an error, don't go on:** start HOPS again with the last command of step 5.
   It hasn't changed. If it says `File exists`, a copy with that name is there from an earlier try: use another
   name in place of `<old_version>`, such as `3.1.0-b`, here and in the next steps.
5. **Upgrade.** Keep the old program under another name, put the new one in its place, and
   start it.

   **Change `<old_version>`** as in step 4:

   ```bash
   mv hops hops-<old_version> &&
   mv hops-new hops
   sudo launchctl bootstrap system /Library/LaunchDaemons/lan.hops.plist
   ```

Next: [What you'll see](#what-youll-see).

---

### What you'll see

Open HOPS in your browser, at the same address as before.

**1. HOPS makes a safety backup.** The first time a new version starts on your
data (for example, when you go from 3.1.0 to 3.2.0), it makes a backup before
it changes anything. You'll find it on **Settings › Backups**, named *Before
the upgrade to 3.2.0* (with the number of the version you upgraded to). It is
pinned, and HOPS keeps it for as long as it stays pinned.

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
(`myserver.lan`). Check that the
name it shows large is yours, type your HOPS password and click **Add *name* and
open HOPS**. You do this once, and it then works for everyone. Its IP address,
`localhost` and the name of the computer it runs on always work (in Docker, not
the name of the computer Docker runs on). More in [The name you open HOPS
by](#the-name-you-open-hops-by).

**If you see *HOPS isn't available right now*,** the upgrade didn't
work. Your data has not been changed. Sign in on that page to see what went
wrong and what to do next (see [HOPS isn't available right
now](#hops-isnt-available-right-now)).

**What is different now?** The [Changelog](CHANGELOG.md) lists what is new in each
version, and what the upgrade changes in the dashboards you already have.

**Keep the copies for a while.** They are your way back. On Linux, the install command kept
them, and said where: in `/opt/hops/previous` and `/var/lib/hops.previous`, or your old HOPS
where it was. Everywhere else, and on Linux without systemd, they have your old version in
their names. Once you are happy with the new version, you can delete them.

---

### Rolling back from 3.2.0 to 3.1.0

3.1.0 can't open data that 3.2.0 has updated, so you put your old data back as well as
the old program.

- **Did you follow the upgrade steps above?** Then you have both. Follow the steps for your
  computer in this table. Everything goes back to how it was, your password included.
- **No copies?** Go to [Go back with HOPS's own backup](#go-back-with-hopss-own-backup).

| HOPS runs on | Follow |
|--------------|--------|
| Linux, upgraded with the install command, a Proxmox container included | [Go back: Linux](#go-back-linux) |
| Linux without systemd | [Go back: Linux without systemd](#go-back-linux-without-systemd) |
| Docker | [Go back: Docker](#go-back-docker) |
| Windows | [Go back: Windows](#go-back-windows) |
| A Mac | [Go back: Mac](#go-back-mac) |

What you changed since the upgrade is not carried back. On Linux, the steps say where it
stays. On Windows and a Mac, they keep it with `3.2.0` in its name. With Docker, the old copy
replaces it.

---

### Go back: Linux

The install command kept your old HOPS. First see where.

1. Get a terminal with full rights. On a computer, a virtual machine or a Raspberry Pi, open
   a terminal or connect to it with SSH, and type:

   ```bash
   sudo -i
   ```

   For a Proxmox container, use the Proxmox server's **Shell** instead.
   **Change `<container_number>`** to its number, such as `105`:

   ```bash
   pct enter <container_number>
   ```

2. Read what the command said at its end:

   ```bash
   cat /var/log/hops-install.log
   ```

3. Find the line near the end that begins with *Your HOPS*, and follow only the steps it
   sends you to:

   | It says | Follow |
   |---------|--------|
   | *Your HOPS 3.1.0 is kept in /opt/hops/previous* | [Go back: Linux, upgraded where it was](#go-back-linux-upgraded-where-it-was) |
   | *Your HOPS 3.1.0 is off now* | [Go back: Linux, moved](#go-back-linux-moved) |
   | Neither, or there is no such file | [Go back with HOPS's own backup](#go-back-with-hopss-own-backup) |

---

### Go back: Linux, upgraded where it was

You have done the 3 steps of [Go back: Linux](#go-back-linux), and are in that terminal.

1. Stop HOPS, put the old data, program and service back, and start it. Paste it all in one
   go.

   **Change `<data_folder>`** to the folder that the log names for the copy of your data,
   without `.previous` at its end. It is normally `/var/lib/hops`.

   **Have you gone back before?** Then a folder with `-3.2.0` at the end of its name is there
   already: use another name in place of `<data_folder>-3.2.0`, such as `/var/lib/hops-3.2.0-b`.

   ```bash
   systemctl stop hops
   /bin/mv -T <data_folder> <data_folder>-3.2.0 &&
   /bin/mv -T <data_folder>.previous <data_folder> &&
   chown -R hops:hops <data_folder> &&
   chmod 750 <data_folder> &&
   /bin/cp /opt/hops/previous/hops /opt/hops/hops &&
   /bin/cp /opt/hops/previous/hops.service /etc/systemd/system/hops.service &&
   systemctl daemon-reload &&
   systemctl start hops
   ```

   **If you see an error,** HOPS is off, and nothing is deleted. If it says `Directory not
   empty`, that name is taken: type them all again, with another one. If it says anything else,
   [ask for help](https://github.com/weaversgrainthorpe/HOPS/issues) with what it says.
2. Type `exit`.

What you changed since the upgrade stays in the folder with `-3.2.0` in its name. To upgrade
again, follow [Steps for Linux](#steps-for-linux).

---

### Go back: Linux, moved

You have done the 3 steps of [Go back: Linux](#go-back-linux), and are in that terminal.

1. Turn the new HOPS off:

   ```bash
   systemctl disable --now hops
   ```

2. **Only if the log says *Its program is kept in /opt/hops/previous*,** put that program back.
   Do it before you start anything: 3.2.0 would update your old data.

   ```bash
   /bin/cp /opt/hops/previous/hops /opt/hops/hops
   ```

3. Start the old HOPS. The log says how it was started: do only the one that fits.

   - *It was started by the service hops.* Put that service back, and start it:

     ```bash
     /bin/cp -r /opt/hops/previous/hops.service* /etc/systemd/system/ &&
     systemctl daemon-reload &&
     systemctl enable --now hops
     ```

   - *It was started by the service dashboards,* or by another name that isn't `hops`. Start that
     one, and take the new one away.

     **Change `<old_service>`** to the name that the log says, such as `dashboards`:

     ```bash
     systemctl enable --now <old_service>
     rm -f /etc/systemd/system/hops.service
     systemctl daemon-reload
     ```

   - *You started it yourself,* or the log says neither of these. Take the new service away:

     ```bash
     rm -f /etc/systemd/system/hops.service
     systemctl daemon-reload
     ```

4. Type `exit`. If you started HOPS yourself, start your old one now, the way you did before.

What you changed since the upgrade stays in `/var/lib/hops`. If you upgrade again, the command
puts that aside in a folder beside it, and says where.

---

### Go back: Linux without systemd

Sign in as the user you start HOPS with.

1. Stop HOPS: press **Ctrl+C** in its window.
2. Put the old data and program back.

   **Change `<data_folder>`** to your Data folder, such as `/home/sam/hops/data`, with no `/`
   at the end. **Change `<program>`** to your HOPS program with its folder, such as
   `/home/sam/hops/hops-linux-amd64`. **Change `<old_version>`** to what you put there when you
   upgraded, such as `3.1.0`:

   ```bash
   mv <data_folder> <data_folder>-3.2.0 &&
   mv <data_folder>-<old_version> <data_folder> &&
   mv <program> <program>-3.2.0 &&
   mv <program>-<old_version> <program>
   ```

3. Start HOPS the way you always do.

What you changed since the upgrade stays in the folder with `-3.2.0` at the end of its name.

---

### Go back: Docker

These replace everything HOPS has now with the copy.

1. Go to the folder that holds `docker-compose.yml` and the copy.

   **Change `<compose_folder>`** to it, such as `/home/sam/hops`:

   ```bash
   cd <compose_folder>
   ```

2. Stop HOPS and put the old data back.

   **Change `<old_version>`** to what you put there when you upgraded, such as `3.1.0`:

   ```bash
   docker compose stop
   docker run --rm --volumes-from hops -v "${PWD}:/backup" alpine sh -c "tar tzf /backup/hops-<old_version>.tar.gz ./hops.db && find /app/data -mindepth 1 -delete && tar xzf /backup/hops-<old_version>.tar.gz -C /app/data"
   ```

   It should answer `./hops.db`. **If it says anything else, don't go on.** If it says
   `not found in archive` or `No such file`, nothing was changed: start HOPS again with
   `docker compose start`.
3. In `docker-compose.yml`, change HOPS's `image:` line to
   `image: ghcr.io/weaversgrainthorpe/hops:3.1.0`, and save it.
4. Start HOPS:

   ```bash
   docker compose up -d
   ```

---

### Go back: Windows

1. Open PowerShell: click **Start** and type `powershell`. If HOPS is a service, click
   **Run as administrator**; if not, press **Enter**.
2. Go to HOPS's folder.

   **Change `<hops_folder>`** to the folder your Data folder is in, such as `C:\hops`:

   ```powershell
   cd "<hops_folder>"
   ```

3. Stop HOPS. If you start it yourself, close its window. If it is a service:

   ```powershell
   .\nssm.exe stop HOPS
   ```

4. Put the old data and program back.

   **Change `<old_version>`** to what you put there when you upgraded, such as `3.1.0`:

   ```powershell
   Rename-Item data data-3.2.0
   Rename-Item "data-<old_version>" data
   Rename-Item hops-windows-amd64.exe hops-3.2.0.exe
   Rename-Item "hops-<old_version>.exe" hops-windows-amd64.exe
   ```

5. Start HOPS. If you start it yourself: `.\hops-windows-amd64.exe --data .\data`. If it is
   a service:

   ```powershell
   .\nssm.exe start HOPS
   ```

---

### Go back: Mac

1. Open Terminal and go to HOPS's folder.

   **Change `<hops_folder>`** to the folder your Data folder is in: `/usr/local/hops` if HOPS
   is a service:

   ```bash
   cd "<hops_folder>"
   ```

2. Stop HOPS. If you start it yourself, press **Control+C** in its window. If it is a
   service:

   ```bash
   sudo launchctl bootout system/lan.hops
   ```

3. Put the old data and program back.

   **Change `<old_version>`** to what you put there when you upgraded, such as `3.1.0`.
   **Change `<program_name>`** to `hops` if HOPS is a service. If you start it yourself, it
   is `hops-darwin-arm64` for an Apple chip, or `hops-darwin-amd64` for Intel:

   ```bash
   mv data data-3.2.0 &&
   mv data-<old_version> data &&
   mv <program_name> hops-3.2.0 &&
   mv hops-<old_version> <program_name>
   ```

4. Start HOPS. If you start it yourself, do it the way you always do. If it is a service:

   ```bash
   sudo launchctl bootstrap system /Library/LaunchDaemons/lan.hops.plist
   ```

---

### Go back with HOPS's own backup

Use this when you have no copy of the data folder from before you upgraded. HOPS made a
backup then. It brings back your dashboards and settings, but not the icons and backgrounds you
added: 3.1.0 shows an empty frame for each, and you add them again.

1. Follow [Put a backup back by hand](#put-a-backup-back-by-hand) for your computer, with
   the backup whose name ends in `_pre-upgrade-to-3.2.0.db.gz`. **Stop before the last
   step,** the one that starts HOPS. Write down the user name and the password it gives you:
   3.1.0 asks for both.
2. Put the 3.1.0 program in place of the 3.2.0 one.

   - **Linux.** **Change `<chip>`** to `amd64` for an Intel or AMD computer, or `arm64` for a
     Raspberry Pi or another ARM one. **Change `<program>`** to your HOPS program with its
     folder; with the install script or a Proxmox container, it is `/opt/hops/hops`:

     ```bash
     cd ~
     curl -fL -o hops-old https://github.com/weaversgrainthorpe/HOPS/releases/download/v3.1.0/hops-linux-<chip> &&
     chmod +x hops-old &&
     sudo mv <program> <program>-3.2.0 &&
     sudo mv hops-old <program>
     ```

     In a Proxmox container, leave out the word `sudo`.
   - **Windows,** in HOPS's folder:

     ```powershell
     curl.exe -fL -o hops-old.exe https://github.com/weaversgrainthorpe/HOPS/releases/download/v3.1.0/hops-windows-amd64.exe
     Rename-Item hops-windows-amd64.exe hops-3.2.0.exe
     Rename-Item hops-old.exe hops-windows-amd64.exe
     ```

   - **Mac,** in HOPS's folder. **Change `<chip>`** to `arm64` for an Apple chip, or `amd64`
     for Intel. **Change `<program_name>`** to `hops` if HOPS is a service, or to the name of
     the program you start, such as `hops-darwin-arm64`:

     ```bash
     curl -fL -o hops-old https://github.com/weaversgrainthorpe/HOPS/releases/download/v3.1.0/hops-darwin-<chip> &&
     chmod +x hops-old &&
     mv <program_name> hops-3.2.0 &&
     mv hops-old <program_name>
     ```

   - **Docker.** In `docker-compose.yml`, change HOPS's `image:` line to
     `image: ghcr.io/weaversgrainthorpe/hops:3.1.0`, and save it.
3. Do the last step of [Put a backup back by hand](#put-a-backup-back-by-hand): start HOPS.
   Sign in with the user name and password you wrote down, and choose a new password.

Don't restore that backup on the 3.2.0 Backups page to go back: 3.2.0 would only update it
again. An export made by 3.2.0 can't be imported into 3.1.0 either: 3.1.0 says *Could not
detect the file format* and changes nothing.

---

### Upgrading from 2.x

Start HOPS 3 on your HOPS 2 data folder, and it moves your dashboards and
settings over by itself. There is nothing to export or import.

It makes a safety backup first, named *Before the upgrade to 3.2.0* on
**Settings › Backups** (with the number of the version you upgraded to). HOPS
keeps it for as long as it stays pinned, and it is [your way back to
2.2.1](#rolling-back-from-3x-to-221). If the backup or the upgrade fails,
nothing is changed and 2.2.1 still opens your data.

Afterwards, HOPS checks the status of the same tiles as 2.2.1 did, and no
others. The User Guide's [Upgrading from HOPS 2](USER_GUIDE.md#upgrading-from-hops-2)
says what became of groups, sizes and settings.

**On Linux,** follow [Steps for Linux](#steps-for-linux). There is nothing to check first: the
command finds HOPS 2's data folder and starts HOPS 3 the right way.

**On Windows, on a Mac and on Linux without systemd,** check these first, then follow [the steps for your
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
  with it; remove it from your service or start command.

**Docker** needs nothing special: the volume and its path are the same.

Wherever the steps ask for `<old_version>`, put `2.2.1`.

### Upgrading from v2 with install.sh

The install command upgrades a HOPS 2 like any other, also one whose service you wrote yourself
or made with `scripts/install-service.sh`. It copies the data to `/var/lib/hops`, and turns the
old HOPS off. Follow [Steps for Linux](#steps-for-linux).

### Rolling back from 3.x to 2.2.1

HOPS 2 can't open data that HOPS 3 has updated, so put your old data back as well
as the old program.

**If you followed the upgrade steps,** you have a copy of your data and of the 2.2.1
program. Use the table in [Rolling back from 3.2.0 to
3.1.0](#rolling-back-from-320-to-310): the steps are the same. Where they ask for
`<old_version>`, put `2.2.1`. With Docker, put back the `image:` line you had before.

**If you didn't,** follow [Go back with HOPS's own backup](#go-back-with-hopss-own-backup),
with 2.2.1 in place of 3.1.0: its program is on [its release
page](https://github.com/weaversgrainthorpe/HOPS/releases/tag/v2.2.1). The backup to use is
in the `backups` folder of HOPS's data folder:

- an upgrade straight to 3.2.0 or later made
  `hops-backup-<date>_pre-upgrade-to-<version>.db.gz`;
- an upgrade to 3.0.0, 3.0.1 or 3.1.0 made `hops-backup-<date>_pre-v3-migration.db`.

If the upgrade was to 3.2.0 or later, add your own icons and backgrounds again in 2.2.1.

Changes made since the upgrade are not carried back.

---

## Backup & restore

HOPS backs itself up, so there is nothing to set up. The one thing it can't do for
you is keep a copy somewhere else, in case the computer breaks. That takes a minute:
see [Keep a copy somewhere safe](#keep-a-copy-somewhere-safe).

| I want to... | Go to |
|--------------|-------|
| Be ready if the computer breaks | [Keep a copy somewhere safe](#keep-a-copy-somewhere-safe) |
| Undo a mistake, or go back to last week | [Put a backup back](#put-a-backup-back) |
| Move HOPS to another computer | [Move HOPS to another computer](#move-hops-to-another-computer) |
| Copy a dashboard to another HOPS, or share it | [Export and import](#export-and-import) |
| Keep absolutely everything before a big change | [Copy the whole data folder](#copy-the-whole-data-folder) |
| Get my data back when HOPS won't start | [Put a backup back by hand](#put-a-backup-back-by-hand) |

### What HOPS does by itself

It makes a backup when it starts, before each change to your dashboards, icons, backgrounds,
detectors or categories (saving a Global setting doesn't make one), and before an upgrade, a restore
or a factory reset. It keeps your newest 100 and deletes older ones. To change that
number, use **Settings › Global settings › Backups**. A backup you **pin** is never
deleted.

A backup holds your dashboards, settings, icons and backgrounds. It never holds your
HOPS password. If one can't be made, Settings shows a warning until one can. The User
Guide's [Backups](USER_GUIDE.md#backups) has the rest.

### Keep a copy somewhere safe

1. Sign in, click the **gear** in the top bar, and go to **Backups**.
2. Click **Create backup**. It appears at the top of the list.
3. Click the down arrow (**Download**) on its row.
4. Move the `.zip` it gives you to another computer or a USB stick.

Do it again now and then, and after you have changed a lot. The file holds any
password or key you typed into a tile's address, so keep it private.

### Put a backup back

1. Go to **Settings › Backups** and find the backup you want by its date and time.
   Is it a `.zip` you kept somewhere else? Click **Add a backup from a file** first,
   and it joins the list.
2. Click the circular arrow (**Restore**) on its row.
3. Type a new password for HOPS, twice, and click **Restore**. A backup doesn't hold
   your old one.

HOPS makes a safety backup of what you have now, restarts, and comes back with the
backup's dashboards and settings. Sign in with the new password. A notice at the top
of Settings says how it went, with anything you should look at.

**Changed your mind?** Restore the safety backup: it is in the list, as *Before a
restore*.

### Move HOPS to another computer

1. On the old computer, [download a backup](#keep-a-copy-somewhere-safe).
2. [Install HOPS](README.md#2-install-it) on the new one, sign in, and choose a
   password.
3. On the new one, [put that backup back](#put-a-backup-back).
4. Check your dashboards, then [take HOPS off](#uninstalling) the old computer.

Bookmarks, and anything else that points at the old computer's address, need the new
one. **If you use SSH script tiles,** change **Address computers use for HOPS** on **Settings
› HOPS helpers**, then choose **Manage › HOPS has a new address** on each computer there.

### Export and import

An export is one file with one or all of your dashboards, and the icons and
backgrounds they use. Use it to copy a dashboard to another HOPS or to share it. It
isn't a backup: it doesn't hold your settings.

- **To export,** go to **Settings › Dashboards** and click **Export** beside a
  dashboard.
- **To import,** click **Import** on the same page. It also reads files from Homer,
  Dashy and Heimdall.

More in the User Guide's [Import and export](USER_GUIDE.md#import-and-export).

### Copy the whole data folder

This keeps absolutely everything, your password included. It is the copy to have if
you may want to go back to an older version of HOPS. HOPS must be stopped while you
make it. (The steps in [Upgrading](#upgrading) already do this.)

**Linux, when HOPS is a service.** In a Proxmox container, or signed in as `root`, leave out
the word `sudo` each time.

**Change `<data_folder>`** to your Data folder, with no `/` at the end. The install script
uses `/var/lib/hops`. **Change `<copy_name>`** to a name you haven't used before, such as
today's date, `2026-12-27`:

```bash
sudo systemctl stop hops
sudo mkdir <data_folder>-<copy_name> &&
sudo cp -a <data_folder>/. <data_folder>-<copy_name>/
sudo systemctl start hops
```

To put it back, **change `<data_folder>`** in the same way, and **change `<copy_name>`** to the
name you gave the copy. What HOPS has now is kept, with `replaced` in its name:

```bash
sudo systemctl stop hops
sudo mv <data_folder> <data_folder>-replaced-<copy_name> &&
sudo cp -a <data_folder>-<copy_name> <data_folder>
sudo systemctl start hops
```

**Docker.** In the folder that holds `docker-compose.yml` (`docker compose ls -a`
shows it). The second command lists what it copies: check that `./hops.db` is there.

**Change `<copy_name>`** to a name you haven't used before, such as today's date,
`2026-12-27`:

```bash
docker compose stop
docker run --rm --volumes-from hops -v "${PWD}:/backup" alpine tar czvf /backup/hops-<copy_name>.tar.gz -C /app/data .
docker compose start
```

To put it back, replacing everything HOPS has now, **change `<copy_name>`** to the name you
gave the copy:

```bash
docker compose stop
docker run --rm --volumes-from hops -v "${PWD}:/backup" alpine sh -c "tar tzf /backup/hops-<copy_name>.tar.gz ./hops.db && find /app/data -mindepth 1 -delete && tar xzf /backup/hops-<copy_name>.tar.gz -C /app/data"
docker compose start
```

If it says `not found in archive` or `No such file`, there is no HOPS data in a copy with
that name, and nothing was changed.

**Windows, a Mac, or a program you start yourself.**

1. Stop HOPS. If it has a window, close it. As a service: `C:\hops\nssm.exe stop HOPS` in
   PowerShell opened as administrator, or `sudo launchctl bootout system/lan.hops` on a Mac.
2. Copy the `data` folder beside the program, and give the copy a name of its own, such as
   `data-2026-12-27`.
3. Start HOPS again. As a service: `C:\hops\nssm.exe start HOPS`, or
   `sudo launchctl bootstrap system /Library/LaunchDaemons/lan.hops.plist` on a Mac.

To put it back, stop HOPS, rename `data`, give the copy the name `data`, and start HOPS.

### Put a backup back by hand

Use this only when HOPS can't start, or to go back to an older version. If HOPS opens, [put
a backup back](#put-a-backup-back) in HOPS instead.

It takes 5 steps: stop HOPS, unpack the backup, put it in place of the data HOPS can't use,
get a temporary password, and start HOPS. Follow the set for your computer:

| HOPS runs on | Follow |
|--------------|--------|
| Linux, installed with the install script, or a Proxmox container | [By hand: install script or Proxmox container](#by-hand-install-script-or-proxmox-container) |
| Linux, a program you put there yourself | [By hand: a Linux program you put there yourself](#by-hand-a-linux-program-you-put-there-yourself) |
| Docker | [By hand: Docker](#by-hand-docker) |
| Windows | [By hand: Windows](#by-hand-windows) |
| A Mac | [By hand: Mac](#by-hand-mac) |

---

### By hand: install script or Proxmox container

1. Get a terminal with full rights. On a Linux computer or virtual machine:

   ```bash
   sudo -i
   ```

   For a Proxmox container, use the Proxmox server's **Shell** instead.
   **Change `<container_number>`** to its number, such as `105`:

   ```bash
   pct enter <container_number>
   ```

   Then stop HOPS and list your backups, the newest at the bottom. Choose one:

   ```bash
   systemctl stop hops
   ls -ltr /var/lib/hops/backups
   ```

2. Unpack it.

   **Change `<backup_name>`** to the backup's name without `.db.gz`:

   ```bash
   runuser -u hops -- /opt/hops/hops unpack-backup /var/lib/hops/backups/<backup_name>.db.gz
   ```

   **Does its name end in `.db`, not `.db.gz`?** Then it isn't packed, so run this
   instead. **Change `<backup_name>`** to its name without `.db`:

   ```bash
   runuser -u hops -- cp /var/lib/hops/backups/<backup_name>.db /var/lib/hops/backups/unpacked-<backup_name>.db
   ```

3. Put it in place. The data HOPS can't use goes to `/var/lib/hops-before`.

   **Change `<backup_name>`** as in step 2:

   ```bash
   mkdir /var/lib/hops-before &&
   mv /var/lib/hops/hops.db* /var/lib/hops-before/ &&
   mv /var/lib/hops/backups/unpacked-<backup_name>.db /var/lib/hops/hops.db
   ```

   If it says `File exists`, you have done this before: use another name in place of
   `hops-before`. If it says `cannot stat`, there was no database to move: run only the last
   line.
4. A backup holds no password. This gives HOPS a temporary one: write down what it prints.

   ```bash
   /opt/hops/hops reset-password --data /var/lib/hops
   ```

5. Start HOPS, open it in your browser, and sign in with the temporary password:

   ```bash
   systemctl start hops
   ```

---

### By hand: a Linux program you put there yourself

In these steps, `<data_folder>` is your Data folder, and `<program>` is your HOPS program
with its folder. It is what you type to start HOPS. If HOPS is a service, it is what comes
first after `ExecStart=` when you run `systemctl cat hops`.

1. Stop HOPS. If you start it yourself, press **Ctrl+C** in its window. If it is a service,
   run `sudo systemctl stop hops`. Then list your backups, the newest at the bottom, and
   choose one.

   **Change `<data_folder>`** to yours, such as `/home/sam/hops/data`:

   ```bash
   sudo ls -ltr <data_folder>/backups
   ```

2. Unpack it.

   **Change `<backup_name>`** to the backup's name without `.db.gz`.
   **Change `<data_folder>`** to yours, such as `/home/sam/hops/data`, and
   **change `<program>`** to yours, such as `/home/sam/hops/hops-linux-amd64`:

   ```bash
   sudo <program> unpack-backup <data_folder>/backups/<backup_name>.db.gz
   ```

   **Does its name end in `.db`, not `.db.gz`?** Then it isn't packed, so run this
   instead. **Change `<backup_name>`** to its name without `.db`, and
   **change `<data_folder>`** to yours, such as `/home/sam/hops/data`:

   ```bash
   sudo cp <data_folder>/backups/<backup_name>.db <data_folder>/backups/unpacked-<backup_name>.db
   ```

3. Put it in place. The data HOPS can't use goes to a folder beside your Data folder, with
   `-before` at the end of its name.

   **Change `<backup_name>`** and **change `<data_folder>`** as in step 2:

   ```bash
   sudo mkdir <data_folder>-before &&
   sudo sh -c 'mv <data_folder>/hops.db* <data_folder>-before/' &&
   sudo mv <data_folder>/backups/unpacked-<backup_name>.db <data_folder>/hops.db &&
   sudo chown --reference=<data_folder> <data_folder>/hops.db
   ```

   If it says `File exists`, you have done this before: use another word in place of
   `before`. If it says `cannot stat`, there was no database to move: run only the last 2
   lines.
4. A backup holds no password. This gives HOPS a temporary one: write down what it prints.

   **Change `<program>`** and **change `<data_folder>`** as in step 2:

   ```bash
   sudo <program> reset-password --data <data_folder>
   ```

5. Start HOPS the way you always do, or with `sudo systemctl start hops` if it is a service.
   Open it in your browser, and sign in with the temporary password.

---

### By hand: Docker

1. Go to the folder that holds `docker-compose.yml`.

   **Change `<compose_folder>`** to it, such as `/home/sam/hops`:

   ```bash
   cd <compose_folder>
   ```

   Then stop HOPS and list your backups, the newest at the bottom. Choose one:

   ```bash
   docker compose stop
   docker run --rm --volumes-from hops alpine ls -ltr /app/data/backups
   ```

2. Unpack it.

   **Change `<backup_name>`** to the backup's name without `.db.gz`:

   ```bash
   docker compose run --rm hops unpack-backup /app/data/backups/<backup_name>.db.gz
   ```

   **Does its name end in `.db`, not `.db.gz`?** Then it isn't packed, so run this
   instead. **Change `<backup_name>`** to its name without `.db`:

   ```bash
   docker run --rm --volumes-from hops alpine cp -p /app/data/backups/<backup_name>.db /app/data/backups/unpacked-<backup_name>.db
   ```

3. Put it in place. The data HOPS can't use goes to a new folder, `before`, in HOPS's data.

   **Change `<backup_name>`** as in step 2:

   ```bash
   docker run --rm --volumes-from hops alpine sh -c "cd /app/data && mkdir before && mv hops.db* before/ && mv 'backups/unpacked-<backup_name>.db' hops.db"
   ```

   If it says `File exists`, you have done this before: use another word in place of
   `before`, both times.
4. A backup holds no password. This gives HOPS a temporary one: write down what it prints.

   ```bash
   docker compose run --rm hops reset-password --data /app/data
   ```

5. Start HOPS, open it in your browser, and sign in with the temporary password:

   ```bash
   docker compose up -d
   ```

---

### By hand: Windows

1. Open PowerShell: click **Start** and type `powershell`. If HOPS is a service, click
   **Run as administrator**; if not, press **Enter**. Then go to HOPS's folder.

   **Change `<hops_folder>`** to the folder the `data` folder is in, such as `C:\hops`:

   ```powershell
   cd "<hops_folder>"
   ```

   Stop HOPS: close its window, or run `.\nssm.exe stop HOPS` if it is a service. Then list
   your backups, the newest at the bottom, and choose one:

   ```powershell
   dir data\backups | Sort-Object LastWriteTime
   ```

2. Unpack it.

   **Change `<backup_name>`** to the backup's name without `.db.gz`:

   ```powershell
   .\hops-windows-amd64.exe unpack-backup "data\backups\<backup_name>.db.gz"
   ```

   **Does its name end in `.db`, not `.db.gz`?** Then it isn't packed, so run this
   instead. **Change `<backup_name>`** to its name without `.db`:

   ```powershell
   Copy-Item "data\backups\<backup_name>.db" "data\backups\unpacked-<backup_name>.db"
   ```

3. Move the data HOPS can't use to a new folder, `before`:

   ```powershell
   mkdir before
   Move-Item data\hops.db* before
   ```

   If it says `before` already exists, you have done this before: use another word, both
   times.
4. Put the backup in place.

   **Change `<backup_name>`** as in step 2:

   ```powershell
   Move-Item "data\backups\unpacked-<backup_name>.db" data\hops.db
   ```

   A backup holds no password. This gives HOPS a temporary one: write down what it prints.

   ```powershell
   .\hops-windows-amd64.exe reset-password --data data
   ```

5. Start HOPS the way you always do, or with `.\nssm.exe start HOPS` if it is a service.
   Open it in your browser, and sign in with the temporary password.

---

### By hand: Mac

1. Open Terminal and go to HOPS's folder.

   **Change `<hops_folder>`** to the folder the `data` folder is in: `/usr/local/hops` if HOPS
   is a service:

   ```bash
   cd "<hops_folder>"
   ```

   Stop HOPS: press **Control+C** in its window, or run
   `sudo launchctl bootout system/lan.hops` if it is a service. Then list your backups, the
   newest at the bottom, and choose one:

   ```bash
   ls -ltr data/backups
   ```

2. Unpack it.

   **Change `<backup_name>`** to the backup's name without `.db.gz`.
   **Change `<program_name>`** to `hops` if HOPS is a service, or to the name of the program
   you start, such as `hops-darwin-arm64`:

   ```bash
   ./<program_name> unpack-backup data/backups/<backup_name>.db.gz
   ```

   **Does its name end in `.db`, not `.db.gz`?** Then it isn't packed, so run this
   instead. **Change `<backup_name>`** to its name without `.db`:

   ```bash
   cp data/backups/<backup_name>.db data/backups/unpacked-<backup_name>.db
   ```

3. Put it in place. The data HOPS can't use goes to a new folder, `before`.

   **Change `<backup_name>`** as in step 2:

   ```bash
   mkdir before &&
   mv data/hops.db* before/ &&
   mv data/backups/unpacked-<backup_name>.db data/hops.db
   ```

   If it says `File exists`, you have done this before: use another word in place of
   `before`, both times.
4. A backup holds no password. This gives HOPS a temporary one: write down what it prints.

   **Change `<program_name>`** as in step 2:

   ```bash
   ./<program_name> reset-password --data data
   ```

5. Start HOPS the way you always do, or with
   `sudo launchctl bootstrap system /Library/LaunchDaemons/lan.hops.plist` if it is a
   service. Open it in your browser, and sign in with the temporary password.

---

### Afterwards

Once your dashboards are back, you can delete the folder with `before` in its name.

The temporary password may come with a user name. HOPS 3.2.0 doesn't ask for it; older
versions do.

**Backups listed only by their file name.** Settings › Backups may show some at the
bottom of the page. HOPS made them after the backup you put back. They still work: to
use one, download it, then click **Add a backup from a file**. Delete the ones you don't
want.

> HOPS's database is HOPS's own. Don't change it with other tools (such as DB Browser
> for SQLite or the sqlite3 command): it can break your setup in ways HOPS can't
> always repair.

---

## Uninstalling

Copy anything you want to keep first (a backup **Download**, an export, or
the data folder).

**Linux install script:**

```bash
sudo systemctl disable --now hops
sudo rm -f /etc/systemd/system/hops.service
sudo rm -rf /etc/systemd/system/hops.service.d   # your changes to the service, if any
sudo systemctl daemon-reload
sudo rm -rf /opt/hops                            # the program, and the one from before it
sudo rm -rf /var/lib/hops                        # your data: skip this to keep it
sudo rm -rf /var/lib/hops.previous               # its copy from before the last upgrade
sudo rm -f /var/log/hops-install.log /var/log/hops-install.log.1
sudo userdel hops
```

If the install command moved your HOPS from another folder, the old one is still there: delete
its program and its data folder too.

If the install command set data aside, or you went back to an older version, folders are left
beside `/var/lib/hops`, such as `/var/lib/hops.set-aside-2026-12-27_15-36-26Z` or
`/var/lib/hops-3.2.0`. This shows them:

```bash
ls -d /var/lib/hops[.-]*
```

If it answers *No such file or directory*, there are none, and you are done.

Delete each one you don't want. **Change `<folder>`** to one that it showed, such as
`/var/lib/hops-3.2.0`:

```bash
sudo rm -rf <folder>
```

**A Linux service you wrote yourself:** run these, then delete the program and its data
folder:

```bash
sudo systemctl disable --now hops
sudo rm /etc/systemd/system/hops.service
sudo systemctl daemon-reload
```

**Proxmox container:** on the host. This deletes the container and everything in it.

**Change `<container_number>`** to its number, such as `105`:

```bash
pct stop <container_number>
pct destroy <container_number> --purge
```

**Docker:** `docker compose down` stops and removes the container. The
`hops-data` volume, with your data, is kept; `docker compose down -v` deletes
it too.

**Binary download:** stop HOPS and delete the program and its data folder.
On Windows with NSSM, first open PowerShell as administrator, go to the folder
`nssm.exe` is in, and run `.\nssm.exe stop HOPS`, then
`.\nssm.exe remove HOPS confirm`. If you
added the firewall rule, run `Remove-NetFirewallRule -DisplayName "HOPS"`.
As a Mac service, run these in Terminal instead:

```bash
sudo launchctl bootout system/lan.hops
sudo rm /Library/LaunchDaemons/lan.hops.plist
sudo rm -rf /usr/local/hops
```

The last line deletes your data as well as the program: to keep the data, copy
`/usr/local/hops/data` somewhere else first.

**Copies you made when you upgraded or went back** are beside the program and the data folder,
with a version in their names. Delete them too if you don't want them.

---

## Troubleshooting

| What you see | Go to |
|--------------|-------|
| The browser can't connect | [Can't reach the web interface](#cant-reach-the-web-interface) |
| **HOPS didn't open** | [The name you open HOPS by](#the-name-you-open-hops-by) |
| **HOPS isn't available right now** | [HOPS isn't available right now](#hops-isnt-available-right-now) |
| **HOPS is updating** | Wait: HOPS opens by itself (see [What you'll see](#what-youll-see)) |
| HOPS stops as soon as it starts | [HOPS won't start](#hops-wont-start) |
| HOPS opens, but not with your dashboards | [HOPS starts but my dashboards are missing](#hops-starts-but-my-dashboards-are-missing) |
| It doesn't take your password | [Forgotten password](#forgotten-password) |
| Something else | HOPS's [log](#logs) usually says why |

### Can't reach the web interface

- Check HOPS is running. Linux: `sudo systemctl status hops`. Docker, in its folder:
  `docker compose ps`. A Windows service: `C:\hops\nssm.exe status HOPS`. Started by hand:
  its window is open. If it isn't running, see [HOPS won't start](#hops-wont-start).
- Check the port: HOPS logs it on startup (`addr=[::]:8080`: the number at the
  end).
- Check the firewall of the computer HOPS is on: it may be keeping other computers out.
  Let HOPS's port through it.

  With UFW, as on Ubuntu and Debian. **Change `<port>`** to HOPS's port, normally `8080`:

  ```bash
  sudo ufw allow <port>
  ```

  With firewalld, as on Fedora, Rocky Linux and AlmaLinux. **Change `<port>`** to HOPS's
  port, normally `8080`:

  ```bash
  sudo firewall-cmd --permanent --add-port=<port>/tcp && sudo firewall-cmd --reload
  ```
- With Docker, check the port mapping in `docker-compose.yml`.
- If **Settings › Global settings › Server › Listen on** is **This computer
  only**, or HOPS was started with `--host 127.0.0.1`, it only answers on
  that machine.
- If the saved port couldn't be used when HOPS started, HOPS went back to
  the last port that worked and says so at the top of Global settings; its
  log says `could not listen on the saved address`.

### HOPS won't start

- Read its startup log (the terminal, `journalctl -u hops`, or
  `docker compose logs`). HOPS says why it stopped.
- Check the data folder exists and is writable by the user HOPS runs as.
- Check the port isn't already in use: `ss -tlnp | grep <port>` (or
  `lsof -i :<port>`). **Change `<port>`** to HOPS's port, normally `8080`.
- `flag provided but not defined`: the start command has an option HOPS
  doesn't know, often an old `--frontend`. See
  [Command-line options](#command-line-options).
- If its log says it can't use the database, [put a backup back by
  hand](#put-a-backup-back-by-hand).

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
  before back ([Rolling back from 3.2.0 to 3.1.0](#rolling-back-from-320-to-310)) and start
  it: it opens your data as before. Then
  [report the problem](https://github.com/weaversgrainthorpe/HOPS/issues) with
  the lines from HOPS's log.
- **This data was last used by a newer HOPS.** Start the newer HOPS again.
- **HOPS 2 was started without `--data`.** HOPS 3 looks in a `data` folder next
  to its program and found none, but found HOPS 2's at `../data`. The log line
  names the `--data` to start HOPS with; for a service, add it to the command
  line in the service file.
- **A restore was cut off partway.** Follow the steps under **To recover**.

### Forgotten password

On the computer that runs HOPS, run the line for how you installed it. It prints a
temporary password and signs out every browser. Sign in with it, and HOPS asks you to
choose a new one.

| Installed with | Run |
|----------------|-----|
| Linux install script | `sudo /opt/hops/hops reset-password` |
| Proxmox container, on the Proxmox host | `pct exec <container_number> -- /opt/hops/hops reset-password`. **Change `<container_number>`** to its number, such as `105` |
| Docker | `docker exec hops ./hops reset-password` |
| Windows, in HOPS's folder, in PowerShell opened as administrator | `.\hops-windows-amd64.exe reset-password` |
| Mac service | `/usr/local/hops/hops reset-password` |
| A program you put there yourself, service or not, in its folder | `./<program_name> reset-password`. **Change `<program_name>`** to your program's name, such as `hops-linux-amd64` |

It finds your data by itself, and prints the folder it used. If it finds more than
one, or none, it changes nothing and lists what it found: run it again with `--data`
and the right folder at the end.

### Logs

**Settings › Logs** shows what HOPS has been doing since it last started,
with **Copy**, **Download text** and **Download JSON** for when you ask for
help. It keeps the lines only until HOPS next restarts, and it can't be
opened when HOPS can't start. HOPS's log is also kept outside HOPS, where
you started it:

- **Linux install script, Proxmox container, or your own systemd unit:**
  on the computer that runs HOPS, open a terminal and run
  `journalctl -u hops --since today` (with `sudo` in front if you aren't
  root). For a Proxmox container, first run `pct enter <container_number>` on the
  host: **change `<container_number>`** to its number, such as `105`.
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

## Command-line options

You don't need these day to day: everything except where the data is kept is set in
HOPS (see [Runtime configuration](#runtime-configuration)).

| Option or command | What it does |
|-------------------|--------------|
| `--data <folder>` | Use this [data folder](#the-data-folder). Without it, HOPS uses `data`, beside the program. |
| `--host <address>` | For emergencies only: the address to listen on, in place of **Listen on** in Settings, which then says so and can't be changed. Take it out of the start command to choose in Settings again. |
| `reset-password` | Give HOPS a temporary password (see [Forgotten password](#forgotten-password)). |
| `unpack-backup <file.db.gz>` | Unpack a backup beside itself, to [put it back by hand](#put-a-backup-back-by-hand). |
| `--version` | Show the version of this HOPS program, and don't start it. |
| `--help` | List them. |

HOPS doesn't start with an option it doesn't know. A common one is `--frontend`, from
HOPS 2.1 and older: remove it from your start command or service file.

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
