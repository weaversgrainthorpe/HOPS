import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { writable } from 'svelte/store';

vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('$lib/stores/auth', () => ({
  isAuthenticated: writable(true),
  waitForAuthChecked: vi.fn(async () => {}),
}));
vi.mock('$lib/stores/confirmModal', () => ({ confirm: vi.fn(async () => true) }));
vi.mock('$lib/utils/api', async () => ({
  ...(await vi.importActual<object>('$lib/utils/api')),
  getDiscoveryCategories: vi.fn(),
  listDetectors: vi.fn(),
  createDetector: vi.fn(),
  updateDetector: vi.fn(),
  deleteDetector: vi.fn(),
  keepOverride: vi.fn(),
  resetAllOverrides: vi.fn(),
}));

import * as api from '$lib/utils/api';
import { categoryList } from '../../../../test/discoveryCategoryFixture';
import Page from './+page.svelte';

const m = api as unknown as Record<string, ReturnType<typeof vi.fn>>;

function det(over: Record<string, unknown> = {}) {
  return {
    id: 'pihole', name: 'Pi-hole', icon: '', category: 'dns', description: '', ports: [80],
    paths: [], urlPath: '', bodyContains: [], titleContains: [], headerKeys: [],
    bodyPatterns: [], titlePatterns: [], headerPatterns: [], certNames: [], certPatterns: [],
    confidence: 'high', enabled: true, source: 'bundled', ...over,
  };
}

beforeEach(() => {
  Object.values(m).forEach((f) => f.mockReset?.());
  m.listDetectors.mockResolvedValue({ detectors: [det()], problems: [] });
  m.getDiscoveryCategories.mockResolvedValue(categoryList());
});

