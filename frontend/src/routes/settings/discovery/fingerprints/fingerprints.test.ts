import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { writable, get } from 'svelte/store';
import { toast } from '$lib/stores/toast';

vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('$lib/stores/auth', () => ({
  isAuthenticated: writable(true),
  waitForAuthChecked: vi.fn(async () => {}),
}));
vi.mock('$lib/stores/confirmModal', () => ({ confirm: vi.fn(async () => true) }));
vi.mock('$lib/utils/api', async () => ({
  ...(await vi.importActual<object>('$lib/utils/api')),
  getDiscoveryCategories: vi.fn(),
  listFingerprints: vi.fn(),
  createFingerprint: vi.fn(),
  updateFingerprint: vi.fn(),
  deleteFingerprint: vi.fn(),
  setFingerprintBuiltinOff: vi.fn(),
  importFingerprints: vi.fn(),
  exportFingerprints: vi.fn(),
  getSiteIcon: vi.fn(),
}));

import * as api from '$lib/utils/api';
import * as nav from '$app/navigation';
import { categoryList } from '../../../../test/discoveryCategoryFixture';
import Page from './+page.svelte';

const m = api as unknown as Record<string, ReturnType<typeof vi.fn>>;

function fp(over: Record<string, unknown> = {}) {
  return { hash: -1338575550, name: 'Pi-hole', category: 'network', icon: 'pi-hole', source: 'added', enabled: true, ...over };
}

beforeEach(() => {
  Object.values(m).forEach((f) => f.mockReset?.());
  m.listFingerprints.mockResolvedValue({ fingerprints: [fp()], limit: 5000 });
  m.getDiscoveryCategories.mockResolvedValue(categoryList());
});

