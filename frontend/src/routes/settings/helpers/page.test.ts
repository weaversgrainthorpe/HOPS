import { onTab } from '../../../test/wireShape';
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { READ_FORMAT } from '#lib/generated/wire.ts';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';

// /settings/helpers: how it works, the computers paired with this HOPS (each with its scripts and a
// Manage menu), and Add a computer: a stepper with one command to run, which waits for the computer.
const api = vi.hoisted(() => ({
	getHelperComputers: vi.fn(),
	getHelperInstallInfo: vi.fn(),
	setHelperAddress: vi.fn(),
	mintHelperCode: vi.fn(),
	renameHelperComputer: vi.fn(),
	removeHelperComputer: vi.fn(),
	getHelperActions: vi.fn(),
	listSettings: vi.fn(),
	getConfig: vi.fn()
}));
vi.mock('#lib/utils/api.ts', async () => ({
	...(await vi.importActual<object>('#lib/utils/api.ts')),
	...api
}));
const copyText = vi.hoisted(() => vi.fn(async () => {}));
vi.mock('#lib/utils/clipboard.ts', async () => ({ ...(await vi.importActual<object>('#lib/utils/clipboard.ts')), copyText }));

vi.mock('#lib/utils/showIt.ts', () => ({ showOnDashboard: vi.fn() }));
// The page's Save for the leave prompt, as registered (the prompt itself is editSession's, tested there).
const leaveSave = vi.hoisted(() => ({ fn: null as null | (() => Promise<boolean>) }));
vi.mock('#lib/stores/editSession.ts', async () => {
	const actual = await vi.importActual<typeof import('#lib/stores/editSession.ts')>('#lib/stores/editSession.ts');
	return {
		...actual,
		setPageSave: (fn: (() => Promise<boolean>) | null) => {
			leaveSave.fn = fn;
			return actual.setPageSave(fn);
		}
	};
});

import Page from './+page.svelte';
import { showOnDashboard } from '#lib/utils/showIt.ts';
import { config, configError } from '#lib/stores/config.ts';
import type { Config } from '#lib/types/index.ts';
import { globalAnimations } from '#lib/settings/globalAnimations.ts';
import { setAnimationEnv, resetDropAnimationForTests, type AnimationsMode } from '#lib/editor/drag/dropAnimation.ts';
import { SOFT_PULSE_MS, APPEAR_MS, PULSE_RING_GAP_MS } from '#lib/editor/drag/flourishes.ts';
import type { Computer, InstallInfo } from '#lib/helper/computers.ts';
import { whereToRun } from '#lib/helper/computers.ts';
import { formatDate } from '#lib/utils/dateTime.ts';
import { get } from 'svelte/store';
import { pageUnsaved } from '#lib/stores/editSession.ts';
import { confirmModalState, closeConfirmModal } from '#lib/stores/confirmModal.ts';
import { ComputerInUseError } from '#lib/utils/api.ts';

const hour = 3600_000;
const iso = (ms: number) => new Date(ms).toISOString();
// When the computers said hello: one moment, so a list looked at again is the same hello (not a new one).
const HELLO = iso(Date.now() - 5 * 60_000);

function computer(over: Partial<Computer>): Computer {
	const createdAt = over.createdAt ?? iso(Date.now() - hour);
	return {
		pairedAt: createdAt,
		id: 'a1',
		name: 'pgdev',
		account: 'jo',
		os: 'linux',
		arch: 'amd64',
		version: '3.2.0',
		link: 1,
		lastSeen: iso(Date.now() - 5 * 60_000),
		factsAt: HELLO,
		nameShortened: false,
		factsShortened: { os: false, arch: false, version: false, account: false },
		createdAt: iso(Date.now() - hour),
		online: true,
		...over
	};
}

function info(over: Partial<InstallInfo> = {}): InstallInfo {
	return {
		hopsVersion: '3.2.0',
		helperAddress: 'http://hops.example.lan:8080',
		downloads: { available: true, version: '3.2.0', files: [] },
		updateKey: '1999.abcd',
		updateKeyExpiresAt: iso(Date.now() + hour),
		...over
	};
}

const lineOf = (p: 'linux' | 'windows') => document.querySelector(`code[data-platform="${p}"]`)?.textContent ?? null;
const row = (name: string) => screen.getByRole('listitem', { name });
// Pasted into a PowerShell opened as administrator, like the install (Task 5.A8g).
const WIN_UNINSTALL = `try { & ([scriptblock]::Create((irm 'http://hops.example.lan:8080/api/helpers/uninstall.ps1'))) } catch { "Couldn't get the uninstall from HOPS, so nothing was changed: $($_.Exception.Message)" }`;
const LINUX_UPDATE = "if command -v curl >/dev/null; then curl -gsSL 'http://hops.example.lan:8080/api/helpers/install.sh?update=1999.abcd'; else wget -nv --content-on-error -O- 'http://hops.example.lan:8080/api/helpers/install.sh?update=1999.abcd'; fi | sh";
/** Manage ▾ › one of its jobs, on that computer's entry. */
async function manage(name: string, job: string) {
	await fireEvent.click(within(row(name)).getByRole('button', { name: /^Manage/ }));
	await fireEvent.click(within(row(name)).getByRole('menuitem', { name: new RegExp(`^${job}`) }));
}
/** Answer the Remove question (the shared confirm: no tiles use it, or that couldn't be checked). */
async function answer(yes: boolean) {
	await waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
	closeConfirmModal(yes);
}
async function removeIt(name: string) {
	await manage(name, 'Remove from HOPS');
	await answer(true);
}
const addedDay = (at: string) => new Date(at).toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' });
const startAdding = async () => fireEvent.click(await screen.findByRole('button', { name: 'Add a computer' }));
const addressField = () => screen.getByLabelText('Address computers use for HOPS') as HTMLInputElement;
async function openOptions() {
	const summary = screen.getByText(/^Options: a different scripts folder/);
	const details = summary.closest('details')!;
	if (!details.open) await fireEvent.click(summary);
}
async function changeAddress() {
	await openOptions();
	const change = screen.queryByRole('button', { name: 'Change' });
	if (change) await fireEvent.click(change);
}

beforeEach(() => {
	for (const f of Object.values(api)) f.mockReset();
	pageUnsaved.set(false);
	copyText.mockClear();
	api.getHelperComputers.mockResolvedValue([
		computer({}),
		computer({ id: 'b2', name: 'winbox', os: 'windows', online: false, lastSeen: iso(Date.now() - 3 * hour) }),
		computer({ id: 'c3', name: 'oldpi', arch: 'armv7', version: '3.1.0' }),
		// A row this page doesn't fully understand: never online.
		{ ...computer({ id: 'd4', name: 'strange' }), online: 'yes' as unknown as boolean }
	]);
	api.getHelperInstallInfo.mockResolvedValue(info());
	api.listSettings.mockRejectedValue(new Error('not asked in these tests'));
	globalAnimations.set(null);
	api.setHelperAddress.mockImplementation(async (a: string) => a.trim().replace(/\/+$/, ''));
	api.mintHelperCode.mockResolvedValue({ code: 'K7Q1-ABCD-EFGH-JKMN', expiresAt: iso(Date.now() + hour), mintedAt: iso(Date.now()) });
	api.getHelperActions.mockResolvedValue({ listing: { folder: '/home/jo/HOPS actions', actions: [], ignored: [] }, at: iso(Date.now()) });
});
afterEach(() => vi.restoreAllMocks());

describe('/settings/helpers: how it works', () => {
	it('says how remote script tiles work in 3 steps, and the computers have no Refresh button (they update by themselves)', async () => {
		render(Page);
		const how = screen.getByRole('list', { name: 'How remote script tiles work' });
		expect(within(how).getAllByRole('listitem').map((li) => li.textContent?.replace(/\s+/g, ' ').trim())).toEqual([
			'1 · Add a computerRun one command on it. The HOPS helper installs and connects.',
			'2 · Add scriptsPut scripts in its HOPS actions folder.',
			'3 · Make a tileAdd a remote script tile and pick the computer and script.'
		]);
		await screen.findByText('Offline · last seen 3 hours ago');
		for (const b of screen.queryAllByRole('button', { name: /Refresh/ })) expect(b.closest('[data-testid="scripts"]'), 'only a scripts list has one').not.toBeNull();
		expect(screen.getByText('Updates by itself')).toBeTruthy();
	});
});

