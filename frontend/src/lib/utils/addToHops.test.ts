import { describe, it, expect } from 'vitest';
import {
	buildBookmarklet, parseAddParams, cleanName, foldersOf,
	resolveAddDefault, inPlaceAdd, NAME_MAX, URL_MAX
} from './addToHops';
import type { TreeDashboard } from '#lib/types/layout.ts';

const q = (o: Record<string, string>) => new URLSearchParams(o);

describe('buildBookmarklet', () => {
	const b = buildBookmarklet('http://hops.lan:8080');
	it('is a javascript: URL that opens <origin>/add with the page address, title and icon', () => {
		expect(b.startsWith('javascript:')).toBe(true);
		expect(b).toContain('"http://hops.lan:8080/add?url="');
		expect(b).toContain('encodeURIComponent(location.href)');
		expect(b).toContain('encodeURIComponent(d.title)');
		expect(b).toContain('&icon=');
	});
	it('picks apple-touch-icon, then rel=icon, then /favicon.ico', () => {
		const a = b.indexOf('apple-touch-icon');
		const i = b.indexOf('rel~=icon');
		const f = b.indexOf('/favicon.ico');
		expect(a).toBeGreaterThan(0);
		expect(i).toBeGreaterThan(a);
		expect(f).toBeGreaterThan(i);
	});
	it('opens without an opener, loads no external script, and stays small', () => {
		expect(b).toContain("'noopener'");
		expect(b).not.toMatch(/createElement|<script|\.src=/);
		expect(b.length).toBeLessThan(500);
		expect(b).not.toMatch(/\s/);
	});
	it('runs: builds the right address from a page', () => {
		const opened: unknown[][] = [];
		const link = (href: string) => ({ href });
		const doc = {
			title: 'Grafana & co',
			querySelector: (s: string) => (s.includes('apple-touch-icon') ? null : s.includes('icon') ? link('https://g.lan/fav.png') : null)
		};
		const fn = new Function('document', 'location', 'window', decodeURIComponent(b.slice('javascript:'.length)));
		fn(doc, { href: 'https://g.lan/d?x=1', origin: 'https://g.lan' }, { open: (...a: unknown[]) => opened.push(a) });
		expect(opened).toHaveLength(1);
		const u = new URL(String(opened[0][0]));
		expect(u.origin + u.pathname).toBe('http://hops.lan:8080/add');
		expect(u.searchParams.get('url')).toBe('https://g.lan/d?x=1');
		expect(u.searchParams.get('name')).toBe('Grafana & co');
		expect(u.searchParams.get('icon')).toBe('https://g.lan/fav.png');
		expect(opened[0][1]).toBe('_blank');
	});
	it('falls back to /favicon.ico when the page names no icon', () => {
		const opened: unknown[][] = [];
		const fn = new Function('document', 'location', 'window', decodeURIComponent(b.slice('javascript:'.length)));
		fn({ title: 'x', querySelector: () => null }, { href: 'http://n.lan/', origin: 'http://n.lan' }, { open: (...a: unknown[]) => opened.push(a) });
		expect(new URL(String(opened[0][0])).searchParams.get('icon')).toBe('http://n.lan/favicon.ico');
	});
	it('on a HOPS page (window.hopsAdd present) hands the address to HOPS instead of opening a tab', () => {
		const opened: unknown[][] = [];
		const handed: string[] = [];
		const fn = new Function('document', 'location', 'window', decodeURIComponent(b.slice('javascript:'.length)));
		fn({ title: 'x', querySelector: () => null }, { href: 'http://n.lan/', origin: 'http://n.lan' }, {
			open: (...a: unknown[]) => opened.push(a), hopsAdd: (u: string) => handed.push(u)
		});
		expect(opened).toHaveLength(0);
		expect(handed).toHaveLength(1);
		expect(new URL(handed[0]).searchParams.get('url')).toBe('http://n.lan/');
	});
});

describe('resolveAddDefault (the dashboard /add proposes)', () => {
	const ids = ['a', 'b', 'c'];
	it('prefers the dashboard with an edit session or parked draft here, on the tab last viewed', () => {
		expect(resolveAddDefault({ ids, editingId: 'b', lastViewed: { dashboardId: 'b', tabId: 'b2' }, lastTarget: { dashboardId: 'c', tabId: 'c1' } }))
			.toEqual({ dashboardId: 'b', tabId: 'b2', reason: 'editing' });
		expect(resolveAddDefault({ ids, editingId: 'b', lastViewed: { dashboardId: 'a' } })).toEqual({ dashboardId: 'b', reason: 'editing' });
	});
	it('else the dashboard last viewed in this browser', () => {
		expect(resolveAddDefault({ ids, lastViewed: { dashboardId: 'a', tabId: 'a1' }, lastTarget: { dashboardId: 'c', tabId: 'c1' } }))
			.toEqual({ dashboardId: 'a', tabId: 'a1', reason: 'viewed' });
	});
	it('else the last add target (with its tab and folder)', () => {
		expect(resolveAddDefault({ ids, lastTarget: { dashboardId: 'c', tabId: 'c1', folderId: 'f' } }))
			.toEqual({ dashboardId: 'c', tabId: 'c1', folderId: 'f', reason: 'last-add' });
	});
	it('skips ids that no longer exist, then falls back to the first dashboard', () => {
		expect(resolveAddDefault({ ids, editingId: 'gone', lastViewed: { dashboardId: 'gone2' }, lastTarget: { dashboardId: 'c' } }))
			.toEqual({ dashboardId: 'c', reason: 'last-add' });
		expect(resolveAddDefault({ ids, editingId: 'x', lastViewed: null, lastTarget: null })).toEqual({ dashboardId: 'a', reason: 'first' });
		expect(resolveAddDefault({ ids: [] })).toBeNull();
	});
	it('the last viewed tab wins over the last add tab on the same dashboard', () => {
		expect(resolveAddDefault({ ids, lastViewed: { dashboardId: 'a', tabId: 'a2' }, lastTarget: { dashboardId: 'a', tabId: 'a1', folderId: 'f' } }))
			.toEqual({ dashboardId: 'a', tabId: 'a2', reason: 'viewed' });
	});
});

