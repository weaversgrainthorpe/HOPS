import { READ_FORMAT } from '$lib/generated/wire';
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { leaseRefusalText } from './editLeaseText';
import {
	EditLeaseError, saveDashboardV3, deleteDashboard, promoteScan, transferNodes, undoTransfer,
	removeUnknownFields, restoreBackup, resetConfig, importConfig, EDIT_LEASE_HEADER
} from './api';
import type { TreeDashboard } from '$lib/types/layout';

// The server's refusal body for a write to a dashboard being edited in another browser.
const SINCE = '2026-11-13T09:42:00Z';
const at = new Date(SINCE);
// A lease from another day shows its date too (the time alone would read as today).
const local = `${at.getDate()} Nov 2026, ${String(at.getHours()).padStart(2, '0')}:${String(at.getMinutes()).padStart(2, '0')}`;
const serverWords = (lead = '') => `${lead}"Lab" is being edited in another browser (Chrome on Windows, since 23:59). Save or discard there first.`;
const localWords = (lead = '') => serverWords(lead).replace('since 23:59', `since ${local}`);
const body = (lead = '') => ({
	error: serverWords(lead), detail: serverWords(lead), status: 409, editLease: true, dashboardId: 'lab',
	dashboardName: 'Lab', holderLabel: 'Chrome on Windows', since: SINCE, sinceText: '23:59'
});

describe('leaseRefusalText', () => {
	it('keeps the server\'s words and gives the time in this browser\'s clock', () => {
		expect(leaseRefusalText(body())).toBe(localWords());
	});
	it('a lease taken today shows the time alone', () => {
		const now = new Date();
		now.setSeconds(0, 0);
		const hhmm = `${String(now.getHours()).padStart(2, '0')}:${String(now.getMinutes()).padStart(2, '0')}`;
		expect(leaseRefusalText({ ...body(), since: now.toISOString() })).toBe(serverWords().replace('since 23:59', `since ${hhmm}`));
	});
	it('gives a taken-over message\'s "at" time in this browser\'s clock too', () => {
		const over = "Editing \"Lab\" was taken over in another browser (Firefox on Linux, at 23:59). Your changes here were not saved there.";
		expect(leaseRefusalText({ ...body(), error: over, detail: over, takenOver: true })).toBe(over.replace('at 23:59', `at ${local}`));
	});
	it('is empty for any other refusal, and keeps the words when the time is unreadable', () => {
		expect(leaseRefusalText({ error: 'conflict', detail: 'x' })).toBe('');
		expect(leaseRefusalText(null)).toBe('');
		expect(leaseRefusalText({ ...body(), since: 'soon' })).toBe(serverWords());
	});
});

// Every write that a lease refuses shows the server's words (as the error's message).
describe('a 409 edit-lease refusal from each write path', () => {
	let calls: { url: string; init: RequestInit }[] = [];
	let lead = '';
	beforeEach(() => {
		calls = [];
		lead = '';
		vi.stubGlobal('fetch', vi.fn(async (url: string, init: RequestInit = {}) => {
			calls.push({ url, init });
			if (url.endsWith('/upload-limits')) return new Response('{}', { status: 200 });
			return new Response(JSON.stringify(body(lead)), { status: 409 });
		}));
	});
	afterEach(() => vi.unstubAllGlobals());

	const d = { id: 'lab', name: 'Lab', path: '/lab', position: 0, adminOnly: false, revision: 3, tabs: [] } as unknown as TreeDashboard;
	const writes: [string, () => Promise<unknown>][] = [
		['the dashboard PUT (Edit dashboard dialog, Tab order, Duplicates, Check all links, Add to HOPS)', () => saveDashboardV3('lab', d, 3)],
		['Delete', () => deleteDashboard('lab', 3)],
		['the dashboard PUT with its settings (Edit dashboard dialog › Settings)', () => saveDashboardV3('lab', { ...d, settings: { statusChecksEnabled: false } } as TreeDashboard, 3)],
		['discovery Promote', () => promoteScan('s1', { dashboardId: 'lab', tabId: 't' }, ['r1'])],
		['a move to another dashboard', () => transferNodes({ mode: 'move', sourceId: 'a', sourceRevision: 1, nodeIds: ['n'], targetId: 'lab', targetRevision: 3, target: { tabId: 't' } })],
		['a move\'s Undo', () => undoTransfer({ source: { id: 'a', revision: 2, dashboard: d }, target: { id: 'lab', revision: 4, dashboard: d } })],
		['removing unknown fields', () => removeUnknownFields('lab', 3)]
	];
	for (const [name, run] of writes) {
		it(name, async () => {
			const e = await run().then(() => null, (x) => x);
			expect(e).toBeInstanceOf(EditLeaseError);
			expect((e as EditLeaseError).message).toBe(localWords());
			expect((e as EditLeaseError).holderLabel).toBe('Chrome on Windows');
		});
	}

	it('Restore backup and Factory reset', async () => {
		lead = 'Nothing was restored: ';
		await expect(restoreBackup('b.db', 'new-password')).rejects.toThrow(localWords('Nothing was restored: '));
		lead = 'Nothing was reset: ';
		await expect(resetConfig()).rejects.toThrow(localWords('Nothing was reset: '));
	});

	it('Import with Replace', async () => {
		const file = new File(['{}'], 'x.json', { type: 'application/json' });
		await expect(importConfig(file, { choices: ['replace'], targets: ['lab'] })).rejects.toThrow(localWords());
	});

	it('the session\'s own writes carry its lease token; others carry none', async () => {
		await saveDashboardV3('lab', d, 3, { leaseToken: 'tok' }).catch(() => undefined);
		await transferNodes({ mode: 'copy', sourceId: 'a', sourceRevision: 1, nodeIds: ['n'], targetId: 'lab', targetRevision: 3, target: { tabId: 't' } }, 'tok').catch(() => undefined);
		await removeUnknownFields('lab', 3, 'tok').catch(() => undefined);
		await saveDashboardV3('lab', d, 3).catch(() => undefined);
		const headers = calls.map((c) => (c.init.headers as Record<string, string>)[EDIT_LEASE_HEADER]);
		expect(headers).toEqual(['tok', 'tok', 'tok', undefined]);
		// A save says which form it is in (the wire's format number, since the data rework's phase 3.2a).
		expect(JSON.parse(String(calls[0].init.body)).format).toBe(READ_FORMAT);
	});
});
