import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';

// "This computer's helper" (/helper): every state the client can report reads
// differently, each failure shows both HOPS's fixed message and the helper's own
// reason, and nothing here needs sign-in or a HOPS API.
const h = vi.hoisted(() => ({
	findHelper: vi.fn(),
	connect: vi.fn(),
	disconnect: vi.fn(),
	listActions: vi.fn(),
	chooseFolder: vi.fn(),
	openFolder: vi.fn()
}));
vi.mock('$lib/helper/client', async () => ({
	...(await vi.importActual<object>('$lib/helper/client')),
	...h
}));
const api = vi.hoisted(() => ({ fetch: vi.fn() }));

import Page from './+page.svelte';
import { BROWSER_PROMPT_HINT, HELPER_ERROR_MESSAGES, HelperError, type FindResult, type Listing } from '$lib/helper/client';

const LINUX_UA = 'Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36';
const WIN_UA = 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36';
const realUA = navigator.userAgent;
function setUA(ua: string) {
	Object.defineProperty(navigator, 'userAgent', { configurable: true, get: () => ua });
}

const hello = { app: 'hops-helper' as const, version: '3.2.0', os: 'linux', arch: 'amd64', connected: false };
const connected: FindResult = {
	state: 'connected',
	port: 47821,
	hello: { ...hello, connected: true, account: 'sam' }
};
const listing: Listing = {
	folder: '/home/sam/HOPS actions',
	actions: [{ name: 'ok', file: 'ok.sh' }],
	ignored: [{ file: 'notes.txt', reason: 'not a script type HOPS runs' }]
};

function text() {
	return (document.body.textContent ?? '').replace(/\s+/g, ' ');
}

beforeEach(() => {
	for (const f of Object.values(h)) f.mockReset();
	h.listActions.mockResolvedValue(listing);
	setUA(LINUX_UA);
	api.fetch.mockReset();
	vi.stubGlobal('fetch', api.fetch);
});
afterEach(() => {
	setUA(realUA);
	vi.unstubAllGlobals();
});