describe('/settings/helpers: your computers', () => {
	it('shows each computer with a state pill, one facts line, an update banner only when needed', async () => {
		render(Page);
		expect(screen.getByRole('heading', { name: 'HOPS helpers', level: 2 })).toBeTruthy();
		expect(screen.getByRole('heading', { name: 'Your computers', level: 3 })).toBeTruthy();
		await screen.findByText('Offline · last seen 3 hours ago');
		expect(row('pgdev').dataset.state).toBe('online');
		expect(within(row('pgdev')).getByText('Online')).toBeTruthy();
		expect(within(row('pgdev')).queryByTestId('update-banner')).toBeNull();
		expect(row('pgdev').querySelector('.facts')?.textContent?.replace(/\s+/g, ' ').trim()).toBe(
			`Linux · amd64 · scripts run as jo · helper 3.2.0 · added ${addedDay(computer({}).createdAt)} · as of its last hello, ${formatDate(HELLO, 'dateTime')}`
		);

		expect(row('winbox').dataset.state).toBe('offline');
		expect(row('oldpi').dataset.state).toBe('outdated');
		expect(within(row('oldpi')).getByText('Online · update needed')).toBeTruthy();
		expect(within(row('oldpi')).getByTestId('update-banner').textContent).toContain('Its helper is 3.1.0 and HOPS is 3.2.0. Update it.');
		// Show how opens its Update panel: the update command keeps the pairing (the update key, no code).
		await fireEvent.click(within(row('oldpi')).getByRole('button', { name: 'Show how' }));
		expect(within(row('oldpi')).getByText(LINUX_UPDATE)).toBeTruthy();
		expect(within(row('oldpi')).getByText(/^Works for 1 hour \((about 1 hour|about 59 minutes) left\)\.$/)).toBeTruthy();

		expect(row('strange').dataset.state).toBe('offline');
		expect(within(row('strange')).queryByText('Online')).toBeNull();
	});

	it('an offline computer that needs an update says to update it when it is back', async () => {
		api.getHelperComputers.mockResolvedValue([computer({ id: 'b2', name: 'winbox', os: 'windows', online: false, version: '3.1.0' })]);
		render(Page);
		await screen.findByText(/Offline · last seen/);
		expect(within(row('winbox')).getByTestId('update-banner').textContent).toContain("Its helper is 3.1.0 and HOPS is 3.2.0. Update it when it's back online.");
	});

	it('a failed load is a visible error, never "no computers"', async () => {
		api.getHelperComputers.mockRejectedValue(new Error('HOPS hit an error'));
		render(Page);
		expect((await screen.findByText(/Couldn't load the computers: HOPS hit an error/)).closest('[role="alert"]')).toBeTruthy();
		expect(screen.queryByText(/No computers yet/)).toBeNull();
	});

	it('says when HOPS has no helper downloads', async () => {
		api.getHelperInstallInfo.mockResolvedValue(info({ downloads: { available: false, problem: 'This HOPS was built without the HOPS helper downloads.', files: [] } }));
		render(Page);
		expect((await screen.findByText(/Commands from this HOPS won't work: This HOPS was built without/)).closest('[role="alert"]')).toBeTruthy();
	});

	it('renames only on Save: a typed name says "Not saved yet", Cancel puts it back, a failure says so', async () => {
		api.renameHelperComputer.mockResolvedValueOnce(computer({ name: 'database' }));
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		const pgdev = screen.getByLabelText('Name of pgdev') as HTMLInputElement;
		expect(within(row('pgdev')).queryByRole('button', { name: 'Save' })).toBeNull();
		await fireEvent.input(pgdev, { target: { value: ' database ' } });
		// Leaving the field saves nothing: the change is shown as not saved, with Cancel and Save.
		await fireEvent.change(pgdev);
		await fireEvent.blur(pgdev);
		expect(api.renameHelperComputer).not.toHaveBeenCalled();
		expect(within(row('pgdev')).getByText('Not saved yet')).toBeTruthy();
		expect(get(pageUnsaved)).toBe(true);
		await fireEvent.click(within(row('pgdev')).getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(api.renameHelperComputer).toHaveBeenCalledWith('a1', 'database'));
		await screen.findByLabelText('Name of database');
		expect(within(row('database')).queryByText('Not saved yet')).toBeNull();
		expect(get(pageUnsaved)).toBe(false);

		// Cancel (and Escape) put the saved name back.
		const winbox = screen.getByLabelText('Name of winbox') as HTMLInputElement;
		await fireEvent.input(winbox, { target: { value: 'other' } });
		await fireEvent.click(within(row('winbox')).getByRole('button', { name: 'Cancel' }));
		expect((screen.getByLabelText('Name of winbox') as HTMLInputElement).value).toBe('winbox');
		await fireEvent.input(winbox, { target: { value: 'other' } });
		await fireEvent.keyDown(winbox, { key: 'Escape' });
		expect((screen.getByLabelText('Name of winbox') as HTMLInputElement).value).toBe('winbox');
		expect(within(row('winbox')).queryByText('Not saved yet')).toBeNull();

		// A refusal is said under the field; the typed name stays, still not saved.
		api.renameHelperComputer.mockRejectedValueOnce(new Error("A computer's name is 1 to 64 characters."));
		await fireEvent.input(winbox, { target: { value: '' } });
		await fireEvent.submit(winbox.closest('form')!);
		expect(await screen.findByText(/Couldn't rename it: A computer's name is 1 to 64 characters\./)).toBeTruthy();
		expect((screen.getByLabelText('Name of winbox') as HTMLInputElement).value).toBe('');
		expect(within(row('winbox')).getByText('Not saved yet')).toBeTruthy();
		expect(get(pageUnsaved)).toBe(true);
	});

	it('Manage is a keyboard-friendly menu: each job says when you would use it; Escape closes it', async () => {
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		const btn = within(row('pgdev')).getByRole('button', { name: /^Manage/ });
		expect(btn.getAttribute('aria-expanded')).toBe('false');
		await fireEvent.click(btn);
		expect(btn.getAttribute('aria-expanded')).toBe('true');
		const menu = document.getElementById(btn.getAttribute('aria-controls')!)!;
		expect([...menu.querySelectorAll('button')].map((b) => b.textContent)).toEqual([
			'Update the helperAfter you update HOPS. Keeps everything.',
			'HOPS has a new addressPoints this computer at it. Keeps its tiles.',
			'Uninstall the helper from pgdevTakes the helper off. Your scripts stay.',
			'Remove from HOPSOnly when no tile uses it.'
		]);
		await waitFor(() => expect(document.activeElement).toBe(menu.querySelector('button')));
		await fireEvent.keyDown(window, { key: 'Escape' });
		expect(btn.getAttribute('aria-expanded')).toBe('false');
		expect(document.getElementById('manage-menu-a1')).toBeNull();
		expect(document.activeElement).toBe(btn);
	});

	// A33-13: the job pointed at had the menu's own background, so nothing showed. The Recently used menu's colour.
	it("a job in the Manage menu shows it is pointed at: a colour that isn't the menu's own", () => {
		const css = readFileSync(resolve(process.cwd(), 'src/routes/settings/helpers/+page.svelte'), 'utf8').replace(/^[\s\S]*<style>/, '');
		const rule = (sel: string) => new RegExp(`${sel.replace(/[.]/g, '\\.')}\\s*\\{([^}]*)\\}`).exec(css)?.[1] ?? '';
		const background = (sel: string) => /background: ([^;]+);/.exec(rule(sel))?.[1];
		expect(background('.menu')).toBe('var(--bg-secondary)');
		expect(background('.menu button:hover,\n  .menu button:focus-visible')).toBe('var(--bg-tertiary)');
	});

	it('one panel at a time: Uninstall shows its command; choosing Update replaces it', async () => {
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await manage('winbox', 'Uninstall the helper from winbox');
		expect(within(row('winbox')).getByText(WIN_UNINSTALL)).toBeTruthy();
		await manage('pgdev', 'Update the helper');
		expect(within(row('pgdev')).getByText(LINUX_UPDATE)).toBeTruthy();
		expect(within(row('winbox')).queryByText(WIN_UNINSTALL)).toBeNull();
		// Task 5.B1b, U6: pgdev's helper is this HOPS's version, so the panel says nothing is owed; the command stays.
		expect(row('pgdev').textContent).toContain('The HOPS helper on pgdev is up to date: it is 3.2.0, the same as this HOPS, so there is nothing to do. This command installs it again, if you ever need to.');
		await manage('oldpi', 'Update the helper');
		expect(row('oldpi').textContent).toContain("Update the HOPS helper on oldpi to this HOPS's version. It keeps its pairing and folder.");
	});

	it("a Windows computer's Uninstall with no saved address says to set it first, never a broken line", async () => {
		api.getHelperInstallInfo.mockResolvedValue(info({ helperAddress: '' }));
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await manage('winbox', 'Uninstall the helper from winbox');
		const r = within(row('winbox'));
		expect(r.getByText(/There's no uninstall command yet: HOPS doesn't know the address computers use for it\. Set it here first\./)).toBeTruthy();
		expect(r.queryByText(/uninstall\.ps1/)).toBeNull();
		// Linux and macOS lines don't need the address.
		await manage('pgdev', 'Uninstall the helper from pgdev');
		expect(within(row('pgdev')).getByText('sudo /usr/local/bin/hops-helper uninstall')).toBeTruthy();
	});

	it("a Mac's Uninstall shows the program in its root-only folder, and Linux's where it was", async () => {
		api.getHelperComputers.mockResolvedValue([computer({}), computer({ id: 'm1', name: 'imac', os: 'darwin', arch: 'arm64' })]);
		render(Page);
		await screen.findAllByText('Online');
		await manage('imac', 'Uninstall the helper from imac');
		expect(within(row('imac')).getByText("sudo '/Library/Application Support/HOPS helper/hops-helper' uninstall")).toBeTruthy();
		await manage('pgdev', 'Uninstall the helper from pgdev');
		expect(within(row('pgdev')).getByText('sudo /usr/local/bin/hops-helper uninstall')).toBeTruthy();
	});

	it('no saved address yet: the Update panel says so and offers the field, never a broken command', async () => {
		api.getHelperInstallInfo.mockResolvedValue(info({ helperAddress: '' }));
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await manage('pgdev', 'Update the helper');
		expect(within(row('pgdev')).getByText(/There's no update command yet/).closest('[role="alert"]')).toBeTruthy();
		expect(row('pgdev').querySelector('code[data-line="update"]')).toBeNull();
		expect(within(row('pgdev')).getByLabelText('Address computers use for HOPS')).toBeTruthy();
	});

	// A33-6: the update command's hour starts when the page loads, not when Update the helper is opened.
	it('the update command says how long is left, not only that it works for 1 hour', async () => {
		api.getHelperInstallInfo.mockResolvedValue(info({ updateKeyExpiresAt: iso(Date.now() + 5.5 * 60_000) }));
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await manage('pgdev', 'Update the helper');
		expect(within(row('pgdev')).getByText('Works for 1 hour (about 5 minutes left).')).toBeTruthy();
	});

	it('an expired update command is struck through, its Copy off, with Get a new command', async () => {
		api.getHelperInstallInfo.mockResolvedValue(info({ updateKeyExpiresAt: iso(Date.now() - 1000) }));
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await manage('pgdev', 'Update the helper');
		expect(within(row('pgdev')).getByText('This command has expired. Update commands work for 1 hour.')).toBeTruthy();
		expect((within(row('pgdev')).getByRole('button', { name: 'Copy' }) as HTMLButtonElement).disabled).toBe(true);
		const calls = api.getHelperInstallInfo.mock.calls.length;
		await fireEvent.click(within(row('pgdev')).getByRole('button', { name: 'Get a new command' }));
		await waitFor(() => expect(api.getHelperInstallInfo.mock.calls.length).toBe(calls + 1));
	});

	// A33-7: the update command's Get a new command says it is asking, and why it failed, where it was clicked.
	it('Get a new command on the update command: busy while it asks, its failure under it, then the new command', async () => {
		api.getHelperInstallInfo.mockResolvedValue(info({ updateKeyExpiresAt: iso(Date.now() - 1000) }));
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await manage('pgdev', 'Update the helper');
		const pg = within(row('pgdev'));
		const again = () => pg.getByRole('button', { name: 'Get a new command' }) as HTMLButtonElement;
		let fail: (e: Error) => void = () => {};
		api.getHelperInstallInfo.mockImplementationOnce(() => new Promise((_r, no) => (fail = no)));
		await fireEvent.click(again());
		expect(again().disabled).toBe(true);
		expect(again().getAttribute('aria-busy')).toBe('true');
		fail(new Error('HOPS is busy'));
		expect((await pg.findByText("Couldn't get a command: HOPS is busy")).getAttribute('role')).toBe('alert');
		expect(again().disabled).toBe(false);
		api.getHelperInstallInfo.mockResolvedValue(info({ updateKey: '2000.new' }));
		await fireEvent.click(again());
		await waitFor(() => expect(row('pgdev').querySelector('code[data-line="update"]')?.textContent).toContain('update=2000.new'));
		expect(pg.queryByText(/Couldn't get a command/)).toBeNull();
		expect(pg.queryByRole('button', { name: 'Get a new command' })).toBeNull();
	});

	// Task 5.B1b, W3 and W4: a helper was uninstalled with HOPS's own command, and the page said to check it was
	// switched on, then offered the uninstall again and spoke of tiles it didn't have.
	it('an uninstalled helper: says so and what to do, offers only Remove from HOPS, and once removed nothing more', async () => {
		const at = iso(Date.now() - 60_000);
		api.getHelperComputers.mockResolvedValue([computer({ online: false, uninstalledAt: at, version: '3.1.0' }), computer({ id: 'b2', name: 'winbox', os: 'windows' })]);
		api.removeHelperComputer.mockResolvedValue(undefined);
		render(Page);
		const pg = within(await screen.findByRole('listitem', { name: 'pgdev' }));
		expect(pg.getByText('Helper uninstalled')).toBeTruthy();
		expect(pg.getByText(`The HOPS helper was uninstalled from "pgdev" on ${formatDate(at, 'dateTime')}, so HOPS can't run its scripts. To take it off this list, click Manage › Remove from HOPS. To use it again, click Add a computer below.`)).toBeTruthy();
		expect(row('pgdev').textContent).not.toMatch(/switched on|Offline|Update it/);
		expect(pg.queryByRole('button', { name: 'Retry' })).toBeNull();
		expect(api.getHelperActions).not.toHaveBeenCalledWith('a1');
		await fireEvent.click(pg.getByRole('button', { name: /^Manage/ }));
		expect(pg.getAllByRole('menuitem').map((m) => m.querySelector('.t')?.textContent)).toEqual(['Remove from HOPS']);
		await fireEvent.click(pg.getByRole('menuitem'));
		await waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		expect(get(confirmModalState).options?.message).toContain('Its HOPS helper is already uninstalled.');
		closeConfirmModal(true);
		await waitFor(() => expect(row('pgdev').dataset.state).toBe('removed'));
		expect(pg.getByText('Removed from HOPS. Its HOPS helper was already uninstalled, so there is nothing else to do.')).toBeTruthy();
		expect(row('pgdev').textContent).not.toMatch(/hops-helper uninstall|tiles/);
	});

	it('Remove from HOPS asks first (the shared question), then shows it removed with its uninstall command', async () => {
		api.removeHelperComputer.mockResolvedValue(undefined);
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await manage('winbox', 'Remove from HOPS');
		await waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		expect(get(confirmModalState).options?.title).toBe('Remove "winbox" from HOPS?');
		// The dashboards aren't loaded here: said, and the server checks as it removes.
		expect(get(confirmModalState).options?.message).toContain("Where it is used couldn't be checked");
		expect(get(confirmModalState).options?.message).toContain('so HOPS checks before removing and stops if it is in use');
		// Cancel leaves it.
		closeConfirmModal(false);
		await new Promise((r) => setTimeout(r, 0));
		expect(api.removeHelperComputer).not.toHaveBeenCalled();

		await removeIt('pgdev');
		await waitFor(() => expect(row('pgdev').dataset.state).toBe('removed'));
		expect(api.removeHelperComputer).toHaveBeenCalledWith('a1');
		// No tile used it (HOPS refuses otherwise), so nothing is said about tiles (W4).
		expect(within(row('pgdev')).getByText('Removed from HOPS: its helper can no longer reach HOPS.')).toBeTruthy();
		// One sentence that says where and how (no "…is kept): In a terminal…").
		expect(within(row('pgdev')).getByText(
			'To take the HOPS helper off that computer (its HOPS actions folder is kept), paste this in a terminal on that computer (it asks for your password):'
		)).toBeTruthy();
		expect(within(row('pgdev')).getByText('sudo /usr/local/bin/hops-helper uninstall')).toBeTruthy();
		expect(within(row('pgdev')).queryByText('Online')).toBeNull();
		await fireEvent.click(within(row('pgdev')).getByRole('button', { name: 'Dismiss' }));
		expect(screen.queryByRole('listitem', { name: 'pgdev' })).toBeNull();
	});

	describe('refreshes by itself', () => {
		beforeEach(() => vi.useFakeTimers({ shouldAdvanceTime: true }));
		afterEach(() => {
			vi.useRealTimers();
			Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'visible' });
		});

		it('a computer that comes online or is just added shows by itself', async () => {
			render(Page);
			await screen.findByText('Offline · last seen 3 hours ago');
			api.getHelperComputers.mockResolvedValue([
				computer({}),
				computer({ id: 'b2', name: 'winbox', os: 'windows', online: true, lastSeen: iso(Date.now()) }),
				computer({ id: 'e5', name: 'newbox' })
			]);
			await vi.advanceTimersByTimeAsync(5_000);
			await waitFor(() => expect(row('winbox').dataset.state).toBe('online'));
			expect(row('newbox')).toBeTruthy();
		});

		it("a name typed but not saved survives the list's own refresh", async () => {
			render(Page);
			await screen.findByText('Offline · last seen 3 hours ago');
			await fireEvent.input(screen.getByLabelText('Name of pgdev'), { target: { value: 'database' } });
			const calls = api.getHelperComputers.mock.calls.length;
			await vi.advanceTimersByTimeAsync(5_000);
			await waitFor(() => expect(api.getHelperComputers.mock.calls.length).toBeGreaterThan(calls));
			expect((screen.getByLabelText('Name of pgdev') as HTMLInputElement).value).toBe('database');
			expect(within(row('pgdev')).getByText('Not saved yet')).toBeTruthy();
		});

		it('keeps a computer removed here, with its uninstall line, though HOPS no longer lists it', async () => {
			api.removeHelperComputer.mockResolvedValue(undefined);
			render(Page);
			await screen.findByText('Offline · last seen 3 hours ago');
			await removeIt('pgdev');
			await waitFor(() => expect(row('pgdev').dataset.state).toBe('removed'));
			api.getHelperComputers.mockResolvedValue([computer({ id: 'b2', name: 'winbox', os: 'windows' })]);
			await vi.advanceTimersByTimeAsync(5_000);
			await waitFor(() => expect(screen.queryByRole('listitem', { name: 'oldpi' })).toBeNull());
			expect(row('pgdev').dataset.state).toBe('removed');
			expect(within(row('pgdev')).getByText('sudo /usr/local/bin/hops-helper uninstall')).toBeTruthy();
		});

		it('a failed refresh says so, keeping the last list', async () => {
			render(Page);
			await screen.findByText('Offline · last seen 3 hours ago');
			api.getHelperComputers.mockRejectedValue(new Error('HOPS is restarting'));
			await vi.advanceTimersByTimeAsync(5_000);
			expect(await screen.findByText(/Couldn't load the computers: HOPS is restarting/)).toBeTruthy();
			expect(row('winbox')).toBeTruthy();
		});

		it('does not ask HOPS while the page is hidden, and asks again when it is seen', async () => {
			render(Page);
			await screen.findByText('Offline · last seen 3 hours ago');
			const calls = api.getHelperComputers.mock.calls.length;
			Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'hidden' });
			await vi.advanceTimersByTimeAsync(20_000);
			expect(api.getHelperComputers.mock.calls.length).toBe(calls);
			Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'visible' });
			document.dispatchEvent(new Event('visibilitychange'));
			await waitFor(() => expect(api.getHelperComputers.mock.calls.length).toBe(calls + 1));
		});
	});

	// A computer that comes online pulses its dot once; a new one slides in. Never on first load.
	describe('shows what changed', () => {
		let anims: { el: Element; frames: Keyframe[]; opts: KeyframeAnimationOptions }[] = [];
		let reduced = false;
		/** The global Animations setting as HOPS gives it (null: HOPS couldn't be asked). */
		function motion(mode: AnimationsMode | null = 'on') {
			if (mode) api.listSettings.mockResolvedValue({ settings: [{ key: 'display.animations', value: mode }] });
			else api.listSettings.mockRejectedValue(new Error('HOPS is restarting'));
			setAnimationEnv({
				reducedMotion: () => reduced,
				animate: (el, frames, opts) => {
					anims.push({ el, frames, opts });
					return { onfinish: null, oncancel: null, cancel() {} } as unknown as Animation;
				}
			});
		}
		beforeEach(() => {
			vi.useFakeTimers({ shouldAdvanceTime: true });
			resetDropAnimationForTests();
			anims = [];
			reduced = false;
		});
		afterEach(() => {
			vi.useRealTimers();
			resetDropAnimationForTests();
			globalAnimations.set(null);
		});
		const cameOnline = () => api.getHelperComputers.mockResolvedValue([
			computer({}),
			computer({ id: 'b2', name: 'winbox', os: 'windows', online: true, lastSeen: iso(Date.now()) }),
			computer({ id: 'c3', name: 'oldpi', arch: 'armv7', version: '3.1.0' }),
			computer({ id: 'e5', name: 'newbox' })
		]);

		it('reads the global Animations setting itself (no dashboard needed)', async () => {
			motion('always');
			reduced = true;
			render(Page);
			await waitFor(() => expect(api.listSettings).toHaveBeenCalled());
			await screen.findByText('Offline · last seen 3 hours ago');
			cameOnline();
			await vi.advanceTimersByTimeAsync(5_000);
			await waitFor(() => expect(anims.length).toBe(4)); // Always: even under reduced motion (dot, two rings, a slide)
		});

		it('a computer removed and paired again slides in again', async () => {
			motion();
			api.removeHelperComputer.mockResolvedValue(undefined);
			render(Page);
			await screen.findByText('Offline · last seen 3 hours ago');
			await removeIt('oldpi');
			await waitFor(() => expect(row('oldpi').dataset.state).toBe('removed'));
			// Gone from HOPS's list, then back: either way it is new to this page.
			api.getHelperComputers.mockResolvedValue([computer({}), computer({ id: 'b2', name: 'winbox', os: 'windows', online: false, lastSeen: iso(Date.now() - 3 * hour) })]);
			await vi.advanceTimersByTimeAsync(5_000);
			await vi.advanceTimersByTimeAsync(0);
			anims = [];
			api.getHelperComputers.mockResolvedValue([
				computer({}), computer({ id: 'b2', name: 'winbox', os: 'windows', online: false, lastSeen: iso(Date.now() - 3 * hour) }),
				computer({ id: 'c3', name: 'oldpi', arch: 'armv7', version: '3.1.0' })
			]);
			await vi.advanceTimersByTimeAsync(5_000);
			await waitFor(() => expect(anims.some((a) => a.el === row('oldpi'))).toBe(true));
		});

		it('removed and paired again before the next refresh: it still slides in', async () => {
			motion();
			api.removeHelperComputer.mockResolvedValue(undefined);
			render(Page);
			await screen.findByText('Offline · last seen 3 hours ago');
			await removeIt('pgdev');
			await waitFor(() => expect(row('pgdev').dataset.state).toBe('removed'));
			anims = [];
			await vi.advanceTimersByTimeAsync(5_000); // HOPS still lists it (paired again)
			await waitFor(() => expect(anims.some((a) => a.el === row('pgdev'))).toBe(true));
		});

		it('nothing on first load', async () => {
			motion();
			render(Page);
			await screen.findByText('Offline · last seen 3 hours ago');
			await vi.advanceTimersByTimeAsync(0);
			expect(anims).toEqual([]);
		});

		it('a computer that comes online pulses its dot once; a new one slides in', async () => {
			motion();
			render(Page);
			await screen.findByText('Offline · last seen 3 hours ago');
			cameOnline();
			await vi.advanceTimersByTimeAsync(5_000);
			await waitFor(() => expect(anims.length).toBe(4));
			const dot = row('winbox').querySelector('.dot')!;
			const pulse = anims.find((a) => a.el === dot);
			expect(pulse?.opts.duration).toBe(SOFT_PULSE_MS);
			// Two soft rings spread from the dot, one after the other.
			const rings = anims.filter((a) => a.el.getAttribute('data-testid') === 'flourish-pulse-ring');
			expect(rings.map((a) => a.el.parentElement)).toEqual([dot, dot]);
			expect(rings.map((a) => a.opts.delay)).toEqual([0, PULSE_RING_GAP_MS]);
			expect(rings[0].frames[rings[0].frames.length - 1]).toMatchObject({ opacity: 0 });
			expect(Number(rings[1].opts.delay) + Number(rings[1].opts.duration)).toBeLessThanOrEqual(SOFT_PULSE_MS);
			const slide = anims.find((a) => a.el === row('newbox'));
			expect(slide?.opts.duration).toBe(APPEAR_MS);
			expect(slide?.frames[0]).toMatchObject({ opacity: 0 });
			// Nothing else changed: the next refresh plays nothing.
			anims = [];
			await vi.advanceTimersByTimeAsync(5_000);
			await vi.advanceTimersByTimeAsync(0);
			expect(anims).toEqual([]);
		});

		for (const [why, go] of [['reduced motion', () => { reduced = true; motion('on'); }], ['Animations Off', () => motion('off')], ["the setting couldn't be read", () => motion(null)]] as const) {
			it(`${why}: the list changes, nothing moves`, async () => {
				go();
				render(Page);
				await screen.findByText('Offline · last seen 3 hours ago');
				cameOnline();
				await vi.advanceTimersByTimeAsync(5_000);
				await waitFor(() => expect(row('winbox').dataset.state).toBe('online'));
				expect(row('newbox')).toBeTruthy();
				expect(anims).toEqual([]);
			});
		}
	});


	// W4: a reinstall after an uninstall adds a second computer with the same name. Nothing is removed by
	// itself (two computers may share a name): the older one says so, with its Remove.
	it('two computers with the same name and system: the older one says a newer one was added, with a button to remove it', async () => {
		const older = computer({ id: 'w1', name: 'DESKTOP-MJ2ENDD', os: 'windows', online: false, createdAt: iso(Date.now() - 48 * hour) });
		const newer = computer({ id: 'w2', name: 'desktop-mj2endd', os: 'windows', createdAt: iso(Date.now() - 2 * hour) });
		// Same name on another system: a different computer, no note.
		const linux = computer({ id: 'w3', name: 'Desktop-MJ2ENDD', os: 'linux', createdAt: iso(Date.now() - hour) });
		api.getHelperComputers.mockResolvedValue([older, newer, linux, computer({})]);
		render(Page);
		await screen.findAllByText('Online');
		const pcs = screen.getAllByRole('listitem').filter((li) => li.dataset.computerId);
		const pc = (id: string) => pcs.find((li) => li.dataset.computerId === id)!;
		const note = within(pc('w1')).getByTestId('same-name');
		expect(note.textContent?.replace(/\s+/g, ' ').trim()).toContain(
			`Another computer named "DESKTOP-MJ2ENDD" was added after this one (on ${formatDate(newer.createdAt, 'dateTime')}). If it's the same computer, this one is out of date: remove it.`
		);
		expect(within(pc('w2')).queryByTestId('same-name')).toBeNull();
		expect(within(pc('w3')).queryByTestId('same-name')).toBeNull();
		expect(within(pc('a1')).queryByTestId('same-name')).toBeNull();
		// Each computer says when it was added, so the two can be told apart anyway.
		expect(pc('w1').querySelector('.facts')?.textContent).toContain(`added ${addedDay(older.createdAt)}`);
		expect(pc('w2').querySelector('.facts')?.textContent).toContain(`added ${addedDay(newer.createdAt)}`);
		// Its button opens this computer's Remove confirmation.
		await fireEvent.click(within(note).getByRole('button', { name: 'Remove this one' }));
		await waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		expect(get(confirmModalState).options?.title).toBe('Remove "DESKTOP-MJ2ENDD" from HOPS?');
		api.removeHelperComputer.mockResolvedValue(undefined);
		closeConfirmModal(true);
		await waitFor(() => expect(api.removeHelperComputer).toHaveBeenCalledWith('w1'));
		// The newer one may be the same computer: the uninstall command would take off the helper it uses now (Task 9.68).
		await waitFor(() => expect(pc('w1').dataset.state).toBe('removed'));
		expect(within(pc('w1')).getByText('Removed from HOPS: its helper can no longer reach HOPS.')).toBeTruthy();
		expect(pc('w1').textContent).not.toMatch(/uninstall|take the HOPS helper off/i);
		expect(within(pc('w1')).getByRole('button', { name: 'Dismiss' })).toBeTruthy();
	});

	it('a newer computer with the same name on another system, or an older one, leaves the uninstall command of a removed one', async () => {
		const c = computer({ id: 'w1', name: 'attic', createdAt: iso(Date.now() - 24 * hour) });
		const older = computer({ id: 'w2', name: 'attic', createdAt: iso(Date.now() - 48 * hour) });
		const other = computer({ id: 'w3', name: 'attic', os: 'windows', createdAt: iso(Date.now() - hour) });
		api.getHelperComputers.mockResolvedValue([c, older, other]);
		api.removeHelperComputer.mockResolvedValue(undefined);
		render(Page);
		await screen.findAllByText('Online');
		const pc = (id: string) => screen.getAllByRole('listitem').find((li) => li.dataset.computerId === id)!;
		await fireEvent.click(within(pc('w1')).getByRole('button', { name: /^Manage/ }));
		await fireEvent.click(within(pc('w1')).getByRole('menuitem', { name: /Remove from HOPS/ }));
		await waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		closeConfirmModal(true);
		await waitFor(() => expect(pc('w1').dataset.state).toBe('removed'));
		expect(within(pc('w1')).getByText('sudo /usr/local/bin/hops-helper uninstall')).toBeTruthy();
	});

	it('a failed remove says so and keeps the computer', async () => {
		api.removeHelperComputer.mockRejectedValue(new Error("HOPS couldn't remove it. See HOPS's log."));
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await removeIt('pgdev');
		expect((await within(row('pgdev')).findByText(/Couldn't remove "pgdev": HOPS couldn't remove it/)).getAttribute('role')).toBe('alert');
		expect(row('pgdev').dataset.state).toBe('online');
	});

	// Phase 3.8 a5: the scripts are asked live; each state is said its own way, and nothing old is shown as current.
	it('lists each computer\'s scripts live: "N scripts in <folder>, as of <time>", ignored files and why; can\'t reach: the words, no list', async () => {
		const at = iso(Date.now() - 60_000);
		api.getHelperActions.mockImplementation(async (id: string) =>
			id === 'b2'
				? { listing: null, at: null, problem: 'Couldn\'t reach "winbox" — it isn\'t connected to HOPS. Check it is switched on and the HOPS helper is running.' }
				: id === 'c3'
					? { listing: { folder: '/home/pi/HOPS actions', actions: [{ name: 'only', file: 'only.sh' }], ignored: [{ file: 'notes.txt', reason: 'not a script this system runs' }] }, at }
					: { listing: { folder: '/home/jo/HOPS actions', actions: [{ name: 'backup', file: 'backup.sh' }, { name: 'scrub', file: 'scrub.sh' }], ignored: [] }, at }
		);
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		const pg = within(row('pgdev'));
		await waitFor(() => expect(pg.getByRole('list', { name: 'Scripts on pgdev' })).toBeTruthy());
		expect(pg.getAllByRole('listitem').map((li) => li.textContent)).toEqual(['backup', 'scrub']);
		const scripts = (name: string) => row(name).querySelector('[data-testid="scripts"]')?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
		// The one date style of the page: "13 Nov 2026, 06:08", no seconds.
		expect(scripts('pgdev')).toContain(`2 scripts in /home/jo/HOPS actions, as of ${formatDate(at, 'dateTime')}`);
		await waitFor(() => expect(scripts('oldpi')).toContain(`1 script in /home/pi/HOPS actions, as of ${formatDate(at, 'dateTime')}`));
		expect(within(row('oldpi')).getByText(/not a script this system runs/)).toBeTruthy();
		// Can't reach: the server's words, and no list at all.
		await waitFor(() => expect(scripts('winbox')).toContain('Couldn\'t reach "winbox" — it isn\'t connected to HOPS. Check it is switched on and the HOPS helper is running.'));
		expect(within(row('winbox')).queryByRole('list', { name: 'Scripts on winbox' })).toBeNull();
		expect(scripts('winbox')).not.toContain('scripts in');
		// Nothing old passes as current: no "Last known", no "(from …)".
		expect(document.body.textContent).not.toContain('Last known');
		expect(document.body.textContent).not.toContain('(from ');
		// Asked once each, not on every refresh.
		expect(api.getHelperActions.mock.calls.filter(([id]) => id === 'a1')).toHaveLength(1);
	});

	// Review 3.8 S1: a computer that stays connected but missed the 10 s answer changes nothing on the list, so
	// the page has a Retry under the problem (like "Couldn't get a command"), and under a failed request.
	it('can\'t reach a computer\'s scripts: Retry asks again and shows the list', async () => {
		const problem = 'Couldn\'t reach "pgdev" — it didn\'t answer within 10 seconds. Check it is switched on and the HOPS helper is running.';
		api.getHelperActions.mockResolvedValue({ listing: null, at: null, problem });
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		const pg = within(row('pgdev'));
		await pg.findByText(problem);
		const calls = () => api.getHelperActions.mock.calls.filter(([id]) => id === 'a1').length;
		const before = calls();
		api.getHelperActions.mockResolvedValue({ listing: { folder: '/home/jo/HOPS actions', actions: [{ name: 'backup', file: 'backup.sh' }], ignored: [] }, at: iso(Date.now()) });
		await fireEvent.click(within(row('pgdev').querySelector<HTMLElement>('[data-testid="scripts"]')!).getByRole('button', { name: 'Retry' }));
		await waitFor(() => expect(pg.getByText('backup')).toBeTruthy());
		expect(calls()).toBe(before + 1);
		expect(pg.queryByText(problem)).toBeNull();
	});

	// A33-3: a list that came is asked for again only when the computer reconnects, so after putting a script in the
	// folder (what the page says to do) nothing but a reload showed it.
	it('a list that came has a Refresh, which asks that computer again and shows a script added since', async () => {
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		const pg = within(row('pgdev'));
		await pg.findByText(/^No scripts in/);
		const calls = (id: string) => api.getHelperActions.mock.calls.filter(([i]) => i === id).length;
		const others = calls('c3');
		let answer: (v: unknown) => void = () => {};
		api.getHelperActions.mockImplementationOnce(() => new Promise((r) => (answer = r)));
		const refresh = pg.getByRole('button', { name: 'Refresh the scripts on pgdev' }) as HTMLButtonElement;
		expect(refresh.textContent?.trim()).toBe('Refresh');
		await fireEvent.click(refresh);
		// Busy while it asks, the last answer still shown with its time.
		expect(refresh.disabled).toBe(true);
		expect(pg.getByText(/^No scripts in/)).toBeTruthy();
		answer({ listing: { folder: '/home/jo/HOPS actions', actions: [{ name: 'backup', file: 'backup.sh' }], ignored: [] }, at: iso(Date.now()) });
		expect(await pg.findByText('backup')).toBeTruthy();
		expect(calls('a1')).toBe(2);
		expect(calls('c3')).toBe(others);
		// Refreshed again when the computer can't be reached: that is said, never the old list.
		api.getHelperActions.mockRejectedValueOnce(new Error('HOPS is busy'));
		await fireEvent.click(pg.getByRole('button', { name: 'Refresh the scripts on pgdev' }));
		expect(await pg.findByText(/Couldn't get its scripts: HOPS is busy/)).toBeTruthy();
		expect(pg.queryByText('backup')).toBeNull();
	});

	it("a folder the helper can't read has a Refresh too", async () => {
		api.getHelperActions.mockResolvedValue({ listing: { folder: '/x', actions: [], ignored: [], folderError: "The HOPS helper can't read the HOPS actions folder /x." }, at: iso(Date.now()) });
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await within(row('pgdev')).findByText(/can't read the HOPS actions folder/);
		expect(within(row('pgdev')).getByRole('button', { name: 'Refresh the scripts on pgdev' })).toBeTruthy();
	});

	it('a failed script request has Retry too', async () => {
		api.getHelperActions.mockRejectedValue(new Error('HOPS is busy'));
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await within(row('pgdev')).findByText(/Couldn't get its scripts: HOPS is busy/);
		api.getHelperActions.mockResolvedValue({ listing: { folder: '/home/jo/HOPS actions', actions: [{ name: 'backup', file: 'backup.sh' }], ignored: [] }, at: iso(Date.now()) });
		await fireEvent.click(within(row('pgdev').querySelector<HTMLElement>('[data-testid="scripts"]')!).getByRole('button', { name: 'Retry' }));
		await waitFor(() => expect(within(row('pgdev')).getByText('backup')).toBeTruthy());
		expect(within(row('pgdev')).queryByText(/Couldn't get its scripts/)).toBeNull();
	});

	it('asked again when the computer connects or disconnects', async () => {
		vi.useFakeTimers({ shouldAdvanceTime: true });
		try {
			render(Page);
			await screen.findByText('Offline · last seen 3 hours ago');
			await waitFor(() => expect(api.getHelperActions.mock.calls.filter(([id]) => id === 'b2')).toHaveLength(1));
			await vi.advanceTimersByTimeAsync(5_000);
			expect(api.getHelperActions.mock.calls.filter(([id]) => id === 'b2')).toHaveLength(1);
			// winbox connects: asked again.
			api.getHelperComputers.mockResolvedValue([computer({}), computer({ id: 'b2', name: 'winbox', os: 'windows', online: true })]);
			await vi.advanceTimersByTimeAsync(5_000);
			await waitFor(() => expect(api.getHelperActions.mock.calls.filter(([id]) => id === 'b2')).toHaveLength(2));
			// pgdev disconnects: asked again.
			api.getHelperComputers.mockResolvedValue([computer({ online: false }), computer({ id: 'b2', name: 'winbox', os: 'windows', online: true })]);
			await vi.advanceTimersByTimeAsync(5_000);
			await waitFor(() => expect(api.getHelperActions.mock.calls.filter(([id]) => id === 'a1')).toHaveLength(2));
		} finally {
			vi.useRealTimers();
		}
	});

	it('the facts say when they were said ("as of its last hello"), and a shortened name or fact is said', async () => {
		const hello = iso(Date.now() - 2 * hour);
		api.getHelperComputers.mockResolvedValue([
			computer({ factsAt: hello }),
			computer({ id: 'b2', name: 'winbox', os: 'windows', factsAt: hello, nameShortened: true, factsShortened: { os: false, arch: false, version: true, account: true } })
		]);
		render(Page);
		const facts = await within(await screen.findByRole('listitem', { name: 'pgdev' })).findByText(/as of its last hello/);
		expect(facts.textContent?.replace(/\s+/g, ' ')).toContain(`as of its last hello, ${formatDate(hello, 'dateTime')}`);
		expect(row('pgdev').textContent).not.toMatch(/shortened/);
		expect(within(row('winbox')).getByText('The name it sent was too long or partly unreadable, so HOPS shortened it. To change it, type another name over it above, then click Save.')).toBeTruthy();
		expect(within(row('winbox')).getByText('What it said about its account and helper version was too long or partly unreadable, so HOPS shortened it to keep it. Its scripts aren\'t affected.')).toBeTruthy();
	});

	it('a failed script list is asked for again at the next refresh, the error shown meanwhile', async () => {
		vi.useFakeTimers({ shouldAdvanceTime: true });
		try {
			api.getHelperActions.mockRejectedValue(new Error('HOPS is busy'));
			render(Page);
			await screen.findByText('Offline · last seen 3 hours ago');
			await within(row('pgdev')).findByText(/Couldn't get its scripts: HOPS is busy/);
			api.getHelperActions.mockResolvedValue({ listing: { folder: '/home/jo/HOPS actions', actions: [{ name: 'backup', file: 'backup.sh' }], ignored: [] }, at: iso(Date.now()) });
			await vi.advanceTimersByTimeAsync(5_000);
			await waitFor(() => expect(within(row('pgdev')).getByText('backup')).toBeTruthy());
			expect(within(row('pgdev')).queryByText(/Couldn't get its scripts/)).toBeNull();
		} finally {
			vi.useRealTimers();
		}
	});

	it('HOPS has a new address with no address at all: says so, never a broken command', async () => {
		api.getHelperInstallInfo.mockRejectedValue(new Error('HOPS is busy'));
		// HOPS's info didn't load: no saved address, nothing prefilled.
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await manage('pgdev', 'HOPS has a new address');
		expect(await within(row('pgdev')).findByText(/Couldn't get a command: Enter the address computers use for HOPS first/)).toBeTruthy();
		expect(api.mintHelperCode).not.toHaveBeenCalled();
		expect(row('pgdev').querySelector('code[data-line="move"]')).toBeNull();
		expect(within(row('pgdev')).getByLabelText('Address computers use for HOPS')).toBeTruthy();
	});

	it('Manage: a focusout with no new focus (a mouse click in Safari or macOS Firefox) keeps the menu open, and the item still works', async () => {
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await fireEvent.click(within(row('pgdev')).getByRole('button', { name: /^Manage/ }));
		const menu = document.getElementById('manage-menu-a1')!;
		const first = menu.querySelector('button')!;
		await fireEvent.focusOut(first, { relatedTarget: null });
		expect(document.getElementById('manage-menu-a1')).not.toBeNull();
		await fireEvent.click(within(row('pgdev')).getByRole('menuitem', { name: /^Remove from HOPS/ }));
		await answer(false);
		// A click elsewhere on the page still closes an open menu.
		await fireEvent.click(within(row('pgdev')).getByRole('button', { name: /^Manage/ }));
		expect(document.getElementById('manage-menu-a1')).not.toBeNull();
		await fireEvent.click(document.body);
		expect(document.getElementById('manage-menu-a1')).toBeNull();
	});

	it('HOPS has a new address: once the address is saved there, the error goes and the command comes', async () => {
		api.getHelperInstallInfo.mockRejectedValue(new Error('HOPS is busy'));
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await manage('pgdev', 'HOPS has a new address');
		await within(row('pgdev')).findByText(/Enter the address computers use for HOPS first/);
		await fireEvent.input(within(row('pgdev')).getByLabelText('Address computers use for HOPS'), { target: { value: 'http://hops.example.lan:9090' } });
		await fireEvent.click(within(row('pgdev')).getByRole('button', { name: 'Save the address' }));
		await waitFor(() => expect(row('pgdev').querySelector('code[data-line="move"]')?.textContent).toContain('http://hops.example.lan:9090/api/helpers/install.sh?code=K7Q1-ABCD-EFGH-JKMN'));
		expect(within(row('pgdev')).queryByText(/Enter the address computers use for HOPS first/)).toBeNull();
	});

	it('a rename here is what the run window calls that computer', async () => {
		const { knownComputerName } = await import('#lib/helper/runs.ts');
		api.renameHelperComputer.mockResolvedValueOnce(computer({ name: 'database' }));
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		expect(knownComputerName('a1')).toBe('pgdev');
		await fireEvent.input(screen.getByLabelText('Name of pgdev'), { target: { value: 'database' } });
		await fireEvent.click(within(row('pgdev')).getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(knownComputerName('a1')).toBe('database'));
	});

	it('Manage: aria-controls only while open; tabbing out closes it; after Remove, focus goes to Dismiss', async () => {
		api.removeHelperComputer.mockResolvedValue(undefined);
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		const btn = within(row('pgdev')).getByRole('button', { name: /^Manage/ });
		expect(btn.hasAttribute('aria-controls')).toBe(false);
		await fireEvent.click(btn);
		expect(btn.getAttribute('aria-controls')).toBe('manage-menu-a1');
		const first = document.getElementById('manage-menu-a1')!.querySelector('button')!;
		await fireEvent.focusOut(first, { relatedTarget: screen.getByLabelText('Name of winbox') });
		expect(document.getElementById('manage-menu-a1')).toBeNull();
		await removeIt('pgdev');
		await waitFor(() => expect(row('pgdev').dataset.state).toBe('removed'));
		await waitFor(() => expect(document.activeElement).toBe(within(row('pgdev')).getByRole('button', { name: 'Dismiss' })));
	});

	it('its scripts can\'t be had (the request itself failed): said on its entry, with no list', async () => {
		api.getHelperActions.mockRejectedValue(new Error("'pgdev' didn't send its actions within 10 seconds."));
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		expect((await within(row('pgdev')).findByText(/Couldn't get its scripts: 'pgdev' didn't send/)).closest('[role="alert"]')).toBeTruthy();
	});

	it('an empty or unreadable folder says so (never an empty list read as fine)', async () => {
		const at = iso(Date.now() - 60_000);
		api.getHelperActions.mockImplementation(async (id: string) =>
			id === 'a1'
				? { listing: { folder: '/home/jo/HOPS actions', actions: [], ignored: [] }, at }
				: { listing: { folder: '/x', actions: [], ignored: [], folderError: "The HOPS helper can't read the HOPS actions folder /x. Check that the account the helper runs as can open it." }, at }
		);
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		const text = (name: string) => row(name).querySelector('[data-testid="scripts"]')?.textContent?.replace(/\s+/g, ' ') ?? '';
		await waitFor(() => expect(text('pgdev')).toContain(`No scripts in /home/jo/HOPS actions yet, as of ${formatDate(at, 'dateTime')}`));
		expect(within(row('winbox')).getByText("The HOPS helper can't read the HOPS actions folder /x. Check that the account the helper runs as can open it.")).toBeTruthy();
		expect(text('winbox')).not.toContain('No scripts');
	});
});

describe('/settings/helpers: a computer that never connected (Task 5.A8g)', () => {
	it('says so on that computer only, not on one that is just offline', async () => {
		api.getHelperComputers.mockResolvedValue([
			computer({ id: 'n1', name: 'winbox', os: 'windows', online: false, lastSeen: null, link: 0 }),
			computer({ id: 'n2', name: 'nas', online: false })
		]);
		render(Page);
		await waitFor(() => expect(row('winbox')).toBeTruthy());
		expect(within(row('winbox')).getByTestId('never-connected').textContent).toContain('its HOPS helper has never connected');
		expect(within(row('nas')).queryByTestId('never-connected')).toBeNull();
	});
});

describe('/settings/helpers: Add a computer', () => {
	it("this browser's system is chosen; where and which account first, then the command; one hour; Copy; switch system", async () => {
		vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Mozilla/5.0 (Windows NT 10.0; Win64; x64)');
		render(Page);
		await waitFor(() => expect(api.getHelperInstallInfo).toHaveBeenCalled());
		expect(screen.getByText(/You'll copy one command and run it on that computer/)).toBeTruthy();
		await startAdding();
		await waitFor(() => expect(lineOf('windows')).not.toBeNull());
		expect(api.setHelperAddress).not.toHaveBeenCalled(); // already saved
		expect(lineOf('windows')).toBe("& ([scriptblock]::Create((irm 'http://hops.example.lan:8080/api/helpers/install.ps1?code=K7Q1-ABCD-EFGH-JKMN')))");
		expect(lineOf('linux')).toBeNull();
		expect(screen.getByRole('button', { name: 'Windows' }).getAttribute('aria-pressed')).toBe('true');
		expect(screen.getByText(/Works once, for 1 hour \(about \d+ minutes left\)\./)).toBeTruthy();
		// Windows: run it as the account the scripts run as, an administrator.
		expect(screen.getByTestId('where').textContent?.trim()).toBe(
			whereToRun('windows')
		);
		expect(screen.getByText('Waiting for the computer to connect…')).toBeTruthy();

		await fireEvent.click(screen.getByRole('button', { name: 'Linux' }));
		expect(lineOf('windows')).toBeNull();
		expect(lineOf('linux')).toBe("if command -v curl >/dev/null; then curl -gsSL 'http://hops.example.lan:8080/api/helpers/install.sh?code=K7Q1-ABCD-EFGH-JKMN'; else wget -nv --content-on-error -O- 'http://hops.example.lan:8080/api/helpers/install.sh?code=K7Q1-ABCD-EFGH-JKMN'; fi | sh");
		expect(screen.getByTestId('where').textContent?.trim()).toBe('In a terminal on that computer, signed in as the account the scripts should run as, paste this command and press Enter (it asks for your password).');
		await fireEvent.click(screen.getByRole('button', { name: 'Copy' }));
		expect(copyText).toHaveBeenCalledWith(lineOf('linux'));

		// Cancel closes it.
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
		expect(lineOf('linux')).toBeNull();
		expect(screen.getByRole('button', { name: 'Add a computer' })).toBeTruthy();
	});

	it('a computer that connects after the command was made: Connected, with what to do next', async () => {
		vi.useFakeTimers({ shouldAdvanceTime: true });
		try {
			render(Page);
			await screen.findByText('Offline · last seen 3 hours ago');
			await startAdding();
			await waitFor(() => expect(lineOf('linux')).not.toBeNull());
			api.getHelperComputers.mockResolvedValue([
				computer({}),
				computer({ id: 'b2', name: 'winbox', os: 'windows', online: false, lastSeen: iso(Date.now() - 3 * hour) }),
				computer({ id: 'e5', name: 'newbox', account: 'sam' })
			]);
			api.getHelperActions.mockImplementation(async (id: string) =>
				({ listing: { folder: id === 'e5' ? '/home/sam/HOPS actions' : '/home/jo/HOPS actions', actions: [], ignored: [] }, at: iso(Date.now()) }));
			await vi.advanceTimersByTimeAsync(5_000);
			const ok = await screen.findByText('"newbox" is connected.');
			expect(ok.closest('p')?.textContent?.replace(/\s+/g, ' ').trim()).toBe('"newbox" is connected. Scripts run there as sam.');
			// The confirmation is on newbox's own entry in Your computers, highlighted, with Next and the buttons.
			const note = within(row('newbox')).getByTestId('just-connected');
			expect(note.contains(ok)).toBe(true);
			expect(row('newbox').classList.contains('just-connected')).toBe(true);
			expect(row('pgdev').classList.contains('just-connected')).toBe(false);
			expect(within(note).getByText(/Then add a remote script tile to a dashboard to run one\./).textContent).toContain('/home/sam/HOPS actions');
			expect(within(note).getByText(/Then add a remote script tile/).textContent).toContain('on "newbox".');
			expect(within(note).getByRole('button', { name: 'Add another computer' })).toBeTruthy();
			expect(within(note).getByRole('button', { name: 'Close' })).toBeTruthy();
			// Add a computer folds back to its button: no stepper, no used command.
			expect(screen.queryByText('Command used.')).toBeNull();
			expect(lineOf('linux')).toBeNull();
			expect(screen.getByRole('button', { name: 'Add a computer' })).toBeTruthy();
			// Add another computer gets a fresh command; Close closes.
			api.mintHelperCode.mockResolvedValueOnce({ code: 'ZZZZ-ZZZZ-ZZZZ-ZZZZ', expiresAt: iso(Date.now() + hour), mintedAt: iso(Date.now()) });
			await fireEvent.click(screen.getByRole('button', { name: 'Add another computer' }));
			await waitFor(() => expect(lineOf('linux')).toContain('code=ZZZZ-ZZZZ-ZZZZ-ZZZZ'));
			expect(screen.queryByText('"newbox" is connected.')).toBeNull();
			await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
			expect(lineOf('linux')).toBeNull();
		} finally {
			vi.useRealTimers();
		}
	});

	it('the list had failed when the command was made: a computer listed later is NOT taken as the new one', async () => {
		vi.useFakeTimers({ shouldAdvanceTime: true });
		try {
			api.getHelperComputers.mockRejectedValue(new Error('HOPS is busy'));
			render(Page);
			await screen.findByText(/Couldn't load the computers: HOPS is busy/);
			await startAdding();
			await waitFor(() => expect(lineOf('linux')).not.toBeNull());
			// The next look works: the computers already paired are the baseline, not "just connected".
			api.getHelperComputers.mockResolvedValue([computer({})]);
			await vi.advanceTimersByTimeAsync(5_000);
			await waitFor(() => expect(row('pgdev')).toBeTruthy());
			await vi.advanceTimersByTimeAsync(5_000);
			expect(screen.queryByText(/is connected\./)).toBeNull();
			expect(lineOf('linux')).not.toBeNull();
			expect(screen.getByText('Waiting for the computer to connect…')).toBeTruthy();
			// A computer that appears after that is the new one.
			api.getHelperComputers.mockResolvedValue([computer({}), computer({ id: 'e5', name: 'newbox' })]);
			await vi.advanceTimersByTimeAsync(5_000);
			expect(await screen.findByText('"newbox" is connected.')).toBeTruthy();
		} finally {
			vi.useRealTimers();
		}
	});

	// W6: once the computer has connected, its one-time command is used: the stepper stays done, and
	// the command is never offered again, whatever happens to the computer afterwards.
	it('connected, then the computer is removed in HOPS (elsewhere): still done, never waiting with the used command', async () => {
		vi.useFakeTimers({ shouldAdvanceTime: true });
		try {
			render(Page);
			await screen.findByText('Offline · last seen 3 hours ago');
			await startAdding();
			await waitFor(() => expect(lineOf('linux')).not.toBeNull());
			api.getHelperComputers.mockResolvedValue([computer({}), computer({ id: 'e5', name: 'newbox', createdAt: iso(Date.now()) })]);
			await vi.advanceTimersByTimeAsync(5_000);
			await screen.findByText('"newbox" is connected.');
			// Removed in another tab (or by an uninstall HOPS took): it drops out of the list.
			api.getHelperComputers.mockResolvedValue([computer({})]);
			await vi.advanceTimersByTimeAsync(5_000);
			await waitFor(() => expect(screen.queryByRole('listitem', { name: 'newbox' })).toBeNull());
			expect(screen.getByText('"newbox" was connected.')).toBeTruthy();
			expect(screen.queryByText('"newbox" is connected.')).toBeNull();
			expect(screen.getByText(/"newbox" has since been removed from HOPS\./)).toBeTruthy();
			expect(screen.getByText('Command used.')).toBeTruthy();
			expect(screen.queryByText('Waiting for the computer to connect…')).toBeNull();
			expect(lineOf('linux')).toBeNull();
			expect(screen.queryByText(/Works once, for 1 hour/)).toBeNull();
		} finally {
			vi.useRealTimers();
		}
	});

	// A33-1: a computer is on the list as soon as it has PAIRED, before its helper is even written there: "is connected"
	// is said only once the helper has been in touch.
	describe('paired, but its helper has not connected', () => {
		const added = (over: Partial<Computer> = {}) =>
			computer({ id: 'e5', name: 'newbox', online: false, lastSeen: null, link: 0, createdAt: iso(Date.now()), factsAt: iso(Date.now()), ...over });
		async function addNewbox(over: Partial<Computer> = {}) {
			render(Page);
			await screen.findByText('Offline · last seen 3 hours ago');
			await startAdding();
			await waitFor(() => expect(lineOf('linux')).not.toBeNull());
			api.getHelperComputers.mockResolvedValue([computer({}), added(over)]);
			await vi.advanceTimersByTimeAsync(5_000);
			await waitFor(() => expect(row('newbox')).toBeTruthy());
			return within(row('newbox')).getByTestId('just-connected');
		}
		const WAITING = '"newbox" was added. Waiting for its helper to connect…';
		beforeEach(() => vi.useFakeTimers({ shouldAdvanceTime: true }));
		afterEach(() => vi.useRealTimers());

		it('says it was added and is waited for, with what to do if it never connects; then, once it is online, that it is connected', async () => {
			const note = await addNewbox();
			expect(within(note).getByText(WAITING).closest('[role="status"]')).toBeTruthy();
			expect(screen.queryByText(/is connected\./)).toBeNull();
			expect(note.textContent).not.toContain('put your scripts in');
			expect(row('newbox').classList.contains('just-connected')).toBe(false);
			expect(within(note).getByText("This usually takes under a minute. If it doesn't connect, look at what the install said on that computer, and at its security software's notifications, which can stop an install. Then use Add a computer to get a new command and run it there.")).toBeTruthy();
			// The command is used: it isn't offered again.
			expect(lineOf('linux')).toBeNull();
			api.getHelperComputers.mockResolvedValue([computer({}), added({ online: true, lastSeen: iso(Date.now()), link: 1 })]);
			await vi.advanceTimersByTimeAsync(5_000);
			expect(await screen.findByText('"newbox" is connected.')).toBeTruthy();
			expect(screen.queryByText(WAITING)).toBeNull();
			expect(row('newbox').classList.contains('just-connected')).toBe(true);
		});

		it('still waited for after 2 minutes, beside the note that it has never connected, which then says what to do', async () => {
			const paired = iso(Date.now() - 3 * 60_000);
			const note = await addNewbox({ createdAt: paired, factsAt: paired });
			expect(within(note).getByText(WAITING)).toBeTruthy();
			expect(within(row('newbox')).getByTestId('never-connected')).toBeTruthy();
			expect(note.textContent).not.toContain('This usually takes under a minute');
			expect(screen.queryByText(/is connected\./)).toBeNull();
		});

		it('it said hello between 2 looks at the list and is offline now: it has connected', async () => {
			await addNewbox({ link: 1, lastSeen: iso(Date.now() + 1000), factsAt: iso(Date.now() + 1000) });
			expect(screen.getByText('"newbox" is connected.')).toBeTruthy();
		});

		it('a computer HOPS already had, paired again: the link HOPS just closed is not a new connection', async () => {
			const minted = Date.now();
			api.mintHelperCode.mockResolvedValue({ code: 'K7Q1-ABCD-EFGH-JKMN', expiresAt: iso(minted + hour), mintedAt: iso(minted) });
			render(Page);
			await screen.findByText('Offline · last seen 3 hours ago');
			await startAdding();
			await waitFor(() => expect(lineOf('linux')).not.toBeNull());
			api.getHelperComputers.mockResolvedValue([computer({ online: false, pairedAt: iso(minted + 2000), lastSeen: iso(minted + 2001) })]);
			await vi.advanceTimersByTimeAsync(5_000);
			expect(await screen.findByText('"pgdev" was added. Waiting for its helper to connect…')).toBeTruthy();
			expect(screen.queryByText(/is connected\./)).toBeNull();
		});

		it('taken out of HOPS again before it connected (the install failed there): says so, never that it was connected', async () => {
			await addNewbox();
			api.getHelperComputers.mockResolvedValue([computer({})]);
			await vi.advanceTimersByTimeAsync(5_000);
			expect(await screen.findByText(/^"newbox" was added, then removed from HOPS before its helper connected\./)).toHaveTextContent(
				`"newbox" was added, then removed from HOPS before its helper connected. If you didn't remove it, the install probably failed: look at what it said on that computer. Its command was used, so it no longer works: to add it again, choose Add another computer.`
			);
			expect(screen.queryByText(/(is|was) connected\./)).toBeNull();
			expect(screen.getByRole('button', { name: 'Add another computer' })).toBeTruthy();
			expect(lineOf('linux')).toBeNull();
		});
	});

	it('connected, then removed here and dismissed: still done', async () => {
		vi.useFakeTimers({ shouldAdvanceTime: true });
		try {
			api.removeHelperComputer.mockResolvedValue(undefined);
			render(Page);
			await screen.findByText('Offline · last seen 3 hours ago');
			await startAdding();
			await waitFor(() => expect(lineOf('linux')).not.toBeNull());
			const withNew = [computer({}), computer({ id: 'e5', name: 'newbox', createdAt: iso(Date.now()) })];
			api.getHelperComputers.mockResolvedValue(withNew);
			await vi.advanceTimersByTimeAsync(5_000);
			await screen.findByText('"newbox" is connected.');
			await removeIt('newbox');
			await waitFor(() => expect(row('newbox').dataset.state).toBe('removed'));
			api.getHelperComputers.mockResolvedValue([computer({})]);
			await fireEvent.click(within(row('newbox')).getByRole('button', { name: 'Dismiss' }));
			await vi.advanceTimersByTimeAsync(5_000);
			expect(screen.getByText('"newbox" was connected.')).toBeTruthy();
			expect(screen.queryByText('"newbox" is connected.')).toBeNull();
			expect(screen.getByText(/"newbox" has since been removed from HOPS\./)).toBeTruthy();
			expect(screen.queryByText('Waiting for the computer to connect…')).toBeNull();
			expect(lineOf('linux')).toBeNull();
		} finally {
			vi.useRealTimers();
		}
	});

	it('connected, then HOPS restarts (the list fails for a while): still done', async () => {
		vi.useFakeTimers({ shouldAdvanceTime: true });
		try {
			render(Page);
			await screen.findByText('Offline · last seen 3 hours ago');
			await startAdding();
			await waitFor(() => expect(lineOf('linux')).not.toBeNull());
			api.getHelperComputers.mockResolvedValue([computer({}), computer({ id: 'e5', name: 'newbox', createdAt: iso(Date.now()) })]);
			await vi.advanceTimersByTimeAsync(5_000);
			await screen.findByText('"newbox" is connected.');
			api.getHelperComputers.mockRejectedValue(new Error('HOPS is restarting'));
			await vi.advanceTimersByTimeAsync(5_000);
			await screen.findByText(/Couldn't load the computers: HOPS is restarting/);
			api.getHelperComputers.mockResolvedValue([computer({}), computer({ id: 'e5', name: 'newbox', online: false, createdAt: iso(Date.now()) })]);
			await vi.advanceTimersByTimeAsync(5_000);
			await waitFor(() => expect(screen.queryByText(/Couldn't load the computers/)).toBeNull());
			expect(screen.getByText('"newbox" is connected.')).toBeTruthy();
			expect(screen.queryByText('Waiting for the computer to connect…')).toBeNull();
			expect(lineOf('linux')).toBeNull();
		} finally {
			vi.useRealTimers();
		}
	});

	it('the list was failing when the command was made and the computer paired meanwhile: it is still the new one', async () => {
		vi.useFakeTimers({ shouldAdvanceTime: true });
		try {
			api.getHelperComputers.mockRejectedValue(new Error('HOPS is busy'));
			render(Page);
			await screen.findByText(/Couldn't load the computers: HOPS is busy/);
			await startAdding();
			await waitFor(() => expect(lineOf('linux')).not.toBeNull());
			// The first good list already has it: made after the command was (HOPS's own times), so it is new.
			api.getHelperComputers.mockResolvedValue([computer({}), computer({ id: 'e5', name: 'newbox', createdAt: iso(Date.now() + 1000), pairedAt: iso(Date.now() + 1000) })]);
			await vi.advanceTimersByTimeAsync(5_000);
			expect(await screen.findByText('"newbox" is connected.')).toBeTruthy();
			expect(lineOf('linux')).toBeNull();
		} finally {
			vi.useRealTimers();
		}
	});

	it('the line is run on a computer HOPS already lists (it pairs again, same entry): done, the used command gone', async () => {
		vi.useFakeTimers({ shouldAdvanceTime: true });
		try {
			const minted = Date.now();
			api.mintHelperCode.mockResolvedValue({ code: 'K7Q1-ABCD-EFGH-JKMN', expiresAt: iso(minted + hour), mintedAt: iso(minted) });
			render(Page);
			await screen.findByText('Offline · last seen 3 hours ago');
			await startAdding();
			await waitFor(() => expect(lineOf('linux')).not.toBeNull());
			await vi.advanceTimersByTimeAsync(5_000);
			expect(screen.getByText('Waiting for the computer to connect…')).toBeTruthy();
			// pgdev paired again with this code: no new computer, but HOPS says when it paired.
			api.getHelperComputers.mockResolvedValue([
				computer({ pairedAt: iso(minted + 2000) }),
				computer({ id: 'b2', name: 'winbox', os: 'windows', online: false, lastSeen: iso(Date.now() - 3 * hour) })
			]);
			await vi.advanceTimersByTimeAsync(5_000);
			expect(await screen.findByText('"pgdev" is connected.')).toBeTruthy();
			expect(within(row('pgdev')).getByTestId('just-connected')).toBeTruthy();
			expect(lineOf('linux')).toBeNull();
			expect(screen.queryByText(/Works once, for 1 hour/)).toBeNull();
			expect(screen.queryByText('Waiting for the computer to connect…')).toBeNull();
		} finally {
			vi.useRealTimers();
		}
	});

	it('a computer that paired before the command was made is not taken as the new one', async () => {
		vi.useFakeTimers({ shouldAdvanceTime: true });
		try {
			const minted = Date.now();
			api.mintHelperCode.mockResolvedValue({ code: 'K7Q1-ABCD-EFGH-JKMN', expiresAt: iso(minted + hour), mintedAt: iso(minted) });
			api.getHelperComputers.mockResolvedValue([computer({ pairedAt: iso(minted - 1000) })]);
			render(Page);
			await screen.findAllByText('Online');
			await startAdding();
			await waitFor(() => expect(lineOf('linux')).not.toBeNull());
			await vi.advanceTimersByTimeAsync(5_000);
			await vi.advanceTimersByTimeAsync(5_000);
			expect(screen.queryByText(/is connected\./)).toBeNull();
			expect(screen.getByText('Waiting for the computer to connect…')).toBeTruthy();
		} finally {
			vi.useRealTimers();
		}
	});

	it('the confirmation on the new computer: brought into view when it is off screen; Close folds it all away', async () => {
		vi.useFakeTimers({ shouldAdvanceTime: true });
		const scrolled: Element[] = [];
		const proto = Element.prototype as unknown as { scrollIntoView?: (o?: unknown) => void };
		const had = proto.scrollIntoView;
		proto.scrollIntoView = function (this: Element) {
			scrolled.push(this);
		};
		const rect = vi.spyOn(Element.prototype, 'getBoundingClientRect').mockImplementation(function (this: Element) {
			const off = (this as HTMLElement).dataset?.computerId === 'e5' ? 5000 : 0;
			return { top: off, bottom: off + 100, left: 0, right: 100, width: 100, height: 100, x: 0, y: off, toJSON: () => ({}) } as DOMRect;
		});
		try {
			render(Page);
			await screen.findByText('Offline · last seen 3 hours ago');
			await startAdding();
			await waitFor(() => expect(lineOf('linux')).not.toBeNull());
			api.getHelperComputers.mockResolvedValue([computer({}), computer({ id: 'e5', name: 'newbox' })]);
			await vi.advanceTimersByTimeAsync(5_000);
			await screen.findByText('"newbox" is connected.');
			await waitFor(() => expect(scrolled).toContain(row('newbox')));
			await fireEvent.click(within(row('newbox')).getByRole('button', { name: 'Close' }));
			expect(screen.queryByTestId('just-connected')).toBeNull();
			expect(row('newbox').classList.contains('just-connected')).toBe(false);
			expect(screen.getByRole('button', { name: 'Add a computer' })).toBeTruthy();
		} finally {
			rect.mockRestore();
			proto.scrollIntoView = had;
			vi.useRealTimers();
		}
	});

	it('Add another computer whose command fails: the failure shows, never the last computer "connected" again', async () => {
		vi.useFakeTimers({ shouldAdvanceTime: true });
		try {
			render(Page);
			await screen.findByText('Offline · last seen 3 hours ago');
			await startAdding();
			await waitFor(() => expect(lineOf('linux')).not.toBeNull());
			const withNew = [
				computer({}),
				computer({ id: 'b2', name: 'winbox', os: 'windows', online: false, lastSeen: iso(Date.now() - 3 * hour) }),
				computer({ id: 'e5', name: 'newbox' })
			];
			api.getHelperComputers.mockResolvedValue(withNew);
			await vi.advanceTimersByTimeAsync(5_000);
			await screen.findByText('"newbox" is connected.');
			api.mintHelperCode.mockRejectedValue(new Error("HOPS couldn't make a pairing code."));
			await fireEvent.click(screen.getByRole('button', { name: 'Add another computer' }));
			expect(await screen.findByText(/Couldn't get a command: HOPS couldn't make a pairing code/)).toBeTruthy();
			await vi.advanceTimersByTimeAsync(5_000);
			await vi.advanceTimersByTimeAsync(5_000);
			expect(screen.queryByText('"newbox" is connected.')).toBeNull();
			expect(screen.getByText(/Couldn't get a command: HOPS couldn't make a pairing code/)).toBeTruthy();
		} finally {
			vi.useRealTimers();
		}
	});

	it('no computers yet: one starting point, and nothing else', async () => {
		api.getHelperComputers.mockResolvedValue([]);
		render(Page);
		const empty = await screen.findByTestId('no-computers');
		expect(empty.textContent).toContain('No computers yet');
		expect(screen.getAllByRole('button', { name: 'Add a computer' })).toHaveLength(1);
		await fireEvent.click(within(empty).getByRole('button', { name: 'Add a computer' }));
		await waitFor(() => expect(lineOf('linux')).not.toBeNull());
		expect(screen.queryByTestId('no-computers')).toBeNull();
	});

	it('the folder option adds --folder, quoted for the shell', async () => {
		render(Page);
		await waitFor(() => expect(api.getHelperInstallInfo).toHaveBeenCalled());
		await startAdding();
		await waitFor(() => expect(lineOf('linux')).not.toBeNull());
		await openOptions();
		await fireEvent.input(screen.getByLabelText('Scripts folder on that computer (optional)'), { target: { value: "/home/jo/my scripts/it's" } });
		expect(lineOf('linux')).toBe(
			`if command -v curl >/dev/null; then curl -gsSL 'http://hops.example.lan:8080/api/helpers/install.sh?code=K7Q1-ABCD-EFGH-JKMN'; else wget -nv --content-on-error -O- 'http://hops.example.lan:8080/api/helpers/install.sh?code=K7Q1-ABCD-EFGH-JKMN'; fi | sh -s -- --folder '/home/jo/my scripts/it'\\''s'`
		);
		await fireEvent.click(screen.getByRole('button', { name: 'Windows' }));
		expect(lineOf('windows')).toBe(
			`& ([scriptblock]::Create((irm 'http://hops.example.lan:8080/api/helpers/install.ps1?code=K7Q1-ABCD-EFGH-JKMN'))) -Folder '/home/jo/my scripts/it''s'`
		);
	});

	it('Options say where computers reach HOPS, with Change', async () => {
		render(Page);
		await waitFor(() => expect(api.getHelperInstallInfo).toHaveBeenCalled());
		await startAdding();
		await waitFor(() => expect(lineOf('linux')).not.toBeNull());
		await openOptions();
		expect(screen.getByText(/Computers reach HOPS at/).textContent).toContain('http://hops.example.lan:8080');
		expect(screen.queryByLabelText('Address computers use for HOPS')).toBeNull();
		await fireEvent.click(screen.getByRole('button', { name: 'Change' }));
		expect(addressField().value).toBe('http://hops.example.lan:8080');
	});

	it("the address is prefilled with this browser's, saved before the first command, and re-renders the command", async () => {
		api.getHelperInstallInfo.mockResolvedValue(info({ helperAddress: '' }));
		render(Page);
		await waitFor(() => expect(api.getHelperInstallInfo).toHaveBeenCalled());
		await startAdding();
		await waitFor(() => expect(api.setHelperAddress).toHaveBeenCalledWith(location.origin));
		await waitFor(() => expect(lineOf('linux')).toBe(`if command -v curl >/dev/null; then curl -gsSL '${location.origin}/api/helpers/install.sh?code=K7Q1-ABCD-EFGH-JKMN'; else wget -nv --content-on-error -O- '${location.origin}/api/helpers/install.sh?code=K7Q1-ABCD-EFGH-JKMN'; fi | sh`));
		expect(api.setHelperAddress.mock.invocationCallOrder[0]).toBeLessThan(api.mintHelperCode.mock.invocationCallOrder[0]);

		// While typing, the command keeps the saved address (what HOPS's scripts use); saved, it changes.
		await changeAddress();
		const field = addressField();
		await fireEvent.input(field, { target: { value: 'http://10.0.0.5:8080/' } });
		expect(lineOf('linux')).toBe(`if command -v curl >/dev/null; then curl -gsSL '${location.origin}/api/helpers/install.sh?code=K7Q1-ABCD-EFGH-JKMN'; else wget -nv --content-on-error -O- '${location.origin}/api/helpers/install.sh?code=K7Q1-ABCD-EFGH-JKMN'; fi | sh`);
		expect(screen.getByText(/the commands use the saved one, .*, until you save this one/)).toBeTruthy();
		expect(get(pageUnsaved)).toBe(true);
		// Leaving the field saves nothing; Save does.
		await fireEvent.change(field);
		await fireEvent.blur(field);
		expect(api.setHelperAddress).not.toHaveBeenCalledWith('http://10.0.0.5:8080/');
		await fireEvent.click(screen.getAllByRole('button', { name: 'Save the address' })[0]);
		await waitFor(() => expect(api.setHelperAddress).toHaveBeenLastCalledWith('http://10.0.0.5:8080/'));
		await waitFor(() => expect(lineOf('linux')).toBe("if command -v curl >/dev/null; then curl -gsSL 'http://10.0.0.5:8080/api/helpers/install.sh?code=K7Q1-ABCD-EFGH-JKMN'; else wget -nv --content-on-error -O- 'http://10.0.0.5:8080/api/helpers/install.sh?code=K7Q1-ABCD-EFGH-JKMN'; fi | sh"));
		expect(screen.getByText(/Saved\./)).toBeTruthy();
		expect(get(pageUnsaved)).toBe(false);
	});

	it('Cancel on the address puts the saved one back and closes the field', async () => {
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await startAdding();
		await waitFor(() => expect(lineOf('linux')).not.toBeNull());
		await changeAddress();
		await fireEvent.input(addressField(), { target: { value: 'http://hops.example.lan:9090' } });
		expect(get(pageUnsaved)).toBe(true);
		await fireEvent.click(screen.getAllByRole('button', { name: 'Cancel' }).find((b) => b.closest('.name-actions'))!);
		expect(api.setHelperAddress).not.toHaveBeenCalled();
		expect(screen.queryByLabelText('Address computers use for HOPS')).toBeNull();
		expect(screen.getByText(/Computers reach HOPS at/).textContent).toContain('http://hops.example.lan:8080');
		expect(get(pageUnsaved)).toBe(false);
	});

	it('a command that saves a typed address first says so beside the command, never silently', async () => {
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await startAdding();
		await waitFor(() => expect(lineOf('linux')).not.toBeNull());
		expect(document.querySelector('[data-saved-first]')).toBeNull();
		await changeAddress();
		await fireEvent.input(addressField(), { target: { value: 'http://hops.example.lan:9090' } });
		expect(screen.getByText(/until you save this one or get a new command/)).toBeTruthy();
		api.setHelperAddress.mockResolvedValueOnce('http://hops.example.lan:9090');
		// Back to the stepper's start: Cancel, then Add a computer gets a new command.
		await fireEvent.click(screen.getAllByRole('button', { name: 'Cancel' }).find((b) => !b.closest('.name-actions'))!);
		await startAdding();
		expect(await screen.findByText('HOPS saved http://hops.example.lan:9090 as the address computers use for it, because the command needs one. To use another, change it below.')).toBeTruthy();
		expect(api.setHelperAddress).toHaveBeenCalledTimes(1);

		// HOPS has a new address on a computer says so too.
		await changeAddress();
		await fireEvent.input(addressField(), { target: { value: 'http://hops.example.lan:7070' } });
		api.setHelperAddress.mockResolvedValueOnce('http://hops.example.lan:7070');
		await manage('pgdev', 'HOPS has a new address');
		expect(await within(row('pgdev')).findByText('HOPS saved http://hops.example.lan:7070 as the address computers use for it, because the command needs one. To use another, change it below.')).toBeTruthy();
	});

	it('Escape on the address puts the saved one back, as on a name', async () => {
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await startAdding();
		await waitFor(() => expect(lineOf('linux')).not.toBeNull());
		await changeAddress();
		await fireEvent.input(addressField(), { target: { value: 'http://hops.example.lan:9090' } });
		await fireEvent.keyDown(addressField(), { key: 'Escape' });
		expect(screen.queryByLabelText('Address computers use for HOPS')).toBeNull();
		expect(get(pageUnsaved)).toBe(false);
	});

	it('two Saves of the address while one is on its way send one request', async () => {
		let finish: (v: string) => void = () => {};
		api.setHelperAddress.mockImplementationOnce(() => new Promise<string>((r) => (finish = r)));
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await startAdding();
		await waitFor(() => expect(lineOf('linux')).not.toBeNull());
		await changeAddress();
		await fireEvent.input(addressField(), { target: { value: 'http://hops.example.lan:9090' } });
		await fireEvent.keyDown(addressField(), { key: 'Enter' });
		await fireEvent.keyDown(addressField(), { key: 'Enter' });
		finish('http://hops.example.lan:9090');
		await waitFor(() => expect(screen.getByText(/Saved\./)).toBeTruthy());
		expect(api.setHelperAddress).toHaveBeenCalledTimes(1);
	});

	it('a second Save while a rename is on its way sends nothing more; a name typed meanwhile is kept', async () => {
		let finish: (c: Computer) => void = () => {};
		api.renameHelperComputer.mockImplementationOnce(() => new Promise<Computer>((r) => (finish = r)));
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		const field = screen.getByLabelText('Name of pgdev') as HTMLInputElement;
		await fireEvent.input(field, { target: { value: 'database' } });
		await fireEvent.submit(field.closest('form')!);
		await fireEvent.submit(field.closest('form')!);
		await fireEvent.input(field, { target: { value: 'database2' } });
		finish(computer({ name: 'database' }));
		await screen.findByLabelText('Name of database');
		expect(api.renameHelperComputer).toHaveBeenCalledTimes(1);
		expect((screen.getByLabelText('Name of database') as HTMLInputElement).value).toBe('database2');
		expect(within(row('database')).getByText('Not saved yet')).toBeTruthy();
	});

	it("the leave prompt's Save saves the address, then each renamed computer; a failure stays", async () => {
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await startAdding();
		await waitFor(() => expect(lineOf('linux')).not.toBeNull());
		await changeAddress();
		await fireEvent.input(addressField(), { target: { value: 'http://hops.example.lan:9090' } });
		await fireEvent.input(screen.getByLabelText('Name of pgdev'), { target: { value: 'database' } });
		await fireEvent.input(screen.getByLabelText('Name of winbox'), { target: { value: '' } });
		api.setHelperAddress.mockResolvedValueOnce('http://hops.example.lan:9090');
		api.renameHelperComputer.mockResolvedValueOnce(computer({ name: 'database' }));
		api.renameHelperComputer.mockRejectedValueOnce(new Error("A computer's name is 1 to 64 characters."));
		expect(leaveSave.fn).not.toBeNull();
		expect(await leaveSave.fn!()).toBe(false); // winbox refused: stay
		expect(api.setHelperAddress.mock.invocationCallOrder[0]).toBeLessThan(api.renameHelperComputer.mock.invocationCallOrder[0]);
		expect(api.renameHelperComputer).toHaveBeenCalledWith('a1', 'database');
		expect(await screen.findByText(/Couldn't rename it: A computer's name is 1 to 64 characters\./)).toBeTruthy();
		expect(get(pageUnsaved)).toBe(true);
		// Fixed and saved again: everything saved, so leaving goes on.
		await fireEvent.input(screen.getByLabelText('Name of winbox'), { target: { value: 'winbox2' } });
		api.renameHelperComputer.mockResolvedValueOnce(computer({ id: 'b2', name: 'winbox2', os: 'windows' }));
		expect(await leaveSave.fn!()).toBe(true);
	});

	it("the prefilled address (this browser's) is a suggestion: leaving the page doesn't ask about it", async () => {
		api.getHelperInstallInfo.mockResolvedValue(info({ helperAddress: '' }));
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await manage('winbox', 'Uninstall the helper from winbox');
		expect(within(row('winbox')).getByLabelText<HTMLInputElement>('Address computers use for HOPS').value).toBe(location.origin);
		expect(get(pageUnsaved)).toBe(false);
	});

	it('a new address says the computers still use the old one; HOPS has a new address gives each a command with a fresh code', async () => {
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await startAdding();
		await waitFor(() => expect(lineOf('linux')).not.toBeNull());
		await changeAddress();
		expect(screen.queryByText(/Computers already set up still use/)).toBeNull();
		await fireEvent.input(addressField(), { target: { value: 'http://hops.example.lan:9090' } });
		await fireEvent.click(screen.getAllByRole('button', { name: 'Save the address' })[0]);
		expect(
			await screen.findByText(/HOPS has a new address: "http:\/\/hops\.example\.lan:9090"\. Computers already set up still use "http:\/\/hops\.example\.lan:8080"\./)
		).toBeTruthy();
		expect(screen.getByText(/choose Manage › HOPS has a new address on each computer/)).toBeTruthy();
		// The update command now uses the new address (the helper refuses it, pointing to HOPS has a new address).
		await manage('pgdev', 'Update the helper');
		expect(within(row('pgdev')).getByText("if command -v curl >/dev/null; then curl -gsSL 'http://hops.example.lan:9090/api/helpers/install.sh?update=1999.abcd'; else wget -nv --content-on-error -O- 'http://hops.example.lan:9090/api/helpers/install.sh?update=1999.abcd'; fi | sh")).toBeTruthy();

		api.mintHelperCode.mockResolvedValueOnce({ code: 'MOVE-MOVE-MOVE-MOVE', expiresAt: iso(Date.now() + hour), mintedAt: iso(Date.now()) });
		await manage('winbox', 'HOPS has a new address');
		const move = await waitFor(() => {
			const el = row('winbox').querySelector('code[data-line="move"]');
			expect(el).not.toBeNull();
			return el!;
		});
		expect(move.textContent).toBe("& ([scriptblock]::Create((irm 'http://hops.example.lan:9090/api/helpers/install.ps1?code=MOVE-MOVE-MOVE-MOVE')))");
		expect(within(row('winbox')).getByText(/Works once, for 1 hour \(/)).toBeTruthy();
		expect(row('pgdev').querySelector('code[data-line="move"]')).toBeNull();
	});

	// A33-5: the banner goes once every computer it is about has paired again (each does with its new-address command).
	it('the "HOPS has a new address" banner stays until every computer was moved, then goes', async () => {
		vi.useFakeTimers({ shouldAdvanceTime: true });
		try {
			const winbox = (over: Partial<Computer> = {}) => computer({ id: 'b2', name: 'winbox', os: 'windows', ...over });
			// Its helper is uninstalled: there is nothing to move there.
			const gone = computer({ id: 'g7', name: 'oldnas', online: false, uninstalledAt: iso(Date.now() - hour) });
			api.getHelperComputers.mockResolvedValue([computer({}), winbox(), gone]);
			render(Page);
			await screen.findByRole('listitem', { name: 'pgdev' });
			await startAdding();
			await waitFor(() => expect(lineOf('linux')).not.toBeNull());
			await changeAddress();
			await fireEvent.input(addressField(), { target: { value: 'http://hops.example.lan:9090' } });
			await fireEvent.click(screen.getAllByRole('button', { name: 'Save the address' })[0]);
			const banner = () => screen.queryByText(/Computers already set up still use "http:\/\/hops\.example\.lan:8080"\./);
			await waitFor(() => expect(banner()).toBeTruthy());
			// One moved, one not: still said, naming the one left (R33-2).
			api.getHelperComputers.mockResolvedValue([computer({ pairedAt: iso(Date.now()) }), winbox(), gone]);
			await vi.advanceTimersByTimeAsync(5_000);
			await waitFor(() => expect(banner()).toBeNull());
			const left = screen.getByText(/HOPS has a new address: "http:\/\/hops\.example\.lan:9090"\. Still using "http:\/\/hops\.example\.lan:8080": "winbox"\./);
			expect(left.textContent).toMatch(/choose Manage › HOPS has a new address on that computer: it keeps the computer and its tiles\./);
			// Both moved, and one added since: gone.
			api.getHelperComputers.mockResolvedValue([computer({ pairedAt: iso(Date.now()) }), winbox({ pairedAt: iso(Date.now()) }), gone, computer({ id: 'n8', name: 'newbox' })]);
			await vi.advanceTimersByTimeAsync(5_000);
			await waitFor(() => expect(screen.queryByText(/HOPS has a new address: /)).toBeNull());
			// Another change later says it again, from the address they use now.
			await manage('winbox', 'HOPS has a new address');
			await fireEvent.input(addressField(), { target: { value: 'http://hops.example.lan:8080' } });
			await fireEvent.click(screen.getAllByRole('button', { name: 'Save the address' })[0]);
			expect(await screen.findByText(/HOPS has a new address: "http:\/\/hops\.example\.lan:8080"\. Computers already set up still use "http:\/\/hops\.example\.lan:9090"\./)).toBeTruthy();
		} finally {
			vi.useRealTimers();
		}
	});

	// Task 9.95, A1: after 2 changes in one visit, each computer is said to use the address it was last set up with.
	describe('the address changed twice in one visit, one computer moved in between', () => {
		const A = 'http://hops.example.lan:8080';
		const B = 'http://hops.example.lan:9090';
		const C = 'http://hops.example.lan:7070';
		const winbox = (over: Partial<Computer> = {}) => computer({ id: 'b2', name: 'winbox', os: 'windows', ...over });
		const banner = () => screen.queryByText(/HOPS has a new address: /)?.textContent?.replace(/\s+/g, ' ').trim() ?? null;
		async function saveAddress(a: string) {
			if (!screen.queryByLabelText('Address computers use for HOPS')) {
				if (!row('winbox').querySelector('code[data-line="move"]')) await manage('winbox', 'HOPS has a new address');
				await fireEvent.click(await within(row('winbox')).findByRole('button', { name: 'Change' }));
			}
			await fireEvent.input(addressField(), { target: { value: a } });
			await fireEvent.click(screen.getByRole('button', { name: 'Save the address' }));
			await waitFor(() => expect(api.setHelperAddress).toHaveBeenLastCalledWith(a));
			await waitFor(() => expect(row('winbox').querySelector('code[data-line="move"]')?.textContent).toContain(`${a}/`));
		}
		/** Both computers use A; HOPS moves to B, and pgdev is moved there. */
		async function movedOne() {
			api.getHelperComputers.mockResolvedValue([computer({}), winbox()]);
			render(Page);
			await screen.findByRole('listitem', { name: 'pgdev' });
			await saveAddress(B);
			await waitFor(() => expect(banner()).toContain(`Computers already set up still use "${A}".`));
			api.getHelperComputers.mockResolvedValue([computer({ pairedAt: iso(Date.now()) }), winbox()]);
			await vi.advanceTimersByTimeAsync(5_000);
			await waitFor(() => expect(banner()).toContain(`Still using "${A}": "winbox".`));
		}
		beforeEach(() => void vi.useFakeTimers({ shouldAdvanceTime: true }));
		afterEach(() => void vi.useRealTimers());

		it('to a third address: each old address is named with the computers that use it', async () => {
			await movedOne();
			await saveAddress(C);
			await waitFor(() => expect(banner()).toContain(`HOPS has a new address: "${C}". `));
			expect(banner()).toContain(`Still using "${B}": "pgdev". Still using "${A}": "winbox".`);
			expect(banner()).toContain('choose Manage › HOPS has a new address on each computer:');
			expect(banner()).not.toContain('Computers already set up');
		});

		it('back to the first address: the one moved in between is named, the other is right again', async () => {
			await movedOne();
			await saveAddress(A);
			await waitFor(() => expect(banner()).toContain(`HOPS has a new address: "${A}". Still using "${B}": "pgdev". If`));
			expect(banner()).toContain('choose Manage › HOPS has a new address on that computer:');
			// Moved back too: nothing left to say.
			api.getHelperComputers.mockResolvedValue([computer({ pairedAt: iso(Date.now()) }), winbox()]);
			await vi.advanceTimersByTimeAsync(5_000);
			await waitFor(() => expect(banner()).toBeNull());
		});

		it('there and back with no computer moved: nothing is said, and a third change names the address they use', async () => {
			api.getHelperComputers.mockResolvedValue([computer({}), winbox()]);
			render(Page);
			await screen.findByRole('listitem', { name: 'pgdev' });
			await saveAddress(B);
			await waitFor(() => expect(banner()).toContain(`Computers already set up still use "${A}".`));
			await saveAddress(A);
			await waitFor(() => expect(banner()).toBeNull());
			await saveAddress(C);
			await waitFor(() => expect(banner()).toContain(`HOPS has a new address: "${C}". Computers already set up still use "${A}".`));
		});
	});

	// A33-4: any button that saves the address drops the new-address commands (they name the old one); the open one is
	// made again whichever button it was, never left at "Getting a command…".
	it('HOPS has a new address, open while Add a computer saves another address: its command is made again', async () => {
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await manage('pgdev', 'HOPS has a new address');
		const move = () => row('pgdev').querySelector('code[data-line="move"]')?.textContent ?? '';
		await waitFor(() => expect(move()).toContain('http://hops.example.lan:8080/'));
		await fireEvent.click(within(row('pgdev')).getByRole('button', { name: 'Change' }));
		await fireEvent.input(within(row('pgdev')).getByLabelText('Address computers use for HOPS'), { target: { value: 'http://hops.example.lan:9090' } });
		api.mintHelperCode.mockResolvedValue({ code: 'NEW1-NEW1-NEW1-NEW1', expiresAt: iso(Date.now() + hour), mintedAt: iso(Date.now()) });
		await startAdding();
		await waitFor(() => expect(lineOf('linux')).toContain('http://hops.example.lan:9090/'));
		await waitFor(() => expect(move()).toContain('http://hops.example.lan:9090/api/helpers/install.sh?code=NEW1-NEW1-NEW1-NEW1'));
		expect(within(row('pgdev')).queryByText('Getting a command…')).toBeNull();
	});

	it('a refused address says why and gets no command', async () => {
		api.getHelperInstallInfo.mockResolvedValue(info({ helperAddress: '' }));
		api.setHelperAddress.mockRejectedValue(new Error('The HOPS address for helpers must be a full http:// or https:// address'));
		render(Page);
		await waitFor(() => expect(api.getHelperInstallInfo).toHaveBeenCalled());
		await startAdding();
		expect(await screen.findByText(/must be a full http:\/\/ or https:\/\/ address/)).toBeTruthy();
		expect(api.mintHelperCode).not.toHaveBeenCalled();
		expect(lineOf('linux')).toBeNull();
		// The field is there to fix it.
		expect(addressField()).toBeTruthy();
	});

	it('an expired command is struck through, its Copy off, with one Get a new command', async () => {
		api.mintHelperCode.mockResolvedValue({ code: 'OLD1-OLD1-OLD1-OLD1', expiresAt: iso(Date.now() - 1000), mintedAt: iso(Date.now()) });
		render(Page);
		await waitFor(() => expect(api.getHelperInstallInfo).toHaveBeenCalled());
		await startAdding();
		expect(await screen.findByText('This command has expired. Commands work once, for 1 hour.')).toBeTruthy();
		const cmd = document.querySelector('code[data-platform="linux"]')!.closest('.cmd') as HTMLElement;
		expect(cmd.classList.contains('expired')).toBe(true);
		expect((within(cmd).getByRole('button', { name: 'Copy' }) as HTMLButtonElement).disabled).toBe(true);
		expect(screen.queryByText(/Works once, for 1 hour \(/)).toBeNull();
		expect(screen.queryByText('Waiting for the computer to connect…')).toBeNull();
		api.mintHelperCode.mockResolvedValue({ code: 'NEW1-NEW1-NEW1-NEW1', expiresAt: iso(Date.now() + hour), mintedAt: iso(Date.now()) });
		await fireEvent.click(screen.getByRole('button', { name: 'Get a new command' }));
		await waitFor(() => expect(lineOf('linux')).toContain('code=NEW1-NEW1-NEW1-NEW1'));
	});

	it('a failed code is said', async () => {
		api.mintHelperCode.mockRejectedValue(new Error("HOPS couldn't make a pairing code. See HOPS's log."));
		render(Page);
		await waitFor(() => expect(api.getHelperInstallInfo).toHaveBeenCalled());
		await startAdding();
		expect(await screen.findByText(/Couldn't get a command: HOPS couldn't make a pairing code/)).toBeTruthy();
	});
});

describe('/settings/helpers: plain http and the uninstall note', () => {
	it('warns under the address and above the install line when the address is http', async () => {
		render(Page);
		await waitFor(() => expect(api.getHelperInstallInfo).toHaveBeenCalled());
		await startAdding();
		await waitFor(() => expect(lineOf('linux') ?? lineOf('windows')).not.toBeNull());
		await openOptions();
		const warnings = screen.getAllByText(/uses plain http/);
		expect(warnings).toHaveLength(2);
		for (const w of warnings) expect(w.getAttribute('role')).toBe('note');
		expect(warnings[0].textContent).toContain('Use an https address if you can.');
	});

	// A33-11: the address below the command ends with the same warning.
	it('HOPS has a new address over http: the warning once, not above the command as well', async () => {
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await manage('pgdev', 'HOPS has a new address');
		await waitFor(() => expect(row('pgdev').querySelector('code[data-line="move"]')).not.toBeNull());
		expect(within(row('pgdev')).getAllByText(/uses plain http/)).toHaveLength(1);
	});

	it('no http warning for an https address', async () => {
		api.getHelperInstallInfo.mockResolvedValue(info({ helperAddress: 'https://hops.example.lan' }));
		render(Page);
		await waitFor(() => expect(api.getHelperInstallInfo).toHaveBeenCalled());
		await startAdding();
		await waitFor(() => expect(lineOf('linux') ?? lineOf('windows')).not.toBeNull());
		expect(screen.queryByText(/uses plain http/)).toBeNull();
	});

	it("a Windows uninstall line over plain http gets a warning about the uninstall it fetches, not the install line's words; https and Linux get none", async () => {
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await manage('winbox', 'Uninstall the helper from winbox');
		const w = within(row('winbox')).getByText(/uses plain http/);
		expect(w.textContent).toContain('can change the uninstall the command fetches, and it runs as administrator as soon as you press Enter.');
		expect(w.textContent).not.toContain('install command installs');
		await manage('pgdev', 'Uninstall the helper from pgdev');
		expect(within(row('pgdev')).queryByText(/uses plain http/)).toBeNull();
	});

	it('no http warning on the Windows uninstall line for an https address', async () => {
		api.getHelperInstallInfo.mockResolvedValue(info({ helperAddress: 'https://hops.example.lan' }));
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await manage('winbox', 'Uninstall the helper from winbox');
		expect(within(row('winbox')).queryByText(/uses plain http/)).toBeNull();
	});

	it('the uninstall panel says to remove the computer here too', async () => {
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await manage('pgdev', 'Uninstall the helper from pgdev');
		expect(within(row('pgdev')).getByText('Then remove the computer here (Manage › Remove from HOPS): until you do, a copy of its old pairing still works.')).toBeTruthy();
	});
});

// Audit #11: Remove from HOPS lists the remote script tiles that use the computer (as deleting an icon in
// use lists its places), each with Locate; with none it says so; unread dashboards are never "none".
describe('/settings/helpers: Remove from HOPS lists the tiles that use the computer', () => {
	const ssh = (id: string, name: string, computer: string) => ({ kind: 'script', id, name, script: { computer, action: 'backup', showOutput: true, whenClicked: 'run', signedInOnly: true }, size: 'medium' });
	const dash = (id: string, name: string, children: unknown[]) => ({
		id, name, path: `/${id}`, position: 0, adminOnly: false, revision: 1, tabs: [{ id: `${id}-t`, name: 'Main', stopsStatusChecks: false, items: onTab(children) }]
	});
	afterEach(() => {
		config.set(null);
		configError.set(null);
	});

	// Owner ruling 1.8: no Remove anyway. The in-use question names the tiles, each with Locate, and only says what to do.
	it('two tiles use it: refused, both listed with their path and a Locate each, what to do, and no Remove anyway', async () => {
		config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [
			dash('d1', 'Home', [ssh('t1', 'Backup', 'a1'), ssh('t2', 'Other', 'b2'), { kind: 'folder', id: 'f', name: 'Admin', folder: { items: [ssh('t3', 'Reboot', 'a1')], open: false, showTitle: true, stopsStatusChecks: false } }])
		] } as unknown as Config);
		api.removeHelperComputer.mockResolvedValue(undefined);
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await manage('pgdev', 'Remove from HOPS');
		const dialog = await screen.findByRole('dialog', { name: 'Can\'t remove "pgdev" from HOPS yet' });
		expect(within(dialog).getByText('It is used by these 2 tiles:')).toBeTruthy();
		expect(dialog.textContent).toContain("To remove it, first choose another computer for each of these tiles (in edit mode: the tile's Edit… › Computer), or delete them.");
		expect(dialog.textContent).not.toContain('If you remove it');
		const items = within(dialog).getAllByRole('listitem');
		expect(items.map((li) => li.querySelector('.where')?.textContent)).toEqual(['Home › Main › Backup', 'Home › Main › Admin › Reboot']);
		expect(within(dialog).queryByRole('button', { name: /anyway/ })).toBeNull();
		expect(within(dialog).queryByRole('button', { name: /^Remove/ })).toBeNull();
		await fireEvent.click(within(items[1]).getByRole('button', { name: 'Locate' }));
		expect(showOnDashboard).toHaveBeenCalledWith(expect.objectContaining({ kind: 'tile', id: 't3', dashboardId: 'd1', tabId: 'd1-t', folderIds: ['f'] }));
		// Locate closes the question (Task 87 fix round 1); nothing was removed.
		await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Can\'t remove "pgdev" from HOPS yet' })).toBeNull());
		expect(api.removeHelperComputer).not.toHaveBeenCalled();
		expect(row('pgdev').dataset.state).toBe('online');
	});

	it('none use it: the plain question says so', async () => {
		config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash('d1', 'Home', [ssh('t2', 'Other', 'b2')])] } as unknown as Config);
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await manage('pgdev', 'Remove from HOPS');
		await waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		expect(get(confirmModalState).options?.message).toContain("No tile uses it. This can't be undone.");
		closeConfirmModal(false);
	});

	it('the dashboards could not be read: says it could not check, never "no tiles"', async () => {
		config.set(null);
		configError.set('the server could not be reached');
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await manage('pgdev', 'Remove from HOPS');
		await waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		const msg = get(confirmModalState).options?.message ?? '';
		expect(msg).not.toContain('No tile uses it');
		expect(msg).toContain("Where it is used couldn't be checked (the dashboards haven't loaded: the server could not be reached)");
		closeConfirmModal(false);
	});

	it('the server refuses and the dashboards, read again, have a tile on it: refused, "put to use since", with Locate and no Remove anyway', async () => {
		config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash('d1', 'Home', [])] } as unknown as Config);
		api.removeHelperComputer.mockRejectedValueOnce(new ComputerInUseError('Couldn\'t remove the computer "pgdev", nothing was changed.', 1, [{ dashboard: 'Home', place: 'the remote script tile "Backup" in the "Main" tab' }], 0));
		api.getConfig.mockResolvedValue({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash('d1', 'Home', [ssh('t1', 'Backup', 'a1')])] });
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await removeIt('pgdev');
		const dialog = await screen.findByRole('dialog', { name: 'Can\'t remove "pgdev" from HOPS yet' });
		expect(dialog.textContent).toContain('It has been put to use since this list was read.');
		const items = within(dialog).getAllByRole('listitem');
		expect(items.map((li) => li.querySelector('.where')?.textContent)).toEqual(['Home › Main › Backup']);
		expect(within(items[0]).getByRole('button', { name: 'Locate' })).toBeTruthy();
		expect(within(dialog).queryByRole('button', { name: /anyway/ })).toBeNull();
		expect(api.removeHelperComputer).toHaveBeenCalledTimes(1);
		expect(row('pgdev').dataset.state).not.toBe('removed');
	});

	it('one tile uses it: this tile, in both sentences (Task 5.B1b, S4)', async () => {
		config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash('d1', 'Home', [ssh('t1', 'Backup', 'a1')])] } as unknown as Config);
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await manage('pgdev', 'Remove from HOPS');
		const dialog = await screen.findByRole('dialog', { name: 'Can\'t remove "pgdev" from HOPS yet' });
		expect(within(dialog).getByText('It is used by this tile:')).toBeTruthy();
		expect(dialog.textContent).toContain("To remove it, first choose another computer for this tile (in edit mode: the tile's Edit… › Computer), or delete the tile.");
	});

	it('the server refuses and the dashboards don\'t show the tiles: the server\'s tiles are listed, with how many more, never a silent remove', async () => {
		config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash('d1', 'Home', [])] } as unknown as Config);
		api.getConfig.mockResolvedValue({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash('d1', 'Home', [])] });
		api.removeHelperComputer.mockRejectedValue(new ComputerInUseError('Couldn\'t remove the computer "pgdev", nothing was changed.', 12,
			[{ dashboard: 'Lab', place: 'the remote script tile "Back up" in the "Main" tab' }, { dashboard: 'Lab', place: 'the remote script tile "Scrub" in the folder "Admin" in the "Main" tab' }], 10));
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await removeIt('pgdev');
		const dialog = await screen.findByRole('dialog', { name: 'Can\'t remove "pgdev" from HOPS yet' });
		expect(within(dialog).getByText(/It is used by these 12 tiles:/)).toBeTruthy();
		expect(within(dialog).getAllByRole('listitem').map((li) => li.querySelector('.where')?.textContent)).toEqual([
			'the remote script tile "Back up" in the "Main" tab on the dashboard "Lab"',
			'the remote script tile "Scrub" in the folder "Admin" in the "Main" tab on the dashboard "Lab"'
		]);
		expect(dialog.textContent).toContain('…and 10 more tiles.');
		expect(within(dialog).queryByRole('button', { name: /anyway/ })).toBeNull();
		expect(row('pgdev').dataset.state).not.toBe('removed');
	});
});

it('the scripts folder says what to type, and is read out with its box (Task 9.65)', async () => {
	render(Page);
	await startAdding();
	await openOptions();
	const box = screen.getByLabelText('Scripts folder on that computer (optional)');
	const hint = screen.getByText('Type the whole path, such as /home/sam/scripts or C:\\Scripts.');
	expect(box.getAttribute('aria-describedby')).toBe(hint.id);
});
