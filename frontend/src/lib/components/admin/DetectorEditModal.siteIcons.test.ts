import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';

vi.mock('$lib/utils/api', async () => ({
  ...(await vi.importActual<object>('$lib/utils/api')),
  getSiteIcon: vi.fn(),
  getDiscoveryCategories: vi.fn(async () => ({ categories: [] })),
}));

import * as api from '$lib/utils/api';
import type { DiscoveryDetector } from '$lib/utils/api';
import DetectorEditModal from './DetectorEditModal.svelte';

// Task 89: a detector's Site icons are pictures (each with a remove ×) and Add site icon (Site address +
// Get icon). The numbers are internal: never shown, still saved.

const m = api as unknown as Record<string, ReturnType<typeof vi.fn>>;
const PIC = 'data:image/png;base64,iVBORw0KGgo=';
const PIC2 = 'data:image/png;base64,iVBORw0KGgp4eHg=';

function det(over: Partial<DiscoveryDetector> = {}): DiscoveryDetector {
  return {
    id: 'user/lab', name: 'Lab', icon: '', category: 'other', description: '', ports: [80], paths: [], urlPath: '',
    bodyContains: [], titleContains: [], headerKeys: [], faviconHashes: [111, 222], faviconIcons: { '111': PIC },
    bodyPatterns: [], titlePatterns: [], headerPatterns: [], certNames: [], certPatterns: [],
    confidence: 'medium', enabled: true, source: 'user', ...over,
  };
}

beforeEach(() => m.getSiteIcon.mockReset());

describe('DetectorEditModal › Site icons', () => {
  it('shows each site icon as a picture, or "Site icon (no picture)", never a number', () => {
    render(DetectorEditModal, { detector: det(), onSave: vi.fn(), onCancel: vi.fn() });
    const list = screen.getByTestId('detector-site-icons');
    expect(within(list).getAllByRole('listitem')).toHaveLength(2);
    expect((within(list).getByAltText('Site icon') as HTMLImageElement).getAttribute('src')).toBe(PIC);
    expect(within(list).getByText('Site icon (no picture)')).toBeTruthy();
    expect(document.body.textContent).not.toMatch(/111|222/);
    expect(document.body.textContent).not.toMatch(/icon number/i);
    expect(screen.queryByLabelText(/Site icon numbers/)).toBeNull();
  });

  it('Add site icon: Get icon adds the picture; Save sends the numbers and pictures', async () => {
    m.getSiteIcon.mockResolvedValue({ reached: true, dataUrl: PIC2, hash: 333 });
    const onSave = vi.fn();
    render(DetectorEditModal, { detector: det(), onSave, onCancel: vi.fn() });
    await fireEvent.click(screen.getByRole('button', { name: 'Add site icon' }));
    await fireEvent.input(screen.getByLabelText('Site address'), { target: { value: 'http://192.0.2.9/' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Get icon' }));
    const list = screen.getByTestId('detector-site-icons');
    await waitFor(() => expect(within(list).getAllByRole('listitem')).toHaveLength(3));
    expect(within(list).getAllByAltText('Site icon').map((i) => i.getAttribute('src'))).toEqual([PIC, PIC2]);
    expect(screen.queryByLabelText('Site address')).toBeNull(); // the form closes once added
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(onSave).toHaveBeenCalled());
    expect(onSave.mock.calls[0][0]).toMatchObject({ faviconHashes: [111, 222, 333], faviconIcons: { '111': PIC, '333': PIC2 } });
  });

  it('the same site icon twice is refused, and a Get icon problem is said', async () => {
    render(DetectorEditModal, { detector: det(), onSave: vi.fn(), onCancel: vi.fn() });
    await fireEvent.click(screen.getByRole('button', { name: 'Add site icon' }));
    await fireEvent.input(screen.getByLabelText('Site address'), { target: { value: 'http://192.0.2.9/' } });
    m.getSiteIcon.mockResolvedValue({ reached: true, dataUrl: PIC, hash: 111 });
    await fireEvent.click(screen.getByRole('button', { name: 'Get icon' }));
    expect((await screen.findByRole('alert')).textContent).toBe('That site icon is already in the list.');
    m.getSiteIcon.mockResolvedValue({ reached: true, problem: 'no-icon' });
    await fireEvent.click(screen.getByRole('button', { name: 'Get icon' }));
    await waitFor(() => expect(screen.getByRole('alert').textContent).toMatch(/That site has no icon/));
    expect(within(screen.getByTestId('detector-site-icons')).getAllByRole('listitem')).toHaveLength(2);
  });

  it('remove × takes a site icon (and its picture) out; with nothing left to match, the message says "site icon"', async () => {
    const onSave = vi.fn();
    render(DetectorEditModal, { detector: det(), onSave, onCancel: vi.fn() });
    await fireEvent.click(screen.getByRole('button', { name: 'Remove site icon 1' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Remove site icon 1' }));
    expect(screen.queryByTestId('detector-site-icons')).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(await screen.findByText('Add at least one thing to match: page text, page title, header, site icon, pattern or certificate name')).toBeTruthy();
    expect(onSave).not.toHaveBeenCalled();
  });
  it('a stored picture loads lazily from its own address and is not sent back on save', async () => {
    const onSave = vi.fn();
    render(DetectorEditModal, { detector: det({ faviconIcons: undefined, faviconPictured: [111] }), onSave, onCancel: vi.fn() });
    const img = within(screen.getByTestId('detector-site-icons')).getByAltText('Site icon') as HTMLImageElement;
    expect(img.getAttribute('src')).toBe('/api/discovery/detectors/user/lab/site-icons/111');
    expect(img.getAttribute('loading')).toBe('lazy');
    expect(screen.getByText('Site icon (no picture)')).toBeTruthy(); // 222 has none
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(onSave).toHaveBeenCalled());
    expect(onSave.mock.calls[0][0]).toMatchObject({ faviconHashes: [111, 222], faviconIcons: {} });
  });

  it('a site icon got from an address with a path says the main page icon is used', async () => {
    m.getSiteIcon.mockResolvedValue({ reached: true, dataUrl: PIC2, hash: 333, usedRoot: true });
    render(DetectorEditModal, { detector: det(), onSave: vi.fn(), onCancel: vi.fn() });
    await fireEvent.click(screen.getByRole('button', { name: 'Add site icon' }));
    await fireEvent.input(screen.getByLabelText('Site address'), { target: { value: 'http://192.0.2.9/admin' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Get icon' }));
    expect((await screen.findByTestId('detector-used-root')).textContent).toBe("HOPS uses the site's main page icon, as a scan does.");
  });
});
