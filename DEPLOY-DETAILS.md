# HOPS Installation & Deployment: the details

To install, open or upgrade HOPS, and for what to do when something goes wrong, follow the [Installation &
Deployment Guide](DEPLOY.md). This document is for Docker, and for the rare cases that most people never meet.
Find yours in the table, and read only that part.

| I want to... | Go to |
|--------------|-------|
| Run HOPS without installing it, or on a Linux without systemd | [Binary download](#binary-download) |
| Install or upgrade with Docker, or change its port or Network Discovery | [Docker](#docker) |
| Put the data in another folder, or close it to other people | [The data folder](#the-data-folder) |
| Change the service, or keep a Mac awake | [Running as a system service](#running-as-a-system-service) |
| Open HOPS by a name, with HTTPS, or from outside my home | [Reverse proxy](#reverse-proxy) |
| Upgrade on a Linux without systemd, or from HOPS 2 | [Upgrading](#upgrading) |
| Go back to the version I had | [Rolling back from 3.2.0 to 3.1.0](#rolling-back-from-320-to-310) |
| Put a backup back when HOPS doesn't open | [Put a backup back by hand](#put-a-backup-back-by-hand) |
| Move HOPS to another computer | [Move HOPS to another computer](#move-hops-to-another-computer) |
| Remove HOPS from a computer | [Remove HOPS](#remove-hops) |
| Read a line of HOPS's log | [Logs](#logs) |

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

Then open **http://localhost:8080** on that computer, and [sign in](DEPLOY.md#3-open-it).

**Do you want to keep it?** Leave it running, and type [the install
command](DEPLOY.md#step-2-type-the-command-for-your-system) for your system. HOPS then starts with the computer, with
the dashboards you made. **What else can the program do?** Type its name with `--help` after it. With `--version`,
it shows which version it is.

## Docker

All of Docker's lines are here: one set to install HOPS, and another to upgrade it. If you don't use Docker already, you
don't need it: see [Where HOPS runs](DEPLOY.md#where-hops-runs).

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

HOPS is then on port 8080 of that computer, and starts whenever Docker does. Go on to [3. Open it](DEPLOY.md#3-open-it).

Before you let HOPS look for the services on your network, read [Network Discovery on
Docker](#network-discovery-on-docker--important).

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
6. Open HOPS: **Upgrading** in [3. Open it](DEPLOY.md#3-open-it) says what to expect.

[Step 4](DEPLOY.md#step-4-wait-for-the-last-lines) in the guide says what comes with you. With the file from step 3 you
can [go back](#go-back-docker).

### When the Docker upgrade can't copy your data

This is for when step 3 of [Upgrade with Docker](#upgrade-with-docker) doesn't copy your data:

- **It lists nothing.** A copy with that name is there from an earlier try. Do step 3 again, with another name in place
  of `<old_version>`, such as `3.1.0-b`.
- **It says that there is no such container.** Yours has another name than `hops`: `docker compose ps -a` shows it below
  **NAME**. Do step 3 again, with that name in place of `hops` after `--volumes-from`. Do the same in every other line of
  this document that has `--volumes-from`.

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
such as `http://192.168.1.10:3000`.

### Network Discovery on Docker — important

[Running HOPS in Docker?](USER_GUIDE.md#running-hops-in-docker) in the User Guide says what a scan misses in Docker, and
why. To find that too, give HOPS the network of the computer itself. This is for Docker on Linux. With Docker Desktop, on
Windows or a Mac, it doesn't work well: [install HOPS](DEPLOY.md#2-install-or-upgrade) without Docker there instead.

1. See that no other program uses port 8080 on that computer. HOPS answers there, whatever port you had before.
2. In `docker-compose.yml`, take out HOPS's line `ports:` and the line under it. In their place, type
   `network_mode: host`, as far to the right as `ports:` was. Save the file.
3. In the folder of that file, type `docker compose up -d`.

If HOPS doesn't open, [its log](DEPLOY.md#logs) says why. To use another port after that, see [Customising the
port](#customising-the-port).

## The data folder

[The data folder](DEPLOY.md#the-data-folder) in the guide says where it is. In it are:

- `hops.db`: the database, with your dashboards, your settings, your password (scrambled) and HOPS's own secret keys.
  While HOPS runs, `hops.db-wal` and `hops.db-shm` are beside it, and belong to it;
- `pictures`: your icons and backgrounds;
- `backups`: the backups;
- `reports`: the reports of upgrades and restores;
- a few small files that HOPS keeps for its next start, and for a restore that waits for it.

**To use another folder,** stop HOPS, move the folder there if you want to keep what is in it, and start HOPS with
`--data` and its new place. That goes on the line you start HOPS with, or in the service if you wrote one yourself.
With Docker, the folder's place is in HOPS's line under `volumes:` in `docker-compose.yml`: change it there, and type
`docker compose up -d` in the folder of that file.

**Did the install command put your HOPS in?** The command has no option for another folder. On Windows and a Mac, HOPS then
always keeps its data in the folder the guide names. On Linux, the service can use another one if you [change the
service](#changing-the-service), and upgrades keep that change. This is not proven, but expected to work: the service needs
the new place after `--data`, a `ReadWritePaths=` line with that place, and a folder that belongs to the account `hops`
and isn't inside a home folder.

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
service](DEPLOY.md#running-as-a-system-service) in the guide has the lines to check, stop and start it.

### Linux

#### Changing the service

Each install writes `/etc/systemd/system/hops.service` again, so don't edit that file. Type `sudo systemctl edit hops`:
it opens a file for your own changes, which stays as it is. Save it, and [restart
HOPS](DEPLOY.md#running-as-a-system-service).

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
   - **[HOPS's port](USER_GUIDE.md#changing-the-port)** is the number at the end of the address you open HOPS by now.

### Step 2: Tell HOPS the name

Open HOPS by the new name. You see a page titled **HOPS didn't open**: [Other names for
HOPS](USER_GUIDE.md#other-names-for-hops) in the User Guide says how to add the name there.

**Is this HOPS new?** [Open it](DEPLOY.md#3-open-it) by its address first, and choose your own password.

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

**Do you use SSH script tiles?** [Adding a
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

Use HTTPS for anything people can reach from outside your home. Caddy sets it up by itself; nginx and Traefik need a
certificate set up. A browser can then also show your dashboards when HOPS can't be reached: see
[When HOPS can't be reached](USER_GUIDE.md#when-hops-cant-be-reached).

## Upgrading

The steps are in the guide: [2. Install or upgrade](DEPLOY.md#2-install-or-upgrade). This chapter is for the 2 cases
that differ, and for going back.

### Steps for Linux without systemd

Follow these only if the install command says that this computer doesn't use systemd. They are for a HOPS that you start
yourself. **Is it HOPS 2?** Read [Upgrading from 2.x](#upgrading-from-2x) first.

1. In HOPS, sign in and click **ⓘ** (About HOPS) in the top bar, or in its ☰ menu. Write down your version and your
   **Data folder**. (HOPS 2 doesn't show the folder: it is the one with the file `hops.db` in it.)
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
- **Tiles** keep their name, address, colour, size and open mode, and nearly always their icon: one that was a picture on
  a website is copied into HOPS, and one HOPS can't copy or doesn't have is replaced. A tile that opened in a pop-up opens
  in a new tab. A tile size HOPS doesn't recognise becomes *Medium*. [The upgrade's
  report](USER_GUIDE.md#upgrading-from-300-301-or-310) says which tiles.
- **Status checks:** ticked tiles are set to **On** and unticked tiles to **Off**, so exactly what HOPS 2 checked is still
  checked. The global setting carries over.
- **Settings** (port, log level, uploads and so on) carry over. Upload limits still at the old HOPS 2 defaults move to the
  ones in [Global settings](USER_GUIDE.md#global-settings); limits you had changed are kept, or brought to the nearest
  HOPS 3 allows. The upgrade's report lists each limit it moved, from what to what.
- **Settings with no HOPS 3 equivalent** (a light/dark mode, custom CSS, search shortcut or default dashboard you had
  changed) can't come across. The report names each one and what to do instead: the light/dark mode and colours are chosen
  in each browser, in **Theme settings** (the sun, moon or half-and-half button in the top bar), and your custom CSS is
  still in the safety backup. Importing a HOPS 2 file lists them too.
- **Bookmarks** to `/admin/discovery` still work: they open **Settings › Discovery**.

**On Linux, Windows or a Mac, and with Docker,** there is nothing special to do: follow [2. Install or
upgrade](DEPLOY.md#2-install-or-upgrade).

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

What you changed since the upgrade doesn't come back with you, and an export doesn't bring it either: 3.0.0, 3.0.1 and
3.1.0 can't import one from 3.2.0. **Restoring a backup isn't a way back:** 3.2.0 updates the backup *Before the upgrade
to 3.2.0* again when it restores it. **Have you deleted your old HOPS or its data?** Then stay on 3.2.0, which has your
dashboards, or [ask for help](https://github.com/weaversgrainthorpe/HOPS/issues). Only Docker has a [way without a
copy](#go-back-with-hopss-own-backup).

---

### Go back: Linux

The install command kept your old HOPS. First see where.

1. Get a terminal with full rights. On a computer, a virtual machine or a Raspberry Pi, open a terminal or connect to it
   with SSH, and type `sudo -i`. For a Proxmox container, [go into
   it](DEPLOY.md#hops-in-a-container-you-already-have) instead.
2. Show the install command's log, with the line in [Logs](DEPLOY.md#logs), and find the line near its end that begins
   with *Your HOPS*. **Is there none?** You may have typed the install command again since: look in the log of the time
   before, which that part of the guide names too.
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
*Your HOPS 3.1.0 is*. [Logs](DEPLOY.md#logs) in the guide has the line that shows it again. What you changed since the upgrade stays in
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
*Your HOPS 3.1.0 is*. [Logs](DEPLOY.md#logs) in the guide has the line that shows it again. What you changed since the upgrade stays in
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
- **Does a page of HOPS itself show you steps to put a backup back?** Those work too. With Docker, that page sends you
  here.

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
   Sign in and choose a password, [as on a new HOPS](DEPLOY.md#3-open-it). You need that one only for the next few
   minutes. A notice at the top says that HOPS started as a new HOPS and found your backups from before. That is as it
   should be: the next 2 steps are the ones it gives.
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

Bookmarks, and anything else that points at the old computer's address, need the new one. **If you use SSH script tiles,**
your other computers need it too: see *HOPS has a new address* in [Your computers](USER_GUIDE.md#your-computers).

### Copy the whole data folder

The install command makes this copy by itself when it upgrades HOPS (with Docker, you make it), and a backup that you
**Download** holds everything but your password and who is signed in. To have a full copy as well, [stop
HOPS](DEPLOY.md#running-as-a-system-service), copy [its data folder](DEPLOY.md#the-data-folder) to another place, and
start HOPS again. With Docker, steps 1 to 3 of [Upgrade with
Docker](#upgrade-with-docker) make the copy, and `docker compose start` starts HOPS again.

## Remove HOPS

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

## Logs

[Logs](DEPLOY.md#logs) in the guide has the lines that show HOPS's log, or follow it as HOPS writes it, and the ones for
the install command's log.

A line of HOPS's log looks like this. The times in it are in UTC, marked with a *Z*:

```
time=2026-11-25T04:20:57.123Z level=INFO msg="server starting" version="HOPS v3.2.0" addr=[::]:8080 data_dir=/var/lib/hops
```

When you [report a problem](https://github.com/weaversgrainthorpe/HOPS/issues), include the lines from around the time it
happened.
