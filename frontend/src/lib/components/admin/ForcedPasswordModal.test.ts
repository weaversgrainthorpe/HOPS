// Task 5.A8c (S2): the first sign-in's Set a new password dialog says the password was set, with the established
// Saved toast, as it closes; (U10) it is the one place that asks, with no toast beside it sending you elsewhere.
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { get } from 'svelte/store';

vi.mock('#lib/utils/api.ts', async (orig) => ({
	...(await orig<object>()),
	changePassword: async () => {}
}));

import ForcedPasswordModal from './ForcedPasswordModal.svelte';
import { toast } from '#lib/stores/toast.ts';

beforeEach(() => toast.clear());

describe('Set a new password (first sign-in)', () => {
	it('says Saved "Password" when the dialog closes', async () => {
		const onClose = vi.fn();
		render(ForcedPasswordModal, { onClose });
		await fireEvent.input(screen.getByLabelText('Current password'), { target: { value: 'admin' } });
		await fireEvent.input(screen.getByLabelText('New password'), { target: { value: 'brandnewpw' } });
		await fireEvent.input(screen.getByLabelText('Confirm new password'), { target: { value: 'brandnewpw' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Set password' }));
		await waitFor(() => expect(onClose).toHaveBeenCalled(), { timeout: 3000 });
		expect(get(toast).map((t) => [t.type, t.message])).toEqual([['success', 'Saved "Password"']]);
	});
});
