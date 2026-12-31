// Task 63 and Task 96: Settings › Discovery › Detectors' Manage categories dialog (the button beside Add
// detector), the same dialog, Edit category dialog and delete flow as Settings › Icons and Settings ›
// Backgrounds, with icons
// (owner ruling AI3) and what uses each category. Every Category drop-down reads the server's list. Since phase 3.7b
// b13 a category is named by its ref ("yours:<id>" for one of yours) and its icon is a pointer with its entry.
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { writable } from 'svelte/store';

vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
import { setPage } from '../../../../test/mocks/app/page.svelte';
// The page address (the stand-in $app/state).
const setUrl = (u: string) => setPage({ url: new URL(u) });
import { goto } from '$app/navigation';
vi.mock('#lib/stores/auth.ts', () => ({
  isAuthenticated: writable(true),
  waitForAuthChecked: vi.fn(async () => {}),
}));
const confirmMock = vi.hoisted(() => vi.fn());
vi.mock('#lib/stores/confirmModal.ts', async () => ({
  ...(await vi.importActual<object>('#lib/stores/confirmModal.ts')),
  confirm: confirmMock,
}));
vi.mock('#lib/utils/api.ts', async () => ({
  ...(await vi.importActual<object>('#lib/utils/api.ts')),
  listDetectors: vi.fn(),
  getDiscoveryCategories: vi.fn(),
  createDiscoveryCategory: vi.fn(),
  updateDiscoveryCategory: vi.fn(),
  deleteDiscoveryCategory: vi.fn(),
}));

import * as api from '#lib/utils/api.ts';
import { categoryList } from '../../../../test/discoveryCategoryFixture';
import { hopsRefusesCategoryDelete } from '../../../../test/categoryInUse';
import Page from './+page.svelte';

const m = api as unknown as Record<string, ReturnType<typeof vi.fn>>;

function det(over: Record<string, unknown> = {}) {
  return {
    ref: 'yours:1', id: 1, builtIn: false, changed: false, outOfDate: false, unknown: false,
    name: 'Lab app', description: '', icon: '', category: 'yours:1', urlPath: '', confidence: 'high', enabled: true,
    ports: [80], rules: { 'body-contains': ['lab app'] }, nothingToMatch: false, anyPort: false, ...over,
  };
}

const mine = () =>
  categoryList([
    { ref: 'yours:1', name: 'Lab', icon: { ref: 'mdi:flask' }, uses: { detectors: 1, results: 3 } },
    { ref: 'yours:2', name: 'Spare', icon: { ref: 'mdi:folder' } },
  ]);

beforeEach(() => {
  setUrl('http://localhost/settings/discovery/detectors');
  vi.mocked(goto).mockClear();
  Object.values(m).forEach((f) => f.mockReset?.());
  confirmMock.mockReset();
  m.listDetectors.mockResolvedValue({ detectors: [det()], icons: [] });
  m.getDiscoveryCategories.mockResolvedValue(mine());
});

/** THE Manage categories dialog (opened with the button beside Add detector, once), and its list of your categories. */
const manager = () => screen.queryByRole('dialog', { name: 'Discovery categories' });
async function section(): Promise<HTMLElement> {
  if (!manager()) await fireEvent.click(await screen.findByRole('button', { name: 'Manage categories' }));
  const dlg = await screen.findByRole('dialog', { name: 'Discovery categories' });
  return within(dlg).findByRole('list', { name: 'Your categories' });
}
async function closeManager() {
  await fireEvent.click(within(manager()!).getByRole('button', { name: /close/i }));
  await waitFor(() => expect(manager()).toBeNull());
}
/** A row's words without its buttons (Edit…, Delete). */
const rowText = (li: Element) => {
  const c = li.cloneNode(true) as Element;
  c.querySelectorAll('button').forEach((b) => b.remove());
  return c.textContent!.replace(/\s+/g, ' ').trim();
};

