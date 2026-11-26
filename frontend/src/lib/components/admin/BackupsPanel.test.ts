import { sizeText } from '$lib/backgrounds/backgroundManage';
import { describe, it, expect, vi, beforeEach } from 'vitest';

vi.mock('$lib/utils/api', async (orig) => ({
  ...(await orig<typeof import('$lib/utils/api')>()),
  EditLeaseError: class EditLeaseError extends Error {},
  listBackups: vi.fn(),
  createBackup: vi.fn(),
  restoreBackup: vi.fn(),
  deleteBackup: vi.fn(),
  uploadBackup: vi.fn(),
  previewBackupCleanup: vi.fn(),
  confirmBackupCleanup: vi.fn(),
  discardPendingRestore: vi.fn(async () => {}),
  backupDownloadUrl: (n: string) => `/api/backups/${encodeURIComponent(n)}`,
  backupArchiveName: (n: string) => n.replace(/\.db$/, '.zip'),
  checkBackupImages: vi.fn(async () => ({ included: [], missing: [], ambiguous: [] })),
  previewUnknownCleanup: vi.fn(),
  confirmUnknownCleanup: vi.fn(),
  restartHops: vi.fn(async () => ({ restarting: true, bootId: 'b2', message: '' })),
  getAlsoAffected: vi.fn(async () => ({ otherSignIns: [], editing: [] })),
  // Check database is on Settings › Database (Task 172): the Backups page never asks for it.
  getDatabaseCheck: vi.fn(async () => ({ running: false, last: null })),
  startDatabaseCheck: vi.fn(),
  downloadDamagedCopy: vi.fn(async () => new Blob(['zip'])),
  deleteDamagedCopy: vi.fn(async () => {})
}));
vi.mock('$lib/utils/download', async (orig) => ({ ...(await orig<typeof import('$lib/utils/download')>()), downloadBlob: vi.fn() }));
// The Restart HOPS flow (restartHops.ts) is shared with Settings › Global settings: the waits are
// stubbed here, otherList (the wording) is the real one.
vi.mock('$lib/settings/restartHops', async (orig) => ({
  ...(await orig<typeof import('$lib/settings/restartHops')>()),
  waitForRestart: vi.fn(async () => ({ ok: true })),
  restartAndWait: vi.fn(async () => ({ ok: true })),
  openAfterRestart: vi.fn(),
  currentBootId: vi.fn(async () => 'b0'),
  waitWithoutBootId: vi.fn(async () => {})
}));
vi.mock('$lib/stores/confirmModal', async () => {
  const { writable } = await import('svelte/store');
  return { confirm: vi.fn(async () => true), confirmModalState: writable({ isOpen: false, options: null, resolve: null }) };
});
vi.mock('$lib/stores/config', async (orig) => ({ ...(await orig<typeof import('$lib/stores/config')>()), refreshServerNotices: vi.fn(async () => {}) }));
vi.mock('$lib/stores/editSession', async (orig) => ({ ...(await orig<typeof import('$lib/stores/editSession')>()), anyBeingEditedRefusal: vi.fn(() => '') }));
import { render, screen, fireEvent } from '@testing-library/svelte';
import { waitForRestart, restartAndWait, openAfterRestart, waitWithoutBootId, currentBootId, NOT_ANSWERED_TEXT } from '$lib/settings/restartHops';
import BackupsPanel from './BackupsPanel.svelte';
import { getAlsoAffected, restartHops, listBackups, restoreBackup, uploadBackup, previewBackupCleanup, confirmBackupCleanup, discardPendingRestore, checkBackupImages, previewUnknownCleanup, confirmUnknownCleanup } from '$lib/utils/api';
import { confirm } from '$lib/stores/confirmModal';
import { toast } from '$lib/stores/toast';
import { anyBeingEditedRefusal } from '$lib/stores/editSession';
import { downloadDamagedCopy, withHttpStatus } from '$lib/utils/api';
import { downloadBlob } from '$lib/utils/download';

const backup = { name: 'hops-backup-2026-10-25_10-00-00_manual.db', path: '/x', size: 2048, createdAt: '2026-10-25T10:00:00Z' };

