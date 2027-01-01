import { sizeText } from '#lib/backgrounds/backgroundManage.ts';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, it, expect, vi, beforeEach, onTestFinished } from 'vitest';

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
  discardPendingRestore: vi.fn(async () => {}),
  backupDownloadUrl: (n: string) => `/api/backups/${encodeURIComponent(n)}`,
  downloadBackupLeftover: vi.fn(),
  checkBackupImages: vi.fn(async () => ({ missing: [] })),
  deleteBackupLeftover: vi.fn(async () => {}),
  deleteOldFile: vi.fn(async () => {}),
  downloadOldFile: vi.fn(async () => new Blob(['png'])),
  deleteLeftoverPictures: vi.fn(async () => ({ deleted: 0, gone: 0, failed: [] })),
  restartHops: vi.fn(async () => ({ restarting: true, bootId: 'b2', message: '' })),
  getAlsoAffected: vi.fn(async () => ({ otherSignIns: [], editing: [] })),
  getHelperComputers: vi.fn(async () => []),
  // Check database is on Settings › Database (Task 172): the Backups page never asks for it.
  getDatabaseCheck: vi.fn(async () => ({ running: false, last: null })),
  startDatabaseCheck: vi.fn(),
  downloadDamagedCopy: vi.fn(async () => new Blob(['zip'])),
  deleteDamagedCopy: vi.fn(async () => {})
}));
vi.mock('#lib/utils/download.ts', async (orig) => ({ ...(await orig<typeof import('#lib/utils/download.ts')>()), downloadBlob: vi.fn() }));
// The Restart HOPS flow (restartHops.ts) is shared with Settings › Global settings: the waits are
// stubbed here, otherList (the wording) is the real one.
vi.mock('#lib/settings/restartHops.ts', async (orig) => ({
  ...(await orig<typeof import('#lib/settings/restartHops.ts')>()),
  waitForRestart: vi.fn(async () => ({ ok: true })),
  restartAndWait: vi.fn(async () => ({ ok: true })),
  openAfterRestart: vi.fn(),
  currentBootId: vi.fn(async () => 'b0'),
  waitWithoutBootId: vi.fn(async () => {})
}));
vi.mock('#lib/stores/confirmModal.ts', async () => {
  const { writable } = await import('svelte/store');
  return { confirm: vi.fn(async () => true), confirmModalState: writable({ isOpen: false, options: null, resolve: null }) };
});
vi.mock('#lib/stores/config.ts', async (orig) => ({ ...(await orig<typeof import('#lib/stores/config.ts')>()), refreshServerNotices: vi.fn(async () => {}) }));
vi.mock('#lib/stores/editSession.ts', async (orig) => ({ ...(await orig<typeof import('#lib/stores/editSession.ts')>()), anyBeingEditedRefusal: vi.fn(() => '') }));
import { tick } from 'svelte';
import { get } from 'svelte/store';
import { render, screen, fireEvent, within, cleanup } from '@testing-library/svelte';
import { waitForRestart, restartAndWait, openAfterRestart, waitWithoutBootId, currentBootId, NOT_ANSWERED_TEXT, UPDATING_LONG_TEXT } from '#lib/settings/restartHops.ts';
import BackupsPanel from './BackupsPanel.svelte';
import { downloadBackupLeftover, getAlsoAffected, getHelperComputers, restartHops, listBackups, restoreBackup, uploadBackup, previewBackupCleanup, confirmBackupCleanup, discardPendingRestore, checkBackupImages, deleteBackup, deleteBackupLeftover, deleteLeftoverPictures, deleteOldFile, downloadOldFile, type BackupsAnswer, type BackupRow } from '#lib/utils/api.ts';
import { confirm, confirmModalState } from '#lib/stores/confirmModal.ts';
import { toast } from '#lib/stores/toast.ts';
import { SIGNED_OUT_TEXT } from '#lib/utils/errors.ts';
import { anyBeingEditedRefusal } from '#lib/stores/editSession.ts';
import { downloadDamagedCopy, withHttpStatus } from '#lib/utils/api.ts';
import { downloadBlob } from '#lib/utils/download.ts';
import { formatDate, backupTime } from '#lib/utils/dateTime.ts';
import { BackupAlreadyHadError } from '#lib/utils/backupRetention.ts';
import type { Computer } from '#lib/helper/computers.ts';

const backup: BackupRow = { name: 'hops-backup-2026-10-25_10-00-00_manual.db', size: 2048, createdAt: '2026-10-25T10:00:00Z', reason: 'by-you', pinned: false };

/** HOPS's answer to the list (GET /api/backups), with what a test sets over an empty one. */
const answer = (over: Partial<BackupsAnswer> = {}): BackupsAnswer => ({
  backups: [], problems: [], retention: { count: 100 }, leftovers: { oldFiles: [], backupFiles: [], pictureFiles: [] },
  pendingRestore: false, startupPending: false, runtime: { container: false, os: 'linux' }, ...over
});
/** The list HOPS answers from now on. */
const listed = (over: Partial<BackupsAnswer> = {}) => vi.mocked(listBackups).mockResolvedValue(answer(over));
const pictureFile = (i: number) => ({ name: `${String(i).padStart(64, 'a')}.png`, size: 2048 });

// A row's Restore, by the page's name for a backup (Task 187: its date and time).
const ROW_RESTORE = /^Restore the backup from /;

/** Restore from the row: the dialog asks for the new admin password twice (Task 187), then Restore. */
async function chooseRestore(password = 'restored-pass', row: RegExp = ROW_RESTORE) {
  await fireEvent.click(await screen.findByRole('button', { name: row }));
  const dialog = await screen.findByRole('dialog');
  await fireEvent.input(within(dialog).getByLabelText('New admin password'), { target: { value: password } });
  await fireEvent.input(within(dialog).getByLabelText('Confirm new admin password'), { target: { value: password } });
  await fireEvent.click(within(dialog).getByRole('button', { name: 'Restore' }));
}

