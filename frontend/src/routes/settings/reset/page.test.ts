import { describe, it, expect, vi, beforeEach } from 'vitest';
import { get } from 'svelte/store';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';

// /settings/reset: Factory reset lives on its own page, never next to everyday settings.
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('#lib/utils/api.ts', async () => ({
	...(await vi.importActual<object>('#lib/utils/api.ts')),
	resetConfig: vi.fn(async () => ({})),
	getConfig: vi.fn(() => new Promise(() => {}))
}));

import * as api from '#lib/utils/api.ts';
import { ANSWER_CUT_OFF, ANSWER_UNREADABLE, HopsUnreachableError, SIGNED_OUT_TEXT } from '#lib/utils/errors.ts';
import { toast } from '#lib/stores/toast.ts';
import { confirmModalState, closeConfirmModal } from '#lib/stores/confirmModal.ts';
import Page from './+page.svelte';

const flush = () => new Promise((r) => setTimeout(r, 0));

function watchToasts() {
	const seen: string[] = [];
	let before: Set<string> | null = null; // toasts left over from earlier tests don't count
	const unsub = toast.subscribe((l) => {
		before ??= new Set(l.map((t) => t.id));
		l.filter((t) => !before!.has(t.id)).forEach((t) => seen.push(`${t.type}:${t.message}`));
	});
	return { seen, unsub };
}

/** HOPS's own refusal, as fetchAPI throws it: its status, and its own error body. */
const refusal = (words: string) => api.withHopsAnswer(api.withHttpStatus(new Error(words), 500));

beforeEach(() => vi.clearAllMocks());

