import { describe, it, expect, vi, beforeEach } from 'vitest';
import fs from 'node:fs';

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
  pinBackup: vi.fn(async () => {}),
  backupDownloadUrl: (n: string) => `/api/backups/${encodeURIComponent(n)}`,
  backupArchiveName: (n: string) => n.replace(/\.db(\.gz)?$/, '.zip'),
  checkBackupImages: vi.fn(async () => ({ included: [], missing: [], ambiguous: [] })),
  getAlsoAffected: vi.fn(async () => ({ otherSignIns: [], editing: [] })),
  getDatabaseCheck: vi.fn(async () => ({ running: false, last: null }))
}));
vi.mock('$lib/stores/config', async (orig) => ({ ...(await orig<typeof import('$lib/stores/config')>()), refreshServerNotices: vi.fn(async () => {}) }));
vi.mock('$lib/stores/editSession', async (orig) => ({ ...(await orig<typeof import('$lib/stores/editSession')>()), anyBeingEditedRefusal: vi.fn(() => '') }));
import { render, screen, fireEvent, within } from '@testing-library/svelte';
import BackupsPanel from './BackupsPanel.svelte';
import { listBackups, createBackup, previewBackupCleanup, pinBackup, checkBackupImages, withHttpStatus, type BackupInfo } from '$lib/utils/api';
import { toast } from '$lib/stores/toast';
import { formatDate } from '$lib/utils/dateTime';

// Task 187, review 1: the fixes, each named by its finding.

const at = (iso: string) => formatDate(iso, 'dateTime');
const b = (iso: string, kind: string, over: Partial<BackupInfo> = {}): BackupInfo => ({
  name: `hops-backup-${iso.slice(0, 19).replace('T', '_').replace(/:/g, '-')}Z_${kind}.db.gz`,
  path: '/x',
  size: 2048,
  createdAt: iso,
  kind,
  pinned: kind !== 'startup' && kind !== 'pre-config-update',
  ...over
});

