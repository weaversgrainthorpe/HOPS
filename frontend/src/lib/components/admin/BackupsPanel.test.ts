import { describe, it, expect, vi, beforeEach } from 'vitest';

vi.mock('$lib/utils/api', () => ({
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
  getAlsoAffected: vi.fn(async () => ({ otherSignIns: [], editing: [] }))
}));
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
vi.mock('$lib/stores/confirmModal', () => ({ confirm: vi.fn(async () => true) }));
vi.mock('$lib/stores/config', () => ({ refreshServerNotices: vi.fn(async () => {}) }));
vi.mock('$lib/stores/editSession', () => ({ anyBeingEditedRefusal: vi.fn(() => '') }));
import { render, screen, fireEvent } from '@testing-library/svelte';
import { waitForRestart, restartAndWait, openAfterRestart, waitWithoutBootId, currentBootId, NOT_ANSWERED_TEXT } from '$lib/settings/restartHops';
import BackupsPanel from './BackupsPanel.svelte';
import { getAlsoAffected, restartHops, listBackups, restoreBackup, uploadBackup, previewBackupCleanup, confirmBackupCleanup, discardPendingRestore, checkBackupImages, previewUnknownCleanup, confirmUnknownCleanup } from '$lib/utils/api';
import { confirm } from '$lib/stores/confirmModal';
import { toast } from '$lib/stores/toast';
import { anyBeingEditedRefusal } from '$lib/stores/editSession';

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

  it('the Restore question says who else is affected (owner: "Also affected")', async () => {
    vi.mocked(restoreBackup).mockRejectedValueOnce(new Error('stop here'));
    vi.mocked(getAlsoAffected).mockResolvedValueOnce({
      otherSignIns: [{ lastActive: new Date(Date.now() - 4 * 60_000).toISOString() }],
      editing: [{ dashboardId: 'home', dashboardName: 'Home', here: false }]
    });
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: `Restore ${backup.name}` }));
    await vi.waitFor(() => expect(confirm).toHaveBeenCalled());
    expect(vi.mocked(confirm).mock.calls.at(-1)![0].notes).toEqual([
      'Also affected: the admin is signed in on 1 other browser (active 4 minutes ago), and "Home" is being edited in that browser; its unsaved changes will be lost. Anyone viewing a dashboard will see it reload.'
    ]);
    // It couldn't be read: said plainly, and the admin can still go ahead.
    vi.mocked(getAlsoAffected).mockRejectedValueOnce(new Error('HTTP 500'));
    vi.mocked(restoreBackup).mockRejectedValueOnce(new Error('stop here'));
    const calls = vi.mocked(confirm).mock.calls.length;
    await vi.waitFor(() => expect(screen.getByRole('button', { name: `Restore ${backup.name}` }).hasAttribute('disabled')).toBe(false));
    await fireEvent.click(screen.getByRole('button', { name: `Restore ${backup.name}` }));
    await vi.waitFor(() => expect(vi.mocked(confirm).mock.calls.length).toBe(calls + 1));
    await vi.waitFor(() => expect(vi.mocked(confirm).mock.calls.at(-1)![0].notes?.[0]).toContain("HOPS couldn't tell who else is signed in."));
  });

  it('shows a backup problem from the list as an alert', async () => {
    vi.mocked(listBackups).mockResolvedValue({
      backups: [backup],
      problems: [{ kind: 'backup-failed', trigger: 'startup', at: '2026-10-25T09:00:00Z', reason: 'permission denied' }]
    });
    render(BackupsPanel);
    expect(await screen.findByText(/The backup when HOPS started failed .*permission denied/)).toBeTruthy();
  });

  it('says how many backups are kept, with a link to the setting, and labels protected ones', async () => {
    vi.mocked(listBackups).mockResolvedValue({
      backups: [backup, { ...backup, name: 'hops-backup-2026-10-25_09-00-00_startup.db', protected: false }].map((b, i) => (i === 0 ? { ...b, protected: true } : b)),
      problems: [],
      retention: { keepCount: 7, keepDays: 30, maxCount: 50 }
    });
    render(BackupsPanel);
    const line = await screen.findByTestId('backup-retention');
    // The one retention sentence (backupRetention.ts); the report pages link here instead.
    expect(line).toHaveTextContent('HOPS keeps the newest 7 automatic backups, plus every one newer than 30 days, but never more than 50 in all');
    expect(screen.getByRole('link', { name: 'Change in Settings › Global settings › Backups' })).toHaveAttribute('href', '/settings/global#backups');
    expect(screen.getAllByText('kept until you delete it')).toHaveLength(1);
    expect(screen.getByRole('link', { name: `Download ${backup.name}` })).toHaveAttribute('href', `/api/backups/${backup.name}`);
  });

  it('Clean up now previews what would be deleted and why, and deletes only after confirming', async () => {
    vi.mocked(previewBackupCleanup).mockResolvedValue([
      { name: 'hops-backup-2026-01-01_00-00-00_startup.db', createdAt: '', size: 1, reason: 'not among the newest 10', overCeiling: false }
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

  it('warns that changes in the next few seconds are not included in a restore', async () => {
    vi.mocked(restoreBackup).mockResolvedValue({ success: true, message: 'ok', restarting: true });
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: `Restore ${backup.name}` }));
    expect(vi.mocked(confirm).mock.calls.at(-1)![0].message).toContain("changes made in the next few seconds won't be included");
  });

  it('says a restore signs everyone out, in the question and the message after it', async () => {
    vi.mocked(restoreBackup).mockResolvedValue({ success: true, message: '', restarting: true, bootId: 'b1' });
    vi.mocked(confirm).mockResolvedValue(true);
    let finish!: (o: { ok: true }) => void;
    vi.mocked(waitForRestart).mockReturnValueOnce(new Promise((r) => (finish = r)));
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: `Restore ${backup.name}` }));
    expect(vi.mocked(confirm).mock.calls.at(-1)![0].message).toContain('A backup never holds a sign-in, so everyone is signed out and signs in again afterwards.');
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
      vi.mocked(listBackups).mockResolvedValue({ backups: [backup], problems: [], pendingRestore: true, runtime: { container: false, systemdUnit: 'hops-staging' } });
      await fireEvent.click(screen.getByRole('button', { name: `Restore ${backup.name}` }));
      await vi.waitFor(() => expect(screen.getByTestId('restore-status')).toHaveTextContent("HOPS didn't restart, so the restore is still waiting."));
      const banner = await screen.findByTestId('restore-waiting');
      expect(banner).toHaveTextContent('A restore is waiting for HOPS to restart.');
      expect(screen.getByRole('button', { name: 'Restart HOPS' })).toBeTruthy();
      expect(screen.getByRole('button', { name: 'Cancel the restore' })).toBeTruthy();
      // The real service, as the server says; never a guessed "hops".
      expect(banner).toHaveTextContent('sudo systemctl restart hops-staging');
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
    vi.mocked(uploadBackup).mockResolvedValue({ name: 'hops-backup-x_uploaded.db', message: 'ok', warning: 'This backup has no images; missing images will show as broken' });
    render(BackupsPanel);
    const input = (await screen.findByLabelText('Backup file to upload')) as HTMLInputElement;
    expect(input.accept).toContain('.zip');
    Object.defineProperty(input, 'files', { value: [new File(['x'], 'old.db')] });
    await fireEvent.change(input);
    const warn = await screen.findByText(/This backup has no images; missing images will show as broken/, { selector: 'span' });
    expect(warn.closest('[role="alert"]')).toBeTruthy();
  });

  it('shows the attic size, an unreadable attic, and image problems', async () => {
    vi.mocked(listBackups).mockResolvedValue({
      backups: [backup],
      attic: { files: 2, bytes: 3 * 1024 * 1024 },
      problems: [{ kind: 'attic-blocked', at: '2026-10-25T10:00:00Z', reason: '1 backup couldn\'t be read, so no image in the attic was deleted' }]
    });
    const { unmount } = render(BackupsPanel);
    expect((await screen.findByTestId('backup-attic')).textContent).toMatch(/2 files, 3\.0 MB/);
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
    expect(region.textContent).toContain('An icon, 2.0 KB');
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