describe('/settings/reset', () => {
	it('has the Factory reset heading, what it does, and the one danger button', () => {
		render(Page);
		expect(screen.getByRole('heading', { name: 'Factory reset', level: 2 })).toBeTruthy();
		// The page says what the confirm question says, briefly (owner 2026-11-17): a safety backup, and where to restore it.
		const lede = document.querySelector('.lede') as HTMLElement;
		// It says what comes back (Sample 3.2 and Admin tools 3.2) and what stays.
		expect(lede.textContent).toBe("Delete every dashboard, tab, folder and tile and start again with HOPS's starting dashboards, Sample 3.2 and Admin tools 3.2. Your settings, icons, backgrounds, detectors and scans stay as they are. A safety backup is taken first; to get your dashboards back, restore it from Settings › Backups. You'll be asked to confirm before anything is deleted.");
		expect(screen.getByRole('link', { name: 'Settings › Backups' }).getAttribute('href')).toBe('/settings/backups');
		const buttons = screen.getAllByRole('button');
		expect(buttons).toHaveLength(1);
		expect(screen.getByRole('button', { name: 'Factory reset' })).toBe(buttons[0]);
	});

	it('is an emergency-stop button drawn with CSS/SVG only', () => {
		const { container } = render(Page);
		const btn = screen.getByRole('button', { name: 'Factory reset' });
		expect(btn.classList.contains('estop')).toBe(true);
		expect(btn.querySelector('.estop-housing')).toBeTruthy();
		expect(btn.querySelector('.estop-cap')).toBeTruthy();
		expect(container.querySelector('img')).toBeNull();
		// Keyboard: pressing shows it pressed in, releasing lets it back out.
		fireEvent.keyDown(btn, { key: 'Enter' });
		expect(btn.classList.contains('pressing')).toBe(true);
		fireEvent.keyUp(btn, { key: 'Enter' });
		expect(btn.classList.contains('pressing')).toBe(false);
	});

	it('the confirmation describes the v3 content, and Cancel resets nothing', async () => {
		render(Page);
		await fireEvent.click(screen.getByRole('button', { name: 'Factory reset' }));
		await vi.waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		const msg = get(confirmModalState).options?.message ?? '';
		expect(msg).toMatch(/Every dashboard, tab, folder and tile is deleted, and HOPS's starting dashboards, Sample 3.2 and Admin tools 3.2, take their place\. Your settings, icons, backgrounds, detectors and scans stay as they are\./);
		expect(msg).not.toMatch(/groups|entries/i);
		// A33-8: over a damaged database there is no safety backup to go back to, and the question says so before the click.
		expect(msg).toContain("restoring that safety backup from Settings › Backups. If HOPS's database is damaged, HOPS keeps a copy of it instead of a safety backup, and that copy can't be restored.");
		closeConfirmModal(false);
		await flush();
		expect(api.resetConfig).not.toHaveBeenCalled();
	});

	// F4: the button stayed as it was until HOPS answered, and could be pressed again.
	it('until HOPS answers the page says Resetting… and the button is off; then both are as before', async () => {
		let refuse!: (e: unknown) => void;
		(api.resetConfig as unknown as ReturnType<typeof vi.fn>).mockImplementationOnce(() => new Promise((_, no) => { refuse = no; }));
		render(Page);
		await fireEvent.click(screen.getByRole('button', { name: 'Factory reset' }));
		await vi.waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		expect(screen.getByRole('button', { name: 'Factory reset' })).toBeEnabled();
		closeConfirmModal(true);
		expect((await screen.findByRole('status')).textContent?.trim()).toBe('Resetting…');
		const busy = screen.getByRole('button', { name: 'Factory reset' });
		expect(busy).toBeDisabled();
		expect(busy.getAttribute('aria-busy')).toBe('true');
		refuse(refusal('database is locked'));
		await waitFor(() => expect(screen.getByRole('button', { name: 'Factory reset' })).toBeEnabled());
		expect(screen.queryByRole('status')).toBeNull();
		expect(api.resetConfig).toHaveBeenCalledTimes(1);
	});

	it.each([
		['refused', () => refusal('database is locked')],
		['no answer', () => new HopsUnreachableError()]
	])('left and opened again while HOPS is at it: still Resetting… and off, until it ends (%s)', async (_how, why) => {
		let refuse!: (e: unknown) => void;
		(api.resetConfig as unknown as ReturnType<typeof vi.fn>).mockImplementationOnce(() => new Promise((_, no) => { refuse = no; }));
		const first = render(Page);
		await fireEvent.click(screen.getByRole('button', { name: 'Factory reset' }));
		await vi.waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		closeConfirmModal(true);
		await screen.findByRole('status');
		first.unmount();
		render(Page);
		try {
			expect(screen.getByRole('status').textContent?.trim()).toBe('Resetting…');
			expect(screen.getByRole('button', { name: 'Factory reset' })).toBeDisabled();
		} finally {
			refuse(why());
		}
		await waitFor(() => expect(screen.getByRole('button', { name: 'Factory reset' })).toBeEnabled());
		expect(screen.queryByRole('status')).toBeNull();
	});

	it('refused by the server: the error says why', async () => {
		(api.resetConfig as unknown as ReturnType<typeof vi.fn>).mockRejectedValueOnce(refusal('database is locked'));
		const { seen, unsub } = watchToasts();
		render(Page);
		await fireEvent.click(screen.getByRole('button', { name: 'Factory reset' }));
		await vi.waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		closeConfirmModal(true);
		await waitFor(() => expect(seen.some((t) => t.startsWith('error:') && t.includes('database is locked'))).toBe(true));
		unsub();
		expect(seen.some((t) => t.startsWith('success:'))).toBe(false);
	});

	it('refused with no words from HOPS: one sentence, never a double full stop (Task 72 fix round 1, I-2)', async () => {
		(api.resetConfig as unknown as ReturnType<typeof vi.fn>).mockRejectedValueOnce(refusal(''));
		const { seen, unsub } = watchToasts();
		render(Page);
		await fireEvent.click(screen.getByRole('button', { name: 'Factory reset' }));
		await vi.waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		closeConfirmModal(true);
		await waitFor(() => expect(seen.some((t) => t.startsWith('error:'))).toBe(true));
		unsub();
		expect(seen.find((t) => t.startsWith('error:'))).toBe("error:Couldn't do the factory reset: HOPS didn't say why. Try again; if it keeps happening, please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue, with what Settings › Logs shows (until HOPS next restarts). Nothing was changed.");
	});

	// A33-2: HOPS may have done the reset when its answer never came: never "Nothing was changed", and the dashboards are
	// read again, as after a delete with no answer.
	it.each([
		['no answer (a dropped connection)', () => new HopsUnreachableError(), 'No clear answer came back from HOPS.'],
		['an answer cut off on its way', () => new Error(ANSWER_CUT_OFF), 'No clear answer came back from HOPS.'],
		['an answer this page cannot read', () => new Error(ANSWER_UNREADABLE), 'No clear answer came back from HOPS.'],
		["a proxy's error", () => api.withHttpStatus(new HopsUnreachableError(), 504), 'An error came from between this browser and HOPS, not from HOPS itself.']
	])("%s: it says HOPS couldn't tell whether the reset was done, and reads the dashboards again", async (_why, thrown, lead) => {
		(api.resetConfig as unknown as ReturnType<typeof vi.fn>).mockRejectedValueOnce(thrown());
		const { seen, unsub } = watchToasts();
		render(Page);
		await fireEvent.click(screen.getByRole('button', { name: 'Factory reset' }));
		await vi.waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		closeConfirmModal(true);
		await waitFor(() => expect(seen.length).toBeGreaterThan(0));
		await flush();
		unsub();
		expect(seen).toEqual([
			`error:${lead} HOPS couldn't tell whether the factory reset was done. To find out, wait a minute, reload the page and open Settings › Dashboards: if only Sample 3.2 and Admin tools 3.2 are there, it was done, and what you had before is listed on Settings › Backups.`
		]);
		expect(api.getConfig).toHaveBeenCalledTimes(1);
	});

	// A33-9: the sign-in ended (the password was changed elsewhere): said in words, never as a code.
	it('signed out since the page opened: says so and that nothing was reset, once', async () => {
		(api.resetConfig as unknown as ReturnType<typeof vi.fn>).mockRejectedValueOnce(api.withHttpStatus(new Error(SIGNED_OUT_TEXT), 401));
		const { seen, unsub } = watchToasts();
		render(Page);
		await fireEvent.click(screen.getByRole('button', { name: 'Factory reset' }));
		await vi.waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		closeConfirmModal(true);
		await waitFor(() => expect(seen.length).toBeGreaterThan(0));
		await flush();
		unsub();
		expect(seen).toEqual(['error:You were signed out, so nothing was reset. Sign in, then click Factory reset again.']);
		expect(api.getConfig).not.toHaveBeenCalled();
	});

	it('done: the toast names the dashboards it now has, Sample 3.2 and Admin tools 3.2 (owner, 2026-12-09)', async () => {
		(api.getConfig as unknown as ReturnType<typeof vi.fn>).mockResolvedValueOnce({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [] });
		const { seen, unsub } = watchToasts();
		render(Page);
		await fireEvent.click(screen.getByRole('button', { name: 'Factory reset' }));
		await vi.waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		closeConfirmModal(true);
		await waitFor(() => expect(seen.some((t) => t.startsWith('success:'))).toBe(true));
		unsub();
		expect(seen.find((t) => t.startsWith('success:'))).toBe('success:Reset the dashboards to Sample 3.2 and Admin tools 3.2');
	});

	it('done but the reload failed: says exactly that, not "reset failed"', async () => {
		(api.getConfig as unknown as ReturnType<typeof vi.fn>).mockRejectedValueOnce(new Error('server unreachable'));
		const { seen, unsub } = watchToasts();
		render(Page);
		await fireEvent.click(screen.getByRole('button', { name: 'Factory reset' }));
		await vi.waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		closeConfirmModal(true);
		await waitFor(() => expect(api.resetConfig).toHaveBeenCalled());
		await waitFor(() => expect(seen.some((t) => t.startsWith('error:') && t.includes('server unreachable'))).toBe(true));
		unsub();
		const err = seen.find((t) => t.startsWith('error:') && t.includes('server unreachable'))!;
		expect(err).toMatch(/reset was done/i);
		expect(err).not.toMatch(/reset failed/i);
		expect(seen.some((t) => t.startsWith('success:'))).toBe(false);
	});

	it('done over a damaged database: the sign-out warning is said first, before the reload, never a plain success (Task 169 re-review R2)', async () => {
		const words = 'Factory reset done. Everyone was signed out and HOPS made new secret keys, because the old database was damaged (a copy of it is listed in Settings › Backups). Sign in again.';
		(api.resetConfig as unknown as ReturnType<typeof vi.fn>).mockResolvedValueOnce({ warning: words });
		(api.getConfig as unknown as ReturnType<typeof vi.fn>).mockResolvedValueOnce({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [] });
		const { seen, unsub } = watchToasts();
		render(Page);
		await fireEvent.click(screen.getByRole('button', { name: 'Factory reset' }));
		await vi.waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		closeConfirmModal(true);
		await waitFor(() => expect(seen).toContain(`warning:${words}`));
		unsub();
		expect(seen[0]).toBe(`warning:${words}`);
		expect(seen.some((t) => t.startsWith('success:'))).toBe(false);
	});

	it('refused, with the reason and nothing sent, while a dashboard has an open edit session or a parked draft (audit #4)', async () => {
		const { config } = await import('#lib/stores/config.ts');
		const { begin, apply, park, setOtherTabsEditing, resetEditSessionForTests } = await import('#lib/stores/editSession.ts');
		config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ id: 'd1', name: 'Home', path: '/home', position: 0, adminOnly: false, revision: 2, tabs: [{ id: 't1', name: 'Main', stopsStatusChecks: false, items: [] }] }] } as never);
		const t = watchToasts();
		try {
			setOtherTabsEditing(() => new Set(['d1']));
			render(Page);
			await fireEvent.click(screen.getByRole('button', { name: 'Factory reset' }));
			await flush();
			expect(get(confirmModalState).isOpen).toBe(false);
			setOtherTabsEditing(null);
			begin('d1');
			apply('Change', (d) => ({ ...d, name: 'Unsaved' }));
			expect(park()).toBe(true);
			await fireEvent.click(screen.getByRole('button', { name: 'Factory reset' }));
			await flush();
			expect(api.resetConfig).not.toHaveBeenCalled();
			const why = 'error:Not reset: "Home" is being edited in another tab or window of this browser. Save or discard any changes there and leave edit mode there (click the pencil in the top bar), then reset.';
			const kept = 'error:Not reset: you still have unsaved changes to "Home", kept from before you were signed out. Open "Home" and click the pencil in the top bar to save them, or click Discard at the top of this page (close any open dialog first), then reset.';
			expect([...new Set(t.seen)]).toEqual([why, kept]);
			expect(get(confirmModalState).isOpen).toBe(false);
		} finally {
			t.unsub();
			setOtherTabsEditing(null);
			resetEditSessionForTests();
			config.set(null);
		}
	});
});
