# HOPS Installation & Deployment Guide

**Version 3.2.0**

This is the guide to go to when you want to do something with HOPS itself:
install it, upgrade it, start it with the computer, open it by a name, move it, or
remove it. Each part starts at the beginning and gives you every command.

New to HOPS? Start at [Installing: the details](#installing-the-details): it says which
part to follow for your computer. What you can do inside HOPS is in the [User
Guide](USER_GUIDE.md), and what is different in each version is in the
[Changelog](CHANGELOG.md).

## Find your way

| I want to... | Go to |
|--------------|-------|
| Install HOPS for the first time, and choose where | [Installing: the details](#installing-the-details) |
| Open a new HOPS, and sign in | [Open it and sign in](#open-it-and-sign-in) |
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

HOPS runs on one computer, best one that stays on. Everything else in your home
(computers, phones, tablets) opens it in a web browser, with nothing to install on
them.

That computer needs a **64-bit** operating system, as almost every one has. On a
Raspberry Pi, that means a Pi 3, 4, 5 or Zero 2 W with the 64-bit Raspberry Pi OS.
The original Pi Zero and Zero W can't run it.

There are 7 ways to install HOPS. They all give you the same HOPS, so go with what you
have, or what you like best. Follow only the section for yours. It takes you to a HOPS
that runs, and from there to [Open it and sign in](#open-it-and-sign-in). What comes
after that in the section, such as its options, is for when you need it.

| Way | Good for |
|-----|----------|
| [Linux install script](#linux-install-script-installsh) | A Linux computer, a virtual machine, a Raspberry Pi, or a Proxmox container you already have. HOPS starts with the computer. |
| [Windows install script](#windows-install-script-installps1) | A Windows computer. HOPS starts with the computer. |
| [Mac install script](#mac-install-script-installsh) | A Mac. HOPS starts with the Mac. |
| [Proxmox container](#proxmox-container-hops-proxmoxsh) | A Proxmox server. It makes a small new container with HOPS in it. |
| [Binary download](#binary-download) | Trying HOPS without installing it, or a system that the install scripts aren't for. One file that you start yourself. |
| [Docker](#docker) | You already use Docker. |
| [Build from source](#build-from-source) | You want to change HOPS, or build it yourself. |

HOPS is tested on Linux, on a Raspberry Pi Zero 2 W (the smallest computer it is built
for), in a Proxmox container, on Windows 11, and on an Intel Mac with macOS 14. A Mac with an Apple chip, and Windows on a computer with an
ARM processor, haven't been tried yet: if you have one, please
[say how it went](https://github.com/weaversgrainthorpe/HOPS/issues).

### Linux install script (install.sh)

This one command installs HOPS on Linux, and upgrades a HOPS that is there already.
It is for Linux with systemd, such as Debian, Ubuntu or Raspberry Pi OS.

Open a terminal on that computer, or connect to it from another one with SSH. Type the
command there, in any folder, and press **Enter**.

On a computer, a virtual machine or a Raspberry Pi. If it asks for a password, type your
Linux one; nothing shows as you type it:

```bash
curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash
```

In a Proxmox container, where you are `root`:

```bash
curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | bash
```

If the first one says `sudo: command not found`, sign in as `root` and use the second one.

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

**To use another port,** change it in HOPS: in **Settings › Global settings › Server ›
Port HOPS answers on**, type the new port and click **Save**. Then click **Restart HOPS** near
the top of the page.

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
and shows the address to open. HOPS runs in the background from then on, and starts
whenever the computer does.

**Next:** [Open it and sign in](#open-it-and-sign-in).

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
don't need to change the service:

1. Set up the [reverse proxy](#reverse-proxy), and open HOPS through it. If you open HOPS
   straight from another device, HOPS refuses step 2, since that device couldn't reach HOPS
   after the restart.
2. Choose **This computer only** in **Settings › Global settings › Server › Listen on**, and
   click **Save** beside it.
3. Click **Restart HOPS** near the top of the page. The choice applies after the restart.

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

### Windows install script (install.ps1)

This one command installs HOPS on Windows, and upgrades a HOPS that is there already. It
needs nothing else: HOPS is a service of Windows itself.

Open PowerShell as administrator: click **Start**, type `powershell`, click **Run as
administrator** on the right, then click **Yes**. A window opens for typing commands. Type
this there, in any folder, and press **Enter**:

```powershell
irm https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.ps1 | iex
```

It does this:

1. It looks for a HOPS on this computer, wherever that is and however it is started.
   If it finds 2 or more, it asks which one you mean.
2. It shows what it found and what it will do, and asks. Nothing changes until you type
   `y`.
3. It stops the old HOPS and copies its data. If you started that HOPS yourself, it asks you
   to close its window. The old one is kept, so you can [go back](#go-back-windows).
4. It puts the new HOPS in, starts it, and checks that it opens.
5. If anything fails, or you press **Ctrl+C**, it puts the old HOPS back, and says why.

You then have:

| What | Where |
|------|-------|
| The program | `C:\Program Files\HOPS\hops.exe` |
| Your data | `C:\ProgramData\HOPS` |
| The service, which starts HOPS with the computer | **HOPS server** in the Services window, `HOPSServer` in a command. It is run by an account of its own, `NT SERVICE\HOPSServer` |
| The logs, of HOPS and of the install command | `C:\ProgramData\HOPS logs` |
| A rule in Windows's firewall, so that other computers can open HOPS | **HOPS server**. It is only for networks that Windows calls private |

Only administrators can open the data folder. Windows hides `C:\ProgramData`: to open a
folder in it, type its path in the address bar of any folder window.

**Upgrading?** Follow [Steps for Windows](#steps-for-windows).

**To use another port,** change it in HOPS: in **Settings › Global settings › Server ›
Port HOPS answers on**, type the new port and click **Save**. Then click **Restart HOPS** near
the top of the page.

#### What you'll see: a new install on Windows

This is an example. Before it changes anything:

```
No HOPS was found on this computer, so this installs a new one. If you do have one here,
answer n, start it, and run this command again.

This will:
  1. Put HOPS 3.2.0 in C:\Program Files\HOPS, and its data in C:\ProgramData\HOPS
  2. Start HOPS, now and whenever this computer starts
  3. Check that it opens

Go ahead? [y/N]
```

Type `y` and press **Enter**. **Keep the window open until the end.** When it is done, it
says *HOPS 3.2.0 is installed and running*, and shows the address to open. You can close the
window then: HOPS runs in the background, and starts whenever the computer does.

**Next:** [Open it and sign in](#open-it-and-sign-in).

#### If something goes wrong on Windows

- **It couldn't install HOPS.** It says why, and what to do.
- **You closed the window, or the computer went off or restarted before the end.** HOPS may be
  left stopped. Type the install command again: it carries on from what it finds. If you start
  your old HOPS yourself, start it first, so that it is found.
- **It says that the service can't be changed or taken away.** Close the **Services** window,
  **Task Manager** and **Event Viewer**, then type the install command again. Windows keeps a
  service for as long as one of these shows it.
- **HOPS opens on this computer, but not on another one.** Windows may have your network as a
  public one, where it lets nobody else in: see [Can't reach the web
  interface](#cant-reach-the-web-interface).
- **Your security software took `hops.exe` away.** With Windows's own, open **Windows
  Security › Virus & threat protection › Protection history**: it shows what was taken away,
  and lets you allow it. Then type the install command again.

All that it shows from the moment you answer `y` is also in the file
`C:\ProgramData\HOPS logs\install.log`. To read it, type this in PowerShell, opened as
administrator:

```powershell
Get-Content -LiteralPath 'C:\ProgramData\HOPS logs\install.log' -Encoding UTF8
```

#### Options on Windows

To add options, use this longer form of the command. The options go at its end. For example,
this installs the version you choose, and not the newest one.

**Change `<version>`** to the one you want, such as `3.2.0`:

```powershell
& ([scriptblock]::Create((irm https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.ps1))) -Version <version>
```

| Option | Meaning |
|--------|---------|
| `-Yes` | Don't ask, go ahead. What it isn't sure about is still not done. |
| `-From <folder>` | The data folder of the HOPS to upgrade: the one with the file `hops.db` in it. |
| `-Host <address>` | Have HOPS answer on this address only. Without it, it is as **Settings** in HOPS says. |
| `-Port <number>` | Go ahead only if this is the port that HOPS answers on. It doesn't change the port. |
| `-Version <version>` | Install this version, and not the newest one. It can't be older than 3.2.0. |
| `-Url <address>` | Download from this folder on a web server, and not from GitHub. It must hold `SHA256SUMS` and `hops-windows-amd64.exe`. |
| `-Help` | Show the help, and do nothing. |

**From Task Scheduler, or another program that starts it without a window you can see,** add
`-Yes`: otherwise it waits for an answer that nobody can give.

**In a script of your own,** where nobody can answer, it goes ahead with a new install and
with an upgrade of the HOPS in `C:\Program Files\HOPS`. To move a HOPS from another place, it
needs `-Yes`.

#### Changing the service on Windows

There is nothing in the service that you need to change, and each install sets it up again.

To let only programs on this computer reach HOPS, such as a reverse proxy:

1. Set up the [reverse proxy](#reverse-proxy), and open HOPS through it. If you open HOPS
   straight from another device, HOPS refuses step 2, since that device couldn't reach HOPS
   after the restart.
2. Choose **This computer only** in **Settings › Global settings › Server › Listen on**, and
   click **Save** beside it.
3. Click **Restart HOPS** near the top of the page. The choice applies after the restart.

**Did you make the service of your old HOPS yourself?** The command turns it off and makes its
own, **HOPS server**. It says what isn't carried over before it asks.

#### What the Windows script checks

- It needs PowerShell opened as administrator, and a 64-bit Windows. It doesn't work in
  Windows PowerShell ISE.
- It checks the download against the release's `SHA256SUMS`, and refuses one that
  doesn't match. That proves the file arrived whole; HTTPS is what proves it came
  from GitHub. With `-Url` and a plain `http://` address you don't have that proof,
  and the script says so.
- It installs HOPS 3.2.0 and newer, and never puts an older version over a newer one.
- On a computer with an ARM processor, it installs the same program as on any other. Windows 11
  can run it there, but nobody has tried that yet.

### Mac install script (install.sh)

This one command installs HOPS on a Mac, and upgrades a HOPS that is there already. It needs
macOS 13 or newer.

Open **Terminal**: press **Cmd+Space**, type `terminal` and press **Return**. A window opens for
typing commands. Type this there, in any folder, and press **Return**. It asks for your Mac's
password; nothing shows as you type it:

```bash
curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash
```

It does this:

1. It looks for a HOPS on this Mac, wherever that is and however it is started. If it finds 2
   or more, it asks which one you mean.
2. It shows what it found and what it will do, and asks. Nothing changes until you type
   `y`.
3. It stops the old HOPS and copies its data. The old one is kept, so you can [go
   back](#go-back-mac).
4. It puts the new HOPS in, starts it, and checks that it opens.
5. If anything fails, or you press **Control+C**, it puts the old HOPS back, and says why.

You then have:

| What | Where |
|------|-------|
| The program | `/Library/Application Support/HOPS/hops` |
| Your data | `/Library/Application Support/HOPS/data` |
| The service, which starts HOPS with the Mac | `lan.hops.server`, run by an account of its own, `_hops`, which nobody can sign in with |
| The logs, of HOPS and of the install command | `/Library/Logs/HOPS` |

macOS lists the service in **System Settings › General › Login Items**, as **hops**. Leave it
on there: turned off, HOPS can't start.

A sleeping Mac can't show HOPS: [Mac](#mac), further down, says how to keep it awake.

**Upgrading?** Follow [Steps for a Mac](#steps-for-a-mac).

**To use another port,** change it in HOPS: in **Settings › Global settings › Server ›
Port HOPS answers on**, type the new port and click **Save**. Then click **Restart HOPS** near
the top of the page.

#### What you'll see: a new install on a Mac

This is an example. Before it changes anything:

```
No HOPS was found on this computer, so this installs a new one. If you do have one here,
answer n, start it, and run this command again.

This will:
  1. Put HOPS 3.2.0 in /Library/Application Support/HOPS, and its data in
     /Library/Application Support/HOPS/data
  2. Start HOPS, now and whenever this computer starts
  3. Check that it opens

Go ahead? [y/N]
```

Type `y` and press **Return**. When it is done, it says *HOPS 3.2.0 is installed and running*,
and shows the address to open. HOPS runs in the background from then on, and starts whenever
the Mac does.

**Next:** [Open it and sign in](#open-it-and-sign-in).

#### The Mac's firewall

**HOPS opens on the Mac itself, but not on another computer?** The Mac's firewall may be keeping
the others out. The install command leaves the firewall as it is. To let HOPS through, type
these 2 lines in Terminal, one after the other. You do this once: it stays so after an upgrade.

```bash
sudo /usr/libexec/ApplicationFirewall/socketfilterfw --add '/Library/Application Support/HOPS/hops'
sudo /usr/libexec/ApplicationFirewall/socketfilterfw --unblockapp '/Library/Application Support/HOPS/hops'
```

Then try again on the other computer. If HOPS still doesn't open there, restart the Mac (click
the Apple menu, then **Restart**) and try once more.

#### If something goes wrong on a Mac

- **It couldn't install HOPS.** It says why, and what to do.
- **You closed the window, or lost the connection.** The work goes on to its end. Type the
  install command again: it says that it is still running, or that HOPS is installed.
- **The Mac went off or restarted before the end.** Type the install command again: it puts
  things right. If you started your old HOPS yourself, type the line that the command showed
  below *The work begins*: it says which data folder is yours.

All that it shows from the moment you answer `y` is also in the file
`/Library/Logs/HOPS/install.log`. To read it, type this in Terminal:

```bash
sudo cat /Library/Logs/HOPS/install.log
```

#### Options on a Mac

They are the same as on Linux, and go at the end of the command, after `bash -s --`. The table
in [Options](#options) says what each one does. With `--url`, the folder must hold the program
for this Mac, such as `hops-darwin-amd64`. For example, this installs the version you choose, and
not the newest one.

**Change `<version>`** to the one you want, such as `3.2.0`:

```bash
curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash -s -- --version <version>
```

**In a script of your own,** where nobody can answer, it goes ahead with a new install and with
an upgrade of the HOPS in `/Library/Application Support/HOPS`. To move a HOPS from another place,
it needs `--yes`.

#### Changing the service on a Mac

Don't edit `/Library/LaunchDaemons/lan.hops.server.plist`: each install writes that file again,
and there is nothing in it that you need to change.

To let only programs on this Mac reach HOPS, such as a reverse proxy:

1. Set up the [reverse proxy](#reverse-proxy), and open HOPS through it. If you open HOPS
   straight from another device, HOPS refuses step 2, since that device couldn't reach HOPS
   after the restart.
2. Choose **This computer only** in **Settings › Global settings › Server › Listen on**, and
   click **Save** beside it.
3. Click **Restart HOPS** near the top of the page. The choice applies after the restart.

**Did you write the service of your old HOPS yourself?** The command turns it off and makes its
own, `lan.hops.server`. It says what isn't carried over before it asks. If yours runs only while
you are signed in (a file in the `Library/LaunchAgents` folder of your account), the command
can't turn it off: it changes nothing, and shows you the 2 lines to type.

#### What the script checks on a Mac

- It needs macOS 13 or newer, and `sudo`.
- It sees which chip the Mac has, and gets the program for it. The one for an Apple chip hasn't
  been tried yet.
- It checks the download against the release's `SHA256SUMS`, and refuses one that
  doesn't match. That proves the file arrived whole; HTTPS is what proves it came
  from GitHub. With `--url` and a plain `http://` address you don't have that proof,
  and the script says so.
- It installs HOPS 3.2.0 and newer, and never puts an older version over a newer one.

### Proxmox container (hops-proxmox.sh)

This makes a small Debian 12 container on your Proxmox server, and installs HOPS in it.

Open the **Proxmox VE host shell** as root: in the Proxmox web page, click your server's
name on the left, then **Shell**. Or connect to the server with SSH. Type these lines
there. The script refuses to run anywhere else.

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

**Next:** [Open it and sign in](#open-it-and-sign-in).

These are the settings, and the option that changes each one:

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
- HOPS starts on port 8080. To use another, type it in **Settings › Global settings ›
  Server › Port HOPS answers on** and click **Save**. Then click **Restart HOPS** near the top
  of the page.

### Binary download

HOPS is a single program that needs nothing else. You can download it and start it yourself, in
a window. That is for trying HOPS without installing it, or for a system that the install
scripts aren't for, such as Linux without systemd.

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

If Windows asks about its firewall, allow **private networks**, so your other computers and phones
can open HOPS.

HOPS prints a line like
`msg="server starting" version="HOPS v3.2.0" addr=[::]:8080 data_dir=...` when
it is ready. Open **http://localhost:8080**, sign in with the password `admin`,
and set a new password when asked. [Open it and sign in](#open-it-and-sign-in) takes you
through it, and says how to open HOPS from another computer or a phone.

> On macOS, a file downloaded with a web browser may be blocked as "from an
> unidentified developer". Downloading with `curl` as above avoids that.

HOPS runs until you close that window. **Do you want to keep it?** Leave it running, and type
the install command for [Linux](#linux-install-script-installsh),
[Windows](#windows-install-script-installps1) or [a Mac](#mac-install-script-installsh). It
finds this HOPS, and makes one of it that starts with the computer, with your dashboards.

### Docker

Docker is entirely optional: the binary download above needs nothing
installed. It's here for people who already run a Docker / Compose stack.

#### 1. Get the compose file

Open a terminal on the computer Docker runs on, and type these lines. They make a folder
called `hops`, download HOPS's `docker-compose.yml` into it, and start HOPS. (In Windows
PowerShell, type `curl.exe` in place of `curl`.)

```bash
mkdir hops
cd hops
curl -LO https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/docker-compose.yml
docker compose up -d
```

The file pulls the published image, which is for x86-64 and 64-bit ARM. Without its
comments, it says:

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

The last of those lines did that, and HOPS starts again by itself whenever Docker does. After
a change to the port mapping (below), or with a `docker-compose.yml` that you wrote yourself,
type this in its folder:

```bash
docker compose up -d
```

#### 3. Open HOPS

Open **http://localhost:8080**, sign in with the password `admin`, and set a
new password when asked. [Open it and sign in](#open-it-and-sign-in) takes you through it,
and says how to open HOPS from another computer or a phone.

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

### Open it and sign in

1. In a web browser on any computer, phone or tablet in your home, open the address that the
   install showed you.

   **Did it show none?** On the computer HOPS runs on, open **http://localhost:8080**. From
   any other computer or phone, put that computer's address in place of `localhost`, for
   example `http://192.168.1.10:8080`. To find that address, type this on the computer HOPS
   runs on, in the window you used to install it:

   | HOPS runs on | Type | The address is |
   |--------------|------|----------------|
   | Linux | `hostname -I` | The first one shown |
   | Windows | `ipconfig` | On the line **IPv4 Address** |
   | A Mac | `ipconfig getifaddr en0` | The one shown |

   `8080` is the port that a new HOPS answers on. With Docker, it is the one that you put in
   `docker-compose.yml`.
2. HOPS opens on its Sample dashboard. Click the **gear** at the top right and type the
   password `admin`.
3. HOPS asks you to choose a password of your own, and then it is ready. [Password and
   sessions](USER_GUIDE.md#password-and-sessions) in the User Guide says what a password can
   be, and how to change it later.

**It doesn't open,** or it says something else? See [Troubleshooting](#troubleshooting).

**Next:** you have HOPS, showing its Sample dashboard. [Zero to Dashboard
Hero](QUICKSTART.md) makes one of your own with you, step by step.

---

## The data folder

Everything HOPS keeps is in one folder: your dashboards, settings, icons,
backgrounds and backups.

| Installed with | Data folder |
|----------------|-------------|
| Linux install script, Proxmox container | `/var/lib/hops` |
| Windows install script | `C:\ProgramData\HOPS` |
| Mac install script | `/Library/Application Support/HOPS/data` |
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

**Choosing another folder.** Start HOPS with `--data` and the folder. Keep it on a local
disk if you can. It can be on a network share (`\\server\share\…`), but on some shares HOPS
is slower and can pause while it saves, and a notice in Settings says so. A `?` or `#` in the
path is fine. On Windows, don't end a path in quotes with a backslash: type
`--data "C:\HOPS Data"`, not `--data "C:\HOPS Data\"`. With the backslash, a stray quote mark
goes with it, and HOPS tells you to take the backslash out.

**Who can open it.** It holds HOPS's database, with your tiles' addresses in it. The install
command, on Linux, Windows and a Mac, closes the folder to the computer's other accounts. If it
moved an older HOPS, that one's data folder stays where it was, as open as it was. When you set
HOPS up by hand on Linux or a Mac, the other accounts on that computer can normally read the
folder that HOPS makes. If other people have accounts there, close it.

**Change `<data_folder>`** to HOPS's data folder, such as `/home/sam/hops/data`:

```bash
sudo chmod 700 "<data_folder>"
```

---

## Running as a system service

A service starts HOPS with the computer, before anyone signs in, and starts it again
if it stops. The install scripts for Linux, Windows and a Mac make that service, and the
Proxmox container and Docker already start HOPS too. There is nothing for you to set up.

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

### Windows

The [Windows install script](#windows-install-script-installps1) makes the service for
you. Windows shows it as **HOPS server** in the Services window; in a command its name is
`HOPSServer`.

**Do you start HOPS yourself now, in a PowerShell window, or is it the service from the
3.1.0 guide (NSSM)?** Follow [Steps for Windows](#steps-for-windows) while it is running: the
command makes the new service, with your dashboards.

For the lines below, open PowerShell as administrator: click **Start**, type `powershell`,
click **Run as administrator** on the right, then click **Yes**.

Check the service. It says **Running** when HOPS is on:

```powershell
Get-Service HOPSServer
```

Or look in the **Services** window: click **Start**, type `services`, press **Enter**, and find
**HOPS server**. Close that window before you install, upgrade or uninstall.

To stop it, start it, or stop and start it in one go, use the line you need:

```powershell
Stop-Service HOPSServer
Start-Service HOPSServer
Restart-Service HOPSServer
```

View logs (they are also in HOPS under **Settings › Logs**). To stop following them, press
**Ctrl+C**:

```powershell
Get-Content -LiteralPath 'C:\ProgramData\HOPS logs\hops.log' -Encoding UTF8 -Tail 50 -Wait
```

### Mac

The [Mac install script](#mac-install-script-installsh) makes the service for you. Its name
is `lan.hops.server`.

**Do you start HOPS yourself now, in a Terminal window, or with a service that you wrote
yourself?** Follow [Steps for a Mac](#steps-for-a-mac) while it is running: the command makes
the new service, with your dashboards.

For the lines below, open **Terminal**: press **Cmd+Space**, type `terminal` and press
**Return**. If a line asks for a password, type your Mac's; nothing shows as you type it.

Check the service. It shows a long list: with `state = running` in it, HOPS is on. If it says
*Could not find service*, HOPS is off. With any other `state`, such as `state = spawn scheduled`,
HOPS can't start: see [HOPS won't start](#hops-wont-start).

```bash
sudo launchctl print system/lan.hops.server
```

Stop it. It stays off until you start it again, or the Mac restarts:

```bash
sudo launchctl bootout system/lan.hops.server
```

Start it after that:

```bash
sudo launchctl bootstrap system /Library/LaunchDaemons/lan.hops.server.plist
```

Stop and start it in one go, while it is on:

```bash
sudo launchctl kickstart -k system/lan.hops.server
```

View logs (they are also in HOPS under **Settings › Logs**). To stop following them, press
**Control+C**:

```bash
sudo tail -n 50 -f /Library/Logs/HOPS/hops.log
```

**A sleeping Mac can't show HOPS.** On an iMac, Mac mini or Mac Studio, open
**System Settings › Energy Saver** and turn on **Prevent automatic sleeping
when the display is off**. On a MacBook, it is in **System Settings ›
Battery › Options**, and works while the MacBook is plugged in and open.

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
   addresses**, type the proxy's address and click **Add**: `127.0.0.1/32` if it runs on the
   same computer, or its own, such as `192.168.1.5/32`. If the proxy or HOPS runs in Docker,
   add `172.16.0.0/12` instead: the addresses Docker normally gives out.
2. Click **Save** beside it.
3. Click **Restart HOPS** near the top of the page.

HOPS then knows who is really connecting, and that you use HTTPS. Until you do this,
it treats everyone who comes through the proxy as one person, so one of them typing
a wrong password too often blocks the others for a minute.

**Want HOPS to answer only through the proxy?** If both are on the same computer,
open HOPS through the proxy, choose **This computer only** in **Settings › Global
settings › Server › Listen on**, and click **Save** beside it. Then click **Restart HOPS** near
the top of the page. Don't do this if the proxy runs in a Docker container: it usually can't
reach HOPS that way.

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

These steps take you from the HOPS you have now to the new one. On Linux, on Windows and on a
Mac, one command does it all. With Docker, you have every command you need: stop HOPS, copy
your data, get the new version and start it.

- **Do I need to back anything up?** No, that is part of it: HOPS's whole data folder is
  copied first, by the command or by the steps, so you can go back to exactly what you had.
  HOPS makes a backup of its own as well.
- **Do I need to stop anything?** Only HOPS, and the command does it, or the steps say when.
  Leave everything else running. Nobody can open HOPS for the few minutes it takes.
- **Will I lose anything?** No. Your dashboards, settings, icons, backgrounds and
  password stay. There is nothing to export or import.

Coming from HOPS 2? Follow the same steps. [Upgrading from 2.x](#upgrading-from-2x) says what
happens to your dashboards.

### 1. Find your HOPS

**On Linux, on Windows and on a Mac,** there is nothing to find: the command does that, wherever
HOPS is and however you start it. You only need to know what kind of computer HOPS runs on:

| HOPS runs on | Follow |
|-------------|--------|
| Linux without Docker: a computer, a virtual machine, a Raspberry Pi or a Proxmox container, however HOPS was installed | [Steps for Linux](#steps-for-linux) |
| Windows, without Docker | [Steps for Windows](#steps-for-windows) |
| A Mac, without Docker | [Steps for a Mac](#steps-for-a-mac) |
| Docker, on any computer | [Steps for Docker](#steps-for-docker) |

**HOPS runs in a virtual machine,** on Proxmox or anything else? Follow the steps for
the system inside it, as if it were a computer of its own.

**Not sure whether HOPS is in Docker?** Open HOPS in your browser, sign in, and click **ⓘ**
(About HOPS) in the top bar. If its **Data folder** is `/app/data`, it is in Docker. (HOPS 2
doesn't show the folder. On Linux, follow [Steps for Linux](#steps-for-linux) then: if HOPS is
in Docker, the command says so and changes nothing.)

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

### Steps for Windows

These are for every HOPS on Windows that isn't in Docker, HOPS 2 included.

1. **Open PowerShell as administrator** on the computer HOPS runs on: click **Start**, type
   `powershell`, click **Run as administrator** on the right, then click **Yes**.

   If you start HOPS yourself, leave it running, so that the command finds it. If the
   **Services** window, **Task Manager** or **Event Viewer** is open, close it: Windows keeps
   an old service for as long as one of these shows it.
2. **Type the install command:**

   ```powershell
   irm https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.ps1 | iex
   ```

3. **Read what it found, and answer.** Nothing has changed yet. If it is right, type `y` and
   press **Enter**. If it isn't, press only **Enter**: then nothing is changed.

   Here is an example of a HOPS 3.1.0 that was set up as its guide said, with NSSM:

   ```
   Found HOPS 3.1.0 in C:\hops
     It runs as the service HOPS, and its data is in C:\hops\data

   This will:
     1. Stop HOPS. Your dashboards can't be opened until step 5 is done.
     2. Copy your data to C:\ProgramData\HOPS (1 MB)
     3. Put HOPS 3.2.0 in C:\Program Files\HOPS
     4. Start HOPS, now and whenever this computer starts
     5. Check that it opens
   Your old HOPS and its data stay where they are, so you can go back.

   The new service is called HOPS server. The old one, HOPS, stays where it is, turned off.
   Anything else that it set, such as a log file or another account, isn't carried over. HOPS
   works without it.

   Go ahead? [y/N]
   ```

   If something is in the way that you have to do yourself, it changes nothing and shows you
   what to type.
4. **Do you start HOPS yourself?** The command then asks you to close the window that HOPS runs
   in. Do that, and leave the window with the command open. It waits for up to 2 minutes, and
   goes on as soon as HOPS has stopped.
5. **Wait for the end, and keep the window open until then.** It can take less than a minute, or
   a few minutes with a lot of data. It is done when it says:

   ```
   HOPS 3.2.0 is installed and running, with all your data.
   ```

   Below that is the address to open, and where your old HOPS is kept.

**If it says that no HOPS was found,** press only **Enter**, start your HOPS, and do steps 2 and
3 again.

**If your HOPS doesn't start any more,** find its data folder. This looks through the whole
computer, so it can take a few minutes. It is 1 long line: copy all of it. Each line it lists is a
data folder, with when it last changed in front. If there is more than 1, take the one that changed
when you last changed something in HOPS:

```powershell
Get-PSDrive -PSProvider FileSystem | ForEach-Object { Get-ChildItem -LiteralPath $_.Root -Filter hops.db -File -Recurse -Force -ErrorAction SilentlyContinue } | Where-Object { $_.FullName -notlike '*\backups\*' -and $_.FullName -notlike 'C:\ProgramData\HOPS.previous\*' } | Sort-Object LastWriteTime -Descending | ForEach-Object { $_.LastWriteTime.ToString('yyyy-MM-dd HH:mm') + '  ' + $_.DirectoryName }
```

Then type this in place of the command in step 2. **Change `<data_folder>`** to that folder,
such as `C:\hops\data`, and keep the quotes:

```powershell
& ([scriptblock]::Create((irm https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.ps1))) --from '<data_folder>'
```

**If it couldn't install HOPS 3.2.0,** it puts your old HOPS back, with all your data. It says
why, and what to do. All that it showed from your answer on is also in the file
`C:\ProgramData\HOPS logs\install.log`.

**If you closed the window, or the computer went off or restarted before the end,** HOPS may be
left stopped. Start your old HOPS first if you start it yourself, then do steps 1 to 3 again: the
command carries on from what it finds.

**Your old HOPS and its data stay where they were,** such as in `C:\hops`, so that you can [go
back](#go-back-windows). Its service, if it had one, is turned off.

From now on, use this command to upgrade: a new program that you put in the old folder does
nothing. HOPS starts with the computer: if a task in Task Scheduler, or a shortcut in the
Startup folder, still starts the old one, take that out.

Next: [What you'll see](#what-youll-see).

---

### Steps for a Mac

These are for every HOPS on a Mac that isn't in Docker, HOPS 2 included. The Mac needs macOS 13
or newer.

1. **Open Terminal** on the Mac HOPS runs on: press **Cmd+Space**, type `terminal` and press
   **Return**. Or connect to the Mac with SSH. If you start HOPS yourself, leave it running, so
   that the command finds it.
2. **Type the install command.** It asks for your Mac's password; nothing shows as you type it:

   ```bash
   curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash
   ```

3. **Read what it found, and answer.** Nothing has changed yet. If it is right, type `y` and
   press **Return**. If it isn't, press only **Return**: then nothing is changed.

   Here is an example of a HOPS that you start yourself:

   ```
   Found HOPS 3.1.0 in /Users/sam/hops
     It was started by hand, and its data is in /Users/sam/hops/data

   This will:
     1. Stop HOPS. Your dashboards can't be opened until step 5 is done.
     2. Copy your data to /Library/Application Support/HOPS/data (1 MB)
     3. Put HOPS 3.2.0 in /Library/Application Support/HOPS
     4. Start HOPS as a service, now and whenever this computer starts. You no longer start
        it yourself.
     5. Check that it opens
   Your old HOPS and its data stay where they are, so you can go back.

   If something starts that HOPS for you, such as a login item (System Settings › General ›
   Login Items) or a job of launchd, take that out before you go ahead. Otherwise 2 of them
   will run.

   Go ahead? [y/N]
   ```

   A HOPS that starts by a service you wrote yourself is found too: the command turns that
   service off.

   If something is in the way that you have to do yourself, it changes nothing and shows you
   what to type.
4. **Wait for the end.** It can take less than a minute, or a few minutes: macOS can keep the port
   of your old HOPS from the new one for a while. It is done when it says:

   ```
   HOPS 3.2.0 is installed and running, with all your data.
   ```

   Below that is the address to open, and where your old HOPS is kept.

**If it says that no HOPS was found,** press only **Return**, start your HOPS, and do steps 2 and
3 again.

**If your HOPS doesn't start any more,** find its data folder. This looks through the whole
computer, so it can take a few minutes. It is 1 long line: copy all of it. Each line it lists is a
data folder, with when it last changed in front. If there is more than 1, take the one that changed
when you last changed something in HOPS:

```bash
sudo find / -path /System/Volumes -prune -o -name hops.db -not -path "*/backups/*" -not -path "/Library/Application Support/HOPS/data.previous/*" -exec stat -f "%Sm  %N" -t "%Y-%m-%d %H:%M" {} + 2>/dev/null | sed 's|/hops.db$||' | sort -r
```

Then type this in place of the command in step 2. **Change `<data_folder>`** to that folder,
such as `/Users/sam/hops/data`, and keep the quotes:

```bash
curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash -s -- --from '<data_folder>'
```

**If it couldn't install HOPS 3.2.0,** it puts your old HOPS back, with all your data. It says
why, and what to do. All that it showed from your answer on is also in the file
`/Library/Logs/HOPS/install.log`.

**If you closed the window or lost the connection,** the work goes on to its end. Do steps 1
and 2 again: it says that it is still running, or that HOPS 3.2.0 is installed.

**If the Mac went off or restarted before the end,** do steps 1 to 3 again: the command puts
things right. If you started your old HOPS yourself, type the line that the command showed below
*The work begins* in place of the one in step 2.

**Your old HOPS and its data stay where they were,** such as in `/Users/sam/hops`, so that you can
[go back](#go-back-mac). Its service, if it had one, is turned off.

From now on, use this command to upgrade: a new program that you put in the old folder does
nothing.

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

**If HOPS opens on its own computer but not on another one,** a firewall is keeping the others
out: see [Can't reach the web interface](#cant-reach-the-web-interface).

**If you see *HOPS isn't available right now*,** the upgrade didn't
work. Your data has not been changed. Sign in on that page to see what went
wrong and what to do next (see [HOPS isn't available right
now](#hops-isnt-available-right-now)).

**What is different now?** The [Changelog](CHANGELOG.md) lists what is new in each
version, and what the upgrade changes in the dashboards you already have.

**Keep the copies for a while.** They are your way back. On Linux, on Windows and on a Mac, the
install command said at its end where they are, and what you can delete once you are sure that
you won't go back. That is also in its log: see [Logs](#logs). With Docker, and on Linux without
systemd, they have your old version in their names. Once you are happy with the new version, you
can delete them.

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
| Windows, upgraded with the install command | [Go back: Windows](#go-back-windows) |
| A Mac, upgraded with the install command | [Go back: Mac](#go-back-mac) |

What you changed since the upgrade is not carried back. The steps say where it stays. With
Docker, the old copy replaces it.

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

The install command turned your old HOPS off, and kept it and its data. **Have you deleted it
since?** Then follow [Go back with HOPS's own
backup](#go-back-with-hopss-own-backup) instead.

1. Open PowerShell as administrator: click **Start**, type `powershell`, click **Run as
   administrator** on the right, then click **Yes**.
2. Turn the new HOPS off:

   ```powershell
   Set-Service HOPSServer -StartupType Disabled; Stop-Service HOPSServer
   ```

3. Start the old HOPS. Do only the one that fits:

   - **It started with Windows, as a service.** Its service is still there, turned off. Turn it on
     again and start it.

     **Change `<old_service>`** to its name, both times. It is `HOPS` if you followed the 3.1.0
     guide:

     ```powershell
     Set-Service '<old_service>' -StartupType Automatic; Start-Service '<old_service>'
     ```

   - **You started it yourself.** Start it the way you did before.
   - **Did the command's last screen name `C:\ProgramData\HOPS.previous`?** It does that when you
     had gone back [with HOPS's own backup](#go-back-with-hopss-own-backup) before, and then
     upgraded again. Start the 3.1.0 that you downloaded then, with that copy, and leave the window
     open for as long as you use HOPS. Other computers can open it once Windows's firewall lets it
     through, as step 3 there says:

     ```powershell
     & 'C:\Program Files\HOPS\hops-3.1.0.exe' --data C:\ProgramData\HOPS.previous
     ```

     **Forgotten its password?** In [Forgotten password](#forgotten-password), use the line with
     `--data`, and this folder: `C:\ProgramData\HOPS.previous`. The line without `--data` gives a
     password for the new HOPS, which is off.

**Not sure how it was started, or where it is?** The install command said so at its end, in the part
that begins with *Your HOPS 3.1.0 is*. This shows it again:

```powershell
Get-Content -LiteralPath 'C:\ProgramData\HOPS logs\install.log' -Encoding UTF8
```

What you changed since the upgrade stays in `C:\ProgramData\HOPS`. **To upgrade again,** follow
[Steps for Windows](#steps-for-windows). The command finds both: choose your old one. It shows you what
to type first, and keeps the data of the newer one in a folder beside `C:\ProgramData\HOPS`.

**Sure that you won't go back?** Then you can delete the old HOPS and its data: the install command
named the file and the folder at its end. If it had a service, take that away as well. First close the
**Services** window, **Task Manager** and **Event Viewer**, as Windows keeps a service for as long as
one of these shows it.

**Change `<old_service>`** to its name. It is `HOPS` if you followed the 3.1.0 guide:

```powershell
sc.exe delete '<old_service>'
```

If no other service uses `nssm.exe` in that folder, you can delete that file after that.

---

### Go back: Mac

The install command turned your old HOPS off, and kept it and its data. **Have you deleted it
since?** Then follow [Go back with HOPS's own
backup](#go-back-with-hopss-own-backup) instead.

1. Open **Terminal**: press **Cmd+Space**, type `terminal` and press **Return**.
2. Turn the new HOPS off. If it asks for a password, type your Mac's; nothing shows as you type it:

   ```bash
   sudo launchctl disable system/lan.hops.server &&
   sudo launchctl bootout system/lan.hops.server
   ```

3. Start the old HOPS. Do only the one that fits. If it says that the port or the address is already
   in use, wait a minute and try again: macOS can keep the port for a while.

   - **You started it yourself.** Start it the way you did before.
   - **It started with the Mac, by a service that you wrote yourself.** That service is still there,
     turned off. Turn it on again and start it.

     **Change `<old_service>`** to its name, such as `com.example.dash`, both times. If its file in
     `/Library/LaunchDaemons` has another name, type that one in the second line:

     ```bash
     sudo launchctl enable system/<old_service> &&
     sudo launchctl bootstrap system /Library/LaunchDaemons/<old_service>.plist
     ```

   - **It started when you signed in,** by a service of your own account, which the install command
     asked you to turn off.

     **Change `<old_service>`** to its name, such as `com.example.hops`. Type this signed in as
     yourself, without `sudo`:

     ```bash
     launchctl enable "user/$(id -u)/<old_service>"
     ```

     Then sign out of the Mac (Apple menu › **Log Out**), and sign in again.
   - **Did the command's last screen name
     `/Library/Application Support/HOPS/data.previous`?** It does that when you had gone back [with
     HOPS's own backup](#go-back-with-hopss-own-backup) before, and then upgraded again. This puts
     that copy and your 3.1.0 back, and starts it. What you changed since the upgrade is kept in
     `data.3.2.0`, in the same folder:

     ```bash
     cd "/Library/Application Support/HOPS" &&
     sudo ls data.previous/hops.db previous/hops &&
     sudo mv data data.3.2.0 &&
     sudo mv data.previous data &&
     sudo mv hops hops-3.2.0 &&
     sudo mv previous/hops hops &&
     sudo chown -R _hops:_hops data &&
     sudo chmod 750 data &&
     sudo launchctl enable system/lan.hops.server &&
     sudo launchctl bootstrap system /Library/LaunchDaemons/lan.hops.server.plist
     ```

     If `data.3.2.0` is there already, from going back like this before, the newer data goes inside
     it, to `data.3.2.0/data`.

     If it says `No such file or directory`, there is no such copy, and nothing was changed. HOPS is
     still off, from step 2: to start it again, type only the last 2 of these lines.

**Not sure how it was started, or where it is?** The install command said so at its end, in the part
that begins with *Your HOPS 3.1.0 is*. This shows it again:

```bash
sudo cat /Library/Logs/HOPS/install.log
```

What you changed since the upgrade stays in `/Library/Application Support/HOPS/data`. After the last
case above it is in `data.3.2.0` beside that one, and `data` is what your 3.1.0 uses: don't delete
`data`.

**To upgrade again,** follow [Steps for a Mac](#steps-for-a-mac). The command finds both: choose your
old one. It shows you what to type first, and keeps the data of the newer one in a folder beside that
one. After the last case above it finds only your 3.1.0, and asks whether to go ahead.

**Sure that you won't go back?** Then you can delete the old HOPS and its data: the install command
named the files and the folder at its end.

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
     sudo mv hops-old <program> &&
     sudo chown root:root <program>
     ```

     In a Proxmox container, leave out the word `sudo`.
   - **Windows.** 3.1.0 can't be a service of Windows by itself, so it runs in a window. In
     PowerShell opened as administrator:

     ```powershell
     Set-Service HOPSServer -StartupType Disabled
     curl.exe -fL -o 'C:\Program Files\HOPS\hops-3.1.0.exe' https://github.com/weaversgrainthorpe/HOPS/releases/download/v3.1.0/hops-windows-amd64.exe
     ```

   - **Mac.** **Change `<chip>`** to `arm64` for an Apple chip, or `amd64` for Intel. To see which
     yours has, open the Apple menu › **About This Mac**: it says **Chip Apple…** or
     **Processor … Intel**:

     ```bash
     cd ~
     curl -fL -o hops-old https://github.com/weaversgrainthorpe/HOPS/releases/download/v3.1.0/hops-darwin-<chip> &&
     chmod +x hops-old &&
     sudo mv "/Library/Application Support/HOPS/hops" "/Library/Application Support/HOPS/hops-3.2.0" &&
     sudo mv hops-old "/Library/Application Support/HOPS/hops" &&
     sudo chown root:wheel "/Library/Application Support/HOPS/hops"
     ```

   - **Docker.** In `docker-compose.yml`, change HOPS's `image:` line to
     `image: ghcr.io/weaversgrainthorpe/hops:3.1.0`, and save it.
3. Do the last step of [Put a backup back by hand](#put-a-backup-back-by-hand): start HOPS. On
   Windows, type this instead, and leave the window open for as long as you use HOPS:

   ```powershell
   & 'C:\Program Files\HOPS\hops-3.1.0.exe' --data C:\ProgramData\HOPS
   ```

   The install command let only 3.2.0 through Windows's firewall, so other computers can't open
   3.1.0 until you allow it too. If Windows asks about its firewall, allow **private networks**, so
   your other computers and phones can open HOPS.

   Sign in with the user name and password you wrote down, and choose a new password.

Don't restore that backup on the 3.2.0 Backups page to go back: 3.2.0 would only update it
again. An export made by 3.2.0 can't be imported into 3.1.0 either: 3.1.0 says *Could not
detect the file format* and changes nothing.

---

### Upgrading from 2.x

Start HOPS 3 on your HOPS 2 data folder, and it moves your dashboards and
settings over by itself, that first time. There is nothing to export or import.

It makes a safety backup first, named *Before the upgrade to 3.2.0* on
**Settings › Backups** (with the number of the version you upgraded to). HOPS
keeps it for as long as it stays pinned, and it is [your way back to
2.2.1](#rolling-back-from-3x-to-221). If the backup or the upgrade fails,
nothing is changed and 2.2.1 still opens your data. HOPS then shows *HOPS isn't
available right now*: sign in there with your HOPS 2 password to see why and what to
do (see [HOPS isn't available right now](#hops-isnt-available-right-now)).

Afterwards, HOPS checks the status of the same tiles as 2.2.1 did, and no
others. The User Guide's [Upgrading from HOPS 2](USER_GUIDE.md#upgrading-from-hops-2)
says what became of groups, sizes and settings.

**On Linux, on Windows and on a Mac,** follow [the steps for your computer](#1-find-your-hops).
There is nothing to check first: the command finds HOPS 2, and starts HOPS 3 the right way. If it
can't tell where HOPS 2 keeps its data, it changes nothing, and shows you how to find that folder
and what to type then.

**On Linux without systemd,** check these first, then follow [Steps for Linux without
systemd](#steps-for-linux-without-systemd).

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

It makes a backup when it starts (not after **Restart HOPS**, which changes no data), before
each change to your dashboards, icons, backgrounds, detectors or categories (saving a Global
setting doesn't make one), and before an upgrade, a restore or a factory reset. It keeps your
newest ones and deletes older ones. To see how many it keeps, or to change that, use **Settings
› Global settings › Backups › Number of backups kept**. A backup you **pin** is never deleted.

A backup holds your dashboards, settings, icons and backgrounds, the computers paired with the
HOPS helper, and Discovery's detectors, categories and latest scan or file check. It never holds
your HOPS password. If one can't be made, Settings shows a warning until one can. The User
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
2. [Install HOPS](#installing-the-details) on the new one, sign in, and choose a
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
sudo ls <data_folder>-<copy_name>/hops.db &&
sudo mv <data_folder> <data_folder>-replaced-<copy_name> &&
sudo cp -a <data_folder>-<copy_name> <data_folder>
sudo systemctl start hops
```

If it says `No such file or directory`, there is no HOPS data in a copy with that name, and
nothing was changed.

**Before you put the same copy back again,** rename or delete the folder with `replaced` in its name
from the time before. To delete it, use the line under *Delete each one you don't want* in
[Uninstalling](#uninstalling), and only that line. If you leave the folder there, the data HOPS has
now goes inside it, and nothing tells you so. If it says `Directory not empty`, that has happened
before as well, and nothing was changed: rename or delete the folder, and start again.

**Docker.** In the folder that holds `docker-compose.yml` (`docker compose ls -a`
shows it). The second command lists what it copies: check that `./hops.db` is there. If it lists
nothing, a copy with that name is there from an earlier time, and nothing was copied: use another
name in place of `<copy_name>`, such as `2026-12-27-b`.

**Change `<copy_name>`** to a name you haven't used before, such as today's date,
`2026-12-27`:

```bash
docker compose stop
docker run --rm --volumes-from hops -v "${PWD}:/backup" alpine sh -c "test ! -e /backup/hops-<copy_name>.tar.gz && tar czvf /backup/hops-<copy_name>.tar.gz -C /app/data ."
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

**Windows, installed with the install script.** Open PowerShell as administrator: click
**Start**, type `powershell`, click **Run as administrator** on the right, then click **Yes**.

**Change `<copy_name>`** to a name you haven't used before, such as today's date, `2026-12-28`,
all 3 times. The second line is long: copy all of it.

```powershell
Stop-Service HOPSServer
if (New-Item -ItemType Directory -Path 'C:\ProgramData\HOPS.<copy_name>') { icacls 'C:\ProgramData\HOPS.<copy_name>' /inheritance:r /grant '*S-1-5-32-544:(OI)(CI)F' /grant '*S-1-5-18:(OI)(CI)F'; robocopy 'C:\ProgramData\HOPS' 'C:\ProgramData\HOPS.<copy_name>' /E /R:2 /W:2 }
Start-Service HOPSServer
```

It ends with a table: the numbers below **FAILED** must all be 0. If it says that the folder
already exists, nothing was copied: use another name.

To put it back, **change `<copy_name>`** to the name you gave the copy, all 5 times. What HOPS has
now is kept, with `replaced` in its name. The second line is long: copy all of it.

```powershell
Stop-Service HOPSServer
if (Test-Path -LiteralPath 'C:\ProgramData\HOPS.<copy_name>\hops.db') { New-Item -ItemType Directory -Path 'C:\ProgramData\HOPS.replaced-<copy_name>' -ErrorAction Stop; icacls 'C:\ProgramData\HOPS.replaced-<copy_name>' /inheritance:r /grant '*S-1-5-32-544:(OI)(CI)F' /grant '*S-1-5-18:(OI)(CI)F'; Get-ChildItem -LiteralPath 'C:\ProgramData\HOPS' -Force | Move-Item -Destination 'C:\ProgramData\HOPS.replaced-<copy_name>' -ErrorAction Stop; robocopy 'C:\ProgramData\HOPS.<copy_name>' 'C:\ProgramData\HOPS' /E /R:2 /W:2 } else { 'There is no HOPS data in a copy with that name, so nothing was changed.' }
Start-Service HOPSServer
```

It ends with the same table: the numbers below **FAILED** must all be 0. If it says that the folder
already exists, you have put this copy back before, and nothing was changed: use another name in
place of `HOPS.replaced-<copy_name>`, all 3 times.

**A Mac, installed with the install script.** Open **Terminal**: press **Cmd+Space**, type
`terminal` and press **Return**. Stop HOPS. If it asks for a password, type your Mac's; nothing
shows as you type it:

```bash
sudo launchctl bootout system/lan.hops.server
```

Copy the data and start HOPS again.

**Change `<copy_name>`** to a name you haven't used before, such as today's date, `2026-12-28`,
both times:

```bash
cd "/Library/Application Support/HOPS" &&
sudo mkdir -m 700 data.<copy_name> &&
sudo cp -a data/. data.<copy_name>/
sudo launchctl bootstrap system /Library/LaunchDaemons/lan.hops.server.plist
```

To put it back, stop HOPS:

```bash
sudo launchctl bootout system/lan.hops.server
```

Then **change `<copy_name>`** to the name you gave the copy, all 4 times. What HOPS has now is
kept, with `replaced` in its name:

```bash
cd "/Library/Application Support/HOPS" &&
sudo ls data.<copy_name>/hops.db &&
sudo mkdir -m 700 data.replaced-<copy_name> &&
sudo find data/ -mindepth 1 -maxdepth 1 -exec mv {} data.replaced-<copy_name>/ \; &&
sudo cp -a data.<copy_name>/. data/ &&
sudo chown -R _hops:_hops data/ &&
sudo chmod 750 data
sudo launchctl bootstrap system /Library/LaunchDaemons/lan.hops.server.plist
```

If it says `No such file or directory`, there is no HOPS data in a copy with that name, and nothing
was changed. If it says `File exists`, you have put this copy back before, and nothing was changed:
use another name in place of `data.replaced-<copy_name>`, both times.

**A program you start yourself, in a window,** on any computer:

1. Stop HOPS: click in its window and press **Ctrl+C** (**Control+C** on a Mac).
2. Copy the `data` folder beside the program, and give the copy a name of its own, such as
   `data-2026-12-28`.
3. Start HOPS again.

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
| Windows, installed with the install script | [By hand: Windows](#by-hand-windows) |
| A Mac, installed with the install script | [By hand: Mac](#by-hand-mac) |
| Windows or a Mac, a program you start yourself | [By hand: a program you start yourself on Windows or a Mac](#by-hand-a-program-you-start-yourself-on-windows-or-a-mac) |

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
   `hops-before`. If it says `cannot stat`, there was no database to move, or no
   unpacked backup with that name: check the name, and run only the last line.
4. A backup holds no password. This gives HOPS a temporary one: write down what it prints.

   ```bash
   /opt/hops/hops reset-password --data /var/lib/hops
   ```

   If it says that there is no HOPS database, don't go on to step 5: HOPS would start empty. Type
   the last line of step 3 again, with the right name, and then this step again.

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
   `before`. If it says `cannot stat`, there was no database to move, or no unpacked backup with
   that name: check the name, and run only the last 2 lines.
4. A backup holds no password. This gives HOPS a temporary one: write down what it prints.

   **Change `<program>`** and **change `<data_folder>`** as in step 2:

   ```bash
   sudo <program> reset-password --data <data_folder>
   ```

   If it says that there is no HOPS database, don't go on to step 5: HOPS would start empty. Type
   the last 2 lines of step 3 again, with the right name, and then this step again.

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

1. Open PowerShell as administrator: click **Start**, type `powershell`, click **Run as
   administrator** on the right, then click **Yes**. Use it for all the steps.

   Stop HOPS and list your backups, the newest at the bottom. Choose one:

   ```powershell
   Stop-Service HOPSServer
   dir C:\ProgramData\HOPS\backups | Sort-Object LastWriteTime
   ```

2. Unpack it.

   **Change `<backup_name>`** to the backup's name without `.db.gz`:

   ```powershell
   & 'C:\Program Files\HOPS\hops.exe' unpack-backup 'C:\ProgramData\HOPS\backups\<backup_name>.db.gz'
   ```

   **Does its name end in `.db`, not `.db.gz`?** Then it isn't packed, so run this
   instead. **Change `<backup_name>`** to its name without `.db`, both times:

   ```powershell
   Copy-Item 'C:\ProgramData\HOPS\backups\<backup_name>.db' 'C:\ProgramData\HOPS\backups\unpacked-<backup_name>.db'
   ```

3. Put it in place. The first line makes a new folder that only administrators can open, and moves
   the data HOPS can't use there. It is 1 long line: copy all of it.

   ```powershell
   if (New-Item -ItemType Directory -Path 'C:\ProgramData\HOPS.before') { icacls 'C:\ProgramData\HOPS.before' /inheritance:r /grant '*S-1-5-32-544:(OI)(CI)F' /grant '*S-1-5-18:(OI)(CI)F'; Move-Item -Path 'C:\ProgramData\HOPS\hops.db*' -Destination 'C:\ProgramData\HOPS.before' }
   ```

   If it says that the folder already exists, you have done this before: use another name in place
   of `HOPS.before`, all 3 times.

   **Change `<backup_name>`** as in step 2:

   ```powershell
   Move-Item -LiteralPath 'C:\ProgramData\HOPS\backups\unpacked-<backup_name>.db' -Destination 'C:\ProgramData\HOPS\hops.db'
   ```

   If it says that the item does not exist, there is no unpacked backup with that name: check the
   name, and type this line again.

4. A backup holds no password. This gives HOPS a temporary one: write down what it prints.

   ```powershell
   & 'C:\Program Files\HOPS\hops.exe' reset-password --data C:\ProgramData\HOPS
   ```

   If it says that there is no HOPS database, don't go on to step 5: HOPS would start empty. Type
   the last line of step 3 again, with the right name, and then this step again.

5. Start HOPS, open it in your browser, and sign in with the temporary password:

   ```powershell
   Start-Service HOPSServer
   ```

---

### By hand: Mac

1. Open **Terminal**: press **Cmd+Space**, type `terminal` and press **Return**. Use this window
   for all the steps. If it asks for a password, type your Mac's; nothing shows as you type it.

   Stop HOPS:

   ```bash
   sudo launchctl bootout system/lan.hops.server
   ```

   Go to HOPS's folder and list your backups, the newest at the bottom. Choose one:

   ```bash
   cd "/Library/Application Support/HOPS"
   sudo ls -ltr data/backups
   ```

2. Unpack it.

   **Change `<backup_name>`** to the backup's name without `.db.gz`:

   ```bash
   sudo ./hops unpack-backup data/backups/<backup_name>.db.gz
   ```

   **Does its name end in `.db`, not `.db.gz`?** Then it isn't packed, so run this
   instead. **Change `<backup_name>`** to its name without `.db`, both times:

   ```bash
   sudo cp data/backups/<backup_name>.db data/backups/unpacked-<backup_name>.db
   ```

3. Put it in place. The data HOPS can't use goes to a new folder, `data.before`.

   **Change `<backup_name>`** as in step 2:

   ```bash
   sudo mkdir -m 700 data.before &&
   sudo sh -c 'mv data/hops.db* data.before/' &&
   sudo mv data/backups/unpacked-<backup_name>.db data/hops.db &&
   sudo chown _hops:_hops data/hops.db
   ```

   If it says `File exists`, you have done this before: use another name in place of
   `data.before`, both times. If it says `No such file or directory`, there was no database to
   move, or no unpacked backup with that name: check the name, and run only the last 2 lines.
4. A backup holds no password. This gives HOPS a temporary one: write down what it prints.

   ```bash
   sudo ./hops reset-password --data "/Library/Application Support/HOPS/data"
   ```

   If it says that there is no HOPS database, don't go on to step 5: HOPS would start empty. Type
   the last 2 lines of step 3 again, with the right name, and then this step again.

5. Start HOPS, open it in your browser, and sign in with the temporary password:

   ```bash
   sudo launchctl bootstrap system /Library/LaunchDaemons/lan.hops.server.plist
   ```

---

### By hand: a program you start yourself on Windows or a Mac

These need no commands. They bring back your dashboards and settings, but not the icons and
backgrounds you added: you add those again.

1. Stop HOPS: click in its window and press **Ctrl+C** (**Control+C** on a Mac).
2. In HOPS's folder, rename the folder `data` to `data-before`, and make a new, empty folder
   `data`.
3. Start HOPS the way you always do, sign in with the password `admin`, and choose a password.
4. Go to **Settings › Backups** and click **Add a backup from a file**. Choose the backup you want
   from the `backups` folder in `data-before`.
5. [Put that backup back](#put-a-backup-back): click the circular arrow (**Restore**) on its row.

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

Copy anything you want to keep first: a backup **Download**, an export, or
[the data folder](#copy-the-whole-data-folder).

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

**Windows install script:** first close the **Services** window, **Task Manager** and **Event
Viewer**, as Windows keeps a service for as long as one of these shows it. Then open PowerShell as
administrator: click **Start**, type `powershell`, click **Run as administrator** on the right,
then click **Yes**. Type these lines, one by one. They take away the service, the rule in Windows's
firewall and the program:

```powershell
Set-Service HOPSServer -StartupType Disabled; Stop-Service HOPSServer
sc.exe delete HOPSServer
Remove-NetFirewallRule -DisplayName 'HOPS server'
Remove-Item -LiteralPath 'C:\Program Files\HOPS' -Recurse -Force
```

Your data is still in `C:\ProgramData\HOPS`: stop here to keep it. To delete it as well, type these
too. The second one deletes every copy beside it, set aside by the install command or made by you
with this guide. The last one deletes the logs:

```powershell
Remove-Item -LiteralPath 'C:\ProgramData\HOPS' -Recurse -Force
Remove-Item -Path 'C:\ProgramData\HOPS.*' -Recurse -Force
Remove-Item -LiteralPath 'C:\ProgramData\HOPS logs' -Recurse -Force
```

If the window was ever closed in the middle of an install, its download may be left over. This
deletes it:

```powershell
Remove-Item -Path 'C:\Windows\Temp\hops-download-*' -Recurse -Force
```

If the install command moved your HOPS from another folder, such as `C:\hops`, the old one is still
there: delete its program and its data folder too. If it was the service from the 3.1.0 guide, take
that away first:

```powershell
sc.exe delete HOPS
```

**A Windows service from the 3.1.0 guide (NSSM),** when you never used the install command: open
PowerShell as administrator, as above, and type these. Then delete the folder `C:\hops`, with your
data in it:

```powershell
Stop-Service HOPS
sc.exe delete HOPS
```

**Mac install script:** open **Terminal** (press **Cmd+Space**, type `terminal` and press
**Return**), and stop HOPS. If it asks for a password, type your Mac's; nothing shows as you type
it. If it says *No such process*, HOPS is off already: go on.

```bash
sudo launchctl bootout system/lan.hops.server
```

**Uninstalling deletes your data as well,** with every copy of it in HOPS's folder. To keep it,
copy it somewhere else first. **Change `<new_folder>`** to a folder that isn't there yet, such as
`/Users/sam/hops-data`, both times:

```bash
sudo cp -a '/Library/Application Support/HOPS/data' <new_folder>
sudo chown -R "$(whoami)" <new_folder>
```

To use that copy later, install HOPS with it. **Change `<new_folder>`** to the same folder:

```bash
curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash -s -- --from '<new_folder>'
```

To uninstall, type these, one by one. The last 2 take away the account that HOPS ran as, and the
very last one shows what it deleted:

```bash
sudo rm /Library/LaunchDaemons/lan.hops.server.plist
sudo rm -rf "/Library/Application Support/HOPS"
sudo rm -rf /Library/Logs/HOPS
sudo dscl . -delete /Users/_hops
sudo dseditgroup -o delete _hops
```

If the Mac ever went off or restarted in the middle of an install, its download may be left over.
This deletes it. If it says *no matches found*, there is none:

```bash
sudo rm -rf "/Library/Application Support/.hops-download."*
```

If you upgraded again after going back, or brought older dashboards in, the install command may have
had you move the file of HOPS's service aside. HOPS doesn't use that file. This deletes it. If it
says *No such file or directory*, there is none:

```bash
sudo rm /Library/LaunchDaemons/lan.hops.server.plist.old
```

If the install command moved your HOPS from another folder, the old one is still there: delete its
program and its data folder too, and the file of its service in `/Library/LaunchDaemons`, if it had
one.

**Binary download:** stop HOPS, and delete the program and its data folder.

**Copies you made when you upgraded or went back** are beside the program and the data folder. Their
names have a version, a date, or a word such as `replaced` or `before` in them. Delete them too if
you don't want them.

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
  `docker compose ps`. Windows, in PowerShell opened as administrator: `Get-Service HOPSServer`
  ([how to open it](#windows)). A Mac, in Terminal: `sudo launchctl print system/lan.hops.server`
  ([what it shows](#mac)). Started by hand: its window is open. If it isn't running, see [HOPS
  won't start](#hops-wont-start).
- **Try `http://localhost:8080`** in a browser on the computer HOPS runs on. If that works,
  only other computers are being kept out, usually by that computer's firewall: see below.
- Check the port: HOPS logs it on startup (`addr=[::]:8080`: the number at the
  end).
- **HOPS opens on its own computer, but not on another one?** Then a firewall is keeping the
  others out.

  On Windows, the install command lets HOPS through on a network that Windows calls private.
  Check that yours is: open **Settings**, click **Network & internet**, click the network that
  you use, and choose **Private**. If you have a firewall besides that of Windows, as in
  Bitdefender, let `C:\Program Files\HOPS\hops.exe` through it too.

  On a Mac, do what [The Mac's firewall](#the-macs-firewall) says.

  On Linux, let HOPS's port through. With UFW, as on Ubuntu and Debian. **Change `<port>`** to
  HOPS's port, normally `8080`:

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
  the last port that worked. It says so at the top of Global settings and in a
  notice on every Settings page; its log says `could not listen on the saved address`.

### HOPS won't start

- Read its log: [Logs](#logs) says where it is for each way of installing. HOPS says there why it
  stopped.
- Check the data folder exists and is writable by the user HOPS runs as.
- Check that no other program uses HOPS's port.

  On Linux. **Change `<port>`** to HOPS's port, normally `8080`:

  ```bash
  sudo ss -tlnp | grep <port>
  ```

  On Windows, in PowerShell opened as administrator ([how to open it](#windows)). Red text means
  that no program uses the port. **Change `<port>`** to HOPS's port, normally `8080`:

  ```powershell
  Get-Process -Id (Get-NetTCPConnection -LocalPort <port> -State Listen).OwningProcess
  ```

  On a Mac, in Terminal. **Change `<port>`** to HOPS's port, normally `8080`:

  ```bash
  sudo lsof -nP -iTCP:<port> -sTCP:LISTEN
  ```
- On a Mac, check that **hops** is on in **System Settings › General › Login Items**.
- `flag provided but not defined`: the start command has an option HOPS
  doesn't know, often an old `--frontend`. See
  [Command-line options](#command-line-options).
- If its log says it can't use the database, [put a backup back by
  hand](#put-a-backup-back-by-hand).

### HOPS starts but my dashboards are missing

**Did you install HOPS with the install command,** and is it new and empty while you had a HOPS
before? Type the install command again. It changes nothing before you answer, and shows what to
type to bring your old dashboards in.

**Do you start HOPS yourself?** It is probably looking at a different data folder. The startup log
line `server starting ... data_dir=...` shows which one. Start it with `--data`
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
choose a new one. HOPS can keep running while you do this.

| Installed with | Run |
|----------------|-----|
| Linux install script | `sudo /opt/hops/hops reset-password` |
| Proxmox container, on the Proxmox host | `pct exec <container_number> -- /opt/hops/hops reset-password`. **Change `<container_number>`** to its number, such as `105` |
| Docker | `docker exec hops ./hops reset-password` |
| Windows install script, in PowerShell opened as administrator (click **Start**, type `powershell`, click **Run as administrator** on the right, then click **Yes**) | `& 'C:\Program Files\HOPS\hops.exe' reset-password` |
| Mac install script, in Terminal (press **Cmd+Space**, type `terminal` and press **Return**) | `sudo "/Library/Application Support/HOPS/hops" reset-password` |
| A program you start yourself, on Linux or a Mac, in its folder | `./<program_name> reset-password`. **Change `<program_name>`** to your program's name, such as `hops-linux-amd64` |
| A program you start yourself, on Windows, in PowerShell, in its folder | `.\hops-windows-amd64.exe reset-password` |

**Already inside the Proxmox container,** as `root`? Type the line for the Linux install script
there, without the word `sudo`. **Did you give your Docker container another name?** Put it in
place of the first `hops` in the line for Docker.

**It prints a user name too?** Then the data is as an older version left it (2.2.1, 3.0.0, 3.0.1
or 3.1.0), such as a copy you put back to go back to that version. That version asks for the user
name as well as the password. Nothing else in the data is changed.

It looks for your data by itself, and prints *Data folder:* and the folder it used. If it finds none,
it changes nothing and says where it looked. If it says that it isn't allowed to look inside a folder,
type the line with `sudo` in front, or on Windows in PowerShell opened as administrator. Used with
`sudo`, it leaves the data with the account that owns it. If it finds the data of more than one HOPS:

- **Linux and Windows:** it uses that of the installed HOPS (the service `hops`, or **HOPS server**
  on Windows), and lists the others, which it doesn't change. If that service doesn't start with the
  computer, it changes nothing and lists them all.
- **Mac:** it changes nothing and lists them all. It finds another HOPS only while that one is
  running.

It doesn't list an old HOPS that you started yourself and that is off. On Windows, it doesn't list one
that is running in a window either. **Did you go back to such a HOPS on Windows?** Then choose its
folder yourself: without `--data`, you get a password for the installed HOPS, which is off.

**Which folder is yours?** If a browser is still signed in, **About HOPS** (the **ⓘ** in the top bar,
or in its ☰ menu) shows the data folder of the HOPS you are using.

**To choose the folder yourself,** type the same line with ` --data '<data_folder>'` at its end.
**Change `<data_folder>`** to one that it listed, or to the folder of your old HOPS's data, such as
`/home/sam/hops/data` on Linux, `C:\hops\data` on Windows or `/Users/sam/hops/data` on a Mac. The
install command named that folder at its end. To see that again, follow *Not sure how it was started,
or where it is?* in [Go back: Windows](#go-back-windows) or [Go back: Mac](#go-back-mac), or steps
1 and 2 of [Go back: Linux](#go-back-linux).

### Logs

**Settings › Logs** shows what HOPS has been doing since it last started,
with **Copy**, **Download text** and **Download JSON** for when you ask for
help. It keeps the lines only until HOPS next restarts, and it can't be
opened when HOPS can't start. It shows each line's time in the HOPS time zone.

HOPS's log is also kept outside HOPS, where you started it. The same lines there carry UTC,
marked with a *Z* (`time=2026-11-25T04:20:57.123Z`):

- **Linux install script, Proxmox container, or your own systemd unit:**
  on the computer that runs HOPS, open a terminal and run
  `journalctl -u hops --since today` (with `sudo` in front if you aren't
  root). For a Proxmox container, first run `pct enter <container_number>` on the
  host: **change `<container_number>`** to its number, such as `105`.
- **Docker:** in the folder with your `docker-compose.yml`, run
  `docker compose logs hops`. In any other folder, `docker logs hops` shows the same.
- **Windows install script:** the file `C:\ProgramData\HOPS logs\hops.log`. When it is over 5 MB,
  the older part goes to `hops.log.1` beside it. To see its last 50 lines, open PowerShell as
  administrator (click **Start**, type `powershell`, click **Run as administrator** on the right,
  then click **Yes**), and type:

  ```powershell
  Get-Content -LiteralPath 'C:\ProgramData\HOPS logs\hops.log' -Encoding UTF8 -Tail 50
  ```
- **Mac install script:** the file `/Library/Logs/HOPS/hops.log`. When it is over 5 MB, HOPS empties
  it the next time it starts. To see its last 50 lines, open **Terminal** (press **Cmd+Space**, type
  `terminal` and press **Return**), and type:

  ```bash
  sudo tail -n 50 /Library/Logs/HOPS/hops.log
  ```
- **Run by hand:** the terminal window HOPS runs in.

The install command keeps a log of its own, of all that it showed from the moment you answered `y`.
On Linux it is `/var/log/hops-install.log`, on Windows `C:\ProgramData\HOPS logs\install.log`, and
on a Mac `/Library/Logs/HOPS/install.log`.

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
| `install` | Install HOPS on this computer, or upgrade the HOPS that is here. The [install scripts](#installing-the-details) download HOPS and run this for you, with the [options](#options) you give them. |
| `reset-password` | Give HOPS a temporary password (see [Forgotten password](#forgotten-password)). |
| `unpack-backup <file.db.gz>` | Unpack a backup beside itself, to [put it back by hand](#put-a-backup-back-by-hand). |
| `--version` | Show the version of this HOPS program, and don't start it. |
| `--help` | List them. |

HOPS doesn't start with an option it doesn't know. A common one is `--frontend`, from
HOPS 2.1 and older: remove it from your start command or service file.

---

## Security

HOPS has one admin password. Anyone who can reach HOPS can view your dashboards,
except those marked **Admin only**. Changing anything, and running an SSH script
tile (unless its admin chose **Anyone who can see this dashboard**), needs the
password. So:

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