describe('BackupsPanel', () => {
  beforeEach(() => {
    vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [] });
  });

  it('shows the server\'s reason in the dialog when a restore is refused', async () => {
    vi.mocked(restoreBackup).mockRejectedValue(new Error("Couldn't take a safety backup first, so nothing was restored: disk full"));
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: `Restore ${backup.name}` }));
    const alert = await screen.findByText("Couldn't take a safety backup first, so nothing was restored: disk full", { selector: '.alert-error' });
    expect(alert.closest('[role="alert"]')).toBeTruthy();
  });

  it('a dashboard being edited (open edit session or parked draft): Restore is refused with the reason, nothing sent (audit #4)', async () => {
    vi.mocked(restoreBackup).mockClear();
    const why = 'Not restored: "Home" has unsaved changes in this browser. Open it, click Save or Discard in the bottom toolbar, then restore the backup.';
    vi.mocked(anyBeingEditedRefusal).mockReturnValue(why);
    try {
      render(BackupsPanel);
      await fireEvent.click(await screen.findByRole('button', { name: `Restore ${backup.name}` }));
      const alert = await screen.findByText(why, { selector: '.alert-error' });
      expect(alert.closest('[role="alert"]')).toBeTruthy();
      expect(restoreBackup).not.toHaveBeenCalled();
      expect(anyBeingEditedRefusal).toHaveBeenCalledWith('Not restored', 'restore the backup');
    } finally {
      vi.mocked(anyBeingEditedRefusal).mockReturnValue('');
    }
  });

  it('the Restore question opens at once with its "Also affected" line being checked (owner: "Also affected")', async () => {
    vi.mocked(restoreBackup).mockRejectedValueOnce(new Error('stop here'));
    // The server never answers: the question still opens at once (the line is filled in later, alsoAffected.test.ts).
    vi.mocked(getAlsoAffected).mockImplementationOnce(() => new Promise(() => {}));
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: `Restore ${backup.name}` }));
    await vi.waitFor(() => expect(confirm).toHaveBeenCalled());
    expect(vi.mocked(confirm).mock.calls.at(-1)![0].notes).toEqual(['Checking who else is affected…']);
    expect(getAlsoAffected).toHaveBeenCalled();
  });

  it('shows a backup problem from the list as an alert', async () => {
    vi.mocked(listBackups).mockResolvedValue({
      backups: [backup],
      problems: [{ kind: 'backup-failed', trigger: 'startup', at: '2026-10-25T09:00:00Z', reason: 'permission denied' }]
    });
    render(BackupsPanel);
    expect(await screen.findByText(/HOPS couldn't make its start-up backup .*permission denied/)).toBeTruthy();
  });

  it("Task 162 L1/L2: the listing's own problems show as the server words them, as alerts", async () => {
    const none = "There are no backups, though HOPS takes one every time it starts and before every save. If you didn't delete them all, check that its backups folder is still in its data folder.";
    const unread = "1 backup file couldn't be read, so it isn't listed: hops-backup-x.db.";
    vi.mocked(listBackups).mockResolvedValue({
      backups: [],
      problems: [
        { kind: 'no-backups', at: '2026-10-25T09:00:00Z', reason: none },
        { kind: 'backups-unreadable', at: '2026-10-25T09:00:00Z', reason: unread }
      ]
    });
    render(BackupsPanel);
    expect((await screen.findByText(none)).closest('[role="alert"]')).toBeTruthy();
    expect(screen.getByText(unread).closest('[role="alert"]')).toBeTruthy();
  });

  it('Task 162 Q2: while the start-up backup is being made, says so, never "No backups yet"', async () => {
    vi.mocked(listBackups).mockResolvedValue({ backups: [], problems: [], startupPending: true, startupPendingSince: new Date().toISOString() });
    render(BackupsPanel);
    expect(await screen.findByText('HOPS is making a backup now (the one it takes at start-up)… Reload this page in a moment to see it.')).toBeTruthy();
    expect(screen.queryByText(/No backups yet/)).toBeNull();
    expect(screen.queryByText(/There are no backups/)).toBeNull();
  });

  it('Task 162 follow-up: a start-up backup still running after a few minutes says since when, and where to look', async () => {
    const since = new Date(Date.now() - 10 * 60 * 1000).toISOString();
    vi.mocked(listBackups).mockResolvedValue({ backups: [], problems: [], startupPending: true, startupPendingSince: since, startupPendingLate: true });
    render(BackupsPanel);
    const text = await screen.findByText(/^HOPS has been making a backup \(the one it takes at start-up\) since .+\. If it doesn't finish, see Settings › Logs\.$/);
    expect(text).toBeTruthy();
  });

  it("Task 170: whether it is late is HOPS's to say, never this browser's clock against HOPS's", async () => {
    // This browser's clock is an hour ahead of HOPS's: the start looks an hour old here, but HOPS says it isn't late.
    const since = new Date(Date.now() - 60 * 60 * 1000).toISOString();
    vi.mocked(listBackups).mockResolvedValue({ backups: [], problems: [], startupPending: true, startupPendingSince: since });
    render(BackupsPanel);
    expect(await screen.findByText('HOPS is making a backup now (the one it takes at start-up)… Reload this page in a moment to see it.')).toBeTruthy();
  });

  it('says how many backups are kept, with a link to the setting, and labels protected ones', async () => {
    vi.mocked(listBackups).mockResolvedValue({
      backups: [backup, { ...backup, name: 'hops-backup-2026-10-25_09-00-00_startup.db', protected: false }].map((b, i) => (i === 0 ? { ...b, protected: true } : b)),
      problems: [],
      retention: { count: 7 }
    });
    render(BackupsPanel);
    const line = await screen.findByTestId('backup-retention');
    // The one retention sentence (backupRetention.ts), from the one number (Task 172).
    expect(line).toHaveTextContent('HOPS keeps your newest 7 backups (all kinds together). When a new one is made, the oldest goes, but never one marked "kept until you delete it".');
    expect(screen.getByRole('link', { name: 'Change in Settings › Global settings › Backups' })).toHaveAttribute('href', '/settings/global#backups');
    expect(screen.getAllByText('kept until you delete it')).toHaveLength(1);
    expect(screen.getByRole('link', { name: `Download ${backup.name}` })).toHaveAttribute('href', `/api/backups/${backup.name}`);
  });

  it('Clean up now previews what would be deleted and why, and deletes only after confirming', async () => {
    vi.mocked(previewBackupCleanup).mockResolvedValue([
      { name: 'hops-backup-2026-01-01_00-00-00_startup.db', createdAt: '', size: 1, reason: 'not among the newest 10' }
    ]);
    vi.mocked(confirmBackupCleanup).mockResolvedValue(['hops-backup-2026-01-01_00-00-00_startup.db']);
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: /Clean up now/ }));
    const region = await screen.findByRole('region', { name: 'Clean up preview' });
    expect(region).toHaveTextContent('hops-backup-2026-01-01_00-00-00_startup.db — not among the newest 10');
    expect(confirmBackupCleanup).not.toHaveBeenCalled();
    await fireEvent.click(screen.getByRole('button', { name: 'Delete it' }));
    expect(confirmBackupCleanup).toHaveBeenCalledWith(['hops-backup-2026-01-01_00-00-00_startup.db']);
  });

  // Review 2 of Task 179: one item is "This backup", never "These 1 backup"; more are "These 1,234 backups".
  for (const [n, words] of [[1, 'This backup would be deleted:'], [1234, 'These 1,234 backups would be deleted:']] as const) {
    it(`Clean up now's preview of ${n}: "${words}"`, async () => {
      vi.mocked(previewBackupCleanup).mockResolvedValue(
        Array.from({ length: n }, (_, i) => ({ name: `hops-backup-2026-01-01_00-00-${String(i % 60).padStart(2, '0')}_startup${i}.db`, createdAt: '', size: 1, reason: 'not among the newest 10' }))
      );
      render(BackupsPanel);
      await fireEvent.click(await screen.findByRole('button', { name: /Clean up now/ }));
      const region = await screen.findByRole('region', { name: 'Clean up preview' });
      expect(region.querySelector('strong')?.textContent).toBe(words);
    });
  }
  for (const [n, words] of [[1, 'This leftover picture would be deleted for good:'], [1234, 'These 1,234 leftover pictures would be deleted for good:']] as const) {
    it(`the leftover pictures' preview of ${n}: "${words}"`, async () => {
      vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [], attic: { files: 1, bytes: 2048 }, atticUnknown: n });
      vi.mocked(previewUnknownCleanup).mockResolvedValue({
        items: Array.from({ length: n }, (_, i) => ({ id: `icons/${String(i).padStart(64, 'a')}`, kind: 'icons' as const, size: 2048, modifiedAt: '2026-10-25T10:00:00Z' })),
        warnings: []
      });
      render(BackupsPanel);
      await fireEvent.click(await screen.findByRole('button', { name: 'Delete leftover pictures' }));
      const region = await screen.findByRole('region', { name: 'Leftover pictures preview' });
      expect(region.querySelector('strong')?.textContent).toBe(words);
    });
  }

  it('shows why an upload was refused', async () => {
    vi.mocked(uploadBackup).mockRejectedValue(new Error("This file can't be used as a backup: this file is not a HOPS backup. Nothing was stored."));
    render(BackupsPanel);
    const input = (await screen.findByLabelText('Backup file to upload')) as HTMLInputElement;
    const file = new File(['x'], 'x.db');
    Object.defineProperty(input, 'files', { value: [file] });
    await fireEvent.change(input);
    // HOPS's refusal already says what wasn't done: shown alone, never "Couldn't upload the backup: This file can't…".
    expect(await screen.findByText("This file can't be used as a backup: this file is not a HOPS backup. Nothing was stored.")).toBeTruthy();
  });

  // Task 174 (owner, NF8): the button says it only adds, with the hint under it, and what the add
  // means for Number of backups kept, from HOPS's own count.
  describe('Add a backup from a file', () => {
    const added = 'hops-backup-2026-11-25_10-00-00Z_uploaded.db';
    const choose = async () => {
      const input = (await screen.findByLabelText('Backup file to upload')) as HTMLInputElement;
      Object.defineProperty(input, 'files', { value: [new File(['x'], 'mine.zip')] });
      await fireEvent.change(input);
    };

    it('the button reads "Add a backup from a file", with the hint under it linked to it', async () => {
      render(BackupsPanel);
      const b = await screen.findByRole('button', { name: 'Add a backup from a file' });
      const hint = screen.getByTestId('backup-add-hint');
      expect(hint.textContent).toBe("It's added to the list below; nothing is restored until you click Restore on it.");
      expect(hint.classList.contains('hint')).toBe(true);
      expect(b.getAttribute('aria-describedby')).toBe(hint.id);
      expect(screen.queryByRole('button', { name: /Upload a backup/ })).toBeNull();
    });

    it('within the number: a toast says it is kept and how many of the number you now have', async () => {
      const ok = vi.spyOn(toast, 'success');
      vi.mocked(uploadBackup).mockResolvedValue({ name: added, message: '', count: { total: 42, number: 100, keptUntilDeleted: 2, nextCleanupDeletes: 0 } });
      render(BackupsPanel);
      await choose();
      await vi.waitFor(() =>
        expect(ok).toHaveBeenCalledWith(`Added "${added}". It's kept until you delete it, and counts towards Number of backups kept (you now have 42 of 100).`)
      );
      expect(document.querySelector('.action-warning')).toBeNull();
      ok.mockRestore();
    });

    it('over the number: what the next clean-up deletes stays on the page', async () => {
      vi.mocked(uploadBackup).mockResolvedValue({ name: added, message: '', count: { total: 102, number: 100, keptUntilDeleted: 2, nextCleanupDeletes: 2 } });
      render(BackupsPanel);
      await choose();
      const w = await screen.findByText(/you now have 102 of 100, so the next clean-up deletes the 2 oldest automatic backups\.$/);
      expect(w.closest('.action-warning')).toBeTruthy();
    });

    it('over the number with only kept-until-deleted backups left: the alone-fill wording', async () => {
      vi.mocked(uploadBackup).mockResolvedValue({ name: added, message: '', count: { total: 4, number: 3, keptUntilDeleted: 3, nextCleanupDeletes: 0, aloneFill: "Your kept-until-deleted backups alone fill Number of backups kept (3 of them, and the number is 3), so HOPS can't make room. Delete some on Settings › Backups." } });
      render(BackupsPanel);
      await choose();
      const w = await screen.findByText(/Your kept-until-deleted backups alone fill Number of backups kept \(3 of them, and the number is 3\), so HOPS can't make room\. Delete some on Settings › Backups\.$/);
      expect(w.textContent).toContain('you now have 4 of 3.');
      expect(w.closest('.action-warning')).toBeTruthy();
    });

    it("the count unavailable: says HOPS couldn't count, never a guess, with any upload warning too", async () => {
      vi.mocked(uploadBackup).mockResolvedValue({ name: added, message: '', count: null, warning: 'This backup has no images; missing images will show as broken' });
      render(BackupsPanel);
      await choose();
      const w = await screen.findByText(
        `Added "${added}". HOPS couldn't count your backups just now, so it can't say what the next clean-up will do. See the list below. ${added}: This backup has no images; missing images will show as broken.`
      );
      expect(w.closest('.action-warning')).toBeTruthy();
    });
  });

  it('the restore question is short: what goes back, the safety backup and the restart (Task 72)', async () => {
    vi.mocked(restoreBackup).mockResolvedValue({ success: true, message: 'ok', restarting: true });
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: `Restore ${backup.name}` }));
    expect(vi.mocked(confirm).mock.calls.at(-1)![0].message).toContain('HOPS takes a safety backup first, then restarts.');
  });

  it('says a restore signs everyone out, in the question and the message after it', async () => {
    vi.mocked(restoreBackup).mockResolvedValue({ success: true, message: '', restarting: true, bootId: 'b1' });
    vi.mocked(confirm).mockResolvedValue(true);
    let finish!: (o: { ok: true }) => void;
    vi.mocked(waitForRestart).mockReturnValueOnce(new Promise((r) => (finish = r)));
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: `Restore ${backup.name}` }));
    expect(vi.mocked(confirm).mock.calls.at(-1)![0].message).toBe('Every dashboard and setting goes back to how it was in this backup. HOPS takes a safety backup first, then restarts. Everyone is signed out.');
    expect(await screen.findByTestId('restore-status')).toHaveTextContent('Everyone is signed out: this page asks you to sign in again once HOPS is back.');
    finish({ ok: true });
  });

  describe('after Restore, the page waits for the new start (Task 62)', () => {
    beforeEach(() => {
      vi.mocked(confirm).mockResolvedValue(true);
      vi.mocked(openAfterRestart).mockClear();
      vi.mocked(restoreBackup).mockResolvedValue({ success: true, message: '', restarting: true, bootId: 'b1' });
    });

    it('shows Restoring…, never "waiting", and does not read the list until HOPS is back; then opens Backups to sign in', async () => {
      let finish!: (o: { ok: true }) => void;
      vi.mocked(waitForRestart).mockReturnValueOnce(new Promise((r) => (finish = r)));
      render(BackupsPanel);
      await fireEvent.click(await screen.findByRole('button', { name: `Restore ${backup.name}` }));
      expect(await screen.findByTestId('restore-status')).toHaveTextContent('Restoring… HOPS is restarting to apply the backup.');
      expect(waitForRestart).toHaveBeenLastCalledWith('b1');
      // Read straight after the request, the list would still say "waiting": it isn't read, or shown.
      const reads = vi.mocked(listBackups).mock.calls.length;
      vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [], pendingRestore: true });
      window.dispatchEvent(new Event('focus'));
      await new Promise((r) => setTimeout(r, 0));
      expect(vi.mocked(listBackups).mock.calls.length).toBe(reads);
      expect(screen.queryByTestId('restore-waiting')).toBeNull();
      finish({ ok: true });
      await vi.waitFor(() => expect(openAfterRestart).toHaveBeenCalledWith('/settings/backups'));
      expect(vi.mocked(listBackups).mock.calls.length).toBe(reads);
      expect(screen.queryByTestId('restore-waiting')).toBeNull();
      vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [] });
    });

    it('no new start within the wait: says so, and shows the waiting restore with Restart HOPS', async () => {
      vi.mocked(waitForRestart).mockResolvedValueOnce({ ok: false, reason: 'timeout' });
      vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [] });
      render(BackupsPanel);
      await screen.findByRole('button', { name: `Restore ${backup.name}` });
      vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [], pendingRestore: true, runtime: { container: false, systemdUnit: 'hops-test' } });
      await fireEvent.click(screen.getByRole('button', { name: `Restore ${backup.name}` }));
      await vi.waitFor(() => expect(screen.getByTestId('restore-status')).toHaveTextContent("HOPS didn't restart, so the restore is still waiting."));
      const banner = await screen.findByTestId('restore-waiting');
      expect(banner).toHaveTextContent('A restore is waiting for HOPS to restart.');
      expect(screen.getByRole('button', { name: 'Restart HOPS' })).toBeTruthy();
      expect(screen.getByRole('button', { name: 'Cancel the restore' })).toBeTruthy();
      // The real service, as the server says; never a guessed "hops".
      expect(banner).toHaveTextContent('sudo systemctl restart hops-test');
      expect(banner.textContent).not.toMatch(/restart hops[;,)]|restart hops$/);
      expect(openAfterRestart).not.toHaveBeenCalled();
      vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [] });
    });

    it('Restart HOPS uses the shared Restart HOPS flow, and says when HOPS does not come back', async () => {
      vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [], pendingRestore: true });
      vi.mocked(restartAndWait).mockResolvedValueOnce({ ok: false, reason: 'timeout', text: NOT_ANSWERED_TEXT });
      render(BackupsPanel);
      await fireEvent.click(await screen.findByRole('button', { name: 'Restart HOPS' }));
      await vi.waitFor(() => expect(restartAndWait).toHaveBeenCalledWith(restartHops));
      await vi.waitFor(() => expect(screen.getByTestId('restore-status')).toHaveTextContent(NOT_ANSWERED_TEXT));
      expect(screen.getByTestId('restore-waiting')).toBeTruthy();
      // Back: Backups opens afresh (sign in).
      vi.mocked(restartAndWait).mockResolvedValueOnce({ ok: true });
      await fireEvent.click(screen.getByRole('button', { name: 'Restart HOPS' }));
      await vi.waitFor(() => expect(openAfterRestart).toHaveBeenCalledWith('/settings/backups'));
      vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [] });
    });

    it('no new start, then a re-read finds no restore waiting: neither the banner nor "didn\'t restart" stays (I2)', async () => {
      vi.mocked(waitForRestart).mockResolvedValueOnce({ ok: false, reason: 'timeout' });
      vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [] });
      render(BackupsPanel);
      await screen.findByRole('button', { name: `Restore ${backup.name}` });
      vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [], pendingRestore: true });
      await fireEvent.click(screen.getByRole('button', { name: `Restore ${backup.name}` }));
      await screen.findByTestId('restore-waiting');
      vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [] });
      document.dispatchEvent(new Event('visibilitychange'));
      await vi.waitFor(() => expect(screen.queryByTestId('restore-waiting')).toBeNull());
      expect(screen.getByTestId('restore-status')).not.toHaveTextContent("HOPS didn't restart");
      expect(screen.getByTestId('restore-status')).toHaveTextContent('The restore is no longer waiting');
    });

    it('no new start and HOPS can\'t be read: says so, and never assumes the restore still waits (I2)', async () => {
      vi.mocked(waitForRestart).mockResolvedValueOnce({ ok: false, reason: 'timeout' });
      vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [] });
      render(BackupsPanel);
      await screen.findByRole('button', { name: `Restore ${backup.name}` });
      vi.mocked(listBackups).mockRejectedValue(new Error('Your session has ended'));
      await fireEvent.click(screen.getByRole('button', { name: `Restore ${backup.name}` }));
      await vi.waitFor(() =>
        expect(screen.getByTestId('restore-status')).toHaveTextContent("Couldn't check whether the restore is still waiting: Your session has ended")
      );
      expect(screen.queryByTestId('restore-waiting')).toBeNull();
      vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [] });
    });

    it('a restore answer without a boot id waits on the one read before it; with none at all, the whole wait passes before the list is read (M1)', async () => {
      vi.mocked(restoreBackup).mockResolvedValue({ success: true, message: '', restarting: true });
      vi.mocked(waitForRestart).mockResolvedValueOnce({ ok: true });
      render(BackupsPanel);
      await fireEvent.click(await screen.findByRole('button', { name: `Restore ${backup.name}` }));
      await vi.waitFor(() => expect(waitForRestart).toHaveBeenLastCalledWith('b0'));

      vi.mocked(currentBootId).mockResolvedValueOnce('');
      let done!: () => void;
      vi.mocked(waitWithoutBootId).mockReturnValueOnce(new Promise<void>((r) => (done = r)));
      const reads = vi.mocked(listBackups).mock.calls.length;
      vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [], pendingRestore: true });
      await fireEvent.click(screen.getByRole('button', { name: `Restore ${backup.name}` }));
      await vi.waitFor(() => expect(waitWithoutBootId).toHaveBeenCalled());
      expect(screen.getByTestId('restore-status')).toHaveTextContent('Restoring…');
      expect(vi.mocked(listBackups).mock.calls.length).toBe(reads);
      expect(screen.queryByTestId('restore-waiting')).toBeNull();
      done();
      await screen.findByTestId('restore-waiting');
      vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [] });
    });

    it('Restart HOPS is refused while a dashboard is being edited, and its question says what is lost (I3)', async () => {
      vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [], pendingRestore: true });
      vi.mocked(restartAndWait).mockClear();
      const why = 'Not restarted: "Home" has unsaved changes in this browser.';
      vi.mocked(anyBeingEditedRefusal).mockReturnValue(why);
      try {
        render(BackupsPanel);
        await fireEvent.click(await screen.findByRole('button', { name: 'Restart HOPS' }));
        expect(await screen.findByText(why, { selector: '.alert-error' })).toBeTruthy();
        expect(restartAndWait).not.toHaveBeenCalled();
        expect(anyBeingEditedRefusal).toHaveBeenCalledWith('Not restarted', 'restart HOPS');
      } finally {
        vi.mocked(anyBeingEditedRefusal).mockReturnValue('');
      }
      vi.mocked(restartAndWait).mockResolvedValueOnce({ ok: true });
      await fireEvent.click(screen.getByRole('button', { name: 'Restart HOPS' }));
      expect(vi.mocked(confirm).mock.calls.at(-1)![0].message).toContain("Changes made since you clicked Restore aren't included.");
      await vi.waitFor(() => expect(restartAndWait).toHaveBeenCalled());
      vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [] });
    });

    it('reads the state again when the page is shown again, so a stale banner goes', async () => {
      vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [], pendingRestore: true });
      render(BackupsPanel);
      await screen.findByTestId('restore-waiting');
      vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [] });
      document.dispatchEvent(new Event('visibilitychange'));
      await vi.waitFor(() => expect(screen.queryByTestId('restore-waiting')).toBeNull());
    });
  });

  it('shows a staged restore that is waiting, and discards it', async () => {
    vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [], pendingRestore: true });
    render(BackupsPanel);
    expect(await screen.findByText(/A restore is waiting for HOPS to restart/)).toBeTruthy();
    vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [] });
    await fireEvent.click(screen.getByRole('button', { name: 'Cancel the restore' }));
    expect(discardPendingRestore).toHaveBeenCalled();
  });

  it('downloads an archive and warns which images it is missing', async () => {
    vi.mocked(checkBackupImages).mockResolvedValue({ included: ['icons/a.png'], missing: ['icons/lost.png'], ambiguous: ['icons/x.png'] });
    render(BackupsPanel);
    const link = await screen.findByRole('link', { name: `Download ${backup.name}` });
    expect(link.getAttribute('download')).toBe('hops-backup-2026-10-25_10-00-00_manual.zip');
    link.addEventListener('click', (e) => e.preventDefault()); // jsdom can't navigate
    await fireEvent.click(link);
    const warn = await screen.findByText(/is missing 1 image it uses.*icons\/lost\.png.*can't tell which version.*icons\/x\.png/);
    expect(warn.closest('[role="alert"]')).toBeTruthy();
  });

  it('shows the warning for a legacy upload with no images', async () => {
    vi.mocked(uploadBackup).mockResolvedValue({ name: 'hops-backup-x_uploaded.db', message: 'ok', count: null, warning: 'This backup has no images; missing images will show as broken' });
    render(BackupsPanel);
    const input = (await screen.findByLabelText('Backup file to upload')) as HTMLInputElement;
    expect(input.accept).toContain('.zip');
    Object.defineProperty(input, 'files', { value: [new File(['x'], 'old.db')] });
    await fireEvent.change(input);
    const warn = await screen.findByText(/This backup has no images; missing images will show as broken/, { selector: 'span' });
    expect(warn.closest('[role="alert"]')).toBeTruthy();
  });

  it('sizes read as on every other screen (the shared sizeText): bytes, whole KB, MB to one place', async () => {
    vi.mocked(listBackups).mockResolvedValue({
      backups: [
        { ...backup, name: 'hops-backup-2026-10-25_10-00-00_manual.db', size: 500 },
        { ...backup, name: 'hops-backup-2026-10-26_10-00-00_manual.db', size: 1536 },
        { ...backup, name: 'hops-backup-2026-10-27_10-00-00_manual.db', size: 5 * 1024 * 1024 + 300 * 1024 }
      ],
      problems: []
    });
    render(BackupsPanel);
    await screen.findByRole('link', { name: 'Download hops-backup-2026-10-27_10-00-00_manual.db' });
    const text = document.body.textContent ?? '';
    for (const words of [sizeText(500), sizeText(1536), sizeText(5 * 1024 * 1024 + 300 * 1024)]) expect(text).toContain(`${words} ·`);
    expect([sizeText(500), sizeText(1536)]).toEqual(['500 bytes', '2 KB']);
  });

  it('counts over 999 are grouped (review 1 of Task 179, finding 2): pictures kept and leftover pictures', async () => {
    vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [], attic: { files: 1500, bytes: 3 * 1024 * 1024 }, atticUnknown: 1234 });
    render(BackupsPanel);
    expect((await screen.findByTestId('backup-attic')).textContent).toMatch(/HOPS also keeps\s+1,500 pictures you deleted/);
    expect(document.body.textContent).toContain('1,234 leftover pictures:');
  });

  it('shows the attic size, an unreadable attic, and image problems', async () => {
    vi.mocked(listBackups).mockResolvedValue({
      backups: [backup],
      attic: { files: 2, bytes: 3 * 1024 * 1024 },
      problems: [{ kind: 'attic-blocked', at: '2026-10-25T10:00:00Z', reason: '1 backup couldn\'t be read, so no image in the attic was deleted' }]
    });
    const { unmount } = render(BackupsPanel);
    expect((await screen.findByTestId('backup-attic')).textContent).toMatch(/HOPS also keeps\s+2 pictures you deleted \(3\.0 MB\)/);
    expect(await screen.findByText(/Deleted pictures couldn't be cleaned up, so none were deleted/)).toBeTruthy();
    unmount();
    vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [], atticError: "Couldn't read the attic (/data/attic): permission denied" });
    render(BackupsPanel);
    const err = await screen.findByTestId('backup-attic');
    expect(err.textContent).toContain('permission denied');
    // The shared LoadError (with Retry), never a bare line.
    expect(err.querySelector('[role="alert"][data-load-error]')).toBeTruthy();
    expect(err.textContent).not.toMatch(/Couldn't load/);
  });

  it('an unknown-images count that could not be read is shown as an error, never as none', async () => {
    vi.mocked(listBackups).mockResolvedValue({
      backups: [backup], problems: [], attic: { files: 1, bytes: 2048 },
      atticUnknownError: "Couldn't count the unknown images (the attic index can't be read): bad json"
    });
    render(BackupsPanel);
    const err = await screen.findByTestId('backup-attic-unknown-error');
    expect(err.textContent).toContain("Couldn't count the unknown images");
    expect(err.querySelector('[role="alert"][data-load-error]')).toBeTruthy();
  });

  it('Clean up unknown images previews first, with why they were kept, and deletes only after confirming', async () => {
    vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [], attic: { files: 1, bytes: 2048 }, atticUnknown: 1 });
    vi.mocked(previewUnknownCleanup).mockResolvedValue({
      items: [{ id: 'icons/' + 'a'.repeat(64), kind: 'icons', size: 2048, modifiedAt: '2026-10-25T10:00:00Z' }],
      warnings: ['1 backup(s) have no record of their images (hops-backup-x.db); restoring one may need them']
    });
    vi.mocked(confirmUnknownCleanup).mockResolvedValue(['icons/' + 'a'.repeat(64)]);
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: 'Delete leftover pictures' }));
    const region = await screen.findByRole('region', { name: 'Leftover pictures preview' });
    expect(region.textContent).toContain('An icon, 2 KB');
    expect(region.textContent).toContain('restoring one may need them');
    expect(region.textContent).not.toContain('a'.repeat(64)); // readable, no raw hashes
    expect(confirmUnknownCleanup).not.toHaveBeenCalled();
    await fireEvent.click(screen.getByRole('button', { name: 'Delete it' }));
    expect(confirmUnknownCleanup).toHaveBeenCalledWith(['icons/' + 'a'.repeat(64)]);
  });

  it('a failed load says which list and why, and Retry loads it (review M10)', async () => {
    vi.mocked(listBackups).mockRejectedValueOnce(new Error('HOPS hit an error'));
    render(BackupsPanel);
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent("Couldn't load the backups: HOPS hit an error.");
    await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    expect(await screen.findByText(backup.name)).toBeTruthy();
    expect(document.querySelector('[data-load-error]')).toBeNull();
  });
});


