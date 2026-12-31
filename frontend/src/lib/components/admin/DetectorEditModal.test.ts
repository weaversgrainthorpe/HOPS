import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';

const api = vi.hoisted(() => ({ addFoundIcon: vi.fn() }));
vi.mock('#lib/utils/api.ts', async () => ({ ...(await vi.importActual<object>('#lib/utils/api.ts')), ...api }));

import { HopsUnreachableError } from '#lib/utils/errors.ts';
import DetectorEditModal from './DetectorEditModal.svelte';

// A detector made from a scan's result, with the page's own icon the scan found.
const seed = {
  name: 'My app', category: '', ports: [8080], rules: { 'body-contains': ['my-app-page'] }, confidence: 'high' as const,
  found: 'data:image/png;base64,iVBORw0KGgo='
};

beforeEach(() => void api.addFoundIcon.mockReset());

describe('the detector dialog', () => {
  // Create detector's page icon is offered while nothing is chosen, so No icon has to turn the offer down.
  for (const where of ['beside the icon', 'in the icon editor'] as const) {
    it(`No icon ${where} turns down the page's own icon: the detector is saved with none, and none is added to your icons`, async () => {
      const onSave = vi.fn();
      render(DetectorEditModal, { detector: null, seed, onSave, onCancel: vi.fn() });
      if (where === 'in the icon editor') {
        await fireEvent.click(screen.getByRole('button', { name: /Edit icon/ }));
        const editor = await screen.findByRole('dialog', { name: 'Edit icon' });
        await fireEvent.click(within(editor).getByRole('button', { name: 'No icon' }));
        await fireEvent.click(within(editor).getByRole('button', { name: 'Save' }));
        await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Edit icon' })).toBeNull());
      } else await fireEvent.click(screen.getByRole('button', { name: 'No icon' }));
      expect(screen.getByTestId('icon-summary-text').textContent?.trim()).toBe('No icon');
      expect(screen.queryByTestId('found-icon-note')).toBeNull();
      await fireEvent.click(screen.getByRole('button', { name: 'Create' }));
      await waitFor(() => expect(onSave).toHaveBeenCalled());
      expect(onSave.mock.calls[0][0].icon).toBe('');
      expect(api.addFoundIcon).not.toHaveBeenCalled();
    });
  }

  it("the page's own icon can't be added: No icon, as the message says, and the save goes through", async () => {
    api.addFoundIcon.mockRejectedValue(new Error('The disk is full.'));
    const onSave = vi.fn();
    render(DetectorEditModal, { detector: null, seed, onSave, onCancel: vi.fn() });
    await fireEvent.click(screen.getByRole('button', { name: 'Create' }));
    expect(await screen.findByText('Not saved: The disk is full. Choose another icon, or No icon, and save again.')).toBeTruthy();
    expect(onSave).not.toHaveBeenCalled();
    await fireEvent.click(screen.getByRole('button', { name: 'No icon' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Create' }));
    await waitFor(() => expect(onSave).toHaveBeenCalled());
  });

  it("HOPS can't be reached while the icon is saved: save again once it answers, and nothing about the icon", async () => {
    api.addFoundIcon.mockRejectedValue(new HopsUnreachableError());
    const onSave = vi.fn();
    render(DetectorEditModal, { detector: null, seed, onSave, onCancel: vi.fn() });
    await fireEvent.click(screen.getByRole('button', { name: 'Create' }));
    expect(await screen.findByText("Not saved: HOPS couldn't be reached. Save again once HOPS answers.")).toBeTruthy();
    expect(onSave).not.toHaveBeenCalled();
  });

  it("the page's own icon is said for the detector being made, never for a tile", () => {
    render(DetectorEditModal, { detector: null, seed, onSave: vi.fn(), onCancel: vi.fn() });
    expect(screen.getByTestId('found-icon-note').textContent).toBe(
      'Added to Discovered in Settings › Icons when the detector is saved, and the detector uses it from there.'
    );
  });

  it('a refused save is announced, in the shared look', async () => {
    const onSave = vi.fn();
    render(DetectorEditModal, { detector: null, onSave, onCancel: vi.fn() });
    const dialog = screen.getByRole('dialog', { name: 'New detector' });
    // The Category list's own "couldn't load" isn't what is looked for (no HOPS answers here).
    const refusals = () => [...dialog.querySelectorAll('[role="alert"]:not([data-load-error])')];
    expect(refusals()).toEqual([]);
    await fireEvent.click(within(dialog).getByRole('button', { name: 'Create' }));
    expect(refusals()).toHaveLength(1);
    const said = refusals()[0];
    expect(said.classList.contains('field-error')).toBe(true);
    expect(said.textContent?.trim()).not.toBe('');
    // Beside Create, as in the tile dialog: the form is longer than the window, and its end is out of sight.
    expect(said.closest('.modal-footer')).not.toBeNull();
    expect(onSave).not.toHaveBeenCalled();
  });
});
