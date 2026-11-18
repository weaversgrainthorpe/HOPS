import { describe, it, expect, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import PanelClose from './PanelClose.svelte';
import CloseButton from './CloseButton.svelte';

describe('PanelClose (an in-page panel’s ×)', () => {
	it('is the dialogs’ × with a tip that is just its name (Escape does not close a panel)', async () => {
		const onclick = vi.fn();
		render(PanelClose, { onclick, label: 'Close this tab' });
		const b = screen.getByRole('button', { name: 'Close this tab' });
		expect(b.classList.contains('close-btn')).toBe(true);
		expect(b.getAttribute('title')).toBe('Close this tab');
		expect(b.getAttribute('title')).not.toMatch(/Esc/);
		await fireEvent.click(b);
		expect(onclick).toHaveBeenCalled();
	});

	it('a dialog’s × still says (Esc)', () => {
		render(CloseButton, { onclick: () => {} });
		expect(screen.getByRole('button', { name: 'Close' }).getAttribute('title')).toBe('Close (Esc)');
	});
});
