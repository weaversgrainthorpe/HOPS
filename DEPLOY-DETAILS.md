# HOPS Installation & Deployment: the details

Most people never need this document. To install, open or upgrade HOPS, follow the short [Installation &
Deployment Guide](DEPLOY.md). This one is for the rare cases behind it. Find yours in the table, and read only
that part.

| I want to... | Go to |
|--------------|-------|
| Know what to do when an install or an upgrade stopped | [If something goes wrong](#if-something-goes-wrong) |
| Upgrade an old HOPS that doesn't start any more | [Your old HOPS doesn't start any more](#your-old-hops-doesnt-start-any-more) |
| Give the install command an option | [Options](#options), or [on Windows](#options-on-windows) or [on a Mac](#options-on-a-mac) |
| Choose the settings of a new Proxmox container | [Proxmox container](#proxmox-container-hops-proxmoxsh) |
| Run HOPS without installing it | [Binary download](#binary-download) |
| Change the port or Network Discovery in Docker | [Docker](#docker) |
| Put the data in another folder, or close it to other people | [The data folder](#the-data-folder) |
| Change the service, or keep a Mac awake | [Running as a system service](#running-as-a-system-service) |
| Open HOPS by a name, or with HTTPS | [Reverse proxy](#reverse-proxy) |
| Upgrade on a Linux without systemd, or from HOPS 2 | [Upgrading](#upgrading) |
| Go back to the version I had | [Rolling back from 3.2.0 to 3.1.0](#rolling-back-from-320-to-310) |
| Put a backup back when HOPS doesn't open | [Put a backup back by hand](#put-a-backup-back-by-hand) |
| Move HOPS to another computer | [Move HOPS to another computer](#move-hops-to-another-computer) |
| Take HOPS off a computer | [Uninstalling](#uninstalling) |
| Fix something that isn't working | [Troubleshooting](#troubleshooting) |

## Installing: the details

### If something goes wrong

This is for an install or an upgrade that stopped, or whose window is closed.

**Type the install command again:** the one for [Linux](DEPLOY.md#upgrade-on-linux), [a Proxmox
container](DEPLOY.md#hops-in-a-container-you-already-have), [Windows](DEPLOY.md#upgrade-on-windows) or [a
Mac](DEPLOY.md#upgrade-on-a-mac). It says that it is still running, or that HOPS is installed, or it shows what it
found and asks again. Nothing changes until you answer `y`.

**Do you start your old HOPS yourself?** Then the command finds it only while it runs:

- **The computer went off or restarted before the end.** On Windows, start your old HOPS, then type the command
  again. On Linux or a Mac, type the line that the command showed below *The work begins* instead: it says which
  data folder is yours.
- **The command put your old HOPS back.** Start it yourself: the command shows the line to type.

What the command showed is also in a file: see [Logs](#logs).

### Your old HOPS doesn't start any more

The install command can still upgrade it, if you say where its data is: the folder with the file `hops.db` in it.
[The data folder](DEPLOY.md#the-data-folder) says where that normally is. If you started HOPS yourself, it is
normally the folder `data` beside the program.

**On Linux or a Mac, change `<data_folder>`** to that folder, such as `/home/sam/hops/data`, and keep the quotes:

```bash
curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash -s -- --from '<data_folder>'
```

**On Windows, change `<data_folder>`** to that folder, such as `C:\hops\data`, and keep the quotes. Type this in
PowerShell opened as administrator: click **Start**, type `powershell`, click **Run as administrator** on the
right, then click **Yes**:

```powershell
& ([scriptblock]::Create((irm https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.ps1))) --from '<data_folder>'
```

### Options of the install command

Most people need none. The [short guide](DEPLOY.md#options) shows where they go in the command.

#### Options

This shows them all, and does nothing else:

```bash
curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash -s -- --help
```

The one people use most is `--host <address>`: HOPS then answers on that address of the computer only, or on every
address with `0.0.0.0`. Without it, an upgrade keeps the one that your old HOPS was started with, and otherwise
**Settings** in HOPS decides.

#### Options on Windows

They do the same as on [Linux](#options). They go at the end of a [longer form of the
command](DEPLOY.md#options-on-windows), in place of `-Host <address>` there:

| Option | What it does |
|--------|--------------|
| `-Host <address>` | HOPS answers on that address of the computer only, or on every address with `0.0.0.0` |
| `-Help` | Shows all the options, and does nothing else |

#### Options on a Mac

They are the same as on [Linux](#options), and go in the same place: after `bash -s --`. The line there that shows them
all works in **Terminal** too.

### Proxmox container (hops-proxmox.sh)

[A new container with HOPS in it](DEPLOY.md#a-new-container-with-hops-in-it) has the steps. If you change nothing,
the container is called `hops`, and has 1 processor core, 256 MB of memory, a 2 GB disk and an address from your
router. To see what each setting is, and change nothing, type `bash hops-proxmox.sh --help` in the Proxmox server's
**Shell**, once step 2 there has downloaded the file.

### Binary download

This is for trying HOPS without installing it, or for a Linux that the install command says doesn't use systemd. HOPS
is 1 file, and runs in a window until you close that window.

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

Then open **http://localhost:8080** on that computer, and [sign in](DEPLOY.md#open-it-and-sign-in).

**Do you want to keep it?** Leave it running, and type the install command for [Linux](DEPLOY.md#upgrade-on-linux),
[Windows](DEPLOY.md#upgrade-on-windows) or [a Mac](DEPLOY.md#upgrade-on-a-mac). HOPS then starts with the computer,
with the dashboards you made. **What else can the program do?** Type its name with `--help` after it. With `--version`,
it shows which version it is.

## Docker

### Customising the port

This is for when another program has port 8080. Change the port in `docker-compose.yml`, not in HOPS's Settings.

**Change `<port>`** to the port you want to open HOPS on, such as `3000`, and leave `8080` as it is:

```yaml
ports:
  - "<port>:8080"
```

Save the file, and type `docker compose up -d` in its folder.

### Network Discovery on Docker — important

In Docker, a scan finds most home-lab services, but not smart TVs, speakers and other devices that announce
themselves on your network. [Running HOPS in Docker?](USER_GUIDE.md#running-hops-in-docker) says why. To find those too,
give HOPS the network of the computer itself. This is for Docker on Linux. With Docker Desktop, on Windows or a Mac, it
doesn't work well: [install HOPS](DEPLOY.md#which-computer-will-hops-run-on) without Docker there instead.

1. See that no other program uses port 8080 on that computer. HOPS answers there, whatever port you had before.
2. In `docker-compose.yml`, take out HOPS's line `ports:` and the line under it. In their place, type
   `network_mode: host`, as far to the right as `ports:` was. Save the file.
3. In the folder of that file, type `docker compose up -d`.

If HOPS doesn't open, `docker compose logs hops` says why. To use another port after that, change it [in
HOPS](USER_GUIDE.md#changing-the-port).

### Steps for Docker

[Upgrade with Docker](DEPLOY.md#upgrade-with-docker) has the steps. This is for when its step 3 doesn't copy your
data:

- **It lists nothing.** A copy with that name is there from an earlier try. Do step 3 again, with another name in place
  of `<old_version>`, such as `3.1.0-b`.
- **It says that there is no such container.** Yours has another name than `hops`: `docker compose ps -a` shows it below
  **NAME**. Do step 3 again, with that name in place of `hops` after `--volumes-from`. Do the same in every other line of
  this document that has `--volumes-from`.

## The data folder

[The data folder](DEPLOY.md#the-data-folder) in the short guide says where it is. In it are the database with your
dashboards and settings (`hops.db`), your icons and backgrounds (`pictures`), the backups, and the reports of upgrades
and restores.

**To use another folder,** stop HOPS, move the folder there if you want to keep what is in it, and start HOPS with
`--data` and its new place. That goes on the line you start HOPS with, or in the service if you wrote one yourself.

- **Keep it on a disk of that computer.** On a network share, HOPS can be slow and pause while it saves. A notice in
  Settings says so.
- **On Windows, don't end the folder with a backslash:** `--data "C:\HOPS Data"`, and not `--data "C:\HOPS Data\"`. A
  `?` or `#` in its name is fine.
- **Windows hides `C:\ProgramData`.** To open a folder in it, type its name in the address bar of any folder window.

**Do other people have accounts on that computer?** The install command closes HOPS's folder to them. The folder of a
HOPS that you set up by hand, or that the command moved, can be open to them. To close it on Linux or a Mac, **change
`<data_folder>`** to that folder, such as `/home/sam/hops/data`, and type `sudo chmod 700 "<data_folder>"`.

## Running as a system service

The install command makes the service, and there is nothing in it that you have to change. [Running as a system
service](DEPLOY.md#running-as-a-system-service) in the short guide has the lines to check, stop and start it.

### Linux

#### Changing the service

Each install writes `/etc/systemd/system/hops.service` again, so don't edit that file. Type `sudo systemctl edit hops`:
it opens a file for your own changes, which stays as it is. Save it, and type `sudo systemctl restart hops`.

**Do you write a service of your own?** Start HOPS in it with `--data` and a folder, and add `Restart=on-failure`, so
that HOPS is started again if it ever fails.

### A sleeping Mac

A sleeping Mac can't show HOPS. On an iMac, Mac mini or Mac Studio, open **System Settings › Energy Saver** and turn on
**Prevent automatic sleeping when the display is off**. On a MacBook, open **System Settings › Battery › Options** and
turn on the setting there that prevents automatic sleeping when the display is off. It works while the MacBook is
plugged in and open.

## Reverse proxy

You need this chapter if you want to open HOPS by a name such as `hops.example.lan`, with HTTPS, or from outside your
home. If you open it by its address, such as `http://192.168.1.10:8080`, you don't.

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
     HOPS runs on.
   - **HOPS's port** is 8080, unless you changed it.

### Step 2: Tell HOPS the name

Open HOPS by the new name. You see a page titled **HOPS didn't open**, because HOPS only opens by names it knows. [Other
names for HOPS](USER_GUIDE.md#other-names-for-hops) in the User Guide says how to add the name there. You do this once.

**Is this HOPS new?** [Open it and sign in](DEPLOY.md#open-it-and-sign-in) by its address first, and choose your own
password. Until then, that page can't add a name.

### Step 3: Tell HOPS to trust the proxy

HOPS then knows who is really connecting, and that you use HTTPS. Until you do this, it treats everyone who comes
through the proxy as one person, so one of them typing a wrong password too often blocks the others for a minute.

1. Go to **Settings › Global settings › Sign-in & security › Trusted proxy addresses**, type the proxy's address and
   click **Add**:
   - **On the same computer as HOPS:** `127.0.0.1/32`. If the proxy or HOPS runs in Docker there, `172.16.0.0/12`: the
     addresses Docker normally gives out.
   - **On another computer:** the address of that computer, such as `192.168.1.5/32`, with Docker or without.
2. Click **Save** beside it.
3. Click **Restart HOPS** near the top of the page, and then **Restart HOPS** in the question.

**Want HOPS to answer only through the proxy?** You can, if both are on the same computer and the proxy doesn't run in
a Docker container: see [Listen on](USER_GUIDE.md#listen-on). **Do you use SSH script tiles?** [Adding a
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

### HTTPS

Use HTTPS for anything people can reach from outside your home. The proxy provides it: Caddy does by itself, and nginx
and Traefik need a certificate set up. A browser can then also show your dashboards when HOPS can't be reached: see
[When HOPS can't be reached](USER_GUIDE.md#when-hops-cant-be-reached).

## Upgrading

The steps are in the short guide, in the part for [your computer](DEPLOY.md#which-computer-will-hops-run-on).

### What you'll see

1. **Sign in and open Settings.** If the upgrade changed anything of yours, a notice at the top says so: see [how to read
   its report](USER_GUIDE.md#upgrading-from-300-301-or-310). The [Changelog](CHANGELOG.md) says what is different.
2. **Keep the copies of your old HOPS for a while.** They are your way back. The install command says at its end where
   they are, and what you can delete. With Docker, and on Linux without systemd, you made them yourself: delete them once
   you are happy with the new version.

### Steps for Linux without systemd

Follow these only if the install command says that this computer doesn't use systemd. They are for a HOPS that you start
yourself. **Is it HOPS 2?** Read [Upgrading from 2.x](#upgrading-from-2x) first.

1. In HOPS, sign in and click **ⓘ** (About HOPS) in the top bar, or in its ☰ menu. Write down your version and your
   **Data folder**. (HOPS 2 doesn't show the folder: it is the one with the file `hops.db` in it.)
2. Open a terminal, signed in as the user you start HOPS with, and download the new version. The last line shows its
   version. **If you see an error, stop here:** your HOPS hasn't changed.

   **Change `<chip>`** to `amd64` for an Intel or AMD computer, or `arm64` for a Raspberry Pi or another ARM one:

   ```bash
   cd ~
   curl -fL -o hops-new https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/hops-linux-<chip>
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

HOPS 3 moves your HOPS 2 dashboards and settings over by itself. [Upgrading from HOPS
2](USER_GUIDE.md#upgrading-from-hops-2) says what becomes of them. If that fails, nothing is changed, and HOPS 2 still
opens your data.

**On Linux, Windows or a Mac, and with Docker,** there is nothing special to do: follow the part for [your
computer](DEPLOY.md#which-computer-will-hops-run-on).

**On Linux without systemd,** look at the line you start HOPS with before you follow [the
steps](#steps-for-linux-without-systemd):

- **It has no `--data`?** Add it, with the folder that has your `hops.db` in it. HOPS 3 looks in another place than
  HOPS 2 did.
- **It has `--frontend` and a folder?** Take both out. HOPS 3 doesn't start with them.

---

### Rolling back from 3.2.0 to 3.1.0

3.1.0 can't open data that 3.2.0 has updated, so you put your old data back as well as the old program. Follow the part
for your computer: [Linux, a Proxmox container included](#go-back-linux), [Linux without
systemd](#go-back-linux-without-systemd), [Docker](#go-back-docker), [Windows](#go-back-windows) or [a
Mac](#go-back-mac).

What you changed since the upgrade doesn't come back with you. **Restoring a backup isn't a way back:** 3.2.0 updates
the backup *Before the upgrade to 3.2.0* again when it restores it. **Have you deleted your old HOPS or its data?** Then
stay on 3.2.0, which has your dashboards, or [ask for help](https://github.com/weaversgrainthorpe/HOPS/issues). Only
Docker has a [way without a copy](#go-back-with-hopss-own-backup).

---

### Go back: Linux

The install command kept your old HOPS. First see where.

1. Get a terminal with full rights. On a computer, a virtual machine or a Raspberry Pi, open a terminal or connect to it
   with SSH, and type `sudo -i`. For a Proxmox container, [go into
   it](DEPLOY.md#hops-in-a-container-you-already-have) instead.
2. Type `cat /var/log/hops-install.log`, and find the line near the end that begins with *Your HOPS*. **Is there none?**
   You may have typed the install command again since: type `cat /var/log/hops-install.log.1`.
3. Follow only the part that fits:
   - *Your HOPS 3.1.0 is kept in /opt/hops/previous*: [Go back: Linux, upgraded where it
     was](#go-back-linux-upgraded-where-it-was).
   - *Your HOPS 3.1.0 is off now*: [Go back: Linux, moved](#go-back-linux-moved).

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

These steps replace everything HOPS has now with the copy that you made when you upgraded. **Did you make none?** Follow
[Go back with HOPS's own backup](#go-back-with-hopss-own-backup).

1. In a terminal, go to the folder with HOPS's `docker-compose.yml`, where the copy is too. Steps 1 and 2 of [Upgrade
   with Docker](DEPLOY.md#upgrade-with-docker) say how.
2. Stop HOPS and put the old data back.

   **Change `<old_version>`** to what you put there when you upgraded, such as `3.1.0`:

   ```bash
   docker compose stop
   docker run --rm --volumes-from hops -v "${PWD}:/backup" alpine sh -c "tar tzf /backup/hops-<old_version>.tar.gz ./hops.db && find /app/data -mindepth 1 -delete && tar xzf /backup/hops-<old_version>.tar.gz -C /app/data"
   ```

   It should answer `./hops.db`. **If it says anything else, don't go on.** If it says `not found in archive` or `No such
   file`, nothing was changed: start HOPS again with `docker compose start`.
3. In `docker-compose.yml`, change HOPS's `image:` line to `image: ghcr.io/weaversgrainthorpe/hops:3.1.0`, and save it.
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
5. In `docker-compose.yml`, change HOPS's `image:` line to `image: ghcr.io/weaversgrainthorpe/hops:3.1.0`, and save it.
6. Type `docker compose up -d`, which starts HOPS, and sign in with that user name and password.

---

### Rolling back from 3.x to 2.2.1

**Did you upgrade straight from HOPS 2 to 3.2.0?** Follow the same steps as [for 3.1.0](#rolling-back-from-320-to-310),
and read 2.2.1 wherever they say 3.1.0. With Docker, put back the `image:` line you had before.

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
- **Did an upgrade fail, or do you want an older version of HOPS?** Then this isn't the way: see [Rolling
  back](#rolling-back-from-320-to-310).
- **Does a page of HOPS itself show you steps to put a backup back?** Those work too, but not with Docker.

1. **Stop HOPS.** [Running as a system service](DEPLOY.md#running-as-a-system-service) has the line for your computer. If
   you start HOPS yourself, press **Ctrl+C** in its window (**Control+C** on a Mac).
2. **Move its database out of [the data folder](DEPLOY.md#the-data-folder).** Leave everything else there: your backups
   and pictures are in it. Do only the one for your computer. If it says that the folder is there already, you have done
   this before: use another name in place of the one that ends in `before`, each time.

   **Linux, or a Proxmox container.** In a container, [go into it](DEPLOY.md#hops-in-a-container-you-already-have) first,
   and leave out the word `sudo`:

   ```bash
   sudo mkdir /var/lib/hops-before &&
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

   **A HOPS that you start yourself:** make a folder `before` beside its folder `data`. Move `hops.db` there, and
   `hops.db-wal` and `hops.db-shm` if they are in `data` too.
3. **Start HOPS,** and open it by its address and port 8080, such as `http://192.168.1.10:8080`, even if yours had
   another port. (With Docker, or if another program has port 8080, use the port you had.) It shows the Sample dashboard.
   Click the **gear**, sign in with the password `admin`, and choose a password. You need that one only for the next few
   minutes.
4. **Get the backup you want.** Go to **Settings › Backups**. Your old backups are at the bottom, below *Files in the
   backups folder that aren't in the list above*. Their names have the date and time they were made, in UTC. On the row of
   the one you want, click the down arrow (**Download**). Then click **Add a backup from a file** at the top, and choose
   the file you downloaded. HOPS says that it holds no pictures. That is fine: your icons and backgrounds are still in
   HOPS's folder. If HOPS says that it can't use the file, take an older one.
5. **Restore it.** Click the circular arrow (**Restore**) on its row in the list, and type a new password twice. This is
   the one you keep. Click **Restore**. HOPS restarts by itself. Sign in with that password: your dashboards, settings,
   icons and backgrounds are back.

**A yellow notice says *HOPS found … in your saved data*?** If you added icons or backgrounds of your own, you can see it
between steps 3 and 5. It is about those pictures, which the new HOPS doesn't use yet, and it goes with the restore.

**Did your HOPS have another port, or another choice for Listen on?** The restore leaves both as the new HOPS has them.
Set them again: see [Changing the port](USER_GUIDE.md#changing-the-port) and [Listen on](USER_GUIDE.md#listen-on).

**Tidy up once you are happy.** The other old backups stay at the bottom of **Settings › Backups**, and HOPS never deletes
those by itself. Add the ones you want to keep as in step 4, and delete the rest with the bin (**Delete**). Then delete
what you moved in step 2:

| HOPS runs on | Delete it with |
|--------------|----------------|
| Linux, or a Proxmox container (without `sudo`) | `sudo rm -r /var/lib/hops-before` |
| Windows, in PowerShell opened as administrator | `Remove-Item -LiteralPath 'C:\ProgramData\HOPS.before' -Recurse -Force` |
| A Mac, in Terminal | `sudo rm -r "/Library/Application Support/HOPS/data.before"` |
| Docker | `docker run --rm --volumes-from hops alpine rm -r /app/data/before` |
| A program you start yourself | Delete the folder `before` |

### Move HOPS to another computer

1. On the old computer, [make a backup and download it](USER_GUIDE.md#keep-a-copy-somewhere-safe).
2. [Install HOPS](DEPLOY.md#which-computer-will-hops-run-on) on the new one, sign in, and choose a password.
3. On the new one, [add that backup from its file](USER_GUIDE.md#add-a-backup-from-a-file), and [restore
   it](USER_GUIDE.md#restoring-a-backup).
4. Check your dashboards, then [take HOPS off](#uninstalling) the old computer.

Bookmarks, and anything else that points at the old computer's address, need the new one. **If you use SSH script tiles,**
your other computers need it too: see *HOPS has a new address* in [Your computers](USER_GUIDE.md#your-computers).

### Copy the whole data folder

An upgrade makes this copy by itself, and a backup that you **Download** holds everything but your password and who is
signed in. To have a full copy as well, [stop HOPS](DEPLOY.md#running-as-a-system-service), copy [its data
folder](DEPLOY.md#the-data-folder) to another place, and start HOPS again. With Docker, steps 1 to 3 of [Upgrade with
Docker](DEPLOY.md#upgrade-with-docker) make the copy, and `docker compose start` starts HOPS again.

## Uninstalling

Follow only the part for your computer. It deletes your dashboards too.

- **Do you want to keep them?** [Make a backup and download it](USER_GUIDE.md#keep-a-copy-somewhere-safe) first.
- **Do your SSH script tiles run scripts on other computers?** [Uninstall the
  helper](USER_GUIDE.md#uninstall-the-helper) on each of them first, while HOPS still runs.
- **Did the install command move your HOPS from another folder?** That old HOPS is still there. Delete its program, its
  data folder and the file of its service too. On Windows and a Mac, a folder `HOPS-old-data` can be left beside HOPS's
  own: it is old data that you moved there for the install command, and can go as well.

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

This deletes the container and everything in it. In the Proxmox server's **Shell**, **change `<container_number>`** to
its number, such as `105`, and type `pct stop <container_number>`, then `pct destroy <container_number> --purge`.

### Uninstall: Docker

In the folder with HOPS's `docker-compose.yml`, type `docker compose down -v`. It deletes the container and your data. To
keep the data, leave out `-v`.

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

Open **Terminal**: press **Cmd+Space**, type `terminal` and press **Return**. Type these lines, one by one. They stop HOPS,
and delete its service, the program with your data, the logs, and the account that HOPS ran as. If it asks for a password,
type your Mac's; nothing shows as you type it. If the first one says *No such process*, HOPS is off already: go on. The last
one shows what it deleted:

```bash
sudo launchctl bootout system/lan.hops.server
sudo rm /Library/LaunchDaemons/lan.hops.server.plist
sudo rm -rf "/Library/Application Support/HOPS"
sudo rm -rf /Library/Logs/HOPS
sudo dscl . -delete /Users/_hops
sudo dseditgroup -o delete _hops
```

### Uninstall: a program you start yourself

Stop HOPS, and delete the program and its folder `data`. Copies that you made when you upgraded are beside them, with a
version in their names.

## Troubleshooting

| What you see | Go to |
|--------------|-------|
| The browser can't connect | [Can't reach the web interface](#cant-reach-the-web-interface) |
| **HOPS didn't open** | [Other names for HOPS](USER_GUIDE.md#other-names-for-hops) in the User Guide |
| **HOPS isn't available right now** | [HOPS isn't available right now](#hops-isnt-available-right-now) |
| **HOPS is updating** | Wait: HOPS opens by itself. It can take several minutes on a small computer |
| HOPS stops as soon as it starts | [HOPS won't start](#hops-wont-start) |
| HOPS opens, but not with your dashboards | [HOPS starts but my dashboards are missing](#hops-starts-but-my-dashboards-are-missing) |
| It doesn't take your password | [Forgotten password](DEPLOY.md#forgotten-password) in the short guide |
| Something else | HOPS's [log](DEPLOY.md#logs) usually says why |

### Can't reach the web interface

1. **Is HOPS running?** [Running as a system service](DEPLOY.md#running-as-a-system-service) has the line that checks it
   on each computer, and what it shows. If you start HOPS yourself, its window is open. If it isn't running, see [HOPS
   won't start](#hops-wont-start).
2. **On the computer HOPS runs on, open `http://localhost:8080`.** If you use another port, type that. With Docker, it is
   the first number on the line under `ports:` in `docker-compose.yml`.
   - **It opens there?** Then the firewall of that computer is keeping the others out: see the part for it below. Or
     [Listen on](USER_GUIDE.md#listen-on) is **This computer only**.
   - **It doesn't open there either?** HOPS may be on another port. In its [log](DEPLOY.md#logs), find the newest line with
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

In a terminal, type the line for your Linux. **Change `<port>`** in it to HOPS's port, normally `8080`:

- **Ubuntu or Debian, with UFW:** `sudo ufw allow <port>`
- **Fedora, Rocky Linux or AlmaLinux, with firewalld:**
  `sudo firewall-cmd --permanent --add-port=<port>/tcp && sudo firewall-cmd --reload`

### HOPS won't start

Read the last lines of [its log](DEPLOY.md#logs): they say why it stopped.

- **Another program has HOPS's port.** Stop that program, or give it another port. Then start HOPS.
- **`flag provided but not defined`.** The line that starts HOPS has an option that HOPS doesn't know: take it out. If it
  is `--frontend`, see [Upgrading from 2.x](#upgrading-from-2x).
- **It can't use its database.** Check that the disk isn't full, and that the user HOPS runs as may write in [its data
  folder](DEPLOY.md#the-data-folder). Then start HOPS again. If that doesn't help, [put a backup back by
  hand](#put-a-backup-back-by-hand).
- **On a Mac,** check that **hops** is on in **System Settings › General › Login Items**. Turned off there, HOPS can't
  start.

### HOPS starts but my dashboards are missing

- **Did you install HOPS with the install command?** Type that command again. It changes nothing before you answer, and
  shows what to type to bring your old dashboards in.
- **Do you start HOPS yourself?** It is probably using another data folder: click **ⓘ** (About HOPS) in the top bar to see
  which. Start HOPS with `--data` and the folder that has your data.

### HOPS isn't available right now

HOPS shows this page when it can't open your dashboards safely, for example after an upgrade that failed. Your data is
still there: HOPS deleted nothing.

1. **Sign in on that page,** with the password you had. On a phone it may have no **Sign in**: use a computer or a tablet.
   HOPS then says what happened and what to do. Visitors never see that.
2. **Is there no way to sign in?** Then look in [HOPS's log](DEPLOY.md#logs) for the line with *refusing to start*: it says
   why, and what to do.
3. **Does it say to start the HOPS you had before?** [Rolling back](#rolling-back-from-320-to-310) has the steps. With
   Docker, it is enough to put your old version back on the `image:` line of `docker-compose.yml`, such as
   `image: ghcr.io/weaversgrainthorpe/hops:3.1.0`, and to type `docker compose up -d`.
4. **Was it no upgrade, and don't its steps help?** [Put a backup back by hand](#put-a-backup-back-by-hand).

### Forgotten password

[Forgotten password](DEPLOY.md#forgotten-password) in the short guide has the line to type.

- **Which data folder is yours?** If a browser is still signed in, click **ⓘ** (About HOPS) in the top bar, or in its ☰
  menu: it shows the folder. If not, the install command named the folder of your old HOPS at its end: see [Logs](#logs).
- **It shows a user name too?** Then the data is as an older version left it, such as after going back to 3.1.0. That
  version asks for the user name as well as the password.

### Logs

[Logs](DEPLOY.md#logs) in the short guide has the line that shows HOPS's log. These follow it as HOPS writes it, until you
press **Ctrl+C** (**Control+C** on a Mac), or show what the install command said:

| HOPS runs on | Follow HOPS's log | Show the install command's log |
|--------------|-------------------|--------------------------------|
| Linux, in a terminal. In a Proxmox container, leave out the word `sudo` | `sudo journalctl -u hops -f` | `sudo cat /var/log/hops-install.log` |
| Windows, in PowerShell opened as administrator (click **Start**, type `powershell`, click **Run as administrator** on the right, then click **Yes**) | `Get-Content -LiteralPath 'C:\ProgramData\HOPS logs\hops.log' -Encoding UTF8 -Tail 50 -Wait` | `Get-Content -LiteralPath 'C:\ProgramData\HOPS logs\install.log' -Encoding UTF8` |
| A Mac, in Terminal (press **Cmd+Space**, type `terminal` and press **Return**) | `sudo tail -n 50 -f /Library/Logs/HOPS/hops.log` | `sudo cat /Library/Logs/HOPS/install.log` |
| Docker, in the folder with HOPS's `docker-compose.yml` | `docker compose logs -f hops` | There is none |

The install command's log is of the last time you typed it. The time before is in a file with `.1` at the end of its
name. **If you start HOPS yourself,** its log is in the window it runs in.

A line of HOPS's log looks like this. The times in it are in UTC, marked with a *Z*:

```
time=2026-11-25T04:20:57.123Z level=INFO msg="server starting" version="HOPS v3.2.0" addr=[::]:8080 data_dir=/var/lib/hops
```

When you [report a problem](https://github.com/weaversgrainthorpe/HOPS/issues), include the lines from around the time it
happened.