describe('BackupsPanel', () => {
  beforeEach(() => {
    listed({ backups: [backup], problems: [] });
    vi.restoreAllMocks();
    vi.spyOn(toast, 'success');
  });

  it('shows the server\'s reason in the dialog when a restore is refused', async () => {
    vi.mocked(restoreBackup).mockRejectedValue(new Error("Couldn't take a safety backup first, so nothing was restored: disk full"));
    render(BackupsPanel);
    await chooseRestore();
    const alert = await screen.findByText("Couldn't take a safety backup first, so nothing was restored: disk full", { selector: '.alert-error' });
    expect(alert.closest('[role="alert"]')).toBeTruthy();
  });

  // Task 9.45: this page has gone (Settings asks for the password), so the toast says what wasn't done.
  it('signed out meanwhile: the toast says the restore was not done, not only that you were signed out', async () => {
    const said = vi.spyOn(toast, 'error');
    vi.mocked(restoreBackup).mockRejectedValueOnce(new Error(SIGNED_OUT_TEXT));
    render(BackupsPanel);
    await chooseRestore();
    await vi.waitFor(() => expect(said).toHaveBeenCalledExactlyOnceWith("Couldn't restore the backup: You were signed out."));
    said.mockRestore();
  });

  it('a dashboard being edited (open edit session or parked draft): Restore is refused with the reason, nothing sent (audit #4)', async () => {
    vi.mocked(restoreBackup).mockClear();
    const why = 'Not restored: "Home" is being edited in another tab or window of this browser. Save or discard any changes there and leave edit mode there (click the pencil in the top bar), then restore the backup.';
    vi.mocked(anyBeingEditedRefusal).mockReturnValue(why);
    try {
      render(BackupsPanel);
      await fireEvent.click(await screen.findByRole('button', { name: ROW_RESTORE }));
      const alert = await screen.findByText(why, { selector: '.alert-error' });
      expect(alert.closest('[role="alert"]')).toBeTruthy();
      expect(screen.queryByRole('dialog')).toBeNull();
      expect(restoreBackup).not.toHaveBeenCalled();
      expect(anyBeingEditedRefusal).toHaveBeenCalledWith('Not restored', 'restore the backup');
    } finally {
      vi.mocked(anyBeingEditedRefusal).mockReturnValue('');
    }
  });

  it('the Restore dialog opens at once with its "Also affected" line being checked (owner: "Also affected")', async () => {
    // The server never answers: the dialog still opens at once, the line saying it is checking.
    vi.mocked(getAlsoAffected).mockImplementationOnce(() => new Promise(() => {}));
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: ROW_RESTORE }));
    expect(await screen.findByTestId('restore-also-affected')).toHaveTextContent('Checking who else is affected…');
    expect(getAlsoAffected).toHaveBeenCalled();
  });

  // Task 9.64 (owner, 2027-01-01): said when it can matter: computers are paired, or HOPS couldn't tell.
  it('the Restore dialog says what happens to the computers, unless none is paired', async () => {
    const words = 'The computers in Settings › HOPS helpers go back to how they were in this backup too. One you added since has to be added again.';
    const open = async () => {
      render(BackupsPanel);
      await fireEvent.click(await screen.findByRole('button', { name: ROW_RESTORE }));
      return screen.findByRole('dialog');
    };
    // None paired: gone once HOPS has said so.
    let dialog = await open();
    await vi.waitFor(() => expect(dialog).not.toHaveTextContent('HOPS helpers'));
    cleanup();
    vi.mocked(getHelperComputers).mockResolvedValueOnce([{ id: 'a', name: 'Media' } as Computer]);
    dialog = await open();
    await tick();
    expect(dialog).toHaveTextContent(`the list of backups and their pins stays as it is. ${words} HOPS first makes a safety backup`);
    cleanup();
    vi.mocked(getHelperComputers).mockRejectedValueOnce(new Error("HOPS couldn't read its list of computers."));
    dialog = await open();
    await tick();
    expect(dialog).toHaveTextContent(words);
    cleanup();
    vi.mocked(getHelperComputers).mockImplementationOnce(() => new Promise(() => {}));
    expect(await open()).toHaveTextContent(words);
  });

  // Task 187 (owner, 2026-11-27): a backup never holds the password; the Restore dialog asks for a new one.
  it('the Restore dialog asks for the new admin password twice, and sends it with the restore', async () => {
    vi.mocked(restoreBackup).mockClear();
    vi.mocked(restoreBackup).mockRejectedValueOnce(new Error('stop here'));
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: ROW_RESTORE }));
    const dialog = await screen.findByRole('dialog');
    expect(dialog).toHaveTextContent(/^Restore the backup from .+\?/);
    expect(dialog).toHaveTextContent('Every dashboard and setting goes back to how it was in this backup, but HOPS stays at the address it has now: Port HOPS answers on and Listen on (Settings › Global settings) don\'t change. Icons and backgrounds you added since stay in your lists on Settings › Icons and Settings › Backgrounds, and the list of backups and their pins stays as it is. HOPS first makes a safety backup of how things are now, then restarts. Everyone is signed out.');
    expect(dialog).toHaveTextContent('A backup never holds the admin password, so choose the password to sign in with afterwards.');
    const restore = within(dialog).getByRole('button', { name: 'Restore' });
    // Dimmed until both boxes are filled and match, with the shared password rules.
    expect(restore).toBeDisabled();
    expect(restore).toHaveAttribute('title', 'Type the new admin password in New admin password and in Confirm new admin password first.');
    await fireEvent.input(within(dialog).getByLabelText('New admin password'), { target: { value: 'short' } });
    expect(dialog).toHaveTextContent(/at least 8 characters/);
    await fireEvent.input(within(dialog).getByLabelText('New admin password'), { target: { value: 'restored-pass' } });
    await fireEvent.input(within(dialog).getByLabelText('Confirm new admin password'), { target: { value: 'restored-pasX' } });
    expect(dialog).toHaveTextContent('The passwords do not match.');
    expect(restore).toBeDisabled();
    await fireEvent.input(within(dialog).getByLabelText('Confirm new admin password'), { target: { value: 'restored-pass' } });
    expect(restore).not.toBeDisabled();
    await fireEvent.click(restore);
    await vi.waitFor(() => expect(restoreBackup).toHaveBeenCalledWith(backup.name, 'restored-pass'));
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('Cancel in the Restore dialog restores nothing', async () => {
    vi.mocked(restoreBackup).mockClear();
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: ROW_RESTORE }));
    await fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Cancel' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(restoreBackup).not.toHaveBeenCalled();
  });

  it('shows a backup problem from the list as an alert', async () => {
    listed({
      backups: [backup],
      problems: [{ kind: 'backup-failed', trigger: 'startup', at: '2026-10-25T09:00:00Z', reason: 'permission denied' }]
    });
    render(BackupsPanel);
    expect(await screen.findByText(/HOPS couldn't make its start-up backup .*permission denied/)).toBeTruthy();
  });

  // Review R26-3 (owner, 2026-12-08: "failure technical details should go"): a backup refused because the database is
  // damaged says so, with no brackets of what SQLite's check found (that is in HOPS's log).
  it('a backup refused because the database is damaged: no brackets of the check\'s words', async () => {
    listed({
      backups: [backup],
      problems: [{ kind: 'backup-refused-damaged', trigger: 'startup', at: '2026-10-25T09:00:00Z', reason: '' }]
    });
    render(BackupsPanel);
    const line = await screen.findByText(/wasn't made .*because HOPS's database is damaged/);
    expect(line.textContent).toMatch(/because HOPS's database is damaged\. HOPS kept every older backup\./);
    expect(line.textContent).not.toContain('()');
  });

  it("Task 162 L2: the listing's own problem shows as the server words it, as an alert", async () => {
    const none = "There are no backups, though HOPS takes one every time it starts and before each change to your dashboards. If you didn't delete them all, check that its backups folder is still in its data folder.";
    listed({
      backups: [],
      problems: [{ kind: 'no-backups', at: '2026-10-25T09:00:00Z', reason: none }]
    });
    render(BackupsPanel);
    expect((await screen.findByText(none)).closest('[role="alert"]')).toBeTruthy();
  });

  // Task 7.30: a Global setting's Save makes no backup, so nothing here says "before every save".
  it('with no backups yet, says when HOPS takes one', async () => {
    listed({ backups: [], problems: [] });
    render(BackupsPanel);
    expect(
      await screen.findByText('No backups yet. HOPS takes one when it starts and before each change to your dashboards; use the buttons above to create one, or to add one from a file, now.')
    ).toBeTruthy();
  });

  it('Task 162 Q2: while the start-up backup is being made, says so, never "No backups yet"', async () => {
    listed({ backups: [], problems: [], startupPending: true, startupPendingSince: new Date().toISOString() });
    render(BackupsPanel);
    expect(await screen.findByText('HOPS is making a backup now (the one it takes at start-up)… Reload this page in a moment to see it.')).toBeTruthy();
    expect(screen.queryByText(/No backups yet/)).toBeNull();
    expect(screen.queryByText(/There are no backups/)).toBeNull();
  });

  it('Task 162 follow-up: a start-up backup still running after a few minutes says since when, and where to look', async () => {
    const since = new Date(Date.now() - 10 * 60 * 1000).toISOString();
    listed({ backups: [], problems: [], startupPending: true, startupPendingSince: since, startupPendingLate: true });
    render(BackupsPanel);
    // Review R27-3: a real step, then the one report request (IF_IT_KEEPS_HAPPENING), never written out by hand.
    const text = await screen.findByText(/^HOPS has been making a backup \(the one it takes at start-up\) since .+\. Reload this page in a few minutes; if it keeps happening, please report it in About HOPS \(the ⓘ in the top bar, or in its ☰ menu\) › Report issue, with what Settings › Logs shows \(until HOPS next restarts\)\.$/);
    expect(text).toBeTruthy();
  });

  it("Task 170: whether it is late is HOPS's to say, never this browser's clock against HOPS's", async () => {
    // This browser's clock is an hour ahead of HOPS's: the start looks an hour old here, but HOPS says it isn't late.
    const since = new Date(Date.now() - 60 * 60 * 1000).toISOString();
    listed({ backups: [], problems: [], startupPending: true, startupPendingSince: since });
    render(BackupsPanel);
    expect(await screen.findByText('HOPS is making a backup now (the one it takes at start-up)… Reload this page in a moment to see it.')).toBeTruthy();
  });

  // Task 187: the owner-approved page top, every line in one look, and a pin on every row.
  it('the page top says what a backup holds, when HOPS takes one, Download, the keep rule and Add a backup from a file', async () => {
    listed({ backups: [backup], problems: [], retention: { count: 7 } });
    render(BackupsPanel);
    const line = await screen.findByTestId('backup-retention');
    expect(line).toHaveTextContent('HOPS keeps every backup you pin, plus your newest 7 others. Change 7 in Settings › Global settings › Backups.');
    expect(screen.getByRole('link', { name: 'Settings › Global settings › Backups' })).toHaveAttribute('href', '/settings/global#backups');
    const intro = line.closest('.lede')!;
    expect(intro).toHaveTextContent(
      'A backup holds your dashboards, tabs, folders and tiles, your icons and backgrounds and their categories, Discovery and its categories, and every Global setting. It never holds the admin password, who is signed in, or the theme (each browser keeps its own).'
    );
    expect(intro).toHaveTextContent("HOPS takes a backup when it starts, before each change to your dashboards, icons, backgrounds, detectors or categories (saving a Global setting doesn't make one), and before an upgrade, a restore or a factory reset.");
    expect(intro).toHaveTextContent(
      "Clicking the down-arrow button (Download) on a backup's row gives one file with the backup and every icon and background you added, whether or not a tile uses it. It holds any password or key you typed into a tile's address, and isn't encrypted: keep it somewhere private, away from the HOPS computer."
    );
    // What went (Task 187): none of the old, confusing words.
    expect(document.body.textContent).not.toMatch(/scrambled|never holds a sign-in|kept until you delete it"|alone fill|pictures you deleted \(/);
    expect(screen.getByRole('link', { name: /^Download the backup from / })).toHaveAttribute('href', `/api/backups/${backup.name}`);
    // Task 8.74: every picture you added is in the file, not only the ones a tile uses.
    expect(screen.getByRole('link', { name: /^Download the backup from / })).toHaveAttribute('title', 'Download, with every icon and background you added');
  });

  it('each row: its date, what made it, its size, and a pin that says what it does', async () => {
    listed({
      backups: [
        { ...backup, reason: 'by-you', pinned: true },
        { ...backup, name: 'hops-backup-2026-10-24_09-00-00Z_startup.db.gz', createdAt: '2026-10-24T09:00:00Z', reason: 'startup', pinned: false, size: 1536 }
      ],
      problems: [],
      retention: { count: 7 }
    });
    render(BackupsPanel);
    // One name for the pin, its state in aria-pressed (review F13).
    const pinned = await screen.findByRole('button', { name: /^Pin the backup from /, pressed: true });
    expect(pinned).toHaveAttribute('aria-pressed', 'true');
    expect(pinned).toHaveAttribute('title', 'Kept until you delete it. Click to unpin.');
    const unpinned = screen.getByRole('button', { name: /^Pin the backup from /, pressed: false });
    expect(unpinned).toHaveAttribute('aria-pressed', 'false');
    expect(unpinned).toHaveAttribute('title', 'Pin to keep it until you delete it.');
    expect(document.body.textContent).toContain('You made it · 2 KB');
    expect(document.body.textContent).toContain('When HOPS started · 2 KB');
    expect(document.body.textContent).not.toContain('hops-backup-2026-10-24'); // the file name is only the hover text
  });

  it('pinning and unpinning say what it means, and the list is read again', async () => {
    const { pinBackup } = await import('#lib/utils/api.ts');
    const ok = vi.spyOn(toast, 'success');
    listed({ backups: [{ ...backup, reason: 'startup', pinned: false }], problems: [], retention: { count: 7 } });
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: /^Pin the backup from / }));
    await vi.waitFor(() => expect(pinBackup).toHaveBeenCalledWith(backup.name, true));
    await vi.waitFor(() => expect(ok).toHaveBeenCalledWith(expect.stringMatching(/^Pinned the backup from .+\. HOPS keeps it until you delete it\.$/)));
    listed({ backups: [{ ...backup, reason: 'by-you', pinned: true }], problems: [], retention: { count: 7 } });
    await fireEvent.click(await screen.findByRole('button', { name: /^Pin the backup from / }));
    listed({ backups: [{ ...backup, reason: 'by-you', pinned: true }], problems: [], retention: { count: 7 } });
    ok.mockRestore();
  });

  // Owner checkpoint 2026-12-05: "they are not pinned" / "pin icon does not change". A pinned backup says so in
  // words on its row (the tag beside the name, as Settings › Global settings' "Default (…)" and the detectors' "Off"),
  // and the pin's pressed look is the shared pressed chip's.
  it('a pinned backup says "Pinned" on its row; an unpinned one says nothing of the kind', async () => {
    listed({
      backups: [
        { ...backup, reason: 'by-you', pinned: true },
        { ...backup, name: 'hops-backup-2026-10-24_09-00-00Z_startup.db.gz', createdAt: '2026-10-24T09:00:00Z', reason: 'startup', pinned: false }
      ]
    });
    render(BackupsPanel);
    const tags = await screen.findAllByTestId('backup-pinned');
    expect(tags).toHaveLength(1);
    expect(tags[0]).toHaveTextContent(/^Pinned$/);
    expect(tags[0]).toHaveClass('badge', 'badge--info', 'badge--pill');
    expect(tags[0].closest('[data-backup-name]')).toHaveAttribute('data-backup-name', backup.name);
    expect(document.querySelector('[data-backup-name="hops-backup-2026-10-24_09-00-00Z_startup.db.gz"] [data-testid="backup-pinned"]')).toBeNull();
  });

  it("the pin's pressed look is the shared pressed chip's (app.css), not only a filled icon", () => {
    const css = readFileSync(resolve(process.cwd(), 'src/app.css'), 'utf8');
    const rule = css.match(/([^{}]*)\{\s*background: var\(--accent-solid\);\s*border-color: var\(--accent-solid\);\s*color: var\(--on-accent\);\s*\}/);
    expect(rule?.[1]).toContain(".filter-toggles button[aria-pressed='true']");
    expect(rule?.[1]).toContain(".btn-icon.pin[aria-pressed='true']");
  });

  for (const fails of [false, true]) {
    it(`after a pin that ${fails ? 'fails' : 'HOPS did not keep'}, the row shows the state HOPS reloaded, never the hoped-for one`, async () => {
      const { pinBackup } = await import('#lib/utils/api.ts');
      if (fails) vi.mocked(pinBackup).mockRejectedValueOnce(new Error('the disk is full'));
      listed({ backups: [{ ...backup, reason: 'startup', pinned: false }] });
      render(BackupsPanel);
      const button = await screen.findByRole('button', { name: /^Pin the backup from /, pressed: false });
      const reads = vi.mocked(listBackups).mock.calls.length;
      await fireEvent.click(button);
      await vi.waitFor(() => expect(pinBackup).toHaveBeenCalled());
      await vi.waitFor(() => expect(vi.mocked(listBackups).mock.calls.length).toBe(reads + 1));
      expect(await screen.findByRole('button', { name: /^Pin the backup from /, pressed: false })).toBeTruthy();
      expect(screen.queryByTestId('backup-pinned')).toBeNull();
    });
  }

  // Owner 2026-12-05: "Minutes; seconds in logs and backups". Every backup time on the page has its seconds (rows,
  // an added backup's line, a damaged copy, Clean up now's list); the page's other moments (a problem's) don't.
  it('every backup time on the page has its seconds, and no other moment on it does', async () => {
    const hhmmss = /\b\d{2}:\d{2}:\d{2}\b/g;
    listed({
      backups: [
        { ...backup, name: 'hops-backup-2026-10-25_10-00-07Z_by-you.db.gz', createdAt: '2026-10-25T10:00:07Z', pinned: true },
        { ...backup, name: 'hops-backup-2026-10-24_09-00-05Z_added.db.gz', createdAt: '2026-10-24T09:00:05Z', reason: 'added', addedAt: '2026-12-04T09:00:09Z' },
        { ...backup, name: 'hops-backup-2026-10-23_09-00-03Z_startup.db.gz', createdAt: '2026-10-23T09:00:03Z', reason: 'startup' }
      ],
      damagedCopies: [{ name: 'hops-damaged-1', size: 10, createdAt: '2026-10-22T08:00:04Z' }],
      problems: [{ kind: 'backup-failed', trigger: 'startup', at: '2026-10-21T07:00:06Z', reason: 'the disk is full' }]
    });
    vi.mocked(previewBackupCleanup).mockResolvedValueOnce({
      deletions: [{ name: 'hops-backup-2026-10-23_09-00-03Z_startup.db.gz', why: 'older', reason: 'startup', createdAt: '2026-10-23T09:00:03Z', size: 2048 }],
      pictures: 0, picturesBytes: 0
    } as never);
    render(BackupsPanel);
    await screen.findAllByTestId('backup-pinned');
    const rows = [...document.querySelectorAll('.backup-list')].map((l) => l.textContent ?? '').join(' ');
    expect(rows.match(hhmmss)).toEqual(['10:00:07', '09:00:05', '09:00:09', '09:00:03', '08:00:04'].sort((a, b) => rows.indexOf(a) - rows.indexOf(b)));
    expect(rows.replace(hhmmss, '').match(/\b\d{2}:\d{2}\b/g)).toBeNull();
    // A problem's moment is not a backup's time: to the minute.
    const problem = document.querySelector('[data-problem-kind="backup-failed"]')!.textContent ?? '';
    expect(problem).toContain(formatDate('2026-10-21T07:00:06Z', 'dateTime'));
    expect(problem.match(hhmmss)).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: 'Clean up now' }));
    const region = await screen.findByRole('region', { name: 'Clean up preview' });
    expect(region.querySelector('li')?.textContent).toContain(backupTime('2026-10-23T09:00:03Z'));
  });

  // Owner 2026-12-05: a message about a backup names it by its time to the second (and what made it), never its file.
  it.each([[2, 'the other 2 were deleted'], [1, 'the other one was deleted']])('old backups a clean-up couldn\'t delete are named by their time to the second and what made them, never by file (%i more deleted)', async (count, others) => {
    listed({
      backups: [backup],
      problems: [{
        kind: 'rotation-failed', at: '2026-10-26T07:00:06Z', reason: 'the old backup made at 25 Oct 2026 10:00:07 GMT (x) couldn\'t be deleted', count,
        backups: [{ createdAt: '2026-10-24T09:00:05Z', reason: 'startup', why: "HOPS isn't allowed to change its backups folder" }]
      }]
    });
    render(BackupsPanel);
    const p = await screen.findByText(/^Old backups couldn't be deleted/);
    expect(p.textContent).toBe(
      `Old backups couldn't be deleted (${formatDate('2026-10-26T07:00:06Z', 'dateTime')}): the backup from ${backupTime('2026-10-24T09:00:05Z')} (When HOPS started): HOPS isn't allowed to change its backups folder; ${others}`
    );
  });

  it('a clean-up that deleted one old backup and not another says "the other one was deleted"', async () => {
    listed({
      backups: [backup],
      problems: [{ kind: 'rotation-failed', at: '2026-10-26T07:00:06Z', reason: '', count: 1,
        backups: [{ createdAt: '2026-10-24T09:00:05Z', reason: 'startup', why: "HOPS isn't allowed to change its backups folder" }] }]
    });
    render(BackupsPanel);
    const p = await screen.findByText(/^Old backups couldn't be deleted/);
    expect(p.textContent).toMatch(/its backups folder; the other one was deleted$/);
  });

  // The backup before a save is made before HOPS knows whether the save is accepted, so nothing here says it was saved.
  it('a backup before a save that was not made never says that the save went through', async () => {
    listed({
      backups: [backup],
      problems: [
        { kind: 'backup-skipped-busy', trigger: 'before-save', at: '2026-12-05T09:00:01Z', reason: 'another backup was still being made after 10 seconds' },
        { kind: 'backup-refused-damaged', trigger: 'before-save', at: '2026-12-05T09:00:01Z', reason: '' }
      ]
    });
    render(BackupsPanel);
    const at = formatDate('2026-12-05T09:00:01Z', 'dateTime');
    expect((await screen.findByText(/^HOPS didn't make a backup before a save/)).textContent).toBe(
      `HOPS didn't make a backup before a save (${at}): another backup was still being made after 10 seconds. The next save makes one.`);
    expect(screen.getByText(/because HOPS's database is damaged/).textContent).toContain(
      `The backup HOPS takes before each save wasn't made (${at}), because HOPS's database is damaged.`);
  });

  // Review R1 (round 3): a restore's notice on this page says its moment once, through the one formatter (the
  // backup's with its seconds), after HOPS's words, which name none.
  it('a restore that was interrupted or failed says its moment once, in the Date and time style', async () => {
    listed({
      backups: [backup],
      problems: [
        { kind: 'restore-recovered', at: '2026-12-05T09:00:01Z', reason: 'A restore was interrupted, so HOPS undid it when it started again: your data is as it was before the restore. Try the restore again on Settings › Backups' },
        { kind: 'restore-failed', at: '2026-12-05T09:30:00Z', backupAt: '2026-12-04T08:00:02Z', reason: 'HOPS couldn\'t put it in place of today\'s data. HOPS is still running on the data it had before' }
      ]
    });
    render(BackupsPanel);
    const recovered = await screen.findByText(/^A restore was interrupted/);
    expect(recovered.textContent).toBe(
      `A restore was interrupted, so HOPS undid it when it started again: your data is as it was before the restore. Try the restore again on Settings › Backups (${formatDate('2026-12-05T09:00:01Z', 'dateTime')}).`);
    const failed = document.querySelector('[data-problem-kind="restore-failed"]')!.textContent!;
    expect(failed).toContain(`Couldn't restore the backup from ${backupTime('2026-12-04T08:00:02Z')} when HOPS restarted (${formatDate('2026-12-05T09:30:00Z', 'dateTime')}): `);
    for (const row of [recovered.textContent!, failed]) {
      expect(row.match(/\b\d{2}:\d{2}\b/g)?.length ?? 0).toBeLessThanOrEqual(row === failed ? 2 : 1);
      expect(row).not.toMatch(/UTC|GMT|\{when\}/);
    }
  });

  it('Clean up now that couldn\'t delete a backup names it by its time to the second and what made it', async () => {
    const { confirmBackupCleanup: real } = await vi.importActual<typeof import('#lib/utils/api.ts')>('#lib/utils/api.ts');
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(JSON.stringify({
      deleted: ['a'], pictures: 0, error: "Some old backups couldn't be deleted: couldn't delete the old backup made at 24 Oct 2026 09:00:05 GMT (x)",
      failed: [{ createdAt: '2026-10-24T09:00:05Z', reason: 'before-save', why: 'the disk wouldn\'t let HOPS delete it' }]
    }), { status: 200, headers: { 'Content-Type': 'application/json' } }));
    await expect(real(['b'])).rejects.toThrow(
      `Some old backups couldn't be deleted: the backup from ${backupTime('2026-10-24T09:00:05Z')} (Before a change): the disk wouldn't let HOPS delete it. Delete it on Settings › Backups (1 deleted)`
    );
    fetchMock.mockRestore();
  });

  // Owner 2026-12-05: "Refuse, name the existing one". The page names it as it names a backup (its time to the
  // second, what made it), in the one sentence, with nothing before it.
  it('Add a backup from a file of a backup HOPS already has says so, naming that backup', async () => {
    const real = await vi.importActual<typeof import('#lib/utils/api.ts')>('#lib/utils/api.ts');
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockImplementation(async (url) =>
      String(url).includes('upload-limits')
        ? new Response(JSON.stringify({ backup: 1e9 }), { status: 200 })
        : new Response(JSON.stringify({
            error: 'HOPS already has this backup, made at 5 Dec 2026 06:23:11 GMT. Nothing was added.', status: 409,
            existing: { name: 'one', createdAt: '2026-12-05T06:23:11Z', reason: 'by-you' }
          }), { status: 409, headers: { 'Content-Type': 'application/json' } })
    );
    const err = await real.uploadBackup(new File(['x'], 'renamed.zip')).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(BackupAlreadyHadError);
    expect((err as BackupAlreadyHadError).existing).toEqual({ name: 'one', createdAt: '2026-12-05T06:23:11Z', reason: 'by-you' });
    fetchMock.mockRestore();
    // Two rows that would read the same: each says which it is, and so does the message (Task 5.B1b, U2, S10).
    const twin = { ...backup, createdAt: '2026-12-05T06:23:11Z' };
    listed({ backups: [{ ...twin, name: 'two' }, { ...twin, name: 'one' }], problems: [] });
    vi.mocked(uploadBackup).mockRejectedValueOnce(err);
    const [bad, info] = [vi.spyOn(toast, 'error'), vi.spyOn(toast, 'info')];
    bad.mockClear();
    render(BackupsPanel);
    const input = await screen.findByLabelText('Backup file to upload');
    await fireEvent.change(input, { target: { files: [new File(['x'], 'renamed.zip')] } });
    const words = 'HOPS already has this backup, so there is nothing to do and nothing was added. In the list of backups on this ' +
      `page it is the one from ${backupTime('2026-12-05T06:23:11Z')} (You made it, 1 of 2 made in that second).`;
    const said = await screen.findByTestId('backup-already-had');
    expect(said).toHaveTextContent(words);
    expect(said).toHaveAttribute('role', 'status');
    expect(info).toHaveBeenCalledWith(words);
    expect(bad).not.toHaveBeenCalled();
    expect(document.querySelector('.alert-error')).toBeNull();
    expect(screen.getAllByTestId('backup-same-second').map((e) => e.textContent)).toEqual(['· 2 of 2 made in that second', '· 1 of 2 made in that second']);
    expect(screen.getByRole('button', { name: /^Restore the backup from .*\(You made it, 1 of 2 made in that second\)$/ })).toBeTruthy();
  });

  it('a pin that fails says so, never shown as done', async () => {
    const { pinBackup } = await import('#lib/utils/api.ts');
    vi.mocked(pinBackup).mockRejectedValueOnce(new Error('the disk is full'));
    listed({ backups: [{ ...backup, reason: 'startup', pinned: false }], problems: [] });
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: /^Pin the backup from / }));
    expect(await screen.findByText("Couldn't pin the backup: the disk is full", { selector: '.alert-error' })).toBeTruthy();
  });

  it('a damaged backup says so on its row; Restore and Download are dimmed, Delete still works', async () => {
    listed({ backups: [{ ...backup, reason: 'startup', damaged: true }], problems: [] });
    render(BackupsPanel);
    expect((await screen.findByTestId('backup-damaged')).textContent).toContain("This backup is damaged and can't be restored.");
    expect(screen.getByRole('button', { name: ROW_RESTORE })).toBeDisabled();
    expect(screen.getByRole('button', { name: /^Download the backup from / })).toBeDisabled();
    expect(screen.queryByRole('link', { name: /^Download/ })).toBeNull();
    expect(screen.getByRole('button', { name: /^Delete the backup from / })).not.toBeDisabled();
  });

  it('Clean up now shows only when it would delete something (or HOPS couldn\'t tell)', async () => {
    for (const [cleanupDeletes, shown] of [[0, false], [2, true], [undefined, true]] as const) {
      listed({ backups: [backup], problems: [], ...(cleanupDeletes === undefined ? {} : { cleanupDeletes }) });
      const { unmount } = render(BackupsPanel);
      await screen.findByRole('button', { name: ROW_RESTORE });
      expect(!!screen.queryByRole('button', { name: /Clean up now/ })).toBe(shown);
      unmount();
    }
  });

  it('Clean up now previews what would be deleted, the pictures that go with it, and deletes only after confirming', async () => {
    listed({ backups: [backup], problems: [], retention: { count: 3 }, cleanupDeletes: 1 });
    vi.mocked(previewBackupCleanup).mockResolvedValue({
      deletions: [{ name: 'hops-backup-2026-01-01_00-00-00_startup.db', createdAt: '2026-01-01T00:00:00Z', size: 1, why: 'older', reason: 'startup' }],
      retention: { count: 3 }, pictures: 2, picturesBytes: 1782579 + 2048
    });
    vi.mocked(confirmBackupCleanup).mockResolvedValue({ deleted: ['hops-backup-2026-01-01_00-00-00_startup.db'], pictures: 2 });
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: /Clean up now/ }));
    const region = await screen.findByRole('region', { name: 'Clean up preview' });
    expect(region.querySelector('strong')?.textContent).toBe('This backup would be deleted, because HOPS keeps every backup you pin, plus your newest 3 others:');
    expect(region).toHaveTextContent(/· When HOPS started · 1 byte(?!s)/);
    expect(region).toHaveTextContent('2 pictures you deleted (1.7 MB) would go with it, because no other backup uses them.');
    expect(region).toHaveTextContent('When you delete an icon or a background that a backup uses, HOPS keeps its file, so restoring that backup brings it back. Pinned backups are never deleted.');
    expect(confirmBackupCleanup).not.toHaveBeenCalled();
    await fireEvent.click(screen.getByRole('button', { name: 'Delete it' }));
    expect(confirmBackupCleanup).toHaveBeenCalledWith(['hops-backup-2026-01-01_00-00-00_startup.db']);
    // B13: the done toast says the pictures that went with them too.
    await vi.waitFor(() => expect(toast.success).toHaveBeenCalledWith('Deleted 1 backup and 2 pictures only they used'));
  });

  it("Clean up now says when the picture clean-up after it couldn't finish (S13), and keeps it on screen", async () => {
    listed({ backups: [backup], problems: [], retention: { count: 3 }, cleanupDeletes: 1 });
    vi.mocked(previewBackupCleanup).mockResolvedValue({
      deletions: [{ name: 'hops-backup-2026-01-01_00-00-00_startup.db', createdAt: '2026-01-01T00:00:00Z', size: 1, why: 'older', reason: 'startup' }],
      retention: { count: 3 }, pictures: 0, picturesBytes: 0
    });
    const warning = "The 1 backups were deleted, but HOPS couldn't delete 1 picture file only they needed.";
    vi.mocked(confirmBackupCleanup).mockResolvedValue({ deleted: ['hops-backup-2026-01-01_00-00-00_startup.db'], pictures: 0, warning });
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: /Clean up now/ }));
    await fireEvent.click(await screen.findByRole('button', { name: 'Delete it' }));
    await vi.waitFor(() => expect(toast.success).toHaveBeenCalledWith('Deleted 1 backup'));
    expect((await screen.findByText(warning)).closest('[role="alert"]')).toBeTruthy();
  });

  it("Clean up now's preview says when HOPS couldn't tell which pictures go, never shown as none", async () => {
    listed({ backups: [backup], problems: [], retention: { count: 3 }, cleanupDeletes: 1 });
    vi.mocked(previewBackupCleanup).mockResolvedValue({
      deletions: [{ name: 'hops-backup-2026-01-01_00-00-00_startup.db', createdAt: '2026-01-01T00:00:00Z', size: 1, why: 'older', reason: 'startup' }],
      retention: { count: 3 }, pictures: 0, picturesBytes: 0,
      picturesError: "Couldn't work out which pictures only these backups use."
    });
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: /Clean up now/ }));
    const region = await screen.findByRole('region', { name: 'Clean up preview' });
    expect(within(region).getByRole('alert')).toHaveTextContent("Couldn't work out which pictures only these backups use. Some pictures you deleted may go with it.");
  });

  // Review 2 of Task 179: one item is "This …", never "These 1 …"; more are "These 1,234 …".
  for (const [n, words] of [[1, 'This backup would be deleted, because HOPS keeps every backup you pin, plus your newest 3 others:'], [1234, 'These 1,234 backups would be deleted, because HOPS keeps every backup you pin, plus your newest 3 others:']] as const) {
    it(`Clean up now's preview of ${n}: "${words}"`, async () => {
      listed({ backups: [backup], problems: [], retention: { count: 3 } });
      vi.mocked(previewBackupCleanup).mockResolvedValue({
        deletions: Array.from({ length: n }, (_, i) => ({ name: `hops-backup-2026-01-01_00-00-${String(i % 60).padStart(2, '0')}_startup${i}.db`, createdAt: '2026-01-01T00:00:00Z', size: 1, why: 'older', reason: 'startup' })),
        retention: { count: 3 }, pictures: 0, picturesBytes: 0
      });
      render(BackupsPanel);
      await fireEvent.click(await screen.findByRole('button', { name: /Clean up now/ }));
      const region = await screen.findByRole('region', { name: 'Clean up preview' });
      expect(region.querySelector('strong')?.textContent).toBe(words);
      expect(region.textContent).not.toMatch(/you deleted .*would go/);
    });
  }
  // B6: one line, never one line per file.
  for (const [n, words] of [[1, '1 picture file nothing uses, 2 KB, would be deleted for good.'], [1234, '1,234 picture files nothing uses, 2.4 MB in all, would be deleted for good.']] as const) {
    it(`the leftover pictures' preview of ${n}: "${words}"`, async () => {
      listed({ backups: [backup], leftovers: { oldFiles: [], backupFiles: [], pictureFiles: Array.from({ length: n }, (_, i) => pictureFile(i)) } });
      render(BackupsPanel);
      await fireEvent.click(await screen.findByRole('button', { name: 'Delete leftover pictures' }));
      const region = await screen.findByRole('region', { name: 'Leftover pictures preview' });
      expect(region.querySelector('strong')?.textContent).toBe(words);
      expect(region.querySelectorAll('li')).toHaveLength(0);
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

  // Task 174, then Task 187: the button's own line names it; an added backup starts pinned.
  describe('Add a backup from a file', () => {
    const added = 'hops-backup-2026-11-25_10-00-00Z_uploaded.db.gz';
    const choose = async () => {
      const input = (await screen.findByLabelText('Backup file to upload')) as HTMLInputElement;
      Object.defineProperty(input, 'files', { value: [new File(['x'], 'mine.zip')] });
      await fireEvent.change(input);
    };

    it('the button reads "Add a backup from a file", with its own line, in the page\'s one look, linked to it', async () => {
      render(BackupsPanel);
      const b = await screen.findByRole('button', { name: 'Add a backup from a file' });
      const line = screen.getByTestId('backup-add-hint');
      expect(line.textContent?.trim().replace(/\s+/g, ' ')).toBe('Add a backup from a file puts a backup you downloaded earlier into the list. Nothing is restored until you click the circular-arrow button (Restore) on its row.');
      expect(line.closest('.lede')).toBeTruthy();
      expect(b.getAttribute('aria-describedby')).toBe(line.id);
    });

    it('a toast says it is pinned, so kept until you delete it', async () => {
      const ok = vi.spyOn(toast, 'success');
      vi.mocked(uploadBackup).mockResolvedValue({ name: added, message: '' });
      render(BackupsPanel);
      await choose();
      await vi.waitFor(() => expect(ok).toHaveBeenCalledWith('Added "mine.zip". It\'s pinned, so HOPS keeps it until you delete it.'));
      expect(document.querySelector('.action-warning')).toBeNull();
      ok.mockRestore();
    });

    it('an upload warning stays on the page', async () => {
      vi.mocked(uploadBackup).mockResolvedValue({ name: added, message: '', warning: 'This backup has no images; missing images will show as broken' });
      render(BackupsPanel);
      await choose();
      const w = await screen.findByText('mine.zip: This backup has no images; missing images will show as broken.');
      expect(w.closest('.action-warning')).toBeTruthy();
    });

    it('that warning goes with the next action: a delete, say', async () => {
      listed({ backups: [backup] });
      vi.mocked(uploadBackup).mockResolvedValue({ name: added, message: '', warning: 'This backup has no images; missing images will show as broken' });
      vi.mocked(deleteBackup).mockResolvedValueOnce({});
      render(BackupsPanel);
      await choose();
      await screen.findByText('mine.zip: This backup has no images; missing images will show as broken.');
      await fireEvent.click(screen.getByRole('button', { name: /^Delete the backup from / }));
      await vi.waitFor(() => expect(deleteBackup).toHaveBeenCalled());
      await vi.waitFor(() => expect(document.querySelector('.action-warning')).toBeNull());
    });
  });

  it('says a restore signs everyone out, in the dialog and the message after it', async () => {
    vi.mocked(restoreBackup).mockResolvedValue({ success: true, message: '', restarting: true, bootId: 'b1' });
    let finish!: (o: { ok: true }) => void;
    vi.mocked(waitForRestart).mockReturnValueOnce(new Promise((r) => (finish = r)));
    render(BackupsPanel);
    await chooseRestore();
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
      await chooseRestore();
      expect(await screen.findByTestId('restore-status')).toHaveTextContent('Restoring… HOPS is restarting to apply the backup.');
      expect(waitForRestart).toHaveBeenLastCalledWith('b1', { onUpdating: expect.any(Function) });
      // Read straight after the request, the list would still say "waiting": it isn't read, or shown.
      const reads = vi.mocked(listBackups).mock.calls.length;
      listed({ backups: [backup], problems: [], pendingRestore: true });
      window.dispatchEvent(new Event('focus'));
      await new Promise((r) => setTimeout(r, 0));
      expect(vi.mocked(listBackups).mock.calls.length).toBe(reads);
      expect(screen.queryByTestId('restore-waiting')).toBeNull();
      finish({ ok: true });
      await vi.waitFor(() => expect(openAfterRestart).toHaveBeenCalledWith('/settings/backups'));
      expect(vi.mocked(listBackups).mock.calls.length).toBe(reads);
      expect(screen.queryByTestId('restore-waiting')).toBeNull();
      listed({ backups: [backup], problems: [] });
    });

    it('an older backup: says HOPS converts it first and it can take a few minutes, and waits longer (3.6b review S7)', async () => {
      vi.mocked(restoreBackup).mockResolvedValueOnce({ success: true, message: '', restarting: true, bootId: 'b1', olderBackup: true });
      vi.mocked(waitForRestart).mockReturnValueOnce(new Promise(() => {}));
      render(BackupsPanel);
      await chooseRestore();
      expect(await screen.findByTestId('restore-status')).toHaveTextContent(
        'An older HOPS made this backup, so HOPS converts it first and fetches any pictures it used from other addresses: this can take a few minutes.');
      expect(waitForRestart).toHaveBeenLastCalledWith('b1', { timeoutMs: 300_000, onUpdating: expect.any(Function) });
    });

    it('while HOPS says it is updating, the status says so and for how long, never only "Restoring…" (R3.6b follow-up)', async () => {
      let onUpdating!: (s: number | null) => void;
      vi.mocked(waitForRestart).mockImplementationOnce((_b, opts) => ((onUpdating = opts!.onUpdating!), new Promise(() => {})));
      render(BackupsPanel);
      await chooseRestore();
      const status = await screen.findByTestId('restore-status');
      expect(status).not.toHaveTextContent('HOPS is updating');
      onUpdating(185);
      await vi.waitFor(() => expect(screen.getByTestId('restore-status')).toHaveTextContent('Restoring… HOPS is restarting to apply the backup.'));
      expect(screen.getByTestId('restore-status')).toHaveTextContent('HOPS is updating (3 minutes 5 seconds so far).');
      onUpdating(660);
      await vi.waitFor(() =>
        expect(screen.getByTestId('restore-status')).toHaveTextContent(`HOPS is updating (11 minutes so far). ${UPDATING_LONG_TEXT}`)
      );
    });

    it('no new start within the wait: says so, and shows the waiting restore with Restart HOPS', async () => {
      vi.mocked(waitForRestart).mockResolvedValueOnce({ ok: false, reason: 'timeout' });
      listed({ backups: [backup], problems: [] });
      render(BackupsPanel);
      await screen.findByRole('button', { name: ROW_RESTORE });
      listed({ backups: [backup], problems: [], pendingRestore: true, runtime: { container: false, os: 'linux', systemdUnit: 'hops-test' } });
      await chooseRestore();
      await vi.waitFor(() => expect(screen.getByTestId('restore-status')).toHaveTextContent("HOPS didn't restart, so the restore is still waiting."));
      const banner = await screen.findByTestId('restore-waiting');
      expect(banner).toHaveTextContent('A restore is waiting for HOPS to restart.');
      expect(screen.getByRole('button', { name: 'Restart HOPS' })).toBeTruthy();
      expect(screen.getByRole('button', { name: 'Cancel the restore' })).toBeTruthy();
      // The real service, as the server says; never a guessed "hops".
      expect(banner).toHaveTextContent('sudo systemctl restart hops-test');
      expect(banner.textContent).not.toMatch(/restart hops[;,)]|restart hops$/);
      expect(openAfterRestart).not.toHaveBeenCalled();
      listed({ backups: [backup], problems: [] });
    });

    it('Restart HOPS uses the shared Restart HOPS flow, and says when HOPS does not come back', async () => {
      listed({ backups: [backup], problems: [], pendingRestore: true });
      vi.mocked(restartAndWait).mockResolvedValueOnce({ ok: false, reason: 'timeout', text: NOT_ANSWERED_TEXT });
      render(BackupsPanel);
      await fireEvent.click(await screen.findByRole('button', { name: 'Restart HOPS' }));
      await vi.waitFor(() => expect(restartAndWait).toHaveBeenCalledWith(restartHops, { onUpdating: expect.any(Function) }));
      await vi.waitFor(() => expect(screen.getByTestId('restore-status')).toHaveTextContent(NOT_ANSWERED_TEXT));
      expect(screen.getByTestId('restore-waiting')).toBeTruthy();
      // Back: Backups opens afresh (sign in).
      vi.mocked(restartAndWait).mockResolvedValueOnce({ ok: true });
      await fireEvent.click(screen.getByRole('button', { name: 'Restart HOPS' }));
      await vi.waitFor(() => expect(openAfterRestart).toHaveBeenCalledWith('/settings/backups'));
      listed({ backups: [backup], problems: [] });
    });

    it('Restart HOPS on a waiting restore: while HOPS says it is updating, the panel says so and for how long (R3.6b follow-up)', async () => {
      listed({ backups: [backup], problems: [], pendingRestore: true });
      let onUpdating!: (s: number | null) => void;
      vi.mocked(restartAndWait).mockImplementationOnce((_r, opts) => ((onUpdating = opts!.onUpdating!), new Promise(() => {})));
      render(BackupsPanel);
      await fireEvent.click(await screen.findByRole('button', { name: 'Restart HOPS' }));
      await vi.waitFor(() => expect(onUpdating).toBeTypeOf('function'));
      onUpdating(65);
      const status = await screen.findByTestId('restore-status');
      expect(status).toHaveTextContent('HOPS is updating (1 minute 5 seconds so far).');
      expect(status.getAttribute('role')).toBe('status');
      expect(screen.getByTestId('restore-waiting')).toContainElement(status);
      listed({ backups: [backup], problems: [] });
    });

    it('no new start, then a re-read finds no restore waiting: neither the banner nor "didn\'t restart" stays (I2)', async () => {
      vi.mocked(waitForRestart).mockResolvedValueOnce({ ok: false, reason: 'timeout' });
      listed({ backups: [backup], problems: [] });
      render(BackupsPanel);
      await screen.findByRole('button', { name: ROW_RESTORE });
      listed({ backups: [backup], problems: [], pendingRestore: true });
      await chooseRestore();
      await screen.findByTestId('restore-waiting');
      listed({ backups: [backup], problems: [] });
      document.dispatchEvent(new Event('visibilitychange'));
      await vi.waitFor(() => expect(screen.queryByTestId('restore-waiting')).toBeNull());
      expect(screen.getByTestId('restore-status')).not.toHaveTextContent("HOPS didn't restart");
      expect(screen.getByTestId('restore-status')).toHaveTextContent('The restore is no longer waiting');
    });

    it('no new start and HOPS can\'t be read: says so, and never assumes the restore still waits (I2)', async () => {
      vi.mocked(waitForRestart).mockResolvedValueOnce({ ok: false, reason: 'timeout' });
      listed({ backups: [backup], problems: [] });
      render(BackupsPanel);
      await screen.findByRole('button', { name: ROW_RESTORE });
      vi.mocked(listBackups).mockRejectedValue(new Error('Your session has ended'));
      const bad = vi.spyOn(toast, 'error');
      bad.mockClear();
      await chooseRestore();
      await vi.waitFor(() =>
        expect(screen.getByTestId('restore-status')).toHaveTextContent("Couldn't check whether the restore is still waiting: Your session has ended")
      );
      // It can't tell, so it says that, what may be going on and what to do; never that HOPS didn't restart, on the
      // page or in the message in the corner.
      const said = screen.getByTestId('restore-status').textContent!;
      expect(said).toContain("This page didn't see HOPS come back, so it can't tell whether the restore finished. HOPS may still be starting: wait a minute, then reload this page.");
      expect(said).not.toContain("didn't restart");
      expect(bad).toHaveBeenCalledTimes(1);
      expect(bad).toHaveBeenCalledWith(said);
      expect(screen.queryByTestId('restore-waiting')).toBeNull();
      listed({ backups: [backup], problems: [] });
    });

    it('a restore answer without a boot id waits on the one read before it; with none at all, the whole wait passes before the list is read (M1)', async () => {
      vi.mocked(restoreBackup).mockResolvedValue({ success: true, message: '', restarting: true });
      vi.mocked(waitForRestart).mockResolvedValueOnce({ ok: true });
      render(BackupsPanel);
      await chooseRestore();
      await vi.waitFor(() => expect(waitForRestart).toHaveBeenLastCalledWith('b0', { onUpdating: expect.any(Function) }));

      vi.mocked(currentBootId).mockResolvedValueOnce('');
      let done!: () => void;
      vi.mocked(waitWithoutBootId).mockReturnValueOnce(new Promise<void>((r) => (done = r)));
      const reads = vi.mocked(listBackups).mock.calls.length;
      listed({ backups: [backup], problems: [], pendingRestore: true });
      await chooseRestore();
      await vi.waitFor(() => expect(waitWithoutBootId).toHaveBeenCalled());
      expect(screen.getByTestId('restore-status')).toHaveTextContent('Restoring…');
      expect(vi.mocked(listBackups).mock.calls.length).toBe(reads);
      expect(screen.queryByTestId('restore-waiting')).toBeNull();
      done();
      await screen.findByTestId('restore-waiting');
      listed({ backups: [backup], problems: [] });
    });

    it('Restart HOPS is refused while a dashboard is being edited, and its question says what is lost (I3)', async () => {
      listed({ backups: [backup], problems: [], pendingRestore: true });
      vi.mocked(restartAndWait).mockClear();
      const why = 'Not restarted: "Home" is being edited in another tab or window of this browser.';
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
      listed({ backups: [backup], problems: [] });
    });

    it('its question warns that a running script may stop, as the Restore question does (A37-5)', async () => {
      listed({ backups: [backup], problems: [], pendingRestore: true });
      vi.mocked(getAlsoAffected).mockResolvedValueOnce({ otherSignIns: [], editing: [], runningScripts: [{ action: 'backup', computerName: 'nas' }] });
      vi.mocked(confirm).mockImplementationOnce(async (options) => {
        confirmModalState.set({ isOpen: true, options, resolve: null });
        return false;
      });
      render(BackupsPanel);
      await fireEvent.click(await screen.findByRole('button', { name: 'Restart HOPS' }));
      await vi.waitFor(() => expect(get(confirmModalState).options!.notes![0]).toContain('If the backup is from before "nas" was added to HOPS, the script stops.'));
      confirmModalState.set({ isOpen: false, options: null, resolve: null });
      listed({ backups: [backup], problems: [] });
    });

    it('reads the state again when the page is shown again, so a stale banner goes', async () => {
      listed({ backups: [backup], problems: [], pendingRestore: true });
      render(BackupsPanel);
      await screen.findByTestId('restore-waiting');
      listed({ backups: [backup], problems: [] });
      document.dispatchEvent(new Event('visibilitychange'));
      await vi.waitFor(() => expect(screen.queryByTestId('restore-waiting')).toBeNull());
    });
  });

  it('shows a staged restore that is waiting, and discards it', async () => {
    listed({ backups: [backup], problems: [], pendingRestore: true });
    render(BackupsPanel);
    expect(await screen.findByText(/A restore is waiting for HOPS to restart/)).toBeTruthy();
    listed({ backups: [backup], problems: [] });
    await fireEvent.click(screen.getByRole('button', { name: 'Cancel the restore' }));
    expect(discardPendingRestore).toHaveBeenCalled();
  });

  // What a restore does without them is said in HOPS's own words for it (Add a backup from a file's warning), and only
  // where HOPS doesn't have them: here a changed picture is still used as it is (Task 9.01's review, finding 3).
  it.each([
    [1, "1 picture it uses: its file is missing or was changed. If you restore this download where HOPS doesn't have that picture, what used it goes without it, and the restore's report says where. To try to put it right first: on Settings › Database, click Check database, which says what you can do about it, then on Settings › Backups click the down-arrow button (Download) on the backup's row again."],
    [2, "2 pictures it uses: their files are missing or were changed. If you restore this download where HOPS doesn't have those pictures, what used them goes without them, and the restore's report says where. To try to put them right first: on Settings › Database, click Check database, which says what you can do about them, then on Settings › Backups click the down-arrow button (Download) on the backup's row again."]
  ])('downloads an archive and warns how many pictures it is missing (%i)', async (n, lacks) => {
    vi.mocked(checkBackupImages).mockResolvedValue({ missing: ['a', 'b'].slice(0, n).map((c) => c.repeat(64) + '.png') });
    render(BackupsPanel);
    const link = await screen.findByRole('link', { name: /^Download the backup from / });
    // Named by the one namer with its made time to the second, as its row shows it (owner 2026-12-05).
    expect(link.getAttribute('download')).toBe('hops-backup-2026-10-25-100000.zip');
    expect(document.querySelector('.backup-when')?.textContent).toBe(backupTime(backup.createdAt));
    link.addEventListener('click', (e) => e.preventDefault()); // jsdom can't navigate
    await fireEvent.click(link);
    const warn = await screen.findByText(`The download of the backup from ${backupTime(backup.createdAt)} lacks ${lacks}`, undefined, { timeout: 4000 });
    expect(warn.closest('[role="alert"]')).toBeTruthy();
    expect(document.body.textContent).not.toContain('a'.repeat(64)); // readable, no raw file names
  });

  // R29-3, R29b-1: what stopped the picture check may have answered the download too, or left no file at all, so the
  // warning never says there is one, nor asks for a download that can't be had.
  it.each([
    ["a proxy's sign-in page answered", "HOPS sent an answer this page can't read. Reload the page, then try again."],
    ["HOPS couldn't be reached", "HOPS couldn't be reached. Check that it's running and your network is up, then try again."],
    ['the backup is gone', 'That backup is no longer there. Reload the page.']
  ])('the picture check failed (%s): a file the browser saved may not be the backup, and how to tell', async (_why, reason) => {
    vi.mocked(checkBackupImages).mockRejectedValueOnce(new Error(reason));
    render(BackupsPanel);
    const link = await screen.findByRole('link', { name: /^Download the backup from / });
    link.addEventListener('click', (e) => e.preventDefault()); // jsdom can't navigate
    await fireEvent.click(link);
    const warn = await screen.findByText(/^Couldn't check which pictures the download of /, undefined, { timeout: 4000 }); // HOPS is asked 1.5 seconds after the click
    expect(warn.textContent).toBe(`Couldn't check which pictures the download of the backup from ${backupTime(backup.createdAt)} includes: ${reason} If your browser saved a file, it may not be the backup: if it doesn't open as a .zip file, delete it.`);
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

  it('sizes read as on every other screen (the shared sizeText): bytes, whole KB, MB to one place', async () => {
    listed({
      backups: [
        { ...backup, name: 'hops-backup-2026-10-25_10-00-00_manual.db', size: 500 },
        { ...backup, name: 'hops-backup-2026-10-26_10-00-00_manual.db', size: 1536 },
        { ...backup, name: 'hops-backup-2026-10-27_10-00-00_manual.db', size: 5 * 1024 * 1024 + 300 * 1024 }
      ],
      problems: []
    });
    render(BackupsPanel);
    await screen.findAllByRole('link', { name: /^Download the backup from / });
    const text = document.body.textContent ?? '';
    for (const words of [sizeText(500), sizeText(1536), sizeText(5 * 1024 * 1024 + 300 * 1024)]) expect(text).toContain(`· ${words}`);
    expect([sizeText(500), sizeText(1536)]).toEqual(['500 bytes', '2 KB']);
  });

  it('counts over 999 are grouped (review 1 of Task 179, finding 2): leftover pictures', async () => {
    listed({ backups: [backup], leftovers: { oldFiles: [], backupFiles: [], pictureFiles: Array.from({ length: 1234 }, (_, i) => pictureFile(i)) } });
    render(BackupsPanel);
    await screen.findByRole('button', { name: ROW_RESTORE });
    expect(document.body.textContent).toContain('1,234 leftover pictures:');
  });

  it("what the picture clean-up couldn't do is said, in HOPS's own words", async () => {
    listed({
      backups: [backup],
      problems: [
        { kind: 'picture-sweep', at: '2026-10-25T10:00:00Z', count: 2, reason: "the disk wouldn't let HOPS delete it. Once that is put right, click Delete leftover pictures below" }
      ]
    });
    render(BackupsPanel);
    // B5: the moment first, then why and what to do.
    expect(await screen.findByText(
      `2 picture files HOPS no longer needs couldn't be deleted (${formatDate('2026-10-25T10:00:00Z', 'dateTime')}): the disk wouldn't let HOPS delete it. Once that is put right, click Delete leftover pictures below.`
    )).toBeTruthy();
  });

  // The lead is said once (review S7), with no Details: the technical cause is in HOPS's log (owner, 2026-12-08: "failure
  // technical details should go"; fix round 25).
  it("the picture clean-up that couldn't run at all is said as such, with no Details", async () => {
    listed({
      backups: [backup],
      problems: [{ kind: 'picture-sweep', at: '2026-10-25T10:00:00Z', reason: "it couldn't read or change its list of pictures. It tries again at the next clean-up, and at the latest within a day",
        // Technical words an older HOPS sent: never shown.
        ...({ detail: "couldn't read the pictures table: SQL logic error" } as object) }]
    });
    render(BackupsPanel);
    const text = await screen.findByText(
      `HOPS couldn't clear out the picture files it no longer needs (${formatDate('2026-10-25T10:00:00Z', 'dateTime')}): it couldn't read or change its list of pictures. It tries again at the next clean-up, and at the latest within a day.`
    );
    const row = text.closest('[data-problem-kind="picture-sweep"]')!;
    expect(row.querySelector('details')).toBeNull();
    expect(row.querySelector('pre')).toBeNull();
    expect(row.textContent).not.toContain('Details');
    expect(row.textContent).not.toContain('SQL logic error');
  });

  it('leftover pictures that could not be looked for are shown as an error, never as none', async () => {
    listed({ backups: [backup], leftovers: { oldFiles: [], backupFiles: [], pictureFiles: [], pictureFilesError: "Couldn't look in the pictures folder." } });
    render(BackupsPanel);
    const err = await screen.findByTestId('leftover-pictures-error');
    expect(err.textContent).toContain("Couldn't look in the pictures folder");
    // The shared LoadError (with Retry), never a bare line.
    expect(err.querySelector('[role="alert"][data-load-error]')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Delete leftover pictures' })).toBeNull();
  });

  it('Delete leftover pictures previews first and deletes only after confirming; one that fails is said with how many went', async () => {
    const files = [pictureFile(1), pictureFile(2)];
    listed({ backups: [backup], leftovers: { oldFiles: [], backupFiles: [], pictureFiles: files } });
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: 'Delete leftover pictures' }));
    const region = await screen.findByRole('region', { name: 'Leftover pictures preview' });
    expect(region.textContent).toContain('2 picture files nothing uses, 4 KB in all, would be deleted for good.');
    expect(region.textContent).not.toContain('a'.repeat(60)); // readable, no raw file names
    expect(deleteLeftoverPictures).not.toHaveBeenCalled();
    vi.mocked(deleteLeftoverPictures).mockResolvedValueOnce({ deleted: 1, gone: 0, failed: [{ name: files[1].name, why: "the disk wouldn't let HOPS delete it" }] });
    await fireEvent.click(screen.getByRole('button', { name: 'Delete these 2' }));
    // B6: one request for them all.
    await vi.waitFor(() => expect(deleteLeftoverPictures).toHaveBeenCalledTimes(1));
    expect(deleteLeftoverPictures).toHaveBeenCalledWith(files);
    // B7: how many went, why the other didn't, and what to do.
    expect(await screen.findByText(
      "Deleted 1 of 2 leftover pictures. Couldn't delete the other: the disk wouldn't let HOPS delete it. Check that HOPS can use its data folder (About HOPS, ⓘ in the top bar, shows where), then click Delete leftover pictures again."
    )).toBeTruthy();
  });

  it("while a backup file HOPS has no details of may need them, HOPS's words stand in place of the line and Delete leftover pictures", async () => {
    const wait = "2 leftover pictures, which no dashboard or backup in the list uses. You can't delete them yet: say what to do.";
    const stray = { name: 'hops-backup-2026-01-02_03-04-05Z_manual.db.gz', size: 2048 };
    listed({ backups: [backup], leftovers: { oldFiles: [], backupFiles: [stray], pictureFiles: [pictureFile(1), pictureFile(2)], pictureFilesWait: wait } });
    render(BackupsPanel);
    expect((await screen.findByTestId('leftover-pictures-wait')).textContent?.trim()).toBe(wait);
    expect(screen.queryByRole('button', { name: 'Delete leftover pictures' })).toBeNull();
    expect(screen.queryByText(/HOPS keeps them until you delete them/)).toBeNull();
  });

  it('a backup file put in the folder while the page is open: HOPS refuses the Delete, and the page then says why', async () => {
    const wait = "1 leftover picture, which no dashboard or backup in the list uses. You can't delete it yet: say what to do.";
    const pictureFiles = [pictureFile(1)];
    listed({ backups: [backup], leftovers: { oldFiles: [], backupFiles: [], pictureFiles } });
    vi.mocked(deleteLeftoverPictures).mockRejectedValueOnce(new Error(wait));
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: 'Delete leftover pictures' }));
    listed({ backups: [backup], leftovers: { oldFiles: [], backupFiles: [{ name: 'hops-backup-x.db.gz', size: 1 }], pictureFiles, pictureFilesWait: wait } });
    await fireEvent.click(await screen.findByRole('button', { name: 'Delete it' }));
    expect((await screen.findByTestId('leftover-pictures-wait')).textContent?.trim()).toBe(wait);
    expect(screen.queryByRole('button', { name: 'Delete leftover pictures' })).toBeNull();
    expect(screen.queryByRole('region', { name: 'Leftover pictures preview' })).toBeNull();
  });

  it('Delete leftover pictures that all go says how many', async () => {
    const files = [pictureFile(1), pictureFile(2)];
    listed({ backups: [backup], leftovers: { oldFiles: [], backupFiles: [], pictureFiles: files } });
    vi.mocked(deleteLeftoverPictures).mockResolvedValueOnce({ deleted: 2, gone: 0, failed: [] });
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: 'Delete leftover pictures' }));
    await fireEvent.click(await screen.findByRole('button', { name: 'Delete these 2' }));
    await vi.waitFor(() => expect(toast.success).toHaveBeenCalledWith('Deleted 2 leftover pictures'));
  });

  it('a backup file HOPS has no details of is listed with Download (to add it back) and Delete, asked first', async () => {
    const f = { name: 'hops-backup-2026-01-02_03-04-05Z_manual.db.gz', size: 2048 };
    listed({ backups: [backup], leftovers: { oldFiles: [], backupFiles: [f], pictureFiles: [] } });
    vi.mocked(deleteBackupLeftover).mockClear();
    render(BackupsPanel);
    const row = (await screen.findByTestId('leftover-backups')).querySelector(`[data-leftover-backup="${f.name}"]`) as HTMLElement;
    expect(row.textContent).toContain(f.name);
    // B3: a short note on the row, and one line above the group says what they are.
    expect(row.textContent?.replace(/\s+/g, ' ')).toContain("2 KB · not in HOPS's list of backups");
    expect(screen.getByTestId('leftover-backups-intro').textContent?.replace(/\s+/g, ' ').trim()).toBe(
      "Files in the backups folder that aren't in the list above. HOPS can't restore them as they are and never deletes them by itself. To use one, click the down-arrow button (Download) on its row, then add the file with Add a backup from a file."
    );
    // 3.6b review S3: Download gives the file as it is, to add it back, named by the one namer.
    vi.mocked(downloadBackupLeftover).mockResolvedValue(new Blob(['db']));
    vi.mocked(downloadBlob).mockClear();
    await fireEvent.click(within(row).getByRole('button', { name: `Download "${f.name}"` }));
    await vi.waitFor(() => expect(downloadBlob).toHaveBeenCalledWith(expect.any(Blob), expect.stringMatching(/^hops-backup-file-.*\.db\.gz$/)));
    // B4: below the backups.
    const list = document.querySelector('[data-backup-name]') as HTMLElement;
    expect(list.compareDocumentPosition(row) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(within(row).queryByRole('button', { name: /Restore/ })).toBeNull();
    // B10: the name in quotes.
    await fireEvent.click(within(row).getByRole('button', { name: `Delete "${f.name}"` }));
    expect(confirm).toHaveBeenCalledWith(expect.objectContaining({ title: `Delete "${f.name}"?` }));
    await vi.waitFor(() => expect(deleteBackupLeftover).toHaveBeenCalledWith(f));
    await vi.waitFor(() => expect(toast.success).toHaveBeenCalledWith(`Deleted "${f.name}"`));
  });

  // Phase 3.6e (review 3.6c list L2): the place the upgrade's report sends the admin for an old file is there, under
  // the heading the report names, each file with its name, the folder it is in, and Delete.
  it('old files HOPS no longer uses are listed under the heading the report names, each with its folder and Delete, asked first', async () => {
    const icon = { path: 'icons/router.png', name: 'router.png', in: 'icons', size: 2048 };
    const tmp = { path: '.outside-copy-12', name: '.outside-copy-12', in: '', size: 10 };
    const empty = { path: 'attic/backgrounds', name: 'backgrounds', in: 'attic', folder: true, size: 0 };
    listed({ backups: [backup], leftovers: { oldFiles: [tmp, empty, icon], backupFiles: [], pictureFiles: [] } });
    vi.mocked(deleteOldFile).mockClear();
    render(BackupsPanel);
    expect((await screen.findByTestId('old-files-heading')).textContent).toBe('Old files HOPS no longer uses');
    expect(screen.getByRole('heading', { name: 'Old files HOPS no longer uses' })).toBeTruthy();
    expect(screen.getByTestId('old-files-intro').textContent?.replace(/\s+/g, ' ').trim()).toBe(
      "Files an older HOPS kept in its data folder, and temporary copies HOPS couldn't remove. HOPS no longer uses them. Most only take disk space, but a picture marked \"may be the only copy\" could be an icon or background you still want: its Delete question says how to keep it. HOPS never deletes them by itself: to delete one, click the bin button (Delete) on its row."
    );
    const rowOf = (p: string) => document.querySelector(`[data-old-file="${p}"]`) as HTMLElement;
    expect(rowOf(icon.path).textContent?.replace(/\s+/g, ' ')).toContain("router.png 2 KB · in the folder icons in HOPS's data folder");
    expect(rowOf(tmp.path).textContent?.replace(/\s+/g, ' ')).toContain(".outside-copy-12 10 bytes · in HOPS's data folder");
    expect(rowOf(empty.path).textContent?.replace(/\s+/g, ' ')).toContain("backgrounds Empty folder · in the folder attic in HOPS's data folder");
    await fireEvent.click(within(rowOf(icon.path)).getByRole('button', { name: 'Delete "router.png"' }));
    expect(confirm).toHaveBeenCalledWith(expect.objectContaining({ title: 'Delete "router.png"?', message: "This file is removed from HOPS's data folder. HOPS no longer uses it. This can't be undone." }));
    await vi.waitFor(() => expect(deleteOldFile).toHaveBeenCalledWith(icon));
    await vi.waitFor(() => expect(toast.success).toHaveBeenCalledWith('Deleted "router.png"'));
  });

  // Review 3.6e F3: an old picture the upgrade kept because HOPS's own copy is missing or damaged (or the file changed,
  // or couldn't be read) may be the only copy of a picture the admin uploaded: its row and its Delete question say so,
  // and how to keep it, as the upgrade's report line does. One HOPS holds a sound copy of stays "only disk space".
  it('an old picture that may be the only copy says so on its row and in its Delete question, with how to keep it', async () => {
    const sound = { path: 'icons/router.png', name: 'router.png', in: 'icons', size: 2048, picture: 'icon' };
    const icon = { path: 'icons/mine.png', name: 'mine.png', in: 'icons', size: 2048, picture: 'icon', ownCopy: 'none', ext: 'png' };
    const bg = { path: 'backgrounds/sea.jpg', name: 'sea.jpg', in: 'backgrounds', size: 4096, picture: 'background', ownCopy: 'unread' };
    const attic = { path: 'attic/icons/x', name: 'x', in: 'attic/icons', size: 10, picture: 'picture', ownCopy: 'none', ext: 'png' };
    const atticUnread = { path: 'backups/.images/b1/icons/y', name: 'y', in: 'backups/.images/b1/icons', size: 10, picture: 'picture', ownCopy: 'unread' };
    listed({ backups: [backup], leftovers: { oldFiles: [sound, icon, bg, attic, atticUnread], backupFiles: [], pictureFiles: [] } });
    vi.mocked(confirm).mockResolvedValue(false);
    onTestFinished(() => void vi.mocked(confirm).mockResolvedValue(true));
    vi.mocked(deleteOldFile).mockClear();
    render(BackupsPanel);
    await screen.findByTestId('old-files');
    const rowOf = (p: string) => document.querySelector(`[data-old-file="${p}"]`) as HTMLElement;
    const text = (p: string) => rowOf(p).textContent?.replace(/\s+/g, ' ') ?? '';
    expect(text(sound.path)).not.toContain('only copy');
    // Review 3.6e-j L1: HOPS knows no name for it, so its row says to rename it after uploading it.
    expect(text(icon.path)).toContain("in the folder icons in HOPS's data folder · may be the only copy of this icon: HOPS has no copy of its own and doesn't know its name, so rename it after uploading it");
    expect(text(bg.path)).toContain("may be the only copy of this background: HOPS couldn't read it to check for its own");
    // Owner 2026-12-10 (review 3.6e-h J5): a picture only an older backup used is never "the only copy": a calm note.
    expect(text(attic.path)).not.toContain('only copy');
    expect(text(attic.path)).toContain("in the folder attic/icons in HOPS's data folder · only an older backup used this; a restore doesn't use it");
    expect(text(atticUnread.path)).not.toContain('only copy');
    expect(text(atticUnread.path)).toContain("only an older backup used this; a restore doesn't use it");
    const asked = async (f: { name: string; path: string }) => {
      vi.mocked(confirm).mockClear();
      await fireEvent.click(within(rowOf(f.path)).getByRole('button', { name: `Delete "${f.name}"` }));
      return vi.mocked(confirm).mock.calls[0][0].message;
    };
    expect(await asked(sound)).toBe("This file is removed from HOPS's data folder. HOPS no longer uses it. This can't be undone.");
    expect(await asked(icon)).toBe(
      "HOPS has no copy of this icon of its own, so this file may be the only copy of an icon you uploaded. To keep it, first download it (the down-arrow button (Download) on its row), then on Settings › Icons click Upload icons and choose the downloaded file. HOPS doesn't know its name, so Upload icons names it after the file: rename it with its Edit… on Settings › Icons. Deleting it can't be undone."
    );
    expect(await asked(bg)).toBe(
      "HOPS couldn't read this file to check whether it has its own copy, so it may be the only copy of a background you uploaded. Delete it only once your backgrounds show as before: deleting it can't be undone."
    );
    expect(await asked(attic)).toBe(
      "Only an older backup used this picture. A restore never uses this file, so deleting it changes nothing: if you restore that backup, what used this picture goes without it (a tile shows HOPS's plain icon, anything else has no icon, and a lost background shows what's behind it), and the restore's report says where, whether you delete it or not. Deleting it can't be undone."
    );
    expect(await asked(atticUnread)).toBe(
      "Only an older backup used this picture. A restore never uses this file, so deleting it changes nothing for a restore. Deleting it can't be undone."
    );
    expect(deleteOldFile).not.toHaveBeenCalled();
    // Review 3.6e fixes G9: a row HOPS has no copy of has Download (the file is in HOPS's data folder, not on the admin's
    // own computer); one it couldn't read, and one with a sound copy, have none.
    expect(within(rowOf(sound.path)).queryByRole('button', { name: /^Download/ })).toBeNull();
    expect(within(rowOf(bg.path)).queryByRole('button', { name: /^Download/ })).toBeNull();
    // Owner 2026-12-10 (review 3.6e-g H4): a picture only an older backup used has no Download.
    expect(within(rowOf(attic.path)).queryByRole('button', { name: /^Download/ })).toBeNull();
    expect(within(rowOf(atticUnread.path)).queryByRole('button', { name: /^Download/ })).toBeNull();
    vi.mocked(downloadOldFile).mockClear();
    vi.mocked(downloadBlob).mockClear();
    await fireEvent.click(within(rowOf(icon.path)).getByRole('button', { name: 'Download "mine.png"' }));
    await vi.waitFor(() => expect(downloadOldFile).toHaveBeenCalledWith(icon));
    await vi.waitFor(() => expect(downloadBlob).toHaveBeenCalledWith(expect.any(Blob), 'mine.png'));
  });

  // Owner 2026-12-10 (review 3.6e-h J1, "a"): a released HOPS named an uploaded icon or background by a code. Where HOPS
  // still knows the picture's name, its row shows it beside the file's name and its Download is named after it, so
  // Upload icons names it as it was; where HOPS doesn't, the file keeps its code name and the Delete question and the
  // Download tip say to rename it after uploading it.
  it("an old icon or background is shown and downloaded by its picture's name where HOPS knows it, else says to rename it", async () => {
    const code = '3fa9c0e1d2b34f5a6b7c8d9e0f1a2b3c';
    const router = { path: `icons/${code}.png`, name: `${code}.png`, in: 'icons', size: 2048, picture: 'icon', ownCopy: 'none', ext: 'png', pictureName: 'Router' };
    const lake = { path: `backgrounds/${code}.jpeg`, name: `${code}.jpeg`, in: 'backgrounds', size: 4096, picture: 'background', ownCopy: 'none', ext: 'jpg', pictureName: 'Rack 2: Lake/Sea*' };
    const twin = { path: 'icons/twin-b.png', name: 'twin-b.png', in: 'icons', size: 10, picture: 'icon', ownCopy: 'none', ext: 'png', pictureName: 'Router' };
    const mine = { path: `icons/${code}0.png`, name: `${code}0.png`, in: 'icons', size: 10, picture: 'icon', ownCopy: 'none', ext: 'png' };
    const sea = { path: `backgrounds/${code}.webp`, name: `${code}.webp`, in: 'backgrounds', size: 10, picture: 'background', ownCopy: 'none', ext: 'webp' };
    listed({ backups: [backup], leftovers: { oldFiles: [router, lake, twin, mine, sea], backupFiles: [], pictureFiles: [] } });
    vi.mocked(confirm).mockResolvedValue(false);
    onTestFinished(() => void vi.mocked(confirm).mockResolvedValue(true));
    render(BackupsPanel);
    await screen.findByTestId('old-files');
    const rowOf = (p: string) => document.querySelector(`[data-old-file="${p}"]`) as HTMLElement;
    const nameOf = (p: string) => rowOf(p).querySelector('.backup-name')?.textContent;
    expect(nameOf(router.path)).toBe(`Router (${code}.png)`);
    expect(nameOf(lake.path)).toBe(`Rack 2: Lake/Sea* (${code}.jpeg)`);
    expect(nameOf(mine.path)).toBe(`${code}0.png`);
    // Review 3.6e-j L1: the row itself says to rename a picture whose name HOPS doesn't know; a named one needs nothing.
    const noteOf = (p: string) => rowOf(p).querySelector('[data-testid="old-file-only-copy"]')?.textContent;
    expect(noteOf(router.path)).toBe('may be the only copy of this icon: HOPS has none of its own');
    expect(noteOf(lake.path)).toBe('may be the only copy of this background: HOPS has none of its own');
    expect(noteOf(mine.path)).toBe("may be the only copy of this icon: HOPS has no copy of its own and doesn't know its name, so rename it after uploading it");
    expect(noteOf(sea.path)).toBe("may be the only copy of this background: HOPS has no copy of its own and doesn't know its name, so rename it after uploading it");
    const asked = async (f: { name: string; path: string }, label: string) => {
      vi.mocked(confirm).mockClear();
      await fireEvent.click(within(rowOf(f.path)).getByRole('button', { name: `Delete "${label}"` }));
      const q = vi.mocked(confirm).mock.calls[0][0];
      expect(q.title).toBe(`Delete "${label}"?`);
      return q.message;
    };
    expect(await asked(router, `Router (${code}.png)`)).toBe(
      "HOPS has no copy of this icon of its own, so this file may be the only copy of an icon you uploaded. To keep it, first download it (the down-arrow button (Download) on its row), then on Settings › Icons click Upload icons and choose the downloaded file. Deleting it can't be undone."
    );
    expect(await asked(sea, sea.name)).toBe(
      "HOPS has no copy of this background of its own, so this file may be the only copy of a background you uploaded. To keep it, first download it (the down-arrow button (Download) on its row), then on Settings › Backgrounds click Upload backgrounds and choose the downloaded file. HOPS doesn't know its name, so Upload backgrounds names it after the file: rename it with its Edit… on Settings › Backgrounds. Deleting it can't be undone."
    );
    const download = (f: { path: string }) => within(rowOf(f.path)).getByRole('button', { name: /^Download/ });
    expect(download(router).getAttribute('title')).toBe('Download, to add it again with Upload icons');
    expect(download(lake).getAttribute('title')).toBe('Download, to add it again with Upload backgrounds');
    expect(download(mine).getAttribute('title')).toBe('Download, to add it again with Upload icons, then rename it with its Edit…');
    expect(download(sea).getAttribute('title')).toBe('Download, to add it again with Upload backgrounds, then rename it with its Edit…');
    // Named after the picture, made safe for a file name, with the file's own ending; two of the same name both download
    // as it (the browser numbers the second itself).
    for (const [f, want] of [[router, 'Router.png'], [lake, 'Rack 2 Lake Sea.jpeg'], [twin, 'Router.png'], [mine, `${code}0.png`], [sea, `${code}.webp`]] as const) {
      vi.mocked(downloadBlob).mockClear();
      await fireEvent.click(download(f));
      await vi.waitFor(() => expect(downloadBlob).toHaveBeenCalledWith(expect.any(Blob), want));
    }
  });

  it("an old file HOPS couldn't delete is said by its name and folder, with what to do; it stays listed", async () => {
    const icon = { path: 'icons/router.png', name: 'router.png', in: 'icons', size: 2048 };
    listed({ backups: [backup], leftovers: { oldFiles: [icon], backupFiles: [], pictureFiles: [] } });
    vi.mocked(deleteOldFile).mockRejectedValueOnce(new Error("Couldn't delete the file: HOPS wasn't allowed to delete it, so the file is still there. Check that HOPS can use its data folder (About HOPS, ⓘ in the top bar, shows where), then click the bin button (Delete) on its row again."));
    render(BackupsPanel);
    const row = (await screen.findByTestId('old-files')).querySelector('[data-old-file="icons/router.png"]') as HTMLElement;
    await fireEvent.click(within(row).getByRole('button', { name: 'Delete "router.png"' }));
    const said = "Couldn't delete \"router.png\" in the folder icons in HOPS's data folder: HOPS wasn't allowed to delete it, so the file is still there. Check that HOPS can use its data folder (About HOPS, ⓘ in the top bar, shows where), then click the bin button (Delete) on its row again.";
    expect(await screen.findByText(said, { selector: '.alert-error' })).toBeTruthy();
    expect(document.querySelector('[data-old-file="icons/router.png"]')).toBeTruthy();
  });

  // Review 3.6e-g H2: a failed Download is said by the file's name and folder, with one lead, as Delete's is.
  it("an old picture HOPS couldn't download is said by its name and folder, with one lead", async () => {
    const icon = { path: 'icons/mine.png', name: 'mine.png', in: 'icons', size: 2048, picture: 'icon', ownCopy: 'none', ext: 'png' };
    const check = 'Check that HOPS can use its data folder (About HOPS, ⓘ in the top bar, shows where)';
    const cases = [
      [
        "Couldn't download the file: that folder links to a disk HOPS can't reach. Check that the disk is connected, then click the down-arrow button (Download) on its row again.",
        "Couldn't download \"mine.png\" in the folder icons in HOPS's data folder: that folder links to a disk HOPS can't reach. Check that the disk is connected, then click the down-arrow button (Download) on its row again.",
      ],
      [
        `Couldn't download the file: HOPS couldn't read it. ${check}, then click the down-arrow button (Download) on its row again.`,
        `Couldn't download "mine.png" in the folder icons in HOPS's data folder: HOPS couldn't read it. ${check}, then click the down-arrow button (Download) on its row again.`,
      ],
    ];
    for (const [server, said] of cases) {
      listed({ backups: [backup], leftovers: { oldFiles: [icon], backupFiles: [], pictureFiles: [] } });
      vi.mocked(downloadOldFile).mockRejectedValueOnce(new Error(server));
      const { unmount } = render(BackupsPanel);
      const row = (await screen.findByTestId('old-files')).querySelector('[data-old-file="icons/mine.png"]') as HTMLElement;
      await fireEvent.click(within(row).getByRole('button', { name: 'Download "mine.png"' }));
      expect(await screen.findByText(said, { selector: '.alert-error' })).toBeTruthy();
      unmount();
    }
  });

  // Review 3.6e fixes G6: an empty old folder that now has files in it is said of the folder, by its name, in HOPS's words.
  it('an empty old folder that now has files in it is said so, by its name and folder', async () => {
    const empty = { path: 'attic/backgrounds', name: 'backgrounds', in: 'attic', folder: true, size: 0 };
    listed({ backups: [backup], leftovers: { oldFiles: [empty], backupFiles: [], pictureFiles: [] } });
    vi.mocked(deleteOldFile).mockRejectedValueOnce(new Error("Couldn't delete the folder: it now has files in it, so HOPS left it as it was. The list below is up to date: its files are listed one by one."));
    render(BackupsPanel);
    const row = (await screen.findByTestId('old-files')).querySelector('[data-old-file="attic/backgrounds"]') as HTMLElement;
    await fireEvent.click(within(row).getByRole('button', { name: 'Delete "backgrounds"' }));
    const said = "Couldn't delete \"backgrounds\" in the folder attic in HOPS's data folder: it now has files in it, so HOPS left it as it was. The list below is up to date: its files are listed one by one.";
    expect(await screen.findByText(said, { selector: '.alert-error' })).toBeTruthy();
  });

  // Review 3.6e-j L3: an empty old folder whose Delete fails is said of the folder, with one lead.
  it("an empty old folder HOPS couldn't delete is called a folder, with one lead", async () => {
    const empty = { path: 'icons/sub', name: 'sub', in: 'icons', folder: true, size: 0 };
    listed({ backups: [backup], leftovers: { oldFiles: [empty], backupFiles: [], pictureFiles: [] } });
    vi.mocked(deleteOldFile).mockRejectedValueOnce(new Error("Couldn't delete the folder: HOPS wasn't allowed to delete it, so the folder is still there. Check that HOPS can use its data folder (About HOPS, ⓘ in the top bar, shows where), then click the bin button (Delete) on its row again."));
    render(BackupsPanel);
    const row = (await screen.findByTestId('old-files')).querySelector('[data-old-file="icons/sub"]') as HTMLElement;
    await fireEvent.click(within(row).getByRole('button', { name: 'Delete "sub"' }));
    const said = "Couldn't delete \"sub\" in the folder icons in HOPS's data folder: HOPS wasn't allowed to delete it, so the folder is still there. Check that HOPS can use its data folder (About HOPS, ⓘ in the top bar, shows where), then click the bin button (Delete) on its row again.";
    expect(await screen.findByText(said, { selector: '.alert-error' })).toBeTruthy();
  });

  // Review 3.6e fixes G2: a link inside an old folder is a link: its row says so, and its Delete says it removes only the link.
  it('a link in an old folder says on its row and in its Delete question that only the link is removed', async () => {
    const link = { path: 'icons/mine.png', name: 'mine.png', in: 'icons', size: 0, link: true };
    listed({ backups: [backup], leftovers: { oldFiles: [link], backupFiles: [], pictureFiles: [] } });
    render(BackupsPanel);
    const row = (await screen.findByTestId('old-files')).querySelector('[data-old-file="icons/mine.png"]') as HTMLElement;
    expect(row.textContent?.replace(/\s+/g, ' ')).toContain("mine.png Link · in the folder icons in HOPS's data folder · Delete removes only the link, not what it points to");
    await fireEvent.click(within(row).getByRole('button', { name: 'Delete "mine.png"' }));
    expect(confirm).toHaveBeenCalledWith(expect.objectContaining({ title: 'Delete "mine.png"?', message: "This link is removed from HOPS's data folder; what it points to isn't touched. HOPS no longer uses it. This can't be undone." }));
  });

  // Review 3.6e fixes G4: an old folder that is a link to a place HOPS can't reach is said so, with what to do, and is
  // never offered for Delete.
  it("an old folder linked to a place HOPS can't reach says so, with what to do, and has no Delete", async () => {
    // Review 3.6e-g H7: each reason said truly, in the server's words.
    const away = { path: 'icons', name: 'icons', in: '', size: 0, unreachable: 'away', unreachableWords: "HOPS can't list the old files in it: check that the disk it is on is connected, then reload the page" };
    const denied = { path: 'backgrounds', name: 'backgrounds', in: '', size: 0, unreachable: 'denied', unreachableWords: "HOPS isn't allowed to open the folder this links to, so its old files can't be listed: let HOPS read that folder, then reload the page" };
    const other = { path: 'attic', name: 'attic', in: '', size: 0, unreachable: 'other', unreachableWords: "HOPS can't open the folder this links to (a link to itself, say), so its old files can't be listed: check where the link points, then reload the page" };
    listed({ backups: [backup], leftovers: { oldFiles: [away, denied, other], backupFiles: [], pictureFiles: [] } });
    render(BackupsPanel);
    await screen.findByTestId('old-files');
    const rowOf = (p: string) => document.querySelector(`[data-old-file="${p}"]`) as HTMLElement;
    expect(rowOf('icons').textContent?.replace(/\s+/g, ' ').trim()).toBe(
      "icons Link to a folder HOPS can't reach · in HOPS's data folder · HOPS can't list the old files in it: check that the disk it is on is connected, then reload the page"
    );
    expect(rowOf('backgrounds').textContent?.replace(/\s+/g, ' ').trim()).toBe(
      "backgrounds Link to a folder HOPS may not open · in HOPS's data folder · HOPS isn't allowed to open the folder this links to, so its old files can't be listed: let HOPS read that folder, then reload the page"
    );
    expect(rowOf('attic').textContent?.replace(/\s+/g, ' ').trim()).toBe(
      "attic Link to a folder HOPS can't open · in HOPS's data folder · HOPS can't open the folder this links to (a link to itself, say), so its old files can't be listed: check where the link points, then reload the page"
    );
    for (const p of ['icons', 'backgrounds', 'attic']) expect(within(rowOf(p)).queryByRole('button')).toBeNull();
  });

  it('old files that could not be looked for are shown as an error, never as none', async () => {
    listed({ backups: [backup], leftovers: { oldFiles: [], oldFilesError: "HOPS couldn't look in its data folder for the old files it no longer uses. Check that HOPS can use its data folder (About HOPS, ⓘ in the top bar, shows where), then click Retry.", backupFiles: [], pictureFiles: [] } });
    render(BackupsPanel);
    const err = await screen.findByTestId('old-files-error');
    expect(err.textContent).toContain("HOPS couldn't look in its data folder for the old files it no longer uses. Check that HOPS can use its data folder (About HOPS, ⓘ in the top bar, shows where), then click Retry.");
    expect(within(err).getByRole('button', { name: 'Retry the old files' })).toBeTruthy();
    expect(screen.queryByTestId('old-files-heading')).toBeNull();
  });

  it('with no old files, there is no heading and no list', async () => {
    listed({ backups: [backup] });
    render(BackupsPanel);
    await screen.findByRole('button', { name: ROW_RESTORE });
    expect(screen.queryByTestId('old-files-heading')).toBeNull();
    expect(screen.queryByTestId('old-files')).toBeNull();
  });

  it("a backup file whose size HOPS couldn't read says so (S10), never 0 bytes", async () => {
    const f = { name: 'hops-backup-2026-01-02_03-04-05Z_manual.db.gz', size: 0, sizeUnknown: true };
    listed({ backups: [backup], leftovers: { oldFiles: [], backupFiles: [f], pictureFiles: [] } });
    render(BackupsPanel);
    const row = (await screen.findByTestId('leftover-backups')).querySelector(`[data-leftover-backup="${f.name}"]`) as HTMLElement;
    expect(row.textContent).toContain("Size unknown (HOPS couldn't read it)");
    expect(row.textContent).not.toContain('0 bytes');
  });

  it('things in the backups folder that are not files are said, never hidden', async () => {
    listed({ backups: [backup], leftovers: { oldFiles: [], backupFiles: [], pictureFiles: [], notBackupFiles: ['hops-backup-2026-01-02_03-04-05Z_manual.db.gz'] } });
    render(BackupsPanel);
    expect((await screen.findByTestId('not-backup-files')).textContent?.replace(/\s+/g, ' ')).toContain(
      "HOPS's backups folder holds a folder or link named like a backup: hops-backup-2026-01-02_03-04-05Z_manual.db.gz. HOPS leaves it alone. Remove it yourself from the backups folder inside HOPS's data folder (About HOPS, ⓘ in the top bar, shows where)."
    );
  });

  it("a backup whose file is missing says so on its row; it can only be deleted", async () => {
    listed({ backups: [{ ...backup, fileMissing: true }] });
    render(BackupsPanel);
    expect((await screen.findByTestId('backup-file-missing')).textContent).toContain(
      "This backup's file isn't in HOPS's backups folder, so it can't be restored or downloaded. If you moved it, put it back in the backups folder in HOPS's data folder (About HOPS, ⓘ in the top bar, shows where) and reload this page. If it is gone for good, the bin button (Delete) on this row takes it off the list."
    );
    expect(screen.queryByRole('link', { name: /^Download the backup from / })).toBeNull();
    expect(screen.getByRole('button', { name: ROW_RESTORE })).toBeDisabled();
    // B2: the pin is dimmed as Restore and Download are, and Delete's question says only the line goes.
    expect(screen.getByRole('button', { name: /^Pin the backup from / })).toBeDisabled();
    expect(screen.getByRole('button', { name: /^Delete the backup from / })).toBeEnabled();
    await fireEvent.click(screen.getByRole('button', { name: /^Delete the backup from / }));
    expect(confirm).toHaveBeenCalledWith(expect.objectContaining({ message: "Its file is already gone from HOPS's backups folder; this only takes it off the list." }));
  });

  it('an added backup says it was made at that time and when it was added (B12)', async () => {
    listed({ backups: [{ ...backup, reason: 'added', addedAt: '2026-12-04T09:00:00Z' }] });
    render(BackupsPanel);
    await screen.findByRole('button', { name: ROW_RESTORE });
    expect(document.body.textContent?.replace(/\s+/g, ' ')).toContain(`Added from a file on ${backupTime('2026-12-04T09:00:00Z')} (made at the time above) · 2 KB`);
  });

  it("an added backup whose made-at time HOPS couldn't tell says so (S7)", async () => {
    listed({ backups: [{ ...backup, reason: 'added', addedAt: '2026-12-04T09:00:00Z', madeAtUnknown: true }] });
    render(BackupsPanel);
    expect((await screen.findByTestId('backup-made-at-unknown')).textContent).toBe(
      "HOPS couldn't tell when this backup was made, so it shows when you added it, and the clean-up counts it as the oldest."
    );
    expect(document.body.textContent).toContain('Added from a file · 2 KB');
  });

  it('a failed read leaves nothing from the read before on screen (B19)', async () => {
    listed({
      backups: [backup],
      problems: [{ kind: 'temp-files-left', at: '2026-11-27T09:00:00Z', reason: 'An old note' }],
      leftovers: { oldFiles: [], backupFiles: [{ name: 'hops-backup-2026-01-02_03-04-05Z_manual.db.gz', size: 2048 }], pictureFiles: [pictureFile(1)], notBackupFiles: ['x.db.gz'] }
    });
    render(BackupsPanel);
    await screen.findByTestId('leftover-backups');
    vi.mocked(listBackups).mockRejectedValueOnce(new Error('HOPS hit an error'));
    await fireEvent.click(screen.getByRole('button', { name: /^Pin the backup from / }));
    expect(await screen.findByText(/Couldn't load the backups: HOPS hit an error/)).toBeTruthy();
    expect(screen.queryByTestId('leftover-backups')).toBeNull();
    expect(screen.queryByTestId('not-backup-files')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Delete leftover pictures' })).toBeNull();
    expect(document.body.textContent).not.toContain('An old note');
  });

  it("Delete says when a picture file only that backup used couldn't be deleted", async () => {
    listed({ backups: [backup] });
    const warning = "The backup was deleted, but HOPS couldn't delete 1 picture file only it needed (the disk wouldn't let HOPS delete it).";
    vi.mocked(deleteBackup).mockResolvedValueOnce({ warning });
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: /^Delete the backup from / }));
    expect((await screen.findByText(warning)).closest('[role="alert"]')).toBeTruthy();
  });

  it('a failed load says which list and why, and Retry loads it (review M10)', async () => {
    vi.mocked(listBackups).mockRejectedValueOnce(new Error('HOPS hit an error'));
    render(BackupsPanel);
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent("Couldn't load the backups: HOPS hit an error.");
    await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    expect(await screen.findByRole('button', { name: ROW_RESTORE })).toBeTruthy();
    expect(document.querySelector('[data-load-error]')).toBeNull();
  });
});


