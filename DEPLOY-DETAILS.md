# HOPS Installation & Deployment: the details

To install, open or upgrade HOPS, follow the [Installation & Deployment Guide](DEPLOY.md). This document has
everything else: options, Docker, going back, removing HOPS, and what to do when something goes wrong. Find what you
want in the table, and read only that part.

What you can do inside HOPS is in the [User Guide](USER_GUIDE.md), and what is different in each version is in
the [Changelog](CHANGELOG.md).

| I want to... | Go to |
|--------------|-------|
| Fix something that went wrong | [If something goes wrong](#if-something-goes-wrong) |
| Get in when I forgot my password | [Forgotten password](#forgotten-password) |
| Know what the install does to my computer | [What the install does to your computer](#what-the-install-does-to-your-computer) |
| See whether HOPS was tried on a system like mine | [Where HOPS runs](#where-hops-runs) |
| Have HOPS answer on one address, install without GitHub, or use another option | [Options](#options-decide-before-you-type-the-command) |
| Upgrade HOPS on Proxmox, or install it in a container I have | [HOPS in a container you already have](#hops-in-a-container-you-already-have) |
| Check what the install shows me | [What the install shows](#what-the-install-shows) |
| Sign in for the first time, or find HOPS's address again | [Opening HOPS](#opening-hops) |
| Run HOPS without installing it, or on a Linux without systemd | [Binary download](#binary-download) |
| Install or upgrade with Docker, or change its port or Network Discovery | [Docker](#docker) |
| Find my data, put it in another folder, or close it to other people | [The data folder](#the-data-folder) |
| Check, stop, start or restart HOPS, change the service, or keep a Mac awake | [Running as a system service](#running-as-a-system-service) |
| Open HOPS by a name, with HTTPS, or from outside my home | [Reverse proxy](#reverse-proxy) |
| Let only this computer reach HOPS, such as a reverse proxy on it | [Listen on](USER_GUIDE.md#listen-on) in the User Guide |
| Keep other people out | [Good practice for users](SECURITY.md#good-practice-for-users) in SECURITY.md |
| Upgrade on a Linux without systemd, or from HOPS 2 | [Upgrading](#upgrading) |
| Go back to the version I had | [Going back](#going-back) |
| Put a backup back when HOPS doesn't open | [Put a backup back by hand](#put-a-backup-back-by-hand) |
| Move HOPS to another computer | [Move HOPS to another computer](#move-hops-to-another-computer) |
| Remove HOPS from a computer | [Remove HOPS](#remove-hops) |
| Read HOPS's log | [Logs](#logs) |

## What the install does to your computer

It first shows a plan, and changes nothing until you answer `y`. This is what it sets up:

| | Linux | macOS | Windows |
|---|-------|-------|---------|
| It runs in the background as | the service `hops`, under an account of its own, `hops` | the service `lan.hops.server`, under an account of its own, `_hops` | the service **HOPS server**, under an account of its own, `NT SERVICE\HOPSServer` |
| The firewall | Not changed. If one is on, you [let HOPS's port through it](#linuxs-firewall) yourself | Not changed. If it is on, you [let HOPS through it](#the-macs-firewall) with 2 lines | Changed for you: the install [lets HOPS through it](#windowss-firewall) |

The program and your data go in folders of HOPS's own: [The data folder](#the-data-folder) lists them for each system.
Its [logs](#logs) are in a place of their own.
HOPS starts as soon as it is installed, and again whenever the computer starts. Nothing else on the computer is
changed. In a Proxmox container, it is as under Linux, inside the container. With Docker, everything is inside
Docker.

**If a HOPS is already on the computer,** the same command upgrades it. It looks for your HOPS,
and shows you what it found. It copies your data first and keeps the old program, so that you can
go back. You don't have to delete those: the next upgrade replaces both. If your HOPS was in
another folder, the new one goes in HOPS's own folders, and the old one stays where it was with
its data, turned off. Delete it once you are sure that you won't go back:
[SECURITY.md](SECURITY.md#the-security-model-in-brief) says why. If the upgrade doesn't work, the
command puts the old one back by itself and says why.

**On Linux, was only its data in another folder?** Then HOPS goes on using that folder: **don't delete
it,** unless the plan said that your data is copied to `/var/lib/hops`. The old program is in
`/opt/hops/previous`.

## Where HOPS runs

| System | What it needs | Tried for this version on |
|--------|---------------|---------------------------|
| **Linux** | A 64-bit distribution that uses systemd, as nearly all do, on an Intel, AMD or ARM processor | Debian 13, Ubuntu 24.04, Rocky Linux 8.10 and 9.9, Raspberry Pi OS (64-bit) |
| **macOS** | macOS 13 or newer | macOS 14, on a Mac with an Intel processor |
| **Windows** | Windows 10 or 11, 64-bit | Windows 11 |
| **Proxmox VE** | A Proxmox server. HOPS runs in a container on it, which HOPS's own script makes for you | Proxmox VE 9.3 |
| **Docker** | Docker with Compose, for people who already run their programs in Docker | Docker on Linux |

- **Not proven, but expected to work:** a Mac with an Apple chip, Windows 10, Windows 11 on an ARM processor, and
  other Linux distributions (Fedora, AlmaLinux, Linux Mint and so on), as HOPS is one self-contained program that
  uses nothing from the distribution but systemd. Do you run HOPS on one of these? Please [tell us](https://github.com/weaversgrainthorpe/HOPS/issues): if
  something goes wrong, and just as much if it works.

### What else the install needs

- **An internet connection on that computer while it installs.** It downloads HOPS, about 75 MB, from GitHub. Once
  installed, HOPS needs no internet.
- **Port 8080 free.** A new HOPS always starts on port 8080. If another program has that port, the install says
  which one, and changes nothing. You can give HOPS another port afterwards, in its Settings.
- **Very little else:** 256 MB of memory is enough.

## Options: decide before you type the command

**Most people need none of these.** Each row is a requirement you might have. If one is yours, add its option to
the command in [2. Install or upgrade](DEPLOY.md#2-install-or-upgrade). If none is, type the command as it stands.

| Requirement | Add this option | What it does |
|-------------|-----------------|--------------|
| HOPS answers on only one of the computer's network addresses. This matters when the computer has more than one: say, one on your home network and one on a guest or VPN network | `--host <address>` | HOPS answers on that address only. Without it, HOPS answers on every address the computer has, which is right for most homes and home labs |
| Upgrade an old HOPS that doesn't start any more, so the command can't find it | `--from '<folder>'` | Tells it where your data is: the folder with the file `hops.db` in it, such as `/home/sam/hops/data`. If you started HOPS yourself, it is normally the folder `data` beside the program |
| Install a particular version, not the newest | `--version <version>` | Installs that version, such as `3.2.0`. It can't be older than 3.2.0 |
| Install on a computer that can't reach GitHub | `--url <address>` | Downloads from a folder on a web server of your own that holds the files of a HOPS release |
| Run the command from a script of your own, with nobody there to answer | `--yes` | Doesn't ask, and goes ahead |

To use one of these options, type the command as shown in [The command with an option](#the-command-with-an-option).

**With `--url`, change the address in the command too,** as the command gets its first file from there. Put your
own folder's address in place of `https://github.com/weaversgrainthorpe/HOPS/releases/latest/download` and keep
`/install.sh` after it (on Windows, `/install.ps1`). Copy all the files of the release to that folder first.

**`--host` stays until you change it,** also when you type the command without it. To have HOPS answer on every address
again, type the command with `--host 0.0.0.0`. While HOPS is started with `--host`,
[Listen on](USER_GUIDE.md#listen-on) in its Settings can't be changed. If you start HOPS yourself, take `--host` out of
the line that starts it, to change **Listen on** again. On Windows and a Mac, the service that the command makes keeps the
option. On Linux, the note on the **Listen on** row says how to take it out of the service. **Listen on** can't choose one
of the computer's addresses: only `--host` does that.

### The command with an option

This is only for an option that you chose in [Options](#options-decide-before-you-type-the-command). The command
gets a longer ending, and the option goes last. Steps 3 and 4 in [the
guide](DEPLOY.md#2-install-or-upgrade) are the same.

An option also works for a HOPS that is installed already, such as `--host` to change its address. The command upgrades
HOPS first if there is a newer version.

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

**Change `<option>`** to the option with its value, such as `--host 192.168.1.10`:

```powershell
& ([scriptblock]::Create((irm https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.ps1))) <option>
```

#### Options on Proxmox

The script that makes a new container has options of its own, for the container's settings. To see them, and
change nothing, type this in the Proxmox server's **Shell**, once the first of [the
guide's 2 lines for Proxmox](DEPLOY.md#2-install-or-upgrade) has downloaded the file:

```bash
bash hops-proxmox.sh --help
```

## HOPS in a container you already have

**Upgrading on Proxmox,** or installing in a container you already have: go into the container, and type the
Linux command there without the word `sudo`.

1. Go into the container. Its number is in front of its name, on the left of the Proxmox web page.

   **Change `<container_number>`** to that number, such as `105`:

   ```bash
   pct enter <container_number>
   ```
2. The line you type on now begins with `root@` and the container's name. Type:

   ```bash
   curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | bash
   ```

   If it says `curl: command not found`, type `apt-get update && apt-get install -y curl ca-certificates` in a Debian
   or Ubuntu container, and then the command again.
3. When it has finished, type `exit` to leave the container.

## What the install shows

This is what you see in steps 3 and 4 of [Install or upgrade](DEPLOY.md#2-install-or-upgrade) in the guide.

**Upgrading on Windows?** Before you type the command, close the **Services** window, **Task Manager** and **Event
Viewer** if one is open.

### Read what it shows, and answer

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
The HOPS you have now is kept, with that copy of its data, so you can go back. If one is
kept from an earlier upgrade, it is deleted once the new one works.
```

Check that the HOPS it found is yours, then type `y` and press **Enter**. If it says that it found no HOPS, but you
have one: press only **Enter**, start your HOPS, and type the command again. [The install or the upgrade
stopped](#the-install-or-the-upgrade-stopped) says why, and what to do if your HOPS doesn't start any more.

**Proxmox, the first time:** it shows the settings of the container it will make: its number, its name `hops`, 1
processor core, 256 MB of memory, a 2 GB disk, and an address from your router. Choose **Install** to go ahead with
them, or **Change** to alter one first. If it asks `[y/N]` instead, type `y` and press **Enter**.

### Wait for the last lines

It takes a minute or two, and a few minutes for a new Proxmox container. **On Windows, keep the window open until
the end.** The last lines say that it worked, and give you the address to open:

```
HOPS 3.2.0 is installed and running.

To open it, type this in a web browser:
  http://192.168.1.10:8080
```

**Proxmox, the first time:** it shows many lines while it makes the container, and there can be warnings about
`locale` among them. Those come from the new container setting itself up, and do no harm. What counts is the end:
it says **Open HOPS**, with the address your router gave the new container, and the container's number after
`pct enter`. Write both down: the address opens HOPS, and the number is what you type to upgrade or remove it later.

**Upgrading:** it ends with *HOPS 3.2.0 is installed and running, with all your data*, and says where your old HOPS is
kept. Your dashboards, settings, icons, backgrounds and password come with you. [The upgrade's
report](USER_GUIDE.md#upgrading-from-300-301-or-310) in HOPS lists what couldn't come across, such as [a picture from
another website](USER_GUIDE.md#pictures-hops-removed) that HOPS couldn't copy.

**It didn't work?** It says why, and what to do. See [If something goes wrong](#if-something-goes-wrong).

## Opening HOPS

HOPS has no window of its own: you open it in a web browser. The computer it runs on doesn't need a screen, and
nothing is installed on the computers, phones and tablets that you open it on.

1. **In the browser's address bar, type the whole address that the install showed.** It looks like this:

   ```
   http://192.168.1.10:8080
   ```
   - It begins with `http://`, not `https://`.
   - The numbers in the middle are the address of the computer HOPS runs on. Yours will differ from the example.
   - It ends with `:8080`, the port. Without it, the browser finds nothing.
2. **HOPS opens on its Sample dashboard.** Click the **gear** at the top right, and type the password `admin`.
   **No gear there?** The window is too narrow, or this is a phone. Use a tablet or a computer, and make the window
   wider: [Layouts](USER_GUIDE.md#layouts) says how wide it must be.
3. **HOPS asks you to choose a password of your own.** Type `admin` once more as the current password, then your own
   twice ([how long it can be](USER_GUIDE.md#password-and-sessions)), and click **Set password**. HOPS is now ready, on
   **Settings › Dashboards**, and that password is the only one.

**Upgrading:** the address is the one you always used, and you sign in with your own password. If you open HOPS by a
name, such as a reverse proxy's, the first time it may show a page titled *HOPS didn't open*: [Other names for
HOPS](USER_GUIDE.md#other-names-for-hops) says what to do there.

### Find the address again

**Don't have the address, or did you use Docker?** On the computer HOPS runs on, type this in the window
you installed it from. For a Proxmox container, [go into it](#hops-in-a-container-you-already-have) first:

| System | Type | The address is |
|--------|------|----------------|
| Linux, also in a Proxmox container | `hostname -I` | the first one shown |
| macOS | `ifconfig \| grep "inet " \| grep -v 127.0.0.1` | after the word *inet*, in the first line shown |
| Windows | `ipconfig` | on the line **IPv4 Address**. If there are several, take the one with an address on the line **Default Gateway** below it |

Then type `http://`, that address, and `:8080`, or your own port if you changed it. On the computer HOPS runs on
itself, `http://localhost:8080` works too, unless you gave HOPS 1 address with `--host`.

**It doesn't open, or not from another computer?** See [If something goes wrong](#if-something-goes-wrong).

## Binary download

This is for trying HOPS without installing it, or for a Linux that the install command says doesn't use systemd. HOPS
is 1 file. You download it and start it in a window, and it runs until you press **Ctrl+C** there (**Control+C** on a
Mac) or close that window. It keeps your dashboards in a folder `data` beside it, and changes nothing else on the
computer.

**On Linux or a Mac,** open a terminal (on a Mac, press **Cmd+Space**, type `terminal` and press **Return**).

**Change `<file_name>`** to the one for your computer, each time:

- `hops-linux-amd64`: Linux on an Intel or AMD computer
- `hops-linux-arm64`: a Raspberry Pi, or another ARM computer with Linux
- `hops-darwin-amd64`: a Mac with an Intel processor
- `hops-darwin-arm64`: a Mac with an Apple chip

```bash
curl -LO https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/<file_name>
chmod +x <file_name>
mkdir -p data
./<file_name> --data ./data
```

**On Windows,** open PowerShell: click **Start**, type `powershell` and press **Enter**. Type these lines. If Windows
asks about its firewall, allow **private networks**, so that your other computers and phones can open HOPS:

```powershell
curl.exe -LO https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-windows-amd64.exe
mkdir data
.\hops-windows-amd64.exe --data .\data
```

Then open **http://localhost:8080** on that computer, and [sign in](DEPLOY.md#3-open-hops).

**Do you want to keep it?** Leave it running, and type [the install
command](DEPLOY.md#2-install-or-upgrade) for your system. HOPS then starts with the computer, with
the dashboards you made. **What else can the program do?** Type its name with `--help` after it. With `--version`,
it shows which version it is.

**Do you want to build HOPS yourself?** See [Development Setup](CONTRIBUTING.md#development-setup) in CONTRIBUTING.md.

## Docker

All of Docker's lines are here: one set to install HOPS, and another to upgrade it.

Docker is a good choice if you already use it and are familiar with it. Docker's own commands install and upgrade
HOPS, so there is no HOPS install command to run. If you don't already use Docker, we suggest installing HOPS
straight on the computer instead: there is less to learn, and [Network
Discovery finds more](USER_GUIDE.md#running-hops-in-docker) that way.

### Install with Docker

In a terminal on the computer Docker runs on, type these. They make a folder called `hops`,
download HOPS's `docker-compose.yml` into it, and start HOPS. (In Windows PowerShell, type `curl.exe` in place of
`curl`.)

```bash
mkdir hops
cd hops
curl -LO https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/docker-compose.yml
docker compose up -d
```

HOPS is then on port 8080 of that computer, and starts whenever Docker does. Go on to [3. Open
HOPS](DEPLOY.md#3-open-hops) in the guide.

Before you let HOPS look for the services on your network, read [Network Discovery on
Docker](#network-discovery-on-docker--important).

### Upgrade with Docker

1. Open a terminal on the computer Docker runs on, and find HOPS's folder:

   ```bash
   docker compose ls -a
   ```

   On HOPS's line, **CONFIG FILES** shows its `docker-compose.yml` with its folder, such as
   `/home/sam/hops/docker-compose.yml`.

   **Is HOPS not in that list?** Then it was set up another way, such as with `docker run` or Portainer. Do step 3 in
   any folder of yours, with `docker stop hops` in place of its first line. Then get the new version the way you set
   HOPS up, with the same volume.

   **Is there more than HOPS in that file?** These steps act on all of it. To leave the others alone, add HOPS's name
   in the file, such as `hops`, at the end of each line from step 3 on that begins with
   `docker compose`.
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
   data](#when-the-docker-upgrade-cant-copy-your-data).
4. See which version Docker is set to get:

   ```bash
   docker compose config --images
   ```

   If HOPS's line ends in `:latest`, there is nothing to change. If it ends in a version, such as `:3.1.0`, put
   the new version in its place, on the `image:` line of `docker-compose.yml`.
5. Get the new version and start it:

   ```bash
   docker compose pull
   docker compose up -d
   ```
6. Open HOPS: **Upgrading** in [Opening HOPS](#opening-hops) says what to expect.

[Wait for the last lines](#wait-for-the-last-lines) says what comes with you. With the file from step 3 you
can [go back](#go-back-docker).

### When the Docker upgrade can't copy your data

This is for when step 3 of [Upgrade with Docker](#upgrade-with-docker) doesn't copy your data:

- **It lists nothing.** A copy with that name is there from an earlier try. Do step 3 again, with another name in place
  of `<old_version>`, such as `3.1.0-b`.
- **It says that there is no such container.** Yours has another name than `hops`: `docker compose ps -a` shows it below
  **NAME**. Do step 3 again, with that name in place of `hops` after `--volumes-from`. Do the same in every other line of
  this document that has `--volumes-from hops` or `docker exec hops`.

### Customising the port

This is for when another program has port 8080 on the computer Docker runs on. With Docker you change the port in
HOPS's `docker-compose.yml`, not in HOPS's Settings. There is one exception: if you gave HOPS [the network of the
computer itself](#network-discovery-on-docker--important), there is no `ports:` line, and you change the port and **Listen
on** [in HOPS](USER_GUIDE.md#changing-the-port).

Open that file in a text editor (steps 1 and 2 of [Upgrade with Docker](#upgrade-with-docker) say how to find its
folder), and change the line under `ports:`. The first number on it is the port you open HOPS on.

**Change `<port>`** to the port you want to open HOPS on, such as `3000`, and leave `8080` as it is:

```yaml
ports:
  - "<port>:8080"
```

Save the file, and type `docker compose up -d` in its folder. HOPS then opens with that port at the end of its address,
such as `http://192.168.1.10:3000` for port 3000.

### Network Discovery on Docker — important

[Running HOPS in Docker?](USER_GUIDE.md#running-hops-in-docker) in the User Guide says what a scan misses in Docker, and
why. To find that too, give HOPS the network of the computer itself. This is for Docker on Linux. With Docker Desktop, on
Windows or a Mac, it doesn't work well: [install HOPS](DEPLOY.md#2-install-or-upgrade) without Docker there instead.

1. See that no other program uses port 8080 on that computer. HOPS answers there, whatever port you had before.
2. In `docker-compose.yml`, take out HOPS's line `ports:` and the line under it. In their place, type
   `network_mode: host`, as far to the right as `ports:` was. Save the file.
3. In the folder of that file, type `docker compose up -d`.

If HOPS doesn't open, [its log](#logs) says why. If it opens on that computer but not on another one, let port 8080
through [Linux's firewall](#linuxs-firewall). To use another port after that, see [Customising the
port](#customising-the-port).

## The data folder

Everything HOPS keeps is in one folder. Leave the files in it to HOPS. The logs are in another place: see [Logs](#logs).

| HOPS runs on | The program | Your data |
|--------------|-------------|-----------|
| Linux, or a Proxmox container | `/opt/hops/hops` | `/var/lib/hops` |
| Windows | `C:\Program Files\HOPS\hops.exe` | `C:\ProgramData\HOPS` |
| A Mac | `/Library/Application Support/HOPS/hops` | `/Library/Application Support/HOPS/data` |
| Docker | In a container named `hops` | `/app/data` in the container, kept in the `hops-data` volume |

In the folder are:

- `hops.db`: the database, with your dashboards, your settings, your password (scrambled) and HOPS's own secret keys.
  While HOPS runs, `hops.db-wal` and `hops.db-shm` are beside it, and belong to it;
- `pictures`: your icons and backgrounds;
- `backups`: the backups;
- `reports`: the reports of upgrades and restores;
- a few small files that HOPS keeps for its next start, and for a restore that waits for it.

**To use another folder,** stop HOPS, move the folder there if you want to keep what is in it, and start HOPS with
`--data` and its new place. That goes on the line you start HOPS with, or in the service if you wrote one yourself.

**With Docker,** go to the folder with HOPS's `docker-compose.yml`, and copy the data to the new folder first.

**Change `<new_folder>`** to the new folder, such as `/srv/hops`:

```bash
docker compose stop
docker run --rm --volumes-from hops -v "<new_folder>:/new" alpine sh -c "cp -a /app/data/. /new/ && chown 1000:1000 /new"
```

Then put the new folder in place of `hops-data` in HOPS's line under `volumes:` in `docker-compose.yml`, and type
`docker compose up -d`.

**Did the install command put your HOPS in?** The command has no option for another folder. The data is in the folder that
the table names, or still in its old folder, if only the data was in another one. **ⓘ** ([About
HOPS](USER_GUIDE.md#header)) shows which.

- **Keep it on a disk of that computer.** On a network share, HOPS can be slow and pause while it saves. A notice in
  Settings says so.
- **On Windows, don't end the folder with a backslash:** `--data "C:\HOPS Data"`, and not `--data "C:\HOPS Data\"`.
- **A `#` in the folder's name is fine,** and so is a `?` on Linux or a Mac.
- **Windows hides `C:\ProgramData`.** To open a folder in it, type its name in the address bar of any folder window.

**Do other people have accounts on that computer?** The install command closes HOPS's folder to them. The folder of a
HOPS that you set up by hand, or that the command moved, can be open to them. To close it on Linux or a Mac, **change
`<data_folder>`** to that folder, such as `/home/sam/hops/data`, and type `sudo chmod 700 "<data_folder>"`. On
Windows, type the install command: it moves your data to a folder that is closed to them.

## Running as a system service

The install command makes the service, and there is nothing in it that you have to change.

HOPS runs in the background, and starts with the computer (with Docker, whenever Docker does). To check it, or to turn
it off for a while, use the lines for your system. They are always in this order: **check, stop, start, restart**. Type
only the one you need. Stopped this way, HOPS is on again when the computer restarts. With Docker, it stays off until
you start it.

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

#### Changing the service

Each install writes `/etc/systemd/system/hops.service` again, so don't edit that file. Type `sudo
systemctl edit hops`: it opens a file for your own changes, which a later install leaves as it is.
(One that lets HOPS use a data folder in `/home` or `/root` goes to `/opt/hops/previous` when an
install moves that data to HOPS's own folder.) Save it, and [restart
HOPS](#running-as-a-system-service).

The one exception is `--host`: the note on the [Listen on](USER_GUIDE.md#listen-on) row, in **Settings › Global
settings**, says how to take it out of that file, and a later install keeps it out.

**Do you write a service of your own?** Start HOPS in it with `--data` and a folder, and add `Restart=on-failure`, so
that HOPS is started again if it ever fails.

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

### A sleeping Mac

A sleeping Mac can't show HOPS. On an iMac, Mac mini or Mac Studio, open **System Settings › Energy Saver** and turn on
**Prevent automatic sleeping when the display is off**. On a MacBook, open **System Settings › Battery › Options** and
turn on the setting there that prevents automatic sleeping when the display is off. It works while the MacBook is
plugged in and open.

### With Docker

In a terminal, in the folder with HOPS's `docker-compose.yml`: steps 1 and 2 of [Upgrade with
Docker](#upgrade-with-docker) say how to get there. The first line says **Up** when HOPS is on.

```bash
docker compose ps
docker compose stop
docker compose start
docker compose restart
```

## Reverse proxy

You need this chapter if you want to open HOPS by a name such as `hops.example.lan`, with HTTPS, or from outside your
home. You don't if you open it by its address, `http://192.168.1.10:8080` for example.

A reverse proxy is a program that answers for HOPS and passes everything on to it. HOPS doesn't do HTTPS by itself: the
proxy does. It takes 3 steps.

### Step 1: Set up the proxy

1. **Make the name lead to the proxy.** In your router's local DNS settings, or in Pi-hole if you use it, add the name
   with the address of the computer the proxy runs on. Until you do, the browser says it can't find the site. HOPS
   needs a name of its own: it can't be a folder under another one, such as `example.lan/hops/`.
2. **Have the proxy pass that name on to HOPS.** Use the example for yours: [Caddy](#caddy), [nginx](#nginx) or
   [Traefik](#traefik). In Nginx Proxy Manager, add a proxy host for the name, with HOPS's address and port:
   - **HOPS's address** is `127.0.0.1` if the proxy runs on the same computer (not `localhost`, which can lead HOPS to
     distrust it). If the proxy is on another computer, or in a container of its own, use the address of the computer
     HOPS runs on: to a container, `127.0.0.1` is the container itself.
   - **[HOPS's port](USER_GUIDE.md#changing-the-port)** is the number at the end of the address you open HOPS by now.

### Step 2: Tell HOPS the name

Open HOPS by the new name. You see a page titled **HOPS didn't open**: [Other names for
HOPS](USER_GUIDE.md#other-names-for-hops) in the User Guide says how to add the name there.

**Is this HOPS new?** [Open it](DEPLOY.md#3-open-hops) by its address first, and choose your own password.

### Step 3: Tell HOPS to trust the proxy

HOPS then knows who is really connecting, and that you use HTTPS. Until you do this, it treats everyone who comes
through the proxy as one person, so one of them typing a wrong password too often blocks the others for a minute.

1. Go to **Settings › Global settings › Sign-in & security › Trusted proxy addresses**, type the proxy's address and
   click **Add**:
   - **On the same computer as HOPS:** `127.0.0.1/32`. If the proxy or HOPS runs in Docker there, `172.16.0.0/12`: the
     addresses Docker normally gives out.
   - **On another computer:** the address of that computer, such as `192.168.1.5/32`, with Docker or without.
2. Click **Save** beside it.
3. [Restart HOPS](USER_GUIDE.md#to-restart-hops).

**Want HOPS to answer only through the proxy?** [Listen on](USER_GUIDE.md#listen-on) says when you can, and how.

**Do you use remote script tiles?** [Adding a
computer](USER_GUIDE.md#adding-a-computer) says, under **Options**, which address your other computers need.

### Caddy

**Change `<hops_name>`** to the name you want to open HOPS by, such as `hops.example.lan`. **Change `<hops_address>`** to
HOPS's address from [step 1](#step-1-set-up-the-proxy), such as `127.0.0.1`. If you changed HOPS's port, type yours in
place of `8080`:

```
<hops_name> {
    tls internal
    reverse_proxy <hops_address>:8080
}
```

Which certificate Caddy uses depends on the name:

- **A name only your home knows** (such as `hops.example.lan`): keep the `tls internal` line. Caddy then makes the
  certificate itself. Each browser warns that it doesn't trust the certificate until you tell the browser, or the
  computer or phone it runs on, to trust Caddy's root certificate: the file `pki/authorities/local/root.crt` in Caddy's
  data folder.
- **A real internet name that leads to Caddy** (such as `hops.example.com`): leave out the `tls internal` line. Caddy
  then gets a certificate that browsers already trust, and renews it, by itself.

### nginx

**Change `<hops_name>`** to the name you want to open HOPS by, such as `hops.example.lan`. **Change `<hops_address>`** to
HOPS's address from [step 1](#step-1-set-up-the-proxy), such as `127.0.0.1`. If you changed HOPS's port, type yours in
place of `8080`:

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

Keep the `client_max_body_size 0;` line: without it, nginx refuses anything over 1 MB, so larger backgrounds, backups
and imports fail.

### Traefik

Add labels to HOPS's `docker-compose.yml`, and type `docker compose up -d` in its folder after that.

**Change `<hops_name>`** to the name you want to open HOPS by, such as `hops.example.lan`:

```yaml
services:
  hops:
    # ... existing config ...
    labels:
      - "traefik.enable=true"
      - "traefik.http.routers.hops.rule=Host(`<hops_name>`)"
      - "traefik.http.services.hops.loadbalancer.server.port=8080"
```

Traefik has to be on the same Docker network as HOPS. If it has a `docker-compose.yml` of its own, add its network to
HOPS's too.

### HTTPS

Use HTTPS for anything people can reach from outside your home. Caddy sets it up by itself; nginx and Traefik need a
certificate set up. A browser can then also show your dashboards when HOPS can't be reached: see
[When HOPS can't be reached](USER_GUIDE.md#when-hops-cant-be-reached).

## Upgrading

The steps are in the guide: [2. Install or upgrade](DEPLOY.md#2-install-or-upgrade). The same command upgrades the HOPS
you have. With Docker, follow [Upgrade with Docker](#upgrade-with-docker). Afterwards:

1. **Sign in, open Settings,** and read [the upgrade's report](USER_GUIDE.md#upgrading-from-300-301-or-310) if there is
   a notice about it at the top. The [Changelog](CHANGELOG.md) says what is different.
2. **Leave your old HOPS where it is for now:** it is your way [back](#going-back). [What the
   install does to your computer](#what-the-install-does-to-your-computer) says what becomes of it. With Docker you made
   the copy yourself: delete that file once you are happy with the new version.

The rest of this chapter is for the 2 cases that differ.

### Steps for Linux without systemd

Follow these only if the install command says that this computer doesn't use systemd. They are for a HOPS that you start
yourself. **Is it HOPS 2?** Read [Upgrading from 2.x](#upgrading-from-2x) first.

1. In HOPS, sign in and click **ⓘ** ([About HOPS](USER_GUIDE.md#header)) in the top bar, or in its ☰ menu. Write down
   your version and your **Data folder**. (HOPS 2 doesn't show the folder: it is the one with the file `hops.db` in
   it.)
2. Open a terminal, signed in as the user you start HOPS with, and download the new version. The last line shows its
   version. **If you see an error, stop here:** your HOPS hasn't changed.

   **Change `<file_name>`** to the one for your computer, such as `hops-linux-amd64`: [Binary
   download](#binary-download) says which.

   ```bash
   cd ~
   curl -fL -o hops-new https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/<file_name>
   chmod +x hops-new
   ./hops-new --version
   ```
3. Stop HOPS: press **Ctrl+C** in its window.
4. Copy your data and the old program, and put the new program in.

   **Change `<data_folder>`** to your Data folder, such as `/home/sam/hops/data`, with no `/` at the end. **Change
   `<program>`** to the program you start HOPS with, such as `/home/sam/hops/hops-linux-amd64`. **Change
   `<old_version>`** to the version you have, such as `3.1.0`:

   ```bash
   mkdir <data_folder>-<old_version> &&
   cp -a <data_folder>/. <data_folder>-<old_version>/ &&
   cp -a <program> <program>-<old_version> &&
   mv ~/hops-new <program>
   ```
5. Start HOPS the way you always do. If step 4 showed an error, that is still your old HOPS.

### Upgrading from 2.x

HOPS 3 moves your HOPS 2 dashboards and settings over by itself, the first time it starts with your data, and makes a
safety backup first. If that fails, nothing is changed, and HOPS 2 still opens your data. To go back once it has worked,
see [Rolling back from 3.x to 2.2.1](#rolling-back-from-3x-to-221).

This is what becomes of your things:

- **Groups become folders.** Each HOPS 2 group becomes an open folder on its tab, with its tiles in the same order.
  Groups that sat side by side still do. A group drawn as a folder tab becomes a *Folder (flat)*; the others become
  *Rounded*.
- **Tiles** keep their name, address, colour, size and open mode, and nearly always their icon. One that HOPS doesn't
  have is replaced. For one that was a picture on a website, see [Pictures HOPS
  removed](USER_GUIDE.md#pictures-hops-removed). A tile that opened in a pop-up opens in a new tab. A tile size HOPS
  doesn't recognise becomes *Medium*. [The upgrade's report](USER_GUIDE.md#upgrading-from-300-301-or-310) says which
  tiles.
- **Status checks:** exactly what HOPS 2 checked is still checked, and the global setting carries over.
  [Import](USER_GUIDE.md#import) says how each tile is set.
- **Settings** (port, log level, uploads and so on) carry over. Upload limits still at the old HOPS 2 defaults move to the
  ones in [Global settings](USER_GUIDE.md#global-settings); limits you had changed are kept, or brought to the nearest
  HOPS 3 allows. The upgrade's report lists each limit it moved, from what to what.
- **Settings with no HOPS 3 equivalent** (a light/dark mode, custom CSS, search shortcut or default dashboard you had
  changed) can't come across. The report names each one and what to do instead: the light/dark mode and colours are chosen
  in **Theme settings** (see [Header](USER_GUIDE.md#header)), and your custom CSS is still in the safety backup. Importing a HOPS 2 file lists them too.
- **Bookmarks** to `/admin/discovery` still work: they open **Settings › Discovery**.

**On Linux, Windows or a Mac, and with Docker,** there is nothing special to do: follow [2. Install or
upgrade](DEPLOY.md#2-install-or-upgrade).

**On Linux without systemd,** look at the line you start HOPS with before you follow [the
steps](#steps-for-linux-without-systemd):

- **It has no `--data`?** Add it, with the folder that has your `hops.db` in it. HOPS 3 looks in another place than
  HOPS 2 did.
- **It has `--frontend` and a folder?** Take both out. HOPS 3 doesn't start with them.

## Going back

3.1.0 can't open data that 3.2.0 has updated, so you put your old data back as well as the old program. The install
command [keeps your old HOPS and its data](#what-the-install-does-to-your-computer), and with Docker you made a copy
when you upgraded.

What you changed since the upgrade doesn't come back with you, and an export doesn't bring it either: 3.0.0, 3.0.1 and
3.1.0 can't import one from 3.2.0. **Restoring a backup isn't a way back:** 3.2.0 updates the backup *Before the upgrade
to 3.2.0* again when it restores it. **Have you deleted your old HOPS or its data?** Then stay on 3.2.0, which has your
dashboards, or [ask for help](https://github.com/weaversgrainthorpe/HOPS/issues). Only Docker has a [way without a
copy](#go-back-with-hopss-own-backup).

Follow the part for yours:

| HOPS runs on | Follow |
|--------------|--------|
| Linux, or a Proxmox container | [Go back: Linux](#go-back-linux) |
| Windows | [Go back: Windows](#go-back-windows) |
| A Mac | [Go back: Mac](#go-back-mac) |
| Docker | [Go back: Docker](#go-back-docker) |
| Linux without systemd | [Go back: Linux without systemd](#go-back-linux-without-systemd) |

**Did you have HOPS 2?** Read [Rolling back from 3.x to 2.2.1](#rolling-back-from-3x-to-221)
first.

---

### Go back: Linux

The install command kept your old HOPS. First see where.

1. Get a terminal with full rights. On a computer, a virtual machine or a Raspberry Pi, open a terminal or connect to it
   with SSH, and type `sudo -i` (not if you are signed in as `root`). For a Proxmox container, [go into
   it](#hops-in-a-container-you-already-have) instead.
2. Show the install command's log, with the line in [Logs](#logs), and find the line near its end that begins
   with *Your HOPS*. **Is there none?** You may have typed the install command again since: look in the log of the time
   before, which that part names too.
3. Follow only the part that fits:
   - *Your HOPS 3.1.0 is kept in /opt/hops/previous*: [Go back: Linux, upgraded where it
     was](#go-back-linux-upgraded-where-it-was).
   - *Your HOPS 3.1.0 is off now*: [Go back: Linux, moved](#go-back-linux-moved).
   - *Your HOPS 3.1.0 is still in* another folder: follow neither part, and [ask for
     help](https://github.com/weaversgrainthorpe/HOPS/issues) with what that line says.

#### Go back: Linux, upgraded where it was

In the same terminal, stop HOPS, put the old data, program and service back, and start it. Paste it all in one go.

**Change `<data_folder>`** to the folder that the log names for the copy of your data, without `.previous` at its end. It
is normally `/var/lib/hops`:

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

**If you see an error,** HOPS is off, and nothing is deleted. If it says `Directory not empty`, you have gone back before:
type them all again, with another name in place of `<data_folder>-3.2.0`, such as `/var/lib/hops-3.2.0-b`. If it says
anything else, [ask for help](https://github.com/weaversgrainthorpe/HOPS/issues) with what it says.

What you changed since the upgrade stays in the folder with `-3.2.0` in its name.

#### Go back: Linux, moved

In the same terminal:

1. Turn the new HOPS off: type `systemctl disable --now hops`.
2. **Only if the log says *Its program is kept in /opt/hops/previous*,** put that program back. Do it before you start
   anything, as 3.2.0 would update your old data: type `/bin/cp /opt/hops/previous/hops /opt/hops/hops`.
3. Start the old HOPS. The log says how it was started: do only the one that fits.
   - *It was started by the service hops.* Put that service back, and start it:

     ```bash
     /bin/cp -r /opt/hops/previous/hops.service* /etc/systemd/system/ &&
     systemctl daemon-reload &&
     systemctl enable --now hops
     ```
   - *You started it yourself*, or the log names another service. Take the new service away:

     ```bash
     rm -f /etc/systemd/system/hops.service
     systemctl daemon-reload
     ```

     Then start your old HOPS the way you did before. For a service, **change `<old_service>`** to the name in the log,
     such as `dashboards`, and type `systemctl enable --now <old_service>`.

What you changed since the upgrade stays in `/var/lib/hops`.

---

### Go back: Linux without systemd

The upgrade steps left 2 copies, with your old version at the end of their names: one beside your data folder, and one
beside your program.

1. Stop HOPS: press **Ctrl+C** in its window.
2. Rename your data folder, such as `data`, to `data-3.2.0`. Then rename the copy, `data-3.1.0`, to `data`.
3. Do the same with the program: put `-3.2.0` at the end of its name, and give the copy its old name back.
4. Start HOPS the way you always do.

---

### Go back: Docker

**Did the upgrade fail, and does HOPS say to start the HOPS you had before?** Then it changed nothing in your dashboards.
You don't need your copy: do steps 1, 3 and 4, and leave out step 2.

**Did the upgrade work, and do you want to go back anyway?** Do all 4 steps. They replace everything HOPS has now with the
copy that you made when you upgraded. If you made none, follow [Go back with HOPS's own
backup](#go-back-with-hopss-own-backup).

1. In a terminal, go to the folder with HOPS's `docker-compose.yml`, where the copy is too. Steps 1 and 2 of [Upgrade
   with Docker](#upgrade-with-docker) say how.
2. Stop HOPS and put the old data back.

   **Change `<old_version>`** to what you put there when you upgraded, such as `3.1.0`:

   ```bash
   docker compose stop
   docker run --rm --volumes-from hops -v "${PWD}:/backup" alpine sh -c "tar tzf /backup/hops-<old_version>.tar.gz ./hops.db && find /app/data -mindepth 1 -delete && tar xzf /backup/hops-<old_version>.tar.gz -C /app/data"
   ```

   It should answer `./hops.db`. **If it says anything else, don't go on.** If it says `not found in archive` or `No such
   file`, nothing was changed: start HOPS again with `docker compose start`.
3. In `docker-compose.yml`, change HOPS's `image:` line to this one, and save the file.

   **Change `<old_version>`** to the version you had, such as `3.1.0`:

   ```yaml
   image: ghcr.io/weaversgrainthorpe/hops:<old_version>
   ```
4. Type `docker compose up -d`, which starts HOPS.

---

### Go back: Windows

The install command turned your old HOPS off, and kept it and its data where they were.

1. Open PowerShell as administrator: click **Start**, type `powershell`, click **Run as administrator** on the right, then
   click **Yes**.
2. Turn the new HOPS off: type `Set-Service HOPSServer -StartupType Disabled; Stop-Service HOPSServer`.
3. **Did you start the old HOPS yourself?** Start it the way you did before.

   **Did it start with Windows, as a service?** Turn that service on again and start it. **Change `<old_service>`** to its
   name, both times. It is `HOPS` if you followed the 3.1.0 guide:

   ```powershell
   Set-Service '<old_service>' -StartupType Automatic; Start-Service '<old_service>'
   ```

**Not sure how it was started, or where it is?** The install command said so at its end, in the part that begins with
*Your HOPS 3.1.0 is*. [Logs](#logs) has the line that shows it again. What you changed since the upgrade stays in
`C:\ProgramData\HOPS`.

---

### Go back: Mac

The install command turned your old HOPS off, and kept it and its data where they were.

1. Open **Terminal**: press **Cmd+Space**, type `terminal` and press **Return**.
2. Turn the new HOPS off. If it asks for a password, type your Mac's; nothing shows as you type it:

   ```bash
   sudo launchctl disable system/lan.hops.server &&
   sudo launchctl bootout system/lan.hops.server
   ```
3. **Did you start the old HOPS yourself?** Start it the way you did before.

   **Did it start with the Mac, by a service that you wrote yourself?** Turn that service on again and start it. **Change
   `<old_service>`** to its name, such as `com.example.dash`, both times. If its file in `/Library/LaunchDaemons` has
   another name, type that one in the second line:

   ```bash
   sudo launchctl enable system/<old_service> &&
   sudo launchctl bootstrap system /Library/LaunchDaemons/<old_service>.plist
   ```

If it says that the port or the address is already in use, wait a minute and try again: macOS can keep the port for a
while.

**Not sure how it was started, or where it is?** The install command said so at its end, in the part that begins with
*Your HOPS 3.1.0 is*. [Logs](#logs) has the line that shows it again. What you changed since the upgrade stays in
`/Library/Application Support/HOPS/data`.

---

### Go back with HOPS's own backup

This is for Docker, when you upgraded without making a copy. HOPS made a backup before it changed anything. It brings
back your dashboards and settings, but not the icons and backgrounds you added: you add those again.

1. In the folder with HOPS's `docker-compose.yml`, stop HOPS and list your backups, the newest at the bottom:

   ```bash
   docker compose stop
   docker run --rm --volumes-from hops alpine ls -ltr /app/data/backups
   ```
2. Unpack the one whose name ends in `_pre-upgrade-to-3.2.0.db.gz`.

   **Change `<backup_name>`** to its name without `.db.gz`:

   ```bash
   docker compose run --rm hops unpack-backup /app/data/backups/<backup_name>.db.gz
   ```
3. Put it in place. The data of 3.2.0 goes to a new folder, `before`, in HOPS's data.

   **Change `<backup_name>`** to the same name as in step 2, without `.db.gz`:

   ```bash
   docker run --rm --volumes-from hops alpine sh -c "cd /app/data && mkdir before && mv hops.db* before/ && mv 'backups/unpacked-<backup_name>.db' hops.db"
   ```

   If it says `File exists`, nothing was changed: use another word in place of `before`, both times. If it says `No such
   file or directory`, don't go on: [ask for help](https://github.com/weaversgrainthorpe/HOPS/issues) with what it says.
   Nothing is deleted.
4. A backup holds no password. Type `docker compose run --rm hops reset-password --data /app/data`, which gives HOPS a
   temporary one, and write down the user name and the password it shows.
5. Do steps 3 and 4 of [Go back: Docker](#go-back-docker), and sign in with that user name and password.

---

### Rolling back from 3.x to 2.2.1

**Did you upgrade straight from HOPS 2 to 3.2.0?** Follow the same steps as [for 3.1.0](#going-back),
and read 2.2.1 wherever they say 3.1.0.

**Did you have 3.0.0, 3.0.1 or 3.1.0 in between?** Then those steps bring that version back, and not HOPS 2. To get to
HOPS 2, [ask for help](https://github.com/weaversgrainthorpe/HOPS/issues), and keep the file that it needs: its name ends
in `_pre-v3-migration.db`, in the `backups` folder of HOPS's data folder.

## Backup & restore

HOPS backs itself up. To make a backup, keep a copy of one or go back to one, use **Settings › Backups** in HOPS:
[Backups](USER_GUIDE.md#backups) in the User Guide has the steps. This chapter is for what you do outside that page.

### Put a backup back by hand

This is for when HOPS doesn't open because something is wrong with its data. You start HOPS with no data, and it opens
as a new HOPS. You then restore your backup there, with clicks. The steps are the same on every system.

- **Does HOPS open?** Then [restore the backup](USER_GUIDE.md#restoring-a-backup) there.
- **Did an upgrade fail, or do you want an older version of HOPS?** Then this isn't the way: see [Going
  back](#going-back).
- **Does a page of HOPS itself show you steps to put a backup back?** Those work too. With Docker, that page sends you
  here.

1. **Stop HOPS.** [Running as a system service](#running-as-a-system-service) has the line for your computer. If
   you start HOPS yourself, press **Ctrl+C** in its window (**Control+C** on a Mac).
2. **Move its database out of [the data folder](#the-data-folder).** Leave everything else there: your backups
   and pictures are in it. Do only the one for your computer. If it says that the folder is there already, you have done
   this before: use another name in place of the one that ends in `before`, each time.

   **Linux, or a Proxmox container.** In a container, [go into it](#hops-in-a-container-you-already-have) first,
   and leave out the word `sudo`. If the *server starting* line of [the log](#logs) has another folder after `data_dir=`,
   use that one in place of `/var/lib/hops`:

   ```bash
   sudo mkdir -m 700 /var/lib/hops-before &&
   sudo sh -c 'mv /var/lib/hops/hops.db* /var/lib/hops-before/'
   ```

   **Windows,** in PowerShell opened as administrator (click **Start**, type `powershell`, click **Run as administrator**
   on the right, then click **Yes**). It is 1 long line: copy all of it.

   ```powershell
   if (New-Item -ItemType Directory -Path 'C:\ProgramData\HOPS.before') { icacls 'C:\ProgramData\HOPS.before' /inheritance:r /grant '*S-1-5-32-544:(OI)(CI)F' /grant '*S-1-5-18:(OI)(CI)F'; Move-Item -Path 'C:\ProgramData\HOPS\hops.db*' -Destination 'C:\ProgramData\HOPS.before' }
   ```

   **A Mac,** in Terminal (press **Cmd+Space**, type `terminal` and press **Return**):

   ```bash
   cd "/Library/Application Support/HOPS" &&
   sudo mkdir -m 700 data.before &&
   sudo sh -c 'mv data/hops.db* data.before/'
   ```

   **Docker,** in a terminal on the computer Docker runs on:

   ```bash
   docker run --rm --volumes-from hops alpine sh -c "cd /app/data && mkdir before && mv hops.db* before/"
   ```

   **A HOPS that you start yourself:** make a folder `before` beside its folder `data`. Move every file there
   whose name begins with `hops.db`.
3. **Start HOPS,** and open it by its address and port 8080, `http://192.168.1.10:8080` for example, even if yours
   had another port. (With Docker, or if another program has port 8080, use the port you had.) It shows the Sample dashboard.
   Sign in and choose a password, [as on a new HOPS](#opening-hops). You need that one only for the next few
   minutes. A notice at the top says that HOPS started as a new HOPS and found your backups from before. That is as it
   should be: the next 2 steps are the ones it gives.
4. **Get the backup you want into the list.** Go to **Settings › Backups**. Your old backups are at the bottom of the
   page. [Other files on the page](USER_GUIDE.md#other-files-on-the-page) has the clicks that add one to the list, and
   says how to read the time in its name. Its row shows when you added it, not when it was made. HOPS says that it holds
   no pictures. That is fine: your icons and backgrounds
   are still in HOPS's folder. If HOPS says that it can't use the file, take an older one.
5. **Restore it,** with the clicks in [Restoring a backup](USER_GUIDE.md#restoring-a-backup). The new password that you
   type there, twice, is the one you keep. HOPS restarts by itself. Sign in with that password: your dashboards,
   settings, icons and backgrounds are back.

**A notice says *HOPS found … in your saved data*?** If you added icons or backgrounds of your own, you can see it
between steps 3 and 5. It is about those pictures, which the new HOPS doesn't use yet, and it goes with the restore.

**Did your HOPS have another port, or another choice for Listen on?** Set them again, as [a restore doesn't bring them
back](USER_GUIDE.md#restoring-a-backup): see [Changing the port](USER_GUIDE.md#changing-the-port) and [Listen
on](USER_GUIDE.md#listen-on).

**Tidy up once you are happy.** The other old backups are still at the bottom of **Settings › Backups**. Add the ones
you want to keep as in step 4, and write down which is from when, as the list doesn't show it. Delete the rest with the bin (**Delete**). Then delete what you moved in step 2:

| HOPS runs on | Delete it with |
|--------------|----------------|
| Linux, or a Proxmox container (without `sudo`) | `sudo rm -r /var/lib/hops-before` |
| Windows, in PowerShell opened as administrator (click **Start**, type `powershell`, click **Run as administrator** on the right, then click **Yes**) | `Remove-Item -LiteralPath 'C:\ProgramData\HOPS.before' -Recurse -Force` |
| A Mac, in Terminal (press **Cmd+Space**, type `terminal` and press **Return**) | `sudo rm -r "/Library/Application Support/HOPS/data.before"` |
| Docker | `docker run --rm --volumes-from hops alpine rm -r /app/data/before` |
| A program you start yourself | Delete the folder `before` |

### Move HOPS to another computer

1. On the old computer, [make a backup and download it](USER_GUIDE.md#keep-a-copy-somewhere-safe).
2. [Install HOPS](DEPLOY.md#2-install-or-upgrade) on the new one, sign in, and choose a password.
3. On the new one, [add that backup from its file](USER_GUIDE.md#add-a-backup-from-a-file), and [restore
   it](USER_GUIDE.md#restoring-a-backup).
4. Check your dashboards, then [take HOPS off](#remove-hops) the old computer.

Bookmarks, and anything else that points at the old computer's address, need the new one. **If you use remote script tiles,**
your other computers need it too: see *HOPS has a new address* in [Your computers](USER_GUIDE.md#your-computers).

### Copy the whole data folder

The install command [keeps your old data](#what-the-install-does-to-your-computer) by itself when it upgrades
HOPS. Most people need only a backup that they **Download**: [When HOPS makes
one](USER_GUIDE.md#when-hops-makes-one) lists what it holds and what it leaves out. To have a full copy as well, [stop
HOPS](#running-as-a-system-service), copy [its data folder](#the-data-folder) to another place, and
start HOPS again. With Docker, steps 1 to 3 of [Upgrade with Docker](#upgrade-with-docker) make the copy, and
`docker compose start` starts HOPS again.

## Remove HOPS

Follow only the part for your system. **It deletes your dashboards too.** Before you start:

- **Do you want to keep your dashboards?** [Make a backup and download it](USER_GUIDE.md#keep-a-copy-somewhere-safe).
- **Did you move HOPS to another computer?** Leave the HOPS helpers where they are: the new HOPS uses them.
- **Did you not move it, and did you install the HOPS helper anywhere?** [Uninstall
  it](USER_GUIDE.md#uninstall-the-helper) on each of those computers, while HOPS still runs.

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
You can delete those too, but not `hops-helper`: it belongs to the HOPS helper. If HOPS kept its data in a folder of your
own, delete that one as well.

### Uninstall: Proxmox container

This deletes the container and everything in it. Type these in the Proxmox server's **Shell**.

**Change `<container_number>`** to the container's number, such as `105`, both times:

```bash
pct stop <container_number>
pct destroy <container_number> --purge
```

### Uninstall: Docker

In a terminal, in the folder with HOPS's `docker-compose.yml`. It deletes the container and your data. To keep
the data, leave out `-v`. **Is there more than HOPS in that file?** Then don't type this line: it deletes the others and
their data too. Type `docker compose rm -sf hops` instead, with HOPS's name in the file. It leaves HOPS's data where it is.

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
- **Did you use Docker?** The folder with `docker-compose.yml` is still there, with the copies of your data that you made
  when you upgraded. Delete it too, unless other programs use that file.
- **Did you start HOPS yourself, as a program in a folder?** Stop it, and delete the program and its folder `data`.
  Copies that you made when you upgraded are beside them, with a version in their names.

## If something goes wrong

HOPS and its install command say what is wrong and what to do: read that first. Then find what you see here.

| What you see | Go to |
|--------------|-------|
| The install or the upgrade stopped, or its window is closed | [The install or the upgrade stopped](#the-install-or-the-upgrade-stopped) |
| `sudo: command not found` or `curl: command not found` | [Linux doesn't find sudo or curl](#linux-doesnt-find-sudo-or-curl) |
| Windows still has the old service in its list | Close the **Services** window, **Task Manager** and **Event Viewer**, then type the install command again |
| You don't have HOPS's address any more | [Find the address again](#find-the-address-again) |
| The browser can't connect | [The browser can't open HOPS](#the-browser-cant-open-hops) |
| **HOPS didn't open** | [Other names for HOPS](USER_GUIDE.md#other-names-for-hops) in the User Guide |
| **HOPS isn't available right now** | [HOPS isn't available right now](#hops-isnt-available-right-now) |
| **HOPS is updating** | Wait: HOPS opens by itself. It can take several minutes on a small computer |
| HOPS stops as soon as it starts | [HOPS won't start](#hops-wont-start) |
| HOPS opens, but not with your dashboards | [HOPS opens, but my dashboards are missing](#hops-opens-but-my-dashboards-are-missing) |
| It doesn't take your password | [Forgotten password](#forgotten-password) |
| Something else | HOPS's [log](#logs) usually says why. Or [ask for help](#ask-for-help) |

### The install or the upgrade stopped

**Type the install command again,** as in [step 2](DEPLOY.md#2-install-or-upgrade). It says that it is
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

### Linux doesn't find sudo or curl

- **`sudo: command not found`.** Some systems have no `sudo`: Debian, when you gave `root` a password while
  setting it up, and most containers. Sign in as `root`, and type the command without the word `sudo`.
- **`curl: command not found`.** A small Debian or Ubuntu install can come without `curl`. Type
  `sudo apt-get install -y curl ca-certificates`, then the command again. Fedora, Rocky Linux and Raspberry Pi OS
  come with it.

### The browser can't open HOPS

1. **Is HOPS running?** [Running as a system service](#running-as-a-system-service) has the line that checks it
   on each system, and what it shows. If you start HOPS yourself, its window is open. If it isn't running, see [HOPS
   won't start](#hops-wont-start).
2. **On the computer HOPS runs on, open `http://localhost:8080` in a browser.** If you use another port, type that. With Docker,
   [Customising the port](#customising-the-port) says where to find it. If that computer has no screen,
   type `curl -I http://localhost:8080` in a terminal on it: a first line with `200` in it means that HOPS opens there.
   - **It opens there?** Then the firewall of that computer is keeping the others out: see the part for it below. Or
     [Listen on](USER_GUIDE.md#listen-on) is **This computer only**.
   - **It doesn't open there either?** HOPS may be on another port, or answer on 1 address only (`--host`). In its
     [log](#logs), find the newest line with *server starting*. After `addr=` is the address, if there is one, and then
     the port.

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

- **Another program has HOPS's port.** HOPS then goes back to the last port that worked, and a notice in Settings says so.
  It stops only when it never had another port, or can't use that one either. Stop the other program, or give that
  program another port. Then start HOPS.
- **`flag provided but not defined`.** The line that starts HOPS has an option that HOPS doesn't know: take it out. If it
  is `--frontend`, see [Upgrading from 2.x](#upgrading-from-2x).
- **On a Mac,** check that **hops** is on in **System Settings › General › Login Items**. Turned off there, HOPS can't
  start.

### HOPS opens, but my dashboards are missing

- **Did you install HOPS with the install command?** Type that command again. It changes nothing before you answer, and
  shows what to type to bring your old dashboards in.
- **Do you start HOPS yourself?** It is probably using another data folder: sign in and click **ⓘ** ([About
  HOPS](USER_GUIDE.md#header)) in the top bar, or in its ☰ menu, to see which. Start HOPS with `--data` and the folder
  that has your data.

### HOPS isn't available right now

HOPS shows this page when it can't open your dashboards safely, for example after an upgrade that failed, or when it
can't open its database. HOPS deleted nothing, and tries again each time it starts. Once you are signed in, the title of
the page is *HOPS can't start safely*.

1. **Sign in on that page,** with the password you had.
   HOPS then says what happened and what to do. Visitors never see that.
2. **Is there no way to sign in?** Then look in [HOPS's log](#logs) for the line with *refusing to start*: it says
   why, and what to do.
   - **It says that HOPS isn't allowed to open its database, or couldn't open it:** check that the disk isn't full,
     and that the account HOPS runs as may read and change [its data folder](#the-data-folder). Then restart HOPS.
   - **It says that the database is damaged:** that line, or the lines below it, say what to do. Where they are the
     steps to put a backup back, follow them; with Docker, follow [Put a backup back by
     hand](#put-a-backup-back-by-hand) instead.
3. **Does it say to start the HOPS you had before?** [Going back](#going-back) has the steps.
   With Docker, [Go back: Docker](#go-back-docker) says which of its steps you need.
4. **Was it no upgrade, and don't its steps help?** [Put a backup back by
   hand](#put-a-backup-back-by-hand).

### Ask for help

Didn't this help? [Open an issue](https://github.com/weaversgrainthorpe/HOPS/issues/new/choose): its bug report form
asks for what helps. Add the lines of [the log](#logs) from around the time it happened.

## Logs

HOPS's log says what it does and what went wrong. The easiest place to read it is a page in HOPS: see
[Logs](USER_GUIDE.md#logs) in the User Guide. If HOPS doesn't open, type this on the computer HOPS runs on. The
third column follows the log as HOPS writes it, until you press **Ctrl+C** (**Control+C** on a Mac). The last column shows
what the install command said, the last time it changed something.

| HOPS runs on | Show HOPS's log | Follow HOPS's log | Show the install command's log |
|--------------|-----------------|-------------------|--------------------------------|
| Linux, in a terminal. In a Proxmox container, leave out the word `sudo` | `sudo journalctl -u hops --since today` | `sudo journalctl -u hops -f` | `sudo cat /var/log/hops-install.log` |
| Windows, in PowerShell opened as administrator (click **Start**, type `powershell`, click **Run as administrator** on the right, then click **Yes**) | `Get-Content -LiteralPath 'C:\ProgramData\HOPS logs\hops.log' -Encoding UTF8 -Tail 50` | `Get-Content -LiteralPath 'C:\ProgramData\HOPS logs\hops.log' -Encoding UTF8 -Tail 50 -Wait` | `Get-Content -LiteralPath 'C:\ProgramData\HOPS logs\install.log' -Encoding UTF8` |
| A Mac, in Terminal (press **Cmd+Space**, type `terminal` and press **Return**) | `sudo tail -n 50 /Library/Logs/HOPS/hops.log` | `sudo tail -n 50 -f /Library/Logs/HOPS/hops.log` | `sudo cat /Library/Logs/HOPS/install.log` |
| Docker, in a terminal, in the folder with HOPS's `docker-compose.yml` | `docker compose logs hops` | `docker compose logs -f hops` | There is none |

The install command's log is of the last time it changed something. The time before is in a file with `.1` at the end of its
name. **If you start HOPS yourself,** its log is in the window it runs in.

A line of HOPS's log looks like this. The times in it are in UTC, marked with a *Z*:

```
time=2026-11-25T04:20:57.123Z level=INFO msg="server starting" version="HOPS v3.2.0" addr=[::]:8080 data_dir=/var/lib/hops
```

## Forgotten password

On the computer HOPS runs on, type the line for yours. It shows a temporary password, and signs out every
browser. Sign in with it, and HOPS asks you to choose a new one: the temporary one is then your current password. HOPS
can keep running while you do this.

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

- **Which data folder is yours?** If a browser is still signed in, click **ⓘ** ([About HOPS](USER_GUIDE.md#header)) in
  the top bar, or in its ☰ menu: it shows the folder. If not, the install command named the folder of your old HOPS at
  its end: see [Logs](#logs).
- **It shows a user name too?** Then the data is as an older version left it, such as after going back to 3.1.0. That
  version asks for the user name as well as the password.
