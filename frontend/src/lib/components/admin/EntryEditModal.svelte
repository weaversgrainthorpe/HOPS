<script lang="ts">
  import { formatDate, dateStyle, formatMinutes } from '#lib/utils/dateTime.ts';
  import Button from '#lib/components/shared/Button.svelte';
  import AmountField from '#lib/components/shared/AmountField.svelte';
  import type { TileItem } from '#lib/types/index.ts';
  import { onDestroy, untrack } from 'svelte';
  import Icon from '@iconify/svelte';
  import Modal from '../shared/Modal.svelte';
  import ActionButton from '../shared/ActionButton.svelte';
  import { editMode } from '#lib/stores/editMode.ts';
  import StatusCheckSetting from '../editor/StatusCheckSetting.svelte';
  import StatusCheckRules from '../editor/StatusCheckRules.svelte';
  import { tileSetting, type TileSetting, type StatusContext } from '#lib/editor/statusChecks.ts';
  import { upCodeRanges, upCodesText } from '#lib/editor/upCodes.ts';
  import type { Link, Note, PictureEntry } from '#lib/generated/wire.ts';
  import SizeSlider from '#lib/components/shared/SizeSlider.svelte';
  import TickOnOff from '#lib/components/shared/TickOnOff.svelte';
  import { OPEN_MODES } from '#lib/generated/lists.ts';
  import { OPEN_MODE_WORDS } from '#lib/utils/openModeWords.ts';
  import { tileSizeOf, type TileSize } from '#lib/editor/editorActions.ts';
  import { isSshUrl, parseSshUrl, buildSshUrl, sshAwayFieldsHold, sshFieldsHold, validateSsh, SSH_DEFAULT_PORT } from '#lib/utils/ssh.ts';
  import { awayUrlProblem, linkUrlProblem } from '#lib/utils/tileUrl.ts';
  import ColourBlock from '../editor/ColourBlock.svelte';
  import TileIconField from './TileIconField.svelte';
  import { textColourOn, type TextColorMode } from '#lib/utils/colorContrast.ts';
  import { lookupAddress, addFoundIcon, checkFrame, type FrameVerdict } from '#lib/utils/api.ts';
  import { FRAME_CHECKING, frameAskFailed, frameAskFailedNotice, frameLine, frameNotice, type FrameLine } from '#lib/utils/frameCheck.ts';
  import { errorReasonShort } from '#lib/utils/errors.ts';
  import { toast } from '#lib/stores/toast.ts';
  import { safeFrameUrl } from '#lib/utils/url.ts';
  import { addPictureEntry } from '#lib/stores/editSession.ts';
  import { NO_ICON, hasIcon, type PageIconChoice } from '#lib/icons/iconPointer.ts';
  import { applyLookup, foundIcon as pagesOwnIcon, lookupFailedMessage, lookupMessage, lookupStillApplies, lookupTarget, shouldLookUp, withHttps, type Suggested } from '#lib/utils/addressLookup.ts';
  import { fieldsForType, sshScriptProblems, startsSignedInOnly } from '#lib/utils/tileType.ts';
  import { getHelperComputers, getHelperActions } from '#lib/utils/api.ts';
  import type { Computer, ActionsView } from '#lib/helper/computers.ts';
  import { rememberComputerNames } from '#lib/helper/runs.ts';
  import NoteLookPreview from '../editor/NoteLookPreview.svelte';
  import {
    NOTE_FOLDS, NOTE_PINS, NOTE_SHAPES, NOTE_TAILS, NOTE_TAPES, PIN_DEFAULT_COLOUR, PIN_METALS, isWideNote, noteFoldOf, noteShapeOf,
    notePinAtOf, notePinOf, noteTailOf, noteTapeOf, pinColourOf, pinMetalOf
  } from '#lib/layout/geometry.ts';
  import type { NoteFold, NotePin, NotePinAt, NoteShape, NoteTail, NoteTape, PinMetal } from '#lib/types/layout.ts';
  import ColorPicker from './ColorPicker.svelte';
  import { editTitle } from '#lib/utils/editTitle.ts';

  interface Props {
    entry: TileItem;
    /**
     * `extra.size` is set only when a Size was picked in the dialog (it sets the tile's span). `extra.iconEntry` (a
     * Discovery row only) is the entry of an icon picked from the list, so the row draws it before the next read.
     */
    onSave: (entry: TileItem, extra: { size?: TileSize; iconEntry?: PictureEntry }) => void;
    onCancel: () => void;
    onDelete?: () => void;
    /** Duplicates the tile (an existing one only), as on the folder dialog. */
    onDuplicate?: () => void;
    /**
     * Opens the Move/Copy dialog (any tab or folder, any dashboard). A tile
     * goes in and comes out with its kind, id and placement untouched (the
     * editor never patches those).
     */
    onMoveCopy?: () => void;
    /** The levels above the tile, so the status-check row can say when a gate above stops it. */
    statusContext?: StatusContext;
    /** Trial-runs a picked size; returns why it can't be done (shown inline), or null. */
    checkSize?: (size: TileSize) => string | null;
    /**
     * Edits a Discovery result row (the tile it will become), not a tile on a dashboard: the confirm
     * button reads Save (it saves to the row), the dialog works outside edit mode, and only the Link
     * and SSH tile types are offered (a found service is an address). Delete, Duplicate and Move or
     * copy to… are dashboard-only: not passed, so not shown.
     */
    forRow?: boolean;
    /** A Discovery row whose site has its own page icon: offered in Icon as "The page's own icon" (TileIconField). */
    pageIcon?: PageIconChoice;
    /** A Discovery row's own icon from HOPS (rowHopsPointer): what its icon cleared by hand stands for (TileIconField). */
    rowHopsIcon?: string;
    /**
     * Edits a tile from a Settings › Dashboards report (ReportRowActions): Save saves straight to its
     * dashboard, so the dialog works outside edit mode. Duplicate and Move or copy to… need the
     * editor: not passed, so not shown.
     */
    outsideEditor?: boolean;
    /** Whoever opened it is saving or deleting the tile (outside edit mode): the dialog waits, and can't be closed. */
    busy?: 'save' | 'delete';
    /** Why the last confirm was refused by HOPS (shown above the buttons; the dialog stays open). */
    saveError?: string;
  }

  let { entry, onSave, onCancel, onDelete, onDuplicate, onMoveCopy, statusContext, checkSize, forRow = false, pageIcon, rowHopsIcon = '', outsideEditor = false, busy, saveError = '' }: Props = $props();

  // Size (one of the five sizes): picking one stages it (checked at once, refusals shown
  // inline); Save passes it as `{ size }` so the editor sets the span on a tab. Not picking passes
  // nothing. Inside a folder the tile shows the folder's contents size; this is its own size.
  // svelte-ignore state_referenced_locally
  const initialSize: TileSize = tileSizeOf(entry);
  let sizeValue = $state<TileSize>(initialSize);
  let sizePicked = $state(false);
  let sizeError = $state<string | null>(null);

  function pickSize() {
    sizePicked = true;
    sizeError = checkSize ? checkSize(sizeValue) : null;
  }

  // Form state initialized from props (intentionally captures initial values)
  // svelte-ignore state_referenced_locally
  let editedEntry = $state<TileItem>({ ...entry });
  /**
   * A link tile's own part as the dialog edits it (its address, away address, how it opens, its status check and
   * the check's rules), written to the tile at Save; a note or remote script tile is saved without one (fieldsForType).
   */
  // svelte-ignore state_referenced_locally
  let link = $state<Link>({ statusCheck: false, ...entry.link });
  /** How it opens, as the drop-down shows it (none chosen = In a new tab); only a changed choice is written. */
  // svelte-ignore state_referenced_locally
  let openMode = $state(entry.link?.openMode ?? 'newtab');
  // A note's look (Task 108): Rounded (Task 134; stored as no shape, value `plain`) or one of the note shapes. Saved with the dialog.
  // svelte-ignore state_referenced_locally
  let noteShape = $state<NoteShape>(noteShapeOf(entry.note?.shape));
  const NOTE_SHAPE_LABELS: Record<NoteShape, string> = {
    plain: 'Rounded', speech: 'Speech bubble', thought: 'Thought bubble', sticky: 'Sticky note',
    pinned: 'Pinned note', taped: 'Taped note', 'index-card': 'Index card'
  };
  // A Pinned note's pin and a Taped note's tape (Task 111). Kept whatever the shape, so switching away and
  // back keeps the choice; the defaults (a red Push pin, Brass, Top) are stored as no key.
  // svelte-ignore state_referenced_locally
  let notePin = $state<NotePin>(notePinOf(entry.note?.pin));
  // svelte-ignore state_referenced_locally
  let pinColour = $state<string>(pinColourOf(entry.note?.pinColor));
  // svelte-ignore state_referenced_locally
  let pinMetal = $state<PinMetal>(pinMetalOf(entry.note?.pinMetal));
  // svelte-ignore state_referenced_locally
  let noteTape = $state<NoteTape>(noteTapeOf(entry.note?.tape));
  const NOTE_PIN_LABELS: Record<NotePin, string> = { push: 'Push pin', round: 'Round pin', flat: 'Flat pin', tack: 'Thumbtack' };
  const PIN_METAL_LABELS: Record<PinMetal, string> = { brass: 'Brass', silver: 'Silver' };
  const NOTE_TAPE_LABELS: Record<NoteTape, string> = { top: 'Top', 'top-corners': 'Top corners', corners: 'All corners' };
  // Task 139: where a bubble's tail (or a thought's bubbles) sit, where a Pinned note's pin goes and whether it droops, and
  // which corner of a Sticky note is folded. Kept whatever the shape, as the pin is; the defaults are stored as no key.
  // svelte-ignore state_referenced_locally
  let noteTail = $state<NoteTail>(noteTailOf(entry.note?.noteTail));
  // svelte-ignore state_referenced_locally
  let notePinAt = $state<NotePinAt>(notePinAtOf(entry.note?.notePinAt));
  // svelte-ignore state_referenced_locally
  let noteDroop = $state<boolean>(entry.note?.noteDroop === true);
  // svelte-ignore state_referenced_locally
  let noteFold = $state<NoteFold>(noteFoldOf(entry.note?.noteFold));
  const SIDE_LABELS: Record<NoteTail, string> = { left: 'Left', centre: 'Centre', right: 'Right' };
  /** Shown left to right as they sit on the note; Centre stays the default (Task 139, owner 2026-11-23). */
  const PIN_AT_ORDER: readonly NotePinAt[] = ['left', 'centre', 'right'];
  const DROOP_CHOICES: { value: boolean; label: string }[] = [{ value: false, label: 'Straight' }, { value: true, label: 'Droops' }];
  /** A note on a tab made wider than its Size (Task 108): picking a Size makes it that Size's square again. */
  // svelte-ignore state_referenced_locally
  const wasWide = isWideNote(entry);
  let showIconEditor = $state(false);
  // Text colour: Auto (missing), Light or Dark, the same control and warning as the folder dialog.
  const modeOf = (e: TileItem): TextColorMode => (e.textColor === 'light' || e.textColor === 'dark' ? e.textColor : 'auto');
  // svelte-ignore state_referenced_locally
  let textColor = $state<TextColorMode>(modeOf(entry));
  const textOn = $derived(textColourOn(editedEntry.color, textColor));
  // Status check: On / Off (a tile with no setting is Off). Saved with the dialog.
  // svelte-ignore state_referenced_locally
  const initialStatus = tileSetting(entry);
  let statusSetting = $state<TileSetting>(initialStatus);
  // The tile's own status rules, as typed in the dialog (shown only while the check is On). A stored
  // value, even an invalid one, is shown as it is; only a changed field is written on Save.
  // svelte-ignore state_referenced_locally
  const storedCheck = entry.link;
  const ruleText = (v: unknown) => (v === undefined || v === null ? '' : String(v));
  const initialRules = {
    timeoutSeconds: ruleText(storedCheck?.timeoutSeconds),
    upMode: (storedCheck?.upCodes?.length ? 'custom' : 'normal') as 'normal' | 'custom',
    // The ranges a link holds, shown as the text the box takes ("200-299, 404"); read back at Save.
    upCodes: upCodesText(storedCheck?.upCodes),
    mustContain: ruleText(storedCheck?.mustContain)
  };
  let ruleTimeout = $state(initialRules.timeoutSeconds);
  let ruleUpMode = $state<'normal' | 'custom'>(initialRules.upMode);
  let ruleUpCodes = $state(initialRules.upCodes);
  let ruleMust = $state(initialRules.mustContain);
  let rulesValid = $state(true);

  // Update editedEntry when entry prop changes.
  $effect(() => {
    editedEntry = { ...entry };
    link = { statusCheck: false, ...entry.link };
    openMode = entry.link?.openMode ?? 'newtab';
    textColor = modeOf(entry);
    kind = kindOf(entry);
    const f = parseSshUrl(entry.link?.url ?? '');
    sshHost = f?.host ?? '';
    sshPort = f?.port ?? SSH_DEFAULT_PORT;
    sshUser = f?.user ?? '';
    const af = parseSshUrl(entry.link?.awayUrl ?? '');
    sshAwayHost = af?.host ?? '';
    sshAwayPort = af?.port ?? SSH_DEFAULT_PORT;
    awayUrlText = entry.link?.awayUrl ?? '';
    lastLookedUp = entry.link?.url ?? '';
    suggested = null;
    lookupStatus = '';
    lookupFailed = false;
    frameFor = '';
    frameAsk = null;
    frameShown = null;
    resetScript(entry);
    // A tile already set to Inside HOPS: ask once as the dialog opens, so the line says the answer (the admin's
    // own action, opening its dialog).
    untrack(checkFrameNow);
    // The form as opened: Duplicate copies the SAVED tile, so it waits while this differs.
    baseline = untrack(formSnapshot);
  });

  /** Everything the dialog can change, as one string (compared with the form as opened). */
  function formSnapshot(): string {
    return JSON.stringify([editedEntry, link, openMode, noteShape, notePin, pinColour, pinMetal, noteTape, noteTail, notePinAt, noteDroop, noteFold, textColor, statusSetting, ruleTimeout, ruleUpMode, ruleUpCodes, ruleMust, sizeValue, kind, sshHost, sshPort, sshUser, sshAwayHost, sshAwayPort, awayUrlText, scriptComputer, scriptAction, scriptShowOutput, scriptWhenClicked, scriptSignedInOnly, stopTicked, stopAmount, stopUnit]);
  }
  let baseline = $state<string | null>(null);
  /** Unsaved changes in the dialog: Duplicate and Move or copy to… take the saved tile, without them, so both wait. */
  const dirty = $derived(baseline !== null && formSnapshot() !== baseline);

  // The Tile type dropdown: Link, SSH (a link tile whose ssh:// URL is built from
  // Host/Port/User), Remote script (kind script: runs a script on a computer through the HOPS helper there) or Note.
  // A link tile whose URL starts with ssh:// opens as SSH when the SSH fields hold both its addresses in full;
  // otherwise as a Link, where both show as they are and nothing is lost at Save.
  type Kind = 'link' | 'ssh' | 'script' | 'note';
  function kindOf(e: TileItem): Kind {
    if (e.kind === 'note') return 'note';
    if (e.kind === 'script') return 'script';
    return sshFieldsHold(e.link?.url, e.link?.awayUrl) ? 'ssh' : 'link';
  }

  // --- Remote script fields (kind script, its script part). No time limit is stored as absent; the rest is always
  // said (the script part holds each as a yes/no or a choice). The server's rules are checked before Save (sshScriptProblems). ---
  type StopUnit = 'minutes' | 'hours';
  const SCRIPT_ICON = 'mdi:script-text-play-outline';
  // svelte-ignore state_referenced_locally
  let scriptComputer = $state(entry.script?.computer ?? '');
  // svelte-ignore state_referenced_locally
  let scriptAction = $state(entry.script?.action ?? '');
  // svelte-ignore state_referenced_locally
  let scriptShowOutput = $state(entry.script?.showOutput !== false);
  // svelte-ignore state_referenced_locally
  let scriptWhenClicked = $state<'run' | 'confirm'>(entry.script?.whenClicked === 'confirm' ? 'confirm' : 'run');
  // svelte-ignore state_referenced_locally
  let scriptSignedInOnly = $state(startsSignedInOnly(entry));
  let stopTicked = $state(false);
  let stopAmount = $state('');
  let stopUnit = $state<StopUnit>('minutes');
  let scriptShowErrors = $state(false);
  function resetScript(e: TileItem) {
    scriptComputer = e.script?.computer ?? '';
    scriptAction = e.script?.action ?? '';
    scriptSignedInOnly = startsSignedInOnly(e);
    scriptShowOutput = e.script?.showOutput !== false;
    scriptWhenClicked = e.script?.whenClicked === 'confirm' ? 'confirm' : 'run';
    const m = typeof e.script?.stopAfterMinutes === 'number' ? e.script?.stopAfterMinutes : undefined;
    stopTicked = m !== undefined;
    // The unit in a const: reading stopUnit here would make the effect that fills the form run again, and reset it,
    // whenever the admin changes the unit.
    const unit: StopUnit = m !== undefined && m % 60 === 0 ? 'hours' : 'minutes';
    stopUnit = unit;
    stopAmount = m === undefined ? '' : String(unit === 'hours' ? m / 60 : m);
  }
  // svelte-ignore state_referenced_locally
  resetScript(entry);
  /** The limit in minutes as typed (NaN when it isn't a number), or undefined when not ticked. */
  const stopMinutes = $derived.by(() => {
    if (!stopTicked) return undefined;
    const raw = String(stopAmount ?? '').trim();
    const n = raw === '' ? NaN : Number(raw);
    return stopUnit === 'hours' ? n * 60 : n;
  });
  const scriptErrors = $derived.by(() => sshScriptProblems({ computer: scriptComputer, action: scriptAction, stopAfterMinutes: stopMinutes, typed: actionList.kind !== 'listed' }));
  /** Ticking Stop it after with nothing typed offers 5 minutes (a sensible start, like the settings page). */
  function onStopTick() {
    if (stopTicked && String(stopAmount ?? '').trim() === '') {
      stopAmount = '5';
      stopUnit = 'minutes';
    }
  }

  // The Computer list comes from HOPS (Settings › HOPS helpers; asked once per dialog, only for a remote
  // script tile). A stored computer HOPS doesn't know (an imported dashboard, a removed computer) is
  // shown as unknown, never dropped quietly; a failed list says why.
  type ComputerList = { kind: 'idle' } | { kind: 'loading' } | { kind: 'listed'; computers: Computer[] } | { kind: 'failed'; why: string };
  let computerList = $state<ComputerList>({ kind: 'idle' });
  async function loadComputers() {
    if (computerList.kind !== 'idle') return;
    computerList = { kind: 'loading' };
    try {
      const listed = await getHelperComputers();
      rememberComputerNames(listed);
      computerList = { kind: 'listed', computers: listed };
    } catch (e) {
      computerList = { kind: 'failed', why: e instanceof Error ? e.message : String(e) };
    }
  }
  const computers = $derived(computerList.kind === 'listed' ? computerList.computers : []);
  const chosenComputer = $derived(computers.find((c) => c.id === scriptComputer));
  /** The stored computer isn't one HOPS has (only known once the list came). */
  const computerUnknown = $derived(computerList.kind === 'listed' && scriptComputer !== '' && !chosenComputer);

  // The Action list is asked live from the chosen computer, through HOPS, and says when it came ("as of").
  // No list (couldn't reach it, its folder can't be read, it's empty, or HOPS couldn't ask): a text box,
  // saying why. Nothing old is ever shown as current.
  type ActionList =
    | { kind: 'idle' }
    | { kind: 'loading' }
    | { kind: 'listed'; at: string; listing: NonNullable<ActionsView['listing']> }
    | { kind: 'empty'; at: string; folder: string; name: string }
    | { kind: 'none'; why: string };
  let actionList = $state<ActionList>({ kind: 'idle' });
  let actionsFor = '';
  // Choosing another computer carries the chosen script over only if that computer has it; otherwise the
  // script is cleared and a note says why (a script missing from the tile's OWN computer still stays, marked).
  let carry: string | null = null;
  let carryNote = $state('');
  function onComputerPicked() {
    scriptShowErrors = true;
    carry = scriptAction.trim() || null;
    carryNote = '';
  }
  async function loadActions(id: string, name: string) {
    actionsFor = id;
    actionList = { kind: 'loading' };
    let next: ActionList;
    try {
      const v = await getHelperActions(id);
      const l = v.listing;
      if (!l) {
        next = { kind: 'none', why: v.problem }; // couldn't reach it: the server's words
      } else if (l.folderError) {
        next = { kind: 'none', why: l.folderError }; // the helper's words, naming the folder
      } else if (l.actions.length === 0) {
        next = { kind: 'empty', at: v.at, folder: l.folder, name };
      } else {
        next = { kind: 'listed', at: v.at, listing: l };
      }
    } catch (e) {
      next = { kind: 'none', why: `Couldn't get the scripts on "${name}": ${e instanceof Error ? e.message : String(e)}` };
    }
    if (actionsFor !== id) return; // a later choice of computer wins
    actionList = next;
    if (carry !== null) {
      const had = carry;
      carry = null;
      if (next.kind === 'listed' && !next.listing.actions.some((a) => a.name === had)) {
        scriptAction = '';
        carryNote = `"${had}" isn't in the HOPS actions folder on "${name}". Choose one of its scripts.`;
      }
    }
  }
  $effect(() => {
    if (kind === 'script') void untrack(loadComputers);
  });
  $effect(() => {
    if (kind !== 'script' || computerList.kind !== 'listed') return;
    const c = chosenComputer;
    untrack(() => {
      if (!c) {
        actionsFor = '';
        actionList = { kind: 'idle' };
      } else if (actionsFor !== c.id) {
        void loadActions(c.id, c.name);
      }
    });
  });
  /** "9 Nov 2026, 14:03": when the live list came. */
  function listedAt(iso: string | null): string {
    return formatDate(iso, 'dateTime', $dateStyle); // "an unknown time" when it can't be read
  }
  const listedNames = $derived(actionList.kind === 'listed' ? actionList.listing.actions.map((a) => a.name) : []);
  /** "In short": what a click on this tile does, in one sentence (once a computer and script are chosen). */
  const inShort = $derived.by(() => {
    const script = scriptAction.trim();
    if (!chosenComputer || !script) return null;
    const as = chosenComputer.account ? ` as ${chosenComputer.account}` : '';
    const out = scriptShowOutput ? 'and shows what it prints' : 'and shows a message when it starts and ends';
    const parts = [`${as} ${out}.`];
    if (stopMinutes !== undefined && !scriptErrors.stopAfter) parts.push(`HOPS stops it after ${formatMinutes(stopMinutes)}.`);
    parts.push(scriptSignedInOnly ? 'Only people signed in to HOPS can run it.' : 'Anyone who can see this dashboard can run it.');
    if (scriptWhenClicked === 'confirm') parts.push('It asks first.');
    return { script, computer: chosenComputer.name, tail: parts.join(' ') };
  });
  /** A chosen action fills an empty name (or one that was only the previous action). */
  function pickAction(next: string) {
    const prev = scriptAction;
    scriptAction = next;
    carryNote = '';
    const name = (editedEntry.name ?? '').trim();
    if (next && (name === '' || name === prev)) editedEntry.name = next;
  }
  // svelte-ignore state_referenced_locally
  let kind = $state<Kind>(kindOf(entry));
  // svelte-ignore state_referenced_locally
  const initialSsh = parseSshUrl(entry.link?.url ?? '');
  let sshHost = $state(initialSsh?.host ?? '');
  let sshPort = $state(initialSsh?.port ?? SSH_DEFAULT_PORT);
  let sshUser = $state(initialSsh?.user ?? '');
  // Errors show once a field is left or Save is tried (never silently refused).
  let sshShowErrors = $state(false);
  const sshErrors = $derived(validateSsh({ host: sshHost, port: sshPort, user: sshUser }));
  // Home/Away: an SSH tile's away address is its own host and port (same user), built into an
  // ssh:// awayUrl exactly like the home one. Blank away host: no away address.
  // svelte-ignore state_referenced_locally
  const initialAwaySsh = parseSshUrl(entry.link?.awayUrl ?? '');
  let sshAwayHost = $state(initialAwaySsh?.host ?? '');
  let sshAwayPort = $state(initialAwaySsh?.port ?? SSH_DEFAULT_PORT);
  const sshAwayErrors = $derived(
    sshAwayHost.trim() ? validateSsh({ host: sshAwayHost, port: sshAwayPort, user: sshUser }) : {}
  );
  // SSH chosen by hand: the away address the tile had, when the SSH fields can't hold it as it is. Said before Save.
  let awayBeforeSsh = $state('');
  const sshAwayLost = $derived(!sshAwayFieldsHold(awayBeforeSsh, sshUser));
  // A link tile's away address: optional, checked like any tile address.
  // A saved address HOPS doesn't open (rdp:, vnc: … kept from v2) says so as soon as the dialog
  // opens: the tile can't be saved with it, and Cancel leaves it as it is.
  // svelte-ignore state_referenced_locally
  let awayShowError = $state(!!entry.link?.awayUrl && awayUrlProblem(entry.link?.awayUrl, entry.link?.awayUrl) !== null);
  // svelte-ignore state_referenced_locally
  let awayUrlText = $state(entry.link?.awayUrl ?? '');
  const awayError = $derived(awayUrlProblem(awayUrlText, entry.link?.awayUrl));
  // A link tile's URL: checked here as a save would, so a typo is caught in the dialog.
  // svelte-ignore state_referenced_locally
  let urlShowError = $state(entry.kind !== 'note' && !!entry.link?.url && linkUrlProblem(entry.link?.url, entry.link?.url) !== null);
  const urlError = $derived(linkUrlProblem(link.url, entry.link?.url));
  const isSsh = $derived(kind === 'ssh');
  // ssh:// can't be framed: the iframe and popup modes are unavailable for it.
  const sshLike = $derived(isSsh || (kind === 'link' && isSshUrl(link.url)));

  // Fill in Name and Icon from the Address (batch T): when the Address is left (blur, Tab, Enter) with an
  // http(s) address that changed since the last lookup, the server suggests a name and icon. Never over
  // what the admin typed or picked (addressLookup.applyLookup); always said in a status line.
  // svelte-ignore state_referenced_locally
  let lastLookedUp = $state(entry.link?.url ?? '');
  let suggested = $state<Suggested | null>(null);
  let lookupStatus = $state('');
  let lookupBusy = $state(false);
  let lookupSeq = 0;
  /** The line says a failure (not reached, or the lookup itself failed): drawn in the warning colour. */
  let lookupFailed = $state(false);

  /**
   * The admin moved on while the lookup ran (another address, or no longer a link tile): its answer is
   * dropped, the line cleared, and the address in the field is looked up when it is next left.
   */
  function dropIfStale(lookedUp: string): boolean {
    if (lookupStillApplies(kind, link.url, lookedUp)) return false;
    lookupStatus = '';
    lookupFailed = false;
    lookupBusy = false;
    lastLookedUp = '';
    return true;
  }

  async function lookUpAddress(): Promise<void> {
    if (kind !== 'link' || !shouldLookUp(link.url, lastLookedUp)) return;
    const target = lookupTarget(link.url)!;
    lastLookedUp = target.url;
    const seq = ++lookupSeq;
    lookupBusy = true;
    lookupFailed = false;
    lookupStatus = 'Looking up…';
    try {
      const res = await lookupAddress(target.url);
      if (seq !== lookupSeq) return; // the address changed again: a newer lookup answers
      if (dropIfStale(target.url)) return;
      const r = applyLookup(
        { name: editedEntry.name ?? '', icon: editedEntry.icon === NO_ICON ? '' : (editedEntry.icon ?? ''), found: foundIcon },
        suggested,
        res,
        { takesPageIcon: !forRow }
      );
      // No icon is the admin's choice: a lookup never puts an icon over it.
      if (editedEntry.icon === NO_ICON) {
        r.filled.icon = false;
        delete r.filled.iconCleared;
      }
      if (r.filled.name) editedEntry.name = r.fields.name;
      if (r.filled.icon || r.filled.iconCleared) {
        editedEntry.icon = r.fields.icon;
      }
      // Whichever icon the tile shows: the page's own icon held is this address's, for when the admin's is cleared.
      if (res.reached) foundIcon = forRow ? '' : pagesOwnIcon(res);
      suggested = r.suggested;
      lookupFailed = !res.reached;
      lookupStatus = lookupMessage(res, { ...r.filled, iconSet: !!editedEntry.icon }, { takesPageIcon: !forRow });
    } catch (e) {
      if (seq !== lookupSeq) return;
      if (dropIfStale(target.url)) return;
      lookupFailed = true;
      lookupStatus = lookupFailedMessage(target.host, e);
      lastLookedUp = ''; // a failed request can be tried again by leaving the field again
    } finally {
      if (seq === lookupSeq) lookupBusy = false;
    }
  }

  /**
   * Leaving the Address: a bare address ("nas.example.lan") gets https:// in the field, where the admin
   * sees it, and is then checked and looked up like any full address.
   */
  function leaveAddress() {
    const full = withHttps(link.url);
    if (full !== null) link.url = full;
    urlShowError = true;
    void lookUpAddress();
    checkFrameNow();
  }

  /**
   * Enter in the Address looks it up (when it changed) instead of saving straight away; a bare address
   * gets https:// first, as when the field is left.
   */
  function addressKeydown(e: KeyboardEvent) {
    if (e.key !== 'Enter' || kind !== 'link') return;
    if (withHttps(link.url) !== null) {
      e.preventDefault();
      leaveAddress();
    } else if (shouldLookUp(link.url, lastLookedUp)) {
      e.preventDefault();
      void lookUpAddress();
    }
  }

  // Inside HOPS (R3.6-IH): some sites don't let other pages show them, and the window then stays blank with nothing
  // to say why. When Inside HOPS is chosen (or the address is left while it is), HOPS asks the site once and reads its
  // answer: it opens, it doesn't (say so, and what to choose instead), or HOPS couldn't check (and why). Never blocks
  // saving. Saved before the answer came (or without one): the answer comes as a notice when it needs attention.
  /** The address the last check was for ('' = none), its answer as it will be shown, and the request itself. */
  let frameFor = $state('');
  let frameShown = $state<FrameLine | null>(null);
  /** HOPS's answer as the dialog line, with the answer itself (or why HOPS couldn't be asked). */
  type FrameAnswer = FrameLine & { verdict?: FrameVerdict; why?: string };
  let frameAsk: Promise<FrameAnswer> | null = null;
  /** The address to ask about: a web address, while Inside HOPS is chosen for a link tile; else null. */
  function frameTarget(): string | null {
    if (kind !== 'link' || openMode !== 'iframe' || sshLike) return null;
    const url = safeFrameUrl((link.url ?? '').trim());
    return url && /^https?:\/\//i.test(url) ? url : null; // a HOPS page (/…) is HOPS's own: nothing to ask
  }
  /** Asks HOPS about `url` (once per address), showing the line while the dialog is open. */
  function askFrame(url: string) {
    if (frameFor === url && frameAsk) return frameAsk;
    frameFor = url;
    frameShown = null;
    const ask: Promise<FrameAnswer> = checkFrame(url).then(
      (v): FrameAnswer => ({ ...frameLine(v), verdict: v }),
      (e): FrameAnswer => ({ ...frameAskFailed(errorReasonShort(e)), why: errorReasonShort(e) })
    );
    frameAsk = ask;
    void ask.then((line) => {
      if (frameAsk === ask && frameFor === url) frameShown = { text: line.text, warn: line.warn };
    });
    return ask;
  }
  /** Inside HOPS chosen, or the address left: ask when there is something new to ask; otherwise the line goes. */
  function checkFrameNow() {
    const url = frameTarget();
    if (!url) {
      frameFor = '';
      frameAsk = null;
      frameShown = null;
      return;
    }
    if (url !== frameFor) void askFrame(url);
  }
  /** Save: the answer the admin hasn't seen yet comes as a notice (only when it needs attention). */
  function frameAfterSave(name: string) {
    const url = frameTarget();
    if (!url) return;
    const changed = openMode !== (entry.link?.openMode ?? 'newtab') || url !== safeFrameUrl((entry.link?.url ?? '').trim());
    if (!changed || (frameFor === url && frameShown)) return;
    void askFrame(url).then((line) => {
      const text = line.verdict ? frameNotice(name, line.verdict) : frameAskFailedNotice(name, line.why ?? '');
      if (text) toast.warning(text, 0); // stays until dismissed, as HOPS's other notices that need action do
    });
  }

  function pickKind() {
    editedEntry.kind = kind === 'note' ? 'note' : kind === 'script' ? 'script' : 'link';
    if (kind === 'script' && !editedEntry.icon) editedEntry.icon = SCRIPT_ICON;
    if (kind === 'ssh') {
      const f = parseSshUrl(link.url ?? '');
      if (f) { sshHost = f.host; sshPort = f.port; sshUser = f.user; }
      if (!editedEntry.icon) editedEntry.icon = 'mdi:console';
      const af = parseSshUrl(awayUrlText);
      if (af) { sshAwayHost = af.host; sshAwayPort = af.port; }
      awayBeforeSsh = sshAwayFieldsHold(awayUrlText, sshUser) ? '' : awayUrlText;
    } else if (kind === 'link' && sshHost.trim() && Object.keys(sshErrors).length === 0
      && (!link.url || isSshUrl(link.url))) {
      // SSH -> Link keeps what was typed, as the URL.
      link.url = buildSshUrl({ host: sshHost, port: sshPort, user: sshUser });
      // An away address the SSH fields couldn't hold stays as it was, as the note under them says.
      if (!sshAwayLost && sshAwayHost.trim() && Object.keys(sshAwayErrors).length === 0 && (!awayUrlText.trim() || isSshUrl(awayUrlText))) {
        awayUrlText = buildSshUrl({ host: sshAwayHost, port: sshAwayPort, user: sshUser });
      }
    }
  }

  // Close modal when edit mode is turned off
  $effect(() => {
    if (!forRow && !outsideEditor && !$editMode) {
      onCancel();
    }
  });

  function handleBeforeClose(): boolean {
    // Held while the page's own icon is being added, or whoever opened it saves or deletes the tile (as Edit dashboard
    // is while it saves): a Cancel that didn't cancel would be a lie, since the save then goes on, on whatever tile is
    // open by then.
    if (waiting) return false;
    if (showIconEditor) {
      showIconEditor = false;
      return false;
    }
    return true;
  }

  // Derived: are we editing a note tile? Notes have no URL / open-mode /
  // status check, so the form hides those fields when this is true. A note's
  // icon is optional (none: drawn as text only, exactly as before).
  let isNote = $derived(kind === 'note');
  // The title names the tile or note as the dialog opened (Task 124), so it doesn't change as you
  // type or pick another Tile type. A Discovery row's tile to add keeps its own words.
  const heading = $derived(
    forRow ? { title: 'Edit the tile to add', titleName: entry.name?.trim() || undefined }
    : editTitle(entry.kind === 'note' ? 'note' : 'tile', entry.name, !entry.id)
  );
  const isScript = $derived(kind === 'script');

  // No icon (noIcon): a link (or SSH) tile drawn as text only (TileIconField). A note is text only
  // without an icon anyway, so for a note No icon just removes the icon.

  // The page's own icon (the lookup's offer, a data: address, held beside the empty pointer) is saved as one of your
  // icons (Settings › Icons, Discovered) when the tile is saved: the tile holds the answer's pointer (yours:<id>) and
  // the answer's entry is added to the draft's icons as sent. A failure is said here and the dialog stays open
  // (choose another icon, or No icon). A cancelled dialog saves nothing. A Discovery row offers its site's own icon
  // as the pointer "page" instead (TileIconField's page): Add makes it one of your icons.
  let foundIcon = $state('');
  const foundOffered = $derived(!forRow && kind === 'link' && foundIcon !== '' && !(editedEntry.icon ?? '').trim());
  let iconSaveError = $state('');
  /** Save waits for HOPS to add the icon: the form can't be used or closed meanwhile, and Save shows it is working. */
  let iconSaving = $state(false);
  const waiting = $derived(iconSaving || !!busy);
  /** The name left empty: said under it (Task 5.A8c, S5; the folder dialog's "A folder needs a name."). */
  let nameProblem = $state('');
  let pinPicker = $state<ColorPicker>();
  let colourBlock = $state<ColourBlock>();
  // The dialog has gone (the browser's Back, or editing ended): a save still waiting for its icon must not land on the
  // tile opened next.
  let gone = false;
  onDestroy(() => (gone = true));

  async function handleSave() {
    if (waiting) return;
    iconSaveError = '';
    nameProblem = (editedEntry.name ?? '').trim() ? '' : isNote ? 'A note needs a name.' : 'A tile needs a name.';
    if (nameProblem) return;
    if (pinPicker?.refusal() || colourBlock?.refusal()) return; // shown under the colour code
    if (foundOffered) {
      iconSaving = true;
      try {
        const saved = await addFoundIcon(foundIcon, (editedEntry.name ?? '').trim());
        editedEntry.icon = saved.entry.ref;
        iconEntry = saved.entry;
        foundIcon = '';
      } catch (e) {
        iconSaveError = `Not saved: ${e instanceof Error && e.message ? errorReasonShort(e) : "the page's icon couldn't be added to your icons"}. Choose another icon, or No icon, and save again.`;
        return;
      } finally {
        iconSaving = false;
      }
      if (gone) return;
    }
    finishSave();
  }

  // The entry of the icon picked for it (or of the page's own icon, once saved): added to the draft's icons only when
  // the tile is saved, as its pointer's entry (never at the pick: Cancel leaves the draft as it was).
  let iconEntry = $state<PictureEntry | undefined>(undefined);
  function addPickedIcon() {
    if (iconEntry && iconEntry.ref === editedEntry.icon) addPictureEntry('icons', iconEntry);
  }

  function finishSave() {
    if (isScript) {
      scriptShowErrors = true;
      if (Object.keys(scriptErrors).length > 0) return;
      if (sizePicked) {
        sizeError = checkSize ? checkSize(sizeValue as TileSize) : null;
        if (sizeError) return;
        editedEntry.size = sizeValue as TileSize;
      }
      editedEntry.textColor = textColor === 'auto' ? undefined : textColor;
      const fields = {
        ...editedEntry,
        // The script part: no time limit is absent.
        script: {
          computer: scriptComputer, action: scriptAction, showOutput: scriptShowOutput, whenClicked: scriptWhenClicked,
          signedInOnly: scriptSignedInOnly, ...(stopMinutes !== undefined ? { stopAfterMinutes: stopMinutes } : {})
        }
      };
      addPickedIcon();
      onSave(withCleared(fields, fieldsForType(fields, 'script')), sizePicked ? { size: sizeValue as TileSize } : {});
      return;
    }
    if (isSsh) {
      sshShowErrors = true;
      if (Object.keys(sshErrors).length > 0 || Object.keys(sshAwayErrors).length > 0) return;
      editedEntry.kind = 'link';
      link.url = buildSshUrl({ host: sshHost, port: sshPort, user: sshUser });
      if (sshAwayHost.trim()) link.awayUrl = buildSshUrl({ host: sshAwayHost, port: sshAwayPort, user: sshUser });
      else link.awayUrl = undefined; // undefined = removed on save
    } else if (!isNote) {
      urlShowError = true;
      awayShowError = true;
      if (urlError || awayError) return;
      // Optional: a blank away address is absent, never an empty string.
      if (awayUrlText.trim()) link.awayUrl = awayUrlText.trim();
      else link.awayUrl = undefined; // undefined = removed on save
    }
    // Auto is the default: stored as no key (missing = Auto).
    editedEntry.textColor = textColor === 'auto' ? undefined : textColor;
    if (sshLike && (openMode === 'iframe' || openMode === 'popup')) openMode = 'sametab';
    if (sizePicked) {
      // Re-checked at Save (the draft may have changed); a refusal stays in the dialog, inline.
      sizeError = checkSize ? checkSize(sizeValue as TileSize) : null;
      if (sizeError) return;
      editedEntry.size = sizeValue as TileSize;
    }
    // For note tiles, clear out the link-only fields so the saved record
    // is clean (no stale URL / open mode / status check left behind from a
    // previous link form). A note's icon is its own (optional, batch T): kept.
    // A note's own part (decision 4: the dialog keeps every choice whatever the shape, so Speech bubble and back keeps
    // the pin; saved with a shape that doesn't use one, the server drops it and says so). The defaults are stored as
    // no key: Rounded (`plain`), Push pin, red, Brass, Top, Left, Centre, Straight, Right. A link or remote script tile
    // has no note part (fieldsForType).
    if (isNote) {
      const note: Note = { noteDroop };
      if (noteShape !== 'plain') note.shape = noteShape;
      if (notePin !== 'push') note.pin = notePin;
      if (pinColour.toLowerCase() !== PIN_DEFAULT_COLOUR) note.pinColor = pinColour;
      if (pinMetal !== 'brass') note.pinMetal = pinMetal;
      if (noteTape !== 'top') note.tape = noteTape;
      if (noteTail !== 'left') note.noteTail = noteTail;
      if (notePinAt !== 'centre') note.notePinAt = notePinAt;
      if (noteFold !== 'right') note.noteFold = noteFold;
      editedEntry.note = note;
    }
    // A note has no link part: fieldsForType leaves it out.
    if (!isNote) {
      // Only a changed choice is written; how it opens, unchanged, keeps what was stored (none = In a new tab).
      if (openMode !== (entry.link?.openMode ?? 'newtab')) link.openMode = openMode;
      if (statusSetting !== initialStatus) link.statusCheck = statusSetting === 'on';
      if (statusSetting === 'on') applyRules();
      // No address yet: no url at all (the tile shows "No address" in edit mode), never an empty one.
      if (!link.url) delete link.url;
      editedEntry.link = $state.snapshot(link);
    }
    // With no icon drawn there is no icon look (a tile with No icon, a note with none: the server's dropIconLook,
    // Task 5.A3c): its icon background and icon opacity are not saved (cleared, so the save removes them).
    if (isNote ? !hasIcon(editedEntry.icon) : editedEntry.icon === NO_ICON) {
      editedEntry.iconBgColor = undefined;
      editedEntry.iconOpacity = undefined;
    }
    // A tile that was another kind loses that kind's own part (cleared, so the save removes it).
    addPickedIcon();
    if (!isNote && !forRow) frameAfterSave(editedEntry.name ?? '');
    const extra: { size?: TileSize; iconEntry?: PictureEntry } = sizePicked ? { size: sizeValue as TileSize } : {};
    if (forRow && iconEntry && iconEntry.ref === editedEntry.icon) extra.iconEntry = iconEntry;
    onSave(withCleared(editedEntry, fieldsForType(editedEntry, editedEntry.kind)), extra);
  }

  /** `typed` with every field of `from` that fieldsForType dropped set to undefined (= removed on save). */
  function withCleared(from: TileItem, typed: TileItem): TileItem {
    const out: Record<string, unknown> = { ...typed };
    for (const k of Object.keys(from)) if (!(k in out)) out[k] = undefined;
    return out as unknown as TileItem;
  }

  /**
   * Writes the changed rule fields into the link part: empty/Normal removes the key (absent = today). The codes
   * box's text becomes ranges here; Save is off while the box holds text it can't read (StatusCheckRules).
   */
  function applyRules() {
    if (ruleTimeout !== initialRules.timeoutSeconds) {
      if (ruleTimeout.trim() === '') delete link.timeoutSeconds;
      else link.timeoutSeconds = Number(ruleTimeout.trim());
    }
    if (!sshLike) {
      const codes = ruleUpMode === 'custom' ? ruleUpCodes.trim() : '';
      if (ruleUpMode !== initialRules.upMode || ruleUpCodes !== initialRules.upCodes) {
        // Text the box can't read never gets here: Save is off while it holds any (rulesValid), and Enter with it.
        const read = upCodeRanges(codes);
        if (read.ok && read.ranges.length > 0) link.upCodes = read.ranges;
        else if (read.ok) delete link.upCodes;
      }
      if (ruleMust !== initialRules.mustContain) {
        if (ruleMust === '') delete link.mustContain;
        else link.mustContain = ruleMust.trim();
      }
    }
  }

  // The editor's delete asks (once, with the same words as right-click › Delete); this dialog
  // never asks a second time.
  function handleDelete() {
    onDelete?.();
  }

  // Icon picking, uploading, and clearing all live in TileIconField (the summary and IconEditModal).