// Task 169 review M2: a damaged copy downloads scrubbed when the damage allows; otherwise only
// after a plain warning that it holds sign-in records and secret keys.
// 3.6b browser review S6, N6, server S5: a restore that failed at a restart names the backup by its time, leads
// with what failed, in the failure look; no Details (fix round 25: the technical cause is in HOPS's log).
describe('BackupsPanel: a restore that failed at a restart', () => {
  it('reads "Couldn\'t restore the backup from <time> when HOPS restarted (<at>): …", with no Details, as a failure', async () => {
    listed({ backups: [backup], problems: [{ kind: 'restore-failed', at: '2026-12-05T10:00:00Z', backupAt: '2026-12-04T09:30:15Z',
      reason: "HOPS couldn't put it in place of today's data. HOPS is running on the data it had before",
      ...({ detail: 'swap: cannot put the restored database in place: permission denied' } as object) }] });
    render(BackupsPanel);
    const box = await screen.findByText(/^Couldn't restore the backup from /);
    const alert = box.closest('[data-problem-kind="restore-failed"]');
    expect(alert?.classList.contains('alert-error')).toBe(true);
    expect(alert?.textContent).toContain(`Couldn't restore the backup from ${backupTime('2026-12-04T09:30:15Z')} when HOPS restarted`);
    expect(alert?.textContent).toContain("HOPS is running on the data it had before.");
    expect(alert?.querySelector('details')).toBeNull();
    expect(alert?.querySelector('pre')).toBeNull();
    expect(alert?.textContent).not.toContain('Details');
    expect(alert?.textContent).not.toContain('permission denied');
  });
});

describe('BackupsPanel: damaged copies', () => {
  const copy = { name: 'hops.db.damaged-2026-11-25_05-00-00', size: 4096, createdAt: '2026-11-25T05:00:00Z' };
  beforeEach(() => {
    listed({ backups: [backup], problems: [], damagedCopies: [copy] });
    vi.mocked(confirm).mockClear();
    vi.mocked(downloadDamagedCopy).mockClear();
    vi.mocked(downloadBlob).mockClear();
  });

  it('is listed as "Damaged copy kept from …", without its file name', async () => {
    render(BackupsPanel);
    const row = await screen.findByText(/^Damaged copy kept from /);
    expect(row.closest('[data-damaged-copy]')?.textContent).not.toContain(copy.name);
  });

  it('lists the backup a restore that failed at a restart set aside as such, with Download and Delete (3.6b review S2)', async () => {
    const failed = { name: 'hops.db.restore-failed', size: 4096, createdAt: '2026-11-25T06:00:00Z', restoreFailed: true };
    listed({ backups: [backup], problems: [], damagedCopies: [failed] });
    vi.mocked(downloadDamagedCopy).mockResolvedValue(new Blob(['zip']));
    render(BackupsPanel);
    const row = (await screen.findByText(/^Restore that failed kept from /)).closest('[data-damaged-copy]');
    expect(row?.textContent).toContain('kept until you delete it or another restore fails');
    expect(screen.getByRole('button', { name: /^Delete Restore that failed kept from/ })).toBeTruthy();
    await fireEvent.click(screen.getByRole('button', { name: /^Download Restore that failed kept from/ }));
    await vi.waitFor(() => expect(downloadBlob).toHaveBeenCalledWith(expect.any(Blob), expect.stringMatching(/^hops-restore-that-failed-/)));
  });

  it('scrubbable: downloads the scrubbed copy, no warning', async () => {
    vi.mocked(downloadDamagedCopy).mockResolvedValue(new Blob(['zip']));
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: /^Download Damaged copy kept from/ }));
    await vi.waitFor(() => expect(downloadBlob).toHaveBeenCalled());
    expect(downloadDamagedCopy).toHaveBeenCalledTimes(1);
    expect(downloadDamagedCopy).toHaveBeenCalledWith(copy.name, false);
    expect(vi.mocked(downloadBlob).mock.calls[0][1]).toBe('hops-damaged-copy-2026-11-25-050000.zip');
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
    expect(vi.mocked(downloadBlob).mock.calls[0][1]).toBe('hops-damaged-copy-as-it-is-2026-11-25-050000.zip');
  });
});

