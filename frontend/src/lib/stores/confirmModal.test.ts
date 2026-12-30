import { describe, it, expect, beforeEach } from 'vitest';
import { get } from 'svelte/store';
import { confirmModalState, confirm, confirmChoice, closeConfirmModal } from './confirmModal';

describe('confirmModal store', () => {
	beforeEach(() => {
		// Reset by closing any open modal (resolves the promise to false)
		const state = get(confirmModalState);
		if (state.isOpen) {
			closeConfirmModal(false);
		}
	});

	it('starts closed', () => {
		expect(get(confirmModalState).isOpen).toBe(false);
	});

	it('confirm() opens the modal with options', () => {
		// Don't await — confirm returns a promise that resolves when closed
		confirm({ title: 'Delete', message: 'Are you sure?' });

		const state = get(confirmModalState);
		expect(state.isOpen).toBe(true);
		expect(state.options?.title).toBe('Delete');
		expect(state.options?.message).toBe('Are you sure?');
	});

	it('resolves with true when confirmed', async () => {
		const promise = confirm({ title: 'X', message: 'X' });
		closeConfirmModal(true);
		await expect(promise).resolves.toBe(true);
	});

	it('resolves with false when canceled', async () => {
		const promise = confirm({ title: 'X', message: 'X' });
		closeConfirmModal(false);
		await expect(promise).resolves.toBe(false);
	});

	it('closes the modal after closeConfirmModal', () => {
		confirm({ title: 'X', message: 'X' });
		closeConfirmModal(true);
		expect(get(confirmModalState).isOpen).toBe(false);
	});

	it('preserves custom button labels', () => {
		confirm({
			title: 'Delete',
			message: 'Confirm?',
			confirmText: 'Yes, delete it',
			cancelText: 'Keep it'
		});

		const state = get(confirmModalState);
		expect(state.options?.confirmText).toBe('Yes, delete it');
		expect(state.options?.cancelText).toBe('Keep it');
	});

	it('preserves confirmStyle', () => {
		confirm({ title: 'X', message: 'X', confirmStyle: 'danger' });
		expect(get(confirmModalState).options?.confirmStyle).toBe('danger');
	});

	it('opening a new modal replaces the previous state', () => {
		confirm({ title: 'first', message: 'first message' });
		confirm({ title: 'second', message: 'second message' });

		const state = get(confirmModalState);
		expect(state.options?.title).toBe('second');
	});

	it('three-button variant resolves confirm / alternate / cancel', async () => {
		const a = confirmChoice({ title: 'X', message: 'X', confirmText: 'Save', alternateText: 'Discard', cancelText: 'Keep editing' });
		expect(get(confirmModalState).options?.alternateText).toBe('Discard');
		closeConfirmModal('alternate');
		await expect(a).resolves.toBe('alternate');
		const b = confirmChoice({ title: 'X', message: 'X', alternateText: 'Discard' });
		closeConfirmModal(true);
		await expect(b).resolves.toBe('confirm');
		const c = confirmChoice({ title: 'X', message: 'X', alternateText: 'Discard' });
		closeConfirmModal(false);
		await expect(c).resolves.toBe('cancel');
	});

	it('the two-button confirm never shows an alternate button', () => {
		confirm({ title: 'X', message: 'X', alternateText: 'Nope' });
		expect(get(confirmModalState).options?.alternateText).toBeUndefined();
	});

	it('a replaced modal answers cancel instead of hanging', async () => {
		const first = confirm({ title: 'first', message: 'm' });
		confirm({ title: 'second', message: 'm' });
		await expect(first).resolves.toBe(false);
	});

	it('Enter never picks the destructive button of a danger-style dialog', async () => {
		const { render } = await import('@testing-library/svelte');
		const ConfirmModal = (await import('#lib/components/ConfirmModal.svelte')).default;
		render(ConfirmModal);
		const danger = confirm({ title: 'Delete', message: 'm', confirmStyle: 'danger' });
		await Promise.resolve();
		window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' }));
		expect(get(confirmModalState).isOpen).toBe(true);
		closeConfirmModal(false);
		await expect(danger).resolves.toBe(false);

		const plain = confirm({ title: 'OK?', message: 'm' });
		await Promise.resolve();
		window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' }));
		await expect(plain).resolves.toBe(true);
	});

	it('Enter with Cancel (or the alternate) focused does not pick the main action (Task 74 fix round 1)', async () => {
		const { render, screen } = await import('@testing-library/svelte');
		const ConfirmModal = (await import('#lib/components/ConfirmModal.svelte')).default;
		render(ConfirmModal);
		const asked = confirmChoice({ title: 'Leave?', message: 'm', confirmText: 'Save', alternateText: 'Discard', cancelText: 'Cancel' });
		await Promise.resolve();
		const discard = await screen.findByRole('button', { name: 'Discard' });
		discard.focus();
		window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' }));
		expect(get(confirmModalState).isOpen).toBe(true);
		closeConfirmModal(false);
		await expect(asked).resolves.toBe('cancel');
	});

	// Task 74 fix round 2: where focus starts. A plain question on its main button; a danger or a warning
	// (Restore, Restart HOPS) on Cancel, so Enter never runs a step that destroys or signs everyone out.
	for (const [style, focusedName] of [[undefined, 'Go ahead'], ['danger', 'Cancel'], ['warning', 'Cancel']] as const) {
		it(`opening focus: ${style ?? 'plain'} question → ${focusedName}`, async () => {
			const { render, screen, waitFor } = await import('@testing-library/svelte');
			const ConfirmModal = (await import('#lib/components/ConfirmModal.svelte')).default;
			render(ConfirmModal);
			const asked = confirm({ title: 'Sure?', message: 'm', confirmText: 'Go ahead', ...(style ? { confirmStyle: style } : {}) });
			await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: focusedName })));
			closeConfirmModal(false);
			await expect(asked).resolves.toBe(false);
		});
	}

	it('Enter on the question\'s link follows the link and does not confirm', async () => {
		const { render, screen } = await import('@testing-library/svelte');
		const ConfirmModal = (await import('#lib/components/ConfirmModal.svelte')).default;
		render(ConfirmModal);
		const asked = confirm({ title: 'Sure?', message: 'm', link: { href: '#backups', text: 'Which backups HOPS keeps' } });
		const link = await screen.findByRole('link', { name: 'Which backups HOPS keeps' });
		link.focus();
		const ev = new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true });
		link.dispatchEvent(ev);
		expect(ev.defaultPrevented).toBe(false); // the browser follows the link
		expect(get(confirmModalState).isOpen).toBe(true);
		closeConfirmModal(false);
		await expect(asked).resolves.toBe(false);
	});
});
