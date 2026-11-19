// Task 63: Your categories at the bottom of Settings › Discovery › Detectors, the same section,
// Edit category dialog and delete flow as Settings › Icons and Settings › Backgrounds, with icons
// (owner ruling AI3) and what uses each category. Every Category drop-down reads the server's list.
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { writable } from 'svelte/store';

vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('$lib/stores/auth', () => ({
  isAuthenticated: writable(true),
  waitForAuthChecked: vi.fn(async () => {}),
}));
const confirmMock = vi.hoisted(() => vi.fn());
vi.mock('$lib/stores/confirmModal', async () => ({
  ...(await vi.importActual<object>('$lib/stores/confirmModal')),
  confirm: confirmMock,
}));
vi.mock('$lib/utils/api', async () => ({
  ...(await vi.importActual<object>('$lib/utils/api')),
  listDetectors: vi.fn(),
  getDiscoveryCategories: vi.fn(),
  createDiscoveryCategory: vi.fn(),
  updateDiscoveryCategory: vi.fn(),
  deleteDiscoveryCategory: vi.fn(),
}));

import * as api from '$lib/utils/api';
import { CategoryNotEmptyError } from '$lib/utils/api';
import { categoryList } from '../../../../test/discoveryCategoryFixture';
import Page from './+page.svelte';

const m = api as unknown as Record<string, ReturnType<typeof vi.fn>>;

function det(over: Record<string, unknown> = {}) {
  return {
    id: 'user/lab-app', name: 'Lab app', icon: '', category: 'lab', description: '', ports: [80],
    paths: [], urlPath: '', bodyContains: ['lab app'], titleContains: [], headerKeys: [], faviconHashes: [],
    bodyPatterns: [], titlePatterns: [], headerPatterns: [], certNames: [], certPatterns: [],
    confidence: 'high', enabled: true, source: 'user', ...over,
  };
}

const mine = () =>
  categoryList([
    { slug: 'lab', name: 'Lab', icon: 'mdi:flask', uses: { detectors: 1, fingerprints: 2, results: 3, latestResults: 1 } },
    { slug: 'spare', name: 'Spare', icon: 'mdi:folder' },
  ]);

beforeEach(() => {
  Object.values(m).forEach((f) => f.mockReset?.());
  confirmMock.mockReset();
  m.listDetectors.mockResolvedValue({ detectors: [det()], problems: [] });
  m.getDiscoveryCategories.mockResolvedValue(mine());
});

const section = () => screen.findByRole('list', { name: 'Your detector categories' });
/** A row's words without its buttons (Edit…, Delete). */
const rowText = (li: Element) => {
  const c = li.cloneNode(true) as Element;
  c.querySelectorAll('button').forEach((b) => b.remove());
  return c.textContent!.replace(/\s+/g, ' ').trim();
};

