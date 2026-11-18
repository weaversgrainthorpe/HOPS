<script lang="ts">
  import { retentionSentence } from '$lib/utils/backupRetention';
  import { globalSettingsPath } from '$lib/settings/globalGroups';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import LoadError from '$lib/components/shared/LoadError.svelte';
  import Icon from '@iconify/svelte';
  import {
    EditLeaseError, listBackups, createBackup, restoreBackup, deleteBackup, uploadBackup, previewBackupCleanup, confirmBackupCleanup,
    backupDownloadUrl, backupArchiveName, checkBackupImages, discardPendingRestore, restartHops,
    previewUnknownCleanup, confirmUnknownCleanup, type UnknownImage,
    type AtticUsage, type BackupInfo, type BackupProblem, type BackupRetention, type CleanupDeletion
  } from '$lib/utils/api';
  import { refreshServerNotices } from '$lib/stores/config';
  import { confirm } from '$lib/stores/confirmModal';
  import { toast } from '$lib/stores/toast';
  import { anyBeingEditedRefusal } from '$lib/stores/editSession';
  import { onMount } from 'svelte';
  import Button from '$lib/components/shared/Button.svelte';
  import OtherRestartWays from '$lib/components/shared/OtherRestartWays.svelte';
  import { waitForRestart, restartAndWait, openAfterRestart, currentBootId, waitWithoutBootId, type RestartRuntime } from '$lib/settings/restartHops';

  let backups = $state<BackupInfo[]>([]);
  let problems = $state<BackupProblem[]>([]);
  let retention = $state<BackupRetention | null>(null);
  let pendingRestore = $state(false);
  // How HOPS runs (container, systemd service), so the ways to restart it by hand name the real service.
  let runtime = $state<RestartRuntime>({});
  // A restore's restart (or Restart HOPS now) and the wait for the new start. While it runs, the list's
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
  let attic = $state<AtticUsage | null>(null);
  let atticError = $state('');
  let atticUnknownError = $state('');
  let atticUnknown = $state(0);
  // "Delete leftover pictures": the preview, shown before anything is deleted.
  let unknownPreview = $state<{ items: UnknownImage[]; warnings: string[] } | null>(null);
  let unknownBusy = $state(false);
  // A warning from the last upload or download (e.g. images it is missing): shown until the next action.
  let actionWarning = $state('');
  let uploading = $state(false);
  let fileInput = $state<HTMLInputElement | null>(null);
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
    const msg = why(err, 'HOPS gave no reason. Reload the page and try again.');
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
      attic = result.attic ?? null;
      atticError = result.atticError ?? '';
      atticUnknown = result.atticUnknown ?? 0;
      atticUnknownError = result.atticUnknownError ?? '';
      // "HOPS didn't restart…" (or a failed Restart HOPS now) is about a waiting restore: once HOPS says
      // none waits, it is no longer true, so it never stays on screen as if it were.
      if (restart.phase === 'failed' && !pendingRestore) {
        restart = {
          phase: 'over',
          text: 'The restore is no longer waiting: HOPS has restarted since, or the restore was cancelled. Anything that went wrong applying it is shown above.'
        };
      }
    } catch (err) {
      error = why(err, 'HOPS gave no reason');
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
      toast.success(madeName ? `Created "${madeName}"` : 'Created the backup');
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
    const confirmed = await confirm({
      title: `Restore "${backup.name}"?`,
      message: `A safety backup of the current data is taken first; if that fails, nothing is restored. HOPS then restarts to apply the restore: changes made in the next few seconds won't be included. A backup never holds a sign-in, so everyone is signed out and signs in again afterwards.`,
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

  /** Restart HOPS now applies the waiting restore: refused (before and after the question) while any dashboard is being edited. */
  function restartRefused(): boolean {
    const refusal = anyBeingEditedRefusal('Not restarted', 'restart HOPS');
    if (refusal) {
      actionError = refusal;
      toast.error(refusal);
    }
    return !!refusal;
  }

  /** "Restart HOPS now" on a restore that is still waiting: the Restart HOPS flow of Settings › Global settings. */
  async function handleRestartNow() {
    if (restartRefused()) return;
    const ok = await confirm({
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

  async function handleUpload(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const file = input.files?.[0];
    input.value = '';
    if (!file) return;
    uploading = true;
    actionError = '';
    actionWarning = '';
    try {
      const r = await uploadBackup(file);
      toast.success(`Uploaded as ${r.name}. Restore it from the list when you want to.`);
      if (r.warning) {
        actionWarning = `${r.name}: ${r.warning}.`;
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
    const when = formatDate(p.at);
    if (p.kind === 'rotation-failed') return `Old backups couldn't be deleted (${when}): ${p.reason}`;
    if (p.kind === 'ceiling-deleted') return `${p.reason} (${when}).`;
    if (p.kind === 'restore-failed') return `A restore couldn't be applied when HOPS restarted (${when}): ${p.reason}`;
    if (p.kind === 'restore-images') return `${p.reason} (${when}).`;
    if (p.kind === 'attic-blocked') return `Deleted pictures couldn't be cleaned up, so none were deleted (${when}): ${p.reason}. HOPS tries again after the next backup and once a day; delete or replace the unreadable backup below.`;
    if (p.kind === 'attic-delete-failed') return `Deleted pictures couldn't be cleaned up (${when}): ${p.reason}. HOPS tries again after the next backup and once a day; if this stays, check that HOPS can use its data folder (About HOPS, the i in the top bar, shows where it is).`;
    if (p.kind === 'attic-large' || p.kind === 'attic-index-rebuilt') return `${p.reason} (${when}).`;
    if (p.kind === 'restore-recovered' || p.kind === 'notices-unreadable' || p.kind === 'notices-unsaved' || p.kind === 'restore-journal-left') return `${p.reason} (${when}).`;
    const what =
      p.trigger === 'startup' ? 'The backup when HOPS started' :
      p.trigger === 'pre-config-update' ? 'The safety backup before a save' :
      p.trigger === 'pre-restore' ? 'The safety backup before a restore' :
      p.trigger === 'pre-factory-reset' ? 'The safety backup before a factory reset' :
      'A backup';
    return `${what} failed (${when}): ${p.reason}`;
  }

  function formatSize(bytes: number): string {
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  }

  function formatDate(dateStr: string): string {
    try {
      return new Date(dateStr).toLocaleString();
    } catch {
      return dateStr;
    }
  }
</script>

<div class="backup-content" id="backups">
    <!-- What a backup is and when HOPS makes one is the Backups page's lede, said once. -->
    {#each problems as p (p.kind + p.at)}
      <div class="problem" role="alert">
        <Icon icon="mdi:alert-outline" width="18" />
        <span>{problemText(p)}</span>
      </div>
    {/each}

    {#if restart.phase === 'restoring'}
      <p class="restart-status" role="status" data-testid="restore-status">
        <Icon icon="mdi:loading" width="18" class="spin" />
        <span>Restoring… HOPS is restarting to apply the backup. Everyone is signed out: this page asks you to sign in again once HOPS is back.</span>
      </p>
    {:else if restart.phase === 'restarting'}
      <p class="restart-status" role="status" data-testid="restore-status">
        <Icon icon="mdi:loading" width="18" class="spin" />
        <span>Restarting HOPS… waiting for it to answer again.</span>
      </p>
    {:else if restart.phase === 'failed'}
      <div class="error-message action-error" role="alert" data-testid="restore-status">
        <Icon icon="mdi:alert-circle" width="18" />
        <span>{restart.text}</span>
      </div>
    {:else if restart.phase === 'over'}
      <p class="restart-status" role="status" data-testid="restore-status">
        <Icon icon="mdi:information-outline" width="18" />
        <span>{restart.text}</span>
      </p>
    {/if}

    {#if pendingRestore && !restartBusy}
      <div class="problem pending" role="alert" data-testid="restore-waiting">
        <Icon icon="mdi:alert-outline" width="18" />
        <div class="pending-text">
          <span>A restore is waiting for HOPS to restart. Restart HOPS now to finish it, or cancel it.</span>
          <OtherRestartWays {runtime} />
        </div>
        <div class="pending-actions">
          <Button variant="warning" icon="mdi:restart" onclick={handleRestartNow}>Restart HOPS now</Button>
          <ActionButton action="discard" label="Cancel the restore" onclick={handleDiscardPending} />
        </div>
      </div>
    {/if}

    {#if actionError}
      <div class="error-message action-error" role="alert">
        <Icon icon="mdi:alert-circle" width="18" />
        <span>{actionError}</span>
      </div>
    {/if}

    {#if actionWarning}
      <div class="problem action-warning" role="alert">
        <Icon icon="mdi:alert-outline" width="18" />
        <span>{actionWarning}</span>
      </div>
    {/if}

    {#if retention}
      <p class="retention" data-testid="backup-retention">
        {retentionSentence(retention)}
        <a href="/settings/global#backups">Change in {globalSettingsPath('backups')}</a>
      </p>
    {/if}

    {#if atticError}
      <p class="retention attic-error" role="alert" data-testid="backup-attic">{atticError}</p>
    {:else if attic}
      <p class="retention" data-testid="backup-attic">
        {#if attic.files === 0}
          Downloads include the images each backup uses. No deleted images are being kept for older backups.
        {:else}
          Downloads include the images each backup uses. Deleted images kept for older backups:
          {attic.files === 1 ? '1 file' : `${attic.files} files`}, {formatSize(attic.bytes)}. They go once no backup uses them.
        {/if}
      </p>
    {/if}

    {#if atticUnknownError}
      <p class="retention attic-error" role="alert" data-testid="backup-attic-unknown-error">{atticUnknownError}</p>
    {/if}
    {#if atticUnknown > 0 && !unknownPreview}
      <div class="retention unknown-row">
        <span>
          {atticUnknown === 1 ? '1 leftover picture' : `${atticUnknown} leftover pictures`}: pictures in HOPS's folder that no dashboard or backup uses.
          HOPS keeps them until you delete them.
        </span>
        <button class="btn-secondary" onclick={handleUnknownPreview} disabled={unknownBusy}>Delete leftover pictures</button>
      </div>
    {/if}

    {#if unknownPreview}
      <div class="cleanup-preview" role="region" aria-label="Leftover pictures preview">
        {#if unknownPreview.items.length === 0}
          <p>Nothing to delete: no leftover pictures.</p>
          <div class="preview-actions">
            <ActionButton action="close" onclick={() => (unknownPreview = null)} />
          </div>
        {:else}
          <p><strong>These {unknownPreview.items.length} leftover picture{unknownPreview.items.length === 1 ? '' : 's'} would be deleted for good:</strong></p>
          <ul>
            {#each unknownPreview.items as it (it.id)}
              <li>{it.kind === 'icons' ? 'An icon' : 'A background'}, {formatSize(it.size)}, deleted {formatDate(it.modifiedAt)}</li>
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
          <p>Nothing to delete: every backup is within the number HOPS keeps.</p>
          <div class="preview-actions">
            <ActionButton action="close" onclick={() => (cleanupPreview = null)} />
          </div>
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

    <div class="actions-bar">
      <input
        type="file"
        accept=".zip,.db,application/zip,application/vnd.sqlite3,application/x-sqlite3"
        class="visually-hidden-input"
        aria-label="Backup file to upload"
        bind:this={fileInput}
        onchange={handleUpload}
      />
      <button class="btn-secondary" onclick={handleCleanupPreview} disabled={cleaning || loading}>
        <Icon icon="mdi:broom" width="18" />
        Clean up now
      </button>
      <button class="btn-secondary" onclick={() => fileInput?.click()} disabled={uploading || loading}>
        {#if uploading}
          <Icon icon="mdi:loading" width="18" class="spin" />
          Uploading…
        {:else}
          <Icon icon="mdi:upload" width="18" />
          Upload a backup
        {/if}
      </button>
      <ActionButton action="create" label="Create backup" busy={creating} disabled={loading} onclick={handleCreate} />
    </div>

    {#if loading}
      <p class="muted">Loading…</p>
    {:else if error}
      <LoadError what="the backups" {error} onretry={loadBackups} />
    {:else if backups.length === 0}
      <div class="empty-state">
        <Icon icon="mdi:database-off-outline" />
        <p>No backups yet. HOPS takes one when it starts and before every save; use the buttons above to make or upload one now.</p>
      </div>
    {:else}
      <div class="backup-list">
        {#each backups as backup (backup.name)}
          {@const busy = actionInProgress === backup.name}
          <div class="backup-item" class:busy data-backup-name={backup.name}>
            <div class="backup-info">
              <span class="backup-name" title={backup.name}>{backup.name}</span>
              <span class="backup-meta">
                {formatSize(backup.size)} &middot; {formatDate(backup.createdAt)}
                {#if backup.protected}&middot; <span class="kept">kept until you delete it</span>{/if}
              </span>
            </div>
            <div class="backup-actions">
              <a
                class="btn-secondary btn-icon"
                title="Download"
                aria-label={`Download ${backup.name}`}
                href={backupDownloadUrl(backup.name)}
                download={backupArchiveName(backup.name)}
                onclick={() => void handleDownload(backup)}
              >
                <Icon icon="mdi:download" width="18" />
              </a>
              <button
                class="btn-secondary btn-icon"
                title="Restore"
                aria-label={`Restore ${backup.name}`}
                onclick={() => handleRestore(backup)}
                disabled={!!actionInProgress}
                aria-busy={(busy && actionType === 'restore') || undefined}
              >
                {#if busy && actionType === 'restore'}
                  <Icon icon="mdi:loading" width="18" class="spin" />
                {:else}
                  <Icon icon="mdi:restore" width="18" />
                {/if}
              </button>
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

  .attic-error {
    color: var(--color-error-text);
  }

  .problem {
    display: flex;
    align-items: flex-start;
    gap: 0.6rem;
    padding: 0.75rem 1rem;
    /* The theme's warning colours (app.css .alert-warning), never fixed ones (consistency T1). */
    background: color-mix(in srgb, var(--color-warning) 15%, var(--bg-secondary));
    color: var(--text-primary);
    border: 1px solid var(--color-warning);
    border-radius: var(--radius-md);
    font-size: 0.8125rem;
    line-height: 1.4;
    word-break: break-word;
  }

  .problem :global(svg),
  .action-error :global(svg) {
    flex-shrink: 0;
    margin-top: 1px;
  }

  .problem.pending {
    align-items: center;
    flex-wrap: wrap;
  }

  .problem.pending .pending-text {
    flex: 1;
    min-width: 12rem;
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
  }

  .pending-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
  }

  .restart-status {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    margin: 0;
    color: var(--text-primary);
  }

  .action-error {
    align-items: flex-start;
    word-break: break-word;
  }

  .actions-bar {
    display: flex;
    justify-content: flex-end;
    flex-wrap: wrap;
    gap: 0.5rem;
  }

  .visually-hidden-input {
    position: absolute;
    width: 1px;
    height: 1px;
    opacity: 0;
    pointer-events: none;
  }

  .retention {
    margin: 0;
    font-size: 0.8125rem;
    color: var(--text-secondary);
    line-height: 1.4;
  }

  .retention a {
    color: var(--accent-text);
    margin-left: 0.25rem;
  }

  .cleanup-preview {
    padding: 0.75rem 1rem;
    border: 1px solid var(--border);
    border-radius: 0.5rem;
    background: var(--bg-tertiary);
    font-size: 0.8125rem;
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

  /* .btn-primary styles are defined globally in app.css */

  .error-message {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0.75rem;
    background: color-mix(in srgb, var(--color-error) 15%, transparent);
    color: var(--color-error-text);
    border-radius: 0.375rem;
    font-size: 0.875rem;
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
    font-size: 0.875rem;
    font-weight: 500;
    color: var(--text-primary);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .backup-meta {
    font-size: 0.75rem;
    color: var(--text-secondary);
  }

  .backup-actions {
    display: flex;
    gap: 0.375rem;
    flex-shrink: 0;
    margin-left: 0.75rem;
  }

  :global(.spin) {
    animation: spin 1s linear infinite;
  }

  @keyframes spin {
    from { transform: rotate(0deg); }
    to { transform: rotate(360deg); }
  }
</style>
