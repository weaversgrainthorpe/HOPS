<script lang="ts">
  import { globalAnimations, animationsValue } from '$lib/settings/globalAnimations';
  import { onMount, onDestroy } from 'svelte';
  import { afterNavigate } from '$app/navigation';
  import Icon from '@iconify/svelte';
  import { pageUnsaved, setPageSave } from '$lib/stores/editSession';
  import Button from '$lib/components/shared/Button.svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import { toast } from '$lib/stores/toast';
  import { confirm } from '$lib/stores/confirmModal';
  import { listSettings, restartHops, type SettingDef, type SettingsRuntime } from '$lib/utils/api';
  import { saveGlobalSetting } from '$lib/stores/config';
  import { bytesToMBText, formatMB, parseMBInput } from '$lib/utils/uploadLimits';
  import { splitHours, parseHoursDays, formatHours, type HourUnit } from '$lib/utils/hoursDays';
  import {
    groupSettings,
    settingLabel,
    DASHBOARD_DEFAULT_KEYS,
    RESTART_BADGE,
    RESTART_TOOLTIP
  } from '$lib/settings/globalGroups';
  import { SETTING_UNITS, unitText, bigAmount, parseAmount, zeroOffOnAmount } from '$lib/settings/units';
  import { globalNav, jumpToGroup, onGroupLinkClick, watchGroups, GROUP_JUMP_EVENT } from '$lib/settings/globalNav';
  import { waitForRestart, waitForAddress, addressAfterRestart, originAt, OTHER_RESTART_WAYS } from '$lib/settings/restartHops';

  // Settings › Global settings. The settings shell shows this page only once signed in
  // with no pending password change (the server refuses the rest until then), so it loads the
  // settings as soon as it opens.

  let settings = $state<SettingDef[]>([]);
  // What the running server uses: its port and where it listens, a container, --host, a start that fell back.
  let runtime = $state<SettingsRuntime>({});
  // HOPS runs in a Docker/Podman container: its port is set by the container's port mapping.
  let inContainer = $derived(runtime.container === true);
  let drafts = $state<Record<string, string>>({});
  let savingKey = $state<string | null>(null);
  let perKeyError = $state<Record<string, string>>({});
  let loadError = $state('');
  let loading = $state(true);

  // The settings in their logical groups: ONE table, in globalGroups.ts. A key the table
  // doesn't know yet is shown in "Other", last — never hidden.
  let grouped = $derived(groupSettings(settings));

  // A collapsed group (Advanced) shows its settings once opened: by its own button, a link to it or a
  // deep link (#advanced).
  let opened = $state<Record<string, boolean>>({});
  const isOpen = (g: { id: string; collapsed?: boolean }) => !g.collapsed || !!opened[g.id];

  // The sidebar's sub-list (and this page's phone chips) link to the groups. The saved Animations
  // choice decides whether a link glides or jumps.
  let groupLinks = $derived(grouped.map((g) => ({ id: g.id, label: g.label })));
  let groupKey = $derived(groupLinks.map((g) => g.id).join(' '));
  let savedAnimations = $derived(settings.find((s) => s.key === 'display.animations')?.value);
  $effect(() => {
    const links = groupLinks;
    const animations = savedAnimations;
    // Pages outside a dashboard follow the saved choice at once (Settings › HOPS helpers).
    const known = animationsValue(animations);
    if (known) globalAnimations.set(known);
    globalNav.update((s) => ({
      groups: links,
      active: s.active && links.some((g) => g.id === s.active) ? s.active : (links[0]?.id ?? null),
      animations
    }));
  });
  onDestroy(() => globalNav.set({ groups: [], active: null }));

  // Once the groups are drawn: a deep link (#uploads) moves to its group, and the group in view is
  // highlighted as the page scrolls. Re-run only when the set of groups changes, not on each save.
  let groupsEl = $state<HTMLElement | null>(null);
  let chipsEl = $state<HTMLElement | null>(null);
  let deepLinked = false;
  $effect(() => {
    void groupKey;
    void navbarH;
    const el = groupsEl;
    if (!el) return;
    const sections = Array.from(el.querySelectorAll<HTMLElement>(':scope > section.group'));
    // A link to a collapsed group (the sidebar, a chip, another page) opens it.
    const onJump = (e: Event) => {
      const id = (e.currentTarget as HTMLElement).id;
      if (!opened[id]) opened[id] = true;
    };
    for (const s of sections) s.addEventListener(GROUP_JUMP_EVENT, onJump);
    if (!deepLinked) {
      deepLinked = true;
      const hash = decodeURIComponent(location.hash.slice(1));
      if (hash && sections.some((s) => s.id === hash)) jumpToGroup(hash, { updateHash: false, behaviour: 'auto' });
    }
    const stop = watchGroups(sections, coveredTop());
    return () => {
      for (const s of sections) s.removeEventListener(GROUP_JUMP_EVENT, onJump);
      stop();
    };
  });

  // The sticky navbar's height: the chip row sits under it, and a group's heading comes in below it.
  let navbarH = $state(0);
  onMount(() => {
    const nav = document.querySelector('nav.navbar');
    if (!(nav instanceof HTMLElement) || typeof ResizeObserver === 'undefined') return;
    const ro = new ResizeObserver(() => (navbarH = nav.getBoundingClientRect().height));
    ro.observe(nav);
    return () => ro.disconnect();
  });

  // How much of the window's top is covered: the navbar, and on phones the sticky chip row.
  function coveredTop(): number {
    let top = navbarH;
    if (chipsEl && getComputedStyle(chipsEl).display !== 'none') top += chipsEl.getBoundingClientRect().height;
    return top + 8;
  }

  // On phones, keep the highlighted chip in view inside its row (the row scrolls sideways).
  $effect(() => {
    const id = $globalNav.active;
    const row = chipsEl;
    if (!row || !id || getComputedStyle(row).display === 'none') return;
    const chip = row.querySelector<HTMLElement>(`a[data-group="${CSS.escape(id)}"]`);
    if (!chip) return;
    const left = chip.offsetLeft - (row.clientWidth - chip.offsetWidth) / 2;
    row.scrollTo?.({ left: Math.max(0, left), behavior: 'auto' });
  });

  onMount(() => {
    void loadSettings();
  });

  async function loadSettings() {
    loading = true;
    loadError = '';
    try {
      const { settings: list, runtime: rt } = await listSettings();
      settings = list;
      runtime = rt ?? {};
      drafts = Object.fromEntries(list.map((s) => [s.key, shown(s, s.value)]));
      units = Object.fromEntries(list.filter(isHoursDays).map((s) => [s.key, splitHours(onValue(s, s.value)).unit]));
      ticked = Object.fromEntries(list.filter(isZeroOff).map((s) => [s.key, Number(s.value) > 0]));
    } catch (e) {
      loadError = e instanceof Error ? e.message : 'Failed to load settings';
    } finally {
      loading = false;
    }
  }

  /**
   * After a save that applies after a restart: read again, from the server, what is in use and what
   * waits for a restart (the banner and the rows' notes), leaving every typed edit as it is.
   */
  async function refreshServerState() {
    try {
      const { settings: list, runtime: rt } = await listSettings();
      const fresh = new Map(list.map((s) => [s.key, s]));
      settings = settings.map((s) => {
        const f = fresh.get(s.key);
        return f ? { ...s, inUse: f.inUse, pendingRestart: f.pendingRestart } : s;
      });
      runtime = rt ?? {};
    } catch (e) {
      // Saved, but the banner can't be brought up to date: said, never a banner that silently lags.
      toast.error(`Saved, but couldn't read which settings wait for a restart: ${e instanceof Error ? e.message : 'the request failed'}. Reload the page.`);
    }
  }

  // --- byte-size settings: stored in bytes, shown and typed in MB ---

  // What the input shows for a stored value: MB for byte sizes, the value itself otherwise.
  function shown(s: SettingDef, value: string): string {
    if (isHoursDays(s)) return String(splitHours(onValue(s, value)).amount);
    if (isZeroOff(s)) return onValue(s, value);
    return s.type === 'bytes' ? bytesToMBText(value) : value;
  }

  // --- settings where 0 means off: a tick box turns it on; the amount shows (and counts) only when ticked ---
  // Unticked is stored as 0 (the server's rule is unchanged). A stored 0 shows an unticked box with the
  // amount waiting behind it, so ticking it on offers something sensible: the setting's own default if
  // that is not 0 (edit mode: 15 minutes), else 1 (the smallest amount it can have: 1 hour, 1 day).
  // The server's registry says which settings these are (`zeroOff`); never inferred from `min`.
  const isZeroOff = (s: SettingDef) => s.zeroOff === true;
  let ticked = $state<Record<string, boolean>>({});
  const onValue = (s: SettingDef, value: string) => (isZeroOff(s) && Number(value) === 0 ? String(zeroOffOnAmount(s)) : value);
  /** The tick box was changed: ticking on with no usable amount typed offers the sensible one again. */
  function onTick(s: SettingDef) {
    if (!ticked[s.key] || numOf(drafts[s.key]) > 0) return;
    drafts[s.key] = shown(s, '0');
    if (isHoursDays(s)) units[s.key] = splitHours(onValue(s, '0')).unit;
  }
  /** A typed number, NaN when empty (a cleared number box binds null, which Number() would turn into 0). */
  function numOf(raw: unknown): number {
    return raw === null || raw === undefined || String(raw).trim() === '' ? NaN : Number(raw);
  }

  // --- hours-or-days settings: stored in hours, set as a number with an hours/days selector ---
  const HOURS_DAYS_KEYS = new Set(['status.dead_after_hours', 'auth.session_idle_hours', 'auth.session_lifetime_hours']);
  function isHoursDays(s: SettingDef): boolean {
    return HOURS_DAYS_KEYS.has(s.key);
  }
  let units = $state<Record<string, HourUnit>>({});
  // The number the row would save (hours for an hours-or-days setting; 0 when unticked), or NaN when
  // what's typed isn't a number.
  function draftNum(s: SettingDef): number {
    if (isZeroOff(s) && !ticked[s.key]) return 0;
    const n = numOf(drafts[s.key]);
    // Ticked with no real amount is an edit still to be refused on Save (never "same as the stored 0").
    if (isZeroOff(s) && !(n > 0)) return NaN;
    return isHoursDays(s) && (units[s.key] ?? 'hours') === 'days' ? n * 24 : n;
  }
  const compareAsNumber = (s: SettingDef) => isHoursDays(s) || isZeroOff(s);
  function setShown(s: SettingDef, value: string) {
    drafts[s.key] = shown(s, value);
    if (isHoursDays(s)) units[s.key] = splitHours(onValue(s, value)).unit;
    if (isZeroOff(s)) ticked[s.key] = Number(value) > 0;
  }

  // The notice for a value clamped on load (the stored value was outside the new bounds).
  function adjustmentNotice(s: SettingDef): string {
    if (!s.adjustedFrom) return '';
    const from = Number(s.adjustedFrom);
    const to = Number(s.value);
    return from > to
      ? `Lowered from ${formatMB(from)} to the new maximum ${formatMB(to)}.`
      : `Raised from ${formatMB(from)} to the new minimum ${formatMB(to)}.`;
  }

  // The words of each choice, in the order the server lists them.
  const optionLabels: Record<string, Record<string, string>> = {
    'display.animations': { on: 'On', off: 'Off', always: 'Always' },
    'log.level': { debug: 'Debug (everything)', info: 'Info (normal)', warn: 'Warn (problems only)', error: 'Error (failures only)' },
    'server.listen': { all: 'Every network connection', local: 'This computer only (a proxy on the same machine)' }
  };
  const optionLabel = (s: SettingDef, v: string) => optionLabels[s.key]?.[v] ?? v;
  // A bool's words beside its checkbox.
  const boolWord = (on: boolean) => (on ? 'On' : 'Off');
  const COMPOSE_STEP =
    'then, in a terminal on the Docker host, in the folder that holds docker-compose.yml, run docker compose up -d to recreate the container';
  const CONTAINER_PORT_NOTE =
    `HOPS is running in a Docker or Podman container, so the port you open it on is set by the container's port mapping, not here (inside the container HOPS always uses 8080). To use another port, change the ports: line in docker-compose.yml, for example "3000:8080" for port 3000, ${COMPOSE_STEP}.`;
  const CONTAINER_LISTEN_NOTE =
    `HOPS is running in a Docker or Podman container, so who can reach it is set by the container's port mapping, not here. To let only this computer reach it (a reverse proxy on the host), change the ports: line in docker-compose.yml to "127.0.0.1:8080:8080", ${COMPOSE_STEP}.`;
  const REDUCED_MOTION_NOTE = 'Your device asks for reduced motion — animations are off on this device';
  let reducedMotion = $state(false);
  onMount(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return;
    const mq = window.matchMedia('(prefers-reduced-motion: reduce)');
    reducedMotion = mq.matches;
    const onChange = () => (reducedMotion = mq.matches);
    mq.addEventListener?.('change', onChange);
    return () => mq.removeEventListener?.('change', onChange);
  });

  /** A row HOPS doesn't let you change here, and why (shown on the row); '' when it can be changed. */
  function readOnlyWhy(s: SettingDef): string {
    if (s.key === 'server.port' && inContainer) return CONTAINER_PORT_NOTE;
    if (s.key === 'server.listen' && inContainer) return CONTAINER_LISTEN_NOTE;
    if (s.key === 'server.listen' && runtime.hostOverride)
      return `HOPS was started with --host ${runtime.hostOverride}, which decides where it listens, so this has no effect. To choose here, remove --host ${runtime.hostOverride} from the command that starts HOPS (for a service: its service file, e.g. sudo systemctl edit hops on Linux), then restart HOPS.`;
    return '';
  }

  let adjustedSettings = $derived(settings.filter((s) => s.adjustedFrom));
  // Saved settings the running HOPS doesn't use yet (from the server, so a reload keeps them).
  let pendingRestart = $derived(settings.filter((s) => s.restartRequired && s.pendingRestart));
  // The saved port or Listen on differs from the one in use: HOPS answers elsewhere after the restart.
  let savedPort = $derived(Number(settings.find((s) => s.key === 'server.port')?.value));
  // The saved port differs from the one in use: after the restart HOPS answers on another port.
  let portMoves = $derived(pendingRestart.some((s) => s.key === 'server.port'));
  let listenMoves = $derived(pendingRestart.some((s) => s.key === 'server.listen'));

  function isDirty(s: SettingDef): boolean {
    // A clamped value is saved to acknowledge it, so its Save stays available.
    if (compareAsNumber(s)) return draftNum(s) !== Number(s.value) || !!s.adjustedFrom;
    return String(drafts[s.key]) !== shown(s, s.value) || !!s.adjustedFrom;
  }

  /**
   * A row the user has changed and not saved. A value adjusted on load (isDirty's adjustedFrom) is not
   * one: nothing typed would be lost by leaving.
   */
  function edited(s: SettingDef): boolean {
    if (compareAsNumber(s)) return draftNum(s) !== Number(s.value);
    return String(drafts[s.key]) !== shown(s, s.value);
  }
  const anyEdited = $derived(settings.some(edited));

  // Edited rows join the editor's leave guard (the layout's beforeNavigate and beforeunload
  // handlers): leaving asks Save / Discard / Stay, and a reload or close gets the browser's prompt.
  $effect(() => {
    pageUnsaved.set(anyEdited);
  });
  // The leave prompt's Save is each edited row's own Save; it goes on only when every one saved (a
  // refused row keeps its edit and shows why, as always).
  const disposePageSave = setPageSave(async () => {
    for (const s of settings.filter(edited)) await save(s);
    return !settings.some(edited);
  });
  onDestroy(() => {
    pageUnsaved.set(false);
    disposePageSave(); // only if it is still this page's (the next page may have registered its own)
  });
  // Leaving clears the flag; a navigation that keeps this page open sets it again.
  afterNavigate(() => pageUnsaved.set(anyEdited));

  async function save(s: SettingDef) {
    perKeyError[s.key] = '';
    const raw: unknown = drafts[s.key];
    const switchedOff = isZeroOff(s) && !ticked[s.key];
    if (!switchedOff && usesNumberInput(s) && (raw === null || raw === undefined || String(raw).trim() === '' || !Number.isFinite(Number(raw)))) {
      // A cleared number input binds null: refused here, never sent as "null".
      perKeyError[s.key] = 'Enter a number';
      return;
    }
    // A number input binds a number: compare and store the text, or the row stays "unsaved".
    let value = String(raw);
    if (s.type === 'bytes') {
      // Refused here, not sent: below 1 MB, empty or not a number (the server checks too).
      const parsed = parseMBInput(value, { min: s.min, max: s.max });
      if (!parsed.ok) {
        perKeyError[s.key] = parsed.error;
        return;
      }
      value = String(parsed.bytes);
    }
    if (switchedOff) {
      value = '0'; // unticked = off, stored as 0
    } else if (isHoursDays(s)) {
      const parsed = parseHoursDays(value, units[s.key] ?? 'hours', { min: s.min, max: s.max });
      if (!parsed.ok) {
        perKeyError[s.key] = parsed.error;
        return;
      }
      value = String(parsed.hours);
    } else if (isZeroOff(s)) {
      // Ticked: a real amount, not 0 (that is what the box is for).
      const parsed = parseAmount(value, { max: s.max });
      if (!parsed.ok) {
        perKeyError[s.key] = parsed.error;
        return;
      }
      value = String(parsed.value);
    }
    savingKey = s.key;
    try {
      // Also re-reads what depends on the global values (status-check levels, notices, badges).
      await saveGlobalSetting(s.key, value);
      // Update the in-memory record so the dirty indicator clears.
      settings = settings.map((x) => (x.key === s.key ? { ...x, value, adjustedFrom: undefined } : x));
      setShown(s, value);
      // What waits for a restart is the server's to say (it survives a reload).
      if (s.restartRequired) await refreshServerState();
      toast.success(`Saved ${labelFor(s.key)}.`);
    } catch (e) {
      const msg = e instanceof Error ? e.message : 'Save failed';
      perKeyError[s.key] = msg;
      toast.error(msg);
    } finally {
      savingKey = null;
    }
  }

  // The plain number input: every type without its own control (below).
  function usesNumberInput(s: SettingDef): boolean {
    if ((s.type === 'log_level' || s.type === 'enum') && s.enum) return false;
    return s.type !== 'bool' && s.type !== 'cidr_list' && s.type !== 'bytes';
  }

  /** A fixed unit shown after the box ("hours", "backups"), or undefined for a setting without one. */
  const fixedUnit = (s: SettingDef) => SETTING_UNITS[s.key];
  /** A number with its unit for the Default / limits line, big values in a bigger unit: "1 day". Off for a 0 that means off. */
  function numberWithUnit(s: SettingDef, n: number): string {
    if (isZeroOff(s) && n === 0) return 'Off';
    const u = fixedUnit(s);
    return u ? bigAmount(u, n) : String(n);
  }
  /** The value a restart setting is in use with, in the row's own words ("8080", "Every network connection", "2 minutes"). */
  function inUseText(s: SettingDef): string {
    const v = s.inUse ?? '';
    if (s.enum) return optionLabel(s, v);
    if (s.type === 'cidr_list') {
      const list = parseCidrList(v);
      return list.length ? list.join(', ') : 'none';
    }
    if (s.type === 'bytes') return formatMB(Number(v));
    return numberWithUnit(s, Number(v));
  }

  function reset(s: SettingDef) {
    setShown(s, s.value);
    perKeyError[s.key] = '';
  }

  function resetToDefault(s: SettingDef) {
    setShown(s, s.default);
    perKeyError[s.key] = '';
  }

  // The row's human label: one table, in globalGroups.ts.
  const labelFor = settingLabel;

  /** A number box as wide as the longest value it may hold, plus room for padding and the spinner. */
  function numberWidth(s: SettingDef): string {
    // With no largest value to go by, leave room for six digits.
    const floor = s.max ? 3 : 6;
    const digits = Math.max(String(s.max ?? '').length, String(s.min ?? '').length, String(s.default ?? '').length, floor);
    return `calc(${digits}ch + 3.5rem)`;
  }

  // --- Restart HOPS ---

  type RestartState =
    | { phase: 'idle' }
    | { phase: 'restarting' }
    | { phase: 'done'; text: string }
    | { phase: 'moved'; href: string }
    | { phase: 'unseen'; href: string; oldHref: string; port: number }
    | { phase: 'failed'; text: string };
  let restart = $state<RestartState>({ phase: 'idle' });
  let restartBusy = $derived(restart.phase === 'restarting');

  async function restartNow() {
    const newAddress = portMoves && Number.isFinite(savedPort) ? addressAfterRestart(location, savedPort) : '';
    const ok = await confirm({
      title: 'Restart HOPS?',
      message:
        'HOPS stops and starts again, which takes a few seconds; dashboards open in other browsers reconnect by themselves. ' +
        (pendingRestart.length
          ? `Then it uses what you saved: ${pendingRestart.map((s) => labelFor(s.key)).join(', ')}.`
          : 'Nothing is waiting for a restart, so nothing changes.') +
        (newAddress ? ` HOPS should then answer at ${newAddress}: this page checks, and shows that link.` : ''),
      confirmText: 'Restart HOPS',
      confirmStyle: 'warning'
    });
    if (!ok) return;
    restart = { phase: 'restarting' };
    let bootId: string;
    try {
      bootId = (await restartHops()).bootId;
    } catch (e) {
      restart = { phase: 'failed', text: `HOPS didn't restart: ${e instanceof Error ? e.message : 'the request failed'}. Nothing changed.` };
      toast.error(restart.text);
      return;
    }
    // A new port: wait for whichever answers first, the new address (its restart probe picture, which only a
    // new start of HOPS serves) or this one (HOPS had to go back to the last port that worked). Never
    // "answers" without seeing it.
    let seenAtNew = false;
    let doneHere = false;
    const [outcome] = await Promise.all([
      waitForRestart(bootId, { stopped: () => seenAtNew }).then((o) => ((doneHere = o.ok), o)),
      newAddress
        ? waitForAddress(originAt(location, savedPort), bootId, { stopped: () => doneHere }).then((ok) => (seenAtNew = ok))
        : Promise.resolve(false)
    ]);
    if (seenAtNew && !outcome.ok) {
      restart = { phase: 'moved', href: newAddress };
      toast.success('HOPS restarted and answers at its new address.');
    } else if (outcome.ok) {
      await loadSettings();
      const still = settings.filter((s) => s.restartRequired && s.pendingRestart);
      restart = still.length
        ? { phase: 'failed', text: `HOPS restarted, but ${still.map((s) => labelFor(s.key)).join(', ')} still isn't in use: see the notice at the top of this page.` }
        : { phase: 'done', text: 'HOPS restarted. Everything you saved is now in use.' };
      if (restart.phase === 'done') toast.success(restart.text);
      else toast.error(restart.text);
    } else if (newAddress) {
      // Not seen anywhere: this browser may not reach the new port (a proxy in between), or HOPS didn't start.
      restart = { phase: 'unseen', href: newAddress, oldHref: `${location.origin}/settings/global`, port: savedPort };
      toast.error("HOPS hasn't been seen answering since the restart: see Restart HOPS.");
    } else {
      restart = {
        phase: 'failed',
        text:
          "HOPS hasn't answered for a minute. It may still be starting, or it couldn't start itself again: restart it the way you installed it (Other ways to restart HOPS, below), then reload this page." +
          (listenMoves ? ' If you chose This computer only, this browser can no longer reach HOPS directly: open it through your reverse proxy.' : '')
      };
      toast.error(restart.text);
    }
  }

  // --- cidr_list list-builder ---

  // Parse a JSON string array safely. Returns [] for empty/invalid input
  // so the UI can always render a list rather than crash on bad state.
  function parseCidrList(raw: string): string[] {
    if (!raw) return [];
    try {
      const v = JSON.parse(raw);
      return Array.isArray(v) ? v.filter((x) => typeof x === 'string') : [];
    } catch {
      return [];
    }
  }

  // Permissive client-side CIDR check — IPv4 dotted-quad/prefix or
  // IPv6-ish hex/colons/prefix. The server runs strict net.ParseCIDR on
  // save, so this is just a quick UX gate to catch obvious typos.
  function looksLikeCidr(s: string): boolean {
    const v = s.trim();
    if (!v) return false;
    if (/^(\d{1,3}\.){3}\d{1,3}\/(3[0-2]|[12]?\d)$/.test(v)) return true;
    if (/^[0-9a-fA-F:]+\/(12[0-8]|1[01]\d|\d{1,2})$/.test(v)) return true;
    return false;
  }

  // Per-key state for the "add an address" input field. Keyed by setting key so
  // multiple cidr_list settings (currently just one) don't collide.
  let cidrDrafts = $state<Record<string, string>>({});
  let cidrInputErrors = $state<Record<string, string>>({});

  function addCidr(s: SettingDef) {
    const candidate = (cidrDrafts[s.key] ?? '').trim();
    if (!candidate) return;
    if (!looksLikeCidr(candidate)) {
      cidrInputErrors[s.key] = 'Type an address with a range, e.g. 192.168.1.5/32.';
      return;
    }
    const current = parseCidrList(drafts[s.key]);
    if (current.includes(candidate)) {
      cidrInputErrors[s.key] = 'Already in the list.';
      return;
    }
    drafts[s.key] = JSON.stringify([...current, candidate]);
    cidrDrafts[s.key] = '';
    cidrInputErrors[s.key] = '';
  }

  function removeCidr(s: SettingDef, value: string) {
    const current = parseCidrList(drafts[s.key]);
    drafts[s.key] = JSON.stringify(current.filter((v) => v !== value));
  }

  function handleCidrKeydown(e: KeyboardEvent, s: SettingDef) {
    if (e.key === 'Enter') {
      e.preventDefault();
      addCidr(s);
    }
  }
