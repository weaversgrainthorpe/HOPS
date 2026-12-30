import { describe, it, expect, vi, beforeEach } from 'vitest';

vi.mock('#lib/utils/api.ts', () => ({
	getLatestVersion: vi.fn(),
	checkLatestVersionNow: vi.fn()
}));

import { get } from 'svelte/store';
import { getLatestVersion, checkLatestVersionNow, type LatestVersion } from '#lib/utils/api.ts';
import {
	latestVersion,
	latestLine,
	refreshLatestVersion,
	checkLatestNow,
	forgetLatestVersion,
	showsNewerDot,
	whenChecked,
	ABOUT_LABEL,
	ABOUT_LABEL_NEWER,
	NEVER_CHECKED,
	type LatestView
} from './latestVersion';

const NOW = new Date(2026, 10, 17, 15, 0);
const TODAY = new Date(2026, 10, 17, 10, 42).toISOString();
const EARLIER = new Date(2026, 10, 12, 9, 5).toISOString();
const answer = (a: Partial<LatestVersion>): LatestView => ({
	kind: 'answer',
	answer: { state: 'current', current: '3.2.0', stale: false, ...a }
});
const flat = (l: ReturnType<typeof latestLine>) =>
	[l.text, l.version ? `${l.version}. ` : '', l.link?.label ?? '', l.note ? ` ${l.note}` : ''].join('');

describe('About HOPS: every latest-version state has its words', () => {
	it('newer: the version, a link to its release page in a new tab, and when', () => {
		const l = latestLine(answer({ state: 'newer', latest: '3.2.1', url: 'https://github.com/weaversgrainthorpe/HOPS/releases/tag/v3.2.1', checkedAt: TODAY }), NOW);
		expect(flat(l)).toBe(`A newer HOPS is available: 3.2.1. What's new and how to upgrade → Checked ${whenChecked(TODAY, NOW)}`);
		expect(l.version).toBe('3.2.1');
		expect(l.link).toEqual({ href: 'https://github.com/weaversgrainthorpe/HOPS/releases/tag/v3.2.1', label: "What's new and how to upgrade →", newTab: true });
		expect(l.tone).toBe('normal');
	});
	it('current', () => {
		expect(latestLine(answer({ state: 'current', latest: '3.2.0', checkedAt: TODAY }), NOW).text).toBe(
			`You have the latest HOPS (checked ${whenChecked(TODAY, NOW)}).`
		);
		expect(whenChecked(TODAY, NOW)).toMatch(/^\d{2}:\d{2}$/); // a time today, no date
	});
	// An upgrade keeps the answer of the last check, so the line says what GitHub had THEN: never that this HOPS is newer
	// than the latest release now (A17-3).
	it('ahead: what the last check found, when, and how to ask again', () => {
		const l = latestLine(answer({ state: 'ahead', current: '3.2.0-dev.57.c4fcfa41', latest: '3.1.0', checkedAt: EARLIER }), NOW);
		expect(l.text).toBe("When HOPS last checked (12 Nov 2026, 09:05), the latest release on GitHub was 3.1.0. You're running HOPS 3.2.0. To ask GitHub again: click Check now.");
		expect(l.link).toBeUndefined();
		expect(latestLine(answer({ state: 'ahead', latest: '3.1.0' }), NOW).text).toContain('When HOPS last checked, the latest');
	});
	it('never: says HOPS does not check by itself, what Check now does and what is sent', () => {
		const l = latestLine(answer({ state: 'never' }), NOW);
		expect(l.text).toBe(
			"HOPS doesn't check by itself. Check now asks GitHub for the latest version; it sends nothing about you, and GitHub sees this server's IP address."
		);
		expect(l.tone).toBe('normal');
		expect(l.link).toBeUndefined();
	});
	it('checking', () => {
		expect(flat(latestLine(answer({ state: 'checking' }), NOW))).toBe('Checking GitHub…');
	});
	it('failed: the error colour, the plain error, and no older answer when there is none', () => {
		const l = latestLine(answer({ state: 'failed', error: "couldn't reach GitHub (couldn't look up api.github.com)" }), NOW);
		expect(l.tone).toBe('error');
		expect(l.text).toBe("Couldn't check GitHub for a newer HOPS: couldn't reach GitHub (couldn't look up api.github.com).");
		expect(l.lastKnown).toBeUndefined();
	});
	it('failed with an older answer: it is the last known one, dated and marked old', () => {
		const l = latestLine(answer({ state: 'failed', error: 'GitHub is limiting how often it can be asked. Try again in an hour', latest: '3.2.1', checkedAt: EARLIER, stale: true }), NOW);
		expect(l.text).toBe("Couldn't check GitHub for a newer HOPS: GitHub is limiting how often it can be asked. Try again in an hour.");
		const tried = latestLine(answer({ state: 'failed', error: 'GitHub is limiting how often it can be asked. Try again in an hour', failedAt: TODAY }), NOW);
		expect(tried.text).toBe(`Couldn't check GitHub for a newer HOPS: GitHub is limiting how often it can be asked. Try again in an hour. Tried ${whenChecked(TODAY, NOW)}.`);
		expect(l.lastKnown).toBe(`Last known: 3.2.1, checked ${whenChecked(EARLIER, NOW, true)} (old)`);
		expect(l.lastKnown).toBe('Last known: 3.2.1, checked 12 Nov 2026, 09:05 (old)'); // the date, not only a time
	});
	it("a last check HOPS couldn't read is said as such, never as \"never checked\" (R3)", () => {
		const l = latestLine(answer({ state: 'failed', unread: true, error: "HOPS couldn't read what its last check found" }), NOW);
		expect(l.tone).toBe('error');
		expect(l.text).toBe("Couldn't read what HOPS's last check for a newer version found. To ask GitHub again: click Check now.");
		expect(l.text).not.toContain(NEVER_CHECKED);
	});
	it("an answer HOPS couldn't save says so beside it, whatever it is", () => {
		for (const a of [
			{ state: 'newer' as const, latest: '3.2.1', checkedAt: TODAY },
			{ state: 'current' as const, latest: '3.2.0', checkedAt: TODAY },
			{ state: 'failed' as const, error: 'GitHub had a problem (error 500). Try again later', failedAt: TODAY }
		]) {
			const l = latestLine(answer({ ...a, notKept: true }), NOW);
			expect(l.notKept).toBe("HOPS couldn't save this answer, so after a restart About HOPS won't show it. To save it: click Check now again; if it keeps happening, please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue, with what Settings › Logs shows (until HOPS next restarts).");
			expect(latestLine(answer(a), NOW).notKept).toBeUndefined();
		}
	});
	it('HOPS not answering is its own error, never "no newer version"', () => {
		const l = latestLine({ kind: 'unreachable', message: 'Failed to fetch' }, NOW);
		expect(l.tone).toBe('error');
		expect(l.text).toBe("Couldn't ask HOPS about newer versions: Failed to fetch");
	});
});