describe('cleanName', () => {
	it('drops control characters, collapses whitespace, trims and caps', () => {
		expect(cleanName('  My\t\nTool\u0000  ')).toBe('My Tool');
		expect(cleanName('a'.repeat(500))).toHaveLength(NAME_MAX);
		expect(cleanName('<b>x</b>')).toBe('<b>x</b>'); // plain text, shown escaped — never HTML
	});
});

describe('parseAddParams', () => {
	it('prefills from a good http(s) page', () => {
		const r = parseAddParams(q({ url: ' https://grafana.lan/d ', name: 'Grafana', icon: 'https://grafana.lan/fav.png' }));
		// The bookmark's page icon goes to the lookup (fetched like the page, never linked to): phase 3.4.
		expect(r).toEqual({ url: 'https://grafana.lan/d', name: 'Grafana', iconUrl: 'https://grafana.lan/fav.png', problems: [] });
	});
	it('refuses javascript:, data: and other schemes, saying so', () => {
		for (const bad of ['javascript:alert(1)', 'JaVaScRiPt:alert(1)', 'data:text/html,hi', 'vbscript:x', 'file:///etc/passwd', 'ftp://x']) {
			const r = parseAddParams(q({ url: bad, name: 'x' }));
			expect(r.url).toBe('');
			expect(r.problems.join(' ')).toMatch(/can't be used/);
		}
	});
	it('refuses an over-long address rather than cutting it', () => {
		const r = parseAddParams(q({ url: 'https://x.lan/' + 'a'.repeat(URL_MAX) }));
		expect(r.url).toBe('');
		expect(r.problems.join(' ')).toMatch(/too long/);
	});
	it('drops a non-http(s) or over-long icon, saying so', () => {
		const r = parseAddParams(q({ url: 'https://x.lan/', icon: 'javascript:alert(1)' }));
		expect(r.iconUrl).toBe('');
		expect(r.problems.join(' ')).toMatch(/icon/i);
		expect(parseAddParams(q({ url: 'https://x.lan/', icon: 'https://x.lan/' + 'a'.repeat(URL_MAX) })).iconUrl).toBe('');
	});
	it('no parameters: empty, no problems', () => {
		expect(parseAddParams(q({}))).toEqual({ url: '', name: '', iconUrl: '', problems: [] });
	});
	it('a name falls back to the host when the title is empty', () => {
		expect(parseAddParams(q({ url: 'https://nas.lan:5000/x', name: '  ' })).name).toBe('nas.lan');
	});
});

describe('foldersOf', () => {
	it('lists every folder on a tab, nested ones with their path', () => {
		const d = {
			id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1,
			tabs: [{ id: 't', name: 'T', stopsStatusChecks: false, items: [
				{ kind: 'link', id: 'x', name: 'x' },
				{ kind: 'folder', id: 'f1', name: 'Media', folder: { items: [{ kind: 'folder', id: 'f2', name: 'Old', folder: { items: [], open: false, showTitle: true, stopsStatusChecks: false } }], open: false, showTitle: true, stopsStatusChecks: false } }
			] }]
		} as unknown as TreeDashboard;
		expect(foldersOf(d, 't')).toEqual([{ id: 'f1', label: 'Media' }, { id: 'f2', label: 'Media › Old' }]);
		expect(foldersOf(d, 'nope')).toEqual([]);
	});
});

// Task 123 fix round 1: clicked on a HOPS page, a bookmark made for this HOPS opens /add in place; one
// made for another HOPS install (dev and prod) goes to that HOPS, never into this one.
describe('inPlaceAdd (the bookmark clicked on a HOPS page)', () => {
	it('made for this HOPS (the same origin): its /add, in place', () => {
		expect(inPlaceAdd('http://hops.lan/add?url=x&name=y', 'http://hops.lan')).toBe('/add?url=x&name=y');
	});
	it('made for another HOPS: null, so it opens that HOPS (in a new tab), never this one', () => {
		expect(inPlaceAdd('http://hops-prod.lan:8080/add?url=x', 'http://hops-test.lan:8080')).toBeNull();
		expect(inPlaceAdd('http://hops.lan:8081/add?url=x', 'http://hops.lan:8080')).toBeNull();
	});
	it('not an /add address, or not an address: null', () => {
		expect(inPlaceAdd('http://hops.lan/elsewhere', 'http://hops.lan')).toBeNull();
		expect(inPlaceAdd('not an address', 'http://hops.lan')).toBeNull();
	});
});
