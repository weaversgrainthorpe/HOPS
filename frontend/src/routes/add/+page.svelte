<script lang="ts">
  import { isWholeDashboard } from '#lib/types/layout.ts';
  import { formatCount } from '#lib/utils/formatCount.ts';
  import { forgetTemporaryFolderViews } from '#lib/stores/folderView.ts';
  import DestinationTree, { type TreeRow } from '#lib/components/editor/DestinationTree.svelte';
  import { linkUrlProblem } from '#lib/utils/tileUrl.ts';
  import CopyButton from '#lib/components/shared/CopyButton.svelte';
  import { endSentence, errorReason, errorReasonInline, errorReasonShort, mayBeDone, MAYBE_ADDED, isSignedOut } from '#lib/utils/errors.ts';
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  import PanelClose from '#lib/components/shared/PanelClose.svelte';
  import LoadError from '#lib/components/shared/LoadError.svelte';
  // "Add to HOPS" (/add): where the bookmarklet lands. The query parameters only PREFILL this form
  // (as plain text, checked: addToHops.parseAddParams); nothing is created until a signed-in user
  // clicks Add. The tile is placed by the tile dialog's own rules (withNewTile). Where it goes:
  // - the target has an edit session or parked draft in this tab: INTO THE DRAFT (an undoable edit,
  //   saved with the rest), then back to the editor;
  // - the target is being edited in another tab WITH unsaved changes: the checked tile is handed to
  //   that tab (editPresence), which adds it to its draft and acknowledges (3 s); no ACK is a visible
  //   failure with Copy / Try again, and the idempotency id means a retry never adds twice;
  // - otherwise the normal dashboard save (PUT /api/dashboards/{id}, CSRF + revision check), after
  //   asking the other tabs once more; a CLEAN edit elsewhere is then told the new revision.
  // Which of these happens is asked on load and shown at the top before the form is filled in.
  // The default target is the dashboard you came from (resolveAddDefault). Cancel goes back where
  // you came from inside HOPS; opened by the bookmark in a new tab, it closes it (or says to).
  import { onMount, tick, untrack } from 'svelte';
  import { page } from '$app/state';
  import { goto, afterNavigate } from '$app/navigation';
  import LoginDialog from '#lib/components/LoginDialog.svelte';
  import NeedsBiggerScreen from '#lib/components/NeedsBiggerScreen.svelte';
  import { phoneScreen, editTooNarrow } from '#lib/stores/phoneScreen.ts';
  import SessionCheckNotice from '#lib/components/SessionCheckNotice.svelte';
  import { isAuthenticated, authChecked, sessionUnsettled, mustChangePassword } from '#lib/stores/auth.ts';
  import {
    config, configError, configLoading, layoutStale, sortedDashboards, findLayoutDashboard, layoutDoc,
    applySavedLayout, loadConfig, layoutFormProblem, showSaveWarning, dashboardHref,
    needsWholeConfig, noteWholeConfigNeeded, ensureFullConfig
  } from '#lib/stores/config.ts';
  import OtherDashboardsStatus from '#lib/components/OtherDashboardsStatus.svelte';
  import { saveDashboard, lookupAddress, addFoundIcon, foundIconFailed, noClearAnswer, outcomeUnknown, ConflictError } from '#lib/utils/api.ts';
  import type { PictureEntry } from '#lib/generated/wire.ts';
  import TileIconField from '#lib/components/admin/TileIconField.svelte';
  import { NO_ICON, drawnIcon } from '#lib/icons/iconPointer.ts';
  import { iconUrlSummary, setIconSummary } from '#lib/icons/iconManage.ts';
  import { settleAddLookup, addLookupFailedMessage, lookupTarget, shouldLookUp, type LookupFields } from '#lib/utils/addressLookup.ts';
  import { blankTile, tileProblem, withNewTile } from '#lib/editor/editorActions.ts';
  import { refusalWords } from '#lib/editor/treeOps.ts';
  import { newItemWords, showNewOnArrival, showSafely } from '#lib/editor/showCopies.ts';
  import { showTabRequest } from '#lib/editor/editorUi.ts';
  import { session, parkedDraft, begin, apply, addPictureEntry } from '#lib/stores/editSession.ts';
  import { editMode } from '#lib/stores/editMode.ts';
  import { toast } from '#lib/stores/toast.ts';
  import { named } from '#lib/utils/untitled.ts';
  import { watchPresence, chooseRoute, newId, type Presence, type PresenceWatch, type AddRoute } from '#lib/utils/editPresence.ts';
  import {
    parseAddParams, foldersOf, treePlace, readLastTarget, writeLastTarget, readLastViewed, resolveAddDefault,
    cleanName, URL_MAX
  } from '#lib/utils/addToHops.ts';
  import type { TreeDashboard, TileItem } from '#lib/types/layout.ts';

  const params = parseAddParams(page.url.searchParams);
  let name = $state(params.name);
  let url = $state(params.url);
  // The icon pointer (iconPointer.ts), chosen with the tile dialog's icon field (TileIconField): '' = none chosen
  // (the default icon; undefined too), "none" = No icon, a set icon's name or a built-in app icon's key.
  let icon = $state<string | undefined>(undefined);
  // The page's own icon the lookup offers (a data: address, beside the empty pointer): saved as one of your icons
  // (Settings › Icons, Discovered) at Add, once the checks have passed; the tile then holds the answer's pointer and
  // the answer's entry goes with it (the draft's icons, as sent). The bookmark's icon is never linked to.
  let found = $state('');
  const foundOffered = $derived(found !== '' && !(icon ?? '').trim());
  let iconEntry = $state<PictureEntry | undefined>(undefined);
  let iconBgColor = $state<string | undefined>(undefined);
  const last = readLastTarget();
  const lastViewed = readLastViewed();

  // Where /add was reached from inside HOPS (an in-app navigation), to go back to; null when it was
  // loaded fresh (the bookmark's new tab).
  let cameFrom = $state<string | null>(null);
  afterNavigate(({ from }) => {
    if (from?.url && from.url.pathname !== '/add') cameFrom = from.url.pathname + from.url.search + from.url.hash;
  });

  // Whole dashboards only: the page loads the whole config before it offers any (an index entry has no tabs).
  const list = $derived(sortedDashboards($config?.dashboards).filter(isWholeDashboard));
  // The dashboard with an edit session (or a parked draft) in this tab: adds there go into the draft.
  const editingDraft = $derived<TreeDashboard | null>($session?.draft ?? $parkedDraft?.draft ?? null);
  const editingId = $derived($session?.dashboardId ?? $parkedDraft?.dashboardId ?? null);
  let dashboardId = $state('');
  let tabId = $state('');
  let folderId = $state('');
  const stored = $derived(list.find((d) => d.id === dashboardId));
  const intoDraft = $derived(!!stored && dashboardId === editingId);
  // Into a draft, its tabs and folders are the draft's (it may have new ones).
  const dash = $derived(intoDraft && editingDraft ? editingDraft : stored);
  const tabs = $derived(dash?.tabs ?? []);
  const folders = $derived(dash && tabId ? foldersOf(dash, tabId) : []);
  // THE destination chooser (DestinationTree): the dashboards, each with its tabs and folders,
  // the edited dashboard as its draft. It opens on the remembered place once that is known.
  const treeDashboards = $derived(list.map((d) => (d.id === editingId && editingDraft ? editingDraft : d)));
  let treeReady = $state(false);
  let treeOpen = $state<{ expanded: string[]; chosen: string }>({ expanded: [], chosen: '' });
  let treeChosen = $state('');
  let treeSelected = $state<TreeRow | undefined>(undefined);
  let treeGone = $state(false);
  /** Why Add can't go ahead yet: nothing chosen in the tree, or the chosen place has gone. Shown under it. */
  let whereError = $state('');
  // Only tabs and folders are destinations.
  function annotateTree(r: TreeRow) {
    if (r.kind === 'dashboard') r.selectable = false;
  }
  $effect(() => {
    const row = treeSelected;
    if (!row || !row.tabId) return;
    whereError = '';
    dashboardId = row.dashboardId;
    tabId = row.tabId;
    folderId = row.folderId ?? '';
  });

  // Default: the dashboard you came from (resolveAddDefault: open edit, last viewed, last added to).
  let defaulted = false;
  $effect(() => {
    if (defaulted || !list.length) return;
    defaulted = true;
    const d = untrack(() => resolveAddDefault({ ids: list.map((x) => x.id), editingId, lastViewed, lastTarget: last }));
    if (!d) return;
    dashboardId = d.dashboardId;
    tabId = d.tabId ?? '';
    folderId = d.folderId ?? '';
  });
  // The tree opens once the default is known (it reads where to open only when it is first drawn).
  // With no remembered place it opens with nothing chosen.
  $effect(() => {
    if (treeReady || !list.length) return;
    if (dash && tabs.length && !tabId) return; // the dashboard's tab is still being picked (one with no tabs has none to pick)
    treeOpen = dash && tabId ? treePlace(dash, tabId, folderId || undefined) : { expanded: [], chosen: '' };
    treeChosen = treeOpen.chosen;
    treeReady = true;
  });
  // A dashboard picked (or a remembered tab gone): its remembered tab, else its first.
  $effect(() => {
    if (dash && !tabs.some((t) => t.id === tabId)) {
      const known = [lastViewed, last].find((m) => m?.dashboardId === dash.id && tabs.some((t) => t.id === m.tabId));
      tabId = known?.tabId ?? tabs[0]?.id ?? '';
      folderId = known === last && last?.tabId === tabId && last?.folderId ? last.folderId : '';
    }
  });
  $effect(() => {
    if (folderId && !folders.some((f) => f.id === folderId)) folderId = '';
  });

  // Narrower than 720 px the panel takes the form's place (below). What was typed is page state, so it is
  // kept for this page and comes back when the window widens (Task 117); the tree is drawn afresh then, so it
  // opens on the place chosen so far, not the one it first opened on.
  $effect(() => {
    if (!$editTooNarrow) return;
    untrack(() => {
      if (!treeReady || !dash || !tabId) return;
      treeOpen = treePlace(dash, tabId, folderId || undefined);
      treeChosen = treeOpen.chosen;
    });
  });

  // Narrower than 720 px (Task 109; a phone, Task 92, is inside that), the bigger-screen panel shows
  // instead: nothing behind it is loaded.
  const ready = $derived($authChecked && $isAuthenticated && !$mustChangePassword && !$editTooNarrow);
  // The session check couldn't say: Sign in on its notice opens the dialog anyway.
  let signInAnyway = $state(false);

  // Other tabs editing dashboards (asked on load, then kept current by their announcements).
  // `presenceChecked` false: still asking.
  let presence = $state<Presence>(new Map());
  let presenceChecked = $state(false);
  let watch: PresenceWatch | null = null;
  const route = $derived<AddRoute>(chooseRoute(dashboardId, editingId, presence));

  // The name and icon come from HOPS's address lookup, the one the tile dialog uses (POST /api/lookup),
  // so the same address gets the same name and icon by every route. The page's own title and icon
  // (from the bookmark) only stand in until it answers, and stay when it can't: said in words.
  // Whatever the admin changes is never overwritten (settleAddLookup).
  let lookupStatus = $state('');
  let lookupFailed = $state(false);
  let lookupBusy = $state(false);
  let lastLookedUp = '';
  let lookupSeq = 0;
  // What HOPS (or the bookmark) put in the fields last: a later answer may replace only that.
  let suggested: LookupFields = { name: params.name, icon: '' };
  // The lookup running now (Add waits for it, so a tile never takes the answer for an older address).
  let lookupRunning: Promise<void> | null = null;
  function lookUp(): Promise<void> {
    if (!shouldLookUp(url, lastLookedUp)) return lookupRunning ?? Promise.resolve();
    const run = runLookup();
    lookupRunning = run;
    void run.finally(() => {
      if (lookupRunning === run) lookupRunning = null;
    });
    return run;
  }
  async function runLookup() {
    const target = lookupTarget(url)!;
    lastLookedUp = target.url;
    const seq = ++lookupSeq;
    lookupBusy = true;
    lookupFailed = false;
    lookupStatus = `Looking up ${target.host}…`;
    try {
      // The bookmark's page icon (same page only) goes to the lookup, fetched like the page.
      const res = await lookupAddress(target.url, params.iconUrl && target.url === params.url.trim() ? params.iconUrl : undefined);
      if (seq !== lookupSeq) return;
      const r = settleAddLookup({ name, icon: icon === NO_ICON ? '' : (icon ?? ''), found }, suggested, res, icon === NO_ICON);
      name = r.fields.name;
      if (icon !== NO_ICON) {
        icon = r.fields.icon || undefined;
        found = r.fields.found ?? '';
      }
      suggested = r.suggested;
      lookupFailed = r.failed;
      lookupStatus = r.message;
    } catch (e) {
      if (seq !== lookupSeq) return;
      lookupFailed = true;
      lookupStatus = addLookupFailedMessage(e);
      lastLookedUp = ''; // a failed request is tried again when the Address is next left
    } finally {
      if (seq === lookupSeq) lookupBusy = false;
    }
  }
  let lookedUpOnLoad = false;
  $effect(() => {
    if (!ready || lookedUpOnLoad || !url) return;
    lookedUpOnLoad = true;
    void untrack(() => lookUp());
  });

  let busy = $state(false);
  let error = $state('');
  /** Why the Address can't be used (the tile dialog's words), shown under it. */
  let urlError = $state('');
  let added = $state<{ href: string; dashboardName: string; how: 'saved' | 'saved-notified' | 'handoff'; note?: string } | null>(null);
  let closeNote = $state('');
  // The hand-off got no answer: offer Copy the details / Try again. The id stays the same for a retry
  // (the editing tab ignores an id it has already taken), and is renewed when the form changes.
  let handoffFailed = $state(false);
  let copyNote = $state('');
  let addId = '';
  $effect(() => {
    void [name, url, icon, iconBgColor, dashboardId, tabId, folderId];
    addId = '';
    handoffFailed = false;
  });

  // Add writes into any dashboard: opened from a dashboard page that holds only the index of the
  // others, the whole config is loaded first (the form waits; a failure shows with Retry).
  // A failure (the signed-out view included) is shown by OtherDashboardsStatus, with Retry.
  const loadAll = () => ensureFullConfig().catch(() => undefined); // nsf: allow A failure is shown by OtherDashboardsStatus, with Retry.
  // Not the whole config yet: index entries, or the signed-out view (it lacks some tile settings).
  let partialHeld = $derived(needsWholeConfig($config));
  // Once anything is held (and before the form can start a session): every dashboard, for good.
  $effect(() => {
    if ($config) noteWholeConfigNeeded();
  });
  // Loaded once each time the held config stops being whole for a signed-in admin (a boolean, so a
  // reload that is refused leaves it as it is and is not retried in a loop: Retry does that).
  $effect(() => {
    if (ready && partialHeld) void loadAll();
  });

  onMount(() => {
    // The layout loads the config; a stale one is reloaded so Add starts from the current layout.
    if ($layoutStale) void loadConfig({ background: true });
    watch = watchPresence((p) => (presence = p));
    void watch.query(1000).then(() => (presenceChecked = true));
    return () => {
      gone = true;
      // A tile on its way still needs to hear from the tab editing its dashboard: closed when it has ended (add).
      if (!busy && !waitingForLookup) watch?.close();
    };
  });

  let waitingForLookup = $state(false);
  /** The page was left (the browser's Back, a link in the top bar). */
  let gone = false;
  const LEFT_FIRST = 'The tile was not added: you left the Add to HOPS page first. To add it, open Add to HOPS again.';
  /** Why it failed, then what to do: `here`, or once the page was left (its buttons are gone) a step that is there anywhere. */
  const thenDo = (why: string, here: string, left = 'To add it, open Add to HOPS again.') => `${endSentence(why)} ${gone ? left : here}`.trimEnd();
  async function add(e?: Event, recheck = false) {
    e?.preventDefault();
    if (busy || waitingForLookup) return;
    await addNow(recheck);
    if (!gone) return;
    // Left meanwhile: how it ended is said where you are now.
    watch?.close();
    if (error) toast.error(error, 0);
    else if (added) {
      const what = `Added "${cleanName(name)}" to`;
      const where = `"${named(added.dashboardName)}"`;
      toast.success(added.how === 'handoff' ? `${what} your unsaved changes on ${where} in your other tab. Save there to keep it.` : `${what} ${where}.`);
    }
  }

  async function addNow(recheck: boolean) {
    error = '';
    // The tile dialog's own check and words (tileUrl.ts), at the field, before anything else.
    urlError = linkUrlProblem(url) ?? '';
    if (urlError) return;
    // An Address changed without leaving the field (Enter), or still being looked up: its name and
    // icon first, then the add.
    waitingForLookup = true;
    try {
      await lookUp();
    } finally {
      waitingForLookup = false;
    }
    if (gone) {
      error = LEFT_FIRST;
      return;
    }
    const target = $layoutDoc ? findLayoutDashboard(dashboardId, $layoutDoc) : undefined;
    // Said at the tree, where it is chosen (rulebook 5): nothing chosen, or the chosen place has gone.
    if (!target || !tabId || treeGone || !treeSelected) {
      whereError = treeGone
        ? 'That place no longer exists. Choose another: open a dashboard and click a tab or folder.'
        : 'Choose where it goes: open a dashboard and click a tab or folder.';
      return;
    }
    if (!intoDraft) {
      if ($layoutStale) {
        error = 'The layout is refreshing. Try again in a moment.';
        return;
      }
      const form = layoutFormProblem($config);
      if (form) {
        error = form;
        return;
      }
    }
    const cleaned = cleanName(name);
    const address = url.trim();
    if (address.length > URL_MAX) {
      error = `That address is too long (over ${formatCount(URL_MAX)} characters).`;
      return;
    }
    const why = tileProblem({ kind: 'link', name: cleaned, link: { statusCheck: false, url: address } });
    if (why) {
      error = why;
      return;
    }
    // Only now, with the checks passed, does the page's own icon become one of your icons; the tile holds its
    // pointer. If it can't be saved, nothing is added and that is said.
    if (foundOffered) {
      waitingForLookup = true;
      try {
        const saved = await addFoundIcon(found, cleaned);
        icon = saved.entry.ref;
        iconEntry = saved.entry;
        found = '';
        suggested = { ...suggested, icon: saved.entry.ref };
        // The new icon changes the form, which renews the id: let that happen before the id is made below, so a
        // Retry sends the same one.
        await tick();
      } catch (err) {
        // Signed out: the form comes back with these words once signed in again.
        const why = isSignedOut(err) ? `${errorReason(err)} Click Add again.` : foundIconFailed(err, 'click Add again');
        error = `The tile was not added: ${gone ? thenDo(errorReasonShort(err), '') : why}`;
        return;
      } finally {
        waitingForLookup = false;
      }
      if (gone) {
        error = LEFT_FIRST;
        return;
      }
    }
    if (intoDraft) {
      addIntoDraft(target);
      return;
    }
    const tile: TileItem = { ...blankTile(target), name: cleaned, link: { statusCheck: false, url: address }, ...iconFields() };
    const to = folderId ? { tabId, folderId } : { tabId };
    let next;
    try {
      next = withNewTile(target, tile, to);
    } catch (err) {
      error = refusalWords(err, "That tile can't be added.");
      return;
    }
    if (!addId) addId = newId();
    busy = true;
    error = '';
    handoffFailed = false;
    try {
      // Ask once more just before saving (an edit may have started, or become dirty, since load).
      let decided = route;
      let note = '';
      if (recheck || decided.kind === 'save' || decided.kind === 'save-notify') {
        if (watch) presence = await watch.query(1000);
        const again = chooseRoute(target.id, editingId, presence);
        if (again.kind === 'handoff' && decided.kind !== 'handoff') {
          note = `"${named(target.name)}" has unsaved changes in another tab now, so the tile went to that edit instead of being saved here.`;
        }
        decided = again;
      }
      if (decided.kind === 'handoff') {
        await handOff(target, tile, to, decided.tabKey, note);
        return;
      }
      // A clean edit of it in another tab of this browser holds HOPS's edit lease: its token lets
      // this save through, and that tab then follows it (announceSaved).
      const lease = decided.kind === 'save-notify' ? decided.lease : undefined;
      const resp = lease
        ? await saveDashboard(target.id, next.dashboard, target.revision, { leaseToken: lease })
        : await saveDashboard(target.id, next.dashboard, target.revision);
      applySavedLayout(resp);
      if (resp.warning) showSaveWarning(resp.warning);
      writeLastTarget({ dashboardId: target.id, tabId, ...(folderId ? { folderId } : {}) });
      const notify = decided.kind === 'save-notify';
      if (notify && typeof resp.revision === 'number') watch?.announceSaved(target.id, resp.revision);
      addId = '';
      added = { href: dashboardHref(target.path), dashboardName: target.name, how: notify ? 'saved-notified' : 'saved' };
    } catch (err) {
      const look = (again: string) => `Open "${named(target.name)}" and look before you ${again}.`;
      if (err instanceof ConflictError) {
        error = thenDo('That dashboard was changed somewhere else, so the tile was not added.', 'It has been reloaded: click Add again.');
        void loadConfig({ background: true });
      } else if (isSignedOut(err)) {
        error = thenDo('You were signed out, so the tile was not added.', 'Sign in and click Add again.');
      } else if (mayBeDone(err)) {
        error = thenDo(MAYBE_ADDED, look('click Add again'), look('add it again'));
      } else if (outcomeUnknown(err)) {
        error = thenDo(`${noClearAnswer(err)} HOPS couldn't tell whether the tile was added.`, look('click Add again'), look('add it again'));
        void loadConfig({ background: true });
      } else {
        error = thenDo(`The tile was not added: ${errorReason(err)}`, '');
      }
    } finally {
      busy = false;
    }
  }

  /** Hand the checked tile to the tab editing `target` with unsaved changes, and wait for its answer. */
  async function handOff(target: TreeDashboard, tile: TileItem, to: { tabId: string; folderId?: string }, tabKey: string, note: string) {
    const r = watch ? await watch.handOff({ addId, tabKey, dashboardId: target.id, tile, to, icons: tileIcons() }, 3000) : 'timeout';
    if (r === 'timeout') {
      handoffFailed = true;
      error = `Your other tab editing "${named(target.name)}" didn't confirm it took the tile (no answer within 3 seconds; it may have been closed), so it may not have been added. Nothing was saved from here.`;
      error = thenDo(error, '', `Look at "${named(target.name)}" in that tab before you add it again.`);
      return;
    }
    if (!r.ok) {
      addId = ''; // refused: nothing was added, so a retry is a new attempt
      handoffFailed = true;
      error = thenDo(`Your other tab editing "${named(target.name)}" couldn't take the tile: ${errorReasonInline(r.reason)}. Nothing was added.`, '');
      return;
    }
    writeLastTarget({ dashboardId: target.id, tabId, ...(folderId ? { folderId } : {}) });
    addId = '';
    added = { href: dashboardHref(target.path), dashboardName: target.name, how: 'handoff', ...(note ? { note } : {}) };
  }

  /** The entry of the icon of yours the tile holds, when Add to HOPS saved it (for the draft's icons, as sent). */
  function tileIcons(): PictureEntry[] {
    return iconEntry && icon === iconEntry.ref ? [iconEntry] : [];
  }

  /** The icon field's choice, as tile fields (only those that are set). */
  function iconFields(): Partial<TileItem> {
    return {
      ...(icon ? { icon } : {}),
      ...(iconBgColor ? { iconBgColor } : {})
    };
  }

  /** The tile's details as text, to paste somewhere when the hand-off failed. */
  function detailsText(): string {
    // Said by its plain name (as the icon field says it), never by its internal key.
    const drawn = drawnIcon(icon, [tileIcons()]);
    const shown = drawn.address ? iconUrlSummary(drawn.address) : drawn.missing ? '' : (drawn.name ? setIconSummary(drawn.name) : '');
    return [`Name: ${cleanName(name)}`, `Address: ${url.trim()}`, ...(shown ? [`Icon: ${shown}`] : [])].join('\n');
  }
  // The result shows in the note under the buttons (it has a place on screen: no toast as well); a failure
  // also shows the details themselves, to select by hand.
  function copyResult(ok: boolean, message: string) {
    copyNote = ok ? `${message}.` : `${message} The details: ${detailsText().replace(/\n/g, ' · ')}`;
  }

  /** Into this tab's edit draft (an undoable edit, saved with the rest), then back to the editor on it. */
  function addIntoDraft(target: TreeDashboard) {
    const address = url.trim();
    const tile: TileItem = { ...blankTile(target), name: cleanName(name), link: { statusCheck: false, url: address }, ...iconFields() };
    // A parked draft (kept from before a sign-out) comes back into the session first.
    if ($session?.dashboardId !== target.id) begin(target.id);
    const draft = $session?.dashboardId === target.id ? $session.draft : null;
    if (!draft) {
      error = `Your unsaved changes on "${named(target.name)}" couldn't be reopened, so the tile was not added.`;
      return;
    }
    let next: TreeDashboard;
    let newTileId: string;
    try {
      ({ dashboard: next, id: newTileId } = withNewTile(draft, tile, folderId ? { tabId, folderId } : { tabId }));
    } catch (err) {
      error = refusalWords(err, "That tile can't be added.");
      return;
    }
    if (!apply('Add tile', () => next)) {
      // The change was refused, and why was said as a message at the bottom of the screen, which goes by itself.
      error = `The tile was not added to "${named(target.name)}". The message at the bottom of the screen says why (click Add to see it again). Put that right, or choose another place for the tile.`;
      return;
    }
    for (const e of tileIcons()) addPictureEntry('icons', e);
    // As every way into edit mode: the visit's folder opens and minimises go first (one state for everyone).
    if (!$editMode) forgetTemporaryFolderViews();
    editMode.set(true);
    writeLastTarget({ dashboardId: target.id, tabId, ...(folderId ? { folderId } : {}) });
    toast.success(`Added "${tile.name}" to your unsaved changes on "${named(target.name)}". Save to keep it.`);
    showTabRequest.set(tabId);
    // Shown where it lands once the editor is back (tenet 12: as a tile added in the editor is).
    const words = newItemWords(tile.kind);
    showSafely(() => {
      const now = $session?.dashboardId === target.id ? $session.draft : null;
      if (!now) throw new Error('Add to HOPS: the unsaved changes went away before the new tile could be shown');
      showNewOnArrival(now, [newTileId], words.called);
    }, words.made);
    void goto(dashboardHref(target.path));
  }

  /** Back to `to`. An address that isn't one of HOPS's pages (a mistyped one you came from) opens as a full page load. */
  function goBack(to: string) {
    void goto(to).catch(() => { location.href = to; });
  }

  /** Cancel: back where you came from inside HOPS (still editing, if you were); else close this tab. */
  function leave() {
    if (cameFrom) {
      const s = $session;
      if (s && lastViewed?.dashboardId === s.dashboardId && lastViewed.tabId) showTabRequest.set(lastViewed.tabId);
      goBack(cameFrom);
      return;
    }
    closeWindow();
  }

  function closeWindow() {
    window.close();
    // Browsers only let a page close a tab a script opened (the bookmark's); say so when it stays open.
    setTimeout(() => (closeNote = 'You can close this tab.'), 200);
  }