// Task 169 review M2: a damaged copy downloads scrubbed when the damage allows; otherwise only
// after a plain warning that it holds sign-in records and secret keys.
describe('BackupsPanel: damaged copies', () => {
  const copy = { name: 'hops.db.damaged-2026-11-25_05-00-00', size: 4096, createdAt: '2026-11-25T05:00:00Z' };
  beforeEach(() => {
    vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [], damagedCopies: [copy] });
    vi.mocked(confirm).mockClear();
    vi.mocked(downloadDamagedCopy).mockClear();
    vi.mocked(downloadBlob).mockClear();
  });

  it('is listed as "Damaged copy kept from …", without its file name', async () => {
    render(BackupsPanel);
    const row = await screen.findByText(/^Damaged copy kept from /);
    expect(row.closest('[data-damaged-copy]')?.textContent).not.toContain(copy.name);
  });

  it('scrubbable: downloads the scrubbed copy, no warning', async () => {
    vi.mocked(downloadDamagedCopy).mockResolvedValue(new Blob(['zip']));
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: /^Download Damaged copy kept from/ }));
    await vi.waitFor(() => expect(downloadBlob).toHaveBeenCalled());
    expect(downloadDamagedCopy).toHaveBeenCalledTimes(1);
    expect(downloadDamagedCopy).toHaveBeenCalledWith(copy.name, false);
    expect(confirm).not.toHaveBeenCalled();
  });

  it('not scrubbable (HOPS answers 409): says plainly what it holds first, then downloads it as it is', async () => {
    vi.mocked(downloadDamagedCopy).mockImplementation(async (_n: string, raw: boolean) => {
      if (raw) return new Blob(['zip']);
      throw withHttpStatus(new Error("The damage stops HOPS from taking the sign-ins and secret keys out of this copy"), 409);
    });
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: /^Download Damaged copy kept from/ }));
    await vi.waitFor(() => expect(downloadBlob).toHaveBeenCalled());
    const asked = vi.mocked(confirm).mock.calls[0][0];
    expect(asked.message).toContain('sign-in records');
    expect(asked.message).toContain('secret keys');
    expect(asked.message).toContain("don't send it to anyone");
    expect(downloadDamagedCopy).toHaveBeenCalledWith(copy.name, true);
  });
});

