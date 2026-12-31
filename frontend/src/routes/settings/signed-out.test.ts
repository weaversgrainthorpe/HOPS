import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { createRawSnippet, mount, unmount } from 'svelte';
import { render, screen, fireEvent, within } from '@testing-library/svelte';

// Signed out while Settings is open (Task 9.45): the page, with anything it was saying, is taken away, so the sign-in
// that comes in its place says that a change may not be saved. Not after Sign out, and not on a first visit. The real
// shell around the real list of dashboards; only HOPS's answers are made up.
const nav = vi.hoisted(() => ({ goto: vi.fn(async (_to?: string) => {}) }));
vi.mock('$app/navigation', () => ({ goto: nav.goto, beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
import { READ_FORMAT } from '#lib/generated/wire.ts';
import { setPage } from '../../test/mocks/app/page.svelte';
import { isAuthenticated, authChecked, initAuth, mustChangePassword } from '#lib/stores/auth.ts';
import { config } from '#lib/stores/config.ts';
import { resetEditSessionForTests } from '#lib/stores/editSession.ts';
import { toast } from '#lib/stores/toast.ts';
import type { Config } from '#lib/types/index.ts';
import DashboardList from '#lib/components/admin/DashboardList.svelte';
import Layout from './+layout.svelte';

const FIRST = 'Sign in to open Settings.';
const ENDED = 'You were signed out, so a change you were making may not be saved. Sign in, then check it.';

const list = createRawSnippet(() => ({
	render: () => '<div></div>',
	setup: (el) => {
		const page = mount(DashboardList, { target: el });
		return () => void unmount(page);
	}
}));
const dash = (id: string, name: string, position: number) => ({
	id, name, path: `/${id}`, position, revision: 1, adminOnly: false, icons: [], backgrounds: [],
	display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, tabs: []
});
const whole = { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash('a', 'Alpha', 0), dash('b', 'Beta', 1)] };

/** What HOPS answers, by the end of the address; anything else gets no answer. */
let answers: Record<string, () => Response>;
const json = (status: number, body: unknown) => () => new Response(JSON.stringify(body), { status });
const signedOut = json(401, { error: 'Unauthorized' });

beforeEach(() => {
	resetEditSessionForTests();
	setPage({ url: new URL('http://localhost/settings/dashboards'), params: {}, route: { id: '/settings/dashboards' } });
	answers = {};
	vi.stubGlobal('fetch', vi.fn((url: string) => {
		const at = Object.keys(answers).find((end) => String(url).endsWith(end));
		return at ? Promise.resolve(answers[at]()) : new Promise(() => {});
	}));
	config.set(whole as unknown as Config);
	mustChangePassword.set(false);
	authChecked.set(true);
	isAuthenticated.set(true);
	nav.goto.mockReset().mockResolvedValue(undefined);
	toast.clear();
});
afterEach(() => vi.unstubAllGlobals());

const open = () => render(Layout, { props: { children: list } });
const signIn = () => screen.findByRole('dialog', { name: 'Sign in' });

describe('the sign-in in Settings', () => {
	it('after the sign-in ended in the middle of a change: that the change may not be saved', async () => {
		answers['/dashboards/order'] = signedOut;
		open();
		await fireEvent.click(await screen.findByRole('button', { name: 'Move Alpha down' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		expect((await signIn()).textContent).toContain(ENDED);
		expect(screen.queryByText(/Your order is kept/)).toBeNull(); // gone with its page

		// Signed in again it is over: a later Sign out is only that.
		answers['/config'] = json(200, whole);
		answers['/auth/login'] = json(200, { success: true, mustChangePassword: false });
		await fireEvent.input(within(await signIn()).getByLabelText('Password'), { target: { value: 'pw' } });
		await fireEvent.click(within(await signIn()).getByRole('button', { name: 'Sign in' }));
		await screen.findByRole('button', { name: 'Move Alpha down' });
		nav.goto.mockRejectedValue(new Error('no'));
		answers['/auth/logout'] = json(200, { success: true });
		await fireEvent.click(screen.getByRole('button', { name: 'Sign out' }));
		expect((await signIn()).textContent).toContain(FIRST);
	});

	it('the same when the sign-in check finds that it has ended', async () => {
		answers['/auth/check'] = json(200, { authenticated: false });
		open();
		await screen.findByRole('button', { name: 'Move Alpha down' });
		await initAuth();
		expect((await signIn()).textContent).toContain(ENDED);
	});

	it('after Sign out, still here because Settings could not be left: only what it is for', async () => {
		nav.goto.mockRejectedValue(new Error('no'));
		answers['/auth/logout'] = signedOut; // it had ended already: signed out, as asked
		open();
		await fireEvent.click(await screen.findByRole('button', { name: 'Sign out' }));
		const box = await signIn();
		expect(box.textContent).toContain(FIRST);
		expect(box.textContent).not.toContain('may not be saved');
	});

	it('on a first visit, or after it ended somewhere else: only what it is for', async () => {
		answers['/auth/check'] = json(200, { authenticated: false });
		await initAuth(); // ended on a dashboard, before Settings was opened
		open();
		const box = await signIn();
		expect(box.textContent).toContain(FIRST);
		expect(box.textContent).not.toContain('may not be saved');
	});
});