</script>

<svelte:head>
  <title>Add to HOPS</title>
</svelte:head>

{#if $editTooNarrow}
  <!-- Adding is editing: it needs a window at least 720 px wide (Task 109), with no sign-in here. A phone
       (480 px and narrower) shows dashboards only (Task 92) and keeps its own words. -->
  <NeedsBiggerScreen
    text={$phoneScreen
      ? 'Adding a page to HOPS needs a bigger screen. Open HOPS on a tablet or computer to change things.'
      : 'To add a page to HOPS, make this window at least 720 px wide.'}
    onBack={() => goBack(cameFrom ?? '/')}
  />
{:else}
<main class="add-page">
  <section class="card" aria-labelledby="add-title">
    <h1 id="add-title">Add to HOPS</h1>
    {#if ready && stored && !added}
      <p class="target" data-testid="add-target">Adding to <strong>{stored.name}</strong></p>
      {#if intoDraft}<p class="draft-note" role="note">Adds to "{named(stored.name)}", which you are editing. Click Save there to keep it.</p>
      {:else if !presenceChecked}<p class="muted presence" role="status">Checking whether another tab is editing "{named(stored.name)}"…</p>
      {:else if route.kind === 'handoff'}<p class="draft-note" role="note" data-testid="presence-note">"{named(stored.name)}" is open for editing in another tab — the tile will be added to that edit.</p>
      {:else if route.kind === 'save-notify'}<p class="draft-note" role="note" data-testid="presence-note">"{named(stored.name)}" is open for editing in another tab with no unsaved changes — the tile will be saved and that tab updated.</p>
      {:else}<p class="muted presence" role="note" data-testid="presence-note">The tile is saved to "{named(stored.name)}" straight away.</p>{/if}
    {/if}

    {#if !$authChecked}
      <p class="muted" role="status">Checking sign-in…</p>
    {:else if $sessionUnsettled}
      <SessionCheckNotice waiting="This page will carry on once HOPS can check your sign-in." onSignIn={() => (signInAnyway = true)} />
    {:else if !$isAuthenticated}
      <p class="muted">Sign in to add this page as a tile.</p>
    {:else if $mustChangePassword}
      <p class="muted" role="status">Set a new password to continue.</p>
    {:else if added}
      {#if added.how === 'handoff'}
        <PanelClose onclick={closeWindow} label="Close this tab" />
        <p class="ok" role="status">Added to your edit of "{named(added.dashboardName)}" in your other tab. You can close this tab.</p>
        {#if added.note}<p class="muted">{added.note}</p>{/if}
        <p class="muted small">It is part of that tab's unsaved changes: save there to keep it.</p>
      {:else}
        <PanelClose onclick={closeWindow} label="Close this tab" />
        <p class="ok" role="status">Added "{cleanName(name)}" to "{named(added.dashboardName)}".{added.how === 'saved-notified' ? ' The tab editing it was updated.' : ''}</p>
        <div class="actions">
          <a class="btn btn-primary" href={added.href}>Open the dashboard</a>
        </div>
      {/if}
      {#if closeNote}<p class="muted" role="status">{closeNote}</p>{/if}
    {:else if $configError && !$config}
      <LoadError what="your dashboards" error={$configError} onretry={() => loadConfig()} />
    {:else if !$config || $configLoading}
      <p class="muted" role="status">Loading your dashboards…</p>
    {:else if partialHeld}
      <OtherDashboardsStatus onRetry={loadAll} />
    {:else if list.length === 0}
      <p class="error" role="alert">You have no dashboards yet. Create one in Settings › Dashboards, then use the bookmark again.</p>
    {:else}
      {#if params.problems.length}
        <ul class="problems" role="alert" aria-label="Problems with the page details">
          {#each params.problems as p (p)}<li>{p}</li>{/each}
        </ul>
      {/if}
      <!-- Held while the tile is on its way, as the tile dialog is. -->
      <form onsubmit={add} aria-label="Add to HOPS" novalidate inert={busy || waitingForLookup}>
        <span class="field-label" id="add-where-label">Where it goes</span>
        {#if treeReady}
          <DestinationTree
            dashboards={treeDashboards}
            annotate={annotateTree}
            labelledby="add-where-label"
            idPrefix="add-where"
            initiallyExpanded={treeOpen.expanded}
            currentId={editingId ?? ''}
            bind:chosen={treeChosen}
            bind:selected={treeSelected}
            bind:gone={treeGone}
          />
        {:else}
          <p class="muted">Loading…</p>
        {/if}
        {#if whereError}
          <p class="field-error" role="alert" id="add-where-error">{whereError}</p>
        {:else if treeGone}
          <p class="field-error" role="alert">That place no longer exists. Choose another.</p>
        {/if}
        <p class="hint" id="add-where-hint">
          {#if stored && !treeGone && tabs.some((t) => t.id === tabId)}Adds to "{named(stored.name)}{' › '}{named(tabs.find((t) => t.id === tabId)?.name)}{#if folderId && folders.find((f) => f.id === folderId)}{' › '}{folders.find((f) => f.id === folderId)?.label}{/if}".{/if}
          Open a dashboard to see its tabs and folders.
        </p>

        <label for="add-name">Name</label>
        <input id="add-name" type="text" bind:value={name} maxlength="100" autocomplete="off" />

        <label for="add-url">Address</label>
        <input id="add-url" type="url" bind:value={url} maxlength={URL_MAX} autocomplete="off" placeholder="e.g. http://192.168.1.1"
          onblur={() => void lookUp()} oninput={() => (urlError = '')}
          aria-invalid={urlError ? 'true' : undefined}
          aria-describedby={urlError ? 'add-url-error add-lookup' : 'add-lookup'} />
        {#if urlError}<p class="field-error" id="add-url-error" role="alert">{urlError}</p>{/if}
        <p id="add-lookup" class="small lookup" class:muted={!lookupFailed} class:error={lookupFailed} role="status" data-testid="add-lookup">{lookupStatus}</p>

        <span class="field-label">Icon</span>
        <TileIconField bind:pointer={icon} pointerFor="this tile" bind:iconBgColor ownerName={name}
          bind:entry={iconEntry} {found} />

        {#if error}<p class="error" role="alert" id="add-error">{error}</p>{/if}
        {#if handoffFailed}
          <div class="actions">
            <CopyButton text={detailsText} what="details" label="Copy the details" pronoun="them" size="medium" onresult={copyResult} />
            <ActionButton action="retry" disabled={busy} onclick={() => add(undefined, true)} />
          </div>
          {#if copyNote}<p class="muted small" role="status">{copyNote}</p>{/if}
        {/if}

        <div class="actions">
          <!-- Off while the tile is on its way, as in the tile dialog: leaving wouldn't stop it. -->
          <ActionButton action="cancel" onclick={leave} disabled={busy || waitingForLookup} />
          <ActionButton action="add" type="submit" busy={busy || waitingForLookup} />
        </div>
      </form>
      {#if closeNote}<p class="muted" role="status">{closeNote}</p>{/if}
    {/if}
  </section>
</main>
{/if}

{#if $authChecked && !$isAuthenticated && (!$sessionUnsettled || signInAnyway) && !$editTooNarrow}
  <LoginDialog intro="Sign in to add this page to HOPS." onSuccess={() => {}} onCancel={() => ($sessionUnsettled ? (signInAnyway = false) : leave())} />
{/if}

<style>
  .add-page {
    display: flex;
    justify-content: center;
    padding: 2rem 1rem;
  }
  .card {
    width: 100%;
    max-width: 32rem;
    background: var(--bg-secondary);
    color: var(--text-primary);
    border: 1px solid var(--border);
    border-radius: 0.6rem;
    padding: 1.25rem 1.5rem;
  }
  h1 {
    margin: 0 0 1rem;
    font-size: 1.35rem;
  }
  form {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
  }
  label,
  .field-label {
    margin-top: 0.5rem;
  }
  input {
    width: 100%;
    box-sizing: border-box;
  }
  .actions {
    display: flex;
    justify-content: flex-end;
    gap: 0.6rem;
    margin-top: 1rem;
    flex-wrap: wrap;
  }
  .muted {
    color: var(--text-secondary);
  }
  .small {
    font-size: var(--font-small);
    margin: 0.2rem 0 0;
  }
  .error,
  .problems {
    color: var(--color-error-text);
  }
  .problems {
    margin: 0 0 0.75rem;
    padding-left: 1.2rem;
  }
  .ok {
    color: var(--text-primary);
  }
  .target {
    margin: -0.5rem 0 0.75rem;
    font-size: 1.1rem;
  }
  .presence {
    margin: 0 0 0.75rem;
    font-size: var(--font-small);
  }
  .draft-note {
    margin: 0 0 0.75rem;
    padding: 0.5rem 0.7rem;
    border-left: 3px solid var(--accent-solid);
    background: var(--bg-primary);
  }
</style>
