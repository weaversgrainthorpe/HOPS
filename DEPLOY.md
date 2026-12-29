# HOPS Installation & Deployment Guide

**Version 3.2.0**

On most computers, one command installs HOPS, and the same command upgrades it. Find your computer in the table
below, and follow only the part for that one. What you can do inside HOPS is in the [User Guide](USER_GUIDE.md),
and what is different in each version is in the [Changelog](CHANGELOG.md).

Rare cases are in a second document: [When you need more](#when-you-need-more) says what is there.

## Which computer will HOPS run on?

| You have | Follow |
|----------|--------|
| A Linux computer, a Linux virtual machine or a Raspberry Pi | [Linux computer or Raspberry Pi](#linux-computer-or-raspberry-pi) |
| A Proxmox server, and you want HOPS in a container on it | [Proxmox](#proxmox) |
| A Windows computer | [Windows](#windows) |
| A Mac | [Mac](#mac) |
| Docker, on any computer | [Docker](#docker) |

HOPS runs on one computer, best one that stays on. Everything else in your home (computers, phones, tablets)
opens it in a web browser, with nothing to install on them.

- **The computer needs a 64-bit system,** as almost every one has. A Raspberry Pi has to be a Pi 3, 4, 5 or Zero
  2 W with the 64-bit Raspberry Pi OS. The original Pi Zero and Zero W can't run HOPS.
- **Is it a virtual machine,** on Proxmox or anything else? Follow the part for the system inside it.
- **Not tried yet:** a Mac with an Apple chip, and Windows on a computer with an ARM processor. If you have one,
  please [say how it went](https://github.com/weaversgrainthorpe/HOPS/issues).
- **Only want to try HOPS?** [Run it without installing it](DEPLOY-DETAILS.md#binary-download). To build it
  yourself, see [Development Setup](CONTRIBUTING.md#development-setup).

## Linux computer or Raspberry Pi

### Install on Linux

1. Open a terminal on that computer, or connect to it with SSH.
2. Type this and press **Enter**. If it asks for a password, type your Linux one; nothing shows as you type it.
   If it says `sudo: command not found`, sign in as `root` and leave out the word `sudo`. If it says
   `curl: command not found`, type `sudo apt-get install -y curl ca-certificates` first, then this again.

   ```bash
   curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash
   ```
3. It shows what it will do, and asks. Type `y` and press **Enter**.
4. When it says *HOPS 3.2.0 is installed and running*, open the address it shows in a web browser, and [sign
   in](#open-it-and-sign-in).

HOPS starts whenever the computer does. **It couldn't install HOPS?** It says why, and what to do. [If something
goes wrong](DEPLOY-DETAILS.md#if-something-goes-wrong) has more. If it says that this computer doesn't use
systemd, follow [Binary download](DEPLOY-DETAILS.md#binary-download).

### Upgrade on Linux

1. Open a terminal on the computer HOPS runs on, or connect to it with SSH. If you start HOPS yourself, leave it
   running, so that the command finds it.
2. Type the same command as for installing, and press **Enter**:

   ```bash
   curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash
   ```
3. It shows the HOPS it found and what it will do, and asks. If that is right, type `y` and press **Enter**. If
   it isn't, press only **Enter**: then nothing is changed. If it found no HOPS, do that too, start your HOPS,
   and type the command again.
4. When it says *HOPS 3.2.0 is installed and running, with all your data*, open HOPS at the same address as
   before.

It keeps your dashboards, settings, icons, backgrounds and password. Your old HOPS is kept too, so you can [go
back](#rolling-back-to-the-version-you-had).

**It couldn't upgrade HOPS?** It puts your old HOPS back, and says why and what to do. [If something
goes wrong](DEPLOY-DETAILS.md#if-something-goes-wrong) has more. If it says that this computer doesn't use
systemd, follow [Steps for Linux without systemd](DEPLOY-DETAILS.md#steps-for-linux-without-systemd).

### Options

They go at the end of the command, after `bash -s --`: see [all of them](DEPLOY-DETAILS.md#options). For
example, this has HOPS answer on one address of the computer only, and not on every address it has. It works for
a HOPS that is there already, too.

**Change `<address>`** to that address, such as `192.168.1.10`, or to `0.0.0.0` for every address:

```bash
curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash -s -- --host <address>
```

## Proxmox

A Proxmox container is a small Linux system of its own, so the command to install HOPS in it is the same as on
any Linux computer.

### A new container with HOPS in it

1. In the Proxmox web page, click your server's name on the left, then **Shell**. A window opens for typing
   commands.
2. Type these 2 lines, one after the other:

   ```bash
   curl -fsSLO https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-proxmox.sh
   bash hops-proxmox.sh
   ```
3. It shows the settings of the container it will make, such as its number, its name and its size. To go ahead
   with them, choose **Install** and press **Enter**. To change one first, choose **Change**. If it asks `[y/N]`
   instead, type `y` and press **Enter**.
4. It makes the container and installs HOPS in it, which can take a few minutes. When it says **Open HOPS**,
   open the address it shows there in a web browser, and [sign in](#open-it-and-sign-in).

The container starts whenever the Proxmox server does, and HOPS with it. To upgrade HOPS later, follow the next
part. **It couldn't do it?** It says why, and what to do. [Proxmox
container](DEPLOY-DETAILS.md#proxmox-container-hops-proxmoxsh) has more, and says what each setting is.

### HOPS in a container you already have

These steps install HOPS in the container. If HOPS is in it already, they upgrade it.

1. In the Proxmox web page, find the container on the left. Its number is in front of its name.
2. Click your server's name on the left, then **Shell**, and go into the container.

   **Change `<container_number>`** to its number, such as `105`:

   ```bash
   pct enter <container_number>
   ```
3. You are in the container. Type this and press **Enter**. If it says `curl: command not found`, type
   `apt-get install -y curl ca-certificates` first, then this again:

   ```bash
   curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | bash
   ```
4. It shows what it found and what it will do, and asks. If that is right, type `y` and press **Enter**. If it
   isn't, press only **Enter**: then nothing is changed.
5. When it says *HOPS 3.2.0 is installed and running*, type `exit` to leave the container. Open the address it
   showed in a web browser. If this HOPS is new, [sign in](#open-it-and-sign-in) for the first time.

HOPS starts whenever the container does. An upgrade keeps your dashboards, settings, icons, backgrounds and
password. Your old HOPS is kept too, so you can [go back](#rolling-back-to-the-version-you-had).

**It couldn't install or upgrade HOPS?** It says why, and what to do. If there was an old HOPS, it puts that one
back. [If something goes wrong](DEPLOY-DETAILS.md#if-something-goes-wrong) has more.

## Windows

### Install on Windows

1. Open PowerShell as administrator: click **Start**, type `powershell`, click **Run as administrator** on the
   right, then click **Yes**. A window opens for typing commands.
2. Type this there and press **Enter**:

   ```powershell
   irm https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.ps1 | iex
   ```
3. It shows what it will do, and asks. Type `y` and press **Enter**. Keep the window open until the end.
4. When it says *HOPS 3.2.0 is installed and running*, open the address it shows in a web browser, and [sign
   in](#open-it-and-sign-in). You can close the window.

HOPS starts whenever the computer does. **It couldn't install HOPS?** It says why, and what to do. [If something
goes wrong](DEPLOY-DETAILS.md#if-something-goes-wrong) has more.

### Upgrade on Windows

1. If you start HOPS yourself, leave it running, so that the command finds it. If the **Services** window,
   **Task Manager** or **Event Viewer** is open, close it.
2. On the computer HOPS runs on, open PowerShell as administrator: click **Start**, type `powershell`, click
   **Run as administrator** on the right, then click **Yes**.
3. Type the same command as for installing, and press **Enter**:

   ```powershell
   irm https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.ps1 | iex
   ```
4. It shows the HOPS it found and what it will do, and asks. If that is right, type `y` and press **Enter**. If
   it isn't, press only **Enter**: then nothing is changed. If it found no HOPS, do that too, start your HOPS,
   and type the command again.
5. Keep this window open until the end. If you start HOPS yourself, it asks you to close the other window, the
   one that HOPS runs in.
6. When it says *HOPS 3.2.0 is installed and running, with all your data*, open HOPS at the same address as
   before.

It keeps your dashboards, settings, icons, backgrounds and password. Your old HOPS is kept too, so you can [go
back](#rolling-back-to-the-version-you-had).

**It couldn't upgrade HOPS?** It puts your old HOPS back, and says why and what to do. [If something
goes wrong](DEPLOY-DETAILS.md#if-something-goes-wrong) has more.

### Options on Windows

They go at the end of a longer form of the command, in PowerShell opened as administrator: see [all of
them](DEPLOY-DETAILS.md#options-on-windows). For example, this has HOPS answer on one address of the computer
only, and not on every address it has. It works for a HOPS that is there already, too.

**Change `<address>`** to that address, such as `192.168.1.10`, or to `0.0.0.0` for every address:

```powershell
& ([scriptblock]::Create((irm https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.ps1))) -Host <address>
```

## Mac

### Install on a Mac

The Mac needs macOS 13 or newer.

1. Open **Terminal**: press **Cmd+Space**, type `terminal` and press **Return**. A window opens for typing
   commands.
2. Type this there and press **Return**. It asks for your Mac's password; nothing shows as you type it:

   ```bash
   curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash
   ```
3. It shows what it will do, and asks. Type `y` and press **Return**.
4. When it says *HOPS 3.2.0 is installed and running*, open the address it shows in a web browser, and [sign
   in](#open-it-and-sign-in).

HOPS starts whenever the Mac does. A sleeping Mac can't show HOPS: see [how to keep it
awake](DEPLOY-DETAILS.md#a-sleeping-mac).

**It opens on the Mac, but not on another computer?** See [The Mac's
firewall](DEPLOY-DETAILS.md#the-macs-firewall). **It couldn't install HOPS?** It says why, and what to do. [If
something goes wrong](DEPLOY-DETAILS.md#if-something-goes-wrong) has more.

### Upgrade on a Mac

1. On the Mac HOPS runs on, open **Terminal**: press **Cmd+Space**, type `terminal` and press **Return**. If you
   start HOPS yourself, leave it running, so that the command finds it.
2. Type the same command as for installing, and press **Return**. It asks for your Mac's password; nothing shows
   as you type it:

   ```bash
   curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash
   ```
3. It shows the HOPS it found and what it will do, and asks. If that is right, type `y` and press **Return**. If
   it isn't, press only **Return**: then nothing is changed. If it found no HOPS, do that too, start your HOPS,
   and type the command again.
4. When it says *HOPS 3.2.0 is installed and running, with all your data*, open HOPS at the same address as
   before.

It keeps your dashboards, settings, icons, backgrounds and password. Your old HOPS is kept too, so you can [go
back](#rolling-back-to-the-version-you-had).

**It couldn't upgrade HOPS?** It puts your old HOPS back, and says why and what to do. [If something
goes wrong](DEPLOY-DETAILS.md#if-something-goes-wrong) has more.

### Options on a Mac

They go at the end of the command, after `bash -s --`: see [all of them](DEPLOY-DETAILS.md#options-on-a-mac).
For example, this has HOPS answer on one address of the Mac only, and not on every address it has. It works for
a HOPS that is there already, too.

**Change `<address>`** to that address, such as `192.168.1.10`, or to `0.0.0.0` for every address:

```bash
curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash -s -- --host <address>
```

## Docker

This part is for people who already use Docker. HOPS doesn't need it.

### Install with Docker

1. Open a terminal on the computer Docker runs on.
2. Type these lines. They make a folder called `hops`, download HOPS's `docker-compose.yml` into it, and start
   HOPS. (In Windows PowerShell, type `curl.exe` in place of `curl`.)

   ```bash
   mkdir hops
   cd hops
   curl -LO https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/docker-compose.yml
   docker compose up -d
   ```
3. On that computer, open **http://localhost:8080** in a web browser, and [sign in](#open-it-and-sign-in).

HOPS starts whenever Docker does.

**Network Discovery** in Docker misses devices such as smart TVs and speakers, unless you set it up for them:
[Network Discovery on Docker](DEPLOY-DETAILS.md#network-discovery-on-docker--important) shows the setting.

<a id="steps-for-docker"></a>
### Upgrade with Docker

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
   Type `docker compose start`, which starts your HOPS again, and see [Steps for
   Docker](DEPLOY-DETAILS.md#steps-for-docker).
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

## Open it and sign in

1. In a web browser on any computer, phone or tablet in your home, open the address that the install showed you.
2. HOPS opens on its Sample dashboard. Click the **gear** at the top right and type the password `admin`.
3. HOPS asks you to choose a password of your own, and then it is ready.

**Did the install show no address?** On the computer HOPS runs on, open **http://localhost:8080**. On any other
computer or phone, put that computer's address in place of `localhost`, for example `http://192.168.1.10:8080`.
To find that address, type this on the computer HOPS runs on, in the window you used to install it:

- **Linux:** `hostname -I`. It is the first one shown.
- **Windows:** `ipconfig`. It is on the line **IPv4 Address**. If there are more of these lines, take the one
  with an address on the line **Default Gateway** below it.
- **Mac:** `ifconfig | grep "inet " | grep -v 127.0.0.1`. It is after the word *inet*, in the first line shown.

**A page titled *HOPS didn't open*?** [Other names for HOPS](USER_GUIDE.md#other-names-for-hops) says what to
do. **Nothing opens?** See [Can't reach the web interface](DEPLOY-DETAILS.md#cant-reach-the-web-interface).

**Next:** make a dashboard of your own with [Zero to Dashboard Hero](QUICKSTART.md), step by step. Or
[import](USER_GUIDE.md#import) the one you have in Homer, Dashy or Heimdall, or let HOPS [look for the services
on your network](USER_GUIDE.md#starting-a-scan).

## Running as a system service

HOPS runs in the background, and starts with the computer. To check it, or to turn it off for a while, use the
lines for your computer. They are always in this order: **check, stop, start, restart**. Type only the one you
need. To change the service, or to write your own, see [Running as a system
service](DEPLOY-DETAILS.md#running-as-a-system-service) in the second document.

### Linux

In a terminal on that computer. The first line says **active (running)** when HOPS is on; press **q** to leave
it. In a Proxmox container, [go into it](#hops-in-a-container-you-already-have) first, and leave out the word
`sudo`.

```bash
sudo systemctl status hops
sudo systemctl stop hops
sudo systemctl start hops
sudo systemctl restart hops
```

### Windows

In PowerShell opened as administrator: click **Start**, type `powershell`, click **Run as administrator** on the
right, then click **Yes**. The first line says **Running** when HOPS is on.

```powershell
Get-Service HOPSServer
Stop-Service HOPSServer
Start-Service HOPSServer
Restart-Service HOPSServer
```

### Mac

In **Terminal**: press **Cmd+Space**, type `terminal` and press **Return**. If it asks for a password, type your
Mac's; nothing shows as you type it. The first line shows a long list, with `state = running` in it when HOPS is
on. The third is for when HOPS is off, and the last for when it is on.

```bash
sudo launchctl print system/lan.hops.server
sudo launchctl bootout system/lan.hops.server
sudo launchctl bootstrap system /Library/LaunchDaemons/lan.hops.server.plist
sudo launchctl kickstart -k system/lan.hops.server
```

### Docker

In a terminal, in the folder with HOPS's `docker-compose.yml`: steps 1 and 2 of [Upgrade with
Docker](#upgrade-with-docker) say how to get there. The first line says **Up** when HOPS is on. To restart HOPS,
type the second line and then the third.

```bash
docker compose ps
docker compose stop
docker compose start
```

## The data folder

Everything HOPS keeps is in one folder: your dashboards, settings, icons, backgrounds and backups. Leave the
files in it to HOPS.

| HOPS runs on | The program | Your data | The logs |
|--------------|-------------|-----------|----------|
| Linux, or a Proxmox container | `/opt/hops/hops` | `/var/lib/hops` | Kept by Linux: see [Logs](#logs) |
| Windows | `C:\Program Files\HOPS\hops.exe` | `C:\ProgramData\HOPS` | `C:\ProgramData\HOPS logs` |
| A Mac | `/Library/Application Support/HOPS/hops` | `/Library/Application Support/HOPS/data` | `/Library/Logs/HOPS` |
| Docker | In the container | `/app/data` in the container, kept in the `hops-data` volume | Kept by Docker: see [Logs](#logs) |

[The data folder](DEPLOY-DETAILS.md#the-data-folder) in the second document says what is in it, how to use another one,
and who can open it.

## Logs

HOPS's log says what it does and what went wrong. The easiest place to read it is a page in HOPS: see
[Logs](USER_GUIDE.md#logs) in the User Guide. If HOPS doesn't open, type this on the computer HOPS runs on:

| HOPS runs on | Type this |
|--------------|-----------|
| Linux, in a terminal. In a Proxmox container, leave out the word `sudo` | `sudo journalctl -u hops --since today` |
| Windows, in PowerShell opened as administrator (click **Start**, type `powershell`, click **Run as administrator** on the right, then click **Yes**) | `Get-Content -LiteralPath 'C:\ProgramData\HOPS logs\hops.log' -Encoding UTF8 -Tail 50` |
| A Mac, in Terminal (press **Cmd+Space**, type `terminal` and press **Return**) | `sudo tail -n 50 /Library/Logs/HOPS/hops.log` |
| Docker, in a terminal, in the folder with HOPS's `docker-compose.yml` | `docker compose logs hops` |

[Logs](DEPLOY-DETAILS.md#logs) in the second document says how to follow the log as HOPS writes it, and where the
install command keeps its own.

## Forgotten password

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
[Forgotten password](DEPLOY-DETAILS.md#forgotten-password) in the second document says how to find out which folder is
yours, and what to do if it shows a user name too.

## Rolling back to the version you had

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

## When you need more

Most people never need these. Most of them are in the second document, [Installation & Deployment: the
details](DEPLOY-DETAILS.md).

| I want to... | Go to |
|--------------|-------|
| Open HOPS by a name, or from outside my home | [Reverse proxy](DEPLOY-DETAILS.md#reverse-proxy) |
| Open HOPS on another port | [Changing the port](USER_GUIDE.md#changing-the-port) in the User Guide. With Docker: [Customising the port](DEPLOY-DETAILS.md#customising-the-port) |
| Know what to do when an install or an upgrade stopped | [If something goes wrong](DEPLOY-DETAILS.md#if-something-goes-wrong) |
| Upgrade an old HOPS that doesn't start any more | [Your old HOPS doesn't start any more](DEPLOY-DETAILS.md#your-old-hops-doesnt-start-any-more) |
| Use other options of the command | [Options](DEPLOY-DETAILS.md#options), [on Windows](DEPLOY-DETAILS.md#options-on-windows) or [on a Mac](DEPLOY-DETAILS.md#options-on-a-mac) |
| Choose the settings of a new Proxmox container | [Proxmox container](DEPLOY-DETAILS.md#proxmox-container-hops-proxmoxsh) |
| Use Network Discovery with Docker | [Network Discovery on Docker](DEPLOY-DETAILS.md#network-discovery-on-docker--important) |
| Put the data in another folder, or close it to other people | [The data folder](DEPLOY-DETAILS.md#the-data-folder) |
| Change the service, or keep a Mac awake | [Running as a system service](DEPLOY-DETAILS.md#running-as-a-system-service) |
| Make a backup, or go back to one | [Backups](USER_GUIDE.md#backups) in the User Guide |
| Put a backup back when HOPS doesn't open | [Put a backup back by hand](DEPLOY-DETAILS.md#put-a-backup-back-by-hand) |
| Move HOPS to another computer | [Move HOPS to another computer](DEPLOY-DETAILS.md#move-hops-to-another-computer) |
| Take HOPS off a computer | [Uninstalling](DEPLOY-DETAILS.md#uninstalling) |
| Come from HOPS 2 | [Upgrading from 2.x](DEPLOY-DETAILS.md#upgrading-from-2x) |
| Run HOPS without installing it | [Binary download](DEPLOY-DETAILS.md#binary-download) |
| Upgrade HOPS on a Linux without systemd | [Steps for Linux without systemd](DEPLOY-DETAILS.md#steps-for-linux-without-systemd) |
| Fix something that isn't working | [Troubleshooting](DEPLOY-DETAILS.md#troubleshooting) |
| Keep other people out | [Good practice for users](SECURITY.md#good-practice-for-users) in SECURITY.md |

### HTTPS

HOPS gets HTTPS from another program, a reverse proxy: [Reverse proxy](DEPLOY-DETAILS.md#reverse-proxy) has the
steps.
