import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';

const api = vi.hoisted(() => ({
  uploadIcon: vi.fn(), createFingerprint: vi.fn(), updateFingerprint: vi.fn(), deleteIcon: vi.fn(), getDiscoveryCategories: vi.fn(),
}));
vi.mock('$lib/utils/api', async (orig) => ({ ...(await orig<typeof import('$lib/utils/api')>()), ...api }));
vi.mock('$lib/settings/addIconSeed', async (orig) => ({
  ...(await orig<typeof import('$lib/settings/addIconSeed')>()),
  uploadableIconFile: vi.fn(async (f: File) => f),
}));
import FingerprintModal from './FingerprintModal.svelte';
import { categoryList } from '../../test/discoveryCategoryFixture';

const PNG = 'data:image/png;base64,AAEC';
async function open() {
  const onSaved = vi.fn();
  render(FingerprintModal, { open: true, seed: { hash: 5, name: 'Thing', category: 'other', icon: '' }, faviconDataUrl: PNG, onSaved });
  const box = await screen.findByLabelText("Use this site's icon");
  await fireEvent.click(box);
  return onSaved;
}

beforeEach(() => {
  Object.values(api).forEach((m) => m.mockReset());
  api.getDiscoveryCategories.mockResolvedValue(categoryList());
});

describe('FingerprintModal site icon', () => {
  it('blocks the save with the reason when the upload fails', async () => {
    api.uploadIcon.mockRejectedValue(new Error('Too big'));
    const onSaved = await open();
    await fireEvent.click(screen.getByRole('button', { name: /create/i }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Too big');
    expect(api.createFingerprint).not.toHaveBeenCalled();
    expect(onSaved).not.toHaveBeenCalled();
  });

  it("stores the uploaded icon's picture address on the entry, as the icon editor gives an uploaded icon", async () => {
    api.uploadIcon.mockResolvedValue({ id: 'ABC123', url: '/icons/ABC123.png' });
    api.createFingerprint.mockResolvedValue({ hash: 5 });
    const onSaved = await open();
    await fireEvent.click(screen.getByRole('button', { name: /create/i }));
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(api.createFingerprint).toHaveBeenCalledWith(expect.objectContaining({ icon: '/icons/ABC123.png' }));
  });

  it('deletes the just-uploaded icon when the fingerprint save fails', async () => {
    api.uploadIcon.mockResolvedValue({ id: 'abc' });
    api.createFingerprint.mockRejectedValue(new Error('Already known as X'));
    api.deleteIcon.mockResolvedValue(undefined);
    await open();
    await fireEvent.click(screen.getByRole('button', { name: /create/i }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Already known as X');
    expect(api.deleteIcon).toHaveBeenCalledWith('abc');
  });

  it('says where the icon is when it cannot be deleted, and reuses it on retry', async () => {
    api.uploadIcon.mockResolvedValue({ id: 'abc' });
    api.createFingerprint.mockRejectedValueOnce(new Error('Nope')).mockResolvedValue({ hash: 5 });
    api.deleteIcon.mockRejectedValue(new Error('x'));
    const onSaved = await open();
    await fireEvent.click(screen.getByRole('button', { name: /create/i }));
    expect(await screen.findByRole('alert')).toHaveTextContent('The icon stays in Uploads (Settings › Icons).');
    await fireEvent.click(screen.getByRole('button', { name: /create/i }));
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(api.uploadIcon).toHaveBeenCalledTimes(1);
  });
});

// Task 63: the Category drop-down reads the server's list; a category that no longer exists is shown
// as Other with a note, and saving files it there only because the user saved.
describe('FingerprintModal category', () => {
  it("lists the server's categories, Other first, with yours, and links to where they are managed", async () => {
    api.getDiscoveryCategories.mockResolvedValue(categoryList([{ slug: 'lab', name: 'Lab' }]));
    render(FingerprintModal, { open: true, seed: { hash: 5, name: 'Thing', category: 'lab', icon: '' }, editing: true, onSaved: vi.fn() });
    const sel = (await screen.findByLabelText('Category')) as HTMLSelectElement;
    await waitFor(() => expect(sel.value).toBe('lab'));
    expect(sel.options[0].value).toBe('other');
    const link = screen.getByRole('link', { name: 'Manage categories in Settings › Discovery › Detectors' });
    expect(link.getAttribute('target')).toBe('_blank');
  });

  it('a category that no longer exists shows as Other with a note', async () => {
    render(FingerprintModal, { open: true, seed: { hash: 5, name: 'Thing', category: 'old-lab', icon: '' }, editing: true, onSaved: vi.fn() });
    const sel = (await screen.findByLabelText('Category')) as HTMLSelectElement;
    await waitFor(() => expect(sel.value).toBe('other'));
    expect((await screen.findByTestId('category-gone')).textContent).toContain('Its category no longer exists');
  });
});