// Task 172: Check database moved to Settings › Database; the Backups page keeps one line pointing
// there, and the database notices point there too.
describe('BackupsPanel: the database check lives on Settings › Database', () => {
  it('shows no Check database and asks for no check (the old one-line pointer went, Task 187)', async () => {
    const { getDatabaseCheck } = await import('#lib/utils/api.ts');
    vi.mocked(getDatabaseCheck).mockClear();
    listed({ backups: [backup], problems: [] });
    render(BackupsPanel);
    await screen.findByRole('button', { name: ROW_RESTORE });
    expect(screen.queryByTestId('backup-database-line')).toBeNull();
    expect(screen.queryByRole('button', { name: /Check database/ })).toBeNull();
    expect(screen.queryByTestId('database-check')).toBeNull();
    expect(getDatabaseCheck).not.toHaveBeenCalled();
  });

  it('the damaged and couldn\'t-check notices point to Settings › Database', async () => {
    listed({
      backups: [backup],
      problems: [
        { kind: 'database-damaged', at: '2026-11-25T05:00:00Z', reason: 'part of the file can\'t be read' },
        { kind: 'database-unchecked', trigger: 'backup', at: '2026-11-25T05:00:00Z', reason: 'it took too long', fileUnchecked: true }
      ]
    });
    render(BackupsPanel);
    const damaged = await screen.findByText(/^HOPS's database is damaged/);
    expect(damaged.textContent).toContain('What the check found is on Settings › Database.');
    // Review R27-4: no bracket of the check's words, as on every other row and page.
    expect(damaged.textContent).toMatch(/^HOPS's database is damaged\. Restore a recent backup/);
    expect(damaged.textContent).not.toContain("part of the file can't be read");
    // Review 3.6c list r7, R7-7: the icon-only Restore button is named by its look, with its name in brackets.
    expect(damaged.textContent).toContain('Restore a recent backup: in the list below, click the circular-arrow button (Restore) on the row of one from before ');
    const unchecked = screen.getByText(/^HOPS couldn't check its database before a backup/);
    expect(unchecked.textContent).toContain('HOPS made the backup anyway');
    expect(unchecked.textContent).toContain('click Check database on Settings › Database');
    // Task 172: a check that couldn't run holds no clean-up any more, so the page never says it does.
    expect(unchecked.textContent).not.toMatch(/deletes no older backup|clean-up/);
  });

  // Only part of the saved data couldn't be checked, the file itself was: said as the notice and the
  // start's report say it, never also "doesn't know whether it is sound".
  it('a check that couldn\'t check part of the saved data says the file is sound, never "doesn\'t know"', async () => {
    listed({
      backups: [backup],
      problems: [{ kind: 'database-unchecked', trigger: 'start', at: '2026-11-25T05:00:00Z', reason: "your saved data: HOPS's database was busy" }]
    });
    render(BackupsPanel);
    const row = await screen.findByText(/^HOPS couldn't check part of its saved data when it started/);
    expect(row.textContent).toContain("your saved data: HOPS's database was busy. The database file itself was checked and is sound.");
    expect(row.textContent).not.toContain("doesn't know whether it is sound");
    expect(row.textContent).toContain('To check again, click Check database on Settings › Database.');
  });
});

// Task 172, after Task 187: the keep line's extra words.
describe('BackupsPanel: the keep line', () => {
  it('during the day after the upgrade, the sentence says the clean-ups wait (review #7)', async () => {
    listed({ backups: [backup], problems: [], retention: { count: 20, cleanupWaitUntil: '2026-11-26T09:00:00Z' } });
    render(BackupsPanel);
    expect(await screen.findByTestId('backup-retention')).toHaveTextContent(/The first clean-up after the upgrade waits until .*2026/);
  });

  it('a number that couldn\'t be read is said on the page', async () => {
    // Round 9, item 1: in the start-up notice's own words, as the server sends them.
    const unusable = 'HOPS can\'t use the saved value of "Number of backups kept", so it uses its default, 100.';
    listed({ backups: [backup], problems: [], retention: { count: 100, unusable } });
    render(BackupsPanel);
    expect((await screen.findByTestId('backup-retention')).textContent?.replace(/\s+/g, ' ').trim()).toBe(
      unusable + ' HOPS keeps every backup you pin, plus your newest 100 others. Change 100 in Settings › Global settings › Backups.'
    );
  });
});

// Task 169 S2: a manual backup made while HOPS couldn't check its database says so, in the
// answer's message and on its row.
describe('BackupsPanel: a backup made without a check', () => {
  it('the row and the message say it may hold the same damage', async () => {
    const made = { ...backup, name: 'hops-backup-2026-11-25_06-00-00_manual.db', pinned: true, unchecked: true };
    listed({ backups: [made], problems: [] });
    const { createBackup } = await import('#lib/utils/api.ts');
    vi.mocked(createBackup).mockResolvedValue({ success: true, name: made.name, path: made.name, message: '', unchecked: true });
    render(BackupsPanel);
    expect((await screen.findByTestId('backup-unchecked')).textContent).toContain("Made while HOPS couldn't check its database, so it may hold the same damage.");
    await fireEvent.click(screen.getByRole('button', { name: /Create backup/ }));
    expect(await screen.findByText(/but HOPS couldn't check its database first, so this backup may hold the same damage/)).toBeTruthy();
  });
});

// Task 169 T4: the Restore question warns when the backup was made without a check.
describe('BackupsPanel: restoring a backup made without a check', () => {
  it('the Restore dialog says so', async () => {
    const made = { ...backup, unchecked: true };
    listed({ backups: [made], problems: [] });
    render(BackupsPanel);
    await fireEvent.click(await screen.findByRole('button', { name: ROW_RESTORE }));
    expect(await screen.findByRole('dialog')).toHaveTextContent(
      "made while HOPS couldn't check its database, so it may hold the same damage; HOPS checks it before restoring and refuses it if it is damaged"
    );
  });
});