// Task 172: Check database moved to Settings › Database; the Backups page keeps one line pointing
// there, and the database notices point there too.
describe('BackupsPanel: the database check lives on Settings › Database', () => {
  it('shows no Check database, one line with the link, and asks for no check', async () => {
    const { getDatabaseCheck } = await import('$lib/utils/api');
    vi.mocked(getDatabaseCheck).mockClear();
    vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [] });
    render(BackupsPanel);
    const line = await screen.findByTestId('backup-database-line');
    expect(line).toHaveTextContent('HOPS checks its database before each backup. See Settings › Database.');
    expect(screen.getByRole('link', { name: 'Settings › Database' })).toHaveAttribute('href', '/settings/database');
    expect(screen.queryByRole('button', { name: /Check database/ })).toBeNull();
    expect(screen.queryByTestId('database-check')).toBeNull();
    expect(getDatabaseCheck).not.toHaveBeenCalled();
  });

  it('the damaged and couldn\'t-check notices point to Settings › Database', async () => {
    vi.mocked(listBackups).mockResolvedValue({
      backups: [backup],
      problems: [
        { kind: 'database-damaged', at: '2026-11-25T05:00:00Z', reason: 'part of the file can\'t be read' },
        { kind: 'database-unchecked', trigger: 'backup', at: '2026-11-25T05:00:00Z', reason: 'it took too long', fileUnchecked: true }
      ]
    });
    render(BackupsPanel);
    const damaged = await screen.findByText(/^HOPS's database is damaged/);
    expect(damaged.textContent).toContain('What the check found is on Settings › Database.');
    const unchecked = screen.getByText(/^HOPS couldn't check its database before a backup/);
    expect(unchecked.textContent).toContain('HOPS made the backup anyway');
    expect(unchecked.textContent).toContain('click Check database on Settings › Database');
    // Task 172: a check that couldn't run holds no clean-up any more, so the page never says it does.
    expect(unchecked.textContent).not.toMatch(/deletes no older backup|clean-up/);
  });
});

