import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';

const getBackendVersion = vi.fn();
vi.mock('#lib/utils/api.ts', async () => ({
	HttpStatusError: (await vi.importActual<typeof import('#lib/utils/api.ts')>('#lib/utils/api.ts')).HttpStatusError,
	ProbeTimeoutError: (await vi.importActual<typeof import('#lib/utils/api.ts')>('#lib/utils/api.ts')).ProbeTimeoutError,
	BACKEND_PROBE_TIMEOUT_MS: (await vi.importActual<typeof import('#lib/utils/api.ts')>('#lib/utils/api.ts')).BACKEND_PROBE_TIMEOUT_MS,
	getBackendVersion: (...a: unknown[]) => getBackendVersion(...a),
	// auth.ts (who is told why) registers its session handler with api.ts.
	setSessionExpiredHandler: vi.fn()
}));

import BackendStatus from './BackendStatus.svelte';
import { backendStatus } from '#lib/stores/backendStatus.ts';
import { isOffline } from '#lib/stores/network.ts';
import { isAuthenticated } from '#lib/stores/auth.ts';
import { ProbeTimeoutError } from '#lib/utils/api.ts';

async function settle() {
	await new Promise((r) => setTimeout(r, 0));
}

describe('BackendStatus header dot', () => {
	beforeEach(() => {
		isAuthenticated.set(true); // the admin, who is told why (a visitor: visitorToldNoReason.test.ts)
		backendStatus.reset();
		getBackendVersion.mockReset();
	});

	it('looks again as soon as the offline banner changes, so the tick never stays green under it', async () => {
		isOffline.set(false);
		getBackendVersion.mockResolvedValue({ version: '3.0.0' });
		render(BackendStatus);
		await settle();
		expect(screen.getByRole('button', { name: 'Connected to HOPS' })).toBeInTheDocument();
		getBackendVersion.mockRejectedValue(new TypeError('Failed to fetch'));
		isOffline.set(true);
		await settle();
		expect(screen.getByRole('button', { name: "Can't reach HOPS" })).toBeInTheDocument();
		isOffline.set(false);
		getBackendVersion.mockResolvedValue({ version: '3.0.0' });
		await settle();
	});

	it('is a green dot with version and round-trip time in an accessible tooltip when online', async () => {
		getBackendVersion.mockResolvedValue({ version: '3.0.0' });
		render(BackendStatus);
		await settle();
		const dot = screen.getByRole('button', { name: 'Connected to HOPS' });
		expect(dot.getAttribute('data-status')).toBe('online');
		expect(screen.queryByText(/Backend: Online/)).toBeNull();
		await fireEvent.focus(dot);
		const tip = screen.getByRole('tooltip');
		expect(tip.textContent).toMatch(/v3\.0\.0/);
		expect(tip.textContent).toMatch(/\d+ ?ms/);
		expect(dot.getAttribute('aria-describedby')).toBe(tip.id);
		// Its hover name is this tooltip (it starts with the name), marked as such; never a title too (rulebook 33).
		expect(tip.textContent).toContain('Connected to HOPS');
		expect(dot.hasAttribute('data-hover-popup')).toBe(true);
		expect(dot.hasAttribute('title')).toBe(false);
	});

	it('is red and says so when offline, with a Retry in the tooltip', async () => {
		getBackendVersion.mockRejectedValue(new TypeError('Failed to fetch')); // unreachable
		render(BackendStatus);
		await settle();
		const dot = screen.getByRole('button', { name: "Can't reach HOPS" });
		expect(dot.getAttribute('data-status')).toBe('offline');
		await fireEvent.click(dot);
		expect(screen.getByRole('tooltip').textContent).toContain("Can't reach the HOPS server. Check that it's running, then click Retry.");
		getBackendVersion.mockResolvedValue({ version: '3.0.0' });
		await fireEvent.click(screen.getByRole('button', { name: /retry/i }));
		await settle();
		expect(screen.getByRole('button', { name: 'Connected to HOPS' })).toBeTruthy();
	});

	it('reached but answering with an error is degraded (amber "!"), not offline', async () => {
		getBackendVersion.mockRejectedValue(new Error('Server error (500)'));
		render(BackendStatus);
		await settle();
		const dot = screen.getByRole('button', { name: 'HOPS is having problems' });
		expect(dot.getAttribute('data-status')).toBe('error');
		expect(dot.querySelector('svg[data-glyph="degraded"]')).toBeTruthy();
		await fireEvent.click(dot);
		// The one button here is Retry, so the words send nobody to reload the page (A28-13).
		expect(screen.getByRole('tooltip').textContent).toContain('HOPS answered with an error. Click Retry in a minute; if it keeps happening,');
		expect(screen.getByRole('button', { name: /retry/i })).toBeTruthy();
	});

	it("Task 162 M2: running but unable to read its database: the amber dot says so", async () => {
		getBackendVersion.mockResolvedValue({ version: '3.2.0', database: { connected: false } });
		render(BackendStatus);
		await settle();
		await backendStatus.check(); // the second failed read in a row
		await settle();
		const dot = screen.getByRole('button', { name: 'HOPS is having problems' });
		expect(dot.querySelector('svg[data-glyph="degraded"]')).toBeTruthy();
		await fireEvent.click(dot);
		expect(screen.getByRole('tooltip').textContent).toMatch(/running but can't read its database/);
	});

	it('each state has its own glyph, not only a colour', async () => {
		getBackendVersion.mockResolvedValue({ version: '3.0.0' });
		render(BackendStatus);
		await settle();
		expect(screen.getByRole('button', { name: 'Connected to HOPS' }).querySelector('svg[data-glyph="online"]')).toBeTruthy();
		getBackendVersion.mockRejectedValue(new TypeError('Failed to fetch'));
		await backendStatus.check();
		await settle();
		expect(screen.getByRole('button', { name: "Can't reach HOPS" }).querySelector('svg[data-glyph="offline"]')).toBeTruthy();
	});

	it('tap toggles the tooltip and Escape closes it', async () => {
		getBackendVersion.mockResolvedValue({ version: '3.0.0' });
		render(BackendStatus);
		await settle();
		const dot = screen.getByRole('button', { name: 'Connected to HOPS' });
		expect(screen.queryByRole('tooltip')).toBeNull();
		await fireEvent.click(dot);
		expect(screen.getByRole('tooltip')).toBeTruthy();
		await fireEvent.keyDown(dot, { key: 'Escape' });
		expect(screen.queryByRole('tooltip')).toBeNull();
	});

	describe('quietWhenOk (header without the HOPS logo)', () => {
		it('is hidden while online, and while checking at start-up', async () => {
			let resolve!: (v: { version: string }) => void;
			getBackendVersion.mockReturnValue(new Promise((r) => (resolve = r)));
			render(BackendStatus, { quietWhenOk: true });
			expect(screen.queryByRole('button')).toBeNull();
			resolve({ version: '3.0.0' });
			await settle();
			expect(screen.queryByRole('button')).toBeNull();
		});

		it('appears with its label when offline, and when degraded', async () => {
			getBackendVersion.mockRejectedValue(new TypeError('Failed to fetch'));
			render(BackendStatus, { quietWhenOk: true });
			await settle();
			expect(screen.getByRole('button', { name: "Can't reach HOPS" }).querySelector('svg[data-glyph="offline"]')).toBeTruthy();
			getBackendVersion.mockRejectedValue(new Error('Server error (500)'));
			await backendStatus.check();
			await settle();
			expect(screen.getByRole('button', { name: 'HOPS is having problems' })).toBeTruthy();
		});

		it('a probe with no reply in time shows the dot with its own wording, even without the logo', async () => {
			getBackendVersion.mockRejectedValue(new ProbeTimeoutError());
			render(BackendStatus, { quietWhenOk: true });
			await settle();
			const dot = screen.getByRole('button', { name: 'HOPS is slow to answer' });
			expect(dot.getAttribute('data-status')).toBe('slow');
			await fireEvent.click(dot);
			const tip = screen.getByRole('tooltip').textContent ?? '';
			expect(tip).toContain('No reply in 15 seconds. Click Retry in a minute.');
			expect(tip).not.toMatch(/Can't reach the HOPS server|answered with an error/i);
			expect(screen.getByRole('button', { name: /retry/i })).toBeTruthy();
		});

		it('goes away again once the server is back', async () => {
			getBackendVersion.mockRejectedValue(new TypeError('Failed to fetch'));
			render(BackendStatus, { quietWhenOk: true });
			await settle();
			expect(screen.getByRole('button', { name: "Can't reach HOPS" })).toBeTruthy();
			getBackendVersion.mockResolvedValue({ version: '3.0.0' });
			await backendStatus.check();
			await settle();
			expect(screen.queryByRole('button')).toBeNull();
		});

		it('without the flag (logo shown) the dot shows in every state', async () => {
			getBackendVersion.mockResolvedValue({ version: '3.0.0' });
			render(BackendStatus);
			await settle();
			expect(screen.getByRole('button', { name: 'Connected to HOPS' })).toBeTruthy();
		});
	});
});