describe('/helper: this computer\'s helper', () => {
	it('says what the helper is and who owns the scripts, with no Run or Try it button', async () => {
		h.findHelper.mockResolvedValue(connected);
		render(Page);
		expect(screen.getByRole('heading', { level: 1, name: "This computer's helper" })).toBeTruthy();
		await screen.findByRole('heading', { name: 'Connected' });
		expect(text()).toContain(
			'Whoever writes a script is responsible for its security, functionality, robustness and correctness. HOPS only runs scripts and shows what they print.'
		);
		expect(screen.queryByRole('button', { name: /run|try it/i })).toBeNull();
		// No HOPS API (sign-in or not): the page talks only to the helper client.
		expect(api.fetch).not.toHaveBeenCalled();
	});

	it('checking: says it is looking, and shows the browser-prompt hint once the browser may be asking', async () => {
		let prompt: (() => void) | undefined;
		h.findHelper.mockImplementation((o?: { onPrompt?: () => void }) => {
			prompt = o?.onPrompt;
			return new Promise(() => {});
		});
		render(Page);
		expect(await screen.findByRole('heading', { name: 'Looking for the HOPS helper…' })).toBeTruthy();
		expect(text()).not.toContain(BROWSER_PROMPT_HINT);
		prompt!();
		await waitFor(() => expect(text()).toContain(BROWSER_PROMPT_HINT));
	});

	describe('not found', () => {
		it('says so with the time-out detail, and offers this computer\'s download (Linux: the one-line command)', async () => {
			h.findHelper.mockResolvedValue({ state: 'not-found', detail: "Something on port 47822 didn't answer." });
			render(Page);
			await screen.findByRole('heading', { name: 'Not found on this computer' });
			expect(text()).toContain(HELPER_ERROR_MESSAGES['not-found']);
			expect(text()).toContain("Something on port 47822 didn't answer.");
			const v = __APP_VERSION__;
			const link = screen.getByRole('link', { name: `Download the HOPS helper ${v} for Linux (x86-64)` });
			expect(link.getAttribute('href')).toBe(
				`https://github.com/weaversgrainthorpe/HOPS/releases/download/v${v}/hops-helper-${v}-linux-amd64`
			);
			const cmd = `chmod +x ~/Downloads/hops-helper-${v}-linux-amd64 && ~/Downloads/hops-helper-${v}-linux-amd64`;
			expect(screen.getByTestId('linux-command').textContent).toBe(cmd);
			expect(text()).not.toContain('Run anyway');
		});

		it('Linux: all three processors, the likely one preselected as "probably", the uname hint; the line follows the choice', async () => {
			h.findHelper.mockResolvedValue({ state: 'not-found' });
			render(Page);
			const v = __APP_VERSION__;
			const group = await screen.findByRole('group', { name: "This computer's processor" });
			const radios = within(group).getAllByRole('radio') as HTMLInputElement[];
			expect(radios.map((r) => r.closest('label')!.textContent!.replace(/\s+/g, ' ').trim())).toEqual([
				'x86-64: most PCs and laptops (probably)',
				'Arm 64-bit: Raspberry Pi 4/5 on a 64-bit OS, Arm laptops',
				'Arm 32-bit: older Raspberry Pi OS'
			]);
			expect(radios[0].checked).toBe(true);
			expect(text()).toContain(
				'Not sure? Run uname -m: x86_64 → x86-64, aarch64 → Arm 64-bit, armv7l → Arm 32-bit (i686 is 32-bit x86, which has no HOPS helper).'
			);
			await fireEvent.click(radios[1]);
			expect(screen.getByRole('link', { name: `Download the HOPS helper ${v} for Linux (Arm 64-bit)` }).getAttribute('href')).toMatch(
				/-linux-arm64$/
			);
			expect(screen.getByTestId('linux-command').textContent).toBe(
				`chmod +x ~/Downloads/hops-helper-${v}-linux-arm64 && ~/Downloads/hops-helper-${v}-linux-arm64`
			);
		});

		it('Linux with Firefox naming aarch64: Arm 64-bit is the "probably" one', async () => {
			setUA('Mozilla/5.0 (X11; Linux aarch64; rv:128.0) Gecko/20100101 Firefox/128.0');
			h.findHelper.mockResolvedValue({ state: 'not-found' });
			render(Page);
			const group = await screen.findByRole('group', { name: "This computer's processor" });
			const checked = within(group).getAllByRole('radio').find((r) => (r as HTMLInputElement).checked)!;
			expect(checked.closest('label')!.textContent).toContain('Arm 64-bit');
			expect(checked.closest('label')!.textContent).toContain('(probably)');
		});

		it('32-bit x86 (Firefox says i686): says there is no HOPS helper for it, and preselects nothing', async () => {
			setUA('Mozilla/5.0 (X11; Linux i686; rv:128.0) Gecko/20100101 Firefox/128.0');
			h.findHelper.mockResolvedValue({ state: 'not-found' });
			render(Page);
			const group = await screen.findByRole('group', { name: "This computer's processor" });
			expect(text()).toContain("There's no HOPS helper for 32-bit x86 processors, and this computer probably has one.");
			expect(within(group).getAllByRole('radio').some((r) => (r as HTMLInputElement).checked)).toBe(false);
			expect(group.textContent).not.toContain('(probably)');
			expect(screen.queryByRole('link', { name: /^Download the HOPS helper/ })).toBeNull();
		});

		it('Copy on plain http (no navigator.clipboard) copies through the page, and says so; a refused copy says so too', async () => {
			h.findHelper.mockResolvedValue({ state: 'not-found' });
			Object.defineProperty(navigator, 'clipboard', { configurable: true, value: undefined });
			let copied = '';
			const exec = vi.fn(() => {
				copied = document.querySelector('textarea')?.value ?? '';
				return true;
			});
			Object.defineProperty(document, 'execCommand', { configurable: true, value: exec });
			render(Page);
			await fireEvent.click(await screen.findByRole('button', { name: 'Copy' }));
			expect(exec).toHaveBeenCalledWith('copy');
			expect(copied).toBe(screen.getByTestId('linux-command').textContent);
			expect(await screen.findByText('Copied.')).toBeTruthy();
			exec.mockReturnValue(false);
			await fireEvent.click(screen.getByRole('button', { name: 'Copy' }));
			expect(await screen.findByText("Couldn't copy it: select the line and copy it yourself.")).toBeTruthy();
			Object.defineProperty(document, 'execCommand', { configurable: true, value: undefined });
		});

		it('Copy uses the Clipboard API where there is one', async () => {
			h.findHelper.mockResolvedValue({ state: 'not-found' });
			const writeText = vi.fn(async () => {});
			Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
			render(Page);
			await fireEvent.click(await screen.findByRole('button', { name: 'Copy' }));
			expect(writeText).toHaveBeenCalledWith(screen.getByTestId('linux-command').textContent);
			expect(await screen.findByText('Copied.')).toBeTruthy();
			Object.defineProperty(navigator, 'clipboard', { configurable: true, value: undefined });
		});

		it('on Windows: the .exe and the SmartScreen "More info, then Run anyway" step', async () => {
			setUA(WIN_UA);
			h.findHelper.mockResolvedValue({ state: 'not-found' });
			render(Page);
			const v = __APP_VERSION__;
			const link = await screen.findByRole('link', { name: `Download the HOPS helper ${v} for Windows (x64)` });
			expect(link.getAttribute('href')).toMatch(new RegExp(`/hops-helper-${v.replace(/\./g, '\\.')}-windows-amd64\\.exe$`));
			expect(text()).toContain(
				"Windows may say “Windows protected your PC”, because the HOPS helper isn't signed yet: choose More info, then Run anyway."
			);
			const group = screen.getByRole('group', { name: "This computer's processor" });
			expect(within(group).getAllByRole('radio').map((r) => r.closest('label')!.textContent!.replace(/\s+/g, ' ').trim())).toEqual([
				'x64: most PCs and laptops (probably)',
				'Arm: Arm laptops, such as Snapdragon ones'
			]);
			expect(text()).toContain('Not sure? Open Settings › System › About: “System type” says x64-based or ARM-based.');
			expect(screen.queryByTestId('linux-command')).toBeNull();
		});

		it('on an https page the browser-prompt hint stays when the client says one may have been unanswered', async () => {
			h.findHelper.mockResolvedValue({ state: 'not-found', promptPossible: true });
			render(Page);
			await screen.findByRole('heading', { name: 'Not found on this computer' });
			expect(text()).toContain(BROWSER_PROMPT_HINT);
		});

		it('coming back to the page looks again while not found (installed meanwhile)', async () => {
			h.findHelper.mockResolvedValueOnce({ state: 'not-found' }).mockResolvedValueOnce({ state: 'found-not-connected', port: 47821, hello });
			render(Page);
			await screen.findByRole('heading', { name: 'Not found on this computer' });
			document.dispatchEvent(new Event('visibilitychange'));
			expect(await screen.findByRole('heading', { name: 'Found: HOPS helper 3.2.0' })).toBeTruthy();
			expect(h.findHelper).toHaveBeenCalledTimes(2);
		});

		it('Check again looks again', async () => {
			h.findHelper.mockResolvedValueOnce({ state: 'not-found' }).mockResolvedValueOnce({ state: 'found-not-connected', port: 47821, hello });
			render(Page);
			await fireEvent.click(await screen.findByRole('button', { name: 'Check again' }));
			expect(await screen.findByRole('heading', { name: 'Found: HOPS helper 3.2.0' })).toBeTruthy();
			expect(h.findHelper).toHaveBeenCalledTimes(2);
		});
	});

	it('blocked: the browser, its reason, and what works instead', async () => {
		h.findHelper.mockResolvedValue({ state: 'blocked', detail: 'Local network access is turned off for this HOPS address in your browser.' });
		render(Page);
		await screen.findByRole('heading', { name: 'Your browser is blocking HOPS' });
		expect(text()).toContain(HELPER_ERROR_MESSAGES.blocked);
		expect(text()).toContain('Local network access is turned off for this HOPS address in your browser.');
		expect(text()).toContain(
			"What works instead: in this browser's site settings for this HOPS address, allow local network access, then choose Check again. Or open HOPS in another browser on this computer: Chrome, Edge and Firefox can all reach the HOPS helper."
		);
		expect(screen.queryByRole('link', { name: /Download the HOPS helper/ })).toBeNull();
	});

	it('macOS: not yet, and no download', async () => {
		h.findHelper.mockResolvedValue({ state: 'unsupported-os' });
		render(Page);
		await screen.findByRole('heading', { name: 'Not available for macOS yet' });
		expect(text()).toContain("The HOPS helper isn't available for macOS yet.");
		expect(screen.queryByRole('link', { name: /Download the HOPS helper/ })).toBeNull();
	});

	it('a phone or iPad: not available on this device', async () => {
		h.findHelper.mockResolvedValue({ state: 'unsupported-device' });
		render(Page);
		await screen.findByRole('heading', { name: 'Not available on this device' });
		expect(text()).toContain(HELPER_ERROR_MESSAGES['unsupported-device']);
		expect(screen.queryByRole('link', { name: /Download the HOPS helper/ })).toBeNull();
	});

	it('wrong app: another program answers, with what answered', async () => {
		h.findHelper.mockResolvedValue({ state: 'wrong-app', detail: 'No HOPS helper found: port 47821 answered as a different program (HTTP 404).' });
		render(Page);
		await screen.findByRole('heading', { name: 'Another program is in the way' });
		expect(text()).toContain(HELPER_ERROR_MESSAGES['wrong-app']);
		expect(text()).toContain('port 47821 answered as a different program (HTTP 404)');
	});

	it('unverified helper: not trusted, with the detail', async () => {
		h.findHelper.mockResolvedValue({ state: 'unverified-helper', port: 47822, detail: 'The program on port 47822 answers like the HOPS helper but couldn\'t prove it.' });
		render(Page);
		await screen.findByRole('heading', { name: "Not trusted: it couldn't prove it's your HOPS helper" });
		expect(text()).toContain(HELPER_ERROR_MESSAGES['unverified-helper']);
		expect(text()).toContain("The program on port 47822 answers like the HOPS helper but couldn't prove it.");
		expect(screen.queryByRole('button', { name: 'Connect' })).toBeNull();
	});

	it('outdated helper: needs updating, with the download', async () => {
		h.findHelper.mockResolvedValue({ state: 'helper-outdated', port: 47821, detail: 'The HOPS helper on port 47821 (version 3.1.9) is too old for this HOPS.' });
		render(Page);
		await screen.findByRole('heading', { name: 'The HOPS helper needs updating' });
		expect(text()).toContain('This HOPS needs a newer HOPS helper. Download the latest one below and run it: it installs over this one.');
		expect(text()).toContain('(version 3.1.9) is too old');
		expect(screen.getByRole('link', { name: /Download the HOPS helper/ })).toBeTruthy();
	});

	it('outdated: coming back to the page looks again (updated meanwhile)', async () => {
		h.findHelper.mockResolvedValueOnce({ state: 'helper-outdated', port: 47821 }).mockResolvedValueOnce({ state: 'found-not-connected', port: 47821, hello });
		render(Page);
		await screen.findByRole('heading', { name: 'The HOPS helper needs updating' });
		document.dispatchEvent(new Event('visibilitychange'));
		expect(await screen.findByRole('heading', { name: 'Found: HOPS helper 3.2.0' })).toBeTruthy();
	});

	it('storage blocked (findHelper throws): says so, never "not connected"', async () => {
		h.findHelper.mockRejectedValue(new HelperError('storage-unavailable', 'SecurityError: The operation is insecure.'));
		render(Page);
		await screen.findByRole('heading', { name: "HOPS can't check for the HOPS helper" });
		expect(text()).toContain(HELPER_ERROR_MESSAGES['storage-unavailable']);
		expect(text()).toContain('SecurityError: The operation is insecure.');
		expect(screen.getByRole('button', { name: 'Check again' })).toBeTruthy();
	});

	describe('found, not connected', () => {
		it('Connect asks the helper, then shows the connection and its actions', async () => {
			h.findHelper.mockResolvedValueOnce({ state: 'found-not-connected', port: 47821, hello }).mockResolvedValueOnce(connected);
			let allow!: () => void;
			h.connect.mockImplementation(() => new Promise<void>((r) => (allow = r)));
			render(Page);
			await screen.findByRole('heading', { name: 'Found: HOPS helper 3.2.0' });
			expect(text()).toContain(HELPER_ERROR_MESSAGES['found-not-connected']);
			await fireEvent.click(screen.getByRole('button', { name: 'Connect' }));
			expect(await screen.findByText(/choose Allow in the HOPS helper's window on this computer/)).toBeTruthy();
			allow();
			await screen.findByRole('heading', { name: 'Connected' });
			expect(h.connect).toHaveBeenCalledTimes(1);
			expect(h.listActions).toHaveBeenCalledTimes(1);
		});

		it('shows the detail the client gives (e.g. the helper forgot this browser)', async () => {
			h.findHelper.mockResolvedValue({
				state: 'found-not-connected',
				port: 47821,
				hello,
				detail: "The HOPS helper doesn't know this browser any more (it may have been reinstalled), so connect again."
			});
			render(Page);
			expect(await screen.findByText(/doesn't know this browser any more/)).toBeTruthy();
		});

		for (const [code, reason] of [
			['denied', undefined],
			['busy', undefined],
			['could-not-ask', 'No answer came within 2 minutes.'],
			['storage-unavailable', 'QuotaExceededError'],
			['no-answer', 'The HOPS helper gave no answer in 180 s. If Allow was chosen meanwhile, connect again.']
		] as const) {
			it(`a ${code} answer to Connect shows its message${reason ? ' and the reason' : ''}`, async () => {
				h.findHelper.mockResolvedValue({ state: 'found-not-connected', port: 47821, hello });
				h.connect.mockRejectedValue(new HelperError(code, reason));
				render(Page);
				await fireEvent.click(await screen.findByRole('button', { name: 'Connect' }));
				const alert = await screen.findByRole('alert');
				expect(alert.textContent).toContain(HELPER_ERROR_MESSAGES[code]);
				if (reason) expect(alert.textContent).toContain(reason);
			});
		}
	});

	describe('connected', () => {
		it('shows the account, version, folder, actions and the ignored files with their reasons', async () => {
			h.findHelper.mockResolvedValue(connected);
			render(Page);
			await screen.findByRole('heading', { name: 'Connected' });
			const info = screen.getByTestId('helper-info');
			expect(within(info).getByText('sam')).toBeTruthy();
			expect(within(info).getByText('3.2.0')).toBeTruthy();
			expect(within(info).getByText('/home/sam/HOPS actions')).toBeTruthy();
			expect(text()).toContain('Scripts in this folder are yours: HOPS runs them and shows what they print, nothing more.');
			const actions = await screen.findByRole('list', { name: 'Actions' });
			expect(within(actions).getByText('ok')).toBeTruthy();
			expect(within(actions).getByText('ok.sh')).toBeTruthy();
			const ignored = screen.getByRole('list', { name: 'Ignored files' });
			expect(ignored.textContent).toContain('notes.txt');
			expect(ignored.textContent).toContain('not a script type HOPS runs');
			for (const name of ['Choose folder…', 'Open folder', 'Refresh the list', 'Disconnect']) {
				expect(screen.getByRole('button', { name })).toBeTruthy();
			}
		});

		it('a problem the helper reports (settings reset) is shown', async () => {
			h.findHelper.mockResolvedValue({ ...connected, detail: 'The HOPS helper says: its settings file was damaged and was reset.' });
			render(Page);
			expect(await screen.findByText('The HOPS helper says: its settings file was damaged and was reset.')).toBeTruthy();
		});

		it('a folder that is gone: the folderError, never an empty list read as fine', async () => {
			h.findHelper.mockResolvedValue(connected);
			h.listActions.mockResolvedValue({
				folder: '/home/sam/HOPS actions',
				actions: [],
				ignored: [],
				folderError: 'open /home/sam/HOPS actions: no such file or directory'
			});
			render(Page);
			const alert = await screen.findByRole('alert');
			expect(alert.textContent).toContain("The HOPS actions folder can't be read, so HOPS can't list its actions.");
			expect(alert.textContent).toContain('open /home/sam/HOPS actions: no such file or directory');
			expect(text()).not.toContain('No scripts in the HOPS actions folder yet');
		});

		it('an empty folder says so plainly', async () => {
			h.findHelper.mockResolvedValue(connected);
			h.listActions.mockResolvedValue({ folder: '/f', actions: [], ignored: [] });
			render(Page);
			expect(
				await screen.findByText('No scripts in the HOPS actions folder yet. Put a script in it, then choose Refresh the list.')
			).toBeTruthy();
		});

		it('a failed list shows the message and the reason', async () => {
			h.findHelper.mockResolvedValue(connected);
			h.listActions.mockRejectedValue(new HelperError('could-not-list', 'permission denied'));
			render(Page);
			const alert = await screen.findByRole('alert');
			expect(alert.textContent).toContain(HELPER_ERROR_MESSAGES['could-not-list']);
			expect(alert.textContent).toContain('permission denied');
		});

		it('Refresh the list asks the helper for the list only: findHelper is never polled while connected', async () => {
			h.findHelper.mockResolvedValue(connected);
			render(Page);
			await screen.findByRole('list', { name: 'Actions' });
			await fireEvent.click(screen.getByRole('button', { name: 'Refresh the list' }));
			await waitFor(() => expect(h.listActions).toHaveBeenCalledTimes(2));
			await fireEvent.click(screen.getByRole('button', { name: 'Open folder' }));
			document.dispatchEvent(new Event('visibilitychange'));
			window.dispatchEvent(new Event('focus'));
			await new Promise((r) => setTimeout(r, 20));
			expect(h.findHelper).toHaveBeenCalledTimes(1);
		});

		it('Choose folder… shows the new folder and lists it', async () => {
			h.findHelper.mockResolvedValue(connected);
			h.chooseFolder.mockResolvedValue({ folder: '/home/sam/scripts' });
			render(Page);
			await screen.findByRole('list', { name: 'Actions' });
			h.listActions.mockResolvedValue({ ...listing, folder: '/home/sam/scripts' });
			await fireEvent.click(screen.getByRole('button', { name: 'Choose folder…' }));
			await waitFor(() => expect(within(screen.getByTestId('helper-info')).getByText('/home/sam/scripts')).toBeTruthy());
			expect(h.listActions).toHaveBeenCalledTimes(2);
		});

		it('Choose folder… cancelled is a plain note, not an error', async () => {
			h.findHelper.mockResolvedValue(connected);
			h.chooseFolder.mockRejectedValue(new HelperError('cancelled'));
			render(Page);
			await screen.findByRole('list', { name: 'Actions' });
			await fireEvent.click(screen.getByRole('button', { name: 'Choose folder…' }));
			expect(await screen.findByText(HELPER_ERROR_MESSAGES.cancelled)).toBeTruthy();
			expect(screen.queryByRole('alert')).toBeNull();
		});

		it("Choose folder… refused as the helper's own folder: the message and the helper's reason", async () => {
			h.findHelper.mockResolvedValue(connected);
			h.chooseFolder.mockRejectedValue(new HelperError('own-folder', "That's the helper's own settings folder — choose another."));
			render(Page);
			await screen.findByRole('list', { name: 'Actions' });
			await fireEvent.click(screen.getByRole('button', { name: 'Choose folder…' }));
			const alert = await screen.findByRole('alert');
			expect(alert.textContent).toContain(HELPER_ERROR_MESSAGES['own-folder']);
			expect(alert.textContent).toContain("That's the helper's own settings folder — choose another.");
		});

		it('Open folder that fails says why', async () => {
			h.findHelper.mockResolvedValue(connected);
			h.openFolder.mockRejectedValue(new HelperError('could-not-open', 'no file manager found'));
			render(Page);
			await screen.findByRole('list', { name: 'Actions' });
			await fireEvent.click(screen.getByRole('button', { name: 'Open folder' }));
			const alert = await screen.findByRole('alert');
			expect(alert.textContent).toContain(HELPER_ERROR_MESSAGES['could-not-open']);
			expect(alert.textContent).toContain('no file manager found');
		});

		it('the helper forgot this browser: the error stays and the page looks once more', async () => {
			h.findHelper.mockResolvedValueOnce(connected).mockResolvedValueOnce({ state: 'found-not-connected', port: 47821, hello });
			render(Page);
			await screen.findByRole('list', { name: 'Actions' });
			h.listActions.mockRejectedValue(new HelperError('not-connected'));
			await fireEvent.click(screen.getByRole('button', { name: 'Refresh the list' }));
			await screen.findByRole('heading', { name: 'Found: HOPS helper 3.2.0' });
			expect(screen.getByRole('alert').textContent).toContain(HELPER_ERROR_MESSAGES['not-connected']);
			expect(h.findHelper).toHaveBeenCalledTimes(2);
		});

		it("Disconnect when the browser couldn't forget: never claims it forgot", async () => {
			h.findHelper.mockResolvedValueOnce(connected).mockResolvedValueOnce(connected);
			const e = new HelperError('storage-unavailable', 'SecurityError');
			e.connectionForgotten = false;
			h.disconnect.mockRejectedValue(e);
			render(Page);
			await screen.findByRole('heading', { name: 'Connected' });
			await fireEvent.click(screen.getByRole('button', { name: 'Disconnect' }));
			const alert = await screen.findByRole('alert');
			expect(alert.textContent).toContain(HELPER_ERROR_MESSAGES['storage-unavailable']);
			expect(alert.textContent).not.toContain('has forgotten its connection');
		});

		it('a helper that says connected but keeps refusing the list is asked again once, not over and over', async () => {
			h.findHelper.mockResolvedValue(connected);
			h.listActions.mockRejectedValue(new HelperError('not-connected'));
			render(Page);
			await waitFor(() => expect(h.listActions).toHaveBeenCalledTimes(2));
			await new Promise((r) => setTimeout(r, 30));
			expect(h.findHelper).toHaveBeenCalledTimes(2);
			expect(h.listActions).toHaveBeenCalledTimes(2);
			expect(text()).toContain(HELPER_ERROR_MESSAGES['not-connected']);
		});

		it('Disconnect: back to found, not connected', async () => {
			h.findHelper.mockResolvedValueOnce(connected).mockResolvedValueOnce({ state: 'found-not-connected', port: 47821, hello });
			h.disconnect.mockResolvedValue(undefined);
			render(Page);
			await screen.findByRole('heading', { name: 'Connected' });
			await fireEvent.click(screen.getByRole('button', { name: 'Disconnect' }));
			await screen.findByRole('heading', { name: 'Found: HOPS helper 3.2.0' });
			expect(h.disconnect).toHaveBeenCalledTimes(1);
			expect(screen.getByRole('button', { name: 'Connect' })).toBeTruthy();
		});

		it('Disconnect that could not tell the helper says so, with the reason', async () => {
			h.findHelper.mockResolvedValueOnce(connected).mockResolvedValueOnce({ state: 'not-found' });
			const e = new HelperError('not-found', 'The HOPS helper stopped answering (Failed to fetch).');
			e.connectionForgotten = true;
			h.disconnect.mockRejectedValue(e);
			render(Page);
			await screen.findByRole('heading', { name: 'Connected' });
			await fireEvent.click(screen.getByRole('button', { name: 'Disconnect' }));
			const alert = await screen.findByRole('alert');
			expect(alert.textContent).toContain('This browser has forgotten its connection, but the HOPS helper may still list this HOPS address.');
			expect(alert.textContent).toContain(HELPER_ERROR_MESSAGES['not-found']);
			expect(alert.textContent).toContain('The HOPS helper stopped answering (Failed to fetch).');
			await screen.findByRole('heading', { name: 'Not found on this computer' });
		});
	});
});
