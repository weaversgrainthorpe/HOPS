<script lang="ts">
  import { formatDate, backupTime, dateStyle } from '#lib/utils/dateTime.ts';
  import { sizeText } from '#lib/backgrounds/backgroundManage.ts';
  import { countWords, formatCount } from '#lib/utils/formatCount.ts';
  import EmptyState from '#lib/components/shared/EmptyState.svelte';
  import { endSentence, errorReason, isSignedOut } from '#lib/utils/errors.ts';
  import { retentionSentence, addedBackupMessage, backupKindWords, backupFromWords, notDeletedWords, sameSecondWords, alreadyHadWords, BackupAlreadyHadError, RESTORE_BUTTON, DELETE_BUTTON, DOWNLOAD_BUTTON } from '#lib/utils/backupRetention.ts';
  import { BACKUP_PROBLEMS, CHECK_TRIGGERS, type BackupReason } from '#lib/generated/lists.ts';
  import { globalSettingsPath } from '#lib/settings/globalGroups.ts';
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  import PanelClose from '#lib/components/shared/PanelClose.svelte';
  import LoadError from '#lib/components/shared/LoadError.svelte';
  import Icon from '@iconify/svelte';
  import {
    EditLeaseError, listBackups, createBackup, restoreBackup, deleteBackup, uploadBackup, previewBackupCleanup, confirmBackupCleanup, pinBackup,
    backupDownloadUrl, downloadBackupLeftover, checkBackupImages, discardPendingRestore, restartHops, deleteBackupLeftover, deleteLeftoverPictures,
    downloadDamagedCopy, deleteDamagedCopy, httpStatusOf, deleteOldFile, downloadOldFile, type DamagedCopy,
    type BackupRow, type BackupProblem, type BackupRetention, type BackupCleanupPlan, type BackupLeftover, type OldFile
  } from '#lib/utils/api.ts';
  import { OLD_FILES_HEADING, OWN_COPY, KEEP_OLD_PICTURE, RENAME_OLD_PICTURE, OLD_BACKUP_PICTURE_RESTORE, THEN_START_AGAIN } from '#lib/generated/wire.ts';
  import RestoreBackupDialog from './RestoreBackupDialog.svelte';
  import { refreshServerNotices } from '#lib/stores/config.ts';
  import { confirm } from '#lib/stores/confirmModal.ts';
  import { toast } from '#lib/stores/toast.ts';
  import { anyBeingEditedRefusal } from '#lib/stores/editSession.ts';
  import { onMount } from 'svelte';
  import Button from '#lib/components/shared/Button.svelte';
  import UploadButton from '#lib/components/shared/UploadButton.svelte';
  import RestartPanel from '#lib/components/shared/RestartPanel.svelte';
  import { downloadBlob, backupDownloadName, damagedCopyDownloadName, leftoverBackupDownloadName, oldFileDownloadName } from '#lib/utils/download.ts';
  import Pager from '#lib/components/shared/Pager.svelte';
  import { paginate, readPageSize } from '#lib/utils/pager.ts';
  import { confirmWithAlsoAffected } from '#lib/settings/alsoAffected.ts';
  import { waitForRestart, restartAndWait, openAfterRestart, currentBootId, waitWithoutBootId, updatingText, START_REFUSED_TEXT, type RestartRuntime } from '#lib/settings/restartHops.ts';
  import { IF_IT_KEEPS_HAPPENING, DATA_FOLDER_CHECK_SENTENCE, DATA_FOLDER_WHERE } from '#lib/utils/reportWhere.ts';

  /**
   * What Add a backup from a file takes: a HOPS backup (.zip), an older database file (.db), or a compressed
   * backup HOPS keeps in its backups folder (.db.gz, Task 187 review F5).
   */
  const BACKUP_UPLOAD_TYPES = ['.zip', '.db', '.gz', 'application/zip', 'application/vnd.sqlite3', 'application/x-sqlite3', 'application/gzip'] as const;

  // The list pages with THE shared Pager (rulebook 47), as Settings › Backgrounds' "Your backgrounds" does.
  const LIST_KEY = 'settings-backups';
  let listPage = $state(1);
  let listSize = $state(readPageSize(LIST_KEY));

  let backups = $state<BackupRow[]>([]);
  let problems = $state<BackupProblem[]>([]);
  let retention = $state<BackupRetention | null>(null);
  let pendingRestore = $state(false);
  /** The start-up backup is still being made: the empty list says so, never "no backups". */
  let startupPending = $state(false);
  let startupPendingSince = $state('');
  /** HOPS says the start-up backup is taking too long (by its own clock, never this browser's: tenet 13). */
  let startupPendingLate = $state(false);
  /** The empty list while the start-up backup runs: now, or (past a few minutes) since when. */
  function startupBackupText(): string {
    if (startupPendingLate) {
      return `HOPS has been making a backup (the one it takes at start-up) since ${when(startupPendingSince)}. Reload this page in a few minutes; ${IF_IT_KEEPS_HAPPENING}.`;
    }
    return 'HOPS is making a backup now (the one it takes at start-up)… Reload this page in a moment to see it.';
  }
  // How HOPS runs (container, systemd service), so the ways to restart it by hand name the real service.
  let runtime = $state<RestartRuntime>({});
  // A restore's restart (or Restart HOPS) and the wait for the new start. While it runs, the list's
  // "a restore is waiting" is never shown: it would be read before the restart and be stale (Task 62).
  type RestartState =
    | { phase: 'idle' }
    // updating: what HOPS says while it updates before it serves (restartHops.ts updatingText), so the wait
    // never looks frozen.
    | { phase: 'restoring'; updating?: string }
    | { phase: 'restarting'; updating?: string }
    | { phase: 'failed'; text: string }
    // A failure above is over: the restore no longer waits (read from HOPS afterwards).
    | { phase: 'over'; text: string };
  let restart = $state<RestartState>({ phase: 'idle' });
  let restartBusy = $derived(restart.phase === 'restoring' || restart.phase === 'restarting');
  // The waiting restore's Restart HOPS panel: not while a restore's own restart is being waited for.
  let waitingShown = $derived(pendingRestore && restart.phase !== 'restoring');
  /** While HOPS answers that it is updating, say so where the wait says it is waiting (restoring or restarting). */
  function sayUpdating(seconds: number | null) {
    if (restart.phase === 'restoring' || restart.phase === 'restarting') restart = { phase: restart.phase, updating: updatingText(seconds) };
  }
  // Leftover files (never hidden): backup files HOPS has no details of, things in the backups folder that aren't
  // files, and picture files nothing uses. Each kind HOPS couldn't look for is said, never shown as none.
  let leftoverBackups = $state<BackupLeftover[]>([]);
  let notBackupFiles = $state<string[]>([]);
  let leftoverPictures = $state<BackupLeftover[]>([]);
  let leftoverPicturesError = $state('');
  /** Why the leftover pictures can't be deleted yet, in HOPS's words ('' when they can). */
  let leftoverPicturesWait = $state('');
  // Old files HOPS no longer uses (phase 3.6e): what the upgrade's report sends the admin here for, each with Delete.
  let oldFiles = $state<OldFile[]>([]);
  let oldFilesError = $state('');
  // Copies of a damaged database kept aside before a restore (Task 169): listed, never hidden.
  let damagedCopies = $state<DamagedCopy[]>([]);
  let damagedCopiesError = $state('');
  // "Delete leftover pictures": the preview, shown before anything is deleted.
  let unknownPreview = $state<BackupLeftover[] | null>(null);
  let unknownBusy = $state(false);
  // A warning from the last upload or download (e.g. images it is missing): shown until the next action.
  let actionWarning = $state('');
  let uploading = $state(false);
  // "Clean up now": the preview (exactly what would be deleted, and why) shown before anything is deleted.
  let cleanupPreview = $state<BackupCleanupPlan | null>(null);
  // How many backups Clean up now would delete (Task 187: the button shows only then); null: HOPS couldn't tell.
  let cleanupDeletes = $state<number | null>(null);
  // The backup the Restore dialog is open for (Task 187: it asks for the new admin password).
  let restoreTarget = $state<BackupRow | null>(null);
  let cleaning = $state(false);
  let loading = $state(true);
  let error = $state('');
  // The last action's failure, shown in the dialog until the next action (a toast alone can be missed).
  let actionError = $state('');
  /** Said as information, nothing wrong: a file whose backup HOPS already has. */
  let actionInfo = $state('');
  /** A new action takes the last one's words off the page. */
  function clearSaid() {
    actionError = '';
    actionInfo = '';
    actionWarning = '';
  }
  let creating = $state(false);
  let actionInProgress = $state<string | null>(null);
  let actionType = $state<'restore' | 'delete' | null>(null);

  onMount(() => {
    loadBackups();
    // Back on this page (another tab, another app): read the state again, so a banner can't outlive what it says.
    const reread = () => {
      if (document.visibilityState === 'visible' && !restartBusy && !loading) void loadBackups({ quiet: true });
    };
    document.addEventListener('visibilitychange', reread);
    window.addEventListener('focus', reread);
    return () => {
      document.removeEventListener('visibilitychange', reread);
      window.removeEventListener('focus', reread);
    };
  });

  const why = (err: unknown, fallback: string) => (err instanceof Error && err.message ? err.message : fallback);
  /** "<lead>: <why>", or HOPS's sentence alone when it already starts with the lead (no "X: X"). */
  function led(lead: string, err: unknown): string {
    const msg = errorReason(err);
    // HOPS's refusal already says what wasn't done ("This file can't be used as a backup: …").
    if (msg.toLowerCase().startsWith(lead.toLowerCase()) || /^This (file|backup) can't be/.test(msg)) return msg;
    return `${lead}: ${msg}`;
  }

  const RESTORE_OVER =
    'The restore is no longer waiting: HOPS has restarted since, or the restore was cancelled. Anything that went wrong applying it is shown above.';

  /** Read the list and its state from HOPS. `quiet`: a re-read that keeps the list on screen meanwhile. */
  async function loadBackups(opts: { quiet?: boolean } = {}) {
    if (!opts.quiet) loading = true;
    error = '';
    try {
      const result = await listBackups();
      runtime = result.runtime;
      backups = result.backups;
      problems = result.problems;
      retention = result.retention;
      pendingRestore = result.pendingRestore;
      startupPending = result.startupPending;
      startupPendingSince = result.startupPendingSince ?? '';
      startupPendingLate = result.startupPendingLate === true;
      cleanupDeletes = typeof result.cleanupDeletes === 'number' ? result.cleanupDeletes : null;
      leftoverBackups = result.leftovers.backupFiles;
      notBackupFiles = result.leftovers.notBackupFiles ?? [];
      leftoverPictures = result.leftovers.pictureFiles;
      leftoverPicturesError = result.leftovers.pictureFilesError ?? '';
      leftoverPicturesWait = result.leftovers.pictureFilesWait ?? '';
      oldFiles = result.leftovers.oldFiles;
      oldFilesError = result.leftovers.oldFilesError ?? '';
      damagedCopies = result.damagedCopies ?? [];
      damagedCopiesError = result.damagedCopiesError ?? '';
      // "HOPS didn't restart…" (or a failed Restart HOPS) is about a waiting restore: once HOPS says
      // none waits, it is no longer true, so it never stays on screen as if it were.
      if (restart.phase === 'failed' && !pendingRestore) {
        restart = { phase: 'over', text: RESTORE_OVER };
      }
    } catch (err) {
      error = errorReason(err);
      // Nothing from an earlier read stays on screen as if it were now (R3): the problems, the leftovers and the
      // damaged copies go with the list, and the LoadError says why.
      backups = [];
      problems = [];
      leftoverBackups = [];
      notBackupFiles = [];
      leftoverPictures = [];
      leftoverPicturesError = '';
      leftoverPicturesWait = '';
      oldFiles = [];
      oldFilesError = '';
      damagedCopies = [];
      damagedCopiesError = '';
      cleanupDeletes = null;
    } finally {
      loading = false;
    }
    // A backup problem may have appeared or cleared: the Settings notices follow.
    void refreshServerNotices();
  }

  async function handleCreate() {
    creating = true;
    clearSaid();
    let made: Awaited<ReturnType<typeof createBackup>>;
    try {
      made = await createBackup();
    } catch (err) {
      actionError = led("Couldn't create the backup", err);
      toast.error(actionError);
      creating = false;
      await loadBackups();
      return;
    }
    // Read the list first, so the new backup is named as its row names it: by its date (review F2).
    await loadBackups();
    creating = false;
    const row = backups.find((x) => x.name === made.name);
    const done = row ? `Created ${backupLabel(row)}` : 'Created the backup';
    if (made.unchecked === true) {
      // Made while HOPS couldn't check its database file (Task 169, S2): said plainly, kept on screen.
      actionWarning = `${done}, but HOPS couldn't check its database first, so this backup may hold the same damage. To check, click Settings › Database › Check database.`;
      toast.warning(actionWarning);
    } else {
      toast.success(done);
    }
  }

  /** Refused (before and after the question) while any dashboard has an open edit session or draft. */
  function restoreRefused(): boolean {
    const refusal = anyBeingEditedRefusal('Not restored', 'restore the backup');
    if (refusal) {
      actionError = refusal;
      toast.error(refusal);
    }
    return !!refusal;
  }

  /** Restore: the dialog asks for the new admin password first (Task 187); refused while a dashboard is being edited. */
  function handleRestore(backup: BackupRow) {
    if (restoreRefused()) return;
    restoreTarget = backup;
  }

  /** The restore waiting is of a backup an older HOPS made: HOPS converts it at the restart, which takes longer. */
  let olderRestore = $state(false);
  /** How long the page waits for the restart of an older backup's restore (its conversion, and fetches of 30 s each). */
  const OLDER_RESTORE_WAIT_MS = 5 * 60_000;

  async function runRestore(backup: BackupRow, password: string) {
    restoreTarget = null;
    if (restoreRefused()) return;

    actionInProgress = backup.name;
    actionType = 'restore';
    clearSaid();
    restart = { phase: 'idle' };
    // This start's boot id, read first: used if the restore's answer doesn't carry one.
    const before = await currentBootId();
    let bootId = '';
    try {
      const result = await restoreBackup(backup.name, password);
      bootId = result.bootId || before;
      olderRestore = result.olderBackup === true;
    } catch (err) {
      // The server's own sentence, e.g. "Couldn't take a safety backup first, so nothing was restored: …".
      const failed = "Couldn't restore the backup";
      actionError = isSignedOut(err) ? led(failed, err) : why(err, `${failed}, so nothing was restored.`);
      // Being edited in another browser: the toast with Take over editing already says it (editLease.ts).
      if (!(err instanceof EditLeaseError)) toast.error(actionError);
      actionInProgress = null;
      actionType = null;
      await loadBackups();
      return;
    }
    // Staged: HOPS restarts about a second from now to apply it. The list isn't read until the new start
    // answers (read now, it would still say "waiting"). With no boot id to tell the new start by, the
    // whole wait is still waited before anything is read.
    restart = { phase: 'restoring' };
    let outcome: { ok: boolean; reason?: string };
    // An older backup is converted first, which can fetch pictures from other addresses: waited longer.
    if (bootId) outcome = await (olderRestore ? waitForRestart(bootId, { timeoutMs: OLDER_RESTORE_WAIT_MS, onUpdating: sayUpdating }) : waitForRestart(bootId, { onUpdating: sayUpdating }));
    else {
      await waitWithoutBootId();
      outcome = { ok: false };
    }
    actionInProgress = null;
    actionType = null;
    if (outcome.ok) {
      // Applied. The restore signed everyone out: open this page again, which asks to sign in and then
      // shows the restored backups.
      openAfterRestart('/settings/backups');
      return;
    }
    if (outcome.reason === 'unsafe') {
      // HOPS did restart, but its start refused to run on its data: never "the restore is still waiting".
      restart = { phase: 'failed', text: START_REFUSED_TEXT };
      toast.error(START_REFUSED_TEXT);
      return;
    }
    if (bootId) {
      await stillWaiting(
        "HOPS didn't restart, so the restore is still waiting.",
        "This page didn't see HOPS come back, so it can't tell whether the restore finished. HOPS may still be starting: wait a minute, then reload this page."
      );
      return;
    }
    const noStart = "HOPS didn't say which start it is, so this page can't tell whether it restarted: the restore may still be waiting.";
    await stillWaiting(noStart, noStart);
  }

  /**
   * The restart wasn't seen: read from HOPS whether the restore still waits (never assumed), then say what is known:
   * `waits` when it does, `unread` and why when HOPS couldn't be asked.
   */
  async function stillWaiting(waits: string, unread: string) {
    await loadBackups({ quiet: true });
    if (!error && !pendingRestore) {
      restart = { phase: 'over', text: RESTORE_OVER };
      return;
    }
    const text = error ? `${unread} Couldn't check whether the restore is still waiting: ${error}` : waits;
    restart = { phase: 'failed', text };
    toast.error(text);
  }

  /** Restart HOPS applies the waiting restore: refused (before and after the question) while any dashboard is being edited. */
  function restartRefused(): boolean {
    const refusal = anyBeingEditedRefusal('Not restarted', 'restart HOPS');
    if (refusal) {
      actionError = refusal;
      toast.error(refusal);
    }
    return !!refusal;
  }

  /** "Restart HOPS" on a restore that is still waiting: the Restart HOPS flow of Settings › Global settings. */
  async function handleRestartNow() {
    if (restartRefused()) return;
    const ok = await confirmWithAlsoAffected({
      title: 'Restart HOPS?',
      message:
        "HOPS stops and starts again, which takes a few seconds, and applies the waiting restore. Changes made since you clicked Restore aren't included. Everyone is signed out: sign in again once HOPS is back.",
      confirmText: 'Restart HOPS',
      confirmStyle: 'warning'
    }, { restoring: true });
    if (!ok || restartRefused()) return;
    clearSaid();
    restart = { phase: 'restarting' };
    const outcome = await restartAndWait(restartHops, { onUpdating: sayUpdating });
    if (outcome.ok) {
      openAfterRestart('/settings/backups');
      return;
    }
    restart = { phase: 'failed', text: outcome.text };
    toast.error(outcome.text);
    await loadBackups({ quiet: true });
  }

  /**
   * A backup as the page names it (Task 187): "the backup from 26 Nov 2026, 18:40:05", its time always to the second
   * (backupTime, owner 2026-12-05); one whose making time HOPS couldn't tell, by when it was added (backupFromWords).
   * Two in the same second are told apart by what made them (approved design §4), and by their number when that is the
   * same too (sameSecondWords).
   */
  function backupLabel(b: BackupRow): string {
    const shared = (sameSecond.get(backupWhen(b)) ?? 0) > 1;
    const which = twins.get(b.name);
    return `${backupFromWords(b, $dateStyle)}${shared ? ` (${backupKindWords(b.reason, b.upgradeTo, b.beforeChange)}${which ? `, ${which}` : ''})` : ''}`;
  }

  /** How many backups share each shown time (to the second), worked out once per list (review F12). */
  let sameSecond = $derived.by(() => {
    const m = new Map<string, number>();
    for (const x of backups) m.set(backupWhen(x), (m.get(backupWhen(x)) ?? 0) + 1);
    return m;
  });

  /** What tells apart rows that would read the same: "1 of 2 made in that second". */
  let twins = $derived(sameSecondWords(backups));

  /** The reason of a backup added from a file. */
  const BACKUP_FROM_FILE: BackupReason = 'added';

  /** When a backup was made: THE backup time (seconds, always). */
  const backupWhen = (b: { createdAt: string }) => backupTime(b.createdAt, $dateStyle);

  /** The approved keep rule (owner 2026-11-27), with the number when it is known (never "newest ." ). */
  function keepRule(): string {
    return retention
      ? `HOPS keeps every backup you pin, plus your newest ${formatCount(retention.count)} others`
      : 'HOPS keeps every backup you pin, plus as many of your newest others as Number of backups kept says';
  }

  /** Pin or unpin (Task 187): pinned ones are kept until you delete them and don't count towards the number. */
  async function handlePin(backup: BackupRow) {
    const label = backupLabel(backup);
    const pin = !backup.pinned;
    clearSaid();
    actionInProgress = backup.name;
    actionType = null;
    try {
      await pinBackup(backup.name, pin);
      const newest = retention ? `your newest ${formatCount(retention.count)}` : 'the newest ones it keeps';
      toast.success(
        pin
          ? `Pinned ${label}. HOPS keeps it until you delete it.`
          : `Unpinned ${label}. It now counts with the others, and HOPS deletes it in turn once it is older than ${newest}.`
      );
    } catch (err) {
      actionError = led(pin ? "Couldn't pin the backup" : "Couldn't unpin the backup", err);
      toast.error(actionError);
    } finally {
      actionInProgress = null;
    }
    await loadBackups({ quiet: true });
  }

  async function handleDelete(backup: BackupRow) {
    const label = backupLabel(backup);
    const confirmed = await confirm({
      title: `Delete ${label}?`,
      // A row whose file is already gone: only its line in the list goes (B2).
      message: backup.fileMissing
        ? "Its file is already gone from HOPS's backups folder; this only takes it off the list."
        : "This backup file is removed from HOPS. This can't be undone.",
      confirmText: 'Delete',
      confirmStyle: 'danger',
    });

    if (!confirmed) return;

    actionInProgress = backup.name;
    actionType = 'delete';
    clearSaid();
    try {
      const done = await deleteBackup(backup.name);
      toast.success(`Deleted ${label}`);
      if (done.warning) {
        // Deleted, but a picture file only it used couldn't be: said, and kept on screen.
        actionWarning = done.warning;
        toast.warning(actionWarning);
      }
    } catch (err) {
      actionError = led("Couldn't delete the backup", err);
      toast.error(actionError);
    } finally {
      actionInProgress = null;
      actionType = null;
    }
    await loadBackups();
  }

  /** Download a backup file HOPS has no details of, as it is, to add it back with Add a backup from a file. */
  async function handleDownloadLeftover(f: BackupLeftover) {
    clearSaid();
    actionInProgress = f.name;
    actionType = null;
    try {
      downloadBlob(await downloadBackupLeftover(f.name), leftoverBackupDownloadName(f.name, f.savedAt));
    } catch (err) {
      actionError = led(`Couldn't download "${f.name}"`, err);
      toast.error(actionError);
    } finally {
      actionInProgress = null;
    }
  }

  /** A damaged copy's row label; the backup's unpacked file a restore that failed at a restart set aside reads as such. */
  const keptLabel = (c: DamagedCopy) => `${c.restoreFailed ? 'Restore that failed' : 'Damaged copy'} kept from ${backupWhen(c)}`;

  /**
   * Download a damaged copy: without its sign-in records and secret keys when the damage allows (the
   * scrub every backup gets); when it doesn't (HOPS answers 409), only after saying plainly what it holds.
   */
  async function handleDownloadDamaged(c: DamagedCopy) {
    const label = keptLabel(c);
    clearSaid();
    actionInProgress = c.name;
    actionType = null;
    try {
      // The scrubbed copy first; HOPS answers 409 when the damage stops the scrub (one scrub, no probe).
      let blob: Blob | null = null;
      try {
        blob = await downloadDamagedCopy(c.name, false);
      } catch (err) {
        if (httpStatusOf(err) !== 409) throw err;
      }
      if (!blob) {
        const ok = await confirm({
          title: `Download "${label}" as it is?`,
          message:
            "The damage stops HOPS from taking HOPS's sign-in records, its secret keys and the admin password (scrambled) out of this copy, as it does for every backup. " +
            "So this download still holds them: keep it to yourself, and don't send it to anyone.",
          confirmText: 'Download as it is',
          confirmStyle: 'warning',
        });
        if (!ok) return;
        downloadBlob(await downloadDamagedCopy(c.name, true), damagedCopyDownloadName(c.createdAt, true, c.restoreFailed));
        return;
      }
      downloadBlob(blob, damagedCopyDownloadName(c.createdAt, false, c.restoreFailed));
    } catch (err) {
      actionError = led(c.restoreFailed ? "Couldn't download the restore that failed" : "Couldn't download the damaged copy", err);
      toast.error(actionError);
    } finally {
      actionInProgress = null;
    }
  }

  /** Delete a damaged copy: asked first, as a backup's Delete is. */
  async function handleDeleteDamaged(c: DamagedCopy) {
    const label = keptLabel(c);
    const confirmed = await confirm({
      title: `Delete "${label}"?`,
      message: c.restoreFailed
        ? "The backup's copy that couldn't be restored is removed from HOPS's data folder. This can't be undone."
        : "This copy of the damaged database is removed from HOPS's data folder. This can't be undone.",
      confirmText: 'Delete',
      confirmStyle: 'danger',
    });
    if (!confirmed) return;
    actionInProgress = c.name;
    actionType = 'delete';
    clearSaid();
    try {
      await deleteDamagedCopy(c.name);
      toast.success(`Deleted "${label}"`);
    } catch (err) {
      actionError = led(c.restoreFailed ? "Couldn't delete the restore that failed" : "Couldn't delete the damaged copy", err);
      toast.error(actionError);
    } finally {
      actionInProgress = null;
      actionType = null;
    }
    await loadBackups();
  }

  async function handleDiscardPending() {
    clearSaid();
    try {
      await discardPendingRestore();
      toast.success('The restore was cancelled; nothing will be restored.');
    } catch (err) {
      actionError = led("Couldn't cancel the restore", err);
      toast.error(actionError);
    }
    await loadBackups();
  }

  // The download itself is the link (the browser saves the .zip), so the page never sees HOPS's answer to it: HOPS is
  // asked how it ended, and why it failed, or the pictures it is without, are said.
  async function handleDownload(backup: BackupRow) {
    clearSaid();
    const label = backupLabel(backup);
    try {
      // HOPS must have the link's request before it is asked; it then answers when the download's file is made.
      await new Promise((r) => setTimeout(r, 1500));
      const missing = (await checkBackupImages(backup.name)).missing.length;
      // Nothing missing leaves the line alone: the answer after a big backup's download can come late.
      if (missing > 0) actionWarning = `The download of ${label} lacks ${countWords(missing, 'picture')} it uses: ` + (missing === 1
        ? "its file is missing or was changed. If you restore this download where HOPS doesn't have that picture, what used it goes without it, and the restore's report says where. To try to put it right first: on Settings › Database, click Check database, which says what you can do about it, then on Settings › Backups click the down-arrow button (Download) on the backup's row again."
        : "their files are missing or were changed. If you restore this download where HOPS doesn't have those pictures, what used them goes without them, and the restore's report says where. To try to put them right first: on Settings › Database, click Check database, which says what you can do about them, then on Settings › Backups click the down-arrow button (Download) on the backup's row again.");
    } catch (err) {
      if (httpStatusOf(err) === 422) {
        // The download failed, or was refused as damaged (review 2, R2-2): HOPS's own words, and the list read again
        // so the row shows it.
        actionError = errorReason(err);
        toast.error(actionError);
        await loadBackups({ quiet: true });
        return;
      }
      // What stopped the check may have answered the download too (a proxy's sign-in page, saved under the backup's name).
      actionWarning = `${endSentence(led(`Couldn't check which pictures the download of ${label} includes`, err))} If your browser saved a file, it may not be the backup: if it doesn't open as a .zip file, delete it.`;
    }
  }

  /** Delete of one backup file HOPS has no details of: asked first, as a backup's Delete is. */
  async function handleDeleteLeftover(f: BackupLeftover) {
    const confirmed = await confirm({
      title: `Delete "${f.name}"?`,
      message: "This file is removed from HOPS's backups folder. This can't be undone.",
      confirmText: 'Delete',
      confirmStyle: 'danger',
    });
    if (!confirmed) return;
    actionInProgress = f.name;
    actionType = 'delete';
    clearSaid();
    try {
      await deleteBackupLeftover(f);
      toast.success(`Deleted "${f.name}"`);
    } catch (err) {
      actionError = led("Couldn't delete the file", err);
      toast.error(actionError);
    } finally {
      actionInProgress = null;
      actionType = null;
    }
    await loadBackups();
  }

  /** Where an old file is, in HOPS's data folder (its folder's own path there, as the admin finds it on disk). */
  function oldFileWhere(f: OldFile): string {
    return f.in === '' ? "in HOPS's data folder" : `in the folder ${f.in} in HOPS's data folder`;
  }

  /** The row's name for a linked old folder HOPS can't follow, by why (review 3.6e-g H7). */
  function unreachableLabel(f: OldFile): string {
    if (f.unreachable === 'denied') return 'Link to a folder HOPS may not open';
    if (f.unreachable === 'other') return "Link to a folder HOPS can't open";
    return "Link to a folder HOPS can't reach";
  }

  /** An old icon or background file that may be the only copy of its picture (review 3.6e F3): HOPS has no sound copy
   *  of its own, or couldn't read the file to tell. The upgrade keeps such a file where it was, and its report line says
   *  so. A picture only an older backup used is never marked so (backupOnly; owner, 2026-12-10, review 3.6e-h J5). */
  function onlyCopy(f: OldFile): f is OldFile & { picture: 'icon' | 'background' } {
    return (f.picture === 'icon' || f.picture === 'background') && (f.ownCopy === OWN_COPY.none || f.ownCopy === OWN_COPY.unread);
  }

  /** An old picture file only an older backup used, that HOPS has no sound copy of (or couldn't read): a restore never
   *  uses the file, so its row says so calmly, with nothing to do (owner, 2026-12-10, review 3.6e-h J5). */
  function backupOnly(f: OldFile): f is OldFile & { ownCopy: 'none' | 'unread' } {
    return f.picture === 'picture' && (f.ownCopy === OWN_COPY.none || f.ownCopy === OWN_COPY.unread);
  }

  /** An old file's name on the page: an old icon or background whose picture's name HOPS knows is shown by that name with
   *  the file's own beside it ("Router (3fa9c0e1….png)"; a released HOPS named the file by a code), so the admin can tell
   *  the rows apart (owner, 2026-12-10, review 3.6e-h J1). Its row, Delete question and messages all name it so. */
  function oldFileLabel(f: OldFile): string {
    return f.pictureName ? `${f.pictureName} (${f.name})` : f.name;
  }

  /** The row's note for an old picture file that may be the only copy of its picture. */
  function onlyCopyNote(f: OldFile): string {
    if (f.ownCopy === OWN_COPY.unread) return `may be the only copy of this ${f.picture}: HOPS couldn't read it to check for its own`;
    // Where HOPS doesn't know its picture's name, the row itself says to rename it after uploading it: the Download tip
    // shows only on hover (review 3.6e-j L1; its Delete question says why, RENAME_OLD_PICTURE).
    return f.pictureName
      ? `may be the only copy of this ${f.picture}: HOPS has none of its own`
      : `may be the only copy of this ${f.picture}: HOPS has no copy of its own and doesn't know its name, so rename it after uploading it`;
  }

  /** Delete's question for one old file: what deleting it loses, and for a picture that may be the only copy, how to keep it. */
  function oldFileQuestion(f: OldFile): string {
    if (f.link) {
      return "This link is removed from HOPS's data folder; what it points to isn't touched. HOPS no longer uses it. This can't be undone.";
    }
    if (backupOnly(f)) {
      // Only an older backup used it: deleting it changes nothing for a restore, as its report line says (owner,
      // 2026-12-10, review 3.6e-g H4, 3.6e-h J5). No Download: a restore never uses it.
      return `${OLD_BACKUP_PICTURE_RESTORE[f.ownCopy]}. Deleting it can't be undone.`;
    }
    if (!onlyCopy(f)) {
      return `${f.folder ? 'This empty folder' : 'This file'} is removed from HOPS's data folder. HOPS no longer uses it. This can't be undone.`;
    }
    const uploaded = f.picture === 'icon' ? 'an icon you uploaded' : 'a background you uploaded';
    if (f.ownCopy === OWN_COPY.unread) {
      // It can't be read, so it can't be downloaded either: as the upgrade's report line says, it goes once the pictures
      // show as before.
      const these = f.picture === 'icon' ? 'icons' : 'backgrounds';
      return `HOPS couldn't read this file to check whether it has its own copy, so it may be the only copy of ${uploaded}. Delete it only once your ${these} show as before: deleting it can't be undone.`;
    }
    // How to keep it is the server's words (KEEP_OLD_PICTURE; the upgrade's report lines say the same: review 3.6e fixes G7).
    // Where HOPS doesn't know its picture's name, the download keeps the file's own name: say to rename it (review 3.6e-h J1).
    const rename = f.pictureName ? '' : ` ${RENAME_OLD_PICTURE[f.picture]}.`;
    return `HOPS has no copy of this ${f.picture} of its own, so this file may be the only copy of ${uploaded}. To keep it, ${KEEP_OLD_PICTURE[f.picture]}.${rename} Deleting it can't be undone.`;
  }

  /** The server's "Couldn't delete the file: why. What to do." (or download), said of this old file or folder by its name
   *  and folder, with one lead (review 3.6e-g H2: Delete and Download alike). */
  function oldFileFailed(lead: string, f: OldFile, err: unknown): string {
    const msg = led(lead, err);
    const verb = lead.split(' ')[1];
    return msg.startsWith(lead) ? `Couldn't ${verb} "${oldFileLabel(f)}" ${oldFileWhere(f)}${msg.slice(lead.length)}` : msg;
  }

  /** Download of an old picture that may be the only copy (review 3.6e fixes G9), as a leftover backup file's Download. */
  async function handleDownloadOldFile(f: OldFile) {
    clearSaid();
    actionInProgress = f.path;
    actionType = null;
    try {
      downloadBlob(await downloadOldFile(f), oldFileDownloadName(f));
    } catch (err) {
      actionError = oldFileFailed("Couldn't download the file", f, err);
      toast.error(actionError);
      await loadBackups({ quiet: true });
    } finally {
      actionInProgress = null;
    }
  }

  /** The Download button's tip for an old picture: what the download is for, and, where HOPS doesn't know its picture's
   *  name, to rename it after uploading it (review 3.6e-h J1; its Delete question says why). */
  function oldFileDownloadTitle(f: OldFile): string {
    const tip = f.picture === 'background' ? 'Download, to add it again with Upload backgrounds' : 'Download, to add it again with Upload icons';
    return f.pictureName ? tip : `${tip}, then rename it with its Edit…`;
  }

  /** Delete of one old file HOPS no longer uses: asked first, as a leftover backup file's Delete is. */
  async function handleDeleteOldFile(f: OldFile) {
    const confirmed = await confirm({
      title: `Delete "${oldFileLabel(f)}"?`,
      message: oldFileQuestion(f),
      confirmText: 'Delete',
      confirmStyle: 'danger',
    });
    if (!confirmed) return;
    actionInProgress = f.path;
    actionType = 'delete';
    clearSaid();
    try {
      await deleteOldFile(f);
      toast.success(`Deleted "${oldFileLabel(f)}"`);
    } catch (err) {
      // "the folder", for an empty folder that now has files in it (review 3.6e fixes G6).
      actionError = oldFileFailed(f.folder ? "Couldn't delete the folder" : "Couldn't delete the file", f, err);
      toast.error(actionError);
    } finally {
      actionInProgress = null;
      actionType = null;
    }
    await loadBackups({ quiet: true });
  }

  function handleUnknownPreview() {
    clearSaid();
    unknownPreview = leftoverPictures;
  }

  async function handleUnknownConfirm() {
    if (!unknownPreview) return;
    unknownBusy = true;
    clearSaid();
    // One request for them all (a Pi Zero with hundreds must not take hundreds); HOPS goes past a file already gone
    // and says each one it couldn't delete.
    try {
      const r = await deleteLeftoverPictures(unknownPreview);
      if (r.failed.length === 0) {
        toast.success(`Deleted ${countWords(r.deleted, 'leftover picture')}`);
      } else {
        actionError = leftoverPicturesPartway(r.deleted, r.failed.length, r.failed[0].why);
        toast.error(actionError);
      }
    } catch (err) {
      actionError = led("Couldn't delete the leftover pictures", err);
      toast.error(actionError);
    } finally {
      unknownPreview = null;
      unknownBusy = false;
    }
    await loadBackups();
  }

  /** What Delete leftover pictures would delete, in one line (B6): how many, and their size in all. */
  function leftoverPicturesSummary(files: BackupLeftover[]): string {
    const n = files.length;
    const bytes = files.reduce((t, f) => t + f.size, 0);
    const unknown = files.some((f) => f.sizeUnknown);
    const size = unknown ? `at least ${sizeText(bytes)} in all (HOPS couldn't read the size of some)` : `${sizeText(bytes)} in all`;
    return n === 1
      ? `1 picture file nothing uses, ${unknown ? "of a size HOPS couldn't read" : sizeText(bytes)}, would be deleted for good.`
      : `${formatCount(n)} picture files nothing uses, ${size}, would be deleted for good.`;
  }

  /** Delete leftover pictures stopped partway (B7): how many went, and why the rest didn't. */
  function leftoverPicturesPartway(deleted: number, failed: number, why: string): string {
    // HOPS's one data-folder sentence (review 3.6e-g H6; tenet 12).
    const advice = `${DATA_FOLDER_CHECK_SENTENCE}, then click Delete leftover pictures again.`;
    if (deleted === 0) return `Couldn't delete the ${countWords(failed, 'leftover picture')}: ${why}. ${advice}`;
    const others = failed === 1 ? 'the other' : `the other ${formatCount(failed)}`;
    return `Deleted ${formatCount(deleted)} of ${countWords(deleted + failed, 'leftover picture')}. Couldn't delete ${others}: ${why}. ${advice}`;
  }

  async function handleUpload(files: File[]) {
    const file = files[0];
    if (!file) return;
    uploading = true;
    clearSaid();
    let had: BackupAlreadyHadError | null = null;
    try {
      const r = await uploadBackup(file);
      // An added backup starts pinned (Task 187): kept until you delete it, and not counted.
      toast.success(addedBackupMessage(file.name));
      const notes = [
        ...(r.warning ? [`${r.warning}.`] : []),
        ...(r.madeAtUnknown ? ["HOPS couldn't tell when this backup was made, so it is listed as made when you added it, and the clean-up counts it as the oldest."] : [])
      ];
      if (notes.length > 0) {
        actionWarning = `${file.name}: ${notes.join(' ')}`;
        toast.warning(actionWarning);
      }
    } catch (err) {
      if (err instanceof BackupAlreadyHadError) had = err;
      else {
        actionError = led("Couldn't upload the backup", err);
        toast.error(actionError);
      }
    } finally {
      uploading = false;
    }
    await loadBackups();
    // A backup HOPS already has is no failure: information, naming its row as the list just read shows it.
    if (had) {
      actionInfo = alreadyHadWords(had.existing, twins.get(had.existing.name), $dateStyle);
      toast.info(actionInfo);
    }
  }

  async function handleCleanupPreview() {
    cleaning = true;
    clearSaid();
    try {
      cleanupPreview = await previewBackupCleanup();
    } catch (err) {
      actionError = led("Couldn't work out what to clean up", err);
    } finally {
      cleaning = false;
    }
  }

  async function handleCleanupConfirm() {
    if (!cleanupPreview) return;
    cleaning = true;
    clearSaid();
    try {
      const done = await confirmBackupCleanup(cleanupPreview.deletions.map((d) => d.name));
      toast.success(`Deleted ${countWords(done.deleted.length, 'backup')}${done.pictures > 0 ? ` and ${countWords(done.pictures, 'picture')} only they used` : ''}`);
      if (done.warning) {
        // Deleted, but the picture sweep after them couldn't finish (S13): said now, and kept on screen.
        actionWarning = done.warning;
        toast.warning(actionWarning);
      }
      cleanupPreview = null;
    } catch (err) {
      actionError = led("Clean up didn't finish", err);
      toast.error(actionError);
      cleanupPreview = null;
    } finally {
      cleaning = false;
    }
    await loadBackups();
  }

  /** The reasons a backup is made, as HOPS sends them (the one list, generated from the server). */
  const REASON = {
    startup: 'startup', beforeSave: 'before-save', byYou: 'by-you', beforeRestore: 'before-restore',
    beforeReset: 'before-factory-reset', beforeUpgrade: 'before-upgrade'
  } as const satisfies Record<string, BackupReason>;

  function problemText(p: BackupProblem): string {
    const at = when(p.at);
    if (p.kind === BACKUP_PROBLEMS.rotationFailed) {
      // Each named as the rows name a backup (its time to the second, what made it), never by its file name.
      if (p.backups?.length) {
        return `Old backups couldn't be deleted (${at}): ${notDeletedWords(p.backups, $dateStyle)}${!p.count ? '' : p.count === 1 ? '; the other one was deleted' : `; the other ${formatCount(p.count)} were deleted`}`;
      }
      return `Old backups couldn't be deleted (${at}): ${p.reason}`;
    }
    // One sentence pattern (3.6b browser review S6): which backup, when, then HOPS's words (the step, why, what to do).
    if (p.kind === BACKUP_PROBLEMS.restoreFailed) {
      const reason = p.reason.endsWith('.') ? p.reason : `${p.reason}.`;
      return `Couldn't restore the backup${p.backupAt ? ` from ${backupTime(p.backupAt, $dateStyle)}` : ''} when HOPS restarted (${at}): ${reason}`;
    }
    // A picture file HOPS no longer needs and couldn't delete: HOPS's own sentence; the file is counted below.
    if (p.kind === BACKUP_PROBLEMS.pictureSweep) {
      const n = p.count ?? 0;
      return n > 0
        ? `${n === 1 ? 'A picture file' : `${formatCount(n)} picture files`} HOPS no longer needs couldn't be deleted (${at}): ${p.reason}.`
        : `HOPS couldn't clear out the picture files it no longer needs (${at}): ${p.reason}.`;
    }
    // What the listing found (Task 162, L1/L2): whole sentences, with what to do; no moment (it is now).
    if (p.kind === BACKUP_PROBLEMS.noBackups) return p.reason;
    // The safety backup before an upgrade (Task 199): the next start takes it, so no Create backup. That start was
    // refused, so Restart HOPS isn't there: the start-up page's words (review B, I1).
    if (p.kind === BACKUP_PROBLEMS.upgradeBackupFailed) return `HOPS couldn't make the safety backup before the upgrade (${at}): ${p.reason}. HOPS tries again each time it starts. Check the free disk space and that HOPS can write to its backups folder, ${THEN_START_AGAIN}.`;
    if (p.kind === BACKUP_PROBLEMS.restoreRecovered || p.kind === BACKUP_PROBLEMS.tempFilesLeft) return `${p.reason} (${at}).`;
    // The database check (Task 169): the same words as the notices.
    if (p.kind === BACKUP_PROBLEMS.databaseDamaged) return `HOPS's database is damaged. Restore a recent backup: in the list below, click ${RESTORE_BUTTON} on the row of one from before ${at}. Until then HOPS keeps running, makes no new backups and deletes no old ones. What the check found is on Settings › Database.`;
    if (p.kind === BACKUP_PROBLEMS.databaseProblems) return `HOPS found ${p.reason} in your saved data on ${at}. HOPS changed nothing and keeps making backups. To see ${p.count === 1 ? 'the problem' : 'the problems'} and what to do: Settings › Database.`;
    if (p.kind === BACKUP_PROBLEMS.databaseUnchecked) {
      const when = p.trigger === CHECK_TRIGGERS.beforeBackup ? 'before a backup' : p.trigger === CHECK_TRIGGERS.byButton ? 'with Check database' : p.trigger === CHECK_TRIGGERS.afterSave ? 'after a save' : 'when it started';
      // As the notice says it, the file checked or not (never "doesn't know" of a file checked sound).
      if (!p.fileUnchecked) return `HOPS couldn't check part of its saved data ${when} (${at}): ${p.reason}. The database file itself was checked and is sound. To check again, click Check database on Settings › Database.`;
      return `HOPS couldn't check its database ${when} (${at}): ${p.reason}. So it doesn't know whether it is sound.${p.trigger === CHECK_TRIGGERS.beforeBackup ? " HOPS made the backup anyway, and marked it in the list below as made while it couldn't check." : ''} To check again, click Check database on Settings › Database.`;
    }
    if (p.kind === BACKUP_PROBLEMS.backupSkippedBusy) return `HOPS didn't make a backup before a save (${at}): ${p.reason}. The next save makes one.`;
    if (p.kind === BACKUP_PROBLEMS.backupRefused) {
      const which = p.trigger === REASON.startup ? 'The backup HOPS takes when it starts' : p.trigger === REASON.beforeSave ? 'The backup HOPS takes before each save' : p.trigger === REASON.byYou ? 'The backup you asked for' : p.trigger === REASON.beforeUpgrade ? 'The safety backup before the upgrade' : 'A backup';
      return `${which} wasn't made (${at}), because HOPS's database is damaged. HOPS kept every older backup.`; // what the check found: in HOPS's log (review R26-3)
    }
    const what =
      p.trigger === REASON.startup ? 'its start-up backup' :
      p.trigger === REASON.beforeSave ? 'the safety backup before a save' :
      p.trigger === REASON.beforeRestore ? 'the safety backup before a restore' :
      p.trigger === REASON.beforeReset ? 'the safety backup before a factory reset' :
      p.trigger === REASON.byYou ? 'the backup you asked for' :
      p.trigger === REASON.beforeUpgrade ? 'the safety backup before the upgrade' :
      'a backup';
    return `HOPS couldn't make ${what} (${at}): ${p.reason}`;
  }

  const when = (dateStr: string) => formatDate(dateStr, 'dateTime', $dateStyle);
</script>

<!-- #backups: the whole page (its title row's buttons included), as the tests and links address it. -->
<div id="backups">
<header class="section-header">
  <h2 class="section-title">Backups</h2>
  <div class="section-actions">
    <!-- Shown only when it would delete something (Task 187); when HOPS couldn't tell, shown (its preview says why). -->
    {#if cleanupDeletes !== 0 || cleanupPreview}
      <Button variant="secondary" icon="mdi:broom" loading={cleaning} disabled={loading} onclick={handleCleanupPreview}>Clean up now</Button>
    {/if}
    <UploadButton
      what="a backup"
      label="Add a backup from a file"
      describedby="backup-add-hint"
      multiple={false}
      variant="secondary"
      inputLabel="Backup file to upload"
      accept={BACKUP_UPLOAD_TYPES}
      {uploading}
      disabled={loading}
      onfiles={(f) => void handleUpload(f)}
    />
    <ActionButton action="create" label="Create backup" busy={creating} disabled={loading} onclick={handleCreate} />
  </div>
</header>
<!-- The page's explanation (Task 187, owner-approved words): one short line each, all in the lede's one look. -->
<div class="lede">
  <p>
    A backup holds your dashboards, tabs, folders and tiles, your icons and backgrounds and their categories, Discovery and its
    categories, and every Global setting. It never holds the admin password, who is signed in, or the theme (each browser keeps its own).
  </p>
  <p>HOPS takes a backup when it starts, before each change to your dashboards, icons, backgrounds, detectors or categories (saving a Global setting doesn't make one), and before an upgrade, a restore or a factory reset.</p>
  <p>
    Clicking {DOWNLOAD_BUTTON} on a backup's row gives one file with the backup and every icon and background you added, whether or not a tile uses it. It holds any
    password or key you typed into a tile's address, and isn't encrypted: keep it somewhere private, away from the HOPS computer.
  </p>
  {#if retention}
    <p data-testid="backup-retention">
      {retentionSentence(retention, when)} Change {formatCount(retention.count)} in
      <a class="settings-link" href="/settings/global#backups">{globalSettingsPath('backups')}</a>.
    </p>
  {/if}
  <!-- Add a backup from a file's own line (Task 174's hint, now tied to the button by its name and describedby). -->
  <p id="backup-add-hint" data-testid="backup-add-hint">
    Add a backup from a file puts a backup you downloaded earlier into the list. Nothing is restored until you click {RESTORE_BUTTON} on its row.
  </p>
</div>

<div class="backup-content">
    <!-- Warnings: app.css .status-banner (boxed, warning), the theme's colours. -->
    {#each problems as p (p.kind + p.at)}
      {#if p.kind === BACKUP_PROBLEMS.databaseDamaged || p.kind === BACKUP_PROBLEMS.backupRefused || p.kind === BACKUP_PROBLEMS.restoreFailed}
        <!-- A damaged database, or a restore that failed, is a failure, not a warning: the shared .alert-error. -->
        <div class="alert-error action-error" role="alert" data-problem-kind={p.kind}>
          {problemText(p)}
        </div>
      {:else}
        <div class="problem status-banner boxed" role="alert" data-problem-kind={p.kind}>
          <Icon icon="mdi:alert-outline" width="18" />
          <div class="problem-text">
            <span>{problemText(p)}</span>
          </div>
        </div>
      {/if}
    {/each}

    {#if restart.phase === 'restoring'}
      <p class="restart-status status-banner boxed tone-info" role="status" data-testid="restore-status">
        <Icon icon="mdi:information-outline" width="18" />
        <span>Restoring… HOPS is restarting to apply the backup. Everyone is signed out: this page asks you to sign in again once HOPS is back.{#if olderRestore}
          An older HOPS made this backup, so HOPS converts it first and fetches any pictures it used from other addresses: this can take a few minutes.{/if}{#if restart.updating}
          {restart.updating}{/if}</span>
      </p>
    {:else if restart.phase === 'failed' && !waitingShown}
      <div class="alert-error action-error" role="alert" data-testid="restore-status">{restart.text}</div>
    {:else if restart.phase === 'over'}
      <p class="restart-status status-banner boxed tone-info" role="status" data-testid="restore-status">
        <Icon icon="mdi:information-outline" width="18" />
        <span>{restart.text}</span>
      </p>
    {/if}

    {#if waitingShown}
      <!-- The one Restart HOPS panel (Settings › Global settings has the same), with the restore's own Cancel. -->
      <RestartPanel
        waiting
        busy={restart.phase === 'restarting'}
        onrestart={handleRestartNow}
        {runtime}
        testid="restore-waiting"
        errorTestid="restore-status"
        error={restart.phase === 'failed' ? restart.text : ''}
      >
        {#snippet status()}
          <p role="alert">A restore is waiting for HOPS to restart. Restart HOPS to finish it, or cancel it.</p>
        {/snippet}
        {#snippet actions()}
          <ActionButton action="cancel" label="Cancel the restore" disabled={restart.phase === 'restarting'} onclick={handleDiscardPending} />
        {/snippet}
        {#snippet result()}
          {#if restart.phase === 'restarting' && restart.updating}
            <p role="status" data-testid="restore-status">{restart.updating}</p>
          {/if}
        {/snippet}
      </RestartPanel>
    {/if}

    {#if actionError}
      <div class="alert-error action-error" role="alert">{actionError}</div>
    {/if}

    {#if actionInfo}
      <p class="status-banner boxed tone-info restart-status" role="status" data-testid="backup-already-had">
        <Icon icon="mdi:information-outline" width="18" />
        <span>{actionInfo}</span>
      </p>
    {/if}

    {#if actionWarning}
      <div class="problem action-warning status-banner boxed" role="alert">
        <Icon icon="mdi:alert-outline" width="18" />
        <span>{actionWarning}</span>
      </div>
    {/if}

    {#if notBackupFiles.length > 0}
      <div class="problem status-banner boxed" role="alert" data-testid="not-backup-files">
        <Icon icon="mdi:alert-outline" width="18" />
        <span>
          HOPS's backups folder holds {notBackupFiles.length === 1 ? 'a folder or link' : `${formatCount(notBackupFiles.length)} folders or links`} named like a backup:
          {notBackupFiles.join(', ')}. HOPS leaves {notBackupFiles.length === 1 ? 'it' : 'them'} alone. Remove {notBackupFiles.length === 1 ? 'it' : 'them'} yourself
          from the backups folder inside HOPS's data folder {DATA_FOLDER_WHERE}.
        </span>
      </div>
    {/if}

    {#if leftoverPicturesError}
      <div data-testid="leftover-pictures-error">
        <LoadError what="the leftover pictures" error={leftoverPicturesError} whole retryLabel="Retry the leftover pictures" onretry={() => loadBackups({ quiet: true })} />
      </div>
    {/if}
    {#if leftoverPictures.length > 0 && leftoverPicturesWait}
      <!-- A backup file below the list may need them (its only copies): what to do first, and no Delete. -->
      <p class="intro-line" data-testid="leftover-pictures-wait">{leftoverPicturesWait}</p>
    {:else if leftoverPictures.length > 0 && !unknownPreview}
      <div class="intro-line unknown-row">
        <span>
          {countWords(leftoverPictures.length, 'leftover picture')}: pictures in HOPS's folder that no dashboard or backup uses.
          HOPS keeps them until you delete them.
        </span>
        <Button variant="secondary" loading={unknownBusy} onclick={handleUnknownPreview}>Delete leftover pictures</Button>
      </div>
    {/if}

    {#if unknownPreview && !leftoverPicturesWait}
      <div class="cleanup-preview" role="region" aria-label="Leftover pictures preview">
        <p><strong>{leftoverPicturesSummary(unknownPreview)}</strong></p>
        <div class="preview-actions">
          <ActionButton action="cancel" onclick={() => (unknownPreview = null)} disabled={unknownBusy} />
          <ActionButton action="delete" label={`Delete ${unknownPreview.length === 1 ? 'it' : `these ${formatCount(unknownPreview.length)}`}`}
            onclick={handleUnknownConfirm} disabled={unknownBusy} />
        </div>
      </div>
    {/if}

    {#if cleanupPreview}
      {@const dels = cleanupPreview.deletions}
      {@const pics = cleanupPreview.pictures}
      {@const picsError = cleanupPreview.picturesError ?? ''}
      <div class="cleanup-preview" role="region" aria-label="Clean up preview">
        {#if dels.length === 0}
          <PanelClose onclick={() => (cleanupPreview = null)} />
          <p>Nothing to delete: {keepRule()}, and there are no more than that.</p>
        {:else}
          <p><strong>{dels.length === 1 ? 'This backup would be deleted' : `These ${countWords(dels.length, 'backup')} would be deleted`}, because {keepRule()}:</strong></p>
          <ul>
            {#each dels as d (d.name)}
              <li><span class="backup-name">{#if d.madeAtUnknown}Added from a file on {backupWhen(d)} (HOPS couldn't tell when it was made){:else}{backupWhen(d)} · {backupKindWords(d.reason, d.upgradeTo, d.beforeChange)}{/if} · {sizeText(d.size)}{twins.get(d.name) ? ` · ${twins.get(d.name)}` : ''}</span></li>
            {/each}
          </ul>
          {#if picsError}
            <p class="freed-unknown" role="alert">{picsError} Some pictures you deleted may go with {dels.length === 1 ? 'it' : 'them'}.</p>
          {:else if pics > 0}
            <p>
              {countWords(pics, 'picture')} you deleted ({sizeText(cleanupPreview.picturesBytes)}) would go with {dels.length === 1 ? 'it' : 'them'}, because no other
              backup uses {pics === 1 ? 'it' : 'them'}.
            </p>
          {/if}
          <p class="why">
            When you delete an icon or a background that a backup uses, HOPS keeps its file, so restoring that backup brings it back. Pinned
            backups are never deleted.
          </p>
          <div class="preview-actions">
            <ActionButton action="cancel" onclick={() => (cleanupPreview = null)} disabled={cleaning} />
            <ActionButton action="delete" label={`Delete ${dels.length === 1 ? 'it' : `these ${formatCount(dels.length)}`}`}
              onclick={handleCleanupConfirm} disabled={cleaning} />
          </div>
        {/if}
      </div>
    {/if}

    {#if damagedCopiesError}
      <div data-testid="damaged-copies-error">
        <LoadError what="the copies of a damaged database" error={damagedCopiesError} whole retryLabel="Retry the damaged copies" onretry={() => loadBackups({ quiet: true })} />
      </div>
    {:else if damagedCopies.length > 0}
      <!-- THE backup row, for a damaged database kept aside before a restore, and for the backup a restore that failed at a restart set aside: Download and Delete. -->
      <div class="backup-list" data-testid="damaged-copies">
        {#each damagedCopies as c (c.name)}
          {@const busy = actionInProgress === c.name}
          {@const label = keptLabel(c)}
          <div class="backup-item" class:busy data-damaged-copy={c.name}>
            <div class="backup-info">
              <span class="backup-name" title={c.name}>{label}</span>
              <span class="backup-meta">
                {sizeText(c.size)} &middot; <span class="kept">{c.restoreFailed ? 'kept until you delete it or another restore fails' : 'kept until you delete it'}; not a backup HOPS can restore</span>
              </span>
            </div>
            <div class="backup-actions">
              <!-- A button, not the backups' <a download>: a copy the damage stops HOPS scrubbing downloads only after a warning. -->
              <Button variant="secondary" class="btn-icon" icon="mdi:download" title="Download" ariaLabel={`Download ${label}`}
                loading={busy && actionType === null} disabled={!!actionInProgress} onclick={() => handleDownloadDamaged(c)} />
              <ActionButton action="delete" iconOnly ariaLabel={`Delete ${label}`} busy={busy && actionType === 'delete'} disabled={!!actionInProgress} onclick={() => handleDeleteDamaged(c)} />
            </div>
          </div>
        {/each}
      </div>
    {/if}

    {#if loading}
      <p class="muted">Loading…</p>
    {:else if error}
      <LoadError what="the backups" {error} onretry={loadBackups} />
    {:else if backups.length === 0 && startupPending}
      <EmptyState icon="mdi:database-clock-outline" text={startupBackupText()} />
    {:else if backups.length === 0}
      <EmptyState icon="mdi:database-off-outline" text="No backups yet. HOPS takes one when it starts and before each change to your dashboards; use the buttons above to create one, or to add one from a file, now." />
    {:else}
      <div class="backup-list">
        {#each paginate(backups, listPage, listSize).items as backup (backup.name)}
          {@const busy = actionInProgress === backup.name}
          {@const label = backupLabel(backup)}
          <div class="backup-item" class:busy data-backup-name={backup.name} data-pinned={backup.pinned ? 'true' : 'false'}>
            <div class="backup-info">
              <span class="backup-title">
                <span class="backup-when" title={backup.name}>{backupWhen(backup)}</span>
                <!-- The state in words beside the name (owner, 2026-12-05): the tag Settings › Global settings' "Default (…)"
                     and the detectors' "Off" use. -->
                {#if backup.pinned}<span class="badge badge--info badge--pill" data-testid="backup-pinned" title="HOPS keeps this backup until you delete it">Pinned</span>{/if}
              </span>
              <span class="backup-meta">
                {#if backup.reason === BACKUP_FROM_FILE && backup.addedAt && !backup.madeAtUnknown}
                  Added from a file on {backupTime(backup.addedAt, $dateStyle)} (made at the time above) &middot; {sizeText(backup.size)}
                {:else}
                  {backupKindWords(backup.reason, backup.upgradeTo, backup.beforeChange)} &middot; {sizeText(backup.size)}
                {/if}
                {#if twins.get(backup.name)}<span data-testid="backup-same-second">&middot; {twins.get(backup.name)}</span>{/if}
              </span>
              {#if backup.madeAtUnknown}
                <span class="unchecked-note" data-testid="backup-made-at-unknown">HOPS couldn't tell when this backup was made, so it shows when you added it, and the clean-up counts it as the oldest.</span>
              {/if}
              {#if backup.damaged}
                <span class="backup-problem" data-testid="backup-damaged"><Icon icon="mdi:alert-circle-outline" width="16" /> This backup is damaged and can't be restored.</span>
              {/if}
              {#if backup.unchecked}
                <span class="unchecked-note" data-testid="backup-unchecked">Made while HOPS couldn't check its database, so it may hold the same damage.</span>
              {/if}
              {#if backup.fileMissing}
                <span class="backup-problem" data-testid="backup-file-missing"><Icon icon="mdi:alert-circle-outline" width="16" /> This backup's file isn't in HOPS's backups folder, so it can't be restored or downloaded. If you moved it, put it back in the backups folder in HOPS's data folder {DATA_FOLDER_WHERE} and reload this page. If it is gone for good, {DELETE_BUTTON} on this row takes it off the list.</span>
              {/if}
            </div>
            <div class="backup-actions">
              {#if backup.damaged || backup.fileMissing}
                <Button variant="secondary" class="btn-icon" icon="mdi:download" disabled title={backup.fileMissing ? "This backup's file is missing, so it can't be downloaded." : "This backup is damaged, so it can't be downloaded."} ariaLabel={`Download ${label}`} />
              {:else}
                <a
                  class="btn btn-secondary btn-icon"
                  title="Download, with every icon and background you added"
                  aria-label={`Download ${label}`}
                  href={backupDownloadUrl(backup.name)}
                  download={backupDownloadName(backup.createdAt)}
                  onclick={() => void handleDownload(backup)}
                >
                  <Icon icon="mdi:download" width="18" />
                </a>
              {/if}
              <ActionButton
                action="restore"
                iconOnly
                ariaLabel={`Restore ${label}`}
                title={backup.fileMissing ? "This backup's file is missing, so it can't be restored." : backup.damaged ? "This backup is damaged and can't be restored." : undefined}
                busy={busy && actionType === 'restore'}
                disabled={!!actionInProgress || !!backup.damaged || !!backup.fileMissing}
                onclick={() => handleRestore(backup)}
              />
              <ActionButton
                action="delete"
                iconOnly
                ariaLabel={`Delete ${label}`}
                busy={busy && actionType === 'delete'}
                disabled={!!actionInProgress}
                onclick={() => handleDelete(backup)}
              />
              <!-- The pin (Task 187): pressed (the shared pressed look, app.css) and filled when pinned, an outline when not;
                   the row's "Pinned" tag says it in words (R10: never colour alone). -->
              <Button
                variant="secondary"
                class="btn-icon pin"
                icon={backup.pinned ? 'mdi:pin' : 'mdi:pin-outline'}
                aria-pressed={backup.pinned ? 'true' : 'false'}
                title={backup.fileMissing ? "This backup's file is missing, so there is nothing to keep." : backup.pinned ? 'Kept until you delete it. Click to unpin.' : 'Pin to keep it until you delete it.'}
                ariaLabel={`Pin ${label}`}
                loading={busy && actionType === null}
                disabled={!!actionInProgress || !!backup.fileMissing}
                onclick={() => handlePin(backup)}
              />
            </div>
          </div>
        {/each}
      </div>
      <Pager listKey={LIST_KEY} total={backups.length} bind:page={listPage} bind:size={listSize} name="Backups" />
    {/if}

    {#if leftoverBackups.length > 0}
      <!-- THE backup row, for a backup file HOPS has no details of: Download (to add it back) and Delete (HOPS can't
           restore or clean it up as it is).
           Below the list (B4), with one line saying what they are, not a sentence on every row (B3). -->
      <p class="intro-line" data-testid="leftover-backups-intro">
        Files in the backups folder that aren't in the list above. HOPS can't restore them as they are and never deletes them by itself.
        To use one, click {DOWNLOAD_BUTTON} on its row, then add the file with Add a backup from a file.
      </p>
      <div class="backup-list" data-testid="leftover-backups">
        {#each leftoverBackups as f (f.name)}
          {@const busy = actionInProgress === f.name}
          <div class="backup-item" class:busy data-leftover-backup={f.name}>
            <div class="backup-info">
              <span class="backup-name" title={f.name}>{f.name}</span>
              <span class="backup-meta">
                {f.sizeUnknown ? "Size unknown (HOPS couldn't read it)" : sizeText(f.size)} &middot; <span class="kept">not in HOPS's list of backups</span>
              </span>
            </div>
            <div class="backup-actions">
              <!-- A button, as a damaged copy's Download: the file as it is, to add it back. -->
              <Button variant="secondary" class="btn-icon" icon="mdi:download" title="Download, to add it back with Add a backup from a file"
                ariaLabel={`Download "${f.name}"`} loading={busy && actionType === null} disabled={!!actionInProgress} onclick={() => handleDownloadLeftover(f)} />
              <ActionButton action="delete" iconOnly ariaLabel={`Delete "${f.name}"`} busy={busy && actionType === 'delete'} disabled={!!actionInProgress} onclick={() => handleDeleteLeftover(f)} />
            </div>
          </div>
        {/each}
      </div>
    {/if}

    <!-- Old files HOPS no longer uses (phase 3.6e): THE backup row, as the leftover backup files above, with Delete only.
         The upgrade's report sends the admin here by this heading (OLD_FILES_HEADING, from the server's own words). -->
    {#if oldFilesError}
      <div data-testid="old-files-error">
        <LoadError what="the old files HOPS no longer uses" error={oldFilesError} whole retryLabel="Retry the old files" onretry={() => loadBackups({ quiet: true })} />
      </div>
    {:else if oldFiles.length > 0}
      <h3 class="sub-title" data-testid="old-files-heading">{OLD_FILES_HEADING}</h3>
      <p class="intro-line" data-testid="old-files-intro">
        Files an older HOPS kept in its data folder, and temporary copies HOPS couldn't remove. HOPS no longer uses them. Most only take disk
        space, but a picture marked "may be the only copy" could be an icon or background you still want: its Delete question says how to keep it. HOPS never
        deletes them by itself: to delete one, click {DELETE_BUTTON} on its row.
      </p>
      <div class="backup-list" data-testid="old-files">
        {#each oldFiles as f (f.path)}
          {@const busy = actionInProgress === f.path}
          <div class="backup-item" class:busy data-old-file={f.path}>
            <div class="backup-info">
              <span class="backup-name" title={f.path}>{oldFileLabel(f)}</span>
              <span class="backup-meta">
                {#if f.unreachable}
                  <!-- Review 3.6e fixes G4: can't reach is never "nothing there", and the link is never offered for Delete. -->
                  <!-- Review 3.6e-g H7: said by why, in HOPS's words (f.unreachableWords). -->
                  {unreachableLabel(f)} &middot; <span class="kept">{oldFileWhere(f)}</span> &middot; <span class="kept">{f.unreachableWords}</span>
                {:else if f.link}
                  {'Link'} &middot; <span class="kept">{oldFileWhere(f)}</span> &middot; <span class="kept">Delete removes only the link, not what it points to</span>
                {:else}
                  {f.folder ? 'Empty folder' : f.sizeUnknown ? "Size unknown (HOPS couldn't read it)" : sizeText(f.size)} &middot; <span class="kept">{oldFileWhere(f)}</span>{#if onlyCopy(f)}{' '}&middot; <span class="kept" data-testid="old-file-only-copy">{onlyCopyNote(f)}</span>{:else if backupOnly(f)}{' '}&middot; <span class="kept" data-testid="old-file-backup-only">only an older backup used this; a restore doesn't use it</span>{/if}
                {/if}
              </span>
            </div>
            {#if !f.unreachable}
              <div class="backup-actions">
                {#if f.ownCopy === OWN_COPY.none && (f.picture === 'icon' || f.picture === 'background')}
                  <!-- A button, as a leftover backup file's Download: the file as it is (review 3.6e fixes G9). -->
                  <Button variant="secondary" class="btn-icon" icon="mdi:download" title={oldFileDownloadTitle(f)}
                    ariaLabel={`Download "${oldFileLabel(f)}"`} loading={busy && actionType === null} disabled={!!actionInProgress} onclick={() => handleDownloadOldFile(f)} />
                {/if}
                <ActionButton action="delete" iconOnly ariaLabel={`Delete "${oldFileLabel(f)}"`} busy={busy && actionType === 'delete'} disabled={!!actionInProgress} onclick={() => handleDeleteOldFile(f)} />
              </div>
            {/if}
          </div>
        {/each}
      </div>
    {/if}
</div>
</div>

{#if restoreTarget}
  {@const target = restoreTarget}
  <RestoreBackupDialog
    title={`Restore ${backupLabel(target)}?`}
    unchecked={!!target.unchecked}
    onrestore={(password) => void runRestore(target, password)}
    oncancel={() => (restoreTarget = null)}
  />
{/if}

<style>
  .backup-content {
    display: flex;
    flex-direction: column;
    gap: 1rem;
  }

  .unknown-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
  }

  /* Warnings are app.css .status-banner (boxed, warning) and failures .alert-error: only the layout is here. */
  .problem,
  .restart-status {
    align-items: flex-start;
    margin: 0;
    padding: 0.75rem 1rem;
    line-height: 1.4;
    overflow-wrap: anywhere;
  }

  .problem :global(svg),
  .restart-status :global(svg) {
    margin-top: 1px;
  }

  .problem-text {
    flex: 1;
    min-width: 0;
  }

  .alert-error {
    overflow-wrap: anywhere;
  }

  /* The page's explanation (Task 187): the lede's one look (rulebook 12) for every line, one small gap between. */
  .lede {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    margin: 0 0 1rem;
  }

  .lede p,
  .intro-line {
    margin: 0;
    color: var(--text-secondary);
    line-height: 1.55;
  }

  /* .cleanup-preview and .preview-actions: the shared panel in app.css. */

  .kept {
    font-style: italic;
  }

  .backup-problem {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    color: var(--color-error-text);
  }

  .freed-unknown {
    color: var(--color-error-text);
  }

  .backup-title {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
  }

  .unchecked-note {
    color: var(--color-warning-text);
  }

  .backup-list {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .backup-item {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 0.75rem 1rem;
    background: var(--bg-secondary);
    border: 1px solid var(--border);
    border-radius: 0.5rem;
    transition: opacity 0.2s;
  }

  .backup-item.busy {
    opacity: 0.6;
  }

  .backup-info {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    min-width: 0;
    flex: 1;
  }

  .backup-name {
    font-size: var(--font-small);
    font-weight: 500;
    color: var(--text-primary);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .backup-info {
    font-size: var(--font-small);
  }

  .backup-when {
    font-weight: 600;
    color: var(--text-primary);
  }

  .backup-meta {
    color: var(--text-secondary);
  }

  .backup-actions {
    display: flex;
    gap: 0.375rem;
    flex-shrink: 0;
    margin-left: 0.75rem;
  }

</style>
