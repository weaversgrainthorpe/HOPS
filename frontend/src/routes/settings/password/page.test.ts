import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';

const calls: unknown[][] = [];
let outcome: 'ok' | 'reject' = 'ok';
vi.mock('#lib/utils/api.ts', async (orig) => ({
	...(await orig<object>()),
	changePassword: async (...a: unknown[]) => {
		calls.push(a);
		if (outcome === 'reject') throw new Error('Current password is incorrect');
	}
}));

// /settings/password: the change-password form itself, no popup.
import Page from './+page.svelte';

beforeEach(() => {
	calls.length = 0;
	outcome = 'ok';
});

async function fill(cur: string, nw: string, conf: string) {
	await fireEvent.input(screen.getByLabelText('Current password'), { target: { value: cur } });
	await fireEvent.input(screen.getByLabelText('New password'), { target: { value: nw } });
	await fireEvent.input(screen.getByLabelText('Confirm new password'), { target: { value: conf } });
}

describe('/settings/password', () => {
	it('shows the form directly: three fields, the rules and a Change password button, no dialog', () => {
		render(Page);
		expect(screen.getByRole('heading', { name: 'Password', level: 2 })).toBeTruthy();
		expect(screen.getByLabelText('Current password')).toBeTruthy();
		expect(screen.getByLabelText('New password')).toBeTruthy();
		expect(screen.getByLabelText('Confirm new password')).toBeTruthy();
		expect(screen.getByText(/8 to 72 characters/)).toBeTruthy();
		expect(screen.getByRole('button', { name: /Change password/i })).toBeTruthy();
		expect(screen.queryByRole('dialog')).toBeNull();
	});

	it('shows inline errors for a short, mismatched or unchanged password and does not call the server', async () => {
		render(Page);
		await fill('oldpassword', 'short', 'short');
		expect(screen.getByText(/at least 8 characters/)).toBeTruthy();
		await fill('oldpassword', 'longenough1', 'different1');
		expect(screen.getByText(/do not match|don't match/i)).toBeTruthy();
		await fill('samepassword', 'samepassword', 'samepassword');
		await fireEvent.click(screen.getByRole('button', { name: /Change password/i }));
		expect(screen.getByText('The new password must be different from the current password.')).toBeTruthy();
		expect(calls).toHaveLength(0);
	});

	// Task 5.A8c (S1): each problem is said once, under its box, as a sentence; nothing repeats it at the bottom. An
	// empty box gets HOPS's own words (S5), never the browser's.
	it('each problem once, under its box, as a sentence; an empty box in HOPS\'s words', async () => {
		render(Page);
		await fill('admin', 'short', 'short2');
		await fireEvent.click(screen.getByRole('button', { name: /Change password/i }));
		expect(screen.getAllByText('The password must be at least 8 characters.')).toHaveLength(1);
		expect(screen.getAllByText('The passwords do not match.')).toHaveLength(1);
		expect(screen.queryByRole('alert')).toBeNull();
		expect(calls).toHaveLength(0);
		await fill('', '', '');
		await fireEvent.click(screen.getByRole('button', { name: /Change password/i }));
		expect(screen.getByText('Type the current password.')).toBeTruthy();
		expect(screen.getByText('Type a new password.')).toBeTruthy();
		expect(screen.getByText('Type the new password again.')).toBeTruthy();
		expect(document.getElementById('change-password-form')!.hasAttribute('novalidate')).toBe(true);
		expect(calls).toHaveLength(0);
	});

	it('on success confirms, notes the other sessions were signed out, and clears the fields', async () => {
		render(Page);
		await fill('oldpassword', 'brandnewpw', 'brandnewpw');
		await fireEvent.click(screen.getByRole('button', { name: /Change password/i }));
		// Task 5.A8c (S2): the established Saved words.
		await waitFor(() => expect(screen.getByRole('status').textContent).toMatch(/Saved "Password"\..*every other browser and device/is));
		expect(screen.getByRole('status').textContent).toMatch(/still signed in here; every other browser and device has been signed out/);
		expect(calls).toEqual([['oldpassword', 'brandnewpw']]);
		expect((screen.getByLabelText('New password') as HTMLInputElement).value).toBe('');
	});

	it('a server rejection shows as an inline error', async () => {
		outcome = 'reject';
		render(Page);
		await fill('wrongwrong', 'brandnewpw', 'brandnewpw');
		await fireEvent.click(screen.getByRole('button', { name: /Change password/i }));
		const alert = await screen.findByRole('alert'); expect(alert.textContent).toContain('Current password is incorrect');
	});
});
