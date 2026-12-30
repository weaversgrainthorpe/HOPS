import { describe, it, expect, vi, beforeEach } from 'vitest';
import fs from 'node:fs';

vi.mock('#lib/utils/api.ts', async (orig) => ({
  ...(await orig<typeof import('#lib/utils/api.ts')>()),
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
  checkBackupImages: vi.fn(async () => ({ missing: [] })),
  getAlsoAffected: vi.fn(async () => ({ otherSignIns: [], editing: [] })),
  getDatabaseCheck: vi.fn(async () => ({ running: false, last: null }))
}));
vi.mock('#lib/stores/config.ts', async (orig) => ({ ...(await orig<typeof import('#lib/stores/config.ts')>()), refreshServerNotices: vi.fn(async () => {}) }));
vi.mock('#lib/stores/editSession.ts', async (orig) => ({ ...(await orig<typeof import('#lib/stores/editSession.ts')>()), anyBeingEditedRefusal: vi.fn(() => '') }));
import { render, screen, fireEvent, within } from '@testing-library/svelte';
import BackupsPanel from './BackupsPanel.svelte';
import { listBackups, createBackup, previewBackupCleanup, pinBackup, checkBackupImages, withHttpStatus, type BackupRow, type BackupsAnswer } from '#lib/utils/api.ts';
import { toast } from '#lib/stores/toast.ts';
import { formatDate, backupTime } from '#lib/utils/dateTime.ts';
import type { BackupReason } from '#lib/generated/lists.ts';

// Task 187, review 1: the fixes, each named by its finding.

const at = (iso: string) => formatDate(iso, 'dateTime');
/** A backup's time: THE backup time, seconds always (owner 2026-12-05: "Minutes; seconds in logs and backups"). */
const bt = (iso: string) => backupTime(iso);
const b = (iso: string, reason: BackupReason, over: Partial<BackupRow> = {}): BackupRow => ({
  name: `hops-backup-${iso.slice(0, 19).replace('T', '_').replace(/:/g, '-')}Z_${reason}.db.gz`,
  size: 2048,
  createdAt: iso,
  reason,
  pinned: reason !== 'startup' && reason !== 'before-save',
  ...over
});

/** The list HOPS answers from now on: what a test sets, over an empty answer. */
const listed = (over: Partial<BackupsAnswer> = {}) =>
  vi.mocked(listBackups).mockResolvedValue({
    backups: [], problems: [], retention: { count: 100 }, leftovers: { oldFiles: [], backupFiles: [], pictureFiles: [] },
    pendingRestore: false, startupPending: false, runtime: { container: false, os: 'linux' }, ...over
  });

