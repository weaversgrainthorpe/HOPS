# HOPS Installation & Deployment Guide

**Version 3.2.0**

HOPS is one program. Install it on one computer in your home or home lab that stays on. Every other computer, phone
and tablet on the same network opens it in a web browser.

Installing takes about 5 minutes. **The same steps upgrade a HOPS you already have,** and keep your dashboards.

Everything else (options, Docker's steps, going back, removing HOPS, and what to do when something goes wrong) is in
[the details](DEPLOY-DETAILS.md).

## 1. What you need

| Where HOPS runs | What it needs |
|-----------------|---------------|
| **Linux** | A distribution that uses systemd, as nearly all do. Raspberry Pi OS is one |
| **macOS** | macOS 13 or newer |
| **Windows** | Windows 10 or 11 |
| **Proxmox VE** | A Proxmox server. HOPS gets a container of its own on it |
| **Docker** | Docker with Compose. Follow [Docker](DEPLOY-DETAILS.md#docker), then come back to [step 3](#3-open-hops) |

- **A 64-bit processor and a 64-bit operating system.** 32-bit environments, such as the original Pi Zero and Zero W,
  can't run HOPS.
- **An account with administrator rights** on that computer, and **an internet connection** while it installs.
- **Port 8080 free,** if HOPS is new there. You can change the port afterwards, in HOPS. With
  Docker, you change it in [Docker's own file](DEPLOY-DETAILS.md#customising-the-port).

Docker is a good choice if you already use it. If you don't, we suggest one of the others.

## 2. Install or upgrade

**1. Open a window for typing commands,** on the computer HOPS runs on. The install needs administrator rights:

| System | Open | Administrator rights |
|--------|------|----------------------|
| **Linux** | A terminal, or connect with SSH | The `sudo` in the command asks for your password. Signed in as `root`? Leave out the word `sudo` |
| **macOS** | Press **Cmd+Space**, type `terminal` and press **Return** | The `sudo` in the command asks for your password. Your account has to be an administrator |
| **Windows** | Click **Start**, type `powershell`, click **Run as administrator**, then **Yes** | The window has to be opened this way |
| **Proxmox** | Sign in to the Proxmox web page as `root`, click your server's name on the left, then **Shell** | The window has them already |

**2. Type the command for your system.** When you type a password, nothing shows.

Linux or macOS:

```bash
curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash
```

Windows:

```powershell
irm https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.ps1 | iex
```

Proxmox, for a new HOPS (to upgrade one, see [Proxmox](DEPLOY-DETAILS.md#hops-in-a-container-you-already-have)):

```bash
curl -fsSLO https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-proxmox.sh
bash hops-proxmox.sh
```

**3. Read what it will do, then type `y` and press Enter.** Nothing is changed before that. On Proxmox, choose
**Install**, or type `y` if it asks `[y/N]`.

**4. Write down the address it shows at the end.** It looks like this:

```
http://192.168.1.10:8080
```

**Upgrading?** If you start your HOPS yourself in a window, leave it running, so that the command finds it. On
Windows, close the **Services** window, **Task Manager** and **Event Viewer** first, if any is open. Your old HOPS and a
copy of its data are kept, so you can [go back](DEPLOY-DETAILS.md#going-back).

**It stopped, or said something you didn't expect?** See [If something goes
wrong](DEPLOY-DETAILS.md#if-something-goes-wrong).

## 3. Open HOPS

1. On any computer on your network, type the whole address in a web browser, with `http://` and `:8080`.
2. Click the **gear** at the top right, and type the password `admin`.
3. Choose a password of your own.

**Upgrading?** Use the address and the password you always had. A notice at the top of Settings says what the upgrade
changed.

**It doesn't open?** See [The browser can't open HOPS](DEPLOY-DETAILS.md#the-browser-cant-open-hops).

**Next:** [fill your first dashboard](QUICKSTART.md).

## 4. Afterwards

HOPS starts with the computer and makes backups by itself. Now and then, [download a
backup](USER_GUIDE.md#keep-a-copy-somewhere-safe) and keep it on another computer.

| I want to | Go to |
|-----------|-------|
| Upgrade to a newer version | [Step 2](#2-install-or-upgrade): the same command |
| Stop, start or restart HOPS | [Running as a system service](DEPLOY-DETAILS.md#running-as-a-system-service) |
| Use another port | [Changing the port](USER_GUIDE.md#changing-the-port) |
| Open HOPS by a name, or with `https://` | [Reverse proxy](DEPLOY-DETAILS.md#reverse-proxy) |
| Go back to the version I had | [Going back](DEPLOY-DETAILS.md#going-back) |
| Get in when I forgot my password | [Forgotten password](DEPLOY-DETAILS.md#forgotten-password) |
| Remove HOPS | [Remove HOPS](DEPLOY-DETAILS.md#remove-hops) |
| Fix something that went wrong | [If something goes wrong](DEPLOY-DETAILS.md#if-something-goes-wrong) |
