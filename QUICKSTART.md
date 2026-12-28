# Zero to Dashboard Hero

Build your first working HOPS dashboard in about 15 minutes. By the end you
will have a start page with your own tiles, live green "it's up" dots, a
folder, one big tile, and the same page open on your phone.

**HOPS not installed yet?** Install it first: [Which computer will HOPS run
on?](DEPLOY.md#which-computer-will-hops-run-on) in the Installation & Deployment Guide has the steps for yours. Then
come back. This guide starts with HOPS running and open in your browser; [Open it
and sign in](DEPLOY.md#open-it-and-sign-in) says which address to type.

| Step | What you get | Minutes |
|---|---|---|
| [1](#step-1-sign-in-and-make-a-dashboard) | Signed in, with an empty dashboard called *My start page* | 2 |
| [2](#step-2-add-tiles-by-typing-an-address) | 2 tiles that named themselves and found their own icons | 2 |
| [3](#step-3-add-one-of-your-own) | A tile for your own router | 1 |
| [4](#step-4-turn-on-status-checks) | Status checks on every tile, in one go | 1 |
| [5](#step-5-make-one-tile-bigger) | One big tile for the service you use most | 1 |
| [6](#step-6-make-a-folder) | 2 tiles tidied into a folder | 2 |
| [7](#step-7-save-and-open-it-on-your-phone) | Saved, green dots showing, and the page on your phone | 3–4 |

Your first visit lands on the **Sample 3.2** dashboard, which shows off what HOPS
can do ([The Sample](USER_GUIDE.md#the-sample) says what is in it). You'll build a
real one beside it.

## Step 1: Sign in and make a dashboard

*About 2 minutes.* Anyone who can reach HOPS can view your dashboards, except
those marked **Admin only**; you sign in to change things.

1. Click the **gear** (Settings) at the top right. HOPS asks you to **Sign
   in**: type the password `admin`. (No gear there? The window is too narrow, or this
   is a phone. Use a tablet or computer, and make the window wider:
   [Layouts](USER_GUIDE.md#layouts) says how wide it must be.)
2. The first time, HOPS asks you to **Set a new password** straight away.
   Type `admin` as the current password, then your new one twice ([how long it
   can be](USER_GUIDE.md#password-and-sessions)), and click **Set password**. You
   land on **Settings › Dashboards**.
3. Click **New dashboard**. Type the **Name** `My start page`. The
   **Address** under it fills itself in (`/my-start-page`). Click
   **Create**.
4. Click *My start page* in the list to open it. It has one empty tab,
   called *Home*.
5. Click the **pencil** at the top right (*Enter edit mode*). A toolbar
   appears at the bottom of the screen, with **Add tile** on the left, and
   **Undo** and **Save** on the right.

## Step 2: Add tiles by typing an address

*About 2 minutes.* You type an address; HOPS visits it and fills in the
name and the icon for you.

1. Click **Add tile**. Leave **Tile type** as it is (*Link*).
2. In **Address**, type `youtube.com`, then press **Tab**. HOPS puts
   `https://` in front for you.
3. After a moment, **Name** says *YouTube*, the **Icon** shows the YouTube
   logo, and a line under the **Address** says what HOPS filled in. Click
   **Create**.

Do the same for `wikipedia.org`. The new tile goes on the end of the row.

- Some sites give themselves a long name (GitHub's is a whole sentence).
  The **Name** is only a suggestion: type over it before you click
  **Create**.
- Nothing is kept yet. Until you click **Save** in the toolbar (Step 7),
  you are changing a draft that nobody else sees.

## Step 3: Add one of your own

*About 1 minute.* Adding your own services works the same way, and this is
where HOPS earns its place.

1. Click **Add tile**. In **Address**, type your router's address: the one
   you'd type in a browser to reach its settings page, such as
   `http://192.168.1.1`. Press **Tab**.
2. If HOPS recognises the router, it fills in the name and icon. If it
   can't, the line under the **Address** says so, for example *Couldn't
   reach 192.168.1.1 — fill in the name and icon yourself*. That's fine:
   HOPS looks from the computer it runs on, and you can still add the tile.
3. If the **Name** is empty, type `Router`. Click **Create**.

Swap in any other service you run (a NAS, Plex, Home Assistant): the steps
are the same.

## Step 4: Turn on status checks

*About 1 minute.* A status check asks each tile's address every few minutes
whether it is up, and puts a small dot on the tile. Checks are off for a new
tile, so turn them on for all 3 at once:

1. Right-click an empty part of the tab (not a tile) and choose **Select
   everything on Home**. Every tile is ticked, and a row appears in the
   editing bar at the bottom, above its usual buttons, saying *3 ticked: 3 tiles*.
2. In that row, click **Status checks ▾**, then **On**. HOPS says *Status
   checks on for 3 tiles.*
3. Press **Escape** to clear the ticks.

That bar works on any tiles you tick; the [Guided tour](USER_GUIDE.md#guided-tour)
shows the rest of it.

## Step 5: Make one tile bigger

*About 1 minute.* There are no corners to drag: you choose one of the
[sizes](USER_GUIDE.md#sizes-and-the-grid).

1. Point at your *Router* tile (or whatever HOPS named it) and click its
   small **pencil** (*Edit Router*). Right-clicking it and choosing **Edit…** does the same.
2. Under **Icon**, move the **Size** slider all the way to **Large**.
3. Click **Save** in the dialog. The tile grows. Any tile it would
   cover moves down, below it.

## Step 6: Make a folder

*About 2 minutes.* Drag one tile onto another and hold it there: both
become a folder.

1. Press on the *YouTube* tile and drag it onto the middle of the
   *Wikipedia* tile. Keep the mouse button down.
2. Hold it there for half a second. The cue under the pointer changes from
   *Hold to make a folder* to *Make a folder*. Let go.
3. The folder's dialog opens with the name *New folder*. Type `Watch and
   read` and click **Save**.

The folder shows as one tile with its tiles' icons on it. Once you've
saved, click it to open it in place, and click its name to close it again.

Didn't work? If you let go too soon, the tile just moves. Click **Undo** in
the toolbar (or press Ctrl+Z) and try again, holding a little longer.

## Step 7: Save and open it on your phone

*About 3–4 minutes.*

1. Click **Save** in the toolbar. Then click the orange pencil at the top
   right (*Exit edit mode*; on a wide screen it says **Editing**) to leave
   edit mode. Your dashboard is now live for anyone who can reach HOPS.
2. Wait a little. Within a minute or two, a green dot with a tick
   appears on each tile that answers. Point at a dot to see more, for
   example *Online (84 ms)*. If your router's dot isn't green, point at it:
   it says why and what to check, for example *Offline: the site didn't answer, as
   nothing is listening at that address; check that the service is running, and the
   port in the tile's address*. A closed folder shows its tiles' dots very small: open it to see them full size.
3. Click the **gear**. On **Settings › Dashboards**, find *My start page*
   and click its **QR code** button (it says *Show QR code (scan with
   phone)* when you point at it).
4. Scan the code with your phone's camera and open the link. The same
   dashboard opens on your phone, with your tiles at their sizes in fewer
   columns.

The code holds the address you are using HOPS on right now. If you opened
HOPS as `localhost`, open it once by its computer's network address (for
example `http://192.168.1.10:8080`: [Open it and sign
in](DEPLOY.md#open-it-and-sign-in) says how to find yours) and show the QR code
from there, so your phone can reach it. If it still doesn't open, see [Can't reach
the web interface](DEPLOY-DETAILS.md#cant-reach-the-web-interface). A phone shows
your dashboards only: to change them, use a tablet or computer.

That's it: a live dashboard in about 15 minutes.

## Where next

**Following the README?** Its next step is
[Keep it running](README.md#4-keep-it-running) →

The **[Guided tour](USER_GUIDE.md#guided-tour)** in the User Guide picks up
from *My start page* and shows you the rest of HOPS, in short parts you can do in
any order.

Or jump straight to:

- make *My start page* the one HOPS opens first: [Managing dashboards](USER_GUIDE.md#managing-dashboards) (**To the top**);
- find services on your network for you: [Network Discovery](USER_GUIDE.md#network-discovery);
- add the page you're on from your browser's bookmarks bar: [Add to HOPS bookmark](USER_GUIDE.md#add-to-hops-bookmark);
- run scripts on your computers from a tile: [SSH script tiles](USER_GUIDE.md#ssh-script-tiles);
- open other addresses when you're out: [Home and away](USER_GUIDE.md#home-and-away);
- move from Homer, Dashy or Heimdall: [Import](USER_GUIDE.md#import);
- put HOPS on your phone's home screen: [Open HOPS like an app](USER_GUIDE.md#open-hops-like-an-app);
- everything else: the [User Guide](USER_GUIDE.md).