describe('Settings › Discovery › Detectors: Your categories', () => {
  it('lists your own categories with their icons and uses, and the shared built-in hint', async () => {
    render(Page);
    const ul = await section();
    expect([...ul.querySelectorAll(':scope > li')].map(rowText)).toEqual([
      'Lab 1 detector · 2 fingerprints · 3 scan results (1 in the latest scan)',
      'Spare 0 detectors · 0 fingerprints · 0 scan results',
    ]);
    // Each shows its own icon (owner ruling AI3), as the built-in ones do.
    expect([...ul.querySelectorAll('[data-category-icon]')].map((e) => e.getAttribute('data-category-icon'))).toEqual(['mdi:flask', 'mdi:folder']);
    expect(within(ul).queryByRole('button', { name: 'Change the icon of category Lab' })).toBeNull();
    // Labelled small buttons, as Your icons' rows: Edit… (it opens a dialog) and Delete.
    const lab = ul.querySelector(':scope > li')!;
    expect([...lab.querySelectorAll('button')].map((b) => b.textContent!.trim())).toEqual(['Edit…', 'Delete']);
    expect(within(ul).getByRole('button', { name: 'Edit category Lab' })).toBeTruthy();
    expect(screen.getByText("Built-in categories can't be changed or deleted, but you can use them.")).toBeTruthy();
    expect(screen.getByRole('heading', { name: 'Your detector categories' })).toBeTruthy();
    expect(screen.queryByRole('list', { name: 'Built-in categories' })).toBeNull();
    expect(within(ul).queryByRole('button', { name: 'Delete category Media' })).toBeNull();
    // The detector's category is named from the server's list.
    expect(screen.getAllByText('Lab').length).toBeGreaterThan(1);
  });

  it('creates a category with a name (the one add form, the folder icon), then Edit… opens on it; a taken or built-in name is refused first', async () => {
    render(Page);
    await section();
    await fireEvent.input(screen.getByLabelText('New category name'), { target: { value: 'media' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Add category' }));
    expect((await screen.findByText('There is already a category called "media".')).getAttribute('role')).toBe('alert');
    expect(m.createDiscoveryCategory).not.toHaveBeenCalled();
    m.createDiscoveryCategory.mockResolvedValue({ slug: 'rack', name: 'Rack', icon: 'mdi:folder', builtin: false });
    m.getDiscoveryCategories.mockResolvedValue(categoryList([{ slug: 'rack', name: 'Rack' }]));
    await fireEvent.input(screen.getByLabelText('New category name'), { target: { value: ' Rack ' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Add category' }));
    // No Icon field in the add form (Task 85): the folder, then THE Edit category dialog to choose the icon.
    const form = document.querySelector('[data-category-add-form]') as HTMLElement;
    expect(within(form).queryByText('Icon')).toBeNull();
    expect(within(form).queryByRole('button', { name: /Edit icon/ })).toBeNull();
    await waitFor(() => expect(m.createDiscoveryCategory).toHaveBeenCalledWith({ name: 'Rack', icon: 'mdi:folder' }));
    await waitFor(async () => expect((await section()).textContent).toContain('Rack'));
    const dlg = await screen.findByRole('dialog', { name: 'Edit category' });
    expect((within(dlg).getByLabelText('Name') as HTMLInputElement).value).toBe('Rack');
    expect(within(dlg).getByTestId('icon-summary-text').textContent).toContain('mdi:folder');
  });

  it('added, but the category list couldn’t be reloaded: said as such, never "Couldn’t add" (Task 85 fix round 1)', async () => {
    render(Page);
    await section();
    m.createDiscoveryCategory.mockResolvedValue({ slug: 'rack', name: 'Rack', icon: 'mdi:folder', builtin: false });
    m.getDiscoveryCategories.mockRejectedValue(new Error('the server is busy'));
    const form = document.querySelector('[data-category-add-form]') as HTMLElement;
    await fireEvent.input(within(form).getByLabelText('New category name'), { target: { value: 'Rack' } });
    await fireEvent.click(within(form).getByRole('button', { name: 'Add category' }));
    const err = await within(form).findByTestId('category-reload-error');
    expect(err.textContent).toBe(`Added "Rack", but the list couldn't be reloaded: the server is busy. Reload the page to see it.`);
    expect(form.textContent).not.toContain("Couldn't add");
    expect(screen.queryByRole('dialog', { name: 'Edit category' })).toBeNull();
  });

  it('Edit… opens the one Edit category dialog: Name and Icon, Cancel and Save', async () => {
    m.updateDiscoveryCategory.mockResolvedValue({});
    render(Page);
    await section();
    await fireEvent.click(screen.getByRole('button', { name: 'Edit category Spare' }));
    const dlg = await screen.findByRole('dialog', { name: 'Edit category' });
    expect(within(dlg).getByText('Icon')).toBeTruthy();
    expect(within(dlg).getByRole('button', { name: /Edit icon/ })).toBeTruthy();
    expect(within(dlg).getByRole('button', { name: 'Cancel' })).toBeTruthy();
    await fireEvent.input(within(dlg).getByLabelText('Name'), { target: { value: 'Extra' } });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    // Only what changed is sent: the icon stayed the folder.
    await waitFor(() => expect(m.updateDiscoveryCategory).toHaveBeenCalledWith('spare', { name: 'Extra' }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Edit category' })).toBeNull());
  });

  it('a failed save stays open and says why; a name already taken is refused first', async () => {
    m.updateDiscoveryCategory.mockRejectedValue(new Error('disk full'));
    render(Page);
    await section();
    await fireEvent.click(screen.getByRole('button', { name: 'Edit category Spare' }));
    const dlg = await screen.findByRole('dialog', { name: 'Edit category' });
    await fireEvent.input(within(dlg).getByLabelText('Name'), { target: { value: 'lab' } });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    expect((await within(dlg).findByRole('alert')).textContent).toBe('There is already a category called "lab".');
    await fireEvent.input(within(dlg).getByLabelText('Name'), { target: { value: 'Extra' } });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(within(dlg).getByRole('alert').textContent).toContain('Couldn\'t save "Spare": disk full'));
    expect(screen.getByRole('dialog', { name: 'Edit category' })).toBeTruthy();
  });

  it('an unused category is deleted after the shared delete question', async () => {
    m.deleteDiscoveryCategory.mockResolvedValue(undefined);
    confirmMock.mockResolvedValue(true);
    render(Page);
    await section();
    await fireEvent.click(screen.getByRole('button', { name: 'Delete category Spare' }));
    await waitFor(() => expect(confirmMock).toHaveBeenCalledWith(expect.objectContaining({
      title: 'Delete "Spare"?', confirmText: 'Delete', confirmStyle: 'danger',
      message: "This category isn't used yet. This can't be undone.",
    })));
    await waitFor(() => expect(m.deleteDiscoveryCategory).toHaveBeenCalledWith('spare', {}));
  });

  it('a category in use asks where its uses go, Other first, and says what uses it', async () => {
    m.deleteDiscoveryCategory.mockResolvedValue(undefined);
    render(Page);
    await section();
    await fireEvent.click(screen.getByRole('button', { name: 'Delete category Lab' }));
    const dlg = await screen.findByRole('dialog', { name: 'Delete "Lab"?' });
    expect(dlg.textContent).toContain('"Lab" is used by 1 detector, 2 icon fingerprints and 3 scan results (from every scan). They are never deleted with their category: choose where they go.');
    const sel = within(dlg).getByLabelText('Move what uses it to') as HTMLSelectElement;
    expect(sel.value).toBe('other');
    expect(sel.options[0].value).toBe('other');
    expect(confirmMock).not.toHaveBeenCalled();
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Move them and delete' }));
    await waitFor(() => expect(m.deleteDiscoveryCategory).toHaveBeenCalledWith('lab', { moveTo: 'other' }));
  });

  it('one that gained uses since the list was read: the server refuses and the dialog asks', async () => {
    m.deleteDiscoveryCategory.mockRejectedValueOnce(new CategoryNotEmptyError('"Spare" is used by 2 scan results.', 2));
    confirmMock.mockResolvedValue(true);
    render(Page);
    await section();
    await fireEvent.click(screen.getByRole('button', { name: 'Delete category Spare' }));
    const dlg = await screen.findByRole('dialog', { name: 'Delete "Spare"?' });
    expect(dlg.textContent).toContain('"Spare" is used by 2 detectors, fingerprints and scan results.');
  });

  it("a list that couldn't be read shows LoadError with Retry, never an empty section", async () => {
    m.getDiscoveryCategories.mockRejectedValue(new Error('Server error'));
    render(Page);
    expect(await screen.findByText(/Couldn't load the discovery categories: Server error/)).toBeTruthy();
    expect(screen.queryByText('No categories of your own yet. Add one below.')).toBeNull();
    m.getDiscoveryCategories.mockResolvedValue(mine());
    await fireEvent.click(screen.getByRole('button', { name: 'Retry the discovery categories' }));
    await section();
  });

  it("uses that couldn't be counted are shown as unknown, never as 0", async () => {
    m.getDiscoveryCategories.mockResolvedValue({ ...mine(), usesError: "Couldn't count what uses each category: disk I/O error" });
    render(Page);
    const ul = await section();
    expect(rowText(ul.querySelector('li')!)).toBe('Lab uses unknown');
    expect(screen.getByRole('alert', { name: '' }).textContent).toContain("Couldn't count what uses each category");
    // Delete never claims "no uses" it couldn't count; the server still decides.
    confirmMock.mockResolvedValue(false);
    await fireEvent.click(screen.getByRole('button', { name: 'Delete category Lab' }));
    await waitFor(() => expect(confirmMock).toHaveBeenCalledWith(expect.objectContaining({
      title: 'Delete "Lab"?',
      message: "HOPS couldn't count what uses it. If anything does, you'll be asked where it goes. This can't be undone.",
    })));
  });

  it('a delete refused because a scan is running says so in plain words', async () => {
    m.deleteDiscoveryCategory.mockRejectedValue(new Error('A scan is running. Delete this category when it finishes.'));
    render(Page);
    await section();
    await fireEvent.click(screen.getByRole('button', { name: 'Delete category Lab' }));
    const dlg = await screen.findByRole('dialog', { name: 'Delete "Lab"?' });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Move them and delete' }));
    expect((await within(dlg).findByRole('alert')).textContent).toContain('A scan is running. Delete this category when it finishes.');
  });

  it("the detector editor's Category drop-down reads the server's list: Other first, then A–Z with yours", async () => {
    render(Page);
    await section();
    await fireEvent.click(screen.getByRole('button', { name: /Add detector/ }));
    const sel = (await screen.findByLabelText('Category')) as HTMLSelectElement;
    const opts = [...sel.options].map((o) => o.textContent);
    expect(opts[0]).toBe('Other');
    expect(opts).toContain('Lab');
    expect(opts.indexOf('Lab')).toBeLessThan(opts.indexOf('Media'));
    expect(sel.querySelector('optgroup')).toBeTruthy();
  });

  it('a detector whose category no longer exists shows Other with a note, in the list and the editor', async () => {
    m.listDetectors.mockResolvedValue({ detectors: [det({ category: 'old-lab', categoryNote: 'Its category no longer exists, so it is in Other. Choose another to keep it.' })], problems: [] });
    render(Page);
    expect((await screen.findByTestId('category-note')).textContent).toContain('Its category no longer exists');
    await fireEvent.click(screen.getByRole('button', { name: 'Edit detector Lab app' }));
    const sel = (await screen.findByLabelText('Category')) as HTMLSelectElement;
    await waitFor(() => expect(sel.value).toBe('other'));
    expect((await screen.findByTestId('category-gone')).textContent).toContain('Its category no longer exists');
  });
});
