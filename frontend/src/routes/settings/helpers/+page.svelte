<script lang="ts">
  import { HELPER_NAME_MAX } from '#lib/generated/limits.ts';
  import { hopsAddressProblem } from '#lib/utils/tileUrl.ts';
  import { errorReason, errorReasonShort } from '#lib/utils/errors.ts';
  import { menuKeydown } from '#lib/utils/menuKeys.ts';
  import { onDestroy, onMount, tick } from 'svelte';
  import { afterNavigate } from '$app/navigation';
  import { pageUnsaved, setPageSave } from '#lib/stores/editSession.ts';
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  import PanelClose from '#lib/components/shared/PanelClose.svelte';
  import Icon from '@iconify/svelte';
  import { globalAnimationScope, playAppear, playSoftPulse } from '#lib/editor/drag/flourishes.ts';
  import { loadGlobalAnimations } from '#lib/settings/globalAnimations.ts';
  import Button from '#lib/components/shared/Button.svelte';
  import { toast } from '#lib/stores/toast.ts';
  import { formatDate, dateStyle, timeLeftText, hopsNow } from '#lib/utils/dateTime.ts';
  import { rememberComputerNames } from '#lib/helper/runs.ts';
  import CopyButton from '#lib/components/shared/CopyButton.svelte';
  import { type Place } from '#lib/components/shared/PlacesList.svelte';
  import InUseDeleteDialog from '#lib/components/admin/InUseDeleteDialog.svelte';
  import { countWords } from '#lib/utils/formatCount.ts';
  import { confirm } from '#lib/stores/confirmModal.ts';
  import { PUT_TO_USE_SINCE, uncheckedDeleteText, unusedDeleteText } from '#lib/utils/deleteQuestions.ts';
  import { config, configError, loadConfig, needsWholeConfig } from '#lib/stores/config.ts';
  import { tilesUsingComputer } from '#lib/helper/computerTiles.ts';
  import LoadError from '#lib/components/shared/LoadError.svelte';
  import {
    getHelperComputers,
    getHelperInstallInfo,
    setHelperAddress,
    mintHelperCode,
    renameHelperComputer,
    removeHelperComputer,
    ComputerInUseError,
    getHelperActions
  } from '#lib/utils/api.ts';
  import {
    PLATFORM_LABEL,
    PLATFORMS,
    computerState,
    detectPlatform,
    expired,
    installLine,
    lineOrder,
    pillText,
    platformOf,
    stateText,
    systemText,
    uninstallLine,
    WINDOWS_UNINSTALL_OFFLINE,
    updateLine,
    updateNote,
    neverConnectedNote,
    hasConnected,
    whereToRun,
    savedAddressText,
    updateLead,
    takeOffText,
    lastSeenTitle,
    factsWhen,
    uninstalledText,
    shortenedNotes,
    type ActionsView,
    type Computer,
    type InstallInfo,
    type Platform
  } from '#lib/helper/computers.ts';

  // Settings › HOPS helpers: how remote script tiles work (3 steps), the computers paired with this HOPS
  // (each runs the HOPS helper, which runs the scripts remote script tiles name: one entry each, with its
  // scripts and a Manage menu), and Add a computer: a stepper that gives one command to run on it and
  // waits for it to connect. A failed load is an error, never an empty list; a failed save says so
  // where it happened.

  let computers = $state<Computer[] | null>(null);
  let listError = $state<string | null>(null);
  let info = $state<InstallInfo | null>(null);
  let infoError = $state<string | null>(null);
  let infoLoading = $state(false);
  let now = $state(hopsNow());

  // Removed on this page: kept in view with the uninstall command until dismissed.
  let removed = $state<Record<string, true>>({});
  // Remove from HOPS with tiles that run on it: refused (owner ruling 1.8: no Remove anyway), in the one in-use
  // question (InUseDeleteDialog), as an icon's: the tiles, each with Locate where HOPS can show it.
  let removing = $state<{ computer: Computer; places: Place[]; more: number; note: string } | null>(null);
  // A remove that failed after a plain confirm: said on the computer's entry until the next try.
  let removeError = $state<Record<string, string>>({});
  let renameError = $state<Record<string, string>>({});
  // A computer's name as typed, until saved (Save) or put back (Cancel). Only the computers being
  // renamed have one; the list's own refresh never overwrites it.
  let nameDraft = $state<Record<string, string>>({});
  let renaming = $state<Record<string, true>>({});
  // Each computer's scripts, asked live by themselves (again when it connects, disconnects or says hello again).
  let actions = $state<Record<string, { loading: boolean; view?: ActionsView; error?: string }>>({});
  const actionsAskedFor: Record<string, string> = {};

  // Manage: one menu and one panel open at a time.
  type PanelKind = 'update' | 'move' | 'uninstall';
  let menuFor = $state<string | null>(null);
  let panel = $state<{ id: string; kind: PanelKind } | null>(null);

  // Add a computer.
  let adding = $state(false);
  let address = $state('');
  let savedAddress = $state('');
  let addressError = $state<string | null>(null);
  let addressSaving = $state(false);
  const plainHttp = $derived(/^http:\/\//i.test((address || savedAddress).trim()));
  let editingAddress = $state(false);
  // The user changed the address field (the prefilled one is a suggestion, not an edit).
  let addressTouched = $state(false);
  // A command saves the shown address first when it isn't saved (the command must use HOPS's saved
  // one): said beside that command, never silently. The add stepper's, and each computer's new-address one.
  let savedFirst = $state<string | null>(null);
  let moveSavedFirst = $state<Record<string, string>>({});
  // The address save in flight: a second Save (or a command) waits for it instead of sending another.
  let addressSaveRun: Promise<boolean> | null = null;
  // By computer id, set when this page changes the address: the address the computer was using then, and when it had
  // paired. It still uses that address until it pairs again (its "HOPS has a new address" command).
  let usedAddress = $state<Record<string, { address: string; pairedAt: string }>>({});
  // "HOPS has a new address" commands: a fresh code per computer, for HOPS's saved address.
  let moveCodes = $state<Record<string, { code: string; expiresAt: string }>>({});
  let moveError = $state<Record<string, string>>({});
  let folder = $state('');
  let code = $state<{ code: string; expiresAt: string; mintedAt: string } | null>(null);
  let codeError = $state<string | null>(null);
  let minting = $state(false);
  // The computers listed when the code was made: one that appears after it is the one just added.
  // Taken only from a fresh, successful list: when the list had failed (or was out of date) at that
  // moment, it is taken from the next good one, and nothing counts as "connected" until then.
  let knownAtCode = $state<Set<string> | null>(null);
  let baselinePending = false;
  let connectedId = $state<string | null>(null);
  // The computer as it was when it was added: the stepper stays done even if it is removed later
  // (its one-time command is used, so it is never offered again).
  let connectedSnap = $state<Computer | null>(null);
  // Its helper has been in touch. HOPS lists a computer once it has paired, before its helper is written there, so an
  // install stopped after that is added and never connects: "is connected" is said only once this is true.
  let everConnected = $state(false);

  const detected = typeof navigator === 'undefined' ? 'other' : detectPlatform(navigator as Navigator & { userAgentData?: { platform?: string } });
  // This browser's system is chosen first ("other", e.g. a phone or a tablet: Linux).
  let os = $state<Platform>(lineOrder(detected)[0]);

  let hopsVersion = $derived(info?.hopsVersion ?? '');
  let codeExpired = $derived(!!code && expired(code.expiresAt, now));
  let updateExpired = $derived(!!info && expired(info.updateKeyExpiresAt, now));
  // The listed computer while it is listed (its name and folder may change), else as it connected.
  let connectedNow = $derived(connectedId ? (computers ?? []).find((c) => c.id === connectedId && !removed[c.id]) ?? null : null);
  let connected = $derived(connectedId ? connectedNow ?? connectedSnap : null);
  let connectedGone = $derived(!!connectedId && !connectedNow);
  // The computers still to be moved to HOPS's new address (one whose helper is uninstalled has nothing to move).
  let toMove = $derived((computers ?? []).filter((c) => !removed[c.id] && c.id in usedAddress && computerState(c, hopsVersion) !== 'uninstalled'));
  let notMoved = $derived(toMove.filter((c) => usedAddress[c.id].pairedAt === c.pairedAt && usedAddress[c.id].address !== savedAddress));
  let oldAddresses = $derived([...new Set(notMoved.map((c) => usedAddress[c.id].address))]);
  let noComputers = $derived(computers !== null && computers.length === 0);
  // Computers with the same name (any case) and system: each but the most recently added gets a note naming
  // when the newest was added (a reinstall after an uninstall adds a second computer). Never removed by
  // itself: two computers may share a name. One removed here is never the newest, but has its newer one too:
  // it shows no uninstall command, which would take off the helper that one uses (Task 9.68).
  let newerSameName = $derived.by(() => {
    const groups = new Map<string, Computer[]>();
    for (const c of computers ?? []) {
      const key = `${c.os}\u0000${c.name.toLowerCase()}`;
      groups.set(key, [...(groups.get(key) ?? []), c]);
    }
    const out: Record<string, Computer> = {};
    for (const g of groups.values()) {
      const listed = g.filter((c) => !removed[c.id]);
      if (g.length < 2 || listed.length === 0) continue;
      const newest = listed.reduce((a, b) => (Date.parse(b.createdAt) > Date.parse(a.createdAt) ? b : a));
      for (const c of g) {
        if (c !== newest && (!removed[c.id] || Date.parse(newest.createdAt) > Date.parse(c.createdAt))) out[c.id] = newest;
      }
    }
    return out;
  });

  /** The computers whose typed name differs from the saved one (not yet saved). */
  const nameUnsaved = (c: Computer) => nameDraft[c.id] !== undefined && nameDraft[c.id].trim() !== c.name;
  let addressUnsaved = $derived(addressTouched && address.trim() !== '' && address !== savedAddress);
  let anyUnsaved = $derived(addressUnsaved || (computers ?? []).some((c) => !removed[c.id] && nameUnsaved(c)));

  // Unsaved changes here join the leave guard every page has (the layout's beforeNavigate and
  // beforeunload): leaving asks Save / Discard / Stay, and a reload or close gets the browser's prompt.
  $effect(() => {
    pageUnsaved.set(anyUnsaved);
  });
  // The leave prompt's Save is this page's own Saves: the address, then each renamed computer. It goes
  // on only when all saved (a failure stays here, said on the page).
  const disposePageSave = setPageSave(async () => {
    if (addressUnsaved) await saveAddressThenRetry();
    for (const c of (computers ?? []).filter((x) => !removed[x.id] && nameUnsaved(x))) await rename(c);
    return !anyUnsaved;
  });
  onDestroy(() => {
    pageUnsaved.set(false);
    disposePageSave(); // only if it is still this page's (the next page may have registered its own)
  });
  // Leaving clears the flag; a navigation that keeps this page open sets it again.
  afterNavigate(() => pageUnsaved.set(anyUnsaved));

  const errText = (e: unknown) => errorReason(e);

  /** The remote script tiles that run on this computer (Remove from HOPS lists them), or null when the
   *  dashboards aren't loaded (then that is said, never "no tiles"). */
  function tilesUsing(id: string) {
    const cfg = $config;
    if (!cfg || needsWholeConfig(cfg)) return null;
    return tilesUsingComputer(cfg.dashboards ?? [], id);
  }

  // A computer removed here stays in the list, with its uninstall command, until dismissed, though
  // HOPS no longer lists it.
  async function loadComputers() {
    try {
      const fresh = await getHelperComputers();
      rememberComputerNames(fresh);
      const kept = (computers ?? []).filter((c) => removed[c.id] && !fresh.some((f) => f.id === c.id));
      computers = [...fresh, ...kept];
      listError = null;
      if (baselinePending) {
        knownAtCode = new Set(fresh.map((c) => c.id));
        baselinePending = false;
      }
      void showChanges(fresh);
      noteConnected(fresh);
      for (const c of fresh) if (!removed[c.id]) loadActions(c);
    } catch (e) {
      listError = errText(e);
    }
  }

  // The computer the code added (step 3): one HOPS says paired at or after the code was made (by HOPS's
  // own clock: a new computer, or one already listed that paired again under the same id), or one
  // that wasn't listed when the code was made.
  function noteConnected(fresh: Computer[]) {
    // Only while a command is out (a failed or pending one connects nothing).
    if (!adding || !code) return;
    if (connectedId) {
      if (fresh.some((c) => c.id === connectedId && hasConnected(c))) everConnected = true;
      return;
    }
    const added = fresh.find((c) => !removed[c.id] && (pairedSinceCode(c) || (knownAtCode !== null && !knownAtCode.has(c.id))));
    if (added) {
      connectedId = added.id;
      connectedSnap = added;
      everConnected = hasConnected(added);
      void revealConnected(added.id);
    }
  }

  // The confirmation shows on the computer's own entry in Your computers: brought into view if it
  // isn't (the list may be long, or the page scrolled down to Add a computer).
  async function revealConnected(id: string) {
    await tick();
    const el = Array.from(listEl?.querySelectorAll<HTMLElement>('[data-computer-id]') ?? []).find((e) => e.dataset.computerId === id);
    if (!el) return;
    const r = el.getBoundingClientRect();
    const h = window.innerHeight || document.documentElement.clientHeight;
    if (r.top < 0 || r.bottom > h) el.scrollIntoView?.({ block: 'nearest' });
  }

  // It paired at or after HOPS made the code (both times are HOPS's own).
  function pairedSinceCode(c: Computer): boolean {
    if (!code) return false;
    const minted = Date.parse(code.mintedAt);
    const paired = Date.parse(c.pairedAt);
    return !Number.isNaN(minted) && !Number.isNaN(paired) && paired >= minted;
  }

  // Asked for once, and again when the computer connects or disconnects, or says hello again (a reconnect
  // between two looks at the list, an update).
  function loadActions(c: Computer) {
    // Uninstalled: it has no scripts to ask for; the page says so instead.
    if (computerState(c, hopsVersion) === 'uninstalled') return;
    const key = `${c.online}|${c.factsAt ?? ''}`;
    if (actionsAskedFor[c.id] === key) return;
    actionsAskedFor[c.id] = key;
    void fetchActions(c.id);
  }
  async function fetchActions(id: string) {
    const before = actions[id];
    // While asking again, the last answer (or error) stays shown.
    actions = { ...actions, [id]: { loading: true, view: before?.view, error: before?.error } };
    try {
      const view = await getHelperActions(id);
      actions = { ...actions, [id]: { loading: false, view } };
    } catch (e) {
      actions = { ...actions, [id]: { loading: false, error: errText(e) } };
      // Asked again at the next refresh (a helper reconnecting, HOPS busy): never an error that sticks.
      delete actionsAskedFor[id];
    }
  }

  // What changed since the list was last shown (never on the first load): a computer that came online
  // pulses its dot once, and one that wasn't listed slides in. Decoration only: the list is already shown.
  let lastOnline: Map<string, boolean> | null = null;
  let listEl = $state<HTMLElement | null>(null);
  async function showChanges(fresh: Computer[]) {
    const before = lastOnline;
    lastOnline = new Map(fresh.map((c) => [c.id, c.online === true]));
    if (!before) return;
    const cameOnline = fresh.filter((c) => c.online === true && before.get(c.id) === false).map((c) => c.id);
    const appeared = fresh.filter((c) => !before.has(c.id)).map((c) => c.id);
    if (cameOnline.length === 0 && appeared.length === 0) return;
    await tick();
    const rowOf = (id: string) =>
      Array.from(listEl?.querySelectorAll<HTMLElement>('[data-computer-id]') ?? []).find((el) => el.dataset.computerId === id) ?? null;
    const scope = globalAnimationScope();
    for (const id of cameOnline) playSoftPulse(scope, rowOf(id)?.querySelector<HTMLElement>('.dot') ?? null);
    for (const id of appeared) playAppear(scope, rowOf(id));
  }

  // Computers come online, go offline and appear (a command was just run) by themselves: the list
  // refreshes every few seconds while the page is seen, and when it is seen again.
  const REFRESH_MS = 5_000;
  let refreshing = false;
  async function autoRefresh() {
    if (refreshing || (typeof document !== 'undefined' && document.visibilityState === 'hidden')) return;
    refreshing = true;
    try {
      await loadComputers();
    } finally {
      refreshing = false;
    }
  }

  async function loadInfo() {
    infoLoading = true;
    try {
      const i = await getHelperInstallInfo();
      info = i;
      infoError = null;
      now = hopsNow();
      savedAddress = i.helperAddress;
      // Prefilled with this browser's address of HOPS until one is saved.
      if (address === '') address = i.helperAddress || (typeof location === 'undefined' ? '' : location.origin);
    } catch (e) {
      infoError = errText(e);
    } finally {
      infoLoading = false;
    }
  }

  onMount(() => {
    void loadComputers();
    void loadInfo();
    void loadGlobalAnimations();
    const id = setInterval(() => (now = hopsNow()), 15_000);
    const poll = setInterval(() => void autoRefresh(), REFRESH_MS);
    const onVisible = () => {
      if (document.visibilityState === 'visible') {
        now = hopsNow();
        void autoRefresh();
      }
    };
    document.addEventListener('visibilitychange', onVisible);
    return () => {
      clearInterval(id);
      clearInterval(poll);
      document.removeEventListener('visibilitychange', onVisible);
    };
  });

  function saveAddress(): Promise<boolean> {
    if (addressSaveRun) return addressSaveRun;
    addressSaveRun = doSaveAddress().finally(() => (addressSaveRun = null));
    return addressSaveRun;
  }

  async function doSaveAddress(): Promise<boolean> {
    // The same check and words as every address field (tileUrl.ts), before HOPS is asked.
    const bad = hopsAddressProblem(address);
    if (bad) {
      addressError = `${bad}.`;
      editingAddress = true;
      return false;
    }
    addressSaving = true;
    try {
      const before = savedAddress;
      const saved = await setHelperAddress(address);
      if (before && saved !== before && computers?.length) {
        // One that hasn't paired since an earlier change uses the address from before that one.
        usedAddress = Object.fromEntries(
          computers.map((c) => [c.id, usedAddress[c.id]?.pairedAt === c.pairedAt ? usedAddress[c.id] : { address: before, pairedAt: c.pairedAt }])
        );
      }
      savedAddress = saved;
      moveCodes = {};
      moveSavedFirst = {};
      address = saved;
      addressTouched = false;
      addressError = null;
      if (info) info = { ...info, helperAddress: saved };
      return true;
    } catch (e) {
      addressError = errText(e);
      editingAddress = true;
      return false;
    } finally {
      addressSaving = false;
    }
  }

  /** Cancel on the address: back to the saved one (the field closes when there is one). */
  function cancelAddress() {
    address = savedAddress || address;
    addressTouched = false;
    addressError = null;
    if (savedAddress) editingAddress = false;
  }

  /** + Add a computer (and Add another computer): opens the stepper and gets a command. */
  function startAdding() {
    adding = true;
    connectedId = null;
    connectedSnap = null;
    everConnected = false;
    code = null;
    // The computer just added (Add another computer) is not new to the next command.
    knownAtCode = null;
    baselinePending = false;
    void newCommand();
  }

  function stopAdding() {
    adding = false;
    code = null;
    codeError = null;
    savedFirst = null;
    connectedId = null;
    connectedSnap = null;
    everConnected = false;
    knownAtCode = null;
    baselinePending = false;
  }

  /**
   * Saving the address drops every new-address command (they name the old one): an open one is made again. Every save
   * goes through here except moveCommand's own, which makes that command itself.
   */
  async function saveAddressThenRetry(): Promise<boolean> {
    if (!(await saveAddress())) return false;
    const open = panel?.kind === 'move' ? (computers ?? []).find((c) => c.id === panel!.id) : undefined;
    if (open) void moveCommand(open);
    return true;
  }

  async function newCommand() {
    codeError = null;
    // The scripts are made with HOPS's saved address: save the one shown first.
    if (address.trim() === '') {
      addressError = 'Enter the address computers use for HOPS first (under Options).';
      editingAddress = true;
      return;
    }
    savedFirst = null;
    if (address !== savedAddress) {
      if (!(await saveAddressThenRetry())) return;
      savedFirst = savedAddress;
    }
    minting = true;
    try {
      code = await mintHelperCode();
      connectedId = null;
      connectedSnap = null;
      everConnected = false;
      if (computers !== null && !listError) {
        knownAtCode = new Set(computers.map((c) => c.id));
        baselinePending = false;
      } else {
        knownAtCode = null;
        baselinePending = true;
      }
      now = hopsNow();
    } catch (e) {
      code = null;
      codeError = errText(e);
    } finally {
      minting = false;
    }
  }

  async function moveCommand(c: Computer) {
    const { [c.id]: _, ...rest } = moveError;
    moveError = rest;
    if (address.trim() === '') {
      moveError = { ...moveError, [c.id]: 'Enter the address computers use for HOPS first (below).' };
      editingAddress = true;
      return;
    }
    try {
      let first: string | null = null;
      if (address !== savedAddress) {
        if (!(await saveAddress())) throw new Error(addressError ?? "the address couldn't be saved");
        first = savedAddress;
      }
      moveCodes = { ...moveCodes, [c.id]: await mintHelperCode() };
      if (first) moveSavedFirst = { ...moveSavedFirst, [c.id]: first };
      now = hopsNow();
    } catch (e) {
      moveError = { ...moveError, [c.id]: errText(e) };
    }
  }

  /** Save on a computer's name: the typed name, saved. A failure stays under the field, the name kept. */
  async function rename(c: Computer) {
    const draft = nameDraft[c.id];
    if (draft === undefined) return;
    // A second Save (or Enter) while one is on its way sends nothing more.
    if (renaming[c.id]) return;
    const name = draft.trim();
    if (name === c.name) {
      cancelRename(c);
      return;
    }
    renaming = { ...renaming, [c.id]: true };
    try {
      const next = await renameHelperComputer(c.id, name);
      computers = (computers ?? []).map((x) => (x.id === c.id ? { ...next, online: next.online } : x));
      // Only what was saved goes: a name typed on meanwhile stays, still not saved.
      if (nameDraft[c.id]?.trim() === name) cancelRename(c);
      else {
        const { [c.id]: _e, ...errors } = renameError;
        renameError = errors;
      }
      rememberComputerNames([next]);
      toast.success(`Renamed "${c.name}" to "${next.name}"`);
    } catch (e) {
      renameError = { ...renameError, [c.id]: errText(e) };
    } finally {
      const { [c.id]: _, ...rest } = renaming;
      renaming = rest;
    }
  }

  /** Cancel on a computer's name: back to the saved name. */
  function cancelRename(c: Computer) {
    const { [c.id]: _d, ...drafts } = nameDraft;
    nameDraft = drafts;
    const { [c.id]: _e, ...errors } = renameError;
    renameError = errors;
  }

  /** What to do when tiles run on it (they stop it being removed). */
  const removeRefused = (tiles: number) =>
    tiles === 1
      ? "To remove it, first choose another computer for this tile (in edit mode: the tile's Edit… › Computer), or delete the tile."
      : "To remove it, first choose another computer for each of these tiles (in edit mode: the tile's Edit… › Computer), or delete them.";

  /** What removing does, said in every Remove question. */
  const removeEffect = (c: Computer) =>
    computerState(c, hopsVersion) === 'uninstalled'
      ? 'Its HOPS helper is already uninstalled. To use it again, add it again.'
      : 'Its helper can no longer reach HOPS. To use it again, add it again.';

  /**
   * Manage › Remove from HOPS: the delete question icons and pictures use. Tiles run on it: the in-use
   * question, each with Locate. None: a plain confirm. The dashboards couldn't be read: the confirm says
   * so, and the server checks as it removes and refuses if a tile uses it.
   */
  async function askRemove(c: Computer) {
    closeMenu(false);
    panel = null;
    const users = tilesUsing(c.id);
    if (users && users.length > 0) {
      removing = { computer: c, places: users, more: 0, note: '' };
      return;
    }
    const why = users === null ? `the dashboards haven't loaded${$configError ? `: ${errorReasonShort($configError)}` : ''}` : '';
    const ok = await confirm({
      title: `Remove "${c.name}" from HOPS?`,
      message: `${removeEffect(c)} ${users === null ? uncheckedDeleteText(why, 'removing') : unusedDeleteText('tile')}`,
      confirmText: 'Remove',
      confirmStyle: 'danger'
    });
    if (ok) await remove(c);
  }

  /** Remove it. The server refuses while tiles run on it: then the refusal lists them. Every failure is shown. */
  async function remove(c: Computer) {
    const { [c.id]: _, ...rest } = removeError;
    removeError = rest;
    try {
      await removeHelperComputer(c.id);
    } catch (e) {
      if (e instanceof ComputerInUseError) {
        // Put to use since the list was read: read the dashboards again for each tile's Locate. When they don't
        // show the tiles (not loaded, or behind), the tiles the server named are listed as it named them.
        await loadConfig();
        const users = tilesUsing(c.id);
        if (users && users.length > 0) {
          removing = { computer: c, places: users, more: 0, note: PUT_TO_USE_SINCE };
          return;
        }
        if (e.uses.length > 0) {
          const places = e.uses.map((u, i) => ({ key: `server:${i}`, label: u.dashboard ? `${u.place} on the dashboard "${u.dashboard}"` : u.place }));
          removing = { computer: c, places, more: e.moreUses, note: PUT_TO_USE_SINCE };
          return;
        }
      }
      removeError = { ...removeError, [c.id]: `Couldn't remove "${c.name}": ${errText(e)}` };
      return;
    }
    removing = null;
    removed = { ...removed, [c.id]: true };
    // Its Manage goes: focus moves to its Dismiss, never lost to the page.
    void tick().then(() => document.querySelector<HTMLElement>(`[data-computer-id="${c.id}"] .dismiss`)?.focus());
    // Forgotten at once: if it is paired again it slides in as new.
    lastOnline?.delete(c.id);
    delete actionsAskedFor[c.id];
    toast.success(`Removed "${c.name}" from HOPS`);
  }

  function dismiss(c: Computer) {
    computers = (computers ?? []).filter((x) => x.id !== c.id);
    const { [c.id]: _, ...rest } = removed;
    removed = rest;
  }

  // ---- Manage menu: a button that shows a short list of jobs; Escape or a click elsewhere closes it.
  function toggleMenu(id: string) {
    menuFor = menuFor === id ? null : id;
    if (menuFor) void tick().then(() => document.getElementById(`manage-menu-${id}`)?.querySelector<HTMLElement>('button')?.focus());
  }
  function closeMenu(focusButton: boolean) {
    const id = menuFor;
    menuFor = null;
    if (focusButton && id) document.getElementById(`manage-btn-${id}`)?.focus();
  }
  function choose(c: Computer, kind: PanelKind) {
    closeMenu(false);
    panel = { id: c.id, kind };
    if (kind === 'move' && !moveCodes[c.id]) void moveCommand(c);
    void tick().then(() => document.getElementById(`panel-${c.id}`)?.focus());
  }
  function closePanel(c: Computer) {
    panel = null;
    void tick().then(() => document.getElementById(`manage-btn-${c.id}`)?.focus());
  }
  function onWindowKey(e: KeyboardEvent) {
    if (e.key === 'Escape' && menuFor) {
      e.preventDefault();
      closeMenu(true);
    }
  }
  function onWindowClick(e: MouseEvent) {
    if (!menuFor) return;
    const t = e.target as Element | null;
    if (t?.closest?.('[data-manage]')) return;
    menuFor = null;
  }

  // The one date module: a date and time ("13 Nov 2026, 06:08", no seconds), the date alone where the
  // time doesn't matter, in the Date and time style.
  const when = (iso: string) => formatDate(iso, 'dateTime', $dateStyle);
  const day = (iso: string) => formatDate(iso, 'date', $dateStyle);
  // Counts in the one number style ("1,500 scripts").
  const plural = (n: number, w: string) => countWords(n, w);
</script>

<svelte:window onkeydown={onWindowKey} onclick={onWindowClick} />

{#snippet command(text: string, what: string, opts: { expired?: boolean; disabled?: boolean; kind?: string; platform?: string })}
  <div class="cmd" class:expired={opts.expired}>
    <code class="line" data-line={opts.kind} data-platform={opts.platform}>{text}</code>
    <CopyButton {text} {what} disabled={opts.expired || opts.disabled} />
  </div>
{/snippet}

{#snippet uninstallCmd(platform: Platform, idPrefix: string)}
  {#if platform === 'windows' && !info}
    <p class="field-error">There's no uninstall command: HOPS's helper downloads and address didn't load (see above).</p>
  {:else if platform === 'windows' && !savedAddress}
    <p class="field-error" role="alert">There's no uninstall command yet: HOPS doesn't know the address computers use for it. Set it here first.</p>
    {@render addressEditor(`uninstall-${idPrefix}`)}
  {:else}
    {#if platform === 'windows'}{@render httpWarning('uninstall')}{/if}
    {@render command(uninstallLine(platform, savedAddress), 'uninstall command', {})}
    {#if platform === 'windows'}<p class="muted small">{WINDOWS_UNINSTALL_OFFLINE}</p>{/if}
  {/if}
{/snippet}

{#snippet httpWarning(what: 'install' | 'uninstall' = 'install')}
  {#if plainHttp && what === 'uninstall'}
    <p class="alert-warning small" role="note">This address uses plain http. Anyone on the network between that computer and HOPS can change the uninstall the command fetches, and it runs as administrator as soon as you press Enter. On a network you don't trust, use the direct command below instead, or use an https address.</p>
  {:else if plainHttp}
    <p class="alert-warning small" role="note">This address uses plain http. Anyone on the network between a computer and HOPS can read the key that lets it connect, and can change what an install command installs, which runs as administrator (root). Use an https address if you can.</p>
  {/if}
{/snippet}

{#snippet addressEditor(idPrefix: string)}
  {#if editingAddress || !savedAddress || addressError}
    <label class="field">
      <span>Address computers use for HOPS</span>
      <input
        id="{idPrefix}-address"
        type="url"
        bind:value={address}
        placeholder="e.g. http://hops.example.lan:8080"
        oninput={() => { addressTouched = true; addressError = null; }}
        aria-invalid={addressError ? 'true' : undefined}
        onkeydown={(e) => {
          if (e.key === 'Enter' && address.trim() && address !== savedAddress) { e.preventDefault(); void saveAddressThenRetry(); }
          else if (e.key === 'Escape' && (addressTouched || editingAddress)) { e.preventDefault(); cancelAddress(); }
        }}
        aria-describedby={addressError ? `${idPrefix}-address-error ${idPrefix}-address-hint` : `${idPrefix}-address-hint`}
      />
    </label>
    <p class="muted small" id="{idPrefix}-address-hint">
      Helpers connect to HOPS at this address. Use HOPS's own address, not one through a sign-in proxy.
      {#if address && address === savedAddress}Saved.{:else if addressSaving}Saving…{:else if address !== savedAddress}<span class="unsaved">Not saved yet</span>{#if savedAddress}: the commands use the saved one, "{savedAddress}", until you save this one or get a new command{/if}.{/if}
    </p>
    {#if (address.trim() && address !== savedAddress) || (savedAddress && editingAddress)}
      <div class="name-actions">
        {#if savedAddress}<ActionButton action="cancel" small onclick={cancelAddress} />{/if}
        {#if address.trim() && address !== savedAddress}
          <ActionButton action="save" small label="Save the address" busy={addressSaving} onclick={() => void saveAddressThenRetry()} />
        {/if}
      </div>
    {/if}
    {#if addressError}<p class="field-error" id="{idPrefix}-address-error" role="alert">{addressError}</p>{/if}
  {:else}
    <p class="muted small">
      Computers reach HOPS at <span class="path">{savedAddress}</span> now. Change this only if that computer reaches HOPS by another address.
      <Button variant="secondary" size="small" onclick={() => (editingAddress = true)}>Change</Button>
    </p>
  {/if}
  {@render httpWarning()}
{/snippet}

<header class="section-header">
  <h2 class="section-title">HOPS helpers</h2>
</header>
<p class="lede">
  A HOPS helper lets remote script tiles run scripts on your own computers: install it on a computer once, and its scripts can
  be run from a tile.
</p>

<ol class="how" aria-label="How remote script tiles work">
  <li><b>1 · Add a computer</b><span>Run one command on it. The HOPS helper installs and connects.</span></li>
  <li><b>2 · Add scripts</b><span>Put scripts in its <span class="path">HOPS actions</span> folder.</span></li>
  <li><b>3 · Make a tile</b><span>Add a remote script tile and pick the computer and script.</span></li>
</ol>

{#if info && !info.downloads.available}
  <div class="alert-error" role="alert">
    Commands from this HOPS won't work: {info.downloads.problem ?? 'this HOPS has no HOPS helper downloads.'}
  </div>
{/if}
{#if infoError}
  <LoadError what="the HOPS helper downloads and address" error={infoError} retryLabel="Retry the downloads and address" onretry={loadInfo} />
{/if}

<section aria-labelledby="computers-heading">
  <div class="row-head">
    <h3 id="computers-heading" class="sub-title">Your computers</h3>
    <span class="muted small">Updates by itself</span>
  </div>

  {#if listError}
    <LoadError what="the computers" error={listError} stale={!!computers} note="HOPS tries again every few seconds." retryLabel="Retry the computers" onretry={loadComputers} />
  {/if}

  {#if notMoved.length && savedAddress}
    <p class="banner warn moved" role="status">
      <!-- Some moved already, or they use different old addresses: the ones left are named. -->
      HOPS has a new address: "{savedAddress}". {notMoved.length === toMove.length && oldAddresses.length === 1
        ? `Computers already set up still use "${oldAddresses[0]}".`
        : oldAddresses.map((a) => `Still using "${a}": ${notMoved.filter((c) => usedAddress[c.id].address === a).map((c) => `"${c.name}"`).join(', ')}.`).join(' ')} If HOPS isn't reachable
      there any more, choose Manage › HOPS has a new address on {notMoved.length === toMove.length ? 'each computer' : notMoved.length === 1 ? 'that computer' : 'each of them'}: it keeps the computer and its tiles.
    </p>
  {/if}

  {#if computers === null}
    {#if !listError}<p class="muted">Loading…</p>{/if}
  {:else if noComputers && !adding}
    <div class="empty-state" data-testid="no-computers">
      <p>
        No computers yet. Remote script tiles run scripts on your own computers: back up a NAS, restart a service, wake a
        PC. First add a computer. It takes one command on that computer.
      </p>
      <ActionButton action="add" label="Add a computer" busy={minting} onclick={startAdding} />
    </div>
  {:else if computers.length > 0}
    <ul class="computers" class:stale-data={!!listError} bind:this={listEl}>
      {#each computers as c (c.id)}
        {@const state = computerState(c, hopsVersion, !!removed[c.id])}
        {@const platform = platformOf(c)}
        {@const note = state === 'removed' ? '' : updateNote(c, hopsVersion)}
        {@const open = panel?.id === c.id ? panel.kind : null}
        {@const a = actions[c.id]}
        <li class="computer" class:just-connected={everConnected && connectedNow?.id === c.id} data-state={state} data-computer-id={c.id} aria-label={c.name}>
          <div class="computer-head">
            <div class="who">
              <span class="dot dot-{state}" aria-hidden="true"></span>
              {#if state === 'removed'}
                <strong class="name-text">{c.name}</strong>
              {:else}
                <!-- Renaming is explicit, as everywhere else: Save (or Enter) saves, Cancel (or Escape) puts the
                     saved name back, and a name not saved yet says so. -->
                <form class="name-form" onsubmit={(e) => { e.preventDefault(); void rename(c); }}>
                  <input
                    class="name"
                    value={nameDraft[c.id] ?? c.name}
                    maxlength={HELPER_NAME_MAX}
                    aria-label="Name of {c.name}"
                    aria-describedby={nameUnsaved(c) ? `name-unsaved-${c.id}` : undefined}
                    oninput={(e) => (nameDraft = { ...nameDraft, [c.id]: (e.currentTarget as HTMLInputElement).value })}
                    onkeydown={(e) => { if (e.key === 'Escape' && nameDraft[c.id] !== undefined) { e.preventDefault(); cancelRename(c); } }}
                  />
                  {#if nameUnsaved(c)}
                    <span class="unsaved small" id="name-unsaved-{c.id}">Not saved yet</span>
                    <span class="name-actions">
                      <ActionButton action="cancel" small onclick={() => cancelRename(c)} />
                      <ActionButton action="save" type="submit" small busy={!!renaming[c.id]} />
                    </span>
                  {/if}
                </form>
              {/if}
              <span class="pill pill-{state}" title={lastSeenTitle(c, when)}>{pillText(c, state, now)}</span>
            </div>
            {#if state !== 'removed'}
              <div class="manage" data-manage onfocusout={(e) => {
                // Tabbing out of the menu closes it: only when focus moves to a real element outside it. A
                // mouse click gives none (Safari and macOS Firefox don't focus a clicked button): the
                // window's click handler closes it then, after the click has done its job.
                const to = e.relatedTarget as Node | null;
                if (menuFor === c.id && to && !(e.currentTarget as HTMLElement).contains(to)) menuFor = null;
              }}>
                <Button variant="secondary" class="manage-btn"
                 
                 
                  id="manage-btn-{c.id}"
                  aria-haspopup="menu"
                  aria-expanded={menuFor === c.id}
                  aria-controls={menuFor === c.id ? `manage-menu-${c.id}` : undefined}
                  onclick={() => toggleMenu(c.id)}
                >Manage <Icon icon="mdi:chevron-down" width="16" /></Button>
                {#if menuFor === c.id}
                  <!-- A menu (rulebook 36): its jobs are menu items, moved between with the arrow keys. -->
                  <div class="menu" id="manage-menu-{c.id}" role="menu" tabindex="-1" aria-label="Manage {c.name}" onkeydown={menuKeydown}>
                    {#if platform && state !== 'uninstalled'}
                      <button type="button" role="menuitem" onclick={() => choose(c, 'update')}><span class="t">Update the helper</span><span class="d">After you update HOPS. Keeps everything.</span></button>
                      <button type="button" role="menuitem" onclick={() => choose(c, 'move')}><span class="t">HOPS has a new address</span><span class="d">Points this computer at it. Keeps its tiles.</span></button>
                      <button type="button" role="menuitem" onclick={() => choose(c, 'uninstall')}><span class="t">Uninstall the helper from {c.name}</span><span class="d">Takes the helper off. Your scripts stay.</span></button>
                    {/if}
                    <button type="button" role="menuitem" class="danger" onclick={() => void askRemove(c)}><span class="t">Remove from HOPS</span><span class="d">Only when no tile uses it.</span></button>
                  </div>
                {/if}
              </div>
            {/if}
          </div>
          {#if renameError[c.id]}<p class="field-error" role="alert">Couldn't rename it: {renameError[c.id]}</p>{/if}
          {#if removeError[c.id]}<p class="field-error" role="alert">{removeError[c.id]}</p>{/if}

          {#if state === 'removed'}
            <p class="small">{stateText(c, state, hopsVersion, now)}</p>
            {#if platform && !c.uninstalledAt && !newerSameName[c.id]}
              <p class="hint">{takeOffText(platform, 'To take the HOPS helper off that computer (its HOPS actions folder is kept)')}</p>
              {@render uninstallCmd(platform, c.id)}
            {/if}
            <div><ActionButton action="dismiss" small class="dismiss" onclick={() => dismiss(c)} /></div>
          {:else}
            {@const asOf = factsWhen(c, when)}
            <p class="facts">
              {systemText(c)} · scripts run as <b>{c.account || 'not known yet'}</b> · helper {c.version || 'not known yet'}{c.createdAt ? ` · added ${day(c.createdAt)}` : ''}{asOf ? ` · ${asOf}` : ''}
            </p>
            {#each shortenedNotes(c) as words (words)}
              <p class="notice">{words}</p>
            {/each}

            {#if connectedNow?.id === c.id}
              <!-- Add a computer's confirmation, on the computer it added (the stepper folds back). -->
              <div class="connected-note" data-testid="just-connected">
                <PanelClose onclick={stopAdding} />
                {#if everConnected}
                  <p class="okmsg" role="status">
                    <b>"{c.name}" is connected.</b> Scripts run there as <b>{c.account || 'its account'}</b>.
                  </p>
                  <p class="small">
                    <b>Next:</b> put your scripts in {#if a?.view?.listing?.folder}<span class="path">{a.view.listing.folder}</span>{:else}its HOPS actions folder{/if} on "{c.name}".
                    Then add a remote script tile to a dashboard to run one.
                  </p>
                  <div class="buttons">
                    <ActionButton action="add" small label="Add another computer" onclick={startAdding} />
                  </div>
                {:else}
                  <p class="row small waiting" role="status">
                    <span class="spin" aria-hidden="true"></span>
                    <b>"{c.name}" was added. Waiting for its helper to connect…</b>
                  </p>
                  {#if !neverConnectedNote(c, now)}
                    <!-- After its first minutes the note below says it (neverConnectedNote). -->
                    <p class="muted small">This usually takes under a minute. If it doesn't connect, look at what the install said on that computer, and at its security software's notifications, which can stop an install. Then use Add a computer to get a new command and run it there.</p>
                  {/if}
                {/if}
              </div>
            {/if}

            {#if newerSameName[c.id]}
              <div class="banner warn" data-testid="same-name">
                <span>
                  Another computer named "{c.name}" was added after this one (on {when(newerSameName[c.id].createdAt)}). If it's the same
                  computer, this one is out of date: remove it.
                </span>
                <Button variant="secondary" size="small" onclick={() => void askRemove(c)}>Remove this one</Button>
              </div>
            {/if}

            {#if neverConnectedNote(c, now)}
              <div class="banner warn" data-testid="never-connected"><span>{neverConnectedNote(c, now)}</span></div>
            {/if}

            {#if note}
              <div class="banner warn" data-testid="update-banner">
                <span>{note}</span>
                {#if platform}<Button variant="secondary" size="small" onclick={() => choose(c, 'update')}>Show how</Button>{/if}
              </div>
            {/if}

            {#if open && state !== 'uninstalled'}
              <div class="panel" id="panel-{c.id}" tabindex="-1" role="group">
                <PanelClose onclick={() => closePanel(c)} />
                {#if open === 'update' && platform}
                  <p class="hint">{updateLead(c, hopsVersion)} {whereToRun(platform)}</p>
                  {#if info && !savedAddress}
                    <p class="field-error" role="alert">There's no update command yet: HOPS doesn't know the address computers use for it. Set it here first.</p>
                    {@render addressEditor(`update-${c.id}`)}
                  {:else if info}
                    {@render httpWarning()}
                    {@render command(updateLine(platform, savedAddress, info.updateKey), 'update command', { expired: updateExpired, kind: 'update' })}
                    {#if updateExpired}
                      <div class="banner warn">
                        <span>This command has expired. Update commands work for 1 hour.</span>
                        <Button variant="primary" size="small" onclick={() => void loadInfo()} loading={infoLoading}>Get a new command</Button>
                      </div>
                      {#if infoError}<p class="field-error" role="alert">Couldn't get a command: {infoError}</p>{/if}
                    {:else}
                      <p class="muted small">Works for 1 hour ({timeLeftText(info.updateKeyExpiresAt, now)}).</p>
                    {/if}
                  {:else}
                    <p class="field-error">There's no update command: HOPS's helper downloads and address didn't load (see above).</p>
                  {/if}
                {:else if open === 'move' && platform}
                  <p class="hint">
                    Only needed if HOPS moved. Points {c.name} at HOPS at {savedAddress ? `"${savedAddress}"` : 'its new address'}. It keeps the computer and its tiles. {whereToRun(platform)}
                  </p>
                  {#if moveCodes[c.id] && savedAddress}
                    {@const mc = moveCodes[c.id]}
                    {@const mExpired = expired(mc.expiresAt, now)}
                    {@render command(installLine(platform, savedAddress, mc.code), 'command', { expired: mExpired, kind: 'move' })}
                    {#if moveSavedFirst[c.id]}
                      <p class="muted small" role="status" data-saved-first>{savedAddressText(moveSavedFirst[c.id])}</p>
                    {/if}
                    {#if mExpired}
                      <div class="banner warn">
                        <span>This command has expired. Commands work once, for 1 hour.</span>
                        <Button variant="primary" size="small" onclick={() => void moveCommand(c)}>Get a new command</Button>
                      </div>
                    {:else}
                      <p class="muted small">Works once, for 1 hour ({timeLeftText(mc.expiresAt, now)}).</p>
                    {/if}
                  {:else if !moveError[c.id]}
                    <p class="muted small">Getting a command…</p>
                  {/if}
                  {#if moveError[c.id]}
                    <p class="field-error" role="alert">Couldn't get a command: {moveError[c.id]}</p>
                    <div><ActionButton action="retry" small onclick={() => void moveCommand(c)} /></div>
                  {/if}
                  {@render addressEditor(`move-${c.id}`)}
                {:else if open === 'uninstall' && platform}
                  <p class="hint">Takes the HOPS helper off {c.name}. Its HOPS actions folder and your scripts stay. {whereToRun(platform, true)}</p>
                  {@render uninstallCmd(platform, c.id)}
                  <p class="muted small">Then remove the computer here (Manage › Remove from HOPS): until you do, a copy of its old pairing still works.</p>
                {/if}
              </div>
            {/if}

            <div class="scripts-block" data-testid="scripts">
              {#if state === 'uninstalled'}
                <p class="notice">{uninstalledText(c, when)}</p>
              {:else if a?.error}
                <p class="field-error" role="alert">Couldn't get its scripts: {a.error}</p>
                <div><ActionButton action="retry" small busy={a.loading} onclick={() => void fetchActions(c.id)} /></div>
              {:else if a?.view}
                {@const v = a.view}
                {#if !v.listing}
                  <!-- Couldn't reach it: why, and no list (nothing old is shown as current). -->
                  <p class="notice">{v.problem}</p>
                  <div><ActionButton action="retry" small busy={a.loading} onclick={() => void fetchActions(c.id)} /></div>
                {:else}
                  {@const l = v.listing}
                  <div class="row">
                    {#if l.folderError}
                      <p class="field-error">{l.folderError}</p>
                    {:else if l.actions.length}
                      <p class="small muted">{plural(l.actions.length, 'script')} in <span class="path">{l.folder}</span>, as of {when(v.at)}</p>
                    {:else}
                      <p class="small muted">No scripts in <span class="path">{l.folder}</span> yet, as of {when(v.at)}</p>
                    {/if}
                    <!-- The computers update by themselves; a script put in the folder shows only when this is asked again. -->
                    <Button variant="secondary" size="small" icon="mdi:sync" loading={a.loading} ariaLabel="Refresh the scripts on {c.name}" onclick={() => void fetchActions(c.id)}>Refresh</Button>
                  </div>
                  {#if l.actions.length}
                    <ul class="chips" aria-label="Scripts on {c.name}">
                      {#each l.actions as s (s.file)}
                        <li class="chip" title={s.file}>{s.name}</li>
                      {/each}
                    </ul>
                  {/if}
                  {#if l.ignored.length}
                    <p class="small muted">Not used as scripts:</p>
                    <ul class="ignored" aria-label="Files not used on {c.name}">
                      {#each l.ignored as f (f.file)}
                        <li><span class="path">{f.file}</span>: {f.reason}</li>
                      {/each}
                    </ul>
                  {/if}
                {/if}
              {:else}
                <p class="small muted">Getting its scripts…</p>
              {/if}
            </div>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
</section>

<section aria-labelledby="add-heading" class="add">
  <!-- Folded to its button while the computer it just added shows its confirmation (Your computers). -->
  {#if !adding || (connected && !connectedGone)}
    {#if !noComputers}
      <h3 id="add-heading" class="sub-title">Add a computer</h3>
      <p class="muted small intro">
        Add a computer you want tiles to run scripts on. You'll copy one command and run it on that computer. It installs
        the HOPS helper, which starts with the computer and connects to HOPS. Nothing on that computer listens on the network.
      </p>
      <ActionButton action="add" label="Add a computer" busy={minting} onclick={startAdding} />
    {:else}
      <h3 id="add-heading" class="sr-only">Add a computer</h3>
    {/if}
  {:else}
    <div class="row-head spread">
      <h3 id="add-heading" class="sub-title">Add a computer</h3>
      {#if !connected}<ActionButton action="cancel" small onclick={stopAdding} />{/if}
    </div>
    <ol class="wiz">
      <li class="wstep">
        <span class="num done" aria-hidden="true">✓</span>
        <div class="row">
          <span class="field-label" id="os-label">It's a</span>
          <span class="filter-toggles" role="group" aria-labelledby="os-label">
            {#each PLATFORMS as p (p)}
              <button type="button" aria-pressed={os === p} onclick={() => (os = p)} disabled={!!connected}>{PLATFORM_LABEL[p]}</button>
            {/each}
          </span>
          <span class="small muted">computer</span>
        </div>
      </li>
      <li class="wstep">
        <span class="num" class:done={!!connected} aria-hidden="true">{connected ? '✓' : '2'}</span>
        <div class="wbody">
          {#if connected}
            <p class="muted small">Command used.</p>
          {:else}
            <p class="small where" data-testid="where">
              {whereToRun(os)}
            </p>
            {#if code}
              {@render httpWarning()}
              {@render command(installLine(os, savedAddress, code.code, folder), `${PLATFORM_LABEL[os]} command`, { expired: codeExpired, platform: os })}
              {#if savedFirst}
                <p class="muted small" role="status" data-saved-first>{savedAddressText(savedFirst)}</p>
              {/if}
              {#if codeExpired}
                <div class="banner warn" role="status">
                  <span>This command has expired. Commands work once, for 1 hour.</span>
                  <Button variant="primary" size="small" onclick={() => void newCommand()} loading={minting}>Get a new command</Button>
                </div>
              {:else}
                <p class="muted small">Works once, for 1 hour ({timeLeftText(code.expiresAt, now)}).</p>
              {/if}
            {:else if minting}
              <p class="muted small">Getting a command…</p>
            {/if}
            {#if codeError}
              <p class="field-error" role="alert">Couldn't get a command: {codeError}</p>
              <div><Button variant="secondary" size="small" onclick={() => void newCommand()} loading={minting}>Get a new command</Button></div>
            {/if}
            <details class="more" open={!!addressError || !savedAddress}>
              <summary>Options: a different scripts folder, or the address computers use for HOPS</summary>
              <label class="field">
                <span>Scripts folder on that computer (optional)</span>
                <input bind:value={folder} placeholder="Leave empty for ~/HOPS actions, or Documents\HOPS actions on Windows" aria-describedby="add-folder-hint" />
              </label>
              <p class="muted small" id="add-folder-hint">Type the whole path, such as /home/sam/scripts or C:\Scripts.</p>
              {@render addressEditor('add')}
            </details>
          {/if}
        </div>
      </li>
      <li class="wstep">
        <span class="num" class:done={everConnected} class:wait={!code || codeExpired} aria-hidden="true">{everConnected ? '✓' : '3'}</span>
        <div class="wbody">
          {#if connected}
            <!-- Shown here only once the computer has gone (removed): otherwise on its own entry above. -->
            <div class="connected-note">
              <PanelClose onclick={stopAdding} />
              {#if everConnected}
                <p class="okmsg" role="status"><b>"{connected.name}" was connected.</b></p>
                <p class="small muted">"{connected.name}" has since been removed from HOPS. Its command was used, so it no longer works: to add it again, choose Add another computer.</p>
              {:else}
                <p class="notice" role="status">"{connected.name}" was added, then removed from HOPS before its helper connected. If you didn't remove it, the install probably failed: look at what it said on that computer. Its command was used, so it no longer works: to add it again, choose Add another computer.</p>
              {/if}
              <div class="buttons">
                <ActionButton action="add" small label="Add another computer" onclick={startAdding} />
              </div>
            </div>
          {:else if code && !codeExpired}
            <p class="row small waiting" role="status">
              <span class="spin" aria-hidden="true"></span>
              <b>Waiting for the computer to connect…</b>
            </p>
            <p class="muted small">This usually takes under a minute after you press Enter. If the command shows an error on that computer, it says what went wrong there. If it has connected already, it shows in Your computers above.</p>
          {:else}
            <p class="muted small">HOPS waits here for the computer to connect.</p>
          {/if}
        </div>
      </li>
    </ol>
  {/if}
</section>

{#if removing}
  {@const r = removing}
  <!-- The one in-use question (icons and pictures ask it the same way): the tiles, each with Locate. Refused: a
       computer a tile uses can't be removed (owner ruling 1.8), so it says what to do, with no Remove anyway. -->
  <InUseDeleteDialog
    id="computer-in-use"
    title={`Can't remove "${r.computer.name}" from HOPS yet`}
    places={r.places.map((p) => ({ label: p.label, usage: { key: p.key, kind: 'tile', name: p.label, path: '', locate: p.locate } }))}
    afterText=""
    refused={removeRefused(r.places.length + r.more)}
    more={r.more}
    moreWhat="tile"
    note={r.note}
    oncancel={() => (removing = null)}
  />
{/if}

<style>
  .hint {
    margin: 0;
  }
  .small {
    font-size: var(--font-small);
  }
  .muted {
    color: var(--text-secondary);
  }
  p {
    margin: 0;
  }
  section {
    margin-top: 1.5rem;
  }
  /* Beside its note on one row: the row keeps the gap below. */
  .row-head .sub-title {
    margin: 0;
  }
  .path {
    font-family: var(--font-mono);
    overflow-wrap: anywhere;
  }
  /* How it works */
  .how {
    list-style: none;
    margin: 0.75rem 0 0;
    padding: 0;
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 0.6rem;
  }
  .how li {
    display: grid;
    gap: 0.2rem;
    padding: 0.6rem 0.75rem;
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    background: var(--bg-secondary);
    font-size: var(--font-small);
  }
  .how b {
    font-size: var(--font-tiny);
    letter-spacing: 0.04em;
    text-transform: uppercase;
    color: var(--accent-text);
  }
  .row-head {
    display: flex;
    align-items: baseline;
    flex-wrap: wrap;
    gap: 0.5rem 1rem;
    margin-bottom: 0.75rem;
  }
  .row-head.spread {
    justify-content: space-between;
    align-items: center;
  }
  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
  }
  /* The computers under Your computers */
  .computers {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }
  .computer {
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    background: var(--bg-secondary);
    padding: 0.75rem 1rem;
    display: grid;
    gap: 0.6rem;
    min-width: 0;
  }
  /* The computer Add a computer just added: highlighted, with its confirmation. */
  .computer.just-connected {
    border-color: var(--color-success);
    box-shadow: 0 0 0 1px var(--color-success);
  }
  /* Blocks, not a grid, so its × floats at its top right, as on every other panel (PanelClose). Its first line stops
     beside the ×, never under it. */
  .connected-note {
    display: flow-root;
  }
  .connected-note > :global(:not([data-panel-close]) + *) {
    margin-top: 0.5rem;
  }
  .connected-note > .okmsg {
    display: flow-root;
  }
  /* The words wrap beside the spinner, never under it. */
  .connected-note > .waiting {
    flex-wrap: nowrap;
  }
  .computer-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
  }
  .who {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem 0.75rem;
    min-width: 0;
  }
  /* The name is an ordinary field (the global field look), with Cancel and Save beside it while
     what is typed isn't saved. */
  .name-form {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
    min-width: 0;
  }
  .name {
    font-weight: 700;
    min-width: 0;
    max-width: 100%;
  }
  .name-actions {
    display: inline-flex;
    flex-wrap: wrap;
    gap: 0.5rem;
  }
  .unsaved {
    color: var(--color-warning-text);
    font-weight: 600;
  }
  .dot {
    width: 0.7rem;
    height: 0.7rem;
    border-radius: 50%;
    flex: none;
    background: var(--text-secondary);
  }
  .dot-online {
    background: var(--color-success);
  }
  .dot-outdated {
    background: var(--color-warning);
  }
  .dot-removed {
    background: var(--color-error);
  }
  .pill {
    font-size: var(--font-tiny);
    font-weight: 600;
    padding: 0.05rem 0.6rem;
    border-radius: 999px;
    color: var(--text-secondary);
    border: 1px solid var(--border);
    background: var(--bg-primary);
  }
  .pill-online {
    color: var(--color-success-text);
    border-color: color-mix(in srgb, var(--color-success) 45%, transparent);
    background: color-mix(in srgb, var(--color-success) 14%, transparent);
  }
  .pill-outdated {
    color: var(--color-warning-text);
    border-color: color-mix(in srgb, var(--color-warning) 45%, transparent);
    background: color-mix(in srgb, var(--color-warning) 14%, transparent);
  }
  .pill-removed {
    color: var(--color-error-text);
    border-color: color-mix(in srgb, var(--color-error) 45%, transparent);
  }
  .facts {
    color: var(--text-secondary);
    font-size: var(--font-small);
    overflow-wrap: anywhere;
  }
  .facts b {
    color: var(--text-primary);
  }
  /* Manage */
  .manage {
    position: relative;
    margin-left: auto; /* at the right on a line of its own too, so its menu (which opens leftwards) stays in the window */
  }
  :global(.manage-btn) {
    display: inline-flex;
    align-items: center;
    gap: 0.2rem;
    padding: 0.3rem 0.7rem;
    font-size: var(--font-small);
  }
  .menu {
    position: absolute;
    right: 0;
    top: calc(100% + 0.3rem);
    z-index: 5;
    width: min(20rem, 80vw);
    display: grid;
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    background: var(--bg-secondary);
    box-shadow: var(--shadow-lg);
    overflow: hidden;
  }
  .menu button {
    all: unset;
    box-sizing: border-box;
    cursor: pointer;
    display: grid;
    gap: 0.05rem;
    padding: 0.55rem 0.75rem;
    border-top: 1px solid var(--border);
  }
  .menu button:first-child {
    border-top: 0;
  }
  .menu button:hover,
  .menu button:focus-visible {
    background: var(--bg-tertiary);
  }
  .menu button:focus-visible {
    outline: 2px solid var(--text-primary); /* the accent is under 3:1 on this fill in some themes */
    outline-offset: -2px;
  }
  .menu .t {
    font-weight: 600;
    font-size: var(--font-small);
    color: var(--text-primary);
  }
  .menu .d {
    font-size: var(--font-tiny);
    color: var(--text-secondary);
  }
  .menu .danger .t {
    color: var(--color-error-text);
  }
  /* Blocks, not a grid, so the panel's × floats at its top right, as on every other panel (PanelClose). */
  .panel {
    display: flow-root;
    padding: 0.75rem;
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    background: var(--bg-primary);
    min-width: 0;
  }
  .panel > :global(:not([data-panel-close]) + *) {
    margin-top: 0.5rem;
  }
  .panel:focus {
    outline: none;
  }
  .banner {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem 0.75rem;
    padding: 0.5rem 0.75rem;
    border-radius: var(--radius-md);
    font-size: var(--font-small);
  }
  .banner.warn {
    color: var(--color-warning-text);
    border: 1px solid color-mix(in srgb, var(--color-warning) 45%, transparent);
    background: color-mix(in srgb, var(--color-warning) 12%, transparent);
  }
  .moved {
    margin: 0 0 0.75rem;
  }
  .notice {
    font-size: var(--font-small);
    color: var(--color-warning-text);
  }
  /* Scripts */
  .scripts-block {
    display: grid;
    gap: 0.35rem;
    min-width: 0;
  }
  .chips {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-wrap: wrap;
    gap: 0.35rem;
  }
  .chip {
    font-size: var(--font-small);
    padding: 0.05rem 0.6rem;
    border: 1px solid var(--border);
    border-radius: 999px;
    background: var(--bg-primary);
    overflow-wrap: anywhere;
  }
  .ignored {
    margin: 0;
    padding-left: 1.25rem;
    font-size: var(--font-small);
  }
  /* Commands */
  .cmd {
    display: flex;
    align-items: flex-start;
    gap: 0.5rem;
    min-width: 0;
  }
  .line {
    flex: 1;
    min-width: 0;
    display: block;
    padding: 0.4rem 0.6rem;
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    background: var(--bg-primary);
    font-size: var(--font-tiny);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    user-select: all;
  }
  .panel .line {
    background: var(--bg-secondary);
  }
  .expired .line {
    opacity: 0.5;
    text-decoration: line-through;
  }
  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
  }
  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    font-size: var(--font-small);
    color: var(--text-secondary);
  }
  /* Text uses the section's width (the settings width rule); an input keeps a sensible width. */
  .field input {
    max-width: 40rem;
  }
  /* Add a computer */
  .intro {
    margin: 0.4rem 0 0.75rem;
  }
  .wiz {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    gap: 0.9rem;
  }
  .wstep {
    display: grid;
    grid-template-columns: 1.75rem minmax(0, 1fr);
    gap: 0.6rem;
    align-items: start;
  }
  .wbody {
    display: grid;
    gap: 0.45rem;
    min-width: 0;
  }
  .num {
    width: 1.6rem;
    height: 1.6rem;
    border-radius: 50%;
    display: grid;
    place-items: center;
    font-weight: 700;
    font-size: var(--font-small);
    background: var(--accent-solid);
    color: var(--on-accent);
  }
  .num.done {
    background: var(--color-success-dark);
    color: #fff;
  }
  .num.wait {
    background: var(--bg-secondary);
    color: var(--text-secondary);
    border: 1px solid var(--border);
  }
  details.more summary {
    cursor: pointer;
    color: var(--text-secondary);
    font-size: var(--font-small);
  }
  details.more[open] {
    display: grid;
    gap: 0.5rem;
  }
  .okmsg {
    padding: 0.5rem 0.75rem;
    border-radius: var(--radius-md);
    color: var(--color-success-text);
    background: color-mix(in srgb, var(--color-success) 14%, transparent);
    font-size: var(--font-small);
  }
  .spin {
    flex: none;
    width: 0.9rem;
    height: 0.9rem;
    border-radius: 50%;
    border: 2px solid var(--border);
    border-top-color: var(--accent-solid);
    display: inline-block;
    animation: helper-spin 1s linear infinite;
  }
  @keyframes helper-spin {
    to {
      transform: rotate(360deg);
    }
  }
</style>
