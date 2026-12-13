import { describe, it, expect, beforeEach, vi, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { get } from 'svelte/store';

vi.mock('$lib/utils/api', async () => ({
	...(await vi.importActual<object>('$lib/utils/api')),
	login: vi.fn()
}));

import * as api from '$lib/utils/api';
import { LoginError } from '$lib/utils/api';
import { isAuthenticated, loginError, signInNotice } from '$lib/stores/auth';
import { toast } from '$lib/stores/toast';
import LoginDialog from './LoginDialog.svelte';

const apiLogin = api.login as unknown as ReturnType<typeof vi.fn>;
const SECRET = 'hunter2-secret';

function open() {
	const onSuccess = vi.fn();
	const onCancel = vi.fn();
	render(LoginDialog, { onSuccess, onCancel });
	return { onSuccess, onCancel, dialog: screen.getByRole('dialog', { name: 'Sign in' }) };
}

async function fill(pass: string) {
	await fireEvent.input(screen.getByLabelText('Password'), { target: { value: pass } });
}

describe('LoginDialog', () => {
	beforeEach(() => {
		apiLogin.mockReset();
		isAuthenticated.set(false);
	});
	afterEach(() => vi.restoreAllMocks());

	it('says why everyone was signed out, only while the server says so', async () => {
		signInNotice.set("HOPS 3.2 signed everyone out once, so sign-ins kept in older backups can't be used. Sign in again.");
		open();
		expect(screen.getByText("HOPS 3.2 signed everyone out once, so sign-ins kept in older backups can't be used. Sign in again.")).toBeTruthy();
		document.body.innerHTML = '';
		signInNotice.set('');
		open();
		expect(screen.queryByText(/signed everyone out/)).toBeNull();
	});

	it('asks only for the password, which gets focus; a hidden name is there for password managers', async () => {
		const { dialog } = open();
		expect(dialog.getAttribute('aria-modal')).toBe('true');
		expect(screen.queryByLabelText(/user ?name/i)).toBeNull();
		expect(dialog.textContent).not.toMatch(/user ?name/i);
		const password = screen.getByLabelText('Password');
		expect(password.getAttribute('type')).toBe('password');
		await waitFor(() => expect(document.activeElement).toBe(password));
		// HOPS has one admin: the name is only for the browser to save the password against, never typed or shown.
		const name = dialog.querySelector<HTMLInputElement>('input[autocomplete="username"]');
		expect(name).not.toBeNull();
		expect(name!.hidden).toBe(true);
		expect(name!.value).toBe('admin');
		expect(name!.closest('form')).toBe(password.closest('form'));
	});

	it('a wrong password shows the error in the dialog and stays open', async () => {
		apiLogin.mockRejectedValue(new LoginError('unauthorized', "That password is wrong, so you aren't signed in. Check it and try again."));
		const { onSuccess, onCancel, dialog } = open();
		await fill('wrong');
		await fireEvent.click(screen.getByRole('button', { name: 'Sign in' }));
		const alert = await screen.findByRole('alert');
		expect(alert.textContent).toContain('That password is wrong');
		expect(dialog.contains(alert)).toBe(true);
		expect(screen.getByRole('dialog', { name: 'Sign in' })).toBeTruthy();
		expect(onSuccess).not.toHaveBeenCalled();
		expect(onCancel).not.toHaveBeenCalled();
		expect(get(isAuthenticated)).toBe(false);
	});

	it('an unreachable server is shown as such, not as a wrong password', async () => {
		apiLogin.mockRejectedValue(new LoginError('network', "Couldn't reach the HOPS server. Check that it's running and your network is up."));
		open();
		await fill('x');
		await fireEvent.click(screen.getByRole('button', { name: 'Sign in' }));
		expect((await screen.findByRole('alert')).textContent).toContain("Couldn't reach the HOPS server");
	});

	it('Enter (form submit) signs in with only the password; success calls onSuccess', async () => {
		apiLogin.mockResolvedValue({ mustChangePassword: false });
		const { onSuccess, onCancel } = open();
		await fill(SECRET);
		await fireEvent.submit(screen.getByLabelText('Password').closest('form')!);
		await waitFor(() => expect(onSuccess).toHaveBeenCalledTimes(1));
		expect(apiLogin).toHaveBeenCalledWith(SECRET);
		expect(onCancel).not.toHaveBeenCalled();
		expect(get(isAuthenticated)).toBe(true);
	});

	it('Cancel and Escape call onCancel and never sign in', async () => {
		const { onCancel, onSuccess } = open();
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
		expect(onCancel).toHaveBeenCalledTimes(1);
		await fireEvent.keyDown(window, { key: 'Escape' });
		expect(onCancel).toHaveBeenCalledTimes(2);
		expect(apiLogin).not.toHaveBeenCalled();
		expect(onSuccess).not.toHaveBeenCalled();
	});

	it('never logs the password', async () => {
		const spies = (['log', 'info', 'warn', 'error', 'debug'] as const).map((m) =>
			vi.spyOn(console, m).mockImplementation(() => {})
		);
		apiLogin.mockRejectedValue(new LoginError('unauthorized', "That password is wrong, so you aren't signed in. Check it and try again."));
		open();
		await fill(SECRET);
		await fireEvent.click(screen.getByRole('button', { name: 'Sign in' }));
		await screen.findByRole('alert');
		for (const s of spies) {
			expect(JSON.stringify(s.mock.calls.map((c) => c.map(String)))).not.toContain(SECRET);
		}
	});

	it('a failure is shown once, in the dialog: no duplicate error toast', async () => {
		apiLogin.mockRejectedValue(new LoginError('unauthorized', "That password is wrong, so you aren't signed in. Check it and try again."));
		const seen: string[] = [];
		const unsub = toast.subscribe((list) => list.forEach((t) => seen.push(`${t.type}:${t.message}`)));
		open();
		await fill('wrong');
		await fireEvent.click(screen.getByRole('button', { name: 'Sign in' }));
		await screen.findByRole('alert');
		unsub();
		expect(seen.filter((t) => t.startsWith('error:'))).toEqual([]);
	});

	it('after a failed sign-in the password field has the focus again', async () => {
		apiLogin.mockRejectedValue(new LoginError('unauthorized', "That password is wrong, so you aren't signed in. Check it and try again."));
		open();
		await fill('wrong');
		screen.getByLabelText('Password').focus();
		await fireEvent.click(screen.getByRole('button', { name: 'Sign in' }));
		await screen.findByRole('alert');
		await waitFor(() => expect(document.activeElement).toBe(screen.getByLabelText('Password')));
		expect((screen.getByLabelText('Password') as HTMLInputElement).disabled).toBe(false);
	});

	it('shows the auth store\'s loginError itself (no stale copy); an old error is cleared on open', async () => {
		loginError.set('an old failure from before');
		open();
		expect(screen.queryByRole('alert')).toBeNull();
		apiLogin.mockRejectedValue(new LoginError('unauthorized', "That password is wrong, so you aren't signed in. Check it and try again."));
		await fill('wrong');
		await fireEvent.click(screen.getByRole('button', { name: 'Sign in' }));
		expect((await screen.findByRole('alert')).textContent).toContain('That password is wrong');
		loginError.set('Too many sign-in attempts. Wait a minute.');
		await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('Too many sign-in attempts'));
	});

	it('takes an intro line (Settings says what signing in is for)', () => {
		render(LoginDialog, { props: { onSuccess: vi.fn(), onCancel: vi.fn(), intro: 'Sign in to open Settings.' } });
		expect(screen.getByRole('dialog', { name: 'Sign in' }).textContent).toContain('Sign in to open Settings.');
	});
	it('Forgot password? explains the reset command', () => {
		open();
		const forgot = screen.getByText('Forgot password?');
		const text = (forgot.closest('details')?.textContent ?? '').replace(/\s+/g, ' ');
		expect(text).toContain(
			'On the computer that runs HOPS, run the HOPS program with reset-password — for example sudo /opt/hops/hops reset-password on Linux, docker exec hops ./hops reset-password in Docker, or .\\hops-windows-amd64.exe reset-password from the HOPS folder on Windows (as Administrator). It finds your data, prints a temporary password and signs out every browser; sign in with it and choose a new password.'
		);
		expect(text).not.toContain('--data');
	});
	it('two instances never share element ids; each Sign in button names its own form', () => {
		render(LoginDialog, { onSuccess: vi.fn(), onCancel: vi.fn() });
		render(LoginDialog, { onSuccess: vi.fn(), onCancel: vi.fn() });
		const forms = Array.from(document.querySelectorAll('form'));
		expect(forms).toHaveLength(2);
		expect(forms[0].id).not.toBe(forms[1].id);
		const ids = Array.from(document.querySelectorAll('[id]')).map((el) => el.id);
		expect(new Set(ids).size).toBe(ids.length);
		const submits = screen.getAllByRole('button', { name: 'Sign in' });
		expect(submits.map((b) => b.getAttribute('form')).sort()).toEqual(forms.map((f) => f.id).sort());
		for (const label of screen.getAllByLabelText('Password')) expect(label.tagName).toBe('INPUT');
	});
});
