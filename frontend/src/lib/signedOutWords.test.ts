// A sign-in that has ended (a 401) is one error with plain words, and one helper (isSignedOut, lib/utils/errors.ts) says
// whether an error is that one (Task 9.45). It used to be a raw word every page had to look for, and some 50 places
// showed it ("Couldn't add the icon: SESSION_EXPIRED").
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { guardCoverage } from '../../test-support/guardCoverage';
import { errorReason, errorReasonInline, errorReasonShort, isSignedOut, HopsUnreachableError, notSaved } from '#lib/utils/errors.ts';

const SRC = resolve(process.cwd(), 'src');
const ME = 'lib/signedOutWords.test.ts';

function files(dir: string): string[] {
	return readdirSync(dir).flatMap((name) => {
		const p = join(dir, name);
		if (statSync(p).isDirectory()) return files(p);
		return /\.(svelte|ts)$/.test(name) ? [p] : [];
	});
}
const all = files(SRC).map((f) => ({ rel: f.slice(SRC.length + 1), text: readFileSync(f, 'utf8') })).filter((f) => f.rel !== ME);
const using = (re: RegExp, from = all) => from.filter((f) => re.test(f.text)).map((f) => f.rel).sort();
const shipped = all.filter((f) => !f.rel.endsWith('.test.ts'));

// The raw word, and the words compared or thrown by hand.
const RAW = /SESSION_EXPIRED/;
const COMPARED = /[=!]==?\s*SIGNED_OUT_(TEXT|SHORT)\b|\bSIGNED_OUT_(TEXT|SHORT)\s*[=!]==?/;
const THROWN = /\bError\(\s*SIGNED_OUT_(TEXT|SHORT)\b/;

describe('signed out, said and told apart in one place', () => {
	it('the raw word is nowhere, in the code or its tests', () => {
		guardCoverage('signed-out words', all.map((f) => f.rel), 700);
		expect(using(RAW)).toEqual([]);
	});

	it('only the one helper compares the words, and only the one place in api.ts throws them', () => {
		expect(using(COMPARED, shipped)).toEqual(['lib/utils/errors.ts']);
		expect(using(THROWN, shipped)).toEqual(['lib/utils/api.ts']);
		expect(shipped.find((f) => f.rel === 'lib/utils/api.ts')!.text.match(new RegExp(THROWN, 'g'))).toHaveLength(1);
	});

	it('the sweep sees each way of doing it by hand', () => {
		expect(RAW.test("if (e.message === 'SESSION_EXPIRED') return;")).toBe(true);
		expect(COMPARED.test('if (e.message === SIGNED_OUT_TEXT) return;')).toBe(true);
		expect(COMPARED.test('if (SIGNED_OUT_SHORT !== why) return;')).toBe(true);
		expect(THROWN.test('throw new Error(SIGNED_OUT_TEXT);')).toBe(true);
	});
});

describe('a call that finds the sign-in has ended', () => {
	beforeEach(() => vi.resetModules()); // the page is told once a second (noteSessionExpired): each test starts afresh
	afterEach(() => vi.unstubAllGlobals());

	it.each([
		['the pages', (api: typeof import('#lib/utils/api.ts')) => api.listSettings()],
		['Settings › HOPS helpers', (api: typeof import('#lib/utils/api.ts')) => api.getHelperComputers()],
		['a download', (api: typeof import('#lib/utils/api.ts')) => api.downloadBackupLeftover('x')]
	])('%s: the one error, in words, with its status, and the page is told once', async (_what, call) => {
		vi.stubGlobal('fetch', vi.fn(async () => new Response('{"error":"Unauthorized"}', { status: 401 })));
		const told = vi.fn();
		const api = await import('#lib/utils/api.ts');
		api.setSessionExpiredHandler(told);
		const e = await call(api).then(() => null, (x: unknown) => x);
		expect((e as Error).message).toBe(api.SIGNED_OUT_TEXT);
		expect(api.httpStatusOf(e)).toBe(401);
		// HOPS refused it before doing anything: never "it may have been done".
		expect(api.outcomeUnknown(e)).toBe(false);
		expect(isSignedOut(e)).toBe(true);
		expect(told).toHaveBeenCalledTimes(1);
		// As a reason after a page's own words it is short: how to sign in again is the session-ended message's to say.
		expect(errorReason(e)).toBe('You were signed out.');
		expect(errorReasonInline(e)).toBe('You were signed out');
		expect(errorReasonShort(e)).toBe('You were signed out');
		expect(notSaved(errorReason(e))).toBe('Not saved: You were signed out.');
	});

	it('HOPS out of reach is not signed out, nor is any other failure; a kept reason still is', () => {
		expect(isSignedOut(new HopsUnreachableError())).toBe(false);
		expect(isSignedOut(new Error('HOPS refused that.'))).toBe(false);
		expect(isSignedOut(undefined)).toBe(false);
		expect(isSignedOut('You were signed out.')).toBe(true);
	});
});