</script>

<h2 class="section-title">Global settings</h2>
{#if !loading && !loadError && grouped.length > 0}
  <!-- Phones: the groups as a chip row at the top of the page; wider, the sidebar lists them. -->
  <nav class="group-chips" aria-label="Setting groups" bind:this={chipsEl} style:--chips-top={navbarH ? `${navbarH}px` : undefined}>
    {#each grouped as g (g.id)}
      <a
        class="group-chip"
        href={`/settings/global#${g.id}`}
        data-group={g.id}
        aria-current={$globalNav.active === g.id ? 'location' : undefined}
        onclick={(e) => onGroupLinkClick(e, g.id)}
      >{g.label}</a>
    {/each}
  </nav>
{/if}
<p class="lede">
  Changes apply as soon as you save, except those marked
  <span class="badge badge--warning badge--pill" title={RESTART_TOOLTIP}><Icon icon="mdi:restart" width="12" /> {RESTART_BADGE}</span>:
  they apply the next time HOPS starts (use Restart HOPS below). Each dashboard can choose its own status checks, edit-mode
  time and folder backgrounds in its settings; these are the defaults.
</p>

{#if runtime.fallbackText}
  <div class="fallback-banner" role="alert" data-testid="listen-fallback">
    <Icon icon="mdi:alert-outline" width="20" />
    <div>{runtime.fallbackText}</div>
  </div>
{/if}

{#if !loading && !loadError}
  <section class="restart-panel" class:pending={pendingRestart.length > 0} aria-labelledby="restart-heading" data-testid="restart-panel">
    <Icon icon="mdi:restart" width="20" />
    <div class="restart-panel-text">
      <strong id="restart-heading" class="restart-heading">Restart HOPS</strong>
      {#if pendingRestart.length > 0}
        <p role="status" data-testid="restart-banner">
          <strong>{RESTART_BADGE}:</strong> {pendingRestart.map((s) => labelFor(s.key)).join(', ')}. HOPS keeps using the old {pendingRestart.length === 1 ? 'value' : 'values'} until it restarts.
        </p>
      {:else}
        <p data-testid="restart-banner-empty">Nothing you saved is waiting for a restart.</p>
      {/if}
      <div class="restart-actions">
        <Button variant={pendingRestart.length > 0 ? 'warning' : 'secondary'} icon="mdi:restart" loading={restartBusy} onclick={restartNow}>
          Restart HOPS
        </Button>
        {#if restart.phase === 'restarting'}
          <span role="status" data-testid="restart-status">Restarting HOPS… waiting for it to answer again.</span>
        {:else if restart.phase === 'done'}
          <span role="status" class="ok" data-testid="restart-status">{restart.text}</span>
        {:else if restart.phase === 'moved'}
          <span role="status" class="ok" data-testid="restart-status">
            HOPS restarted and now answers at its new address: <a href={restart.href}>{restart.href}</a>. Open it, and update your
            bookmarks.
          </span>
        {:else if restart.phase === 'unseen'}
          <span role="alert" class="error" data-testid="restart-status">
            HOPS should now answer at <a href={restart.href}>{restart.href}</a>, but this page hasn't seen it answer there or here
            for a minute. 1. Open that link. 2. If it doesn't open, open <a href={restart.oldHref}>{restart.oldHref}</a>: HOPS may
            have gone back to its old port, and says why at the top of this page. 3. If neither opens, either something between
            this browser and HOPS blocks port {restart.port}, or HOPS didn't start again. A firewall: on the HOPS computer, sudo ufw
            status lists the allowed ports; sudo ufw allow {restart.port} opens it (on Windows, allow it in Windows Defender
            Firewall). A reverse proxy: change it to forward to port {restart.port}. If neither applies, restart HOPS the way
            you installed it (Other ways to restart HOPS, below), then open the first link.
          </span>
        {:else if restart.phase === 'failed'}
          <span role="alert" class="error" data-testid="restart-status">{restart.text}</span>
        {/if}
      </div>
      <details class="other-ways">
        <summary>Other ways to restart HOPS</summary>
        <ul>
          {#each OTHER_RESTART_WAYS as w (w.how)}
            <li>{w.how}: <code>{w.command}</code></li>
          {/each}
        </ul>
      </details>
    </div>
  </section>
{/if}

{#if adjustedSettings.length > 0}
  <div class="adjusted-banner" role="status">
    <Icon icon="mdi:information-outline" width="20" />
    <div>
      <strong>Some stored limits were outside the allowed range and have been changed. Save each one to confirm.</strong>
      <ul>
        {#each adjustedSettings as s (s.key)}
          <li>{labelFor(s.key)}: {adjustmentNotice(s)}</li>
        {/each}
      </ul>
    </div>
  </div>
{/if}

{#if loading}
  <p class="muted">Loading…</p>
{:else if loadError}
  <p class="error">Failed to load settings: {loadError}</p>
{:else}
  <div class="groups" bind:this={groupsEl} style:--chips-top={navbarH ? `${navbarH}px` : undefined}>
  {#each grouped as g (g.id)}
    <section class="group" id={g.id} aria-labelledby={`group-${g.id}-heading`}>
      <h3 id={`group-${g.id}-heading`} tabindex="-1" data-group-heading>{g.label}</h3>
      {#if g.collapsed}
        <button
          type="button"
          class="group-toggle"
          aria-expanded={isOpen(g)}
          aria-controls={`group-${g.id}-rows`}
          onclick={() => (opened[g.id] = !isOpen(g))}
        >
          <Icon icon={isOpen(g) ? 'mdi:chevron-up' : 'mdi:chevron-down'} width="18" />
          {isOpen(g) ? `Hide the ${g.items.length} advanced settings` : `Show the ${g.items.length} advanced settings`}
        </button>
        {#if !isOpen(g)}
          <p class="muted collapsed-note">How long HOPS waits for browsers and keeps connections open. You shouldn't need to change these.</p>
        {/if}
      {/if}
      {#if isOpen(g)}
      <div class="rows" id={`group-${g.id}-rows`}>
        {#each g.items as s (s.key)}
          <div class="row" class:dirty={isDirty(s)} data-setting={s.key}>
            <div class="row-label">
              <!-- The badges sit beside the label, not in it: the control's name is the label alone. -->
              <div class="label-text">
                <label for={`setting-${s.key}`}>{labelFor(s.key)}</label>
                {#if s.restartRequired}
                  <span class="badge badge--warning badge--pill" title={RESTART_TOOLTIP}>
                    <Icon icon="mdi:restart" width="12" /> {RESTART_BADGE}
                  </span>
                {/if}
                {#if DASHBOARD_DEFAULT_KEYS.has(s.key)}
                  <span class="badge badge--info badge--pill" title="Each dashboard can choose its own in its settings; this is what a dashboard uses when it doesn't">Default for dashboards</span>
                {/if}
              </div>
              <div class="desc">{s.description}</div>
              {#if readOnlyWhy(s)}
                <p class="motion-note" role="note" data-testid={s.key === 'server.port' ? 'container-port-note' : `read-only-${s.key}`}>
                  <Icon icon={inContainer ? 'mdi:docker' : 'mdi:information-outline'} width="16" /> {readOnlyWhy(s)}
                </p>
              {/if}
              {#if s.key === 'display.animations' && drafts[s.key] === 'on' && reducedMotion}
                <p class="motion-note" role="status">
                  <Icon icon="mdi:information-outline" width="16" /> {REDUCED_MOTION_NOTE}
                </p>
              {/if}
              {#if s.pendingRestart && s.inUse !== undefined}
                <p class="pending-note" role="status" data-testid={`pending-${s.key}`}>
                  Saved. HOPS still uses {inUseText(s)} until it restarts.
                </p>
              {/if}
              <div class="meta">
                {#if isHoursDays(s)}
                  <span class="meta-defaults">Default <code>{formatHours(Number(s.default))}</code>{#if s.max} · can be set from {formatHours(s.min || 1)} up to {formatHours(s.max)}{/if}</span>
                {:else if fixedUnit(s) || isZeroOff(s)}
                  <span class="meta-defaults">Default <code>{numberWithUnit(s, Number(s.default))}</code>{#if s.max} · can be set from {numberWithUnit(s, isZeroOff(s) ? 1 : s.min || 1)} up to {numberWithUnit(s, s.max)}{/if}</span>
                {:else if s.type === 'bytes'}
                  <span class="meta-defaults">Default <code>{formatMB(Number(s.default))}</code>{#if s.max} · can be set from {formatMB(s.min || 0)} up to {formatMB(s.max)}{/if}</span>
                {:else if s.enum}
                  <span class="meta-defaults">Default <code>{optionLabel(s, s.default)}</code></span>
                {:else if s.type === 'bool'}
                  <span class="meta-defaults">Default <code>{boolWord(s.default === 'true')}</code></span>
                {:else if s.type === 'cidr_list'}
                  <span class="meta-defaults">Default <code>none</code></span>
                {:else}
                  <span class="meta-defaults">Default <code>{s.default}</code>{#if s.max} · can be set from {s.min || 0} to {s.max}{/if}</span>
                {/if}
              </div>
            </div>
            <div class="row-input">
              <div class="row-control">
              {#if isZeroOff(s)}
                <!-- 0 means off: a tick box turns it on, and only then the amount (and unit) show. -->
                <div class="zero-off">
                  <label class="bool-toggle">
                    <input
                      id={`setting-${s.key}`}
                      type="checkbox"
                      checked={ticked[s.key]}
                      onchange={(e) => {
                        ticked[s.key] = (e.currentTarget as HTMLInputElement).checked;
                        onTick(s);
                      }}
                    />
                    {boolWord(!!ticked[s.key])}
                  </label>
                  {#if ticked[s.key]}
                    {#if isHoursDays(s)}
                      <div class="mb-input">
                        <input
                          id={`setting-${s.key}-amount`}
                          type="text"
                          inputmode="decimal"
                          aria-label={`${labelFor(s.key)}: amount`}
                          bind:value={drafts[s.key]}
                        />
                        <select aria-label="Unit" data-unit-for={s.key} bind:value={units[s.key]}>
                          <option value="hours">hours</option>
                          <option value="days">days</option>
                        </select>
                      </div>
                    {:else}
                      <div class="mb-input">
                        <input
                          id={`setting-${s.key}-amount`}
                          type="number"
                          min="1"
                          max={s.max || undefined}
                          style:width={numberWidth(s)}
                          aria-label={`${labelFor(s.key)}: amount`}
                          aria-describedby={fixedUnit(s) ? `setting-${s.key}-unit` : undefined}
                          bind:value={drafts[s.key]}
                        />
                        {#if fixedUnit(s)}
                          <span class="mb-unit" id={`setting-${s.key}-unit`}>{unitText(fixedUnit(s)!, drafts[s.key])}</span>
                        {/if}
                      </div>
                    {/if}
                  {/if}
                </div>
              {:else if isHoursDays(s)}
                <div class="mb-input">
                  <input
                    id={`setting-${s.key}`}
                    type="text"
                    inputmode="decimal"
                    bind:value={drafts[s.key]}
                  />
                  <select aria-label="Unit" data-unit-for={s.key} bind:value={units[s.key]}>
                    <option value="hours">hours</option>
                    <option value="days">days</option>
                  </select>
                </div>
              {:else if (s.type === 'log_level' || s.type === 'enum') && s.enum}
                <select id={`setting-${s.key}`} bind:value={drafts[s.key]} disabled={!!readOnlyWhy(s)}>
                  {#each s.enum as opt (opt)}
                    <option value={opt}>{optionLabel(s, opt)}</option>
                  {/each}
                </select>
              {:else if s.type === 'bool'}
                <label class="bool-toggle">
                  <input
                    id={`setting-${s.key}`}
                    type="checkbox"
                    checked={drafts[s.key] === 'true'}
                    onchange={(e) => (drafts[s.key] = (e.currentTarget as HTMLInputElement).checked ? 'true' : 'false')}
                  />
                  {boolWord(drafts[s.key] === 'true')}
                </label>
              {:else if s.type === 'cidr_list'}
                <div class="cidr-builder">
                  {#each parseCidrList(drafts[s.key]) as cidr (cidr)}
                    <span class="cidr-chip">
                      <code>{cidr}</code>
                      <button
                        type="button"
                        class="cidr-remove"
                        title="Remove {cidr}"
                        aria-label="Remove {cidr}"
                        onclick={() => removeCidr(s, cidr)}
                      >
                        <Icon icon="mdi:close" width="14" />
                      </button>
                    </span>
                  {/each}
                  {#if parseCidrList(drafts[s.key]).length === 0}
                    <span class="cidr-empty">None — HOPS uses each connection's own address.</span>
                  {/if}
                  <div class="cidr-add">
                    <input
                      id={`setting-${s.key}`}
                      type="text"
                      bind:value={cidrDrafts[s.key]}
                      placeholder="e.g. 192.168.1.5/32"
                      onkeydown={(e) => handleCidrKeydown(e, s)}
                    />
                    <Button variant="secondary" icon="mdi:plus" onclick={() => addCidr(s)}>
                      Add
                    </Button>
                  </div>
                  {#if cidrInputErrors[s.key]}
                    <div class="error inline">{cidrInputErrors[s.key]}</div>
                  {/if}
                </div>
              {:else if s.type === 'bytes'}
                <div class="mb-input">
                  <input
                    id={`setting-${s.key}`}
                    type="text"
                    inputmode="decimal"
                    bind:value={drafts[s.key]}
                    aria-describedby={`setting-${s.key}-unit`}
                  />
                  <span class="mb-unit" id={`setting-${s.key}-unit`}>MB</span>
                </div>
                {#if s.adjustedFrom}
                  <div class="adjusted inline" role="status">{adjustmentNotice(s)} Save to confirm.</div>
                {/if}
              {:else if fixedUnit(s)}
                <div class="mb-input">
                  <input
                    id={`setting-${s.key}`}
                    type="number"
                    style:width={numberWidth(s)}
                    bind:value={drafts[s.key]}
                    min={s.min || undefined}
                    max={s.max || undefined}
                    aria-describedby={`setting-${s.key}-unit`}
                  />
                  <span class="mb-unit" id={`setting-${s.key}-unit`}>{unitText(fixedUnit(s)!, drafts[s.key])}</span>
                </div>
              {:else}
                <input
                  id={`setting-${s.key}`}
                  type="number"
                  style:width={numberWidth(s)}
                  bind:value={drafts[s.key]}
                  min={s.min || undefined}
                  max={s.max || undefined}
                  readonly={!!readOnlyWhy(s)}
                  aria-readonly={readOnlyWhy(s) ? 'true' : undefined}
                />
              {/if}
              {#if perKeyError[s.key]}
                <div class="error inline">{perKeyError[s.key]}</div>
              {/if}
              </div>
              <div class="row-actions">
                {#if !readOnlyWhy(s)}
                  {#if compareAsNumber(s) ? draftNum(s) !== Number(s.default) : String(drafts[s.key]) !== shown(s, s.default)}
                    <ActionButton action="reset" small onclick={() => resetToDefault(s)} />
                  {/if}
                  <ActionButton action="discard" small onclick={() => reset(s)} disabled={!isDirty(s)} />
                  <ActionButton action="save" small onclick={() => save(s)} disabled={!isDirty(s)} busy={savingKey === s.key} />
                {/if}
              </div>
            </div>
          </div>
        {/each}
      </div>
      {/if}
    </section>
  {/each}
  </div>
{/if}

<style>
  .group {
    margin-bottom: 2.5rem;
    /* A link brings the heading in under the sticky navbar, not behind it. */
    scroll-margin-top: calc(var(--chips-top, 70px) + 1rem);
  }

  .group h3:focus {
    outline: none;
  }

  .group h3:focus-visible {
    outline: 3px solid var(--accent);
    outline-offset: 3px;
  }

  .group h3 {
    margin: 0 0 0.75rem;
    font-size: 1.15rem;
    color: var(--accent-text);
    border-bottom: 1px solid var(--border);
    padding-bottom: 0.4rem;
  }

  .rows {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }

  /* 15rem: the longest choice (Listen on: "This computer only (a proxy on the same machine)") fits.
     Every row has the same shape: the label and description take the room on the left; on the
     right sit the control (in a column of its own width) and then Reset to default, Discard and Save, in a
     column of theirs. Both columns have a fixed width, so controls and buttons line up down the
     page whatever the row holds. Each control is sized to its content (see .row-control). */
  .rows {
    container-type: inline-size;
  }

  .row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: 1.5rem;
    background: var(--bg-secondary);
    border: 1px solid var(--border);
    border-radius: 0.5rem;
    padding: 1rem 1.25rem;
    align-items: start;
  }

  .row.dirty {
    border-color: var(--accent);
  }

  .row-label .label-text {
    font-weight: 600;
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.5rem;
  }

  .desc {
    color: var(--text-secondary);
    font-size: 0.92rem;
    margin: 0.25rem 0 0.5rem;
  }

  /* On, but this device asks for reduced motion — said where the setting is. */
  .motion-note {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    margin: 0 0 0.5rem;
    padding: 0.4rem 0.6rem;
    border-left: 3px solid var(--warning);
    border-radius: 0.25rem;
    background: var(--bg-tertiary);
    color: var(--text-primary);
    font-size: 0.92rem;
  }

  .meta {
    color: var(--text-secondary);
    font-size: 0.78rem;
    display: flex;
    align-items: center;
    gap: 0.75rem;
    flex-wrap: wrap;
  }
  .label-text :global(.badge) {
    white-space: normal;
  }
  .meta code {
    background: var(--bg-tertiary);
    padding: 0 0.3em;
    border-radius: 3px;
  }
  .row-input {
    display: grid;
    grid-template-columns: 15rem 22rem;
    column-gap: 1rem;
    align-items: start;
  }

  .row-control {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    align-items: flex-start;
    min-width: 0;
  }

  .row-input input,
  .row-input textarea,
  .row-input select {
    background: var(--bg-tertiary);
    border: 1px solid var(--border);
    border-radius: 0.375rem;
    color: var(--text-primary);
    padding: 0.5rem 0.65rem;
    font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
    font-size: 0.95rem;
    box-sizing: border-box;
    max-width: 100%;
  }

  /* A select is as wide as its longest option; a number box is sized inline from its largest value. */
  .row-input select {
    width: auto;
  }

  .row-input textarea {
    resize: vertical;
  }

  .row-input .bool-toggle {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    font-weight: 600;
    cursor: pointer;
  }

  .row-input .bool-toggle input {
    width: 1.1rem;
    height: 1.1rem;
    padding: 0;
    margin: 0;
  }

  /* --- cidr_list list-builder --- */
  .cidr-builder {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    width: 100%;
  }

  .cidr-chip {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    background: var(--bg-tertiary);
    border: 1px solid var(--border);
    border-radius: 0.375rem;
    padding: 0.25rem 0.4rem 0.25rem 0.6rem;
    font-size: 0.9rem;
    align-self: flex-start;
    max-width: 100%;
  }

  .cidr-chip code {
    background: transparent;
    padding: 0;
    font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
    color: var(--text-primary);
  }

  .cidr-remove {
    background: transparent;
    border: none;
    color: var(--text-secondary);
    cursor: pointer;
    padding: 0.15rem;
    border-radius: 0.25rem;
    display: inline-flex;
    align-items: center;
    transition: all 0.15s;
  }

  .cidr-remove:hover {
    background: rgba(239, 68, 68, 0.15);
    color: var(--color-error, #ef4444);
  }

  .cidr-empty {
    color: var(--text-secondary);
    font-style: italic;
    font-size: 0.88rem;
  }

  .cidr-add {
    display: flex;
    gap: 0.5rem;
    align-items: stretch;
  }

  .cidr-add input {
    flex: 1;
    min-width: 0;
  }

  /* Reset to default, Discard, Save: right-aligned in their column, so Discard and Save never move. */
  .row-actions {
    white-space: nowrap;
    display: flex;
    justify-content: flex-end;
    gap: 0.5rem;
    flex-wrap: wrap;
  }

  /* Aggregate "you need to restart" banner. Appears at the top of the
     page once a restart-required setting has been saved, and stays
     visible across further edits — the page-level signal is more
     useful than per-key toasts that vanish after a few seconds. */
  .adjusted-banner {
    display: flex;
    align-items: flex-start;
    gap: 0.75rem;
    padding: 0.85rem 1.1rem;
    margin: 0 0 1.5rem;
    background: rgba(59, 130, 246, 0.1);
    border: 1px solid var(--accent);
    border-radius: var(--radius-lg);
    color: var(--text-primary);
  }
  .adjusted-banner :global(svg) {
    color: var(--accent-text);
    flex-shrink: 0;
    margin-top: 0.1rem;
  }
  .adjusted-banner ul {
    margin: 0.35rem 0 0;
    padding-left: 1.1rem;
  }
  .adjusted.inline {
    margin-top: 0.4rem;
    font-size: 0.85rem;
    color: var(--text-primary);
  }
  .zero-off {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.5rem 1rem;
  }
  .mb-input {
    display: flex;
    align-items: center;
    gap: 0.5rem;
  }
  .mb-input input {
    flex: none;
    width: calc(9ch + 1.5rem);
    min-width: 0;
  }
  .mb-unit {
    color: var(--text-secondary);
    font-weight: 600;
  }

  /* Restart-pill is now .badge.badge--warning.badge--pill — see app.css */

  /* The start couldn't use the saved port: which one HOPS uses, and why (never only a log line). */
  .fallback-banner {
    display: flex;
    align-items: flex-start;
    gap: 0.75rem;
    padding: 0.85rem 1.1rem;
    margin: 0 0 1.5rem;
    background: rgba(239, 68, 68, 0.1);
    border: 1px solid var(--color-error, #ef4444);
    border-radius: var(--radius-lg);
    color: var(--text-primary);
  }
  .fallback-banner :global(svg) {
    color: var(--color-error, #ef4444);
    flex-shrink: 0;
    margin-top: 0.1rem;
  }

  /* Restart HOPS: what waits for a restart (from the server), the button, and other ways. */
  .restart-panel {
    display: flex;
    align-items: flex-start;
    gap: 0.75rem;
    padding: 0.85rem 1.1rem;
    margin: 0 0 1.5rem;
    background: var(--bg-secondary);
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
    color: var(--text-primary);
  }
  .restart-panel.pending {
    background: rgba(245, 158, 11, 0.1);
    border-color: var(--color-warning);
  }
  .restart-panel > :global(svg) {
    color: var(--text-secondary);
    flex-shrink: 0;
    margin-top: 0.1rem;
  }
  .restart-panel.pending > :global(svg) {
    color: var(--color-warning);
  }
  .restart-panel-text {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    min-width: 0;
  }
  .restart-panel-text p {
    margin: 0;
  }
  .restart-heading {
    margin: 0;
    font-size: 1rem;
  }
  .restart-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem 1rem;
  }
  .restart-actions a {
    overflow-wrap: anywhere;
  }
  .ok {
    color: var(--color-success-text, #22c55e);
  }
  .other-ways summary {
    cursor: pointer;
    color: var(--accent-text);
  }
  .other-ways ul {
    margin: 0.4rem 0 0;
    padding-left: 1.1rem;
  }
  .other-ways li {
    margin: 0.2rem 0;
    overflow-wrap: anywhere;
  }
  .other-ways code {
    background: var(--bg-tertiary);
    padding: 0 0.3em;
    border-radius: 3px;
  }

  /* Saved, not in use yet: what HOPS uses until it restarts, on the row itself. */
  .pending-note {
    margin: 0 0 0.5rem;
    padding: 0.4rem 0.6rem;
    border-left: 3px solid var(--color-warning);
    border-radius: 0.25rem;
    background: var(--bg-tertiary);
    font-size: 0.92rem;
  }

  /* A collapsed group (Advanced): its button, and a line saying what is inside. */
  .group-toggle {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    background: transparent;
    border: 1px solid var(--border);
    border-radius: 0.375rem;
    color: var(--accent-text);
    padding: 0.35rem 0.7rem;
    cursor: pointer;
    font: inherit;
    margin-bottom: 0.5rem;
  }
  .group-toggle:focus-visible {
    outline: 3px solid var(--accent);
    outline-offset: 2px;
  }
  .collapsed-note {
    margin: 0;
  }

  .error {
    color: var(--color-error, #ef4444);
  }
  .error.inline {
    font-size: 0.85rem;
  }

  .muted {
    color: var(--text-secondary);
  }

  /* Phones: the chip row's look is the settings shell's; the groups clear it when jumped to. */
  @media (max-width: 640px) {
    .group {
      scroll-margin-top: calc(var(--chips-top, 60px) + 3.5rem);
    }
  }

  /* Narrow (a phone, or a tablet beside the settings sidebar): the text on top; the control and
     its buttons on one line under it, wrapping if they do not fit. */
  @container (max-width: 54rem) {
    .row {
      grid-template-columns: minmax(0, 1fr);
    }
    .row-input {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 0.5rem 1rem;
    }
    .row-control {
      max-width: 100%;
    }
    .row-actions {
      justify-content: flex-start;
    }
  }
</style>
