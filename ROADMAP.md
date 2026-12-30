# HOPS Roadmap

A wishlist of what might come next. **Nothing here is promised, and
nothing has a date.** HOPS is maintained in spare time, and anything could
get bumped by a real-world bug or a change of mind. One item, *HOPS in
your language*, names the version it is planned for: that says what the
version is meant to bring, not when it comes out, and it can change too.

Items are grouped by rough size, not by importance. A small item near
the top might matter more to you than a sprawling one near the bottom.
What has already shipped is in the [CHANGELOG](CHANGELOG.md).

> Found a bug, or have an idea? [Ways to
> Contribute](CONTRIBUTING.md#ways-to-contribute) says how to send it.
> [SECURITY.md](SECURITY.md#reporting-a-vulnerability) says how to report
> a security problem.

---

## What HOPS is (and isn't)

HOPS is a fast, good-looking **launcher**: a menu of links that get you to
your tools' own web pages quickly ([Is HOPS for
you?](README.md#1-is-hops-for-you) says more). Ideas are judged against that. See
[Not planned](#not-planned-and-why) at the bottom for things that would
turn HOPS into something else.

---

## Small things: could happen soon

A few days of work each. Quality-of-life improvements that don't change
what HOPS is.

- **Automatic Home/Away.** Pick Home or Away from the address you used
  to reach HOPS (your home IP vs a remote name), with the manual toggle
  still there to override it.

## Medium things: would take a couple of weeks

Bigger, but each one is self-contained.

- **Scheduled and off-site backups.** HOPS already [backs itself
  up](USER_GUIDE.md#backups), and lets you download the backups. This would
  add a schedule, and an automatic off-site copy (S3-compatible, SFTP), so a dead SD
  card doesn't take everything with it.
- **A second sign-in factor** (authenticator app), with recovery codes.
  The admin sign-in is the highest-value target, and this is the
  standard next step.
- **Custom CSS.** Paste your own styles in Settings, with a one-click
  reset for the "I broke it" moment. It would have to work within
  HOPS's browser security policy.
- **HOPS in your language** (planned for 3.3.0). Choose a language in
  Settings, and HOPS's own buttons, menus and messages change. Your
  dashboards, tabs, folders and tiles keep the names you gave them.

## Stretch things: much bigger jobs

These would each stretch what HOPS is. They're worth thinking about,
but not something to plan around.

- **Apps per computer.** The HOPS helper, which runs the scripts of
  [remote script tiles](USER_GUIDE.md#remote-script-tiles), could also
  report which apps a computer has, so a tile for "Obsidian" only appears
  on the computers that have it.

---

## Not planned (and why)

These come up often. They're deliberately left out to keep HOPS simple,
fast and safe.

- **User accounts and roles.** HOPS has one admin and no user accounts:
  [Addresses and signing in](USER_GUIDE.md#addresses-and-signing-in) says who
  can see what. If you need per-person access control, a different product
  will serve you better.
- **Live-data widgets and app integrations** (download queues, disk
  space, weather, Plex activity). Each one is a moving target to
  maintain, and HOPS is a launcher, not a dashboard of statistics.
  Homepage and Homarr do this well.
- **Monitoring graphs and status history.** Uptime Kuma and friends do
  this properly. HOPS shows whether a tile is up now, and the dead-link
  report covers "it's been down for days".
- **Embedding tools inside HOPS** (a web SSH terminal, for example).
  These need stored credentials and heavy dependencies, which goes
  against HOPS's small, safe footprint.
