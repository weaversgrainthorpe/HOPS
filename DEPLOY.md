# HOPS Installation & Deployment Guide

**Version 3.2.0**

HOPS is one program. You install it on one computer in your home or home lab that stays on, and every other
computer, phone and tablet opens it in a web browser. Nothing is installed on those.

This guide goes in the order you need it: [1. Before you start](#1-before-you-start) ·
[2. Install or upgrade](#2-install-or-upgrade) · [3. Open it](#3-open-it) · [4. Look after it](#4-look-after-it) ·
[5. Remove it](#5-remove-it) · [6. If something goes wrong](#6-if-something-goes-wrong). In each step, read only
the line or column for your system.

What you can do inside HOPS is in the [User Guide](USER_GUIDE.md), and what is different in each version is in
the [Changelog](CHANGELOG.md).

## 1. Before you start

### Where HOPS runs

| System | What it needs | Tried for this version on |
|--------|---------------|---------------------------|
| **Linux** | A 64-bit distribution that uses systemd, as nearly all do, on an Intel, AMD or ARM processor | Debian 13, Ubuntu 24.04, Rocky Linux 8.10 and 9.9, Raspberry Pi OS (64-bit) |
| **macOS** | macOS 13 or newer | macOS 14, on a Mac with an Intel processor |
| **Windows** | Windows 10 or 11, 64-bit | Windows 11 |
| **Proxmox VE** | A Proxmox server. HOPS runs in a container on it, which HOPS's own script makes for you | Proxmox VE 9.3 |
| **Docker** | Docker with Compose, for people who already run their programs in Docker | Docker on Linux |

- **A virtual machine** counts as the system inside it: for a Linux virtual machine, read "Linux".
- **A Raspberry Pi** counts as Linux. It has to be a Pi 3, 4, 5 or Zero 2 W with the 64-bit Raspberry Pi OS; the
  original Pi Zero and Zero W can't run HOPS.
- **Not proven, but expected to work:** a Mac with an Apple chip, Windows 10, Windows 11 on an ARM processor, and
  other Linux distributions (Fedora, AlmaLinux, Linux Mint and so on), as HOPS is one self-contained program that
  uses nothing from the distribution but systemd. Do you run HOPS on one of these? Please [tell us](https://github.com/weaversgrainthorpe/HOPS/issues): if
  something goes wrong, and just as much if it works.
- **Docker is a choice, not a need.** If you don't use Docker already, install HOPS straight on the computer: it is
  simpler, and nothing is lost by it.
- **Only want a look first?** You can [run HOPS without installing it](DEPLOY-DETAILS.md#binary-download).

### What you need

- **Administrator rights on that computer:** `sudo` or the `root` account on Linux and macOS; an administrator
  account on Windows; the `root` account of the Proxmox server.
- **An internet connection on that computer while it installs.** It downloads HOPS, about 75 MB, from GitHub. Once
  installed, HOPS needs no internet.
- **Port 8080 free.** A new HOPS always starts on port 8080. If another program has that port, the install says
  which one, and changes nothing. You can give HOPS another port afterwards, in its Settings.
- **Very little else:** 256 MB of memory is enough.

### What the install does to your computer

It shows you this as a plan, and changes nothing until you answer `y`.

| | Linux | macOS | Windows |
|---|-------|-------|---------|
| The program goes in | `/opt/hops` | `/Library/Application Support/HOPS` | `C:\Program Files\HOPS` |
| Your dashboards and settings (the data) go in | `/var/lib/hops` | `/Library/Application Support/HOPS/data` | `C:\ProgramData\HOPS` |
| It runs in the background as | the service `hops`, under an account of its own, `hops` | the service `lan.hops.server`, under an account of its own, `_hops` | the service **HOPS server** |
| The firewall | Not changed. If one is on, you [let HOPS's port through it](#linuxs-firewall) yourself | Not changed. If it is on, you [let HOPS through it](#the-macs-firewall) with 2 lines | The install lets HOPS through Windows's firewall on private networks |

HOPS starts as soon as it is installed, and again whenever the computer starts. Nothing else on the computer is
changed. In a Proxmox container, it is as under Linux, inside the container. With Docker, everything is inside
Docker: the program in a container named `hops`, the data in a volume.

**If a HOPS is already on the computer,** the same command upgrades it. It finds your HOPS, whichever version it
is, and shows you what it found. It copies your data first and keeps the old program, so
that you can go back. If the new version doesn't start, it puts the old one back by itself and says why.

### Options: decide before you type the command

**Most people need none of these.** Each row is a requirement you might have. If one is yours, add its option to
the command in [2. Install or upgrade](#2-install-or-upgrade). If none is, type the command as it stands.

| Requirement | Add this option | What it does |
|-------------|-----------------|--------------|
| HOPS answers on only one of the computer's network addresses. This matters when the computer has more than one: say, one on your home network and one on a guest or VPN network | `--host <address>` | HOPS answers on that address only, until you type the command again with another one. Without it, HOPS answers on every address the computer has, which is right for most homes and home labs, and you can change that in HOPS's Settings |
| Upgrade an old HOPS that doesn't start any more, so the command can't find it | `--from '<folder>'` | Tells it where your data is: the folder with the file `hops.db` in it, such as `/home/sam/hops/data`. If you started HOPS yourself, it is normally the folder `data` beside the program |
| Install a particular version, not the newest | `--version <version>` | Installs that version, such as `3.2.0`. It can't be older than 3.2.0 |
| Install on a computer that can't reach GitHub | `--url <address>` | Downloads from a folder on a web server of your own that holds the files of a HOPS release |
| Run the command from a script of your own, with nobody there to answer | `--yes` | Doesn't ask, and goes ahead |

On Windows they are written `-Host`, `-From`, `-Version`, `-Url` and `-Yes`. [The command with an
option](#the-command-with-an-option) shows where an option goes. With `--help` (`-Help` on Windows) as
the option, the command shows all it has, and does nothing else.

## 2. Install or upgrade

Installing and upgrading are the same steps with the same command. Where an upgrade differs, it is marked
**Upgrading:**.

**Docker is the exception:** it has no install command. [Its lines are at the end of this step](#docker).

### Step 1: open a window for typing commands

On the computer that HOPS runs on, or will run on:

| System | How |
|--------|-----|
| **Linux** | Open a terminal on that computer, or connect to it from another one with SSH |
| **macOS** | Open **Terminal**: press **Cmd+Space**, type `terminal` and press **Return** |
| **Windows** | Open PowerShell as administrator: click **Start**, type `powershell`, click **Run as administrator** on the right, then click **Yes** |
| **Proxmox** | In the Proxmox web page, click your server's name on the left, then **Shell** |

**Upgrading:** if you start your HOPS yourself in a window, leave it running, so that the command finds it. On
Windows, close the **Services** window, **Task Manager** and **Event Viewer** if one is open.

### Step 2: type the command for your system

Did you choose an option in [Before you start](#options-decide-before-you-type-the-command)? Then type [the command
with an option](#the-command-with-an-option) instead.

**Linux or macOS.** If it asks for a password, type the one you sign in to that computer with; nothing shows as
you type it.

```bash
curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash
```

**Windows:**

```powershell
irm https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.ps1 | iex
```

**Proxmox, the first time.** These 2 lines make a new container and install HOPS in it:

```bash
curl -fsSLO https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-proxmox.sh
bash hops-proxmox.sh
```

<a id="hops-in-a-container-you-already-have"></a>
**Upgrading on Proxmox,** or installing in a container you already have: go into the container, and type the
Linux command there without the word `sudo`. The container's number is in front of its name, on the left of the
Proxmox web page.

**Change `<container_number>`** to that number, such as `105`:

```bash
pct enter <container_number>
curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | bash
```

When it has finished, type `exit` to leave the container.

**Linux says `sudo: command not found` or `curl: command not found`?**

- **`sudo: command not found`.** Some systems have no `sudo`: Debian, when you gave `root` a password while
  setting it up, and most containers. Sign in as `root`, and type the command without the word `sudo`.
- **`curl: command not found`.** A small Debian or Ubuntu install can come without `curl`. Type
  `sudo apt-get install -y curl ca-certificates`, then the command again. Fedora, Rocky Linux and Raspberry Pi OS
  come with it.

### Step 3: read what it shows, and answer

It downloads HOPS, looks at the computer, and shows what it will do. On Linux, a new install looks like this:

```
No HOPS was found on this computer, so this installs a new one. If you do have one here,
answer n, start it, and run this command again.

This will:
  1. Put HOPS 3.2.0 in /opt/hops, and its data in /var/lib/hops
  2. Start HOPS, now and whenever this computer starts
  3. Check that it opens

Go ahead? [y/N]
```

Type `y` and press **Enter**, to go ahead. Press only **Enter**, and nothing is changed.

**Upgrading:** it shows the HOPS it found, and a longer plan:

```
Found HOPS 3.1.0 in /opt/hops
  It runs as the service hops, and its data is in /var/lib/hops

This will:
  1. Stop HOPS. Your dashboards can't be opened until step 5 is done.
  2. Copy your data to /var/lib/hops.previous (1 MB)
  3. Put HOPS 3.2.0 in /opt/hops
  4. Start HOPS, now and whenever this computer starts
  5. Check that it opens
The HOPS you have now is kept, with that copy of its data, so you can go back.
```

Check that the HOPS it found is yours, then type `y` and press **Enter**. If it says that it found no HOPS, but you
have one: press only **Enter**, start your HOPS, and type the command again.

**Proxmox, the first time:** it shows the settings of the container it will make: its number, its name `hops`, 1
processor core, 256 MB of memory, a 2 GB disk, and an address from your router. Choose **Install** to go ahead with
them, or **Change** to alter one first. If it asks `[y/N]` instead, type `y` and press **Enter**.

### Step 4: wait for the last lines

It takes a minute or two, and a few minutes for a new Proxmox container. **On Windows, keep the window open until
the end.** The last lines say that it worked, and give you the address to open:

```
HOPS 3.2.0 is installed and running.

To open it, type this in a web browser:
  http://192.168.1.10:8080
```

Write that address down: it is what you type in [3. Open it](#3-open-it).

**Proxmox, the first time:** it shows many lines while it makes the container, and there can be warnings about
`locale` among them. Those come from the new container setting itself up, and do no harm. What counts is the end:
it says **Open HOPS**, with the address your router gave the new container, and the container's number after
`pct enter`. Write both down: the address opens HOPS, and the number is what you type to upgrade or remove it later.

**Upgrading:** it ends with *HOPS 3.2.0 is installed and running, with all your data*. Your dashboards, settings,
icons, backgrounds and password are as they were, and HOPS opens at the same address as before. It also says where
your old HOPS is kept, in case you want to [go back](#rolling-back-to-the-version-you-had).

**It didn't work?** It says why, and what to do. An upgrade that fails puts your old HOPS back first, so you are
never left without one. See [6. If something goes wrong](#6-if-something-goes-wrong).

### The command with an option

This is only for an option that you chose in [Options](#options-decide-before-you-type-the-command). The command
gets a longer ending, and the option goes last. Steps 3 and 4 are the same.

An option also works for a HOPS that is installed already. With `--host`, for example, the command starts your
HOPS again with the new address, and upgrades it first if there is a newer version.

#### Options on Linux

**Change `<option>`** to the option with its value, such as `--host 192.168.1.10`. In a Proxmox container, leave
out the word `sudo`.

```bash
curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash -s -- <option>
```

#### Options on a Mac

**Change `<option>`** to the option with its value, such as `--host 192.168.1.10`:

```bash
curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash -s -- <option>
```

#### Options on Windows

**Change `<option>`** to the option with its value, such as `-Host 192.168.1.10`:

```powershell
& ([scriptblock]::Create((irm https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.ps1))) <option>
```

#### Options on Proxmox

The script that makes a new container has options of its own, for the container's settings. To see them, and
change nothing, type this in the Proxmox server's **Shell**, once the first line of step 2 has downloaded the file:

```bash
bash hops-proxmox.sh --help
```

### Docker

Docker has no install command: you start HOPS with Docker's own lines, and upgrading is a different set of lines.

**The first time.** In a terminal on the computer Docker runs on, type these. They make a folder called `hops`,
download HOPS's `docker-compose.yml` into it, and start HOPS. (In Windows PowerShell, type `curl.exe` in place of
`curl`.)

```bash
mkdir hops
cd hops
curl -LO https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/docker-compose.yml
docker compose up -d
```

HOPS is then on port 8080 of that computer, and starts whenever Docker does. Go on to [3. Open it](#3-open-it).

**Network Discovery** in Docker misses devices such as smart TVs and speakers, unless you set it up for them:
[Network Discovery on Docker](DEPLOY-DETAILS.md#network-discovery-on-docker--important) shows the setting.

<a id="steps-for-docker"></a>
#### Upgrade with Docker

1. Open a terminal on the computer Docker runs on, and find HOPS's folder:

   ```bash
   docker compose ls -a
   ```

   On HOPS's line, **CONFIG FILES** shows its `docker-compose.yml` with its folder, such as
   `/home/sam/hops/docker-compose.yml`.
2. Go to that folder. The other steps only work there.

   **Change `<compose_folder>`** to the folder the file is in, such as `/home/sam/hops`:

   ```bash
   cd <compose_folder>
   ```
3. Stop HOPS, and copy its data into a file in that folder.

   **Change `<old_version>`** to the version you have, such as `3.1.0`, both times:

   ```bash
   docker compose stop
   docker run --rm --volumes-from hops -v "${PWD}:/backup" alpine sh -c "test ! -e /backup/hops-<old_version>.tar.gz && tar czvf /backup/hops-<old_version>.tar.gz -C /app/data ."
   ```

   It lists what it copies: check that `./hops.db` is there. **If it isn't, or you see an error,** don't go on.
   Type `docker compose start`, which starts your HOPS again, and see [When the Docker upgrade can't copy your
   data](DEPLOY-DETAILS.md#when-the-docker-upgrade-cant-copy-your-data).
4. See which version Docker is set to get:

   ```bash
   docker compose config --images
   ```

   If HOPS's line ends in `:latest`, there is nothing to change. If it ends in a version, such as `:3.1.0`, put
   the new version in its place, on the `image:` line of `docker-compose.yml`.
5. Get the new version and start it. Then open HOPS at the same address as before:

   ```bash
   docker compose pull
   docker compose up -d
   ```

It keeps your dashboards, settings, icons, backgrounds and password. With the file from step 3 you can [go
back](#rolling-back-to-the-version-you-had).

## 3. Open it

HOPS has no window of its own on the computer it runs on. You open it in a web browser, from any computer, phone
or tablet on the same network. The computer HOPS runs on doesn't need a screen.

1. **In the browser's address bar, type the whole address that the install showed,** such as
   `http://192.168.1.10:8080`.
   - It begins with `http://`, not `https://`.
   - The numbers in the middle are the address of the computer HOPS runs on. Yours will differ from the example.
   - It ends with `:8080`, the port. Without it, the browser finds nothing.
2. **HOPS opens on its Sample dashboard.** Click the **gear** at the top right, and type the password `admin`.
3. **HOPS asks you to choose a password of your own.** After that it is ready, and that password is the only one.

**Upgrading:** the address is the one you always used, and you sign in with your own password.

**Don't have the address, or did you use Docker?** On the computer HOPS runs on, type this in the window
you installed it from:

| System | Type | The address is |
|--------|------|----------------|
| Linux, also in a Proxmox container | `hostname -I` | the first one shown |
| macOS | `ifconfig \| grep "inet " \| grep -v 127.0.0.1` | after the word *inet*, in the first line shown |
| Windows | `ipconfig` | on the line **IPv4 Address**. If there are several, take the one with an address on the line **Default Gateway** below it |

Then type `http://`, that address, and `:8080`. On the computer HOPS runs on itself, `http://localhost:8080` works
too.

| What you see | What to do |
|--------------|------------|
| It opens on the computer HOPS runs on, but not from another one | That computer's firewall is keeping the others out: see [The browser can't open HOPS](#the-browser-cant-open-hops) |
| A page titled *HOPS didn't open* | You typed a name that HOPS doesn't know yet: see [Other names for HOPS](USER_GUIDE.md#other-names-for-hops) |
| Nothing opens at all | See [The browser can't open HOPS](#the-browser-cant-open-hops) |

**Want a name in place of the numbers, or `https://`?** That takes one more program, a reverse proxy: see
[Reverse proxy](DEPLOY-DETAILS.md#reverse-proxy). HOPS works well without it.

**Next:** make a dashboard of your own with [Zero to Dashboard Hero](QUICKSTART.md), step by step. Or
[import](USER_GUIDE.md#import) the one you have in Homer, Dashy or Heimdall, or let HOPS [look for the services
on your network](USER_GUIDE.md#starting-a-scan).

## 4. Look after it

HOPS needs little looking after: it starts with the computer, and it backs itself up. This step is for the few
things you do yourself.

### Upgrade to a newer version

Do [2. Install or upgrade](#2-install-or-upgrade) again: the same command upgrades the HOPS you have. With Docker,
follow [Upgrade with Docker](#upgrade-with-docker). Afterwards:

1. **Sign in and open Settings.** If the upgrade changed anything of yours, a notice at the top says so: see [how to
   read its report](USER_GUIDE.md#upgrading-from-300-301-or-310). The [Changelog](CHANGELOG.md) says what is
   different.
2. **Leave the copies of your old HOPS where they are.** They are your way
   [back](#rolling-back-to-the-version-you-had), and the next upgrade replaces them. With Docker you made the copy
   yourself: delete that file once you are happy with the new version.

**Do you come from HOPS 2, or is yours a Linux without systemd?** See [Upgrading](DEPLOY-DETAILS.md#upgrading) first.

### Backups

HOPS makes backups by itself, and keeps them in its data folder. You make one, download one or go back to one in
HOPS, under **Settings › Backups**: [Backups](USER_GUIDE.md#backups) in the User Guide has the steps.

Those backups are on the same disk as HOPS. To be safe if that disk fails, [download one now and
then](USER_GUIDE.md#keep-a-copy-somewhere-safe) and keep it on another computer.

### Running as a system service

HOPS runs in the background, and starts with the computer. To check it, or to turn it off for a while, use the
lines for your system. They are always in this order: **check, stop, start, restart**. Type only the one you
need.

#### Linux

In a terminal on that computer. The first line says **active (running)** when HOPS is on; press **q** to leave
it. In a Proxmox container, [go into it](#hops-in-a-container-you-already-have) first, and leave out the word
`sudo`.

```bash
sudo systemctl status hops
sudo systemctl stop hops
sudo systemctl start hops
sudo systemctl restart hops
```

#### Windows

In PowerShell opened as administrator: click **Start**, type `powershell`, click **Run as administrator** on the
right, then click **Yes**. The first line says **Running** when HOPS is on.

```powershell
Get-Service HOPSServer
Stop-Service HOPSServer
Start-Service HOPSServer
Restart-Service HOPSServer
```

#### Mac

In **Terminal**: press **Cmd+Space**, type `terminal` and press **Return**. If it asks for a password, type your
Mac's; nothing shows as you type it. The first line shows a long list, with `state = running` in it when HOPS is
on. The third is for when HOPS is off, and the last for when it is on.

```bash
sudo launchctl print system/lan.hops.server
sudo launchctl bootout system/lan.hops.server
sudo launchctl bootstrap system /Library/LaunchDaemons/lan.hops.server.plist
sudo launchctl kickstart -k system/lan.hops.server
```

A sleeping Mac can't show HOPS: see [how to keep it awake](DEPLOY-DETAILS.md#a-sleeping-mac).

#### Docker

In a terminal, in the folder with HOPS's `docker-compose.yml`: steps 1 and 2 of [Upgrade with
Docker](#upgrade-with-docker) say how to get there. The first line says **Up** when HOPS is on.

```bash
docker compose ps
docker compose stop
docker compose start
docker compose restart
```

### The data folder

Everything HOPS keeps is in one folder: your dashboards, settings, icons, backgrounds and backups. Leave the
files in it to HOPS.

| HOPS runs on | The program | Your data | The logs |
|--------------|-------------|-----------|----------|
| Linux, or a Proxmox container | `/opt/hops/hops` | `/var/lib/hops` | Kept by Linux: see [Logs](#logs) |
| Windows | `C:\Program Files\HOPS\hops.exe` | `C:\ProgramData\HOPS` | `C:\ProgramData\HOPS logs` |
| A Mac | `/Library/Application Support/HOPS/hops` | `/Library/Application Support/HOPS/data` | `/Library/Logs/HOPS` |
| Docker | In the container | `/app/data` in the container, kept in the `hops-data` volume | Kept by Docker: see [Logs](#logs) |

### Other things you may want

| I want to | How |
|-----------|-----|
| Open HOPS on another port | In HOPS: [Changing the port](USER_GUIDE.md#changing-the-port). With Docker: [Customising the port](DEPLOY-DETAILS.md#customising-the-port) |
| Choose which of the computer's addresses HOPS answers on | In HOPS: [Listen on](USER_GUIDE.md#listen-on). If you installed it with `--host`: type [the command with that option](#the-command-with-an-option) again, with the new address |
| Open HOPS by a name, or with `https://` | [Reverse proxy](DEPLOY-DETAILS.md#reverse-proxy) |
| Keep other people out | [Good practice for users](SECURITY.md#good-practice-for-users) in SECURITY.md |
| Move HOPS to another computer | [Move HOPS to another computer](DEPLOY-DETAILS.md#move-hops-to-another-computer) |

### Rolling back to the version you had

An upgrade keeps your old HOPS and its data, so you can go back to them. What you changed since the upgrade
isn't in them.

| HOPS runs on | Follow |
|--------------|--------|
| Linux, or a Proxmox container | [Go back: Linux](DEPLOY-DETAILS.md#go-back-linux) |
| Windows | [Go back: Windows](DEPLOY-DETAILS.md#go-back-windows) |
| A Mac | [Go back: Mac](DEPLOY-DETAILS.md#go-back-mac) |
| Docker | [Go back: Docker](DEPLOY-DETAILS.md#go-back-docker) |
| Linux without systemd | [Go back: Linux without systemd](DEPLOY-DETAILS.md#go-back-linux-without-systemd) |

**Did you have HOPS 2?** Read [Rolling back from 3.x to 2.2.1](DEPLOY-DETAILS.md#rolling-back-from-3x-to-221)
first.

## 5. Remove it

Follow only the part for your system. **It deletes your dashboards too.** Before you start:

- **Do you want to keep your dashboards?** [Make a backup and download it](USER_GUIDE.md#keep-a-copy-somewhere-safe).
- **Do your SSH script tiles run scripts on other computers?** [Uninstall the
  helper](USER_GUIDE.md#uninstall-the-helper) on each of them, while HOPS still runs.

### Uninstall: Linux

In a terminal on that computer:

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

Other folders in `/var/lib` whose names begin with `hops` are older copies of your data, such as `/var/lib/hops-3.2.0`.
You can delete those too.

### Uninstall: Proxmox container

This deletes the container and everything in it. Type these in the Proxmox server's **Shell**.

**Change `<container_number>`** to the container's number, such as `105`, both times:

```bash
pct stop <container_number>
pct destroy <container_number> --purge
```

### Uninstall: Docker

In a terminal, in the folder with HOPS's `docker-compose.yml`. It deletes the container and your data. To keep
the data, leave out `-v`.

```bash
docker compose down -v
```

### Uninstall: Windows

1. Close the **Services** window, **Task Manager** and **Event Viewer**: Windows keeps a service for as long as one of
   these shows it. Then open PowerShell as administrator: click **Start**, type `powershell`, click **Run as
   administrator** on the right, then click **Yes**.
2. Type these lines, one by one. They take away the service, the rule in Windows's firewall and the program:

   ```powershell
   Set-Service HOPSServer -StartupType Disabled; Stop-Service HOPSServer
   sc.exe delete HOPSServer
   Remove-NetFirewallRule -DisplayName 'HOPS server'
   Remove-Item -LiteralPath 'C:\Program Files\HOPS' -Recurse -Force
   ```
3. Type these to delete your data, every copy beside it, and the logs. To keep your data, leave out the first 2:

   ```powershell
   Remove-Item -LiteralPath 'C:\ProgramData\HOPS' -Recurse -Force
   Remove-Item -Path 'C:\ProgramData\HOPS.*' -Recurse -Force
   Remove-Item -LiteralPath 'C:\ProgramData\HOPS logs' -Recurse -Force
   ```

**Did you have the service from the 3.1.0 guide?** Take that away too, before you delete its folder `C:\hops`: type
`Stop-Service HOPS`, and then `sc.exe delete HOPS`.

### Uninstall: Mac

Open **Terminal**: press **Cmd+Space**, type `terminal` and press **Return**. Type these lines, one by one. They stop
HOPS, and delete its service, the program with your data, the logs, and the account that HOPS ran as. If it asks for a
password, type your Mac's; nothing shows as you type it. If the first one says *No such process*, HOPS is off already:
go on.

```bash
sudo launchctl bootout system/lan.hops.server
sudo rm /Library/LaunchDaemons/lan.hops.server.plist
sudo rm -rf "/Library/Application Support/HOPS"
sudo rm -rf /Library/Logs/HOPS
sudo dscl . -delete /Users/_hops
sudo dseditgroup -o delete _hops
```

### Uninstall: what else may be left

- **Did the install command move your HOPS from another folder?** That old HOPS is still there. Delete its program, its
  data folder and the file of its service too. On Windows and a Mac, a folder `HOPS-old-data` can be left beside HOPS's
  own: it is old data that you moved there for the install command, and can go as well.
- **Did you start HOPS yourself, as a program in a folder?** Stop it, and delete the program and its folder `data`.
  Copies that you made when you upgraded are beside them, with a version in their names.

## 6. If something goes wrong

HOPS and its install command say what is wrong and what to do: read that first. Then find what you see here.

| What you see | Go to |
|--------------|-------|
| The install or the upgrade stopped, or its window is closed | [The install or the upgrade stopped](#the-install-or-the-upgrade-stopped) |
| The browser can't connect | [The browser can't open HOPS](#the-browser-cant-open-hops) |
| **HOPS didn't open** | [Other names for HOPS](USER_GUIDE.md#other-names-for-hops) in the User Guide |
| **HOPS isn't available right now** | [HOPS isn't available right now](#hops-isnt-available-right-now) |
| **HOPS is updating** | Wait: HOPS opens by itself. It can take several minutes on a small computer |
| HOPS stops as soon as it starts | [HOPS won't start](#hops-wont-start) |
| HOPS opens, but not with your dashboards | [HOPS opens, but my dashboards are missing](#hops-opens-but-my-dashboards-are-missing) |
| It doesn't take your password | [Forgotten password](#forgotten-password) |
| Something else | HOPS's [log](#logs) usually says why. Or [ask for help](#ask-for-help) |

### The install or the upgrade stopped

**Type the install command again,** as in [step 2](#step-2-type-the-command-for-your-system). It says that it is
still running, or that HOPS is installed, or it shows what it found and asks again. Nothing changes until you
answer `y`.

**Do you start your old HOPS yourself?** Then the command finds it only while it runs:

- **The computer went off or restarted before the end.** On Windows, start your old HOPS, then type the command
  again. On Linux or a Mac, type the line that the command showed below *The work begins* instead: it says which
  data folder is yours.
- **The command put your old HOPS back.** Start it yourself: the command shows the line to type.
- **Your old HOPS doesn't start any more.** Type the command with the option `--from`: see
  [Options](#options-decide-before-you-type-the-command).

What the command showed is also in a file: see [Logs](#logs).

### The browser can't open HOPS

1. **Is HOPS running?** [Running as a system service](#running-as-a-system-service) has the line that checks it
   on each system, and what it shows. If you start HOPS yourself, its window is open. If it isn't running, see [HOPS
   won't start](#hops-wont-start).
2. **On the computer HOPS runs on, open `http://localhost:8080`.** If you use another port, type that. With Docker, it
   is the first number on the line under `ports:` in `docker-compose.yml`. If that computer has no screen, type
   `curl -I http://localhost:8080` in a terminal on it: a first line with `200` in it means that HOPS opens there.
   - **It opens there?** Then the firewall of that computer is keeping the others out: see the part for it below. Or
     [Listen on](USER_GUIDE.md#listen-on) is **This computer only**.
   - **It doesn't open there either?** HOPS may be on another port. In its [log](#logs), find the newest line with
     *server starting*. The port is the number at the end of `addr=`.

#### Windows's firewall

The install command lets HOPS through on a network that Windows calls private. Check that yours is: open **Settings**,
click **Network & internet**, click the network that you use, and choose **Private**. If you have a firewall besides that
of Windows, as in Bitdefender, let `C:\Program Files\HOPS\hops.exe` through it too.

#### The Mac's firewall

Type these 2 lines in Terminal (press **Cmd+Space**, type `terminal` and press **Return**), one after the other. You do
this once: it stays so after an upgrade.

```bash
sudo /usr/libexec/ApplicationFirewall/socketfilterfw --add '/Library/Application Support/HOPS/hops'
sudo /usr/libexec/ApplicationFirewall/socketfilterfw --unblockapp '/Library/Application Support/HOPS/hops'
```

Then try again on the other computer. If HOPS still doesn't open there, restart the Mac (click the Apple menu, then
**Restart**) and try once more.

#### Linux's firewall

In a terminal, type the line for your Linux.

**Change `<port>`** to HOPS's port, normally `8080`:

| Linux | Type |
|-------|------|
| Ubuntu or Debian, with UFW | `sudo ufw allow <port>` |
| Fedora, Rocky Linux or AlmaLinux, with firewalld | `sudo firewall-cmd --permanent --add-port=<port>/tcp && sudo firewall-cmd --reload` |

### HOPS won't start

Read the last lines of [its log](#logs): they say why it stopped.

- **Another program has HOPS's port.** Stop that program, or give it another port. Then start HOPS.
- **`flag provided but not defined`.** The line that starts HOPS has an option that HOPS doesn't know: take it out. If it
  is `--frontend`, see [Upgrading from 2.x](DEPLOY-DETAILS.md#upgrading-from-2x).
- **On a Mac,** check that **hops** is on in **System Settings › General › Login Items**. Turned off there, HOPS can't
  start.

### HOPS opens, but my dashboards are missing

- **Did you install HOPS with the install command?** Type that command again. It changes nothing before you answer, and
  shows what to type to bring your old dashboards in.
- **Do you start HOPS yourself?** It is probably using another data folder: click **ⓘ** (About HOPS) in the top bar to see
  which. Start HOPS with `--data` and the folder that has your data.

### HOPS isn't available right now

HOPS shows this page when it can't open your dashboards safely, for example after an upgrade that failed, or when it
can't open its database. HOPS deleted nothing.

1. **Sign in on that page,** with the password you had. On a phone it may have no **Sign in**: use a computer or a tablet.
   HOPS then says what happened and what to do. Visitors never see that.
2. **Is there no way to sign in?** Then look in [HOPS's log](#logs) for the line with *refusing to start*: it says
   why, and what to do.
   - **It says that HOPS isn't allowed to open its database, or couldn't open it:** check that the disk isn't full,
     and that the account HOPS runs as may read and change [its data folder](#the-data-folder). Then restart HOPS.
   - **It says that the database is damaged:** the lines below it are the steps to put a backup back. With Docker,
     follow [Put a backup back by hand](DEPLOY-DETAILS.md#put-a-backup-back-by-hand) instead.
3. **Does it say to start the HOPS you had before?** [Rolling back](#rolling-back-to-the-version-you-had) has the steps.
   With Docker, it is enough to put your old version back on the `image:` line of `docker-compose.yml`, such as
   `image: ghcr.io/weaversgrainthorpe/hops:3.1.0`, and to type `docker compose up -d`.
4. **Was it no upgrade, and don't its steps help?** [Put a backup back by
   hand](DEPLOY-DETAILS.md#put-a-backup-back-by-hand).

### Forgotten password

On the computer HOPS runs on, type the line for yours. It shows a temporary password, and signs out every
browser. Sign in with it, and HOPS asks you to choose a new one. HOPS can keep running while you do this.

| HOPS runs on | Type this |
|--------------|-----------|
| Linux, in a terminal | `sudo /opt/hops/hops reset-password` |
| A Proxmox container, in the **Shell** of the Proxmox server | **Change `<container_number>`** to its number, such as `105`: `pct exec <container_number> -- /opt/hops/hops reset-password` |
| Windows, in PowerShell opened as administrator (click **Start**, type `powershell`, click **Run as administrator** on the right, then click **Yes**) | `& 'C:\Program Files\HOPS\hops.exe' reset-password` |
| A Mac, in Terminal (press **Cmd+Space**, type `terminal` and press **Return**) | `sudo "/Library/Application Support/HOPS/hops" reset-password` |
| Docker, in a terminal | `docker exec hops ./hops reset-password` |
| Linux or a Mac, a program you start yourself, in its folder | **Change `<program_name>`** to your program's name, such as `hops-linux-amd64`: `./<program_name> reset-password` |
| Windows, a program you start yourself, in PowerShell, in its folder | `.\hops-windows-amd64.exe reset-password` |

**Did it find no HOPS data, or more than one HOPS?** Choose the data folder yourself: **change `<data_folder>`**
to that folder, such as `/home/sam/hops/data`, and type the same line with ` --data '<data_folder>'` at its end.

- **Which data folder is yours?** If a browser is still signed in, click **ⓘ** (About HOPS) in the top bar, or in its ☰
  menu: it shows the folder. If not, the install command named the folder of your old HOPS at its end: see [Logs](#logs).
- **It shows a user name too?** Then the data is as an older version left it, such as after going back to 3.1.0. That
  version asks for the user name as well as the password.

### Logs

HOPS's log says what it does and what went wrong. The easiest place to read it is a page in HOPS: see
[Logs](USER_GUIDE.md#logs) in the User Guide. If HOPS doesn't open, type this on the computer HOPS runs on. The
last column shows what the install command said, the last time you typed it.

| HOPS runs on | Show HOPS's log | Show the install command's log |
|--------------|-----------------|--------------------------------|
| Linux, in a terminal. In a Proxmox container, leave out the word `sudo` | `sudo journalctl -u hops --since today` | `sudo cat /var/log/hops-install.log` |
| Windows, in PowerShell opened as administrator (click **Start**, type `powershell`, click **Run as administrator** on the right, then click **Yes**) | `Get-Content -LiteralPath 'C:\ProgramData\HOPS logs\hops.log' -Encoding UTF8 -Tail 50` | `Get-Content -LiteralPath 'C:\ProgramData\HOPS logs\install.log' -Encoding UTF8` |
| A Mac, in Terminal (press **Cmd+Space**, type `terminal` and press **Return**) | `sudo tail -n 50 /Library/Logs/HOPS/hops.log` | `sudo cat /Library/Logs/HOPS/install.log` |
| Docker, in a terminal, in the folder with HOPS's `docker-compose.yml` | `docker compose logs hops` | There is none |

The install command's log is of the last time you typed it. The time before is in a file with `.1` at the end of its
name. **If you start HOPS yourself,** its log is in the window it runs in. [Logs](DEPLOY-DETAILS.md#logs) in the second
document says how to follow the log as HOPS writes it, and how to read a line of it.

### Ask for help

Didn't this help? [Open an issue](https://github.com/weaversgrainthorpe/HOPS/issues) and say what you did, what you
saw, and which system HOPS runs on. Add the lines of [the log](#logs) from around the time it happened.

## The rare cases

Most people never need these. They are in a second document, [Installation & Deployment: the
details](DEPLOY-DETAILS.md).

| I want to | Go to |
|-----------|-------|
| Run HOPS without installing it, or on a Linux without systemd | [Binary download](DEPLOY-DETAILS.md#binary-download) |
| Change the port or Network Discovery in Docker | [Docker](DEPLOY-DETAILS.md#docker) |
| Put the data in another folder, or close it to other people | [The data folder](DEPLOY-DETAILS.md#the-data-folder) |
| Change the service, or keep a Mac awake | [Running as a system service](DEPLOY-DETAILS.md#running-as-a-system-service) |
| Open HOPS by a name, or from outside my home | [Reverse proxy](DEPLOY-DETAILS.md#reverse-proxy) |
| Upgrade on a Linux without systemd, or from HOPS 2 | [Upgrading](DEPLOY-DETAILS.md#upgrading) |
| Go back to the version I had | [Rolling back from 3.2.0 to 3.1.0](DEPLOY-DETAILS.md#rolling-back-from-320-to-310) |
| Put a backup back when HOPS doesn't open | [Put a backup back by hand](DEPLOY-DETAILS.md#put-a-backup-back-by-hand) |
| Move HOPS to another computer | [Move HOPS to another computer](DEPLOY-DETAILS.md#move-hops-to-another-computer) |
| Build HOPS myself | [Development Setup](CONTRIBUTING.md#development-setup) in CONTRIBUTING.md |

### HTTPS

HOPS gets HTTPS from another program, a reverse proxy: [Reverse proxy](DEPLOY-DETAILS.md#reverse-proxy) has the
steps.
