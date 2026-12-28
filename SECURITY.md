# Security Policy

## Supported versions

| Version | Supported |
|---------|-----------|
| 3.x     | Yes: security fixes go into the latest 3.x release |
| < 3.0.0   | No. HOPS 2 gets no further fixes; please upgrade (see [Upgrading from 2.x](DEPLOY.md#upgrading-from-2x)) |

## Reporting a vulnerability

If you find a security vulnerability in HOPS, please report it privately.
**Do not open a public GitHub issue.**

Instead, please email: **security@weaversgrainthorpe.com**

Include as much of the following as you can:

- what the vulnerability is;
- steps to reproduce it;
- what an attacker could do with it;
- a suggested fix, if you have one.

You should get an acknowledgement within 48 hours. I'll work with you to
understand the issue and coordinate a fix before anything is made public.

## Scope

This policy covers the HOPS code in this repository: the program, with its
own install command (`hops install`), and the web interface; the download
scripts `install.sh` (Linux and Mac) and `install.ps1` (Windows);
`hops-proxmox.sh`; the Docker image; and the HOPS helper (in `helper/`)
with its install lines. The install command, the scripts and the helper's
install lines run as administrator. The policy does not cover third-party
dependencies, though reports about vulnerable dependencies are still
appreciated.

## The security model in brief

HOPS is a launcher for a home network. Its design assumes that:

- **There is one admin.** HOPS has a single admin account and no user
  accounts or roles, so signing in asks only for the admin password. Signing
  in is needed to change anything, and to run or stop an SSH script tile
  unless its admin chose **Anyone who can see this dashboard** (new script
  tiles start signed-in only).
- **Dashboards are public to anyone who can reach HOPS.** Anyone who can
  open HOPS can view *every* dashboard and its tiles, whichever dashboard
  address they were given, except dashboards marked **Admin only** (Edit
  dashboard › Settings). The HOPS server never sends an Admin only
  dashboard, its tiles, its name or its address, or its tiles' status, to
  anyone who isn't signed in. That is the only per-dashboard privacy. Don't
  put anything you consider private on any other dashboard, and if any of it
  is sensitive, put the whole of HOPS behind a restricted network, a VPN, or
  an authenticating reverse proxy.
- **Pictures aren't private.** A picture used only on an Admin only
  dashboard is sent to anyone who has its long address. Visitors are never
  given that address.
- **Visitors get less.** People who aren't signed in see a status check's
  reason only when it holds no address, never a tile's own status rules,
  and, for a signed-in-only script tile, no computer, script or output.
- **A script tile can be opened to everyone.** On one set to **Anyone who
  can see this dashboard**, a visitor can run the script, stop a run (one
  you started too), and see the computer's and the script's names.
- **HOPS's version and uptime are public.** Anyone who can reach HOPS can
  read its version, how long it has been running and whether its database
  works. The update and reachability checks use them.

What protects the admin side:

- **Password.** The first sign-in, with the password `admin`, must set a new
  password (8 to 72 characters, fewer if it has accents or emoji) before
  anything else. Passwords are stored only as bcrypt hashes. Changing the
  password signs out every other browser.
- **Session cookie.** Signing in sets an `HttpOnly` session cookie that page
  scripts can't read. It is marked `Secure` when you open HOPS over HTTPS
  through a reverse proxy listed in **Trusted proxy addresses** (see [Reverse
  proxies](#reverse-proxies)). How long a session lasts, and whether an idle
  one is signed out, are set under **Settings › Global settings › Sign-in &
  security**. By default a sign-in lasts a year and idle sign-out is off, so
  a home dashboard stays signed in. Shorten either there. HOPS stores a
  session only as a SHA-256 hash of the cookie's random token, so the
  database holds nothing a browser could sign in with.
- **Backups.** A backup holds your dashboards with their icons and
  backgrounds, your settings, the list of computers paired with the HOPS
  helper, and Discovery's detectors and latest scan or file check. It holds
  nothing that can sign in to HOPS: never the admin password, not even
  scrambled, a sign-in, or HOPS's own secret keys (they are made again on
  first use). Restoring one asks for a new password and signs everyone out.
  Every backup HOPS makes, downloads, adds from a file or restores leaves out
  the password, the sign-ins and those keys, and one that can't be cleaned of
  them fails and says so. 2 kinds of file can still hold them: the copy of a
  damaged database that HOPS keeps when you restore a backup or do a factory
  reset (HOPS warns you before you download one that it couldn't clean), and
  a backup made by an older HOPS that couldn't be cleaned at the upgrade (the
  upgrade's list of changes names it). Signing in to HOPS happens only
  through HOPS itself. A backup does keep your tiles' addresses as you typed
  them, with any password or key for another app in one (a `user:password@`
  part, or a part such as `?apikey=`), so a restore puts your tiles back
  exactly; it isn't encrypted, so keep a downloaded backup somewhere private.
  An import is different: it drops the passwords and keys it recognises in
  the addresses it brings in (a `user:password@` part, or a part such as
  `?apikey=`), and its result names the tiles and pictures this happened to
  (up to 8 of each, then how many more). It doesn't recognise a key in the
  middle of an address, and doesn't look in the text of notes, so check those
  yourself. Upgrading to 3.2.0 signs everyone out once and renews those keys,
  so sign-ins kept in backups made by older versions can't be used.
- **CSRF protection.** Every change made while signed in (POST, PUT, PATCH,
  DELETE) must carry a token tied to the session, sent back in a header and
  compared in constant time (the double-submit cookie pattern). Another
  website can't make your browser change HOPS.
- **Sign-in limit.** Failed sign-ins are limited per address (20 a minute
  by default, **Failed sign-ins allowed per minute**).
- **When HOPS can't start safely,** visitors see only that it isn't
  available. The reason is shown only after you sign in.
- **Logs.** In HOPS, only the admin can read the log. HOPS blanks the
  passwords and keys it recognises in it, but one in an unusual place can
  slip through, so read a log before you share it. If you send it to a
  syslog server (**Settings › Global settings › Send logs to a syslog
  server**), choose **TLS (TCP with TLS)**: **UDP** and **TCP** aren't
  encrypted.

What protects the browser:

- **Content Security Policy.** HOPS's pages run only HOPS's own scripts: no
  inline scripts except its own start-up script, allowed by its exact hash,
  and no `eval`. Pages can only fetch from HOPS itself: every icon, picture,
  font and script is HOPS's own. Other sites can't frame HOPS.
- **Uploaded files are sandboxed.** Uploaded icons and backgrounds,
  including SVG files, are served with a policy that stops them running
  scripts.
- **No offline copy for a signed-in browser.** A browser signed in to HOPS
  keeps no offline copy of your dashboards. It drops one it had when you
  open that dashboard, and the rest when you sign out. Visitors' browsers
  keep theirs, but only when HOPS is opened with `https://` or on
  `localhost`.
- **A tile opened inside HOPS shows the other site in a frame.** That site
  runs its own scripts there, but can't read or change the HOPS page around
  it.
- Other headers: `X-Content-Type-Options: nosniff`, `X-Frame-Options`,
  `Referrer-Policy: same-origin` (your dashboard addresses don't leak to the
  services you open), and a `Permissions-Policy` that turns off camera,
  microphone, location and similar features.

What protects the computer HOPS runs on:

- **Few rights for HOPS itself.** The install command needs administrator
  rights to set HOPS up. On Linux, HOPS itself then runs as its own
  account, `hops`, which nobody can sign in with and which can change only
  HOPS's data folder. On Windows and a Mac, too, it runs as an account of its
  own that nobody can sign in with: `NT SERVICE\HOPSServer` on Windows,
  `_hops` on a Mac. In Docker, HOPS doesn't run as root. The Proxmox
  script puts HOPS in an unprivileged container with no root password.
- **The download check finds damage, not tampering.** `install.sh`, and
  `install.ps1` on Windows, compare the program they download with the list
  of checksums from the same release. That proves the program arrived
  undamaged, not that nobody changed the release itself.
- **HOPS's data folder.** It holds the database, with the scrambled admin
  password, HOPS's own secret keys and your tiles' addresses. The
  install command, on Linux, Windows and a Mac, closes the folder to the
  computer's other accounts; if it moved an older HOPS, that one's data
  folder stays where it was, as open as it was. When you set HOPS up by hand on Linux or a Mac, HOPS normally
  makes the folder and the database so that the other accounts on that
  computer can read them. If other people have accounts there, close the
  folder. **Change `<data_folder>`** to HOPS's data folder: sign in, and
  **About HOPS** (the ⓘ in the top bar, or in its ☰ menu) shows it.

  ```bash
  sudo chmod 700 "<data_folder>"
  ```

- **Whoever runs the computer runs HOPS.** Anyone with administrator rights
  on HOPS's computer can reset the admin password with `hops
  reset-password`.

What protects the network HOPS sits on:

- **SSRF guard on outbound connections.** Status checks, Network Discovery,
  favicon fetches and the other connections HOPS makes to addresses you give
  it all go through one guard. Your LAN and the HOPS machine itself are
  allowed (that's what a homelab dashboard is for). What is refused:
  link-local addresses (including the `169.254.169.254` cloud metadata
  address) and other known metadata addresses, multicast, and addresses no
  computer can have (those that start with 0, and those from 240.0.0.0 up),
  whatever way they are written. The guard checks the address actually
  connected to, on every redirect, so a DNS name can't be switched to a
  blocked address after the check. Discovery also asks "who is there?" on
  your own network with 2 standard messages (mDNS and SSDP). Those go to
  fixed local addresses, not through the guard.
- **Network scans stay at home.** Discovery refuses to scan addresses on the
  internet, unless they are on a network HOPS's own computer is connected to.
- **Security certificates mostly aren't checked.** Status checks, Network
  Discovery's scans, the fill-in of a tile's Name and Icon, and pictures
  copied from an address don't check the other site's security certificate,
  for internet addresses too, because home services mostly have home-made
  ones. So HOPS can't tell whether the site that answers is the real one.
- **Status checks send a tile's address exactly as you typed it,** so a
  password or key in the address is sent with it. **Check all links now**
  (**Settings › Dashboards › Dead links**) does the same for every tile with
  a link, and so does setting a tile to open **Inside HOPS**. Keep passwords
  and keys out of the addresses of tiles on the internet, or leave their
  status check off and don't use those 2.
- **HOPS doesn't tell the next site where it came from.** When an address
  HOPS opens by itself (a status check, Name and Icon, Sites from a file,
  **Check now**) sends it on to another one, HOPS sends no Referer header, so
  a key typed into a tile's address isn't passed on that way.
- **Filling in a tile's Name and Icon asks the address you typed.** When you
  leave the tile dialog's **Address** field or press Enter in it, or use
  **Add to HOPS**, HOPS reads that page to suggest a name and an icon. It
  leaves out a `user:password@` part, but sends the rest of the address, a
  part such as `?apikey=` included. It can do this for the HOPS machine
  itself too, and only for a signed-in admin, through the guard above.
- **SSH script tiles and the HOPS helper.** HOPS stores no SSH keys or
  passwords and can't log in anywhere. It can only ask a paired helper to run
  a script that the computer's owner put in its HOPS actions folder and that
  a tile names; the folder is chosen on that computer, never from HOPS. The
  helper connects out to HOPS, so nothing on the computer listens on the
  network, and scripts run as the account that installed it, not elevated (as
  root only if you install it from a root sign-in on Linux or macOS and add
  `--as-root`). The limits: whoever controls HOPS can run the scripts its
  tiles name, and only people signed in can run or stop a script tile, unless
  its admin chose **Anyone who can see this dashboard** in the tile's **Who
  can run it** (new tiles start signed-in only). On plain `http://` the
  install line and the helper's link aren't encrypted. See [Why it works this
  way](USER_GUIDE.md#why-it-works-this-way) and [The HOPS helper's security
  model](#the-hops-helpers-security-model).
- **Sites from a file reads addresses only.** In **Settings › Discovery ›
  Sites from a file**, HOPS keeps only the addresses it finds, never the
  file, and drops any user name, password or `?…` part of an address. It
  checks the addresses in the file, on your home network or on the internet:
  the file you chose is the list of places to contact. Any it doesn't check,
  such as `localhost`, are listed with the reason. It opens each page to read
  its name and fetches its icon, which it saves only when you click **Add**:
  at most 1,000 addresses from one file, all through the guard above. An
  internet site never leads HOPS to the computer HOPS runs on, to a private
  address of your home network (such as 192.168.1.20), or to any network that
  computer is connected to, including the public IPv6 addresses your internet
  provider gives it: HOPS doesn't follow its redirects there, or fetch its
  icon from there, while checking or when you click **Add**. HOPS can't
  recognise your home's public IPv4 address (only the internet could tell it,
  and HOPS never asks), or a public IPv6 network of your home that its
  computer isn't connected to: a redirect there goes through your router like
  any internet address, and reaches whatever your router lets HOPS's computer
  reach there, such as the services you've opened to the internet or the
  router's own pages. An internet site's security certificate is checked, as
  your browser checks it: its page's, every redirect's and its icon's, while
  checking and when you click **Add**. When one isn't valid, the site is
  listed by its address with nothing used from its page (no name, no icon),
  and its row says so. A site on your home network's certificate isn't
  checked, because home-made certificates are the norm there. The results are
  kept like a scan's, until the next scan or check, or **Clear**. See [Sites
  from a file](USER_GUIDE.md#sites-from-a-file).
- **No telemetry.** HOPS never contacts its author on its own. By itself it
  contacts only what you set up: the tiles whose status check is on, and a
  syslog server if you added one. There is one exception: when old data
  arrives (the first start after an upgrade or a restore, or an import), it
  tries once to copy in each icon or background held at a web address on
  another site (and once more at the next start only if that try's result
  couldn't be saved), and removes and lists any it can't. It never tries
  again by itself. See
  [TENETS.md](TENETS.md#10-no-telemetry-fully-offline-capable).
- **HOPS asks GitHub for its latest version only when an admin presses
  Check now.** In About HOPS, **Check now** (signed in, once a minute) asks
  `api.github.com` for the number of HOPS's latest full release, so About
  HOPS can say whether a newer one is out. HOPS never does this by itself:
  no timer, no check at start-up, nothing for a visitor. The request says
  only that it comes from HOPS, and which version (`HOPS/<version>`);
  nothing about you, your dashboards or your network. GitHub sees the
  server's IP address. It goes through the same outbound guard as other
  connections. The last answer, or why the last try failed, is readable
  without signing in, but a read never makes HOPS ask GitHub.

Other protections: backup names from requests are checked strictly (no path
separators, no links), uploads have size limits (**Settings › Global
settings › Uploads**), and the HTTP server has time limits against slow
clients.

## The HOPS helper's security model

The helper is built so HOPS can only run the scripts in a paired computer's
HOPS actions folder. The install puts 4 harmless examples in a new one; the
rest is up to you. These are the trade-offs that were looked at and kept on
purpose, so you know what you are trusting.

- **Install and update lines, and on Windows the uninstall line too, run
  code from HOPS as administrator.** Run them only from a HOPS you trust.
  Over plain `http://` someone on the network could change what they run,
  and read the key that lets the computer connect, so **Settings › HOPS
  helpers** warns you about it. The checksum guards against a broken
  download, not against your HOPS.
- **Scripts can read the helper's pairing.** They run as the helper's
  account. With the pairing a script could pose as this one computer to
  HOPS, but not as any other computer, and it can't move the computer
  without a pairing code. Removing the computer in HOPS ends its pairing;
  uninstalling the helper alone doesn't, so do both.
- **Only people signed in can start or stop a script tile's run**, unless its
  admin chose **Anyone who can see this dashboard** (new tiles start
  signed-in only; a tile that doesn't say counts as signed-in only). Turn
  **Show what the script prints** off to keep the output from visitors who
  aren't signed in.
- **Stop and the time limit end the script and what it started,** with 2
  exceptions on Linux and macOS. Something the script started as another
  user (with `sudo`, say) may keep running; HOPS then says so. So may
  something made to break away from the script, and HOPS can't tell. On
  Linux, stopping the helper's service still ends both.
- **The helper's service has no extra sandboxing, on purpose.** Scripts may
  legitimately use `sudo`, and the service runs as your account (as root
  only if you installed it with `--as-root`), so sandboxing would protect
  nothing that account can't already reach.
- **On Linux and macOS, the helper won't run scripts that other users can
  change.** If the actions folder, or a script file in it, can be changed
  by other users, it is refused. Windows checks the folder only at the
  install, which warns you if other accounts can change it but doesn't
  refuse. On every system, the helper runs at most 16 scripts at once.
- **Moving a computer to a new HOPS address needs two things:** a pairing
  code, and a proof that only that computer can make. A copy of HOPS's
  database doesn't contain the key for it.

## Reverse proxies

If you run HOPS behind a reverse proxy, add the proxy's address under
**Settings › Global settings › Sign-in & security › Trusted proxy addresses**
(for example `192.168.1.5/32`) and restart HOPS. Only then does HOPS believe
the `X-Forwarded-For`, `X-Real-IP` and `X-Forwarded-Proto` headers, for its
limits per client (such as the sign-in limit) and for marking cookies
`Secure`. Left empty (the default), HOPS ignores those headers, so they can't
be faked to get round the sign-in limit. See [Reverse
proxy](DEPLOY.md#reverse-proxy).

HOPS also opens only by names it knows. A web page on the internet can point
its own name at HOPS's address on your home network (DNS rebinding) and then
use your browser to read what a signed-out visitor can, or to try passwords.
So HOPS turns away every visit whose name isn't one it knows, before anything
else runs. 2 pages answer to any name: the one HOPS shows while it updates,
and the one it shows when it can't start and can't read its list of names.
Neither shows a visitor anything of yours. HOPS always opens by an IP
address, whichever one it is (such a page can only use a name), and it always
knows `localhost`, its computer's name, and the name in **Address computers
use for HOPS**. Add a proxy's name, or any other name you open HOPS by, under
**Settings › Global settings › Sign-in & security › Other names for HOPS**.
See [The name you open HOPS by](DEPLOY.md#the-name-you-open-hops-by).

The page HOPS shows for a name it doesn't know can add that name after you
sign in there, for setups with no address you can open. It adds only the
name the page was opened by, never one sent with the form; it uses HOPS's
own sign-in and its limit on wrong passwords, counted together with HOPS's
sign-in box; and it never works while HOPS still has no password of its
own, so a page from another website can't use the password every new
install starts with. A web page that points its name at HOPS can at most
read that page, which can show HOPS's addresses on your network, and guess
passwords no faster than that limit allows.

## Security testing

HOPS is reviewed regularly for the common classes of web-application
vulnerability (authentication and sessions, injection, XSS, SSRF, path
traversal, CSRF, rate limiting), with static source review and with probing
of a throwaway local copy. The automated tests also check the security
headers, the CSRF and sign-in boundaries, and upload limits.

This is a self-performed review, **not an independent third-party audit**.
It reduces risk; it does not guarantee there are no vulnerabilities.
Reports of anything it missed are very welcome; see
[Reporting a vulnerability](#reporting-a-vulnerability).

## Good practice for users

- **Use HTTPS** through a reverse proxy (Caddy, nginx, Traefik) if HOPS is
  reachable from outside your home network. HOPS does not handle TLS
  itself.
- **Limit who can reach HOPS** if it's only needed at home.
- **Choose a strong admin password.**
- **Keep HOPS updated** to the latest release.
- **Keep off-site copies of your backups** (Settings › Backups ›
  Download). HOPS backs up automatically, but only on the same machine.