describe('Manage detectors', () => {
  it('the form has the five pattern and certificate fields', async () => {
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: /Add detector/ }));
    for (const l of ['Page text patterns', 'Title patterns', 'Header patterns', 'Certificate names', 'Certificate patterns']) {
      expect(await screen.findByLabelText(new RegExp(l))).toBeTruthy();
    }
  });

  it('a client-detected bad pattern is shown inline and nothing is sent', async () => {
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: /Add detector/ }));
    await fireEvent.input(await screen.findByLabelText(/^Name/), { target: { value: 'X app' } });
    await fireEvent.input(screen.getByLabelText(/^Ports/), { target: { value: '80' } });
    await fireEvent.input(screen.getByLabelText(/Page text patterns/), { target: { value: '.*' } });
    await fireEvent.click(screen.getByRole('button', { name: /Create/ }));
    expect((await screen.findByText(/matches the empty string/)).textContent).toContain('.*');
    expect(m.createDetector).not.toHaveBeenCalled();
  });

  it("a save the server refuses shows the server's reason inline and keeps the form open", async () => {
    m.createDetector.mockRejectedValue(new Error('server refused: pattern is bad'));
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: /Add detector/ }));
    await fireEvent.input(await screen.findByLabelText(/^Name/), { target: { value: 'X app' } });
    await fireEvent.input(screen.getByLabelText(/^Ports/), { target: { value: '80' } });
    await fireEvent.input(screen.getByLabelText(/Page text patterns/), { target: { value: 'pi-?hole' } });
    await fireEvent.click(screen.getByRole('button', { name: /Create/ }));
    expect(await screen.findByText('server refused: pattern is bad')).toBeTruthy();
    expect(screen.getByLabelText(/Page text patterns/)).toBeTruthy();
  });

  it('flags an override whose built-in changed, with Compare, Keep mine and Reset to built-in', async () => {
    m.listDetectors.mockResolvedValue({
      detectors: [det({ overridden: true, updatedSinceCustomised: true, bodyPatterns: ['mine-body'],
        builtin: det({ bodyPatterns: ['new-builtin-pattern'] }) })],
      problems: [],
    });
    render(Page);
    expect(await screen.findByText(/Updated in this version since you customised it/)).toBeTruthy();
    await fireEvent.click(screen.getByRole('button', { name: /Compare/ }));
    expect(await screen.findByText('new-builtin-pattern')).toBeTruthy();
    expect(screen.getByText('mine-body')).toBeTruthy();
  });

  it('Keep mine calls the keep endpoint and refreshes', async () => {
    m.listDetectors.mockResolvedValue({
      detectors: [det({ overridden: true, updatedSinceCustomised: true, builtin: det() })], problems: [],
    });
    m.keepOverride.mockResolvedValue(undefined);
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: /Keep mine/ }));
    await waitFor(() => expect(m.keepOverride).toHaveBeenCalledWith('pihole'));
    await waitFor(() => expect(m.listDetectors).toHaveBeenCalledTimes(2));
  });

  it('a failed Keep mine shows an error banner, not just a toast', async () => {
    m.listDetectors.mockResolvedValue({
      detectors: [det({ overridden: true, updatedSinceCustomised: true, builtin: det() })], problems: [],
    });
    m.keepOverride.mockRejectedValue(new Error('keep failed hard'));
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: /Keep mine/ }));
    expect((await screen.findByRole('alert')).textContent).toContain('keep failed hard');
  });

  it('Reset to built-in deletes the override', async () => {
    m.listDetectors.mockResolvedValue({
      detectors: [det({ overridden: true, updatedSinceCustomised: true, builtin: det() })], problems: [],
    });
    m.deleteDetector.mockResolvedValue(undefined);
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: /Reset to built-in/ }));
    await waitFor(() => expect(m.deleteDetector).toHaveBeenCalledWith('pihole'));
  });

  // Fix round 25 (owner, 2026-12-08: "failure technical details should go"): what it means is said in plain words, with
  // no Details; the server sends no technical reason (it is in HOPS's log).
  it('shows damaged stored detectors by name (never the id), what it means in plain words, no Details, and a Delete that calls DELETE by id', async () => {
    const { confirm } = await import('$lib/stores/confirmModal');
    m.listDetectors.mockResolvedValue({ detectors: [], problems: [{ id: 'user/broken' }, { id: 'user/odd', name: 'My NAS' }] });
    m.deleteDetector.mockResolvedValue(undefined);
    render(Page);
    const alert = await screen.findByRole('alert');
    expect(alert.textContent).not.toContain('user/broken');
    expect(alert.textContent).toContain('Unreadable detector 1');
    expect(alert.textContent).toContain('"My NAS"');
    expect(alert.querySelector('details')).toBeNull();
    expect(alert.textContent!.replace(/\s+/g, ' ')).toContain(
      "2 saved detectors can't be read: their saved settings are damaged, so scans skip them. Delete them to clear this " +
      'message, then click Add detector at the top of the page to add again any you still need. Settings › Logs has the ' +
      'technical reason, until HOPS next restarts.');
    await fireEvent.click(screen.getByRole('button', { name: 'Delete unreadable detector 1' }));
    await waitFor(() => expect(m.deleteDetector).toHaveBeenCalledWith('user/broken'));
    expect(vi.mocked(confirm).mock.calls.at(-1)![0].title).toBe('Delete an unreadable detector?');
    expect(JSON.stringify(vi.mocked(confirm).mock.calls.at(-1)![0])).not.toContain('user/broken');
    await fireEvent.click(screen.getByRole('button', { name: 'Delete the unreadable detector My NAS' }));
    await waitFor(() => expect(m.deleteDetector).toHaveBeenCalledWith('user/odd'));
  });

  it('an app icon pointer draws the packaged picture, as drawnIcon draws it everywhere else (review 3.7a N5)', async () => {
    m.listDetectors.mockResolvedValue({ detectors: [det({ icon: 'app:pi-hole' })], problems: [] });
    const { container } = render(Page);
    await screen.findByText('Pi-hole');
    const img = container.querySelector('tbody[data-detector-id="pihole"] .icon-cell img') as HTMLImageElement | null;
    expect(img?.getAttribute('src')).toContain('/api/icons/dashboard/pi-hole.svg');
  });

  it('shows the nothing-to-match note', async () => {
    m.listDetectors.mockResolvedValue({
      detectors: [det({ id: 'user/old', name: 'Old icon app', source: 'user', enabled: false, nothingToMatch: true })], problems: [],
    });
    render(Page);
    const note = await screen.findByTestId('nothing-to-match-note');
    expect(note.textContent).toBe('This detector has nothing to match any more: site icons are no longer used. Add another rule or delete it.');
    // Same look as the category note (categoryNote): a small line under the cell it is about.
    expect(note.className).toContain('desc');
    expect(note.tagName).toBe('DIV');
  });

  it('a detector that also matches on any port says so under its ports, and its form says a copy keeps it (Task 110)', async () => {
    m.listDetectors.mockResolvedValue({
      detectors: [det({ id: 'core/hops', name: 'HOPS', category: 'other', ports: [8080], anyPort: true }), det()], problems: [],
    });
    render(Page);
    const notes = await screen.findAllByTestId('any-port-note');
    expect(notes).toHaveLength(1);
    expect(notes[0].textContent).toBe('And any other port: HOPS knows it by how it answers');
    expect(notes[0].className).toContain('desc');
    expect(notes[0].closest('[data-detector-id]')!.getAttribute('data-detector-id')).toBe('core/hops');
    await fireEvent.click(screen.getByRole('button', { name: 'Edit HOPS' }));
    expect((await screen.findByTestId('any-port-hint')).textContent).toBe(
      'HOPS also recognises this app on any other port, by a mark only its own page has. Your copy keeps that.'
    );
  });

  it('a detector with something to match has no nothing-to-match note', async () => {
    render(Page);
    await screen.findByText('Pi-hole');
    expect(screen.queryByTestId('nothing-to-match-note')).toBeNull();
  });

  it('the summary counts patterns and certificate rules', async () => {
    m.listDetectors.mockResolvedValue({
      detectors: [det({ bodyContains: ['aaaa'], bodyPatterns: ['bbbb', 'cccc'], certNames: ['dddd'] })], problems: [],
    });
    render(Page);
    expect(await screen.findByText(/body × 3/)).toBeTruthy();
    expect(screen.getByText(/certificate × 1/)).toBeTruthy();
  });

  const stale = () => ({
    detectors: [det({ overridden: true, updatedSinceCustomised: true, builtin: det({ bodyPatterns: ['new-builtin-pattern'] }) })],
    problems: [],
  });

  it('a failed Keep mine from inside Compare shows the error inside the Compare modal', async () => {
    m.listDetectors.mockResolvedValue(stale());
    m.keepOverride.mockRejectedValue(new Error('keep exploded'));
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: /Compare/ }));
    await screen.findByText('new-builtin-pattern');
    const keeps = screen.getAllByRole('button', { name: /Keep mine/ });
    await fireEvent.click(keeps[keeps.length - 1]);
    const alert = await screen.findByRole('alert');
    expect(alert.textContent).toContain('keep exploded');
    expect(screen.getByText('new-builtin-pattern')).toBeTruthy(); // still in the modal, context kept
    expect(alert.closest('#detector-compare-modal, [role="dialog"]')).not.toBeNull();
  });

  it('a failed Reset from inside Compare shows the error inside the Compare modal', async () => {
    m.listDetectors.mockResolvedValue(stale());
    m.deleteDetector.mockRejectedValue(new Error('reset exploded'));
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: /Compare/ }));
    await screen.findByText('new-builtin-pattern');
    const resets = screen.getAllByRole('button', { name: /Reset to built-in/ });
    await fireEvent.click(resets[resets.length - 1]);
    const alert = await screen.findByRole('alert');
    expect(alert.textContent).toContain('reset exploded');
    expect(alert.closest('[role="dialog"]')).not.toBeNull();
  });

  it('a bare header pattern is refused with a single "Header pattern" prefix', async () => {
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: /Add detector/ }));
    await fireEvent.input(await screen.findByLabelText(/^Name/), { target: { value: 'X app' } });
    await fireEvent.input(screen.getByLabelText(/^Ports/), { target: { value: '80' } });
    await fireEvent.input(screen.getByLabelText(/Header patterns/), { target: { value: 'server' } });
    await fireEvent.click(screen.getByRole('button', { name: /Create/ }));
    const msg = await screen.findByText(/must be "key: pattern"/);
    expect(msg.textContent).toMatch(/^Header pattern "server"/);
    expect(msg.textContent).not.toContain('Header header');
  });

  it('a failed load says which list and why, and Retry loads it (review M10)', async () => {
    m.listDetectors.mockReset();
    m.listDetectors.mockRejectedValueOnce(new Error('HOPS hit an error'));
    m.listDetectors.mockResolvedValue({ detectors: [det()], problems: [] });
    render(Page);
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent("Couldn't load the detectors: HOPS hit an error.");
    await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
    expect(await screen.findByText('Pi-hole')).toBeTruthy();
  });
});

