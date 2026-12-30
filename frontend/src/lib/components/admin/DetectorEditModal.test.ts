import { describe, it, expect, vi } from 'vitest';
import { render, screen, fireEvent, within } from '@testing-library/svelte';
import DetectorEditModal from './DetectorEditModal.svelte';

// A detector made from a scan's result, with the page's own icon the scan found.
const seed = {
  name: 'My app', category: '', ports: [8080], rules: { 'body-contains': ['my-app-page'] }, confidence: 'high' as const,
  found: 'data:image/png;base64,iVBORw0KGgo='
};

describe('the detector dialog', () => {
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
    expect(onSave).not.toHaveBeenCalled();
  });
});
