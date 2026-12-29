# Security Policy

## Supported versions

| Version | Supported |
|---------|-----------|
| 3.x     | Yes: security fixes go into the latest 3.x release |
| < 3.0.0   | No. HOPS 2 gets no further fixes; please upgrade (see [Upgrading from 2.x](DEPLOY-DETAILS.md#upgrading-from-2x)) |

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

- **There is one admin, and no other account.** Changing anything needs the admin
  password. [Addresses and signing in](USER_GUIDE.md#addresses-and-signing-in) says
  what people can see and do without it.
- **Dashboards are public to anyone who can reach HOPS.** Whichever dashboard
  address you give someone, they can open the others too, except those marked [**Admin
  only**](USER_GUIDE.md#a-dashboards-own-settings). The HOPS server never sends
  an Admin only dashboard, its tiles, its name or its address, or its tiles'
  status, to anyone who isn't signed in. That is the only per-dashboard privacy. Don't
  put anything you consider private on any other dashboard. [Good practice for
  users](#good-practice-for-users) says how to limit who can reach HOPS.
- **Pictures aren't private.** A picture used only on an Admin only
  dashboard is sent to anyone who has its long address. Visitors are never
  given that address.
- **Visitors get less.** People who aren't signed in never see a tile's own status
  rules, or an address in a status check's reason: [Rules for one
  tile](USER_GUIDE.md#rules-for-one-tile) says what they do see.
- **A script tile can be opened to everyone.** New ones are for signed-in
  people only. [Making a tile](USER_GUIDE.md#making-a-tile) says what a visitor can see
  and do in each case.
- **HOPS's version and uptime are public.** Anyone who can reach HOPS can
  read its version, how long it has been running and whether its database
  works. The update and reachability checks use them.

What protects the admin side:

- **Password.** The first sign-in, with the password every new HOPS starts with,
  must set a new one before anything else. Passwords are stored only as bcrypt
  hashes. Changing the password signs out every other browser.
- **Session cookie.** Signing in sets an `HttpOnly` session cookie that page
  scripts can't read. It is marked `Secure` when you open HOPS over HTTPS
  through a reverse proxy that HOPS trusts (see [Reverse
  proxies](#reverse-proxies)). A sign-in lasts a long time, so that a home
  dashboard stays signed in; [Password and
  sessions](USER_GUIDE.md#password-and-sessions) says how to shorten it, and how to
  sign out a browser that isn't used. HOPS stores a session only as a SHA-256
  hash of the cookie's random token, so the database holds nothing a browser
  could sign in with.
- **Backups can't sign in to HOPS.** Every backup that HOPS makes, adds from a
  file, restores, or lets you download from its list leaves out the admin password
  (scrambled or not), the sign-ins, HOPS's own secret keys, which are made again on
  first use, and the one-time codes that pair a computer with HOPS. One
  that can't be cleaned of them fails and says so. [When HOPS makes
  one](USER_GUIDE.md#when-hops-makes-one) lists what is in a backup and what else isn't,
  and [Restoring a backup](USER_GUIDE.md#restoring-a-backup) says what a restore does
  about your password.
- **3 kinds of file can still hold the old password (scrambled) and sign-ins.** Keep
  them to yourself:
  - **The copy of a damaged database,** which HOPS keeps when you restore a backup or
    do a factory reset. It is on **Settings › Backups**: click **Delete** on its row when you
    no longer need it. [If the database is
    damaged](USER_GUIDE.md#if-the-database-is-damaged) says how HOPS warns you when a
    download of it holds them.
  - **A backup from an older HOPS that hasn't been cleaned.** An upgrade cleans the
    backups your older HOPS made. One that it can't clean stays in the `backups` folder of
    HOPS's data folder as it was, and [the upgrade's
    report](USER_GUIDE.md#upgrading-from-300-301-or-310) names it and says how to delete
    it. A file that **Settings › Backups** shows below *Files in the backups folder
    that aren't in the list above* may not be clean either. [Other files on the
    page](USER_GUIDE.md#other-files-on-the-page) says how to add it to the list,
    which cleans it, and how to delete the old file.
  - **The data from before an upgrade,** which the install command keeps so that you
    can go back. It is a folder beside [HOPS's data folder](DEPLOY.md#the-data-folder), with
    `.previous` at the end of its name, such as `/var/lib/hops.previous` on Linux.
    Leave it there: it is your way [back](DEPLOY.md#rolling-back-to-the-version-you-had),
    and the next upgrade replaces it. If the command moved your HOPS from another folder,
    it is that old folder, which stays until you delete it. With Docker, it is the copy you
    made yourself. Delete either of those once you are sure that you won't go back.

  HOPS never uses an old password when it restores a backup, and the sign-ins in a
  backup from a HOPS older than 3.2.0 don't work in this one, which has secret keys
  of its own.
- **Backups and exports do hold the passwords and keys in your tiles' addresses,** and
  they aren't encrypted. [Keep a copy somewhere
  safe](USER_GUIDE.md#keep-a-copy-somewhere-safe) says why, and to keep the file private.
- **An import drops the passwords and keys it recognises** in the addresses it
  brings in. [Import](USER_GUIDE.md#import) says which ones it can't, so that you can
  check those yourself.
- **CSRF protection.** Every change made while signed in (POST, PUT, PATCH,
  DELETE) must carry a token tied to the session, sent back in a header and
  compared in constant time (the double-submit cookie pattern). Another
  website can't make your browser change HOPS.
- **Sign-in limit.** Wrong passwords are limited for each network address. The
  limit is one of the [Global settings](USER_GUIDE.md#global-settings).
- **When HOPS can't start safely,** visitors see only that it isn't
  available. The reason is shown only after you sign in.
- **Logs.** In HOPS, only the admin can read the log. HOPS blanks the
  passwords and keys it recognises in it, but one in an unusual place can
  slip through, so read a log before you share it. If you [send it to a
  syslog server](USER_GUIDE.md#send-logs-to-a-syslog-server), choose TLS: UDP and
  TCP aren't encrypted.

What protects the browser:

- **Content Security Policy.** HOPS's pages run only HOPS's own scripts: no
  inline scripts except its own start-up script, allowed by its exact hash,
  and no `eval`. Pages can only fetch from HOPS itself: every icon, picture,
  font and script is HOPS's own. Other sites can't frame HOPS.
- **Uploaded files are sandboxed.** Uploaded icons and backgrounds,
  including SVG files, are served with a policy that stops them running
  scripts.
- **No offline copy of a dashboard that only you can see.** While you are signed in, a
  browser keeps no copy of the dashboards you open, so any copy it has holds only what
  a visitor sees. [When HOPS can't be reached](USER_GUIDE.md#when-hops-cant-be-reached)
  says when it keeps one.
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
  undamaged. HTTPS is what proves it came from GitHub. Neither proves that
  nobody changed the release itself.
- **HOPS's data folder.** It holds the database, with the scrambled admin
  password, HOPS's own secret keys and your tiles' addresses, so a copy of the
  whole folder needs more care than a backup. The install command closes the
  folder to the computer's other accounts. The folder of a HOPS you set up by
  hand can be open to them, and so can the old folder that the install command
  leaves behind when it moves an older HOPS: [The data
  folder](DEPLOY-DETAILS.md#the-data-folder) says how to close it.
- **Whoever runs the computer runs HOPS.** Anyone with administrator rights
  on HOPS's computer can [reset the admin
  password](DEPLOY.md#forgotten-password).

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
  internet. [Starting a scan](USER_GUIDE.md#starting-a-scan) says which networks count as
  yours.
- **Security certificates mostly aren't checked.** Status checks, Network
  Discovery's scans, the fill-in of a tile's Name and Icon, and pictures
  copied from an address don't check the other site's security certificate,
  for internet addresses too, because home services (Proxmox, UniFi, TrueNAS
  and the like) mostly have home-made ones. So HOPS can't tell whether the site
  that answers is the real one.
- **HOPS leaves a password or key out of the addresses it asks by itself.**
  Status checks, the check of all links for
  [dead ones](USER_GUIDE.md#dead-links), the question HOPS asks when a tile is
  set to open **Inside HOPS**, and the fill-in of a tile's Name and Icon
  ask for an address without its login part
  (`name:password@`) and without any setting after "?" that holds a key,
  token or password (such as `?apikey=` or `?X-Plex-Token=`). The tile keeps the
  address as you typed it, and your browser sends all of it when you click the tile.
  3 kinds of key are still sent as typed, because HOPS can't tell them from
  the rest of the address: a key written into the path (such as
  `/api/webhook/<key>`), a key under a setting name HOPS doesn't know, and,
  in status checks, a key typed as the name before `@` with no password.
  Keep those out of the addresses of tiles on the internet, or leave such a
  tile's status check off. A picture copied **From address** is asked for
  exactly as you typed it, as that address is the picture's own.
- **HOPS doesn't tell the next site where it came from.** When an address
  HOPS opens by itself (a status check, Name and Icon, Sites from a file,
  **Check now**) sends it on to another one, HOPS sends no Referer header, so
  a key typed into a tile's address isn't passed on that way.
- **Filling in a tile's Name and Icon asks the address you typed.** When you
  leave the tile dialog's **Address** field or press Enter in it, or use
  **Add to HOPS**, HOPS reads that page to suggest a name and an icon. It
  can do this for the HOPS machine itself too, and only for a signed-in
  admin, through the guard above.
- **HOPS can't log in to your other computers.** An SSH script tile works through
  a helper on the computer it runs on: see [The HOPS helper's security
  model](#the-hops-helpers-security-model).
- **Sites from a file reads addresses only.** [What HOPS does with
  it](USER_GUIDE.md#what-hops-does-with-it) says what it keeps of the file and of each
  address, and what it opens. The file you chose is the list of places
  to contact, on your home network or on the internet, all through the guard above.
- **An internet site in that file can't lead HOPS into your home.** HOPS doesn't
  follow its redirects, or fetch its icon, to the computer HOPS runs on, to a
  private address, or to any network that computer is connected to, including the
  public IPv6 addresses your internet provider gives it. It can't recognise
  your home's public IPv4 address (only the internet could tell it, and HOPS never
  asks), or a public IPv6 network of your home that its computer isn't connected
  to: a redirect there reaches whatever your router lets HOPS's computer reach
  there, such as the services you've opened to the internet or the router's own
  pages.
- **An internet site's security certificate is checked** in that same check, as
  your browser checks it: its page's, every redirect's and its icon's, both while
  checking and when you add the site. When one isn't valid, HOPS uses nothing
  from the page and says so. A site on your home network's certificate isn't
  checked, because home-made certificates are the norm there. [Sites from a
  file](USER_GUIDE.md#sites-from-a-file) says how it all works.
- **No telemetry.** HOPS never contacts its author on its own. By itself it
  contacts only what you set up: the tiles whose status check is on, and a
  syslog server if you added one. There is one exception: when old data
  arrives (an upgrade, a restore or an import), it tries to copy in each icon
  or background held at a web address on another site. [Pictures HOPS
  removed](USER_GUIDE.md#pictures-hops-removed) says when, and what happens to any
  it can't copy.
- **HOPS asks GitHub for its latest version only when an admin clicks Check
  now.** [Newer versions](USER_GUIDE.md#newer-versions) says what is sent. Anyone
  who can reach HOPS can read what the last check found, or why it failed, but
  reading it never makes HOPS ask GitHub.

Other protections: backup names from requests are checked strictly (no path
separators, no links), uploads have [size
limits](USER_GUIDE.md#global-settings), and the HTTP server has time limits
against slow clients.

## The HOPS helper's security model

An [SSH script tile](USER_GUIDE.md#ssh-script-tiles) runs a script on another
computer. The helper, a small program on that computer, is built so that HOPS can
only run the scripts in its HOPS actions folder:

- **HOPS stores no SSH keys or passwords,** can't log in anywhere, and has no web
  terminal, so a break-in to HOPS gives nobody a way to log in to your other
  computers.
- **Only the computer's owner puts scripts in the folder.** The folder is chosen
  on that computer, never from HOPS, and HOPS can't add a script or change one. So
  it can't make a tile run one of that computer's ordinary programs. The install
  puts a few harmless examples in a new folder; the rest is up to you.
- **Nothing on the computer listens on the network.** The helper connects out to
  HOPS, never the other way round.
- **Scripts run as the account that installed the helper,** with its ordinary
  rights. [Who the scripts run as](USER_GUIDE.md#who-the-scripts-run-as) has the one
  exception.

These are the limits, and the trade-offs that were looked at and kept on
purpose, so you know what you are trusting:

- **Whoever can sign in to HOPS can run any script in that folder,** by making a
  tile for it. So put only scripts there that you are happy for them to run. HOPS
  doesn't check what a script does.
- **Install and update lines, and on Windows the uninstall line too, run
  code from HOPS as administrator.** Run them only from a HOPS you trust.
  Over plain `http://` someone on the network could change what they run,
  and read the key that lets the computer connect. The helper's link to HOPS
  isn't encrypted then either. HOPS warns you about it, and [Plain
  http](USER_GUIDE.md#plain-http) says what to do instead. The checksum guards
  against a broken download, not against your HOPS. On Windows, the Yes/No
  question when you open PowerShell as administrator stops someone else
  installing as you, not a harmful program that already runs as you.
- **Scripts can read the helper's pairing.** They run as the helper's
  account. With the pairing a script could pose as this one computer to
  HOPS, but not as any other computer, and it can't move the computer
  without a pairing code. Removing the computer in HOPS ends its pairing (HOPS
  first has you change or delete the tiles that use it). Uninstalling the helper
  alone doesn't, so do both. Restoring a backup from before you removed it brings
  the pairing back.
- **Only people signed in can start or stop a script tile's run**, unless its
  admin opened it to everyone ([Making a tile](USER_GUIDE.md#making-a-tile) has the
  choice). A tile that doesn't say counts as signed-in only.
- **Stop and the time limit can leave something running.** They end the script and
  what it started, with 2 exceptions on Linux and macOS: see [Running a
  script](USER_GUIDE.md#running-a-script).
- **The helper's service has no extra sandboxing, on purpose.** Scripts may
  legitimately use `sudo`, and the service runs as your account, so sandboxing
  would protect nothing that account can't already reach.
- **On Linux and macOS, the helper won't run scripts that other users can
  change.** On Windows it doesn't check this before a run: at most, the install
  warns you. [Who the scripts run as](USER_GUIDE.md#who-the-scripts-run-as) says
  what is checked and what to do, and how many scripts can run at once.
- **Moving a computer to a new HOPS address needs two things:** a pairing
  code, and a proof that only that computer can make. A copy of HOPS's
  database doesn't contain the key for it.

## Reverse proxies

HOPS believes the `X-Forwarded-For`, `X-Real-IP` and `X-Forwarded-Proto` headers
only from a reverse proxy that you told it to trust. It uses them for its
limits per client (such as the sign-in limit) and for marking cookies `Secure`.
From anyone else it ignores those headers, so they can't be faked to get round the
sign-in limit. [Tell HOPS to trust the
proxy](DEPLOY-DETAILS.md#step-3-tell-hops-to-trust-the-proxy) says how.

HOPS also opens only by names it knows. A web page on the internet can point
its own name at HOPS's address on your home network (DNS rebinding) and then
use your browser to read what a signed-out visitor can, or to try passwords.
So HOPS turns away every visit whose name isn't one it knows, before anything
else runs. 2 pages answer to any name: the one HOPS shows while it updates,
and the one it shows when it can't start and can't read its list of names.
Neither shows a visitor anything of yours. HOPS always opens by an IP
address, whichever one it is, since such a page can only use a name. [Other names
for HOPS](USER_GUIDE.md#other-names-for-hops) lists the names it always knows, and
says how to add one.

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

- **Use HTTPS** through a [reverse proxy](DEPLOY-DETAILS.md#reverse-proxy) if HOPS is
  reachable from outside your home network, and tell HOPS to trust the proxy.
  HOPS does not handle TLS itself.
- **Limit who can reach HOPS** if it's only needed at home, or if your dashboards
  show anything you consider private: use firewall rules, a VPN, or a reverse
  proxy that asks for a sign-in of its own.
- **Choose a strong admin password.**
- **Keep HOPS updated** to the latest release: the [Installation & Deployment
  Guide](DEPLOY.md#2-install-or-upgrade) says how.
  Fixes ship through [GitHub
  Releases](https://github.com/weaversgrainthorpe/HOPS/releases).
- **Keep a copy of a backup on another computer:** [Keep a copy somewhere
  safe](USER_GUIDE.md#keep-a-copy-somewhere-safe) has the steps.