describe('Icon fingerprints page', () => {
  it('shows the site icon, name, category, icon and the source badge for each row, never the number', async () => {
    const pic = '/api/discovery/fingerprints/-1338575550/site-icon';
    m.listFingerprints.mockResolvedValue({
      fingerprints: [
        fp({ hasSiteIcon: true }),
        fp({ hash: 5, name: 'Imported one', category: 'media', icon: 'mdi:play', source: 'imported' }),
        fp({ hash: 7, name: 'Shipped one', source: 'builtin', icon: '' }),
      ],
      limit: 5000,
    });
    render(Page);
    const table = (await screen.findByText('Pi-hole')).closest('table')!;
    const heads = within(table).getAllByRole('columnheader').map((h) => h.textContent);
    expect(heads).toEqual(['Icon', 'Name', 'Category', 'Site icon', 'Source']);
    expect(table.textContent).not.toMatch(/1338575550/);
    expect(table.textContent).not.toMatch(/icon number/i);
    const row = screen.getByText('Pi-hole').closest('tbody')!;
    // A stored picture is loaded from its own admin-only address, lazily: the list never carries pictures.
    const img = within(row).getByAltText('Site icon') as HTMLImageElement;
    expect(img.getAttribute('src')).toBe(pic);
    expect(img.getAttribute('loading')).toBe('lazy');
    expect(table.innerHTML).not.toContain('data:');
    expect(within(row).getByText('Network')).toBeTruthy();
    expect(within(row).getByText('pi-hole')).toBeTruthy();
    expect(within(row).getByText('Yours')).toBeTruthy();
    // No picture: the fingerprint's own icon, else the ? icon; never blank.
    const imported = screen.getByText('Imported one').closest('tbody')!;
    expect(within(imported).getByText('Imported')).toBeTruthy();
    expect(within(imported).getByTestId('site-icon-fallback')).toBeTruthy();
    const shipped = screen.getByText('Shipped one').closest('tbody')!;
    expect(within(shipped).getByText('Built-in')).toBeTruthy();
    expect(within(shipped).getByTestId('site-icon-none')).toBeTruthy();
  });

  it('a "Known as" link (?hash=) shows that one fingerprint, named in the search box, never the number', async () => {
    m.listFingerprints.mockResolvedValue({ fingerprints: [fp(), fp({ hash: 9, name: 'Jellyfin' })], limit: 5000 });
    render(Page);
    await screen.findByText('Jellyfin');
    const after = (nav.afterNavigate as unknown as ReturnType<typeof vi.fn>).mock.calls.at(-1)![0];
    after({ to: { url: new URL('http://hops.invalid/settings/discovery/fingerprints?hash=9') } });
    await waitFor(() => expect(screen.queryByText('Pi-hole')).toBeNull());
    expect(screen.getByText('Jellyfin')).toBeTruthy();
    expect((screen.getByRole('searchbox', { name: 'Search' }) as HTMLInputElement).value).toBe('Jellyfin');
  });

  it('added rows have Edit and Delete; a built-in has Turn off and neither', async () => {
    m.listFingerprints.mockResolvedValue({ fingerprints: [fp(), fp({ hash: 7, name: 'Shipped one', source: 'builtin' })], limit: 5000 });
    render(Page);
    const added = (await screen.findByText('Pi-hole')).closest('tbody')!;
    expect(within(added).getByRole('button', { name: /Edit/ })).toBeTruthy();
    expect(within(added).getByRole('button', { name: /Delete/ })).toBeTruthy();
    expect(within(added).queryByRole('button', { name: /Turn off/ })).toBeNull();
    const built = screen.getByText('Shipped one').closest('tbody')!;
    expect(within(built).getByRole('button', { name: /^Turn off/ })).toBeTruthy();
    expect(within(built).queryByRole('button', { name: /Edit/ })).toBeNull();
    expect(within(built).queryByRole('button', { name: /Delete/ })).toBeNull();
  });

  it('Turn off calls the endpoint and the row then shows Off with Turn on', async () => {
    const built = fp({ hash: 7, name: 'Shipped one', source: 'builtin' });
    m.listFingerprints
      .mockResolvedValueOnce({ fingerprints: [built], limit: 5000 })
      .mockResolvedValue({ fingerprints: [{ ...built, enabled: false }], limit: 5000 });
    m.setFingerprintBuiltinOff.mockResolvedValue(undefined);
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: /^Turn off/ }));
    await waitFor(() => expect(m.setFingerprintBuiltinOff).toHaveBeenCalledWith(7, true));
    const row = (await screen.findByText(/^Off$/)).closest('tbody')!;
    expect(within(row).getByRole('button', { name: /^Turn on/ })).toBeTruthy();
    await fireEvent.click(within(row).getByRole('button', { name: /^Turn on/ }));
    await waitFor(() => expect(m.setFingerprintBuiltinOff).toHaveBeenCalledWith(7, false));
  });

  it('a switched-off built-in and your own row on the same hash both show; a refused Turn on says why on its row', async () => {
    const built = fp({ hash: 7, name: 'Shipped one', source: 'builtin', enabled: false });
    const own = fp({ hash: 7, name: 'My own one', source: 'added' });
    m.listFingerprints.mockResolvedValue({ fingerprints: [built, own], limit: 5000 });
    m.setFingerprintBuiltinOff.mockRejectedValue(new Error('Your own fingerprint "My own one" uses this icon. Delete your own one first, then turn this one back on.'));
    render(Page);
    const ownRow = (await screen.findByText('My own one')).closest('tbody')!;
    expect(within(ownRow).getByRole('button', { name: /Delete/ })).toBeTruthy();
    const row = screen.getByText('Shipped one').closest('tbody')!;
    await fireEvent.click(within(row).getByRole('button', { name: /^Turn on/ }));
    await waitFor(() => expect(within(row).getByRole('alert').textContent).toMatch(/Delete your own one first/));
    expect(within(ownRow).queryByRole('alert')).toBeNull();
  });

  it('shows the honest built-in empty state when there are none', async () => {
    m.listFingerprints.mockResolvedValue({ fingerprints: [], limit: 5000 });
    render(Page);
    expect(await screen.findByText(/This version ships no built-in fingerprints/)).toBeTruthy();
  });

  it('the Built-in filter with none shows the same note', async () => {
    render(Page);
    await screen.findByText('Pi-hole');
    await fireEvent.click(screen.getByRole('button', { name: /^Built-in/ }));
    expect(screen.getByText(/This version ships no built-in fingerprints/)).toBeTruthy();
    expect(screen.queryByText('Pi-hole')).toBeNull();
  });

  it('filters by text', async () => {
    m.listFingerprints.mockResolvedValue({ fingerprints: [fp(), fp({ hash: 9, name: 'Jellyfin' })], limit: 5000 });
    render(Page);
    await screen.findByText('Jellyfin');
    await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: 'jelly' } });
    expect(screen.queryByText('Pi-hole')).toBeNull();
    expect(screen.getByText('Jellyfin')).toBeTruthy();    // One count: "Found n of m" beside the search; no "Showing n of m" under a short list (rulebook 47 as amended).
    expect(screen.getByText('Found 1 of 2')).toBeTruthy();
    expect(screen.queryByText(/^Showing/)).toBeNull();
    // No match: "Nothing matches …" with Clear search, which brings every row back.
    await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: 'zzz' } });
    expect(screen.getByText('Nothing matches "zzz".')).toBeTruthy();
    await fireEvent.click(screen.getByRole('button', { name: 'Clear search' }));
    expect(screen.getByText('Pi-hole')).toBeTruthy();
    expect(screen.queryByText(/Showing/)).toBeNull();
    // The chips' counts are totals: "n in all".
    expect(screen.getByRole('button', { name: 'All 2 in all' })).toBeTruthy();
  });

  it('pages the list with the shared pager: 50 rows by default, rows per page remembered', async () => {
    localStorage.removeItem('hops-rows-per-page:settings-fingerprints');
    const many = Array.from({ length: 250 }, (_, i) => fp({ hash: i + 1, name: `Item ${i + 1}` }));
    m.listFingerprints.mockResolvedValue({ fingerprints: many, limit: 5000 });
    render(Page);
    await screen.findByText('Item 1');
    expect(document.querySelectorAll('tbody.fingerprint').length).toBe(50); // one <tbody> per fingerprint
    const nav = screen.getByRole('navigation', { name: 'Fingerprints pages' });
    expect(nav.textContent).toContain('Page 1 of 5');
    await fireEvent.click(screen.getByRole('button', { name: 'Next page' }));
    expect(nav.textContent).toContain('Page 2 of 5');
    expect(screen.queryByText('Item 1')).toBeNull();
    await fireEvent.change(screen.getByLabelText('Rows per page'), { target: { value: '100' } });
    expect(document.querySelectorAll('tbody.fingerprint').length).toBe(100);
    expect(screen.getByText('Item 51')).toBeTruthy(); // the first row on screen stays in view
    expect(localStorage.getItem('hops-rows-per-page:settings-fingerprints')).toBe('100');
    localStorage.removeItem('hops-rows-per-page:settings-fingerprints');
  });

  it('an API error shows a visible banner with Retry, never an empty table', async () => {
    m.listFingerprints.mockRejectedValueOnce(new Error('database is locked'));
    render(Page);
    const alert = await screen.findByRole('alert');
    expect(alert.textContent).toContain('database is locked');
    expect(screen.queryByRole('table')).toBeNull();
    expect(screen.queryByText(/ships no built-in/)).toBeNull();
    await fireEvent.click(within(alert).getByRole('button', { name: 'Retry' }));
    expect(await screen.findByText('Pi-hole')).toBeTruthy();
  });

  async function openAddAndGet(answer: Record<string, unknown>) {
    m.getSiteIcon.mockResolvedValue(answer);
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: /Add fingerprint/ }));
    const dialog = await screen.findByRole('dialog', { name: 'Add fingerprint' });
    await fireEvent.input(within(dialog).getByLabelText('Site address'), { target: { value: 'http://192.0.2.7:3000' } });
    await fireEvent.click(within(dialog).getByRole('button', { name: 'Get icon' }));
    await waitFor(() => expect(m.getSiteIcon).toHaveBeenCalledWith('http://192.0.2.7:3000'));
    return dialog;
  }

  it('Add: asks for the site address, never a number; Get icon shows the picture, then Create saves it', async () => {
    const PIC = 'data:image/png;base64,iVBORw0KGgo=';
    m.createFingerprint.mockResolvedValue(fp({ hash: 4242, name: 'Thing', siteIcon: PIC }));
    const dialog = await openAddAndGet({ reached: true, dataUrl: PIC, hash: 4242 });
    expect(within(dialog).queryByLabelText(/number/i)).toBeNull();
    expect(((await within(dialog).findByAltText('Site icon')) as HTMLImageElement).getAttribute('src')).toBe(PIC);
    expect(dialog.textContent).not.toMatch(/4242/);
    await fireEvent.input(within(dialog).getByLabelText(/^Name/), { target: { value: 'Thing' } });
    await fireEvent.click(within(dialog).getByRole('button', { name: /Create/ }));
    await waitFor(() => expect(m.createFingerprint).toHaveBeenCalledWith(expect.objectContaining({ hash: 4242, name: 'Thing', siteIcon: PIC })));
  });

  it('Add: Create before Get icon says to get the icon first', async () => {
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: /Add fingerprint/ }));
    await fireEvent.input(await screen.findByLabelText(/^Name/), { target: { value: 'Thing' } });
    await fireEvent.click(screen.getByRole('button', { name: /Create/ }));
    expect(await screen.findByText(/Get the site's icon first/)).toBeTruthy();
    expect(m.createFingerprint).not.toHaveBeenCalled();
  });

  it('Add: each Get icon problem is said plainly and nothing is offered to save', async () => {
    for (const [answer, words] of [
      [{ reached: false, problem: 'no-answer', error: 'nothing answered on that port (connection refused)' }, /no answer from that address \(nothing answered on that port/],
      [{ reached: true, problem: 'no-icon' }, /That site has no icon/],
      [{ reached: true, problem: 'unreadable' }, /That site's icon couldn't be read, so it can't be recognised by its icon/],
    ] as const) {
      const dialog = await openAddAndGet(answer);
      expect((await within(dialog).findByRole('alert')).textContent).toMatch(words);
      expect(within(dialog).queryByAltText('Site icon')).toBeNull();
      document.body.innerHTML = '';
    }
  });

  it('Add: an address with a path uses the main page icon and says so', async () => {
    const dialog = await openAddAndGet({ reached: true, dataUrl: 'data:image/png;base64,iVBORw0KGgo=', hash: 7, usedRoot: true });
    expect((await within(dialog).findByTestId('fp-used-root')).textContent).toBe("HOPS uses the site's main page icon, as a scan does.");
  });

  it('Add: a main page that sends visitors elsewhere says where, with no picture to save', async () => {
    const dialog = await openAddAndGet({ reached: true, problem: 'elsewhere', elsewhere: '192.0.2.7:8443' });
    expect((await within(dialog).findByRole('alert')).textContent).toBe('That site sends visitors to another address (192.0.2.7:8443). Type that address instead.');
    expect(within(dialog).queryByAltText('Site icon')).toBeNull();
  });

  it('Add: an icon already recognised says so with a link, and Create is off', async () => {
    const dialog = await openAddAndGet({ reached: true, dataUrl: 'data:image/png;base64,iVBORw0KGgo=', hash: 99, known: { name: 'Jellyfin', source: 'added' } });
    const link = await within(dialog).findByRole('link', { name: 'Already recognised as "Jellyfin"' });
    expect(link.getAttribute('href')).toBe('/settings/discovery/fingerprints?hash=99');
    expect((within(dialog).getByRole('button', { name: /Create/ }) as HTMLButtonElement).disabled).toBe(true);
  });

  it('Add: the server refusal shows inline and the form stays open', async () => {
    m.createFingerprint.mockRejectedValue(new Error('This site icon is already recognised as Jellyfin.'));
    const dialog = await openAddAndGet({ reached: true, dataUrl: 'data:image/png;base64,iVBORw0KGgo=', hash: 123 });
    await fireEvent.input(within(dialog).getByLabelText(/^Name/), { target: { value: 'Thing' } });
    await fireEvent.click(within(dialog).getByRole('button', { name: /Create/ }));
    expect(await screen.findByText('This site icon is already recognised as Jellyfin.')).toBeTruthy();
    expect(m.createFingerprint).toHaveBeenCalledWith(expect.objectContaining({ hash: 123, name: 'Thing' }));
    expect(within(dialog).getByLabelText('Site address')).toBeTruthy();
  });

  it('Edit: shows the stored picture read-only and Save sends only the changed fields to PATCH', async () => {
    const PIC = '/api/discovery/fingerprints/-1338575550/site-icon';
    m.listFingerprints.mockResolvedValue({ fingerprints: [fp({ hasSiteIcon: true })], limit: 5000 });
    m.updateFingerprint.mockResolvedValue(fp({ name: 'Pi-hole 6' }));
    render(Page);
    await fireEvent.click(within((await screen.findByText('Pi-hole')).closest('tbody')!).getByRole('button', { name: /Edit/ }));
    const dialog = await screen.findByRole('dialog', { name: 'Edit fingerprint' });
    expect((within(dialog).getByAltText('Site icon') as HTMLImageElement).getAttribute('src')).toBe(PIC);
    expect(within(dialog).queryByLabelText('Site address')).toBeNull();
    expect(dialog.textContent).not.toMatch(/1338575550/);
    await fireEvent.input(within(dialog).getByLabelText(/^Name/), { target: { value: 'Pi-hole 6' } });
    await fireEvent.click(within(dialog).getByRole('button', { name: /Save/ }));
    await waitFor(() => expect(m.updateFingerprint).toHaveBeenCalledWith(-1338575550, { name: 'Pi-hole 6' }));
    const patch = m.updateFingerprint.mock.calls[0][1];
    expect(Object.keys(patch)).toEqual(['name']);
  });

  it('uploaded-icon ids show a custom-icon placeholder when no image loads', async () => {
    render(Page);
    const row = (await screen.findByText('Pi-hole')).closest('tbody')!;
    const img = row.querySelector('img') as HTMLImageElement;
    await fireEvent.error(img);
    expect(within(row).getByTestId('custom-icon')).toBeTruthy();
  });

  it('a 5,000-line import report renders a bounded number of rows, refused findable', async () => {
    const lines = Array.from({ length: 5000 }, (_, i) => ({ line: i + 2, status: i === 4990 ? 'refused' : 'added', hash: i, detail: i === 4990 ? 'bad icon' : '' }));
    m.importFingerprints.mockResolvedValue({ added: 4999, skipped: 0, refused: 1, blankLines: 0, summary: 's', lines });
    render(Page);
    await screen.findByText('Pi-hole');
    const input = document.querySelector('input[type="file"]') as HTMLInputElement;
    await fireEvent.change(input, { target: { files: [new File(['x'], 'a.csv')] } });
    const table = await screen.findByRole('table', { name: 'Import report' });
    expect(within(table).getAllByRole('row').length).toBeLessThanOrEqual(201);
    expect(screen.getByRole('navigation', { name: 'Import report lines pages' }).textContent).toContain('Page 1 of 100');
    await fireEvent.click(screen.getByLabelText(/Refused only/));
    expect(within(screen.getByRole('table', { name: 'Import report' })).getByText('bad icon')).toBeTruthy();
    expect(within(screen.getByRole('table', { name: 'Import report' })).getAllByRole('row').length).toBe(2);
  });

  it('lines filed under Other: a summary that stays after Dismiss, their own filter, and Refused only keeps them', async () => {
    const lines = [
      { line: 2, status: 'added', hash: 1, detail: 'Good' },
      { line: 3, status: 'added', hash: 2, detail: 'Lab app (filed under Other: there is no category "lab")', filedUnderOther: true },
      { line: 4, status: 'refused', hash: 3, detail: 'bad icon' },
    ];
    m.importFingerprints.mockResolvedValue({ added: 2, skipped: 0, refused: 1, blankLines: 0, filedUnderOther: 1, summary: 's', lines });
    render(Page);
    await screen.findByText('Pi-hole');
    const input = document.querySelector('input[type="file"]') as HTMLInputElement;
    await fireEvent.change(input, { target: { files: [new File(['x'], 'a.csv')] } });
    // Task 74 (D11): first what the import will do, then Import.
    await fireEvent.click(await screen.findByRole('button', { name: 'Import 2 fingerprints' }));
    const notice = await screen.findByTestId('filed-under-other');
    expect(notice.textContent).toContain("1 line was added under Other: its category isn't on this HOPS (see Detail).");
    const rows = () => within(screen.getByRole('table', { name: 'Import report' })).getAllByRole('row').slice(1).map((r) => r.textContent);
    await fireEvent.click(screen.getByLabelText(/Refused only/));
    expect(rows()).toHaveLength(2);
    expect(rows().join(' ')).toContain('filed under Other');
    await fireEvent.click(screen.getByLabelText(/Filed under Other only/));
    expect(rows()).toHaveLength(1);
    await fireEvent.click(screen.getByRole('button', { name: 'Dismiss report' }));
    expect(screen.queryByRole('table', { name: 'Import report' })).toBeNull();
    expect(screen.getByTestId('filed-under-other').textContent).toContain('1 line was added under Other');
  });

  it('an expired session says so', async () => {
    m.exportFingerprints.mockRejectedValue(new Error('SESSION_EXPIRED'));
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: /Export/ }));
    expect((await screen.findByRole('alert')).textContent).toContain("You've been signed out. Reload the page, then sign in again");
  });

  it('Delete confirms, then calls DELETE and refreshes', async () => {
    m.deleteFingerprint.mockResolvedValue(undefined);
    render(Page);
    await fireEvent.click(within((await screen.findByText('Pi-hole')).closest('tbody')!).getByRole('button', { name: /Delete/ }));
    await waitFor(() => expect(m.deleteFingerprint).toHaveBeenCalledWith(-1338575550));
    await waitFor(() => expect(m.listFingerprints).toHaveBeenCalledTimes(2));
  });

  it('a failed Delete shows an error banner', async () => {
    m.deleteFingerprint.mockRejectedValue(new Error('cannot delete right now'));
    render(Page);
    await fireEvent.click(within((await screen.findByText('Pi-hole')).closest('tbody')!).getByRole('button', { name: /Delete/ }));
    expect((await screen.findByRole('alert')).textContent).toContain('cannot delete right now');
  });

  describe('Import', () => {
    const file = () => new File(['hash,name,category,icon\n1,A,media,mdi:x\n'], 'fp.csv', { type: 'text/csv' });
    const input = () => document.querySelector('input[type="file"]') as HTMLInputElement;

    it('is a single CSV file input', async () => {
      render(Page);
      await screen.findByText('Pi-hole');
      expect(input().accept).toBe('.csv,text/csv');
      expect(input().multiple).toBe(false);
    });

    it('shows the per-line report with counts, then refreshes the list', async () => {
      m.importFingerprints.mockResolvedValue({
        added: 1, skipped: 1, refused: 1, blankLines: 0, summary: '1 added, 1 skipped, 1 refused',
        lines: [
          { line: 2, status: 'added', hash: 111, detail: '' },
          { line: 3, status: 'skipped', hash: 222, detail: 'Already known as Jellyfin' },
          { line: 4, status: 'refused', hash: 333, detail: 'Unknown category "foo"' },
        ],
      });
      render(Page);
      await screen.findByText('Pi-hole');
      await fireEvent.change(input(), { target: { files: [file()] } });
      // Task 74 (D11): the preview first (nothing stored), each line saying what it will do; then Import.
      expect((await screen.findByTestId('import-preview')).textContent).toContain('would add 1, skip 1 and refuse 1');
      expect(m.importFingerprints).toHaveBeenLastCalledWith(expect.any(File), true);
      expect(screen.getByText('Will be skipped')).toBeTruthy();
      await fireEvent.click(screen.getByRole('button', { name: 'Import 1 fingerprint' }));
      expect(await screen.findByText('1 added, 1 skipped, 1 refused')).toBeTruthy();
      expect(m.importFingerprints).toHaveBeenLastCalledWith(expect.any(File), false);
      const table = screen.getByRole('table', { name: 'Import report' });
      expect(within(table).getAllByRole('columnheader').map((h) => h.textContent)).toEqual(['Line', 'Result', 'Detail']);
      expect(table.textContent).not.toMatch(/111|222|333/);
      for (const h of ['Line', 'Result', 'Detail']) expect(within(table).getByRole('columnheader', { name: h })).toBeTruthy();
      expect(within(table).getByText('Unknown category "foo"')).toBeTruthy();
      expect(within(table).getByText('Already known as Jellyfin')).toBeTruthy();
      expect(m.importFingerprints).toHaveBeenCalledTimes(2);
      await waitFor(() => expect(m.listFingerprints).toHaveBeenCalledTimes(2));
    });

    it('shows a banner when lines failed with a database error', async () => {
      m.importFingerprints.mockResolvedValue({
        added: 0, skipped: 0, refused: 2, blankLines: 0, storeErrors: 2, summary: '0 added, 0 skipped, 2 refused',
        lines: [
          { line: 2, status: 'refused', hash: '1', detail: 'could not be stored: disk full' },
          { line: 3, status: 'refused', hash: '2', detail: 'could not be stored: disk full' },
        ],
      });
      render(Page);
      await screen.findByText('Pi-hole');
      await fireEvent.change(input(), { target: { files: [file()] } });
      // The preview stores nothing, so it says the lines couldn't be checked (review RT7).
      const banner = await screen.findByText("2 lines couldn't be checked because of a database error; see Settings › Logs.");
      expect(banner.closest('[role="alert"]')).toBeTruthy();
    });

    it("a refused file shows the server's reason (the expected header) and imports nothing", async () => {
      m.importFingerprints.mockRejectedValue(new Error('The first line must be exactly: hash,name,category,icon'));
      render(Page);
      await screen.findByText('Pi-hole');
      await fireEvent.change(input(), { target: { files: [file()] } });
      const alert = await screen.findByText(/must be exactly: hash,name,category,icon/);
      expect(alert.closest('[role="alert"]')).toBeTruthy();
      expect(screen.queryByRole('table', { name: 'Import report' })).toBeNull();
    });
  });

  describe('Export', () => {
    const HEAD = 'hash,name,category,icon\n';
    function spies() {
      const create = vi.fn(() => 'blob:x');
      Object.assign(URL, { createObjectURL: create, revokeObjectURL: vi.fn() });
      const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
      return { create, click };
    }
    const exportBtn = async () => fireEvent.click(await screen.findByRole('button', { name: /Export/ }));

    it('downloads the CSV and says how many were exported', async () => {
      m.exportFingerprints.mockResolvedValue(new Blob([HEAD + '1,A,network,\n2,B,media,\n'], { type: 'text/csv' }));
      const { create, click } = spies();
      render(Page);
      await screen.findByText('Pi-hole');
      await exportBtn();
      await waitFor(() => expect(click).toHaveBeenCalled());
      expect(create).toHaveBeenCalled();
      expect(get(toast).some((t) => t.message === 'Exported 2 fingerprints')).toBe(true);
      click.mockRestore();
    });

    it('says "Exported 1 fingerprint" for one row', async () => {
      m.exportFingerprints.mockResolvedValue(new Blob([HEAD + '1,A,network,\n'], { type: 'text/csv' }));
      const { click } = spies();
      render(Page);
      await screen.findByText('Pi-hole');
      await exportBtn();
      await waitFor(() => expect(click).toHaveBeenCalled());
      expect(get(toast).some((t) => t.message === 'Exported 1 fingerprint')).toBe(true);
      click.mockRestore();
    });

    it('with none of your own, says so and downloads nothing', async () => {
      m.listFingerprints.mockResolvedValue({ fingerprints: [fp({ source: 'builtin' })], limit: 5000 });
      const { create } = spies();
      render(Page);
      await screen.findByText('Pi-hole');
      await exportBtn();
      expect((await screen.findByRole('alert')).textContent).toContain("There are no fingerprints of your own to export. Built-in fingerprints aren't exported: they come with HOPS.");
      expect(m.exportFingerprints).not.toHaveBeenCalled();
      expect(create).not.toHaveBeenCalled();
    });

    it('a server file with only the heading line gives the same message and no download', async () => {
      m.exportFingerprints.mockResolvedValue(new Blob([HEAD], { type: 'text/csv' }));
      const { create } = spies();
      render(Page);
      await screen.findByText('Pi-hole');
      await exportBtn();
      expect((await screen.findByRole('alert')).textContent).toContain('There are no fingerprints of your own to export.');
      expect(create).not.toHaveBeenCalled();
    });

    it('if the list failed to load, the server still answers', async () => {
      m.listFingerprints.mockRejectedValue(new Error('down'));
      m.exportFingerprints.mockResolvedValue(new Blob([HEAD + '1,A,network,\n'], { type: 'text/csv' }));
      const { click } = spies();
      render(Page);
      await exportBtn();
      await waitFor(() => expect(click).toHaveBeenCalled());
      expect(m.exportFingerprints).toHaveBeenCalled();
      click.mockRestore();
    });
  });

  it('a failed Export shows an error banner', async () => {
    m.exportFingerprints.mockRejectedValue(new Error('export blew up'));
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: /Export/ }));
    expect((await screen.findByRole('alert')).textContent).toContain('export blew up');
  });
});