</script>

<!-- Shared by the link, note and SSH layouts (each draws them in its own place). -->
{#snippet nameAndDescription()}
    <div class="form-group full-width">
      <label for="name">Name *</label>
      <input
        id="name"
        type="text"
        bind:value={editedEntry.name}
        required
        placeholder={isNote ? 'Note heading' : 'e.g. Router'}
        aria-invalid={nameProblem ? 'true' : undefined}
      />
      {#if nameProblem}<p class="field-error" role="alert">{nameProblem}</p>{/if}
    </div>

    <div class="form-group full-width">
      <label for="description">{isNote ? 'Body text' : 'Description'}</label>
      {#if isNote}
        <textarea
          id="description"
          bind:value={editedEntry.description}
          placeholder="Note text — appears under the heading"
          rows="3"
        ></textarea>
      {:else}
        <input
          id="description"
          type="text"
          bind:value={editedEntry.description}
          placeholder="Optional"
        />
      {/if}
    </div>
{/snippet}

{#snippet sizeField()}
  <SizeSlider
    id="size"
    label="Size"
    value={sizeValue}
    onchange={(v) => { sizeValue = v; pickSize(); }}
    invalid={!!sizeError}
    describedby={[sizeError ? 'size-error' : '', isNote && wasWide ? 'wide-note-hint' : ''].filter(Boolean).join(' ') || undefined}
  />
  {#if sizeError}
    <p id="size-error" class="field-error" role="alert">{sizeError}</p>
  {/if}
  {#if isNote && wasWide}
    <p id="wide-note-hint" class="hint wide-hint" data-testid="wide-note-hint">This note is wide: its height follows its text. Picking a Size makes it that Size's square again; to make it wide, drag its right edge in edit mode.</p>
  {/if}
{/snippet}

<Modal
  id="entry-edit"
  title={heading.title}
  titleName={heading.titleName}
  titleIcon="mdi:application-edit-outline"
  onClose={onCancel}
  onBeforeClose={handleBeforeClose}
>
  <!-- The folder dialog's parts in its order (item 19): the item itself, then Colour, Display, Status
       check and Move or copy, each a section with its own heading. -->
  <form id="entry-edit-form" onsubmit={(e) => { e.preventDefault(); handleSave(); }} novalidate inert={waiting}>
    <div class="form-grid">
      <div class="form-group full-width">
        <label for="entry-type">Tile type</label>
        <select
          id="entry-type"
          bind:value={kind}
          onchange={pickKind}
        >
          <option value="link">Link — opens a web address when clicked</option>
          <option value="ssh">SSH — opens your computer's SSH app</option>
          {#if !forRow}
            <option value="script">Remote script — runs a script on a computer with the HOPS helper</option>
            <option value="note">Note — only shows text, with an icon if you like</option>
          {/if}
        </select>
        {#if isSsh}
          <small id="ssh-hint" class="ssh-hint">
            Opens your computer's SSH app. On Windows you may need to set one up first (e.g. PuTTY or Windows Terminal).
          </small>
        {/if}
      </div>

      <!-- The order (batch T): a link tile is Address, Away address, Name, Description, Icon, Size; a note
           Name, Body text, Icon, Size; an SSH tile is as it was (Name, Description, its host fields, Icon,
           and Size under Display). Focus follows the order. -->
      {#if isSsh}
      {@render nameAndDescription()}
        <div class="form-group">
          <label for="ssh-host">Host *</label>
          <input id="ssh-host" type="text" bind:value={sshHost} placeholder="e.g. nas.lan, 192.168.1.10 or [fd00::1]"
            autocomplete="off" spellcheck="false" onblur={() => sshShowErrors = true}
            aria-invalid={sshShowErrors && sshErrors.host ? 'true' : undefined}
            aria-describedby={sshShowErrors && sshErrors.host ? 'ssh-host-error' : undefined} />
          {#if sshShowErrors && sshErrors.host}
            <p id="ssh-host-error" class="field-error" role="alert">{sshErrors.host}</p>
          {/if}
        </div>
        <div class="form-group">
          <label for="ssh-port">Port</label>
          <input id="ssh-port" type="text" inputmode="numeric" bind:value={sshPort} placeholder="22 if left blank"
            onblur={() => sshShowErrors = true}
            aria-invalid={sshShowErrors && sshErrors.port ? 'true' : undefined}
            aria-describedby={sshShowErrors && sshErrors.port ? 'ssh-port-error' : undefined} />
          {#if sshShowErrors && sshErrors.port}
            <p id="ssh-port-error" class="field-error" role="alert">{sshErrors.port}</p>
          {/if}
        </div>
        <div class="form-group full-width">
          <label for="ssh-user">User</label>
          <input id="ssh-user" type="text" bind:value={sshUser} placeholder="Optional, e.g. pi"
            autocomplete="off" spellcheck="false" onblur={() => sshShowErrors = true}
            aria-invalid={sshShowErrors && sshErrors.user ? 'true' : undefined}
            aria-describedby={sshShowErrors && sshErrors.user ? 'ssh-user-error' : undefined} />
          {#if sshShowErrors && sshErrors.user}
            <p id="ssh-user-error" class="field-error" role="alert">{sshErrors.user}</p>
          {/if}
          {#if Object.keys(sshErrors).length === 0}
            <small>Opens <code data-testid="ssh-url-preview">{buildSshUrl({ host: sshHost, port: sshPort, user: sshUser })}</code></small>
          {/if}
        </div>
        <div class="form-group">
          <label for="ssh-away-host">Away host (optional)</label>
          <input id="ssh-away-host" type="text" bind:value={sshAwayHost} placeholder="e.g. nas.tailnet.ts.net"
            autocomplete="off" spellcheck="false" onblur={() => sshShowErrors = true}
            aria-invalid={sshShowErrors && sshAwayErrors.host ? 'true' : undefined}
            aria-describedby={sshShowErrors && sshAwayErrors.host ? 'ssh-away-host-error' : 'away-hint'} />
          {#if sshShowErrors && sshAwayErrors.host}
            <p id="ssh-away-host-error" class="field-error" role="alert">{sshAwayErrors.host}</p>
          {/if}
        </div>
        <div class="form-group">
          <label for="ssh-away-port">Away port</label>
          <input id="ssh-away-port" type="text" inputmode="numeric" bind:value={sshAwayPort} placeholder="22 if left blank"
            onblur={() => sshShowErrors = true}
            aria-invalid={sshShowErrors && sshAwayErrors.port ? 'true' : undefined}
            aria-describedby={sshShowErrors && sshAwayErrors.port ? 'ssh-away-port-error' : undefined} />
          {#if sshShowErrors && sshAwayErrors.port}
            <p id="ssh-away-port-error" class="field-error" role="alert">{sshAwayErrors.port}</p>
          {/if}
        </div>
        <div class="form-group full-width away-hint-row">
          <small id="away-hint">Used when this browser is set to Away, e.g. your Tailscale or public address. Same user as above.</small>
          {#if sshAwayLost}
            <p class="alert-warning" role="status" data-testid="ssh-away-lost">An SSH tile can't keep this tile's away address as it is. Save keeps only what Away host and Away port say, with the User above. To keep the address, choose Link under Tile type.</p>
          {/if}
        </div>
      {:else if isScript}
        <!-- Remote script, in four groups: what it runs (the Computer from Settings › HOPS helpers and its
             Script), the Name, when it's clicked, while it runs, who can run it; then "In short", saying
             what a click does. No address and no status check. -->
        <div class="form-group full-width script-group-head"><span class="group-label">What it runs</span></div>
        <div class="form-group">
          <label for="script-computer">Computer *</label>
          {#if computerList.kind === 'listed' || computerList.kind === 'failed'}
            <select id="script-computer" bind:value={scriptComputer} onchange={onComputerPicked}
              aria-invalid={(scriptShowErrors && scriptErrors.computer) || computerUnknown ? 'true' : undefined}
              aria-describedby={scriptShowErrors && scriptErrors.computer ? 'script-computer-error script-computer-hint' : 'script-computer-hint'}>
              <option value="">Choose a computer…</option>
              {#each computers as c (c.id)}
                <option value={c.id}>{c.name}{c.online ? '' : c.uninstalledAt ? ' (helper uninstalled)' : ' (offline)'}</option>
              {/each}
              {#if scriptComputer && !chosenComputer}
                <option value={scriptComputer}>{computerList.kind === 'failed' ? "This tile's computer (HOPS couldn't check it)" : 'Unknown computer (not set up on this HOPS)'}</option>
              {/if}
            </select>
          {:else}
            <p class="lookup-status busy" role="status">Asking HOPS for its computers…</p>
          {/if}
          {#if scriptShowErrors && scriptErrors.computer}
            <p id="script-computer-error" class="field-error" role="alert">{scriptErrors.computer}</p>
          {/if}
        </div>
        <div class="form-group">
          <label for="script-action">Script *</label>
          {#if actionList.kind === 'listed'}
            <select id="script-action" value={scriptAction} onchange={(e) => pickAction(e.currentTarget.value)}
              aria-invalid={scriptShowErrors && scriptErrors.action ? 'true' : undefined}
              aria-describedby={scriptShowErrors && scriptErrors.action ? 'script-action-error script-action-hint' : 'script-action-hint'}>
              <option value="">Choose a script…</option>
              {#each actionList.listing.actions as a (a.name)}
                <option value={a.name}>{a.name}</option>
              {/each}
              {#if scriptAction && !listedNames.includes(scriptAction)}
                <option value={scriptAction}>{scriptAction} (not in that computer's HOPS actions folder)</option>
              {/if}
            </select>
            {#if carryNote}<p class="field-error" role="status" data-testid="script-carry-note">{carryNote}</p>{/if}
          {:else if actionList.kind === 'loading' || (actionList.kind === 'idle' && chosenComputer)}
            <p class="lookup-status busy" role="status">Asking "{chosenComputer?.name}" for its scripts…</p>
          {:else if computerList.kind === 'idle' || computerList.kind === 'loading'}
            <p class="lookup-status busy" role="status">Waiting for the computers…</p>
          {:else}
            <input id="script-action" type="text" value={scriptAction} oninput={(e) => (scriptAction = e.currentTarget.value)}
              onblur={() => (scriptShowErrors = true)} autocomplete="off" spellcheck="false"
              placeholder="The script's file name without the ending, e.g. backup for backup.sh"
              aria-invalid={scriptShowErrors && scriptErrors.action ? 'true' : undefined}
              aria-describedby={scriptShowErrors && scriptErrors.action ? 'script-action-error script-action-hint' : 'script-action-hint'} />
          {/if}
          {#if scriptShowErrors && scriptErrors.action}
            <p id="script-action-error" class="field-error" role="alert">{scriptErrors.action}</p>
          {/if}
        </div>
        <div class="form-group full-width script-notes">
          {#if computerList.kind === 'listed' || computerList.kind === 'failed'}
            <small id="script-computer-hint" class="script-list-note" data-testid="script-computer-note">
              {#if computerList.kind === 'failed'}
                <span class="field-error" role="alert">HOPS couldn't list its computers: {computerList.why}</span>
              {:else if computerUnknown}
                <span class="field-error" role="alert">This tile's computer isn't set up on this HOPS, so the tile can't run. Choose a computer, or set it up in Settings › HOPS helpers.</span>
              {:else if computers.length === 0}
                No computer has the HOPS helper yet. Add one in Settings › HOPS helpers.
              {:else if chosenComputer && !chosenComputer.online && chosenComputer.uninstalledAt}
                The HOPS helper was uninstalled from "{chosenComputer.name}", so the tile can't run there. Choose another computer, or add that one again (Settings › HOPS helpers › Add a computer) and choose it here.
              {:else if chosenComputer && !chosenComputer.online}
                "{chosenComputer.name}" is offline: the tile can't run until it's connected again.
              {:else if !chosenComputer}
                The computers with the HOPS helper (Settings › HOPS helpers). The script runs there.
              {/if}
            </small>
          {/if}
          {#if actionList.kind === 'listed'}
            <small id="script-action-hint" class="script-list-note" data-testid="script-action-note">
              Scripts in <span class="path">{actionList.listing.folder}</span> on "{chosenComputer?.name}", as of {listedAt(actionList.at)}.
            </small>
          {:else if !(actionList.kind === 'loading' || (actionList.kind === 'idle' && chosenComputer)) && computerList.kind !== 'idle' && computerList.kind !== 'loading'}
            <small id="script-action-hint" class="script-list-note" data-testid="script-action-note">
              {#if actionList.kind === 'empty'}
                No scripts in <span class="path">{actionList.folder}</span> on "{actionList.name}" yet, as of {listedAt(actionList.at)}.
              {:else if actionList.kind === 'none'}
                {actionList.why}
              {:else if computerUnknown}
                There's no list of scripts for a computer HOPS doesn't know.
              {:else if computerList.kind === 'failed'}
                No list of scripts: HOPS couldn't list its computers.
              {:else}
                Choose the computer first: its scripts are listed here.
              {/if}
            </small>
          {/if}
        </div>
        <div class="form-group full-width script-group-head"><span class="group-label">Name</span></div>
        {@render nameAndDescription()}
        <fieldset class="form-group full-width script-group">
          <legend class="group-label">When it's clicked</legend>
          <label class="tick">
            <input type="radio" name="script-when" value="run" bind:group={scriptWhenClicked} />
            Run straight away
          </label>
          <label class="tick">
            <input type="radio" name="script-when" value="confirm" bind:group={scriptWhenClicked} />
            Ask "Run {(editedEntry.name ?? '').trim() || 'this script'}?" first
          </label>
        </fieldset>
        <fieldset class="form-group full-width script-group">
          <legend class="group-label">While it runs</legend>
          <div class="tick-block">
            <TickOnOff id="script-show-output" label="Show what the script prints" bind:checked={scriptShowOutput} describedby="script-output-hint" />
            <small id="script-output-hint" class="tick-hint">Off: you only get a message when it starts and when it ends. Errors always show.</small>
          </div>
          <div class="stop-row">
            <label class="tick">
              <input type="checkbox" bind:checked={stopTicked} onchange={onStopTick} />
              Stop it if it's still running after
            </label>
            {#if stopTicked}
              <AmountField
                id="script-stop-amount"
                bind:value={stopAmount}
                ariaLabel="Stop it after: amount"
                error={scriptShowErrors && scriptErrors.stopAfter ? scriptErrors.stopAfter : null}
              >
                {#snippet unitChoice()}
                  <select aria-label="Stop it after: unit" bind:value={stopUnit}>
                    <option value="minutes">minutes</option>
                    <option value="hours">hours</option>
                  </select>
                {/snippet}
              </AmountField>
            {/if}
          </div>
        </fieldset>
        <fieldset class="form-group full-width script-group">
          <legend class="group-label">Who can run it</legend>
          <div class="tick-block">
            <label class="tick">
              <input type="radio" name="script-who" checked={!scriptSignedInOnly} onchange={() => (scriptSignedInOnly = false)} aria-describedby="script-anyone-hint" />
              Anyone who can see this dashboard
            </label>
            <small id="script-anyone-hint" class="tick-hint">Anyone who can see this dashboard can run this script, without signing in.</small>
          </div>
          <div class="tick-block">
            <label class="tick">
              <input type="radio" name="script-who" checked={scriptSignedInOnly} onchange={() => (scriptSignedInOnly = true)} aria-describedby="script-signed-in-hint" />
              Only people signed in to HOPS
            </label>
            <small id="script-signed-in-hint" class="tick-hint">Signed-out viewers see the tile, but not its computer or script, and nothing of its runs.</small>
          </div>
        </fieldset>
        {#if inShort}
          <div class="form-group full-width">
            <p class="in-short" data-testid="script-in-short"><b>In short:</b> clicking this tile runs <b>{inShort.script}</b> on <b>{inShort.computer}</b>{inShort.tail}</p>
          </div>
        {/if}
        <div class="form-group full-width">
          <small class="responsibility">Whoever writes a script is responsible for its security, functionality, robustness and correctness: HOPS only runs it and shows what it prints.</small>
        </div>
      {:else if isNote}
      {@render nameAndDescription()}
      {:else}
        <div class="form-group full-width">
          <label for="url">Address *</label>
          <input
            id="url"
            type="url"
            bind:value={link.url}
            required
            placeholder="e.g. http://192.168.1.1"
            onblur={leaveAddress}
            onkeydown={addressKeydown}
            aria-invalid={urlShowError && urlError ? 'true' : undefined}
            aria-describedby={urlShowError && urlError ? 'url-error url-hint url-lookup' : 'url-hint url-lookup'}
          />
          {#if urlShowError && urlError}
            <p id="url-error" class="field-error" role="alert">{urlError}</p>
          {/if}
          <small id="url-hint">Opened at home, and away too unless the tile has an away address.</small>
          <p id="url-lookup" class="lookup-status" class:busy={lookupBusy} class:failed={lookupFailed} role="status" data-testid="url-lookup">{lookupStatus}</p>
        </div>
        <div class="form-group full-width">
          <label for="away-url">Away address (optional)</label>
          <input
            id="away-url"
            type="url"
            bind:value={awayUrlText}
            placeholder="e.g. https://nas.tailnet.ts.net"
            onblur={() => awayShowError = true}
            aria-invalid={awayShowError && awayError ? 'true' : undefined}
            aria-describedby={awayShowError && awayError ? 'away-url-error away-hint' : 'away-hint'}
          />
          {#if awayShowError && awayError}
            <p id="away-url-error" class="field-error" role="alert">{awayError}</p>
          {/if}
          <small id="away-hint">Used when this browser is set to Away, e.g. your Tailscale or public address.</small>
        </div>
      {@render nameAndDescription()}
      {/if}

      <!-- Icon: small preview + one button to open the icon sub-modal, which handles picking / Iconify name / icon
           background. It holds the tile's icon pointer (a Discovery row's too, where "page" is the site's own icon). -->
      <div class="form-group full-width">
        <span class="label">Icon</span>
        <TileIconField bind:pointer={editedEntry.icon} bind:entry={iconEntry} pointerFor={isNote ? 'this note' : 'this tile'}
          bind:iconBgColor={editedEntry.iconBgColor}
          bind:open={showIconEditor} emptyIsNoIcon={isNote} ownerName={editedEntry.name}
          found={!forRow && kind === 'link' ? foundIcon : undefined} page={forRow ? pageIcon : undefined}
          emptyPointer={forRow ? rowHopsIcon : ''} />
      </div>

      {#if !isSsh}
        <div class="form-group full-width">
          {@render sizeField()}
        </div>
      {/if}
    </div>

    {#if isNote}
      <!-- A note's look (Task 108), as the folder dialog's: live previews of every shape in this note's
           colour, each on a light card. The previews are decoration; each radio is named by its label. -->
      <section class="dialog-section" aria-labelledby="entry-look-heading">
        <h3 id="entry-look-heading" class="part-title">Look</h3>
        <div class="shape-picker" role="radiogroup" aria-labelledby="entry-look-heading">
          {#each NOTE_SHAPES as s (s)}
            <label class="shape-choice" class:chosen={noteShape === s}>
              <input type="radio" name="note-shape" value={s} bind:group={noteShape} />
              <NoteLookPreview shape={s} color={editedEntry.color} {textColor} pin={notePin} pinColor={pinColour} {pinMetal} tape={noteTape}
                tail={noteTail} pinAt={notePinAt} fold={noteFold} />
              <span class="shape-label">{NOTE_SHAPE_LABELS[s]}</span>
            </label>
          {/each}
        </div>

        <!-- A Pinned note's pin and a Taped note's tape (Task 111), under the shape as the folder dialog's Tab
             position is: the same cards as the shape picker, each a Pinned (or Taped) note with that choice. -->
        {#if noteShape === 'pinned'}
          <fieldset class="form-group look-option" data-pin-choice>
            <legend id="entry-pin-legend">Pin</legend>
            <div class="shape-picker" role="radiogroup" aria-labelledby="entry-pin-legend">
              {#each NOTE_PINS as p (p)}
                <label class="shape-choice" class:chosen={notePin === p}>
                  <input type="radio" name="note-pin" value={p} bind:group={notePin} />
                  <NoteLookPreview shape="pinned" color={editedEntry.color} {textColor} pin={p} pinColor={pinColour} {pinMetal} pinAt={notePinAt} />
                  <span class="shape-label">{NOTE_PIN_LABELS[p]}</span>
                </label>
              {/each}
            </div>
          </fieldset>
          <!-- Task 139: where the pin goes along the top, and (at the left or right) whether the note droops from it. -->
          <fieldset class="form-group look-option" data-pin-at-choice>
            <legend id="entry-pin-at-legend">Pin position</legend>
            <div class="shape-picker" role="radiogroup" aria-labelledby="entry-pin-at-legend">
              {#each PIN_AT_ORDER as at (at)}
                <label class="shape-choice" class:chosen={notePinAt === at}>
                  <input type="radio" name="note-pin-at" value={at} bind:group={notePinAt} />
                  <NoteLookPreview shape="pinned" color={editedEntry.color} {textColor} pin={notePin} pinColor={pinColour} {pinMetal} pinAt={at} />
                  <span class="shape-label">{SIDE_LABELS[at]}</span>
                </label>
              {/each}
            </div>
          </fieldset>
          {#if notePinAt !== 'centre'}
            <fieldset class="form-group look-option" data-droop-choice>
              <legend id="entry-droop-legend">Droop</legend>
              <div class="shape-picker" role="radiogroup" aria-labelledby="entry-droop-legend">
                {#each DROOP_CHOICES as c (c.label)}
                  <label class="shape-choice" class:chosen={noteDroop === c.value}>
                    <input type="radio" name="note-droop" value={c.value} bind:group={noteDroop} />
                    <NoteLookPreview shape="pinned" color={editedEntry.color} {textColor} pin={notePin} pinColor={pinColour} {pinMetal} pinAt={notePinAt} droop={c.value} />
                    <span class="shape-label">{c.label}</span>
                  </label>
                {/each}
              </div>
            </fieldset>
          {/if}
          {#if notePin === 'tack'}
            <fieldset class="form-group look-option" data-pin-metal>
              <legend id="entry-pin-metal-legend">Pin colour</legend>
              <div class="choice-row" role="radiogroup" aria-labelledby="entry-pin-metal-legend">
                {#each PIN_METALS as m (m)}
                  <label class="choice">
                    <input type="radio" name="note-pin-metal" value={m} bind:group={pinMetal} />
                    {PIN_METAL_LABELS[m]}
                  </label>
                {/each}
              </div>
            </fieldset>
          {:else}
            <!-- THE colour picker tiles and folders use (rulebook 26). Its group is named "Pin colour" by its own
                 (hidden) label, so the visible words above it are for the eye only: said once, not twice. -->
            <div class="look-option" data-pin-colour-choice>
              <span class="look-label" aria-hidden="true">Pin colour</span>
              <ColorPicker bind:this={pinPicker} label="Pin colour" hideLabel allowNone={false} selectedColor={pinColour} onSelect={(c) => (pinColour = c ?? PIN_DEFAULT_COLOUR)} />
            </div>
          {/if}
        {:else if noteShape === 'speech' || noteShape === 'thought'}
          <!-- Task 139: which side a Speech bubble's tail, or a Thought bubble's bubbles, sit on. -->
          <fieldset class="form-group look-option" data-tail-choice>
            <legend id="entry-tail-legend">{noteShape === 'speech' ? 'Tail' : 'Bubbles'}</legend>
            <div class="shape-picker" role="radiogroup" aria-labelledby="entry-tail-legend">
              {#each NOTE_TAILS as t (t)}
                <label class="shape-choice" class:chosen={noteTail === t}>
                  <input type="radio" name="note-tail" value={t} bind:group={noteTail} />
                  <NoteLookPreview shape={noteShape} color={editedEntry.color} {textColor} tail={t} />
                  <span class="shape-label">{SIDE_LABELS[t]}</span>
                </label>
              {/each}
            </div>
          </fieldset>
        {:else if noteShape === 'sticky'}
          <!-- Task 139: which bottom corner of a Sticky note is folded. -->
          <fieldset class="form-group look-option" data-fold-choice>
            <legend id="entry-fold-legend">Fold</legend>
            <div class="shape-picker" role="radiogroup" aria-labelledby="entry-fold-legend">
              {#each NOTE_FOLDS as f (f)}
                <label class="shape-choice" class:chosen={noteFold === f}>
                  <input type="radio" name="note-fold" value={f} bind:group={noteFold} />
                  <NoteLookPreview shape="sticky" color={editedEntry.color} {textColor} fold={f} />
                  <span class="shape-label">{SIDE_LABELS[f]}</span>
                </label>
              {/each}
            </div>
          </fieldset>
        {:else if noteShape === 'taped'}
          <fieldset class="form-group look-option" data-tape-choice>
            <legend id="entry-tape-legend">Tape</legend>
            <div class="shape-picker" role="radiogroup" aria-labelledby="entry-tape-legend">
              {#each NOTE_TAPES as t (t)}
                <label class="shape-choice" class:chosen={noteTape === t}>
                  <input type="radio" name="note-tape" value={t} bind:group={noteTape} />
                  <NoteLookPreview shape="taped" color={editedEntry.color} {textColor} tape={t} />
                  <span class="shape-label">{NOTE_TAPE_LABELS[t]}</span>
                </label>
              {/each}
            </div>
          </fieldset>
        {/if}
      </section>
    {/if}

    <!-- A note's colour (Task 120): headed "Note colour", so it reads as the note's own colour, not part of the
         pin settings above it. After Look, as the folder dialog orders its Look and Colour (tenet 12). -->
    <ColourBlock bind:this={colourBlock} idPrefix="entry" title={isNote ? 'Note colour' : 'Colour'} color={editedEntry.color} onColor={(c) => (editedEntry.color = c)}
      opacity={editedEntry.opacity} onOpacity={(o) => (editedEntry.opacity = o)}
      bind:textColor contrast={textOn.contrastWarning ? textOn.contrast : null}
      noColourNote={textOn.themed ? 'Text colour applies when the tile has a colour.' : null}
      textOpacity={editedEntry.textOpacity} onTextOpacity={(o) => (editedEntry.textOpacity = o)}
      iconOpacity={editedEntry.iconOpacity} onIconOpacity={(o) => (editedEntry.iconOpacity = o)}
      showIconOpacity={(!isNote && editedEntry.icon !== NO_ICON) || hasIcon(editedEntry.icon)} />

    {#if !isNote && !isScript}
    <section class="dialog-section" aria-labelledby="entry-display-heading">
      <h3 id="entry-display-heading" class="part-title">Display</h3>
      <div class="form-grid">
        {#if isSsh}
          <div class="form-group">
            {@render sizeField()}
          </div>
        {/if}

        {#if !isNote}
          <!-- Full width, as every field with a line under it (Address): the longest choice fits, and its line isn't squeezed. -->
          <div class="form-group full-width">
            <label for="openMode">When clicked, open</label>
            {#if sshLike}
              <select id="openMode" disabled aria-describedby="openMode-ssh">
                <option>In your SSH app</option>
              </select>
              <small id="openMode-ssh">SSH tiles open your computer's SSH app, so they can't open inside HOPS.</small>
            {:else}
              <select id="openMode" bind:value={openMode} onchange={checkFrameNow} aria-describedby="openMode-frame">
                {#each OPEN_MODES as mode (mode)}<option value={mode}>{OPEN_MODE_WORDS[mode]}</option>{/each}
              </select>
              <p id="openMode-frame" class="lookup-status" class:busy={frameFor !== '' && !frameShown} class:warn={frameShown?.warn}
                role="status" data-testid="open-frame-check">{frameFor !== '' && openMode === 'iframe' ? (frameShown?.text ?? FRAME_CHECKING) : ''}</p>
            {/if}
          </div>
        {/if}
      </div>
    </section>
    {/if}

    {#if !isNote && !isScript}
      <section class="dialog-section status-section">
        <StatusCheckSetting level="tile" bind:value={statusSetting} context={statusContext} unplaced={forRow} />
        {#if statusSetting === 'on'}
          <StatusCheckRules ssh={sshLike} bind:timeoutSeconds={ruleTimeout} bind:upMode={ruleUpMode}
            bind:upCodes={ruleUpCodes} bind:mustContain={ruleMust} bind:valid={rulesValid} />
        {/if}
      </section>
    {/if}

    {#if onMoveCopy && entry.id}
      <section class="dialog-section" aria-labelledby="entry-move-heading">
        <h3 id="entry-move-heading" class="part-title">Move or copy</h3>
        <Button variant="secondary" class="move-btn" onclick={onMoveCopy} disabled={dirty}
          aria-describedby={dirty ? 'entry-move-hint' : undefined}>
          <Icon icon="mdi:folder-move" width="18" /> Move or copy to…
        </Button>
        {#if dirty}<p class="hint move-hint" id="entry-move-hint" role="status">Save your changes before moving or copying.</p>{/if}
      </section>
    {/if}
  </form>

  {#snippet footer()}
    <div class="modal-actions">
      <div class="actions-left">
        {#if onDelete}
          <ActionButton action="delete" onclick={handleDelete} busy={busy === 'delete'} disabled={waiting} />
        {/if}
        {#if entry.id && onDuplicate}
          <ActionButton action="duplicate" onclick={onDuplicate} disabled={dirty || waiting}
            aria-describedby={dirty ? 'entry-dup-hint' : undefined} />
        {/if}
      </div>
      {#if saveError || iconSaveError}
        <p class="field-error save-error" role="alert" data-testid="entry-save-error">{iconSaveError || saveError}</p>
      {/if}
      {#if entry.id && onDuplicate && dirty}
        <p class="dup-hint" id="entry-dup-hint" role="status">Save your changes before duplicating.</p>
      {/if}
      <div class="action-right">
        <ActionButton action="cancel" onclick={onCancel} disabled={waiting} />
        <ActionButton action={entry.id || forRow ? 'save' : 'create'} type="submit" form="entry-edit-form" busy={iconSaving || busy === 'save'}
          disabled={waiting || (!isNote && !isScript && statusSetting === 'on' && !rulesValid)} />
      </div>
    </div>
  {/snippet}
</Modal>

<style>
  .form-grid {
    display: grid;
    gap: 1rem;
    /* minmax(0, …): a long field or select shrinks to the column instead of widening the dialog. */
    grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  }

  .form-group {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    min-width: 0;
  }

  /* Authoritative full-width marker: any form-group with this class spans
     the whole row. Replaces the old positional nth-child trick which
     silently broke whenever a field was added or removed. */
  .form-group.full-width {
    grid-column: 1 / -1;
  }

  /* Remote script: tick boxes as on the settings page (the box, then its words), and the limit's row. */
  .tick {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    cursor: pointer;
  }
  .tick input {
    width: 1.1rem;
    height: 1.1rem;
    margin: 0;
  }
  .stop-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
  }
  /* Remote script: small uppercase group labels, each group under a thin line. */
  .group-label {
    font-size: var(--font-tiny);
    font-weight: 700;
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--text-secondary);
    padding: 0;
  }
  .script-group-head {
    margin-bottom: -0.5rem;
  }
  fieldset.script-group {
    margin: 0;
    padding: 0.75rem 0 0;
    border: none;
    border-top: 1px solid var(--border);
    min-width: 0;
  }
  fieldset.script-group legend {
    float: left;
    width: 100%;
    margin-bottom: 0.25rem;
  }
  .script-group-head:not(:first-child) {
    border-top: 1px solid var(--border);
    padding-top: 0.75rem;
  }
  .tick-block {
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
  }
  .tick-hint {
    margin-left: 1.6rem;
  }
  .script-notes {
    margin-top: -0.5rem;
  }
  .path {
    font-family: var(--font-mono);
    overflow-wrap: anywhere;
  }
  .in-short {
    margin: 0;
    padding: 0.5rem 0.75rem;
    border-left: 3px solid var(--accent-solid);
    border-radius: 0.25rem;
    background: var(--bg-secondary);
    font-size: var(--font-small);
    color: var(--text-primary);
  }
  .stop-row :global(.field-error) {
    flex-basis: 100%;
  }
  .responsibility {
    color: var(--text-secondary);
  }

  .ssh-hint {
    line-height: 1.4;
  }

  .lookup-status {
    margin: 0;
    font-size: var(--font-tiny);
    color: var(--text-secondary);
  }
  /* Kept rendered when empty (a live region must exist before its text changes); it takes no room then. */
  .lookup-status.failed {
    color: var(--color-error-text);
  }
  /* Inside HOPS won't work, or couldn't be checked: worth the admin's attention, not an error. */
  .lookup-status.warn {
    color: var(--color-warning-text);
  }

  .modal-actions {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 1rem;
    width: 100%;
  }

  .actions-left,
  .action-right {
    display: flex;
    gap: 0.75rem;
  }

  /* Duplicate copies the saved tile, so with unsaved changes it waits and says why (a line of its own,
     under the buttons). */
  .modal-actions {
    flex-wrap: wrap;
  }
  .save-error {
    order: -1;
    flex-basis: 100%;
    margin: 0;
  }
  .dup-hint {
    order: 1;
    flex-basis: 100%;
    margin: 0;
    font-size: var(--font-small);
    color: var(--text-secondary);
  }

  .action-right {
    margin-left: auto;
  }

  /* The look picker: the folder dialog's (FolderEditModal .shape-picker), copied (tenet 12). */
  .shape-picker {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(96px, 1fr));
    gap: 0.5rem;
    margin-bottom: 0.25rem;
  }
  .shape-choice {
    position: relative;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.35rem;
    padding: 0.5rem 0.25rem;
    border: 2px solid var(--border);
    border-radius: 0.5rem;
    cursor: pointer;
    font-weight: 400;
    font-size: var(--font-tiny);
    text-align: center;
  }
  .shape-choice.chosen {
    border-color: var(--accent-solid);
    background: color-mix(in srgb, var(--accent-solid) 12%, transparent);
  }
  .shape-choice:focus-within {
    outline: 2px solid var(--accent-solid);
    outline-offset: 2px;
  }
  /* The radio is the real control (keyboard, screen readers); the preview shows the choice. */
  .shape-choice input {
    position: absolute;
    opacity: 0;
    width: 1px;
    height: 1px;
    margin: 0;
  }
  /* A Pinned note's Pin and Pin colour, a Taped note's Tape (Task 111): under the shape, as the folder
     dialog's Tab position. */
  fieldset.look-option {
    border: none;
    padding: 0;
    min-width: 0;
  }
  .look-option {
    margin: 1rem 0 0;
  }
  /* Looks like the legends beside it (a field label: bold, 1rem). */
  .look-label {
    display: block;
    margin-bottom: 0.5rem;
    font-weight: 600;
    color: var(--text-primary);
  }
  .choice-row {
    display: flex;
    flex-wrap: wrap;
    gap: 1rem;
  }
  .choice {
    display: inline-flex;
    align-items: center;
    gap: 0.75rem;
    font-weight: 400;
  }
  /* The look is app.css .hint; this only spaces it (under the Size, and under its error when there is one). */
  .wide-hint {
    margin: var(--space-2) 0 0;
  }
  /* Each part of the dialog is its own section, with a heading and room around it (as on the folder
     dialog). */
  .dialog-section {
    margin: 1.5rem 0 0;
    padding-top: 1.25rem;
    border-top: 1px solid var(--border);
  }

  .part-title,
  .status-section :global(.status-checks legend) {
    margin: 0 0 0.85rem;
    font-size: 1rem;
    font-weight: 600;
    color: var(--text-primary);
  }

  /* Why Move or copy to… waits: under its button (the look is app.css .hint). */
  .move-hint {
    margin: 0.35rem 0 0;
  }
  :global(.move-btn) {
    display: inline-flex;
    align-items: center;
    gap: 0.5rem;
  }

  /* .btn-primary, .btn-secondary, .btn-danger styles are defined globally in app.css */

  @media (max-width: 480px) {
    .form-grid {
      grid-template-columns: 1fr;
    }

    .modal-actions {
      flex-direction: column;
    }

    .actions-left,
    .action-right {
      width: 100%;
      margin-left: 0;
    }

    .actions-left :global(.btn-danger) {
      width: 100%;
    }
  }

  /* Icon-controls CSS (input wrapper, browse/upload buttons, custom-icon
     display, clear button, error text) lives in IconEditModal now —
     they were used only by the icon section we just lifted out. */

  :global(.spin) {
    animation: spin 1s linear infinite;
  }

  @keyframes spin {
    from { transform: rotate(0deg); }
    to { transform: rotate(360deg); }
  }

  /* Placeholders readable (>= 4.5:1 on every preset); the browser default grey is 3.2–4.2:1. */
  input::placeholder,
  textarea::placeholder {
    color: var(--text-secondary);
    opacity: 1;
    font-style: italic;
  }
</style>