describe('BackupsPanel, review 1', () => {
  beforeEach(() => {
    vi.mocked(listBackups).mockReset();
  });

  it('F1: the list pages with the shared Pager (50 a page), never a scroll box', async () => {
    const many = Array.from({ length: 60 }, (_, i) => b(new Date(Date.UTC(2026, 10, 1, 0, i)).toISOString(), 'startup'));
    vi.mocked(listBackups).mockResolvedValue({ backups: many, problems: [], retention: { count: 100 } });
    render(BackupsPanel);
    await screen.findAllByRole('button', { name: /^Restore the backup from / });
    expect(document.querySelectorAll('[data-backup-name]').length).toBe(50);
    expect(screen.getByText('Showing 1–50 of 60')).toBeTruthy();
    expect(screen.getByRole('navigation', { name: 'Backups pages' })).toBeTruthy();
    const css = fs.readFileSync('src/lib/components/admin/BackupsPanel.svelte', 'utf8');
    const listRule = css.match(/\.backup-list\s*\{[^}]*\}/)?.[0] ?? '';
    expect(listRule).not.toMatch(/max-height|overflow-y/);
  });

  it('F2: Create backup names the new backup by its date, and the unchecked warning says where Check database is', async () => {
    const made = b('2026-11-25T06:00:00Z', 'manual');
    const ok = vi.spyOn(toast, 'success');
    const warn = vi.spyOn(toast, 'warning');
    vi.mocked(listBackups).mockResolvedValue({ backups: [made], problems: [] });
    vi.mocked(createBackup).mockResolvedValueOnce({ success: true, path: `/x/${made.name}`, message: '' });
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: 'Create backup' }));
    await vi.waitFor(() => expect(ok).toHaveBeenCalledWith(`Created the backup from ${at(made.createdAt)}`));
    vi.mocked(createBackup).mockResolvedValueOnce({ success: true, path: `/x/${made.name}`, message: '', unchecked: true });
    await fireEvent.click(screen.getByRole('button', { name: 'Create backup' }));
    await vi.waitFor(() => expect(warn).toHaveBeenCalled());
    const text = warn.mock.calls[0][0] as string;
    expect(text).toMatch(new RegExp(`^Created the backup from ${at(made.createdAt)}, but HOPS couldn't check its database first`));
    expect(text).toContain('Settings › Database › Check database');
    expect(text).not.toContain('below');
    ok.mockRestore();
    warn.mockRestore();
  });

  it('F3: Clean up now says the approved keep sentence, true for a backup you made and unpinned', async () => {
    const mine = b('2026-01-01T00:00:00Z', 'manual', { pinned: false });
    vi.mocked(listBackups).mockResolvedValue({ backups: [mine], problems: [], retention: { count: 3 }, cleanupDeletes: 1 });
    vi.mocked(previewBackupCleanup).mockResolvedValue({ deletions: [{ name: mine.name, createdAt: mine.createdAt, size: 1, reason: 'older' }], pictures: [] });
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: /Clean up now/ }));
    const region = await screen.findByRole('region', { name: 'Clean up preview' });
    expect(region.querySelector('strong')?.textContent).toBe('This backup would be deleted, because HOPS keeps every backup you pin, plus your newest 3 others:');
    expect(region.textContent).not.toContain('automatic');
  });

  it('F7: two rows in one minute add what made them; the same kind too adds the seconds', async () => {
    const list = [
      b('2026-11-26T18:40:30Z', 'pre-config-update'),
      b('2026-11-26T18:40:10Z', 'manual'),
      b('2026-11-26T18:30:20Z', 'startup'),
      b('2026-11-26T18:30:05Z', 'startup')
    ];
    vi.mocked(listBackups).mockResolvedValue({ backups: list, problems: [] });
    render(BackupsPanel);
    const minute = at(list[0].createdAt);
    expect(await screen.findByRole('button', { name: `Restore the backup from ${minute} (Before a change)` })).toBeTruthy();
    expect(screen.getByRole('button', { name: `Restore the backup from ${minute} (You made it)` })).toBeTruthy();
    // Different kinds: the row's date stays to the minute (the kind is on its second line).
    const row = document.querySelector(`[data-backup-name="${list[0].name}"] .backup-when`)!;
    expect(row.textContent?.trim()).toBe(minute);
    // The same kind in one minute: seconds, on the row and in its name.
    const sec = formatDate(list[2].createdAt, 'dateTimeSeconds');
    expect(document.querySelector(`[data-backup-name="${list[2].name}"] .backup-when`)?.textContent?.trim()).toBe(sec);
    expect(screen.getByRole('button', { name: `Restore the backup from ${sec} (When HOPS started)` })).toBeTruthy();
    // The one Restore title follows.
    await fireEvent.click(screen.getByRole('button', { name: `Restore the backup from ${minute} (Before a change)` }));
    expect(await screen.findByRole('dialog')).toHaveTextContent(`Restore the backup from ${minute} (Before a change)?`);
  });

  it('F10: a pin HOPS couldn\'t read is said on the row', async () => {
    vi.mocked(listBackups).mockResolvedValue({ backups: [b('2026-11-26T18:40:30Z', 'startup', { pinned: true, pinUnreadable: true })], problems: [] });
    render(BackupsPanel);
    expect((await screen.findByTestId('backup-pin-unreadable')).textContent).toContain(
      "HOPS couldn't read this backup's pin, so it keeps it as pinned and never deletes it. Click the pin to set it again."
    );
  });

  it('F13: the pin keeps one name, with pressed or not', async () => {
    const one = b('2026-11-26T18:40:30Z', 'manual');
    const two = b('2026-11-25T18:40:30Z', 'startup');
    vi.mocked(listBackups).mockResolvedValue({ backups: [one, two], problems: [] });
    render(BackupsPanel);
    const pinned = await screen.findByRole('button', { name: `Pin the backup from ${at(one.createdAt)}` });
    expect(pinned).toHaveAttribute('aria-pressed', 'true');
    expect(pinned).toHaveAttribute('title', 'Kept until you delete it. Click to unpin.');
    const unpinned = screen.getByRole('button', { name: `Pin the backup from ${at(two.createdAt)}` });
    expect(unpinned).toHaveAttribute('aria-pressed', 'false');
    expect(unpinned).toHaveAttribute('title', 'Pin to keep it until you delete it.');
  });

  it('F21: unpinning with the number not loaded leaves it out cleanly', async () => {
    const ok = vi.spyOn(toast, 'success');
    const one = b('2026-11-26T18:40:30Z', 'manual');
    vi.mocked(listBackups).mockResolvedValue({ backups: [one], problems: [] });
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: /^Pin the backup from / }));
    await vi.waitFor(() => expect(pinBackup).toHaveBeenCalledWith(one.name, false));
    await vi.waitFor(() => expect(ok).toHaveBeenCalled());
    const text = ok.mock.calls[0][0] as string;
    expect(text).not.toMatch(/newest \./);
    expect(text).toBe(`Unpinned the backup from ${at(one.createdAt)}. It now counts with the others, and HOPS deletes it in turn once it is older than the newest ones it keeps.`);
    ok.mockRestore();
  });

  it('F5: the file chooser takes a compressed backup (.gz) too', async () => {
    vi.mocked(listBackups).mockResolvedValue({ backups: [], problems: [] });
    render(BackupsPanel);
    const input = await screen.findByLabelText('Backup file to upload');
    expect(input.getAttribute('accept')).toContain('.gz');
  });

  it('F19: leftover temporary files HOPS couldn\'t remove are said', async () => {
    vi.mocked(listBackups).mockResolvedValue({
      backups: [b('2026-11-26T18:40:30Z', 'manual')],
      problems: [{ kind: 'temp-files-left', at: '2026-11-26T18:00:00Z', reason: "HOPS couldn't remove the temporary files" }]
    });
    render(BackupsPanel);
    const p = await screen.findByText(/^HOPS couldn't remove the temporary files/);
    expect(p.textContent).toBe(`HOPS couldn't remove the temporary files (${at('2026-11-26T18:00:00Z')}).`);
    expect(within(p.closest('[role="alert"]') as HTMLElement).queryByText(/couldn't make/)).toBeNull();
  });
  it('R2-2: a Download refused as damaged says why, and the list is read again so the row shows it', async () => {
    const one = b('2026-11-26T18:40:30Z', 'manual');
    const why = "This backup is damaged and can't be downloaded. It is marked in the list on Settings › Backups; delete it there.";
    vi.mocked(listBackups).mockResolvedValue({ backups: [one], problems: [] });
    vi.mocked(checkBackupImages).mockRejectedValueOnce(withHttpStatus(new Error(why), 422));
    render(BackupsPanel);
    const link = await screen.findByRole('link', { name: /^Download the backup from / });
    link.addEventListener('click', (e) => e.preventDefault()); // jsdom: no real download
    const reads = vi.mocked(listBackups).mock.calls.length;
    vi.mocked(listBackups).mockResolvedValue({ backups: [{ ...one, damaged: true }], problems: [] });
    await fireEvent.click(link);
    expect(await screen.findByText(why, { selector: '.alert-error' })).toBeTruthy();
    await vi.waitFor(() => expect(vi.mocked(listBackups).mock.calls.length).toBeGreaterThan(reads));
    expect(await screen.findByTestId('backup-damaged')).toBeTruthy();
  });
});