// Owner (Task 172, "Make it, go over, say so"): more kept-until-deleted backups than the number.
describe('BackupsPanel: kept-until-deleted backups over the number', () => {
  it('shows the owner\'s notice', async () => {
    const reason = "Your kept-until-deleted backups alone fill Number of backups kept (3 of them, and the number is 3), so HOPS can't make room. Delete some on Settings › Backups.";
    vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [{ kind: 'over-number', at: '2026-11-25T05:00:00Z', reason, count: 3 }] });
    render(BackupsPanel);
    // Exactly the owner's words (Task 172 Q3), with no moment added.
    expect((await screen.findByText(/^Your kept-until-deleted backups alone fill/)).textContent).toBe(reason);
  });

  it('during the day after the upgrade, the sentence says the clean-ups wait (review #7)', async () => {
    vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [], retention: { count: 20, cleanupWaitUntil: '2026-11-26T09:00:00Z' } });
    render(BackupsPanel);
    expect(await screen.findByTestId('backup-retention')).toHaveTextContent(/The first clean-up after the upgrade waits until .*2026/);
  });

  it('a 3.1 "deleted for the ceiling" report carried across is said as from the old settings (review #5)', async () => {
    vi.mocked(listBackups).mockResolvedValue({
      backups: [backup],
      problems: [{ kind: 'ceiling-deleted', at: '2026-10-30T09:00:00Z', reason: 'HOPS deleted 3 automatic backups newer than 30 days, so that it keeps no more than 5' }]
    });
    render(BackupsPanel);
    expect((await screen.findByText(/^HOPS deleted 3 automatic backups/)).textContent).toContain('under the old backup settings');
  });

  it('a number that couldn\'t be read is said on the page', async () => {
    vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [], retention: { count: 100, unreadable: true } });
    render(BackupsPanel);
    expect(await screen.findByTestId('backup-retention')).toHaveTextContent("Couldn't read Number of backups kept, so HOPS uses 100.");
  });
});

