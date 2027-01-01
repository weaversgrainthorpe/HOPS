import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, it, expect, beforeEach, vi, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { get } from 'svelte/store';

vi.mock('#lib/utils/api.ts', async () => ({
	...(await vi.importActual<object>('#lib/utils/api.ts')),
	login: vi.fn()
}));

import * as api from '#lib/utils/api.ts';
import { LoginError } from '#lib/utils/api.ts';
import { isAuthenticated, loginError } from '#lib/stores/auth.ts';
import { toast } from '#lib/stores/toast.ts';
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

	// Task 5.B1b, U3: someone who installed with one command has only this dialog to tell them.
	it('says the first password, and that HOPS asks to change it', () => {
		const { dialog } = open();
		expect(dialog).toHaveTextContent('The first sign-in on a new HOPS: the password is admin, and HOPS then asks you to choose a password of your own.');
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
	it('Forgot password? has the line to type for each way HOPS is installed, as DEPLOY-DETAILS.md › Forgotten password has it', () => {
		open();
		const details = screen.getByText('Forgot password?').closest('details')!;
		const said = (el: Element) => (el.textContent ?? '').replace(/\s+/g, ' ').trim();
		expect(Array.from(details.querySelectorAll('p')).map(said)).toEqual([
			'On the computer that runs HOPS, type the line for how you installed it:',
			'It finds your data, prints a temporary password and signs out every browser. Sign in with that password, and HOPS asks you to choose a new one.',
			"More than one HOPS on that computer? Type the same line with --data '<data_folder>' at its end, with your data folder, such as /home/sam/hops/data, in place of <data_folder>. With Docker, put your container's name in place of the first hops instead."
		]);
		expect(Array.from(details.querySelectorAll('li')).map(said)).toEqual([
			'Linux, with the install command, in a terminal: sudo /opt/hops/hops reset-password',
			'Windows, with the install command, in PowerShell opened as administrator (click Start, type powershell, click Run as administrator on the right, then click Yes): ' +
				"& 'C:\\Program Files\\HOPS\\hops.exe' reset-password",
			'Mac, with the install command, in Terminal (press Cmd+Space, type terminal and press Return; if it asks for a password, type your Mac\'s: nothing shows as you type it): ' +
				'sudo "/Library/Application Support/HOPS/hops" reset-password',
			'Docker, in a terminal: docker exec hops ./hops reset-password',
			"A program you start yourself, in its folder: ./<program_name> reset-password on Linux or a Mac, with your program's name in place of <program_name>, such as hops-linux-amd64; " +
				'.\\hops-windows-amd64.exe reset-password in PowerShell on Windows'
		]);
		const guide = readFileSync(resolve(process.cwd(), '../DEPLOY-DETAILS.md'), 'utf8').split('\n## Forgotten password\n')[1].split('\n## ')[0];
		const lines = Array.from(details.querySelectorAll('code')).map(said).filter((l) => l.includes('reset-password'));
		expect(lines).toHaveLength(6);
		for (const line of lines) expect(guide).toContain('`' + line + '`');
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