describe('the dot on ⓘ', () => {
	it('only for a signed-in admin, and only when newer', () => {
		expect(showsNewerDot(answer({ state: 'newer', latest: '3.2.1' }), true)).toBe(true);
		expect(showsNewerDot(answer({ state: 'newer', latest: '3.2.1' }), false)).toBe(false);
		for (const state of ['current', 'ahead', 'never', 'failed', 'checking'] as const) {
			expect(showsNewerDot(answer({ state, latest: '3.2.1', stale: state === 'failed' }), true)).toBe(false);
		}
		expect(showsNewerDot({ kind: 'loading' }, true)).toBe(false);
		expect(showsNewerDot({ kind: 'unreachable', message: 'x' }, true)).toBe(false);
	});
	it('names the button for what it shows', () => {
		expect(ABOUT_LABEL).toBe('About HOPS');
		expect(ABOUT_LABEL_NEWER).toBe('About HOPS — a newer version is available');
	});
});

describe('asking the server', () => {
	beforeEach(() => {
		vi.mocked(getLatestVersion).mockReset();
		vi.mocked(checkLatestVersionNow).mockReset();
		forgetLatestVersion();
	});
	it('asks again while the server is checking GitHub', async () => {
		vi.useFakeTimers();
		vi.mocked(getLatestVersion)
			.mockResolvedValueOnce({ state: 'checking', current: '3.2.0', stale: false })
			.mockResolvedValueOnce({ state: 'newer', current: '3.2.0', latest: '3.2.1', stale: false });
		const done = refreshLatestVersion();
		await vi.runAllTimersAsync();
		await done;
		vi.useRealTimers();
		expect(getLatestVersion).toHaveBeenCalledTimes(2);
		expect(get(latestVersion)).toEqual(answer({ state: 'newer', latest: '3.2.1' }));
	});
	it("HOPS not answering is said", async () => {
		vi.mocked(getLatestVersion).mockRejectedValueOnce(new TypeError('Failed to fetch'));
		await refreshLatestVersion();
		expect(get(latestVersion)).toEqual({ kind: 'unreachable', message: 'Failed to fetch' });
	});
	it('Check now: the answer, or the refusal in words', async () => {
		vi.mocked(checkLatestVersionNow).mockResolvedValueOnce({ state: 'current', current: '3.2.0', latest: '3.2.0', stale: false });
		expect(await checkLatestNow()).toBeNull();
		expect(get(latestVersion)).toEqual(answer({ state: 'current', latest: '3.2.0' }));
		vi.mocked(checkLatestVersionNow).mockRejectedValueOnce(new Error('HOPS asked GitHub less than a minute ago. Try again in 40 seconds.'));
		expect(await checkLatestNow()).toBe('HOPS asked GitHub less than a minute ago. Try again in 40 seconds.');
	});
});