describe('Settings › Discovery › Detectors: Manage categories', () => {
  it('lists your own categories with their icons and uses, and the shared built-in hint', async () => {
    render(Page);
    const ul = await section();
    expect([...ul.querySelectorAll(':scope > li')].map(rowText)).toEqual([
      'Lab 1 detector · 3 scan results',
      'Spare 0 detectors · 0 scan results',
    ]);
    // Each shows its own icon (owner ruling AI3), as the built-in ones do.
    expect([...ul.querySelectorAll('[data-category-icon]')].map((e) => e.getAttribute('data-category-icon'))).toEqual(['mdi:flask', 'mdi:folder']);
    expect(within(ul).queryByRole('button', { name: 'Change the icon of category Lab' })).toBeNull();
    // Labelled small buttons, as Your icons' rows: Edit… (it opens a dialog) and Delete.
    const lab = ul.querySelector(':scope > li')!;
    expect([...lab.querySelectorAll('button')].map((b) => b.textContent!.trim())).toEqual(['Edit…', 'Delete']);
    expect(within(ul).getByRole('button', { name: 'Edit category Lab' })).toBeTruthy();
    expect(screen.getByText("Built-in categories can't be changed or deleted, but you can use them.")).toBeTruthy();
    expect(within(manager()!).getByRole('heading', { name: 'Your categories' })).toBeTruthy();
    expect(within(ul).queryByRole('button', { name: 'Delete category Media' })).toBeNull();
    // The built-in categories, read-only: Other first, then A–Z, no buttons.
    const built = within(manager()!).getByRole('list', { name: 'Built-in categories' });
    const builtNames = within(built).getAllByRole('listitem').map((li) => li.textContent?.trim());
    expect(builtNames[0]).toBe('Other');
    expect(builtNames).toContain('Media');
    expect(within(built).queryAllByRole('button')).toHaveLength(0);
    // The detector's category is named from the server's list.
    await closeManager();
    expect(screen.getAllByText('Lab').length).toBeGreaterThan(0);
  });

  it('creates a category with a name (the one add form, no icon), then Edit… opens on it; a taken or built-in name is refused first', async () => {
    render(Page);
    await section();
    await fireEvent.input(screen.getByLabelText('New category name'), { target: { value: 'media' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Add category' }));
    expect((await screen.findByText('There is already a category called "media".')).getAttribute('role')).toBe('alert');
    expect(m.createDiscoveryCategory).not.toHaveBeenCalled();
    m.createDiscoveryCategory.mockResolvedValue('yours:3');
    m.getDiscoveryCategories.mockResolvedValue(categoryList([{ ref: 'yours:3', name: 'Rack', icon: { ref: '' } }]));
    await fireEvent.input(screen.getByLabelText('New category name'), { target: { value: ' Rack ' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Add category' }));
    // No Icon field in the add form (Task 85): no icon (Task 87), then THE Edit category dialog to choose one.
    const form = document.querySelector('[data-category-add-form]') as HTMLElement;
    expect(within(form).queryByText('Icon')).toBeNull();
    expect(within(form).queryByRole('button', { name: /Edit icon/ })).toBeNull();
    await waitFor(() => expect(m.createDiscoveryCategory).toHaveBeenCalledWith({ name: 'Rack' }));
    await waitFor(async () => expect((await section()).textContent).toContain('Rack'));
    const dlg = await screen.findByRole('dialog', { name: /^Edit category: / });
    expect((within(dlg).getByLabelText('Name') as HTMLInputElement).value).toBe('Rack');
    expect(within(dlg).getByTestId('icon-summary-text').textContent?.trim()).toBe('No icon');
  });

  it('added, but the category list couldn’t be reloaded: said as such, never "Couldn’t add" (Task 85 fix round 1)', async () => {
    render(Page);
    await section();
    m.createDiscoveryCategory.mockResolvedValue('yours:3');
    m.getDiscoveryCategories.mockRejectedValue(new Error('the server is busy'));
    const form = document.querySelector('[data-category-add-form]') as HTMLElement;
    await fireEvent.input(within(form).getByLabelText('New category name'), { target: { value: 'Rack' } });
    await fireEvent.click(within(form).getByRole('button', { name: 'Add category' }));
    const err = await within(form).findByTestId('category-reload-error');
    expect(err.textContent).toBe(`Added "Rack", but the list couldn't be reloaded: the server is busy. Reload the page to see it.`);
    expect(form.textContent).not.toContain("Couldn't add");
    expect(screen.queryByRole('dialog', { name: /^Edit category: / })).toBeNull();
  });

  it('Edit… opens the one Edit category dialog: Name and Icon, Cancel and Save', async () => {
    m.updateDiscoveryCategory.mockResolvedValue(undefined);
    render(Page);
    await section();
    await fireEvent.click(screen.getByRole('button', { name: 'Edit category Spare' }));
    const dlg = await screen.findByRole('dialog', { name: /^Edit category: / });
    expect(within(dlg).getByText('Icon')).toBeTruthy();
    expect(within(dlg).getByRole('button', { name: /Edit icon/ })).toBeTruthy();
    expect(within(dlg).getByRole('button', { name: 'Cancel' })).toBeTruthy();
    await fireEvent.input(within(dlg).getByLabelText('Name'), { target: { value: 'Extra' } });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    // Only what changed is sent: the icon stayed the folder.
    await waitFor(() => expect(m.updateDiscoveryCategory).toHaveBeenCalledWith('yours:2', { name: 'Extra' }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: /^Edit category: / })).toBeNull());
  });

  it('the icon is a pointer, drawn from its entry; No icon sends none chosen (never a stored icon string)', async () => {
    m.updateDiscoveryCategory.mockResolvedValue(undefined);
    m.getDiscoveryCategories.mockResolvedValue(categoryList([
      { ref: 'yours:1', name: 'Lab', icon: { ref: 'yours:7', name: 'Lab pic', address: '/pictures/abc.png' } },
    ]));
    render(Page);
    const ul = await section();
    expect(ul.querySelector('[data-category-icon="yours:7"] img')?.getAttribute('src')).toBe('/pictures/abc.png');
    await fireEvent.click(screen.getByRole('button', { name: 'Edit category Lab' }));
    const dlg = await screen.findByRole('dialog', { name: /^Edit category: / });
    expect(within(dlg).getByTestId('icon-summary-image').getAttribute('src')).toBe('/pictures/abc.png');
    await fireEvent.click(within(dlg).getByRole('button', { name: 'No icon' }));
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(m.updateDiscoveryCategory).toHaveBeenCalledWith('yours:1', { icon: '' }));
  });

  it('a failed save stays open and says why; a name already taken is refused first', async () => {
    m.updateDiscoveryCategory.mockRejectedValue(new Error('disk full'));
    render(Page);
    await section();
    await fireEvent.click(screen.getByRole('button', { name: 'Edit category Spare' }));
    const dlg = await screen.findByRole('dialog', { name: /^Edit category: / });
    await fireEvent.input(within(dlg).getByLabelText('Name'), { target: { value: 'lab' } });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    expect((await within(dlg).findByRole('alert')).textContent).toBe('There is already a category called "lab".');
    await fireEvent.input(within(dlg).getByLabelText('Name'), { target: { value: 'Extra' } });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(within(dlg).getByRole('alert').textContent).toContain('Couldn\'t save "Spare": disk full'));
    expect(screen.getByRole('dialog', { name: /^Edit category: / })).toBeTruthy();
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
    await waitFor(() => expect(m.deleteDiscoveryCategory).toHaveBeenCalledWith('yours:2', {}));
  });

  it('a category in use asks where its uses go, Other first, and says what uses it', async () => {
    m.deleteDiscoveryCategory.mockResolvedValue(undefined);
    render(Page);
    await section();
    await fireEvent.click(screen.getByRole('button', { name: 'Delete category Lab' }));
    const dlg = await screen.findByRole('dialog', { name: 'Delete "Lab"?' });
    expect(dlg.textContent).toContain('"Lab" is used by 1 detector and 3 scan results (in the latest scan). They are never deleted with their category: choose where they go.');
    const sel = within(dlg).getByLabelText('Move what uses it to') as HTMLSelectElement;
    expect(sel.value).toBe('other');
    expect(sel.options[0].value).toBe('other');
    expect(confirmMock).not.toHaveBeenCalled();
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Move them and delete' }));
    await waitFor(() => expect(m.deleteDiscoveryCategory).toHaveBeenCalledWith('yours:1', { moveTo: 'other' }));
  });

  it("one that gained uses since the list was read: HOPS refuses, and the dialog asks where they go", async () => {
    const { deleteDiscoveryCategory } = await vi.importActual<typeof import('#lib/utils/api.ts')>('#lib/utils/api.ts');
    m.deleteDiscoveryCategory.mockImplementationOnce(deleteDiscoveryCategory);
    confirmMock.mockResolvedValue(true);
    render(Page);
    await section();
    hopsRefusesCategoryDelete(2, '2 scan results');
    let dlg: HTMLElement;
    try {
      await fireEvent.click(screen.getByRole('button', { name: 'Delete category Spare' }));
      dlg = await screen.findByRole('dialog', { name: 'Delete "Spare"?' });
    } finally {
      vi.unstubAllGlobals();
    }
    expect(dlg.textContent).toContain('"Spare" is used by 2 detectors and scan results. They are never deleted with their category: choose where they go.');
    m.deleteDiscoveryCategory.mockResolvedValue(undefined);
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Move them and delete' }));
    await waitFor(() => expect(m.deleteDiscoveryCategory).toHaveBeenLastCalledWith('yours:2', { moveTo: 'other' }));
  });

  it("a list that couldn't be read shows LoadError with Retry, never an empty section", async () => {
    m.getDiscoveryCategories.mockRejectedValue(new Error('Server error'));
    render(Page);
    expect(await screen.findByText(/Couldn't load the discovery categories: Server error/)).toBeTruthy();
    expect(screen.queryByText('No categories of your own yet. Add one below.')).toBeNull();
    // In the dialog too (the page's LoadError is under it): said, with Retry, never an empty list.
    await fireEvent.click(screen.getByRole('button', { name: 'Manage categories' }));
    const dlg = await screen.findByRole('dialog', { name: 'Discovery categories' });
    expect(await within(dlg).findByText(/Couldn't load the categories: Server error/)).toBeTruthy();
    m.getDiscoveryCategories.mockResolvedValue(mine());
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Retry the categories' }));
    await section();
  });

  it("uses that couldn't be counted are shown as unknown, never as 0", async () => {
    m.getDiscoveryCategories.mockResolvedValue({
      categories: mine().categories.map((c) => ({ ...c, uses: undefined })),
      usesError: "Couldn't count what uses each category. If Retry doesn't help, restart HOPS from Settings › Global settings.",
    });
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
    await closeManager();
    await fireEvent.click(screen.getByRole('button', { name: /Add detector/ }));
    const sel = (await screen.findByLabelText('Category')) as HTMLSelectElement;
    const opts = [...sel.options].map((o) => o.textContent);
    expect(opts[0]).toBe('Other');
    expect(opts).toContain('Lab');
    expect(opts.indexOf('Lab')).toBeLessThan(opts.indexOf('Media'));
    expect(sel.querySelector('optgroup')).toBeTruthy();
  });

  it('a detector whose category no longer exists shows Other with a note, in the list and the editor', async () => {
    m.listDetectors.mockResolvedValue({ detectors: [det({ category: 'old-lab', categoryNote: 'Its category no longer exists, so it is in Other. Choose another to keep it.' })], icons: [] });
    render(Page);
    expect((await screen.findByTestId('category-note')).textContent).toContain('Its category no longer exists');
    await fireEvent.click(screen.getByRole('button', { name: 'Edit detector Lab app' }));
    const sel = (await screen.findByLabelText('Category')) as HTMLSelectElement;
    await waitFor(() => expect(sel.value).toBe('other'));
    expect((await screen.findByTestId('category-gone')).textContent).toContain('Its category no longer exists');
  });

  it('the button sits beside Add detector, in the title row; there is no categories section on the page', async () => {
    render(Page);
    await screen.findAllByText('Lab');
    const actions = document.querySelector('.section-header .section-actions')!;
    const names = within(actions as HTMLElement).getAllByRole('button').map((b) => b.textContent?.trim());
    expect(names.slice(-2)).toEqual(['Manage categories', 'Add detector']);
    expect(screen.queryByRole('list', { name: 'Your categories' })).toBeNull();
    expect(document.querySelector('[data-category-add-form]')).toBeNull();
    expect(document.getElementById('your-categories')).toBeNull();
  });

  it('closing it reads the detectors and the categories again', async () => {
    render(Page);
    await section();
    const det0 = m.listDetectors.mock.calls.length;
    const cat0 = m.getDiscoveryCategories.mock.calls.length;
    await closeManager();
    await waitFor(() => expect(m.listDetectors.mock.calls.length).toBeGreaterThan(det0));
    expect(m.getDiscoveryCategories.mock.calls.length).toBeGreaterThan(cat0);
  });

  it('?manage=categories opens it on load (&category= marks it); closing takes it off the address', async () => {
    setUrl('http://localhost/settings/discovery/detectors?manage=categories&category=yours%3A2');
    render(Page);
    const dlg = await screen.findByRole('dialog', { name: 'Discovery categories' });
    await waitFor(() => expect(dlg.querySelector('[data-category-row="yours:2"]')?.hasAttribute('data-revealed')).toBe(true));
    await closeManager();
    expect(goto).toHaveBeenCalledWith('/settings/discovery/detectors', { replace: true, reset: false });
  });
});