// Task 169 S2: a manual backup made while HOPS couldn't check its database says so, in the
// answer's message and on its row.
describe('BackupsPanel: a backup made without a check', () => {
  it('the row and the message say it may hold the same damage', async () => {
    const made = { ...backup, name: 'hops-backup-2026-11-25_06-00-00_manual.db', protected: true, unchecked: true };
    vi.mocked(listBackups).mockResolvedValue({ backups: [made], problems: [] });
    const { createBackup } = await import('$lib/utils/api');
    vi.mocked(createBackup).mockResolvedValue({ success: true, path: `/x/${made.name}`, message: '', unchecked: true });
    render(BackupsPanel);
    expect((await screen.findByTestId('backup-unchecked')).textContent).toContain("made while HOPS couldn't check its database, so it may hold the same damage");
    await fireEvent.click(screen.getByRole('button', { name: /Create backup/ }));
    expect(await screen.findByText(/but HOPS couldn't check its database first, so this backup may hold the same damage/)).toBeTruthy();
  });
});

// Task 169 T4: the Restore question warns when the backup was made without a check.
describe('BackupsPanel: restoring a backup made without a check', () => {
  it('the Restore question says so', async () => {
    const made = { ...backup, unchecked: true };
    vi.mocked(listBackups).mockResolvedValue({ backups: [made], problems: [] });
    const { confirmWithAlsoAffected } = await import('$lib/settings/alsoAffected');
    const spy = vi.spyOn(await import('$lib/settings/alsoAffected'), 'confirmWithAlsoAffected').mockResolvedValue(false);
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: `Restore ${made.name}` }));
    await vi.waitFor(() => expect(spy).toHaveBeenCalled());
    expect(spy.mock.calls[0][0].message).toContain("made while HOPS couldn't check its database, so it may hold the same damage; HOPS checks it before restoring and refuses it if it is damaged");
    void confirmWithAlsoAffected;
    spy.mockRestore();
  });
});
