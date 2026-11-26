<script lang="ts">
  import { formatDate, dateStyle } from '$lib/utils/dateTime';
  import EmptyState from '$lib/components/shared/EmptyState.svelte';
  import { errorReason } from '$lib/utils/errors';
  import { retentionSentence, addedBackupMessage } from '$lib/utils/backupRetention';
  import { globalSettingsPath } from '$lib/settings/globalGroups';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import PanelClose from '$lib/components/shared/PanelClose.svelte';
  import LoadError from '$lib/components/shared/LoadError.svelte';
  import Icon from '@iconify/svelte';
  import {
    EditLeaseError, listBackups, createBackup, restoreBackup, deleteBackup, uploadBackup, previewBackupCleanup, confirmBackupCleanup,
    backupDownloadUrl, backupArchiveName, checkBackupImages, discardPendingRestore, restartHops,
    previewUnknownCleanup, confirmUnknownCleanup, type UnknownImage, downloadDamagedCopy, deleteDamagedCopy, httpStatusOf, type DamagedCopy,
    type AtticUsage, type BackupInfo, type BackupProblem, type BackupRetention, type CleanupDeletion
  } from '$lib/utils/api';
  import { refreshServerNotices } from '$lib/stores/config';
  import { confirm } from '$lib/stores/confirmModal';
  import { toast } from '$lib/stores/toast';
  import { anyBeingEditedRefusal } from '$lib/stores/editSession';
  import { onMount } from 'svelte';
  import Button from '$lib/components/shared/Button.svelte';
  import UploadButton from '$lib/components/shared/UploadButton.svelte';
  import RestartPanel from '$lib/components/shared/RestartPanel.svelte';
  import { downloadBlob } from '$lib/utils/download';
  import { confirmWithAlsoAffected } from '$lib/settings/alsoAffected';
  import { waitForRestart, restartAndWait, openAfterRestart, currentBootId, waitWithoutBootId, type RestartRuntime } from '$lib/settings/restartHops';

  /** What Add a backup from a file takes: a HOPS backup (.zip) or an older database file (.db). */
  const BACKUP_UPLOAD_TYPES = ['.zip', '.db', 'application/zip', 'application/vnd.sqlite3', 'application/x-sqlite3'] as const;

  let backups = $state<BackupInfo[]>([]);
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
      return `HOPS has been making a backup (the one it takes at start-up) since ${when(startupPendingSince)}. If it doesn't finish, see Settings › Logs.`;
    }
    return 'HOPS is making a backup now (the one it takes at start-up)… Reload this page in a moment to see it.';
  }
  // How HOPS runs (container, systemd service), so the ways to restart it by hand name the real service.
  let runtime = $state<RestartRuntime>({});
  // A restore's restart (or Restart HOPS) and the wait for the new start. While it runs, the list's
  // "a restore is waiting" is never shown: it would be read before the restart and be stale (Task 62).
  type RestartState =
    | { phase: 'idle' }
    | { phase: 'restoring' }
    | { phase: 'restarting' }
    | { phase: 'failed'; text: string }
    // A failure above is over: the restore no longer waits (read from HOPS afterwards).
    | { phase: 'over'; text: string };
  let restart = $state<RestartState>({ phase: 'idle' });
  let restartBusy = $derived(restart.phase === 'restoring' || restart.phase === 'restarting');
  // The waiting restore's Restart HOPS panel: not while a restore's own restart is being waited for.
  let waitingShown = $derived(pendingRestore && restart.phase !== 'restoring');
  let attic = $state<AtticUsage | null>(null);
  let atticError = $state('');
  let atticUnknownError = $state('');
  let atticUnknown = $state(0);
  // Copies of a damaged database kept aside before a restore (Task 169): listed, never hidden.
  let damagedCopies = $state<DamagedCopy[]>([]);
  let damagedCopiesError = $state('');
  // "Delete leftover pictures": the preview, shown before anything is deleted.
  let unknownPreview = $state<{ items: UnknownImage[]; warnings: string[] } | null>(null);
  let unknownBusy = $state(false);
  // A warning from the last upload or download (e.g. images it is missing): shown until the next action.
  let actionWarning = $state('');
  let uploading = $state(false);
  // "Clean up now": the preview (exactly what would be deleted, and why) shown before anything is deleted.
  let cleanupPreview = $state<CleanupDeletion[] | null>(null);
  let cleaning = $state(false);
  let loading = $state(true);
  let error = $state('');
  // The last action's failure, shown in the dialog until the next action (a toast alone can be missed).
  let actionError = $state('');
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

  /** Read the list and its state from HOPS. `quiet`: a re-read that keeps the list on screen meanwhile. */
  async function loadBackups(opts: { quiet?: boolean } = {}) {
    if (!opts.quiet) loading = true;
    error = '';
    try {
      const result = await listBackups();
      runtime = result.runtime ?? {};
      backups = result.backups;
      problems = result.problems;
      retention = result.retention ?? null;
      pendingRestore = result.pendingRestore === true;
      startupPending = result.startupPending === true;
      startupPendingSince = result.startupPendingSince ?? '';
      startupPendingLate = result.startupPendingLate === true;
      attic = result.attic ?? null;
      atticError = result.atticError ?? '';
      atticUnknown = result.atticUnknown ?? 0;
      atticUnknownError = result.atticUnknownError ?? '';
      damagedCopies = result.damagedCopies ?? [];
      damagedCopiesError = result.damagedCopiesError ?? '';
      // "HOPS didn't restart…" (or a failed Restart HOPS) is about a waiting restore: once HOPS says
      // none waits, it is no longer true, so it never stays on screen as if it were.
      if (restart.phase === 'failed' && !pendingRestore) {
        restart = {
          phase: 'over',
          text: 'The restore is no longer waiting: HOPS has restarted since, or the restore was cancelled. Anything that went wrong applying it is shown above.'
        };
      }
    } catch (err) {
      error = errorReason(err);
    } finally {
      loading = false;
    }
    // A backup problem may have appeared or cleared: the Settings notices follow.
    void refreshServerNotices();
  }

  async function handleCreate() {
    creating = true;
    actionError = '';
    try {
      const made = await createBackup('manual');
      const madeName = made.path?.split(/[\\/]/).pop();
      if (made.unchecked === true) {
        // Made while HOPS couldn't check its database file (Task 169, S2): said plainly, kept on screen.
        actionWarning = `${madeName ? `Created "${madeName}"` : 'Created the backup'}, but HOPS couldn't check its database first, so this backup may hold the same damage. Click Check database below.`;
        toast.warning(actionWarning);
      } else {
        toast.success(madeName ? `Created "${madeName}"` : 'Created the backup');
      }
    } catch (err) {
      actionError = led("Couldn't create the backup", err);
      toast.error(actionError);
    } finally {
      creating = false;
    }
    await loadBackups();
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

  async function handleRestore(backup: BackupInfo) {
    if (restoreRefused()) return;
    const confirmed = await confirmWithAlsoAffected({
      title: `Restore "${backup.name}"?`,
      message:
        'Every dashboard and setting goes back to how it was in this backup. HOPS takes a safety backup first, then restarts. Everyone is signed out.' +
        // Made while HOPS couldn't check its database (Task 169, T4): said before it is restored.
        (backup.unchecked
          ? " This backup was made while HOPS couldn't check its database, so it may hold the same damage; HOPS checks it before restoring and refuses it if it is damaged."
          : ''),
      confirmText: 'Restore',
      confirmStyle: 'warning',
    });

    if (!confirmed || restoreRefused()) return;

    actionInProgress = backup.name;
    actionType = 'restore';
    actionError = '';
    restart = { phase: 'idle' };
    // This start's boot id, read first: used if the restore's answer doesn't carry one.
    const before = await currentBootId();
    let bootId = '';
    try {
      const result = await restoreBackup(backup.name);
      bootId = result.bootId || before;
    } catch (err) {
      // The server's own sentence, e.g. "Couldn't take a safety backup first, so nothing was restored: …".
      actionError = why(err, "Couldn't restore the backup, so nothing was restored.");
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
    let outcome: { ok: boolean };
    if (bootId) outcome = await waitForRestart(bootId);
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
    await stillWaiting(bootId ? "HOPS didn't restart, so the restore is still waiting." : "HOPS didn't say which start it is, so this page can't tell whether it restarted: the restore may still be waiting.");
  }

  /** The restart didn't come: say so, then read from HOPS whether the restore still waits (never assumed). */
  async function stillWaiting(text: string) {
    restart = { phase: 'failed', text };
    toast.error(text);
    await loadBackups({ quiet: true });
    if (error && restart.phase === 'failed') {
      restart = { phase: 'failed', text: `${text} Couldn't check whether the restore is still waiting: ${error}` };
    }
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
    });
    if (!ok || restartRefused()) return;
    actionError = '';
    restart = { phase: 'restarting' };
    const outcome = await restartAndWait(restartHops);
    if (outcome.ok) {
      openAfterRestart('/settings/backups');
      return;
    }
    restart = { phase: 'failed', text: outcome.text };
    toast.error(outcome.text);
    await loadBackups({ quiet: true });
  }

  async function handleDelete(backup: BackupInfo) {
    const confirmed = await confirm({
      title: `Delete "${backup.name}"?`,
      message: "This backup file is removed from HOPS. This can't be undone.",
      confirmText: 'Delete',
      confirmStyle: 'danger',
    });

    if (!confirmed) return;

    actionInProgress = backup.name;
    actionType = 'delete';
    actionError = '';
    try {
      await deleteBackup(backup.name);
      toast.success(`Deleted "${backup.name}"`);
    } catch (err) {
      actionError = led("Couldn't delete the backup", err);
      toast.error(actionError);
    } finally {
      actionInProgress = null;
      actionType = null;
    }
    await loadBackups();
  }

  /** A damaged copy's row label. */
  const keptLabel = (c: DamagedCopy) => `Damaged copy kept from ${when(c.createdAt)}`;

  /**
   * Download a damaged copy: without its sign-in records and secret keys when the damage allows (the
   * scrub every backup gets); when it doesn't (HOPS answers 409), only after saying plainly what it holds.
   */
  async function handleDownloadDamaged(c: DamagedCopy) {
    const label = keptLabel(c);
    actionError = '';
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
            "The damage stops HOPS from taking HOPS's sign-in records and its secret keys out of this copy, as it does for every backup. " +
            "So this download still holds them: keep it to yourself, and don't send it to anyone.",
          confirmText: 'Download as it is',
          confirmStyle: 'warning',
        });
        if (!ok) return;
        downloadBlob(await downloadDamagedCopy(c.name, true), `${c.name}-as-it-is.zip`);
        return;
      }
      downloadBlob(blob, `${c.name}.zip`);
    } catch (err) {
      actionError = led("Couldn't download the damaged copy", err);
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
      message: "This copy of the damaged database is removed from HOPS's data folder. This can't be undone.",
      confirmText: 'Delete',
      confirmStyle: 'danger',
    });
    if (!confirmed) return;
    actionInProgress = c.name;
    actionType = 'delete';
    actionError = '';
    try {
      await deleteDamagedCopy(c.name);
      toast.success(`Deleted "${label}"`);
    } catch (err) {
      actionError = led("Couldn't delete the damaged copy", err);
      toast.error(actionError);
    } finally {
      actionInProgress = null;
      actionType = null;
    }
    await loadBackups();
  }

  async function handleDiscardPending() {
    actionError = '';
    try {
      await discardPendingRestore();
      toast.success('The restore was cancelled; nothing will be restored.');
    } catch (err) {
      actionError = led("Couldn't cancel the restore", err);
      toast.error(actionError);
    }
    await loadBackups();
  }

  // The download itself is the link (the browser saves the .zip); alongside it, the images the
  // archive can't include are checked and said, so a download never silently lacks images.
  async function handleDownload(backup: BackupInfo) {
    actionError = '';
    actionWarning = '';
    const archive = backupArchiveName(backup.name);
    const missing = new Set<string>();
    const ambiguous = new Set<string>();
    const check = async () => {
      const r = await checkBackupImages(backup.name);
      r.missing.forEach((m) => missing.add(m));
      r.ambiguous.forEach((m) => ambiguous.add(m));
      const parts: string[] = [];
      if (missing.size > 0) {
        parts.push(`${archive} is missing ${missing.size === 1 ? '1 image' : `${missing.size} images`} it uses (they couldn't be found, so they will show as broken after a restore): ${[...missing].join(', ')}.`);
      }
      if (ambiguous.size > 0) {
        parts.push(`HOPS can't tell which version of these images this backup used, so ${archive} leaves them out: ${[...ambiguous].join(', ')}.`);
      }
      actionWarning = parts.join(' ');
    };
    try {
      await check();
      // Checked again once the download has been built: an image deleted meanwhile is said too.
      await new Promise((r) => setTimeout(r, 1500));
      await check();
    } catch (err) {
      actionWarning = led(`Couldn't check which pictures ${archive} includes`, err);
    }
  }

  async function handleUnknownPreview() {
    unknownBusy = true;
    actionError = '';
    try {
      unknownPreview = await previewUnknownCleanup();
    } catch (err) {
      actionError = led("Couldn't work out which leftover pictures can be deleted", err);
    } finally {
      unknownBusy = false;
    }
  }

  async function handleUnknownConfirm() {
    if (!unknownPreview) return;
    unknownBusy = true;
    actionError = '';
    try {
      const deleted = await confirmUnknownCleanup(unknownPreview.items.map((i) => i.id));
      toast.success(deleted.length === 1 ? 'Deleted 1 leftover picture' : `Deleted ${deleted.length} leftover pictures`);
    } catch (err) {
      actionError = led("Clean up didn't finish", err);
      toast.error(actionError);
    } finally {
      unknownPreview = null;
      unknownBusy = false;
    }
    await loadBackups();
  }

  async function handleUpload(files: File[]) {
    const file = files[0];
    if (!file) return;
    uploading = true;
    actionError = '';
    actionWarning = '';
    try {
      const r = await uploadBackup(file);
      // What the add means for Number of backups kept (Task 174), from HOPS's own count after it.
      // Within the number it is a toast; past it (or uncounted) it stays on the page too, as a warning.
      const added = addedBackupMessage(r.name, r.count, when);
      const warnings = [added.warn ? added.text : '', r.warning ? `${r.name}: ${r.warning}.` : ''].filter(Boolean);
      if (!added.warn) toast.success(added.text);
      if (warnings.length > 0) {
        actionWarning = warnings.join(' ');
        toast.warning(actionWarning);
      }
    } catch (err) {
      actionError = led("Couldn't upload the backup", err);
      toast.error(actionError);
    } finally {
      uploading = false;
    }
    await loadBackups();
  }

  async function handleCleanupPreview() {
    cleaning = true;
    actionError = '';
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
    actionError = '';
    try {
      const deleted = await confirmBackupCleanup(cleanupPreview.map((d) => d.name));
      toast.success(deleted.length === 1 ? 'Deleted 1 backup' : `Deleted ${deleted.length} backups`);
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

  function problemText(p: BackupProblem): string {
    const at = when(p.at);
    if (p.kind === 'rotation-failed') return `Old backups couldn't be deleted (${at}): ${p.reason}`;
    if (p.kind === 'restore-failed') return `A restore couldn't be applied when HOPS restarted (${at}): ${p.reason}`;
    if (p.kind === 'restore-images') return `${p.reason} (${at}).`;
    if (p.kind === 'attic-blocked') return `Deleted pictures couldn't be cleaned up, so none were deleted (${at}): ${p.reason}. HOPS tries again after the next backup and once a day; delete or replace the unreadable backup below.`;
    if (p.kind === 'attic-delete-failed') return `Deleted pictures couldn't be cleaned up (${at}): ${p.reason}. HOPS tries again after the next backup and once a day; if this stays, check that HOPS can use its data folder (About HOPS, the ⓘ in the top bar, shows where it is).`;
    if (p.kind === 'attic-large' || p.kind === 'attic-index-rebuilt') return `${p.reason} (${at}).`;
    // What the listing found (Task 162, L1/L2): whole sentences, with what to do; no moment (it is now).
    if (p.kind === 'backups-unreadable' || p.kind === 'no-backups') return p.reason;
    if (p.kind === 'restore-recovered' || p.kind === 'notices-unreadable' || p.kind === 'notices-unsaved' || p.kind === 'restore-journal-left') return `${p.reason} (${at}).`;
    // The database check (Task 169): the same words as the notices.
    if (p.kind === 'database-damaged') return `HOPS's database is damaged (${p.reason}). Restore a recent backup: pick one from before ${at} in the list below and click Restore. Until then HOPS keeps running, makes no new backups and deletes no old ones. What the check found is on Settings › Database.`;
    if (p.kind === 'database-problems') return `HOPS found ${p.reason} in its saved data when it checked its database (${at}). Settings › Database lists them. Nothing was changed, and backups are still made.`;
    if (p.kind === 'database-unchecked') return `HOPS couldn't check its database ${p.trigger === 'backup' ? 'before a backup' : p.trigger === 'button' ? 'with Check database' : p.trigger === 'save' ? 'after a save' : 'when it started'} (${at}): ${p.reason}. So it doesn't know whether it is sound.${p.trigger === 'backup' ? " HOPS made the backup anyway, and marked it in the list below as made while it couldn't check." : ''}${p.fileUnchecked ? '' : ' The database file itself was checked and is sound.'} To check again, click Check database on Settings › Database.`;
    if (p.kind === 'damaged-copy-kept') return `${p.reason} (${at})`;
    // A state now, in the owner's exact words (Task 172 Q3): no moment.
    if (p.kind === 'over-number') return p.reason;
    if (p.kind === 'mark-unwritten') return `${p.reason} (${at}).`;
    // A 3.0/3.1 report carried across the upgrade (Task 172 review #5).
    if (p.kind === 'ceiling-deleted') return `${p.reason} (${at}). That was under the old backup settings, before HOPS kept one number, Number of backups kept.`;
    if (p.kind === 'backup-skipped-busy') return `HOPS didn't make a backup before a save (${at}): ${p.reason}, so the save went ahead without one. The next save makes one.`;
    if (p.kind === 'backup-refused-damaged') {
      const which = p.trigger === 'startup' ? 'The backup HOPS takes when it starts' : p.trigger === 'pre-config-update' ? 'The backup HOPS takes before each save (the change was saved)' : p.trigger === 'manual' ? 'The backup you asked for' : 'A backup';
      return `${which} wasn't made (${at}), because HOPS's database is damaged (${p.reason}). HOPS kept every older backup.`;
    }
    const what =
      p.trigger === 'startup' ? 'its start-up backup' :
      p.trigger === 'pre-config-update' ? 'the safety backup before a save' :
      p.trigger === 'pre-restore' ? 'the safety backup before a restore' :
      p.trigger === 'pre-factory-reset' ? 'the safety backup before a factory reset' :
      'a backup';
    return `HOPS couldn't make ${what} (${at}): ${p.reason}`;
  }

  function formatSize(bytes: number): string {
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  }

  const when = (dateStr: string) => formatDate(dateStr, 'dateTime', $dateStyle);
</script>

<!-- #backups: the whole page (its title row's buttons included), as the tests and links address it. -->
<div id="backups">
<header class="section-header">
  <h2 class="section-title">Backups</h2>
  <div class="section-actions">
    <Button variant="secondary" icon="mdi:broom" loading={cleaning} disabled={loading} onclick={handleCleanupPreview}>Clean up now</Button>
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
<!-- The page's one explanation: what a backup holds, when HOPS makes one, and what to do with one. -->
<p class="lede">
  A backup holds your dashboards, settings, a scrambled copy of the password, and Discovery scans and detectors. It never
  holds a sign-in. It isn't encrypted: keep a downloaded backup somewhere private.
  HOPS backs up automatically: when it starts, before every save, before a restore or a factory reset, and before an
  upgrade. You can also create one yourself. HOPS never backs up a damaged database. Restoring takes a safety backup
  first, then restarts HOPS to apply it.
  Download gives a file that also holds the icons and backgrounds the backup uses: keep it somewhere other than the
  HOPS computer.
</p>

<div class="backup-content">
    <!-- The hint for Add a backup from a file (Task 174): first under the title row and its intro, before
         anything else; it only adds, and nothing is restored until Restore. -->
    <p class="hint add-hint" id="backup-add-hint" data-testid="backup-add-hint">It's added to the list below; nothing is restored until you click Restore on it.</p>
    <!-- Warnings: app.css .status-banner (boxed, warning), the theme's colours. -->
    {#each problems as p (p.kind + p.at)}
      {#if p.kind === 'database-damaged' || p.kind === 'backup-refused-damaged'}
        <!-- A damaged database is a failure, not a warning: the shared .alert-error. -->
        <div class="alert-error action-error" role="alert" data-problem-kind={p.kind}>{problemText(p)}</div>
      {:else}
        <div class="problem status-banner boxed" role="alert" data-problem-kind={p.kind}>
          <Icon icon="mdi:alert-outline" width="18" />
          <span>{problemText(p)}</span>
        </div>
      {/if}
    {/each}

    {#if restart.phase === 'restoring'}
      <p class="restart-status status-banner boxed tone-info" role="status" data-testid="restore-status">
        <Icon icon="mdi:information-outline" width="18" />
        <span>Restoring… HOPS is restarting to apply the backup. Everyone is signed out: this page asks you to sign in again once HOPS is back.</span>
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
      </RestartPanel>
    {/if}

    {#if actionError}
      <div class="alert-error action-error" role="alert">{actionError}</div>
    {/if}

    {#if actionWarning}
      <div class="problem action-warning status-banner boxed" role="alert">
        <Icon icon="mdi:alert-outline" width="18" />
        <span>{actionWarning}</span>
      </div>
    {/if}

    <!-- The database check has its own page (Task 172): one line here points to it. -->
    <p class="retention" data-testid="backup-database-line">
      HOPS checks its database before each backup. See <a class="settings-link" href="/settings/database">Settings › Database</a>.
    </p>

    {#if retention}
      <p class="retention" data-testid="backup-retention">
        {retentionSentence(retention, when)}
        <a class="settings-link" href="/settings/global#backups">Change in {globalSettingsPath('backups')}</a>.
      </p>
    {/if}

    {#if atticError}
      <div data-testid="backup-attic">
        <LoadError what="the deleted pictures kept for older backups" error={atticError} whole retryLabel="Retry the deleted pictures" onretry={() => loadBackups({ quiet: true })} />
      </div>
    {:else if attic}
      <p class="retention" data-testid="backup-attic">
        {#if attic.files === 0}
          A download holds the icons and backgrounds its backup uses.
        {:else}
          A download holds the icons and backgrounds its backup uses. HOPS also keeps
          {attic.files === 1 ? '1 picture' : `${attic.files} pictures`} you deleted ({formatSize(attic.bytes)}), because older
          backups still use {attic.files === 1 ? 'it' : 'them'}; {attic.files === 1 ? 'it goes' : 'they go'} once no backup does.
        {/if}
      </p>
    {/if}

    {#if atticUnknownError}
      <div data-testid="backup-attic-unknown-error">
        <LoadError what="the leftover pictures" error={atticUnknownError} whole retryLabel="Retry the leftover pictures" onretry={() => loadBackups({ quiet: true })} />
      </div>
    {/if}
    {#if atticUnknown > 0 && !unknownPreview}
      <div class="retention unknown-row">
        <span>
          {atticUnknown === 1 ? '1 leftover picture' : `${atticUnknown} leftover pictures`}: pictures in HOPS's folder that no dashboard or backup uses.
          HOPS keeps them until you delete them.
        </span>
        <Button variant="secondary" loading={unknownBusy} onclick={handleUnknownPreview}>Delete leftover pictures</Button>
      </div>
    {/if}

    {#if unknownPreview}
      <div class="cleanup-preview" role="region" aria-label="Leftover pictures preview">
        {#if unknownPreview.items.length === 0}
          <PanelClose onclick={() => (unknownPreview = null)} />
          <p>Nothing to delete: no leftover pictures.</p>
        {:else}
          <p><strong>These {unknownPreview.items.length} leftover picture{unknownPreview.items.length === 1 ? '' : 's'} would be deleted for good:</strong></p>
          <ul>
            {#each unknownPreview.items as it (it.id)}
              <li>{it.kind === 'icons' ? 'An icon' : 'A background'}, {formatSize(it.size)}, deleted {when(it.modifiedAt)}</li>
            {/each}
          </ul>
          {#if unknownPreview.warnings.length > 0}
            <p class="why">HOPS kept them because:</p>
            <ul>
              {#each unknownPreview.warnings as w (w)}
                <li class="why">{w}</li>
              {/each}
            </ul>
          {/if}
          <div class="preview-actions">
            <ActionButton action="cancel" onclick={() => (unknownPreview = null)} disabled={unknownBusy} />
            <ActionButton action="delete" label={`Delete ${unknownPreview.items.length === 1 ? 'it' : `these ${unknownPreview.items.length}`}`}
              onclick={handleUnknownConfirm} disabled={unknownBusy} />
          </div>
        {/if}
      </div>
    {/if}

    {#if cleanupPreview}
      <div class="cleanup-preview" role="region" aria-label="Clean up preview">
        {#if cleanupPreview.length === 0}
          <PanelClose onclick={() => (cleanupPreview = null)} />
          <p>Nothing to delete: every backup is within the number HOPS keeps.</p>
        {:else}
          <p><strong>These {cleanupPreview.length} backups would be deleted:</strong></p>
          <ul>
            {#each cleanupPreview as d (d.name)}
              <li><span class="backup-name">{d.name}</span> <span class="why">— {d.reason}</span></li>
            {/each}
          </ul>
          <div class="preview-actions">
            <ActionButton action="cancel" onclick={() => (cleanupPreview = null)} disabled={cleaning} />
            <ActionButton action="delete" label={`Delete ${cleanupPreview.length === 1 ? 'it' : `these ${cleanupPreview.length}`}`}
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
      <!-- THE backup row, for a damaged database kept aside before a restore: Download and Delete. -->
      <div class="backup-list" data-testid="damaged-copies">
        {#each damagedCopies as c (c.name)}
          {@const busy = actionInProgress === c.name}
          {@const label = keptLabel(c)}
          <div class="backup-item" class:busy data-damaged-copy={c.name}>
            <div class="backup-info">
              <span class="backup-name" title={c.name}>{label}</span>
              <span class="backup-meta">
                {formatSize(c.size)} &middot; <span class="kept">kept until you delete it; not a backup HOPS can restore</span>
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
      <EmptyState icon="mdi:database-off-outline" text="No backups yet. HOPS takes one when it starts and before every save; use the buttons above to create one, or to add one from a file, now." />
    {:else}
      <div class="backup-list">
        {#each backups as backup (backup.name)}
          {@const busy = actionInProgress === backup.name}
          <div class="backup-item" class:busy data-backup-name={backup.name}>
            <div class="backup-info">
              <span class="backup-name" title={backup.name}>{backup.name}</span>
              <span class="backup-meta">
                {formatSize(backup.size)} &middot; {when(backup.createdAt)}
                {#if backup.protected}&middot; <span class="kept">kept until you delete it</span>{/if}
                {#if backup.unchecked}&middot; <span class="unchecked-note" data-testid="backup-unchecked">made while HOPS couldn't check its database, so it may hold the same damage</span>{/if}
              </span>
            </div>
            <div class="backup-actions">
              <a
                class="btn btn-secondary btn-icon"
                title="Download"
                aria-label={`Download ${backup.name}`}
                href={backupDownloadUrl(backup.name)}
                download={backupArchiveName(backup.name)}
                onclick={() => void handleDownload(backup)}
              >
                <Icon icon="mdi:download" width="18" />
              </a>
              <ActionButton
                action="restore"
                iconOnly
                ariaLabel={`Restore ${backup.name}`}
                busy={busy && actionType === 'restore'}
                disabled={!!actionInProgress}
                onclick={() => handleRestore(backup)}
              />
              <ActionButton
                action="delete"
                iconOnly
                ariaLabel={`Delete ${backup.name}`}
                busy={busy && actionType === 'delete'}
                disabled={!!actionInProgress}
                onclick={() => handleDelete(backup)}
              />
            </div>
          </div>
        {/each}
      </div>
    {/if}
</div>
</div>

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

  .alert-error {
    overflow-wrap: anywhere;
  }

  .retention {
    margin: 0;
    font-size: var(--font-tiny);
    color: var(--text-secondary);
    line-height: 1.4;
  }

  /* The page's one hint (app.css .hint): only its margin is set here, as for the lines under it. */
  .add-hint {
    margin: 0;
  }

  .retention a {
    margin-left: 0.25rem;
  }

  .cleanup-preview {
    padding: 0.75rem 1rem;
    border: 1px solid var(--border);
    border-radius: 0.5rem;
    background: var(--bg-tertiary);
    font-size: var(--font-tiny);
  }

  .cleanup-preview p {
    margin: 0 0 0.5rem;
  }

  .cleanup-preview ul {
    margin: 0 0 0.75rem;
    padding-left: 1.1rem;
    max-height: 12rem;
    overflow-y: auto;
    word-break: break-word;
  }

  .cleanup-preview .why {
    color: var(--text-secondary);
  }

  .preview-actions {
    display: flex;
    justify-content: flex-end;
    gap: 0.5rem;
  }

  .kept {
    font-style: italic;
  }

  .unchecked-note {
    color: var(--color-warning-text);
  }

  .backup-list {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    max-height: 400px;
    overflow-y: auto;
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

  .backup-meta {
    font-size: var(--font-tiny);
    color: var(--text-secondary);
  }

  .backup-actions {
    display: flex;
    gap: 0.375rem;
    flex-shrink: 0;
    margin-left: 0.75rem;
  }

</style>
