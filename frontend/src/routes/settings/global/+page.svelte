<script lang="ts">
  import AmountField from '#lib/components/shared/AmountField.svelte';
  import { formatCount } from '#lib/utils/formatCount.ts';
  import SettingRow from '#lib/components/shared/SettingRow.svelte';
  import { globalAnimations, animationsValue } from '#lib/settings/globalAnimations.ts';
  import { dateStyle, dateStyleValue, formatDate, hopsMinute, setHopsTimeZone } from '#lib/utils/dateTime.ts';
  import LoadError from '#lib/components/shared/LoadError.svelte';
  import { errorReason, errorReasonInline, errorReasonShort } from '#lib/utils/errors.ts';
  import { onMount, onDestroy, untrack } from 'svelte';
  import { afterNavigate } from '$app/navigation';
  import Icon from '@iconify/svelte';
  import { askUnsaved, pageUnsaved, setPageSave } from '#lib/stores/editSession.ts';
  import Button from '#lib/components/shared/Button.svelte';
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  import { toast } from '#lib/stores/toast.ts';
  import { checkHostName, listSettings, restartHops, sendSyslogTestLine, type SettingRow as Setting, type SettingSaved, type SettingsAnswer, type SettingsRuntime } from '#lib/utils/api.ts';
  import { resetGlobalSetting, saveGlobalSetting, saveGlobalSettingList, settingsReturn } from '#lib/stores/config.ts';
  import { bytesToMBText, formatMB, parseMBInput } from '#lib/utils/uploadLimits.ts';
  import { splitHours, parseHoursDays, formatHours, type HourUnit } from '#lib/utils/hoursDays.ts';
  import {
    groupSettings,
    settingLabel,
    RESTART_BADGE,
    RESTART_TOOLTIP,
    OPTION_LABELS
  } from '#lib/settings/globalGroups.ts';
  import { SETTING_UNITS, unitText, bigAmount, parseAmount, zeroOffOnAmount, amountProblem, numberWidth, isCountUnit, withUnit } from '#lib/settings/units.ts';
  import { globalNav, holdDeepLink, jumpToGroup, onGroupLinkClick, watchGroups, GROUP_JUMP_EVENT } from '#lib/settings/globalNav.ts';
  import { waitForRestart, waitForAddress, addressAfterRestart, originAt, requestRestart, updatingText, NOT_ANSWERED_TEXT, START_REFUSED_TEXT, START_REFUSED_AT_NEW_TOAST, notePortAtLoad, policyCoversPort, watchProbeBlocked } from '#lib/settings/restartHops.ts';
  import RestartPanel from '#lib/components/shared/RestartPanel.svelte';
  import { confirmWithAlsoAffected } from '#lib/settings/alsoAffected.ts';
  import ZoneMap from '#lib/components/settings/ZoneMap.svelte';
  import { bandIndexOf, chooseHour, loadedZoneMap, mixedDates, offsetText, summerTick, summerZone, zoneRowValue, zoneTimeNow, zoneHoursWords, type ZoneMapData } from '#lib/settings/zoneMap.ts';
  import { browserKnowsZone } from '#lib/utils/dateTime.ts';
  import { get } from 'svelte/store';

  // Settings › Global settings. The settings shell shows this page only once signed in
  // with no pending password change (the server refuses the rest until then), so it loads the
  // settings as soon as it opens.

  let settings = $state<Setting[]>([]);
  // What the running server uses: its port and where it listens, a container, --host, a start that fell back.
  let runtime = $state<SettingsRuntime>({ container: false, portMapped: false, os: '', port: 0, listen: '' });
  // Syslog is On exactly while a server is saved (HOPS says which; the group's other rows wait for it).
  let syslogOn = $state(false);
  // HOPS runs in a Docker/Podman container on its own network: its port is set by the container's port mapping.
  let portMapped = $derived(runtime.portMapped === true);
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
  // The saved Date and time style shows at once on every page, like Animations.
  let savedDateStyle = $derived(dateStyleValue(settings.find((s) => s.key === 'display.date_style')?.value));
  $effect(() => {
    if (savedDateStyle) dateStyle.set(savedDateStyle);
  });
  // The time zone in use shows at once on every page too (tenet 13).
  let savedTimeZone = $derived(settings.find((s) => s.type === 'time_zone')?.value);
  $effect(() => {
    if (savedTimeZone) setHopsTimeZone(savedTimeZone);
  });

  // Once the groups are drawn: a deep link (#uploads) moves to its group, and the group in view is
  // highlighted as the page scrolls. Re-run only when the set of groups changes, not on each save.
  let groupsEl = $state<HTMLElement | null>(null);
  let chipsEl = $state<HTMLElement | null>(null);
  let deepLinked = false;
  let stopDeepLinkHold: (() => void) | null = null;
  onDestroy(() => stopDeepLinkHold?.());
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
      if (hash && sections.some((s) => s.id === hash)) {
        jumpToGroup(hash, { updateHash: false, behaviour: 'auto' });
        // The page above may still grow (the time zone map, the settings coming in): keep the group in place.
        stopDeepLinkHold = holdDeepLink(hash, el);
      }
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
      adopt(await listSettings());
    } catch (e) {
      loadError = errorReason(e);
    } finally {
      loading = false;
    }
  }

  function adopt(answer: SettingsAnswer) {
    const list = answer.settings;
    settings = list;
    runtime = answer.runtime;
    syslogOn = answer.syslogOn;
    drafts = Object.fromEntries(list.map((s) => [s.key, shown(s, s.value)]));
    listDrafts = Object.fromEntries(list.filter(isList).map((s) => [s.key, savedList(s)]));
    toDefault = {};
    savedNotes = {};
    units = Object.fromEntries(list.filter(isHoursDays).map((s) => [s.key, splitHours(onValue(s, s.value)).unit]));
    ticked = Object.fromEntries(list.filter(isZeroOff).map((s) => [s.key, Number(s.value) > 0]));
    changedElsewhere = false;
    returnError = '';
  }

  // AU7 (Task 80 fix round 1): a setting changed in another tab. When this tab really comes back
  // (config.ts settingsReturn), the list is read again. With nothing typed and no save running, the
  // fresh values replace the shown ones; otherwise the typed edits are kept and a line says the saved
  // settings changed elsewhere, with Reload settings. A failed read says so (never the old values as
  // fresh without a word).
  let changedElsewhere = $state(false);
  let returnError = $state('');
  async function checkReturn() {
    if (loading) return;
    // A restart whose settings couldn't be read: this read says how it went.
    if (restart.phase === 'unread') return afterRestartHere();
    if (loadError) {
      void loadSettings();
      return;
    }
    try {
      const fresh = await listSettings();
      returnError = '';
      if (!anyEdited && savingKey === null) {
        adopt(fresh);
        return;
      }
      const held = new Map(settings.map((s) => [s.key, s.value]));
      if (fresh.settings.some((f) => held.get(f.key) !== f.value)) changedElsewhere = true;
    } catch (e) {
      returnError = errorReason(e);
    }
  }
  onMount(() => {
    let first = true;
    return settingsReturn.subscribe(() => {
      if (first) {
        first = false;
        return;
      }
      void checkReturn();
    });
  });

  /** Takes what is in use and what waits for a restart from `answer`, leaving every typed edit as it is. */
  function takeInUse(answer: SettingsAnswer) {
    const fresh = new Map(answer.settings.map((s) => [s.key, s]));
    settings = settings.map((s) => {
      const f = fresh.get(s.key);
      return f ? { ...s, inUse: f.inUse, pendingRestart: f.pendingRestart } : s;
    });
    runtime = answer.runtime;
  }

  /**
   * After a save that applies after a restart: read again, from the server, what is in use and what
   * waits for a restart (the banner and the rows' notes), leaving every typed edit as it is.
   */
  async function refreshServerState() {
    try {
      takeInUse(await listSettings());
    } catch (e) {
      // Saved, but the banner can't be brought up to date: said, never a banner that silently lags. The
      // toast goes after a few seconds, so the page also keeps its "may be out of date" line, with Retry.
      toast.error(`Saved, but couldn't read which settings wait for a restart: ${errorReasonShort(e)}. Click Retry at the top of the page.`);
      returnError = errorReason(e);
    }
  }

  // --- byte-size settings: stored in bytes, shown and typed in MB ---

  // What the input shows for a stored value: MB for byte sizes, the value itself otherwise.
  function shown(s: Setting, value: string): string {
    if (isHoursDays(s)) return String(splitHours(onValue(s, value)).amount);
    if (isZeroOff(s)) return onValue(s, value);
    return s.type === 'bytes' ? bytesToMBText(value) : value;
  }

  // --- settings where 0 means off: a tick box turns it on; the amount shows (and counts) only when ticked ---
  // Unticked is stored as 0 (the server's rule is unchanged). A stored 0 shows an unticked box with the
  // amount waiting behind it, so ticking it on offers something sensible: the setting's own default if
  // that is not 0 (edit mode: 15 minutes), else 1 (the smallest amount it can have: 1 hour, 1 day).
  // The server's registry says which settings these are (`zeroOff`); never inferred from `min`.
  const isZeroOff = (s: Setting) => s.zeroOff === true;
  let ticked = $state<Record<string, boolean>>({});
  const onValue = (s: Setting, value: string) => (isZeroOff(s) && Number(value) === 0 ? String(zeroOffOnAmount(s)) : value);
  /** The tick box was changed: ticking on with no usable amount typed offers the sensible one again. */
  function onTick(s: Setting) {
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
  function isHoursDays(s: Setting): boolean {
    return HOURS_DAYS_KEYS.has(s.key);
  }
  let units = $state<Record<string, HourUnit>>({});
  // The number the row would save (hours for an hours-or-days setting; 0 when unticked), or NaN when
  // what's typed isn't a number.
  function draftNum(s: Setting): number {
    if (isZeroOff(s) && !ticked[s.key]) return 0;
    const n = numOf(drafts[s.key]);
    // Ticked with no real amount is an edit still to be refused on Save (never "same as the stored 0").
    if (isZeroOff(s) && !(n > 0)) return NaN;
    return isHoursDays(s) && (units[s.key] ?? 'hours') === 'days' ? n * 24 : n;
  }
  const compareAsNumber = (s: Setting) => isHoursDays(s) || isZeroOff(s);
  function setShown(s: Setting, value: string) {
    drafts[s.key] = shown(s, value);
    if (isHoursDays(s)) units[s.key] = splitHours(onValue(s, value)).unit;
    if (isZeroOff(s)) ticked[s.key] = Number(value) > 0;
  }

  // A saved value this HOPS can't use (another release or another program wrote it): HOPS says why and
  // what it uses meanwhile, in its own plain words (the row's `unusable`); saving the row again clears it.
  function unusableNotice(s: Setting): string {
    if (s.unusable === undefined) return '';
    // A saved time zone this HOPS doesn't know: the computer's (or UTC) is in use (tenet 13). Said in
    // hours, never by name (Task 185), so these are the page's words.
    if (s.type === 'time_zone') return `The saved time zone isn't one this HOPS knows, so it uses ${zoneHoursWords(s.value, $loadedZoneMap)}.`;
    return s.unusable;
  }

  /** A sentence that follows "Name: " in a list: its first word loses its capital, unless it is a name ("HOPS"). */
  const afterColon = (words: string) => (/^[A-Z][a-z]/.test(words) ? words.charAt(0).toLowerCase() + words.slice(1) : words);

  const optionLabel = (s: Setting, v: string) => OPTION_LABELS[s.key]?.[v] ?? v;
  /** A setting's default in the row's own words: what the tag beside its name says, "Default (…)" or "Changed (default …)". */
  function defaultText(s: Setting): string {
    if (isList(s) || s.type === 'host') return 'none';
    if (isHoursDays(s)) return formatHours(Number(s.default));
    if (fixedUnit(s) || isZeroOff(s)) return numberWithUnit(s, Number(s.default));
    if (s.type === 'bytes') return formatMB(Number(s.default));
    if (s.enum) return optionLabel(s, s.default);
    if (s.type === 'bool') return boolWord(s.default === 'true');
    if (s.type === 'time_zone') return zoneHoursWords(s.default, $loadedZoneMap);
    return s.default;
  }
  /**
   * What the "Changed (default …)" tag says when pointed at: the row is changed here and not saved, or a value
   * is saved for it. The time zone's also says what its default is (the computer's zone, or UTC when HOPS
   * couldn't read that).
   */
  function changedTitle(s: Setting): string {
    const what = edited(s) ? 'You have changed this setting here and not saved it yet' : 'A value is saved for this setting, so HOPS uses it and not its default';
    if (s.type !== 'time_zone') return what;
    return `${what}. The default is ${s.computerUnread ? "UTC, because HOPS couldn't read the time zone of the computer it runs on" : 'the time zone of the computer HOPS runs on'}.`;
  }
  /** The amounts a setting can be set to: the row's small print; '' for a setting with no range. */
  function rangeText(s: Setting): string {
    const r = rangeEnds(s);
    // One form for every limit line (tenet 12): "Can be set from 3 to 1,000 backups", "from 1 hour to 1,825 days".
    return r ? `Can be set from ${r[0]} to ${r[1]}` : '';
  }
  /** The two ends of a setting's range, each in its row's unit; null for a setting with no range. */
  function rangeEnds(s: Setting): [string, string] | null {
    if (!s.max || isList(s) || isText(s)) return null;
    if (isHoursDays(s)) return [formatHours(s.min || 1), formatHours(s.max)];
    // A count says its unit once, in the one number style: "3 to 1,000 backups" (owner, 2026-12-09).
    const u = fixedUnit(s);
    if (u && isCountUnit(u) && !isZeroOff(s)) return [formatCount(s.min || 1), withUnit(u, s.max)];
    if (fixedUnit(s) || isZeroOff(s)) return [numberWithUnit(s, isZeroOff(s) ? 1 : s.min || 1), numberWithUnit(s, s.max)];
    if (s.type === 'bytes') return [formatMB(s.min || 0), formatMB(s.max)];
    if (s.enum || s.type === 'bool' || s.type === 'time_zone') return null;
    // Only the ports are left here: a port is a number, not a count, so it has no thousands comma (8080, 65535).
    return [String(s.min || 0), String(s.max)];
  }
  // A bool's words beside its checkbox.
  const boolWord = (on: boolean) => (on ? 'On' : 'Off');
  const COMPOSE_STEP =
    'then, in a terminal on the Docker host, in the folder that holds docker-compose.yml, run docker compose up -d to recreate the container';
  const CONTAINER_PORT_NOTE =
    `HOPS is running in a Docker or Podman container, so the port you open it on is set by the container's port mapping, not here (inside the container HOPS always uses 8080). To use another port, change the ports: line in docker-compose.yml, for example "3000:8080" for port 3000, ${COMPOSE_STEP}.`;
  const CONTAINER_LISTEN_NOTE =
    `HOPS is running in a Docker or Podman container, so who can reach it is set by the container's port mapping, not here. To let only this computer reach it (a reverse proxy on the host), change the ports: line in docker-compose.yml to "127.0.0.1:8080:8080", ${COMPOSE_STEP}.`;
  const CONTAINER_WHY = 'set by your container';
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

  /**
   * How to have Listen on decide again when HOPS was started with --host, for the system it runs on. Restart HOPS on this
   * page isn't the way: it starts HOPS with the same command, --host included. The service that the install command makes on
   * Windows and a Mac isn't changed by hand (DEPLOY.md), and keeps its --host, so there the address is all that can change.
   */
  function chooseAgain(os: string, host: string): string {
    if (os !== 'windows' && os !== 'darwin')
      return `To choose here, remove --host ${host} from the command that starts HOPS, then stop HOPS and start it again. For a service on Linux: in a terminal on the computer HOPS runs on, type sudo systemctl edit --full hops. In the line that starts with ExecStart, delete --host ${host}. Save and close the file, then type sudo systemctl restart hops.`;
    const [service, open, option, section] =
      os === 'windows'
        ? ['HOPS server', 'open PowerShell as administrator on the computer HOPS runs on (click Start, type powershell, click Run as administrator on the right, then click Yes)', '-Host', 'Options on Windows']
        : ['lan.hops.server', 'open Terminal on the computer HOPS runs on (press Cmd+Space, type terminal and press Return)', '--host', 'Options on a Mac'];
    return (
      `If you start HOPS yourself: stop it, remove --host ${host} from the command that starts it, and start it again. Then you can choose here. ` +
      `If the install command made the service ${service}, that service keeps the address. To change it, ${open}, and type the install command with ${option} and another address at its end, such as 0.0.0.0 for every network connection. ` +
      `DEPLOY.md has that command, under ${section}. It also upgrades HOPS if there is a newer version.`
    );
  }

  /**
   * A row HOPS doesn't let you change here: why, in a few words said after its name ("Port — only used while sending
   * is On"), and the note on the row that says what to do; null when it can be changed.
   */
  function unavailableFor(s: Setting): { why: string; note: string } | null {
    if (s.key === 'server.port' && portMapped) return { why: CONTAINER_WHY, note: CONTAINER_PORT_NOTE };
    if (s.key === 'server.listen' && portMapped) return { why: CONTAINER_WHY, note: CONTAINER_LISTEN_NOTE };
    if (s.key === 'server.listen' && runtime.hostOverride)
      return {
        why: 'set by --host when HOPS starts',
        note: `HOPS was started with --host ${runtime.hostOverride}, which decides where it listens, so this has no effect. ${chooseAgain(runtime.os, runtime.hostOverride)}`
      };
    if (SYSLOG_NEEDS_SERVER.has(s.key) && !syslogOn) return { why: SYSLOG_OFF_WHY, note: SYSLOG_OFF_NOTE };
    return null;
  }
  /** The note that says why the row can't be changed and what to do; '' when it can be changed. */
  const readOnlyWhy = (s: Setting) => unavailableFor(s)?.note ?? '';

  /** The id of the row's "why you can't change this" note, for the control's aria-describedby; none when it can be changed. */
  const whyId = (s: Setting) => (readOnlyWhy(s) ? `setting-${s.key}-why` : undefined);

  let adjustedSettings = $derived(settings.filter((s) => s.unusable !== undefined));
  // Saved settings the running HOPS doesn't use yet (from the server, so a reload keeps them).
  let pendingRestart = $derived(settings.filter((s) => s.restartRequired && s.pendingRestart));
  // The saved port or Listen on differs from the one in use: HOPS answers elsewhere after the restart.
  let savedPort = $derived(Number(settings.find((s) => s.key === 'server.port')?.value));
  // The saved port differs from the one in use: after the restart HOPS answers on another port.
  let portMoves = $derived(pendingRestart.some((s) => s.key === 'server.port'));
  let listenMoves = $derived(pendingRestart.some((s) => s.key === 'server.listen'));

  function isDirty(s: Setting): boolean {
    // A saved value HOPS can't use is saved again to put it right, so its Save stays available; so is
    // UTC that nobody chose (the time-zone notice asks the admin to choose or confirm it).
    return edited(s) || s.unusable !== undefined || s.confirmZone === true;
  }

  /**
   * A row the user has changed and not saved. A saved value HOPS can't use (isDirty's `unusable`) is not
   * one: nothing typed would be lost by leaving.
   */
  function edited(s: Setting): boolean {
    if (isList(s)) return !sameList(listDrafts[s.key] ?? [], savedList(s));
    if (resetsOnSave(s)) return true;
    if (compareAsNumber(s)) return draftNum(s) !== Number(s.value);
    return String(drafts[s.key]) !== shown(s, s.value) || followsAgain(s);
  }
  const anyEdited = $derived(settings.some(edited));

  // Edited rows join the editor's leave guard (the layout's beforeNavigate and beforeunload
  // handlers): leaving asks Save / Discard / Stay, and a reload or close gets the browser's prompt.
  $effect(() => {
    pageUnsaved.set(anyEdited);
  });
  // The leave prompt's Save is each edited row's own Save; it goes on only when every one saved (a
  // refused row keeps its edit and shows why, as always).
  async function saveEdited(): Promise<boolean> {
    for (const s of settings.filter(edited)) await save(s);
    return !settings.some(edited);
  }
  const disposePageSave = setPageSave(saveEdited);

  /** Reload settings reads them again over what is typed here: it asks first, as leaving the page does. */
  async function reloadSettings() {
    if (anyEdited) {
      const choice = await askUnsaved(true);
      if (choice === 'cancel' || (choice === 'confirm' && !(await saveEdited()))) return;
    }
    await loadSettings();
  }
  onDestroy(() => {
    pageUnsaved.set(false);
    disposePageSave(); // only if it is still this page's (the next page may have registered its own)
  });
  // Leaving clears the flag; a navigation that keeps this page open sets it again.
  afterNavigate(() => pageUnsaved.set(anyEdited));

  /**
   * What HOPS said about a row's last save, kept on the row until the settings are read again or the row is
   * saved again: a toast is gone in a few seconds, and "stored, but not in use yet" must not go with it.
   */
  let savedNotes = $state<Record<string, { text: string; warning: boolean }>>({});

  /**
   * After a save or a Reset that HOPS stored. Its warning (stored, but not in use yet) is said in a toast and
   * stays on the row, never dropped. `also` is what else the save did (saving or clearing the syslog server):
   * said after the words, and kept on the row too.
   */
  function saidSaved(s: Setting, saved: SettingSaved, words: string, also = '') {
    if (saved.warning) {
      savedNotes[s.key] = { text: saved.warning, warning: true };
      toast.warning(saved.warning);
      return;
    }
    if (also) savedNotes[s.key] = { text: also, warning: false };
    toast.success(also ? `${words}. ${also}` : words);
  }
  /**
   * HOPS names the setting first in a refusal (`"Number of backups kept": use a whole number from 3 to 1000.`),
   * so its words say which setting wherever they are read. Beside the setting, and after this page's own
   * `Not saved "…":`, the name is already said: the rest alone, with its capital back.
   */
  function withoutOwnName(s: Setting, reason: string): string {
    const lead = `"${labelFor(s.key)}": `;
    if (!reason.startsWith(lead)) return reason;
    const rest = reason.slice(lead.length);
    return rest.charAt(0).toUpperCase() + rest.slice(1);
  }
  function notSaved(s: Setting, e: unknown) {
    const msg = withoutOwnName(s, errorReason(e));
    perKeyError[s.key] = msg;
    // The row names the setting; a toast read on its own must too.
    toast.error(`Not saved "${labelFor(s.key)}": ${msg}`);
  }

  /** What saving or clearing the syslog server did, once HOPS has said whether sending is now On ('' when it couldn't be read). */
  function syslogSaid(read: boolean): string {
    if (!read) return '';
    return syslogOn ? SYSLOG_NOW_ON : SYSLOG_NOW_OFF;
  }

  /** Save a list (trusted proxies, other names, certificates): every entry, whole or not at all; then HOPS's own list is shown. */
  async function saveList(s: Setting) {
    savingKey = s.key;
    try {
      const sent = [...(listDrafts[s.key] ?? [])];
      const saved = await saveGlobalSettingList(s.key, sent);
      // Stored: the row holds the list as sent (so it never looks unsaved), then HOPS's own list replaces it
      // (a certificate's name and last day are HOPS's to say).
      settings = settings.map((x) =>
        x.key === s.key ? { ...x, chosen: sent.length > 0, list: sent.map((value) => (x.list ?? []).find((e) => e.value === value) ?? { value }) } : x
      );
      toDefault[s.key] = false;
      await refreshRows((k) => k === s.key, 'the saved list');
      if (s.restartRequired) await refreshServerState();
      saidSaved(s, saved, `Saved "${labelFor(s.key)}"`);
    } catch (e) {
      notSaved(s, e);
    } finally {
      savingKey = null;
    }
  }

  /** Reset: nothing is saved for the setting any more, so HOPS's default applies ("Default (…)"). */
  async function saveReset(s: Setting) {
    savingKey = s.key;
    try {
      const saved = await resetGlobalSetting(s.key);
      delete zoneClicked[s.key];
      toDefault[s.key] = false;
      zoneFollow[s.key] = false;
      if (s.type === 'time_zone') {
        // What "the computer's zone" now means (and whether HOPS asks again) is the server's to say.
        await refreshRows((k) => k === s.key, 'which time zone HOPS now uses');
      } else {
        settings = settings.map((x) => (x.key === s.key ? { ...x, value: x.default, chosen: false, unusable: undefined } : x));
        setShown(s, s.default);
      }
      let also = '';
      if (s.key === SYSLOG_SERVER) also = syslogSaid(await refreshRows((k) => k.startsWith('syslog.'), 'the syslog settings'));
      if (s.restartRequired) await refreshServerState();
      saidSaved(s, saved, `Reset "${labelFor(s.key)}" to its default`, also);
    } catch (e) {
      notSaved(s, e);
    } finally {
      savingKey = null;
    }
  }

  async function save(s: Setting) {
    perKeyError[s.key] = '';
    delete savedNotes[s.key];
    if (isList(s)) return saveList(s);
    // Reset to default, then Save: stored as "not set" (for the time zone: HOPS follows the computer
    // again, and asks again if the computer is in UTC or unreadable).
    if (followsAgain(s) || resetsOnSave(s)) return saveReset(s);
    const raw: unknown = drafts[s.key];
    const switchedOff = isZeroOff(s) && !ticked[s.key];
    // A plain number (no hours/days choice, no On/Off tick): the one check and words every number box in
    // HOPS uses (amountProblem: the range, the unit, never rewritten). The server checks again.
    if (usesNumberInput(s) && !isHoursDays(s) && !isZeroOff(s)) {
      const unit = fixedUnit(s);
      // Only the ports have no unit: a port is a number, not a count, so it has no thousands comma.
      const why = amountProblem(raw, { min: s.min ?? 0, max: s.max || undefined, unit: unit ? `${unit}s` : undefined, plain: !unit });
      if (why) {
        perKeyError[s.key] = why;
        return;
      }
    }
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
      const saved = await saveGlobalSetting(s.key, value);
      // The place last clicked belonged to the pick now saved; the tick box starts again from the saved zone.
      delete zoneClicked[s.key];
      toDefault[s.key] = false;
      // Update the in-memory record so the dirty indicator clears: the value is chosen from now on.
      settings = settings.map((x) =>
        x.key === s.key
          ? { ...x, value, chosen: true, unusable: undefined, ...(x.type === 'time_zone' ? { fromComputer: false, confirmZone: false } : {}) }
          : x
      );
      setShown(s, value);
      // Syslog is On exactly while a server is saved, and clearing the server clears the group's other
      // settings: what they are now is the server's to say.
      // "On" is not "lines arrive", and clearing the server did more than its own row shows: both are said.
      let also = '';
      if (s.key === SYSLOG_SERVER) also = syslogSaid(await refreshRows((k) => k.startsWith('syslog.'), 'the syslog settings'));
      // What waits for a restart is the server's to say (it survives a reload).
      if (s.restartRequired) await refreshServerState();
      saidSaved(s, saved, `Saved "${labelFor(s.key)}"`, also);
    } catch (e) {
      notSaved(s, e);
    } finally {
      savingKey = null;
    }
  }

  // The plain number input: every type without its own control (below).
  function usesNumberInput(s: Setting): boolean {
    if ((s.type === 'log_level' || s.type === 'enum') && s.enum) return false;
    if (s.type === 'time_zone') return false;
    return s.type !== 'bool' && s.type !== 'cidr_list' && s.type !== 'bytes' && !isText(s);
  }
  // --- the time zone (tenet 13, Task 182): the row's label says the zone; the map under the row chooses it ---
  // A click on the map (or Enter) makes its zone the row's, unsaved until Save (the map checks it is one of the
  // row's zones; the server checks again).
  /** The place last clicked on the map, by row: the summer-time tick box goes back to it when it is of the kind ticked. */
  let zoneClicked = $state<Record<string, string>>({});
  function pickZone(s: Setting, zone: string) {
    zoneClicked[s.key] = zone;
    drafts[s.key] = zone;
    zoneFollow[s.key] = false;
    perKeyError[s.key] = '';
    sayZone(s);
  }
  /** What a screen reader is told when the row's zone changes (a pick, a key, the tick box, Discard, Reset to default):
   *  its hour and its summer time, "Time zone: UTC+1, with summer time". Said once per change. */
  let zoneSaid = $state<Record<string, string>>({});
  function sayZone(s: Setting) {
    if (s.type === 'time_zone') zoneSaid[s.key] = `Time zone: ${zoneHoursWords(String(drafts[s.key] ?? ''), get(loadedZoneMap))}`;
  }
  /** An arrow key on the map chose an hour: the read-out also says its time now, as pointing at it shows it (Task 191):
   *  "Time zone: UTC+1, with summer time. 15:02 there now." (the hour once, no middle dot: review 1, finding 6); no time
   *  while HOPS hasn't said its time. */
  function sayZoneTime(s: Setting, words: string) {
    if (words && zoneSaid[s.key]) zoneSaid[s.key] = `${zoneSaid[s.key]}. ${words}.`;
  }
  /** The summer-time tick box (Task 185): ticked or not, the row's zone becomes that hour's zone of that kind (the place
   *  clicked when it is of that kind, else the hour's most common rules of that kind), so summer time is right. */
  function setSummer(s: Setting, on: boolean) {
    const map = get(loadedZoneMap);
    if (!map) return;
    // The zone in the row before the first change is the place to go back to, as a click on it would be.
    if (!zoneClicked[s.key]) zoneClicked[s.key] = String(drafts[s.key] ?? '');
    const zone = summerZone(map, String(drafts[s.key] ?? ''), on, zoneClicked[s.key]);
    // Worded for what is on screen: the map, or (narrow) the drop-down of the hours (review 3, finding 2).
    const narrow = !!zoneNarrow[s.key];
    if (!zone) {
      perKeyError[s.key] = `Couldn't change the summer time: no place${narrow ? '' : ' on the map'} on this hour ${on ? 'changes' : 'keeps'} its clock${on ? ' for summer time' : ' all year'}. Choose another hour.`;
      return;
    }
    if (!(s.zones ?? []).includes(zone) || !browserKnowsZone(zone)) {
      perKeyError[s.key] = `Couldn't change the summer time: this browser or this HOPS doesn't know that time zone. ${narrow ? 'Choose another hour.' : 'Choose another place on the map.'}`;
      return;
    }
    drafts[s.key] = zone;
    zoneFollow[s.key] = false;
    perKeyError[s.key] = '';
    sayZone(s);
  }
  /** Whether the row's map is too narrow to draw (it says so): then the row's value is a drop-down of the hours. */
  let zoneNarrow = $state<Record<string, boolean>>({});
  /** A choice in the narrow drop-down: what a click on that hour's cell does (zoneMap.ts chooseHour). A refused one is
   *  said under the row, and the drop-down goes back to the row's hour (review 3, finding 5). */
  function chooseZoneHour(s: Setting, select: HTMLSelectElement) {
    const map = get(loadedZoneMap);
    const band = Number(select.value);
    if (!map || !Number.isInteger(band)) return;
    const r = chooseHour(map, band, new Set(s.zones ?? []), true);
    if ('problem' in r) {
      perKeyError[s.key] = r.problem;
      const now = bandIndexOf(map, String(drafts[s.key] ?? ''));
      select.value = now >= 0 ? String(now) : '';
      return;
    }
    pickZone(s, r.zone);
  }
  /** The tick box for the row's zone, once the map's data has loaded (its hours come from it). */
  function summerFor(s: Setting, map: ZoneMapData | null) {
    return map ? summerTick(map, String(drafts[s.key] ?? '')) : null;
  }
  /** Why the summer-time tick box can't be changed: every place on that hour is of one kind. */
  function summerReason(std: number, on: boolean): string {
    return on
      ? `Every place on ${offsetText(std)} changes the clock for summer time.`
      : `No place on ${offsetText(std)} changes the clock for summer time.`;
  }
  /**
   * Where the zone in use came from, under the row's name; once the admin has saved one, where the default would
   * come from (owner 2026-12-04: the row says it in plain view, not only in the tag's hover text).
   */
  function zoneDefaultNote(s: Setting): string {
    return s.computerUnread
      ? "The default is UTC, because HOPS couldn't read the time zone of the computer it runs on."
      : 'The default is the time zone of the computer HOPS runs on.';
  }
  function zoneNote(s: Setting): string {
    if (s.type !== 'time_zone') return '';
    if (!s.fromComputer) return zoneDefaultNote(s);
    if (s.computerUnread)
      return "HOPS couldn't read the time zone of the computer it runs on, so it uses UTC. Choose yours, or Save to keep UTC.";
    return s.confirmZone
      ? 'Taken from the computer HOPS runs on, which is set to UTC. Choose yours, or Save to keep UTC.'
      : 'Taken from the computer HOPS runs on.';
  }

  /** A setting typed as text: a server name (host). Empty means none. */
  const isText = (s: Setting) => s.type === 'host';

  // --- list settings (trusted proxies, Other names for HOPS, syslog certificates): HOPS holds each as a list, and so does this page ---
  const isList = (s: Setting) => s.type === 'cidr_list' || s.type === 'host_list' || s.type === 'pem';
  /** The list as saved (each entry's own text). */
  const savedList = (s: Setting): string[] => (s.list ?? []).map((e) => e.value);
  const sameList = (a: readonly string[], b: readonly string[]) => a.length === b.length && a.every((v, i) => v === b[i]);
  /** Each list row's entries as shown: the saved ones until an entry is added or removed. */
  let listDrafts = $state<Record<string, string[]>>({});
  /** A certificate in the list: who it is for and its last day when HOPS has read it (a saved one). */
  function certificateWords(s: Setting, pem: string, i: number): string {
    const saved = (s.list ?? []).find((e) => e.value === pem);
    if (!saved) return `Certificate ${i + 1} (not saved yet)`;
    const who = saved.name || `Certificate ${i + 1}`;
    return saved.expiresAt ? `${who} · valid until ${formatDate(saved.expiresAt, 'date')}` : who;
  }
  let pemDrafts = $state<Record<string, string>>({});
  function addCertificate(s: Setting) {
    const pasted = (pemDrafts[s.key] ?? '').trim();
    if (!pasted) return;
    const current = listDrafts[s.key] ?? [];
    if (current.some((c) => c.trim() === pasted)) {
      cidrInputErrors[s.key] = 'Already in the list.';
      return;
    }
    // HOPS reads it when the list is saved; one it can't read is refused there, by its place in the list.
    listDrafts[s.key] = [...current, pasted];
    pemDrafts[s.key] = '';
    cidrInputErrors[s.key] = '';
  }

  // --- Reset to default: the default goes in the row, unsaved; Save then stores "not set" ---
  let toDefault = $state<Record<string, boolean>>({});
  /** The row shows its default (nothing else typed since). */
  const atDefault = (s: Setting) =>
    compareAsNumber(s) ? draftNum(s) === Number(s.default) : String(drafts[s.key]) === shown(s, s.default);
  /** Reset to default was clicked on a saved setting and nothing was changed in the row since: Save stores "not set". */
  const resetsOnSave = (s: Setting) => !isList(s) && s.type !== 'time_zone' && !!toDefault[s.key] && s.chosen && atDefault(s);
  // Any edit after Reset to default is an ordinary edit: once the row no longer shows the default, the Reset
  // is over, so typing the default's own number afterwards saves that number (only an untouched Reset stores
  // "not set"). What Save will do is then always what the row shows.
  $effect(() => {
    for (const s of settings) {
      if (toDefault[s.key] && !isList(s) && s.type !== 'time_zone' && !atDefault(s)) toDefault[s.key] = false;
    }
  });
  /** Reset to default waits for Save: the row says so (the default is shown, but nothing is stored yet). */
  const resetPending = (s: Setting) =>
    resetsOnSave(s) || followsAgain(s) || (isList(s) && !!toDefault[s.key] && (listDrafts[s.key] ?? []).length === 0 && savedList(s).length > 0);
  const RESET_PENDING_NOTE = 'Not saved yet. Click Save to go back to the default.';

  // --- Send logs to a syslog server: Send a test line (to the SAVED settings) ---
  const SYSLOG_GROUP = 'syslog';
  const SYSLOG_SERVER = 'syslog.server';
  // The group's other settings belong to the server: HOPS keeps them only while one is saved.
  const SYSLOG_NEEDS_SERVER: ReadonlySet<string> = new Set(['syslog.port', 'syslog.protocol', 'syslog.min_level', 'syslog.tls_certificate']);
  // What the group says under its heading, before any Save: there is no switch, so what saving a server and
  // clearing it do must be read here (and that syslog lines carry UTC: tenet 13's one exception says so).
  const SYSLOG_ABOUT =
    'Sending is On while a server is saved. When you save a server, HOPS starts sending at once, to port 514 over UDP until you change them. ' +
    'To turn sending off, clear Server and click Save: the port, protocol, lowest level and certificates then go back to their defaults. ' +
    'HOPS hides the passwords and keys it recognises before it sends a line, but one in an unusual place can slip through. ' +
    "Each line's time is sent in UTC, as syslog servers expect, not in the HOPS time zone. " +
    'Settings › Logs shows whether sending works.';
  const SYSLOG_OFF_WHY = 'only used while sending is On';
  const SYSLOG_OFF_NOTE =
    "Sending is Off. To turn it on, type your syslog server's name or address in Server above and click Save. Then you can change this.";
  // After the server is saved or cleared: "On" doesn't mean lines arrive, and clearing it cleared more than its row.
  const SYSLOG_NOW_ON = 'Sending is On. To check that lines arrive, click Send a test line below; Settings › Logs shows how sending is going.';
  const SYSLOG_NOW_OFF = 'Sending is Off, and the port, protocol, lowest level and certificates are back to their defaults.';
  let testing = $state(false);
  let testResult = $state<{ ok: boolean; text: string } | null>(null);
  // A test goes to what is saved: with an unsaved change in the group, Save it first (said on the row).
  let syslogEdited = $derived(settings.some((s) => s.key.startsWith('syslog.') && edited(s)));
  const SYSLOG_TEST_ABOUT =
    'Sends one line to the saved server now. With UDP, HOPS can\'t tell whether it arrived: look for "HOPS test line" on your syslog server. Settings › Logs shows how sending is going.';
  const SYSLOG_TEST_OFF_NOTE =
    "Sending is Off. To turn it on, type your syslog server's name or address in Server above and click Save. Then you can send a test line.";
  const SYSLOG_TEST_UNSAVED_NOTE = 'Save your changes to the syslog settings first: the test line goes to what is saved.';
  /** Why a test line can't be sent for now (shown on its row, whose button is disabled); '' when it can. */
  let syslogTestWhy = $derived(!syslogOn ? SYSLOG_TEST_OFF_NOTE : syslogEdited ? SYSLOG_TEST_UNSAVED_NOTE : '');
  /** The same, in a few words after its name. */
  let syslogTestShortWhy = $derived(!syslogOn ? 'only while sending is On' : syslogEdited ? 'save your syslog changes first' : '');
  async function sendTestLine() {
    testing = true;
    testResult = null;
    try {
      testResult = await sendSyslogTestLine();
    } catch (e) {
      testResult = { ok: false, text: `Couldn't send a test line: ${errorReasonInline(e)}.` };
    } finally {
      testing = false;
    }
  }
  /** TLS chosen with the plain syslog port still typed: say where TLS servers usually listen. */
  function tlsPortNote(s: Setting): string {
    if (s.key !== 'syslog.port') return '';
    return drafts['syslog.protocol'] === 'tls' && String(drafts['syslog.port']) === '514'
      ? 'You chose TLS: syslog servers usually take TLS on port 6514, not 514.'
      : '';
  }

  /** A fixed unit shown after the box ("hours", "backups"), or undefined for a setting without one. */
  const fixedUnit = (s: Setting) => SETTING_UNITS[s.key];
  /** A number with its unit for the Default / limits line, big values in a bigger unit: "1 day". Off for a 0 that means off. */
  function numberWithUnit(s: Setting, n: number): string {
    if (isZeroOff(s) && n === 0) return 'Off';
    const u = fixedUnit(s);
    return u ? bigAmount(u, n) : String(n);
  }
  /** The value a restart setting is in use with, in the row's own words ("8080", "Every network connection", "2 minutes"). */
  function inUseText(s: Setting): string {
    const v = s.inUse ?? '';
    if (s.enum) return optionLabel(s, v);
    if (s.type === 'cidr_list') return v || 'none';
    if (s.type === 'bytes') return formatMB(Number(v));
    return numberWithUnit(s, Number(v));
  }

  function reset(s: Setting) {
    setShown(s, s.value);
    if (isList(s)) listDrafts[s.key] = savedList(s);
    toDefault[s.key] = false;
    zoneFollow[s.key] = false;
    // The place last clicked goes with what was discarded (review 1 of Task 185, finding 3).
    delete zoneClicked[s.key];
    perKeyError[s.key] = '';
    sayZone(s);
  }

  function resetToDefault(s: Setting) {
    setShown(s, s.default);
    if (isList(s)) listDrafts[s.key] = [];
    toDefault[s.key] = true;
    // The time zone's default is "follow the computer HOPS runs on", not that zone's name.
    if (s.type === 'time_zone') zoneFollow[s.key] = true;
    delete zoneClicked[s.key];
    perKeyError[s.key] = '';
    sayZone(s);
  }

  // --- the time zone's Reset to default: follow the computer again ---
  let zoneFollow = $state<Record<string, boolean>>({});
  /** Reset to default was clicked on a saved time zone and the box still shows the computer's zone. */
  const followsAgain = (s: Setting) =>
    s.type === 'time_zone' && !!zoneFollow[s.key] && !s.fromComputer && String(drafts[s.key]).trim() === s.default;
  /** Whether the row offers Reset to default: shown when it differs from the default, or a zone is saved. */
  function canResetToDefault(s: Setting): boolean {
    if (s.type === 'time_zone') return !followsAgain(s) && (!s.fromComputer || String(drafts[s.key]) !== s.default);
    if (isList(s)) return (listDrafts[s.key] ?? []).length > 0;
    // Offered while the row differs from the default, or shows it but as a saved value (Reset makes it "not set").
    return !atDefault(s) || (s.chosen && !toDefault[s.key]);
  }
  /**
   * Read rows again from HOPS after a save whose result is the server's to say (a list as HOPS holds it,
   * the time zone following the computer, the syslog group after its server changed). A row with an
   * unsaved edit keeps it, except syslog's other rows once sending is Off: HOPS has just put them back to
   * their defaults and takes no change to them without a server, so an edit left there could never be saved.
   * False when HOPS couldn't be read.
   */
  async function refreshRows(which: (key: string) => boolean, what: string): Promise<boolean> {
    try {
      const answer = await listSettings();
      const fresh = new Map(answer.settings.map((x) => [x.key, x]));
      const savedNow = savingKey;
      for (const old of settings) {
        const f = fresh.get(old.key);
        const cleared = !answer.syslogOn && SYSLOG_NEEDS_SERVER.has(old.key);
        if (!f || !which(old.key) || (old.key !== savedNow && edited(old) && !cleared)) continue;
        settings = settings.map((x) => (x.key === f.key ? f : x));
        if (isList(f)) listDrafts[f.key] = savedList(f);
        else setShown(f, f.value);
        toDefault[f.key] = false;
        if (cleared) {
          perKeyError[f.key] = '';
          pemDrafts[f.key] = '';
          cidrInputErrors[f.key] = '';
        }
      }
      syslogOn = answer.syslogOn;
      return true;
    } catch (e) {
      // Saved, but the row can't say what it now uses: said, never a row that silently lags. The toast goes
      // after a few seconds, so the page also keeps its "may be out of date" line, with Retry.
      toast.error(`Saved, but couldn't read ${what}: ${errorReasonShort(e)}. Click Retry at the top of the page.`);
      returnError = errorReason(e);
      return false;
    }
  }

  // The row's human label: one table, in globalGroups.ts.
  const labelFor = settingLabel;

  /** A number box as wide as the longest value it may hold, plus room for padding and the spinner. */

  // --- Restart HOPS ---

  type RestartState =
    | { phase: 'idle' }
    // updating: what HOPS says while it updates before it serves (restartHops.ts updatingText), so the wait never
    // looks frozen.
    | { phase: 'restarting'; updating?: string }
    | { phase: 'done'; text: string }
    | { phase: 'moved'; href: string }
    | { phase: 'unseen'; href: string; oldHref: string; port: number }
    // refusedAtNew: HOPS answers at its new address, but with its can't-start page (review 3.6e F4).
    | { phase: 'refusedAtNew'; href: string }
    | { phase: 'started'; href: string; oldHref: string; port: number }
    // unread: HOPS restarted, but its settings couldn't be read, so nothing is said about what is in use.
    | { phase: 'unread'; text: string }
    | { phase: 'failed'; text: string };
  let restart = $state<RestartState>({ phase: 'idle' });
  let restartBusy = $derived(restart.phase === 'restarting');

  async function restartNow() {
    const newAddress = portMoves && Number.isFinite(savedPort) ? addressAfterRestart(location, savedPort) : '';
    const ok = await confirmWithAlsoAffected({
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
    await runRestart(newAddress);
  }

  // The port waiting for a restart when this document first read the settings: the only new port the
  // page's picture rule lets it check (restartHops.ts policyCoversPort; csp.go img-src).
  $effect(() => {
    if (loading || loadError || settings.length === 0) return;
    untrack(() => notePortAtLoad(portMoves && Number.isFinite(savedPort) ? savedPort : null));
  });

  /** While HOPS answers that it is updating, Restart HOPS says so and for how long (never only the busy button). */
  function sayUpdating(seconds: number | null) {
    if (restart.phase === 'restarting') restart = { phase: 'restarting', updating: updatingText(seconds) };
  }

  async function runRestart(newAddress: string) {
    restart = { phase: 'restarting' };
    const asked = await requestRestart(restartHops);
    if (!asked.ok) {
      restart = { phase: 'failed', text: asked.text };
      toast.error(restart.text);
      return;
    }
    const bootId = asked.bootId;
    // A new port this page can't check (saved after the app was loaded: the page's picture rule doesn't
    // allow it): said at once, with the link, never "hasn't been seen answering". HOPS answering here
    // again (it went back to its old port) still replaces this.
    if (newAddress && !policyCoversPort(savedPort)) {
      restart = { phase: 'started', href: newAddress, oldHref: `${location.origin}/settings/global`, port: savedPort };
      const back = await waitForRestart(bootId);
      if (back.ok) await afterRestartHere();
      return;
    }
    // A new port: wait for whichever answers first, the new address (its restart probe picture, which only a
    // new start of HOPS serves) or this one (HOPS had to go back to the last port that worked). Never
    // "answers" without seeing it.
    let seenAtNew = false as boolean | 'refused';
    let doneHere = false;
    const probe = newAddress ? watchProbeBlocked(originAt(location, savedPort)) : null;
    const here = waitForRestart(bootId, { stopped: () => !!seenAtNew, onUpdating: sayUpdating }).then((o) => ((doneHere = o.ok), o));
    if (newAddress) {
      // While the new start is still updating there (a restore of an older backup waiting, say), its probe says so:
      // the wait goes on and says for how long, as it does when HOPS answers here (never "hasn't heard from it").
      await waitForAddress(originAt(location, savedPort), bootId, { stopped: () => doneHere || probe!.blocked(), onUpdating: sayUpdating }).then((ok) => (seenAtNew = ok));
    }
    if (newAddress && probe?.blocked() && !seenAtNew && !doneHere) {
      // The browser refused the check: said at once (never a minute of waiting, never "not seen"). HOPS
      // answering again here (back at its old port) still replaces this.
      probe.stop();
      restart = { phase: 'started', href: newAddress, oldHref: `${location.origin}/settings/global`, port: savedPort };
      if ((await here).ok) await afterRestartHere();
      return;
    }
    const outcome = await here;
    probe?.stop();
    if (seenAtNew === 'refused' && !outcome.ok) {
      // HOPS answers at the new address, but with its can't-start page: its own page says why, to the admin signed in.
      restart = { phase: 'refusedAtNew', href: newAddress };
      toast.error(START_REFUSED_AT_NEW_TOAST);
    } else if (seenAtNew && !outcome.ok) {
      restart = { phase: 'moved', href: newAddress };
      toast.success('HOPS restarted and answers at its new address');
    } else if (outcome.ok) {
      await afterRestartHere();
    } else if (!outcome.ok && outcome.reason === 'unsafe') {
      // HOPS restarted here but refused to run on its data: its own page says why.
      restart = { phase: 'failed', text: START_REFUSED_TEXT };
      toast.error(START_REFUSED_TEXT);
    } else if (newAddress && probe?.blocked()) {
      // Refused after HOPS answered here or there: the check couldn't run, so never "not seen".
      restart = { phase: 'started', href: newAddress, oldHref: `${location.origin}/settings/global`, port: savedPort };
    } else if (newAddress) {
      // Not seen anywhere: this browser may not reach the new port (a proxy in between), or HOPS didn't start.
      restart = { phase: 'unseen', href: newAddress, oldHref: `${location.origin}/settings/global`, port: savedPort };
      toast.error("HOPS hasn't been seen answering since the restart: see Restart HOPS.");
    } else {
      restart = {
        phase: 'failed',
        text:
          NOT_ANSWERED_TEXT +
          (listenMoves ? ' If you chose This computer only, this browser can no longer reach HOPS directly: open it through your reverse proxy.' : '')
      };
      toast.error(restart.text);
    }
  }

  /** HOPS answered here again after the restart: what it uses now. What is typed and not saved stays. */
  async function afterRestartHere() {
    try {
      const answer = await listSettings();
      if (anyEdited) {
        takeInUse(answer);
        savedNotes = {}; // what a row said about its save was from before the restart
        returnError = '';
      } else adopt(answer);
    } catch (e) {
      returnError = errorReason(e);
      const text = `HOPS restarted, but this page couldn't read its settings (${errorReasonShort(e)}), so it can't say whether what you saved is in use. Click Retry below.`;
      if (restart.phase !== 'unread') toast.error(text);
      restart = { phase: 'unread', text };
      return;
    }
    const still = settings.filter((s) => s.restartRequired && s.pendingRestart);
    restart = still.length
      ? { phase: 'failed', text: `HOPS restarted, but ${still.map((s) => labelFor(s.key)).join(', ')} still isn't in use: see the notice at the top of this page.` }
      : { phase: 'done', text: 'HOPS restarted. Everything you saved is now in use.' };
    if (restart.phase === 'done') toast.success(restart.text);
    else toast.error(restart.text);
  }

  // --- the trusted proxies list ---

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

  function addCidr(s: Setting) {
    const candidate = (cidrDrafts[s.key] ?? '').trim();
    if (!candidate) return;
    if (!looksLikeCidr(candidate)) {
      cidrInputErrors[s.key] = 'Type an address with a range, e.g. 192.168.1.5/32.';
      return;
    }
    const current = listDrafts[s.key] ?? [];
    if (current.includes(candidate)) {
      cidrInputErrors[s.key] = 'Already in the list.';
      return;
    }
    listDrafts[s.key] = [...current, candidate];
    cidrDrafts[s.key] = '';
    cidrInputErrors[s.key] = '';
  }

  // --- Other names for HOPS (Task 5.A5c): the names HOPS answers to besides those it always knows ---
  // Add asks HOPS to check the entry as Save will (Task 5.A8b, W8), so a whole address or a port is refused at once,
  // in Save's own sentence, never taken into the list only for Save to refuse it.
  const hostNameKept = (v: string) => v.trim().toLowerCase().replace(/\.$/, '');
  async function addHostName(s: Setting, typed?: string) {
    const raw = (typed ?? cidrDrafts[s.key] ?? '').trim();
    if (!hostNameKept(raw)) return;
    let candidate: string;
    try {
      const r = await checkHostName(raw);
      if (r.problem) {
        cidrInputErrors[s.key] = r.problem;
        return;
      }
      candidate = r.name ?? hostNameKept(raw);
    } catch (e) {
      cidrInputErrors[s.key] = `Couldn't check that name just now (${errorReasonShort(e)}), so it wasn't added. Click Add again.`;
      return;
    }
    const current = listDrafts[s.key] ?? [];
    if (current.includes(candidate)) {
      cidrInputErrors[s.key] = 'Already in the list.';
      return;
    }
    listDrafts[s.key] = [...current, candidate];
    if (typed === undefined) cidrDrafts[s.key] = '';
    cidrInputErrors[s.key] = '';
  }
  function handleHostNameKeydown(e: KeyboardEvent, s: Setting) {
    if (e.key === 'Enter') {
      e.preventDefault();
      addHostName(s);
    }
  }
  /** The names HOPS turned away lately that aren't in the list being edited (one added here waits for Save). */
  const turnedAwayShown = (s: Setting) => (s.turnedAway ?? []).filter((t) => !(listDrafts[s.key] ?? []).includes(t.name));
  /** What the row says about the names HOPS always knows besides its addresses and localhost. */
  function ownNamesNote(s: Setting): string {
    if (s.ownNamesUnread)
      return "HOPS couldn't read this computer's name, so it opens only by its addresses, localhost and the names in this list.";
    const own = s.ownNames ?? [];
    return own.length ? `HOPS also always opens by ${own.join(', ')}.` : '';
  }
  /** The name this page was opened by, which a Save without it would turn away (the server refuses that Save). */
  const openedBy = () => (typeof location === 'undefined' ? '' : hostNameKept(location.hostname));

  function removeEntry(s: Setting, value: string) {
    listDrafts[s.key] = (listDrafts[s.key] ?? []).filter((v) => v !== value);
  }

  function handleCidrKeydown(e: KeyboardEvent, s: Setting) {
    if (e.key === 'Enter') {
      e.preventDefault();
      addCidr(s);
    }
  }
</script>

<!-- The hours-or-days choice after an amount (AmountField's unit choice). -->
{#snippet hoursDays(s: Setting)}
  <select aria-label="Unit" data-unit-for={s.key} bind:value={units[s.key]}>
    <option value="hours">hours</option>
    <option value="days">days</option>
  </select>
{/snippet}

<!-- Send a test line: a row of the syslog group, straight under Server (the test goes to the saved server, and
     saving a server is what makes it available). It is not a setting: no Default tag, and no Reset to default,
     Discard or Save, so its buttons column is empty and its button lines up with the group's other controls. -->
{#snippet syslogTestRow()}
  <SettingRow unavailable={syslogTestShortWhy} testid="syslog-test" descId="syslog-test-about" groupLabelledby="syslog-test-name">
    {#snippet name()}<span id="syslog-test-name">Send a test line</span>{/snippet}
    {#snippet desc()}{SYSLOG_TEST_ABOUT}{/snippet}
    {#snippet notes()}
      {#if syslogTestWhy}
        <!-- Tied to the disabled button (aria-describedby), as every row that can't be used says what to do. -->
        <p class="setting-note" role="note" id="syslog-test-why" data-testid="syslog-test-why">
          <Icon icon="mdi:information-outline" width="16" /> {syslogTestWhy}
        </p>
      {/if}
      {#if testResult?.ok}
        <p class="setting-note" role="status" data-testid="syslog-test-result">
          <Icon icon="mdi:information-outline" width="16" /> {testResult.text}
        </p>
      {/if}
    {/snippet}
    {#snippet control()}
      <Button
        variant="secondary"
        size="small"
        icon="mdi:send"
        onclick={sendTestLine}
        loading={testing}
        disabled={syslogTestWhy !== ''}
        aria-describedby={syslogTestWhy ? 'syslog-test-why syslog-test-about' : 'syslog-test-about'}
      >Send a test line</Button>
      {#if testResult && !testResult.ok}
        <p class="field-error" role="alert" data-testid="syslog-test-result">{testResult.text}</p>
      {/if}
    {/snippet}
    {#snippet actions()}{/snippet}
  </SettingRow>
{/snippet}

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
  <div class="fallback-banner status-banner boxed tone-error" role="alert" data-testid="listen-fallback">
    <Icon icon="mdi:alert-outline" width="20" />
    <div>{runtime.fallbackText}</div>
  </div>
{/if}

{#if !loading && !loadError}
  <!-- What to do when the new address doesn't open (said with "unseen" and "started"). -->
  {#snippet newPortSteps(r: { href: string; oldHref: string; port: number })}
    <ol class="restart-steps">
      <li>Open <a href={r.href}>{r.href}</a>.</li>
      <li>If that doesn't open, open <a href={r.oldHref}>{r.oldHref}</a>. HOPS may have gone back to its old port, and says why at the top of the page.</li>
      <li>Still nothing? A firewall may block port {r.port} (Linux: <code>sudo ufw allow {r.port}</code>; Windows: allow it in Windows Defender Firewall), a reverse proxy may need to forward to port {r.port}, or HOPS didn't start: restart it the way you installed it (Other ways to restart HOPS, below).</li>
    </ol>
  {/snippet}

  <RestartPanel waiting={pendingRestart.length > 0} busy={restartBusy} onrestart={restartNow} {runtime} error={restart.phase === 'failed' || restart.phase === 'unread' ? restart.text : ''}>
    {#snippet status()}
      {#if pendingRestart.length > 0}
        <p role="status" data-testid="restart-banner">
          <strong>{RESTART_BADGE}:</strong> {pendingRestart.map((s) => labelFor(s.key)).join(', ')}. HOPS keeps using the old {pendingRestart.length === 1 ? 'value' : 'values'} until it restarts.
        </p>
      {:else}
        <p data-testid="restart-banner-empty">Nothing you saved is waiting for a restart.</p>
      {/if}
    {/snippet}
    {#snippet result()}
      {#if restart.phase === 'done'}
        <p role="status" class="ok" data-testid="restart-status">{restart.text}</p>
      {:else if restart.phase === 'restarting' && restart.updating}
        <p role="status" data-testid="restart-status">{restart.updating}</p>
      {:else if restart.phase === 'moved'}
        <p role="status" class="ok" data-testid="restart-status">
          HOPS restarted and now answers at its new address: <a href={restart.href}>{restart.href}</a>. Open it, and update your
          bookmarks.
        </p>
      {:else if restart.phase === 'refusedAtNew'}
        <p role="alert" class="alert-error" data-testid="restart-status">
          HOPS restarted at its new address, <a href={restart.href}>{restart.href}</a>, but couldn't start safely. Open that address and
          sign in there to see what happened and what to do.
        </p>
      {:else if restart.phase === 'unseen'}
        <div role="alert" class="alert-error" data-testid="restart-status">
          <p>HOPS should now answer at <a href={restart.href}>{restart.href}</a>, but this page hasn't heard from it for a minute.</p>
          {@render newPortSteps(restart)}
        </div>
      {:else if restart.phase === 'started'}
        <!-- The page couldn't check the new port (its picture rule was read before the port was saved). -->
        <div role="status" class="alert-warning" data-testid="restart-status">
          <p>HOPS is starting again at its new address. In a few seconds, click <a href={restart.href}>{restart.href}</a>.</p>
          <p>If it doesn't open:</p>
          {@render newPortSteps(restart)}
        </div>
      {/if}
    {/snippet}
  </RestartPanel>
{/if}

{#if changedElsewhere}
  <div class="status-banner boxed tone-info changed-elsewhere" role="status" data-testid="settings-changed-elsewhere">
    <Icon icon="mdi:information-outline" width="20" />
    <div>
      <p>These settings were changed in another tab. Reload to see them.</p>
      <Button variant="secondary" size="small" icon="mdi:refresh" onclick={reloadSettings}>Reload settings</Button>
    </div>
  </div>
{/if}
{#if returnError}
  <LoadError what="the latest settings" error={returnError} stale staleNote="The settings below were loaded earlier and may be out of date." onretry={checkReturn} />
{/if}

{#if adjustedSettings.length > 0}
  <div class="adjusted-banner status-banner boxed tone-info" role="status">
    <Icon icon="mdi:information-outline" width="20" />
    <div>
      <strong>Some saved settings can't be used as they are. Save each one again to put it right.</strong>
      <ul>
        {#each adjustedSettings as s (s.key)}
          <li>{labelFor(s.key)}: {afterColon(unusableNotice(s))}</li>
        {/each}
      </ul>
    </div>
  </div>
{/if}

{#if loading}
  <p class="muted">Loading…</p>
{:else if loadError}
  <LoadError what="the settings" error={loadError} onretry={loadSettings} />
{:else}
  <div class="groups" class:stale-data={returnError !== ''} bind:this={groupsEl} style:--chips-top={navbarH ? `${navbarH}px` : undefined}>
  {#each grouped as g (g.id)}
    <section class="group" id={g.id} aria-labelledby={`group-${g.id}-heading`}>
      <h3 id={`group-${g.id}-heading`} class="sub-title" tabindex="-1" data-group-heading>{g.label}</h3>
      {#if g.collapsed}
        <button
          type="button"
          class="group-toggle"
          aria-expanded={isOpen(g)}
          aria-controls={`group-${g.id}-rows`}
          onclick={() => (opened[g.id] = !isOpen(g))}
        >
          <Icon icon={isOpen(g) ? 'mdi:chevron-up' : 'mdi:chevron-down'} width="18" />
          {isOpen(g) ? `Hide the ${formatCount(g.items.length)} advanced settings` : `Show the ${formatCount(g.items.length)} advanced settings`}
        </button>
        {#if !isOpen(g)}
          <p class="muted collapsed-note">How long HOPS waits for browsers and keeps connections open. You shouldn't need to change these.</p>
        {/if}
      {/if}
      {#if g.id === SYSLOG_GROUP}
        <!-- There is no switch: what saving a server and clearing it do is said here, before any Save. -->
        <p class="muted group-note" data-testid="syslog-about">{SYSLOG_ABOUT}</p>
      {/if}
      {#if isOpen(g)}
      <div class="rows setting-rows" id={`group-${g.id}-rows`}>
        {#each g.items as s (s.key)}
          <!-- The one layout of a setting (SettingRow, rulebook "One setting's layout"). -->
          <!-- The time zone's value is a label, not a box (Task 182): the row is the group its name names. -->
          <SettingRow dirty={isDirty(s)} unavailable={unavailableFor(s)?.why ?? ''} setting={s.key} groupLabelledby={s.type === 'time_zone' ? `setting-${s.key}-name` : undefined}>
            {#snippet name()}
                <!-- The badges sit beside the label, not in it: the control's name is the label alone. -->
                {#if s.type === 'time_zone' && zoneNarrow[s.key] && $loadedZoneMap}
                  <!-- Narrow: the value is the drop-down, named by its label as every drop-down row is (review 4,
                       finding 1); the row is still the group this name names. -->
                  <label for={`setting-${s.key}`} id={`setting-${s.key}-name`}>{labelFor(s.key)}</label>
                {:else if s.type === 'time_zone'}
                  <span id={`setting-${s.key}-name`}>{labelFor(s.key)}</span>
                {:else}
                  <label for={`setting-${s.key}`}>{labelFor(s.key)}</label>
                {/if}
            {/snippet}
            {#snippet tags()}
                {#if s.restartRequired}
                  <span class="badge badge--warning badge--pill" title={RESTART_TOOLTIP}>
                    <Icon icon="mdi:restart" width="12" /> {RESTART_BADGE}
                  </span>
                {/if}
                {#if s.key === SYSLOG_SERVER}
                  <!-- Syslog has no switch of its own: sending is On exactly while a server is saved. The pill says
                       what is on or off (sending, not the server). -->
                  <span class="badge {syslogOn ? 'badge--success' : 'badge--neutral'} badge--pill" data-testid="syslog-state" title={syslogOn ? 'A server is saved, so HOPS sends its log to it' : 'No server is saved, so HOPS sends its log nowhere'}>Sending: {syslogOn ? 'On' : 'Off'}</span>
                {/if}
                {#if !s.chosen && !edited(s)}
                  <!-- Nothing is saved for it: HOPS's own default is in use (and a later HOPS's better default would reach it). -->
                  <span class="badge badge--neutral badge--pill" data-testid={`default-${s.key}`} title="Nothing is saved for this setting, so HOPS uses its default">Default ({defaultText(s)})</span>
                {:else}
                  <!-- Changed here (not saved yet) or saved, even at the default's own value: the same tag, in the
                       same place, still says the default. Every row has one tag or the other. -->
                  <span class="badge badge--neutral badge--pill" data-testid={`changed-${s.key}`} title={changedTitle(s)}>Changed (default {defaultText(s)})</span>
                {/if}
            {/snippet}
            {#snippet desc()}{s.description}{/snippet}
            {#snippet notes()}
              {#if readOnlyWhy(s)}
                <!-- Tied to the disabled control (aria-describedby), so a screen reader that lands on it is told why.
                     The Docker icon only where the container is the reason. -->
                <p class="setting-note" role="note" id={`setting-${s.key}-why`} data-testid={s.key === 'server.port' ? 'container-port-note' : `read-only-${s.key}`}>
                  <Icon icon={portMapped && (s.key === 'server.port' || s.key === 'server.listen') ? 'mdi:docker' : 'mdi:information-outline'} width="16" /> {readOnlyWhy(s)}
                </p>
              {/if}
              {#if resetPending(s)}
                <p class="setting-note" role="status" data-testid={`reset-pending-${s.key}`}>
                  <Icon icon="mdi:information-outline" width="16" /> {RESET_PENDING_NOTE}
                </p>
              {/if}
              {#if savedNotes[s.key]}
                <p class="setting-note" role="status" data-testid={`saved-note-${s.key}`}>
                  <Icon icon={savedNotes[s.key].warning ? 'mdi:alert-outline' : 'mdi:information-outline'} width="16" /> {savedNotes[s.key].text}
                </p>
              {/if}
              {#if s.key === 'display.animations' && drafts[s.key] === 'on' && reducedMotion}
                <p class="setting-note" role="status">
                  <Icon icon="mdi:information-outline" width="16" /> {REDUCED_MOTION_NOTE}
                </p>
              {/if}
              {#if zoneNote(s)}
                <p class="setting-note" role="note" data-testid={s.fromComputer ? 'time-zone-from-computer' : 'time-zone-default-from'}>
                  <Icon icon="mdi:information-outline" width="16" /> {zoneNote(s)}
                </p>
              {/if}
              {#if tlsPortNote(s)}
                <p class="setting-note" role="status" data-testid="syslog-tls-port-note">
                  <Icon icon="mdi:information-outline" width="16" /> {tlsPortNote(s)}
                </p>
              {/if}
              {#if s.pendingRestart && s.inUse !== undefined}
                <p class="setting-note pending-note" role="status" data-testid={`pending-${s.key}`}>
                  Saved. HOPS still uses {inUseText(s)} until it restarts.
                </p>
              {/if}
            {/snippet}
            {#snippet meta()}
                <!-- Only the range: the default is always said by the tag beside the name, never here. -->
                {#if rangeText(s)}<span class="meta-range">{rangeText(s)}</span>{/if}
            {/snippet}
            {#snippet control()}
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
                      <AmountField
                        id={`setting-${s.key}-amount`}
                        decimal
                        ariaLabel={`${labelFor(s.key)}: amount`}
                        bind:value={drafts[s.key]}
                      >
                        {#snippet unitChoice()}{@render hoursDays(s)}{/snippet}
                      </AmountField>
                    {:else}
                      <AmountField
                        id={`setting-${s.key}-amount`}
                        width={numberWidth(s)}
                        ariaLabel={`${labelFor(s.key)}: amount`}
                        unit={fixedUnit(s) ? unitText(fixedUnit(s)!, drafts[s.key]) : undefined}
                        bind:value={drafts[s.key]}
                      />
                    {/if}
                  {/if}
                </div>
              {:else if isHoursDays(s)}
                <AmountField id={`setting-${s.key}`} decimal bind:value={drafts[s.key]}>
                  {#snippet unitChoice()}{@render hoursDays(s)}{/snippet}
                </AmountField>
              {:else if (s.type === 'log_level' || s.type === 'enum') && s.enum}
                <select id={`setting-${s.key}`} bind:value={drafts[s.key]} disabled={!!readOnlyWhy(s)} aria-describedby={whyId(s)}>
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
                  {#each listDrafts[s.key] ?? [] as cidr (cidr)}
                    <span class="cidr-chip">
                      <code>{cidr}</code>
                      <button
                        type="button"
                        class="cidr-remove"
                        title="Remove {cidr}"
                        aria-label="Remove {cidr}"
                        onclick={() => removeEntry(s, cidr)}
                      >
                        <Icon icon="mdi:close" width="14" />
                      </button>
                    </span>
                  {/each}
                  {#if (listDrafts[s.key] ?? []).length === 0}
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
                    <ActionButton action="add" onclick={() => addCidr(s)} />
                  </div>
                  {#if cidrInputErrors[s.key]}
                    <p class="field-error" role="alert">{cidrInputErrors[s.key]}</p>
                  {/if}
                </div>
              {:else if s.type === 'host_list'}
                <!-- Other names for HOPS: the trusted proxies' list builder, with names (Task 5.A5c). -->
                <div class="cidr-builder" data-testid="other-names">
                  {#each listDrafts[s.key] ?? [] as name (name)}
                    <span class="cidr-chip">
                      <code>{name}</code>
                      <button
                        type="button"
                        class="cidr-remove"
                        title="Remove {name}"
                        aria-label="Remove {name}"
                        onclick={() => removeEntry(s, name)}
                      >
                        <Icon icon="mdi:close" width="14" />
                      </button>
                    </span>
                  {/each}
                  {#if (listDrafts[s.key] ?? []).length === 0}
                    <span class="cidr-empty">None — HOPS opens only by the names it always knows.</span>
                  {/if}
                  <div class="cidr-add">
                    <input
                      id={`setting-${s.key}`}
                      type="text"
                      bind:value={cidrDrafts[s.key]}
                      placeholder="e.g. hops.example.lan"
                      autocomplete="off"
                      onkeydown={(e) => handleHostNameKeydown(e, s)}
                    />
                    <ActionButton action="add" onclick={() => addHostName(s)} />
                  </div>
                  {#if cidrInputErrors[s.key]}
                    <p class="field-error" role="alert">{cidrInputErrors[s.key]}</p>
                  {/if}
                  {#if ownNamesNote(s)}
                    <p class="setting-note" role="note" data-testid="own-names">
                      <Icon icon="mdi:information-outline" width="16" /> {ownNamesNote(s)}
                    </p>
                  {/if}
                  {#if (savedList(s).includes(openedBy())) && !(listDrafts[s.key] ?? []).includes(openedBy())}
                    <p class="setting-note" role="status" data-testid="opened-by-name">
                      <Icon icon="mdi:alert-outline" width="16" /> You opened HOPS by {openedBy()}. HOPS won't save the list without it, as it would turn this page away. To remove it, open HOPS by its address first.
                    </p>
                  {/if}
                  {#if turnedAwayShown(s).length > 0}
                    <!-- Never silent: the visits HOPS turned away lately, each with an Add (then Save, as any entry). -->
                    <p class="setting-note" role="status" data-testid="turned-away-note">
                      <Icon icon="mdi:alert-outline" width="16" /> <span><b>Names HOPS turned away:</b> HOPS doesn't know these names, so it didn't open for them. If you open HOPS by one of them, click Add beside it, then Save. If you don't know a name, leave it: nothing was opened.</span>
                    </p>
                    <div class="turned-away" data-testid="turned-away">
                      {#each turnedAwayShown(s) as t (t.name)}
                        <span class="cidr-chip">
                          <span class="turned-away-name">
                            <code>{t.name}</code>
                            <span class="turned-away-when">last {formatDate(t.lastAt, 'dateTime')}</span>
                          </span>
                          <ActionButton action="add" small ariaLabel={`Add ${t.name}`} onclick={() => addHostName(s, t.name)} />
                        </span>
                      {/each}
                    </div>
                  {/if}
                </div>
              {:else if s.type === 'time_zone'}
                <!-- The row's value, where every row shows it (Task 182): one short line, the hour (owner, 2026-11-26); the
                     tick box under the map says the summer time. -->
                {#if zoneNarrow[s.key] && $loadedZoneMap}
                  <!-- Narrow (owner, 2026-11-27): the drop-down of the hours is the row's value, as on every choice row
                       (review 3, finding 1); choosing one does what a click on its cell does. -->
                  {@const band = bandIndexOf($loadedZoneMap, String(drafts[s.key] ?? ''))}
                  {@const nowText = zoneTimeNow(String(drafts[s.key] ?? ''), $hopsMinute, $dateStyle)}
                  <!-- The drop-down, then HOPS's time now in the chosen zone right beside it (Task 191), as a number box has
                       its unit beside it (AmountField); none while HOPS hasn't said its time, or where this browser can't
                       show times in that zone. -->
                  <span class="zone-pick">
                  <select
                    id={`setting-${s.key}`}
                    value={band >= 0 ? String(band) : ''}
                    onchange={(e) => chooseZoneHour(s, e.currentTarget as HTMLSelectElement)}
                    data-testid="zone-map-select"
                  >
                    {#if band < 0}
                      <option value="" disabled>Choose your time zone</option>
                    {/if}
                    {#each $loadedZoneMap.bands as b, i (b.std)}
                      <option value={String(i)}>{offsetText(b.std)}</option>
                    {/each}
                  </select>
                  {#if nowText}
                    <span class="zone-now" data-testid="time-zone-now">· {nowText}</span>
                  {/if}
                  </span>
                {:else}
                  <!-- The hour, then HOPS's time now in that zone on HOPS's clock, "UTC+1 · 14:02 now" (Task 191, owner
                       2026-11-27): moves on at each minute's turn; the hour alone while HOPS hasn't said its time. -->
                  <p class="zone-label" id={`setting-${s.key}`} data-testid="time-zone-label">{zoneRowValue(String(drafts[s.key] ?? ''), $loadedZoneMap, $hopsMinute, $dateStyle)}</p>
                {/if}
                <!-- Read out when the zone changes: the hour and its summer time. -->
                <span class="sr-only" aria-live="polite" data-testid="time-zone-said">{zoneSaid[s.key] ?? ''}</span>
              {:else if s.type === 'host'}
                <input
                  id={`setting-${s.key}`}
                  class="text-setting"
                  type="text"
                  autocomplete="off"
                  spellcheck="false"
                  placeholder="e.g. 192.168.1.5"
                  bind:value={drafts[s.key]}
                />
              {:else if s.type === 'pem'}
                <!-- A list, as the trusted proxies are: each certificate by who it is for and its last day, with
                     Remove; paste one more and Add. -->
                <div class="cidr-builder pem-list" data-testid="syslog-certificates">
                  {#each listDrafts[s.key] ?? [] as pem, i (pem)}
                    <span class="cidr-chip">
                      <span>{certificateWords(s, pem, i)}</span>
                      <button
                        type="button"
                        class="cidr-remove"
                        title="Remove {certificateWords(s, pem, i)}"
                        aria-label="Remove {certificateWords(s, pem, i)}"
                        onclick={() => removeEntry(s, pem)}
                      >
                        <Icon icon="mdi:close" width="14" />
                      </button>
                    </span>
                  {/each}
                  {#if (listDrafts[s.key] ?? []).length === 0}
                    <span class="cidr-empty">None — HOPS checks the server against the certificates this computer already trusts.</span>
                  {/if}
                  <textarea
                    id={`setting-${s.key}`}
                    class="pem-setting"
                    rows="5"
                    spellcheck="false"
                    autocomplete="off"
                    placeholder="e.g. -----BEGIN CERTIFICATE----- …"
                    disabled={!!readOnlyWhy(s)}
                    aria-describedby={whyId(s)}
                    bind:value={pemDrafts[s.key]}
                  ></textarea>
                  {#if !readOnlyWhy(s)}
                    <ActionButton action="add" onclick={() => addCertificate(s)} />
                  {/if}
                  {#if cidrInputErrors[s.key]}
                    <p class="field-error" role="alert">{cidrInputErrors[s.key]}</p>
                  {/if}
                </div>
              {:else if s.type === 'bytes'}
                <AmountField id={`setting-${s.key}`} decimal unit="MB" bind:value={drafts[s.key]} />
              {:else if fixedUnit(s)}
                <AmountField
                  id={`setting-${s.key}`}
                  width={numberWidth(s)}
                  unit={unitText(fixedUnit(s)!, drafts[s.key])}
                  bind:value={drafts[s.key]}
                />
              {:else}
                <AmountField
                  id={`setting-${s.key}`}
                  width={numberWidth(s)}
                  disabled={!!readOnlyWhy(s)}
                  describedby={whyId(s)}
                  bind:value={drafts[s.key]}
                />
              {/if}
              {#if s.unusable !== undefined}
                <div class="adjusted inline" role="status" data-testid={`unusable-${s.key}`}>{unusableNotice(s)}</div>
              {/if}
              {#if perKeyError[s.key]}
                <p class="field-error" role="alert">{perKeyError[s.key]}</p>
              {/if}
            {/snippet}
            {#snippet actions()}
                {#if !readOnlyWhy(s)}
                  <!-- Dimmed when there is nothing to reset, as Discard and Save are: never removed, so the
                       keyboard's place in the row is kept after it is pressed. -->
                  <ActionButton action="reset" small onclick={() => resetToDefault(s)} disabled={!canResetToDefault(s)} />
                  <ActionButton action="discard" small onclick={() => reset(s)} disabled={!isDirty(s)} />
                  <ActionButton action="save" small onclick={() => save(s)} disabled={!isDirty(s)} busy={savingKey === s.key} />
                {/if}
            {/snippet}
          </SettingRow>
          {#if s.key === SYSLOG_SERVER}
            {@render syslogTestRow()}
          {/if}
          {#if s.type === 'time_zone'}
            <!-- The one way to choose the time zone (Task 182): always shown, straight under its row, full width. -->
            <ZoneMap
              id={`setting-${s.key}-map`}
              value={String(drafts[s.key] ?? '')}
              zones={s.zones ?? []}
              onpick={(zone) => pickZone(s, zone)}
              onmode={(narrow) => (zoneNarrow[s.key] = narrow)}
              onsay={(words) => sayZoneTime(s, words)}
            >
              {#snippet below()}
                <!-- Summer time for the chosen hour, under the map (owner, 2026-11-26, as the old computers had it): a tick
                     box; dimmed, with why, when every place on that hour is of one kind. -->
                {#if summerFor(s, $loadedZoneMap)}
                  {@const tick = summerFor(s, $loadedZoneMap)!}
                  <label class="bool-toggle summer-tick" data-testid="time-zone-summer">
                    <input
                      type="checkbox"
                      checked={tick.on}
                      disabled={!tick.canChange}
                      aria-describedby={tick.canChange ? undefined : `setting-${s.key}-summer-why`}
                      onchange={(e) => setSummer(s, (e.currentTarget as HTMLInputElement).checked)}
                    />
                    Change the clock for summer time
                  </label>
                  {#if !tick.canChange}
                    <p class="hint summer-why" id={`setting-${s.key}-summer-why`} data-testid="time-zone-summer-why">{summerReason(tick.std, tick.on)}</p>
                  {/if}
                  {#if $loadedZoneMap && mixedDates($loadedZoneMap, String(drafts[s.key] ?? ''))}
                    <!-- Owner, 2026-11-27: only on an hour whose places change their clocks on different dates. -->
                    <!-- Narrow (owner, 2026-11-27): "Point to a wider window". -->
                    <p class="hint summer-why" data-testid="time-zone-mixed-dates">{zoneNarrow[s.key]
                        ? 'Places on this hour change their clocks on different dates. If yours is wrong, set it from a wider window, where you can click your own area on the map.'
                        : 'Places on this hour change their clocks on different dates. If yours is wrong, click your own area on the map.'}</p>
                  {/if}
                  <!-- A refusal or a failed Save is said once, in the row's usual error place under its control, as on
                       every Settings row (tenet 12; branch review W2): never again here. -->
                {/if}
              {/snippet}
            </ZoneMap>
          {/if}
        {/each}
      </div>
      {/if}
    </section>
  {/each}
  </div>
{/if}

<style>
  .changed-elsewhere p {
    margin: 0 0 0.5rem;
  }

  [data-testid='restart-status'] p {
    margin: 0;
  }
  .restart-steps {
    margin: 0.5em 0 0;
    padding-left: 1.4em;
  }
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

  /* The rows are SettingRow (rulebook "One setting's layout"); its default control column (15rem) fits the
     longest choice here (Listen on: "Every network connection"). Keep choices short; the explanation says why. */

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
    font-size: var(--font-small);
    align-self: flex-start;
    max-width: 100%;
  }

  /* A long entry wraps inside its chip, and its × stays beside it, never under another button (R10; Task 5.A8b, W8). */
  .cidr-chip code {
    min-width: 0;
    overflow-wrap: anywhere;
    background: transparent;
    padding: 0;
    font-family: var(--font-mono);
    color: var(--text-primary);
  }

  .cidr-remove {
    flex-shrink: 0;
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
    background: color-mix(in srgb, var(--color-error) 15%, transparent);
    color: var(--color-error);
  }

  .turned-away {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
  }
  .turned-away .cidr-chip {
    justify-content: space-between;
    align-self: stretch;
  }
  .turned-away-name {
    display: flex;
    flex-direction: column;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .turned-away-when {
    color: var(--text-secondary);
    white-space: nowrap;
  }
  .cidr-empty {
    color: var(--text-secondary);
    font-style: italic;
    font-size: var(--font-small);
  }

  .cidr-add {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
    align-items: stretch;
  }

  /* Wide enough for an address range; Add wraps under it when the column is narrow. */
  .cidr-add input {
    flex: 1 1 13rem;
    min-width: 0;
    font-family: var(--font-mono);
  }

  /* Text settings: a server name, pasted certificates (monospace, full width of the control column). */
  .text-setting,
  .pem-setting {
    width: 100%;
    min-width: 0;
    font-family: var(--font-mono);
  }
  .pem-setting {
    resize: vertical;
    line-height: 1.4;
  }

  /* The time zone's value (Task 182): plain text in the control column, wrapping there. */
  .zone-label {
    margin: 0;
    overflow-wrap: anywhere;
  }
  /* Narrow: the drop-down with HOPS's time now just after it, on one line (Task 191), as AmountField sets a box and its
     unit. */
  .zone-pick {
    display: inline-flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.5rem;
    max-width: 100%;
  }
  .zone-now {
    white-space: nowrap;
  }
  /* The summer-time tick box under the map: app.css .bool-toggle, the one tick-box look; only its place here. */
  .summer-tick {
    margin: 0.5rem 0 0;
  }
  .summer-why {
    margin: 0.25rem 0 0;
  }

  /* A saved value HOPS can't use: what it uses meanwhile, until saved again. */
  .adjusted-banner ul {
    margin: 0.35rem 0 0;
    padding-left: 1.1rem;
  }
  .adjusted.inline {
    margin-top: 0.4rem;
    font-size: var(--font-small);
    color: var(--text-primary);
  }
  /* Restart-pill is now .badge.badge--warning.badge--pill — see app.css */

  /* The start couldn't use the saved port (error), a saved value HOPS can't use (information): app.css
     .status-banner.boxed, the theme's colours; only the layout is here. */
  .fallback-banner,
  .adjusted-banner {
    align-items: flex-start;
    padding: 0.85rem 1.1rem;
    margin: 0 0 1.5rem;
    font-size: inherit;
  }

  .ok {
    color: var(--color-success-text);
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
  .group-note {
    margin: 0 0 0.5rem;
  }
  .collapsed-note {
    margin: 0;
  }


  .muted {
    color: var(--text-secondary);
  }

  /* Phones: the chip row's look is the settings shell's; the groups clear it when jumped to. */
  @media (max-width: 480px) {
    .group {
      scroll-margin-top: calc(var(--chips-top, 60px) + 3.5rem);
    }
  }

</style>