describe('BackupsPanel, review 1', () => {
  beforeEach(() => {
    vi.mocked(listBackups).mockReset();
  });

  it('F1: the list pages with the shared Pager (50 a page), never a scroll box', async () => {
    const many = Array.from({ length: 60 }, (_, i) => b(new Date(Date.UTC(2026, 10, 1, 0, i)).toISOString(), 'startup'));
    listed({ backups: many, problems: [], retention: { count: 100 } });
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
    const made = b('2026-11-25T06:00:00Z', 'by-you');
    const ok = vi.spyOn(toast, 'success');
    const warn = vi.spyOn(toast, 'warning');
    listed({ backups: [made], problems: [] });
    vi.mocked(createBackup).mockResolvedValueOnce({ success: true, name: made.name, path: made.name, message: '' });
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: 'Create backup' }));
    await vi.waitFor(() => expect(ok).toHaveBeenCalledWith(`Created the backup from ${bt(made.createdAt)}`));
    vi.mocked(createBackup).mockResolvedValueOnce({ success: true, name: made.name, path: made.name, message: '', unchecked: true });
    await fireEvent.click(screen.getByRole('button', { name: 'Create backup' }));
    await vi.waitFor(() => expect(warn).toHaveBeenCalled());
    const text = warn.mock.calls[0][0] as string;
    expect(text).toMatch(new RegExp(`^Created the backup from ${bt(made.createdAt)}, but HOPS couldn't check its database first`));
    expect(text).toContain('Settings › Database › Check database');
    expect(text).not.toContain('below');
    ok.mockRestore();
    warn.mockRestore();
  });

  it('F3: Clean up now says the approved keep sentence, true for a backup you made and unpinned', async () => {
    const mine = b('2026-01-01T00:00:00Z', 'by-you', { pinned: false });
    listed({ backups: [mine], problems: [], retention: { count: 3 }, cleanupDeletes: 1 });
    vi.mocked(previewBackupCleanup).mockResolvedValue({ deletions: [{ name: mine.name, createdAt: mine.createdAt, size: 1, why: 'older', reason: mine.reason }], retention: { count: 3 }, pictures: 0, picturesBytes: 0 });
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: /Clean up now/ }));
    const region = await screen.findByRole('region', { name: 'Clean up preview' });
    expect(region.querySelector('strong')?.textContent).toBe('This backup would be deleted, because HOPS keeps every backup you pin, plus your newest 3 others:');
    expect(region.textContent).not.toContain('automatic');
  });

  it('F7, owner 2026-12-05: every backup time has its seconds, always; two in the same second add what made them', async () => {
    const list = [
      b('2026-11-26T18:40:30Z', 'before-save'),
      b('2026-11-26T18:40:30Z', 'by-you'),
      b('2026-11-26T18:30:20Z', 'startup'),
      b('2026-11-26T18:30:05Z', 'startup')
    ];
    listed({ backups: list, problems: [] });
    render(BackupsPanel);
    const same = bt(list[0].createdAt);
    expect(same).toMatch(/18:40:30$/);
    expect(await screen.findByRole('button', { name: `Restore the backup from ${same} (Before a change)` })).toBeTruthy();
    expect(screen.getByRole('button', { name: `Restore the backup from ${same} (You made it)` })).toBeTruthy();
    // Each row's time has its seconds, whatever else is in the list (no "only when another shares the minute").
    for (const x of list) {
      expect(document.querySelector(`[data-backup-name="${x.name}"] .backup-when`)?.textContent?.trim()).toBe(bt(x.createdAt));
    }
    // Alone in its second: no kind in its name (the kind is on the row's second line).
    expect(screen.getByRole('button', { name: `Restore the backup from ${bt(list[2].createdAt)}` })).toBeTruthy();
    // The one Restore title follows.
    await fireEvent.click(screen.getByRole('button', { name: `Restore the backup from ${same} (Before a change)` }));
    expect(await screen.findByRole('dialog')).toHaveTextContent(`Restore the backup from ${same} (Before a change)?`);
  });

  // Layout review #14 (Task 5.A3b): an added backup whose file didn't say when it was made is named by when it was
  // added, in its buttons, its Restore question and the clean-up's list; never as made at that time.
  it('a backup with no known making time is named as added, never as from that time', async () => {
    const odd = b('2026-12-04T09:00:00Z', 'added', { addedAt: '2026-12-04T09:00:00Z', madeAtUnknown: true, pinned: false });
    listed({ backups: [odd], problems: [], retention: { count: 3 }, cleanupDeletes: 1 });
    vi.mocked(previewBackupCleanup).mockResolvedValue({ deletions: [{ name: odd.name, createdAt: odd.createdAt, madeAtUnknown: true, size: 2048, why: 'older', reason: 'added' }], retention: { count: 3 }, pictures: 0, picturesBytes: 0 });
    render(BackupsPanel);
    const t = bt(odd.createdAt);
    await fireEvent.click(await screen.findByRole('button', { name: `Restore the backup you added on ${t}` }));
    expect(await screen.findByRole('dialog')).toHaveTextContent(`Restore the backup you added on ${t}?`);
    expect(screen.queryByRole('button', { name: /^Restore the backup from / })).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: /Cancel/ }));
    await fireEvent.click(await screen.findByRole('button', { name: /Clean up now/ }));
    const region = await screen.findByRole('region', { name: 'Clean up preview' });
    expect(region.querySelector('li')?.textContent?.replace(/\s+/g, ' ').trim()).toBe(`Added from a file on ${t} (HOPS couldn't tell when it was made) · 2 KB`);
  });

  it('F13: the pin keeps one name, with pressed or not', async () => {
    const one = b('2026-11-26T18:40:30Z', 'by-you');
    const two = b('2026-11-25T18:40:30Z', 'startup');
    listed({ backups: [one, two], problems: [] });
    render(BackupsPanel);
    const pinned = await screen.findByRole('button', { name: `Pin the backup from ${bt(one.createdAt)}` });
    expect(pinned).toHaveAttribute('aria-pressed', 'true');
    expect(pinned).toHaveAttribute('title', 'Kept until you delete it. Click to unpin.');
    const unpinned = screen.getByRole('button', { name: `Pin the backup from ${bt(two.createdAt)}` });
    expect(unpinned).toHaveAttribute('aria-pressed', 'false');
    expect(unpinned).toHaveAttribute('title', 'Pin to keep it until you delete it.');
  });

  it('F21: unpinning names the number HOPS keeps (it is always in the list\'s answer)', async () => {
    const ok = vi.spyOn(toast, 'success');
    const one = b('2026-11-26T18:40:30Z', 'by-you');
    listed({ backups: [one], problems: [] });
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: /^Pin the backup from / }));
    await vi.waitFor(() => expect(pinBackup).toHaveBeenCalledWith(one.name, false));
    await vi.waitFor(() => expect(ok).toHaveBeenCalled());
    const text = ok.mock.calls[0][0] as string;
    expect(text).not.toMatch(/newest \./);
    expect(text).toBe(`Unpinned the backup from ${bt(one.createdAt)}. It now counts with the others, and HOPS deletes it in turn once it is older than your newest 100.`);
    ok.mockRestore();
  });

  it('F5: the file chooser takes a compressed backup (.gz) too', async () => {
    listed({ backups: [], problems: [] });
    render(BackupsPanel);
    const input = await screen.findByLabelText('Backup file to upload');
    expect(input.getAttribute('accept')).toContain('.gz');
  });

  it('F19: leftover temporary files HOPS couldn\'t remove are said', async () => {
    listed({
      backups: [b('2026-11-26T18:40:30Z', 'by-you')],
      problems: [{ kind: 'temp-files-left', at: '2026-11-26T18:00:00Z', reason: "HOPS couldn't remove the temporary files" }]
    });
    render(BackupsPanel);
    const p = await screen.findByText(/^HOPS couldn't remove the temporary files/);
    expect(p.textContent).toBe(`HOPS couldn't remove the temporary files (${at('2026-11-26T18:00:00Z')}).`);
    expect(within(p.closest('[role="alert"]') as HTMLElement).queryByText(/couldn't make/)).toBeNull();
  });
  it('R2-2: a Download refused as damaged says why, and the list is read again so the row shows it', async () => {
    const one = b('2026-11-26T18:40:30Z', 'by-you');
    const why = "This backup is damaged and can't be downloaded. It is marked in the list on Settings › Backups; delete it there.";
    listed({ backups: [one], problems: [] });
    vi.mocked(checkBackupImages).mockRejectedValueOnce(withHttpStatus(new Error(why), 422));
    render(BackupsPanel);
    const link = await screen.findByRole('link', { name: /^Download the backup from / });
    link.addEventListener('click', (e) => e.preventDefault()); // jsdom: no real download
    const reads = vi.mocked(listBackups).mock.calls.length;
    listed({ backups: [{ ...one, damaged: true }], problems: [] });
    await fireEvent.click(link);
    expect(await screen.findByText(why, { selector: '.alert-error' })).toBeTruthy();
    await vi.waitFor(() => expect(vi.mocked(listBackups).mock.calls.length).toBeGreaterThan(reads));
    expect(await screen.findByTestId('backup-damaged')).toBeTruthy();
  });

  // Task 9.01's review, finding 1: the link's own answer never reaches the page, so it asks again after the download.
  it.each(['nothing missing', "couldn't look"])('a Download that failed says why, in the words HOPS gave it (the question beside it: %s)', async (beside) => {
    const why = "Couldn't download the backup: HOPS couldn't make its download file. Check the disk HOPS keeps its data on has room.";
    listed({ backups: [b('2026-11-26T18:40:30Z', 'by-you')], problems: [] });
    vi.mocked(checkBackupImages).mockClear();
    vi.mocked(checkBackupImages).mockImplementation(async (_name: string, after?: boolean) => {
      if (after) throw withHttpStatus(new Error(why), 422);
      if (beside === "couldn't look") throw withHttpStatus(new Error("HOPS couldn't look in its pictures folder."), 500);
      return { missing: [] };
    });
    render(BackupsPanel);
    const link = await screen.findByRole('link', { name: /^Download the backup from / });
    link.addEventListener('click', (e) => e.preventDefault()); // jsdom: no real download
    await fireEvent.click(link);
    await vi.waitFor(() => expect(vi.mocked(checkBackupImages).mock.calls.map((c) => c[1] ?? false)).toEqual([false, true]), { timeout: 4000 });
    expect(await screen.findByText(why, { selector: '.alert-error' })).toBeTruthy();
    vi.mocked(checkBackupImages).mockImplementation(async () => ({ missing: [] }));
  });
});
