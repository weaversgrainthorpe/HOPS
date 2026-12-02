import { describe, it, expect } from 'vitest';
import { tileOpenUrl, hasAwayUrl, dashboardHasAway, awayUrlProblem, linkUrlProblem } from './tileUrl';
import type { TreeDashboard } from '$lib/types/layout';

const tile = (url: string, awayUrl?: string) => ({ link: { url, ...(awayUrl === undefined ? {} : { awayUrl }) } });

describe('tileOpenUrl (which URL a tile opens)', () => {
	it('Home always opens url', () => {
		expect(tileOpenUrl(tile('http://nas.lan', 'https://nas.ts.net'), false)).toBe('http://nas.lan');
	});
	it('Away opens awayUrl when the tile has one', () => {
		expect(tileOpenUrl(tile('http://nas.lan', 'https://nas.ts.net'), true)).toBe('https://nas.ts.net');
	});
	it('Away falls back to url when the tile has no away address', () => {
		expect(tileOpenUrl(tile('http://nas.lan'), true)).toBe('http://nas.lan');
		expect(tileOpenUrl(tile('http://nas.lan', '   '), true)).toBe('http://nas.lan');
	});
	it('a blank awayUrl is not an away address', () => {
		expect(hasAwayUrl(tile('x', ''))).toBe(false);
		expect(hasAwayUrl(tile('x', 'https://a'))).toBe(true);
	});
});

describe('dashboardHasAway', () => {
	const dash = (children: unknown[]): TreeDashboard =>
		({ id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1, tabs: [{ id: 't', name: 'T', stopsStatusChecks: false, items: children }] }) as unknown as TreeDashboard;
	it('false with no away addresses', () => {
		expect(dashboardHasAway(dash([{ kind: 'link', link: { url: 'a', statusCheck: false } }]))).toBe(false);
		expect(dashboardHasAway(undefined)).toBe(false);
	});
	it('finds an away address inside nested folders', () => {
		const deep = { kind: 'folder', folder: { items: [{ kind: 'folder', folder: { items: [{ kind: 'link', link: { url: 'a', awayUrl: 'https://b', statusCheck: false } }], open: false, showTitle: true, stopsStatusChecks: false } }], open: false, showTitle: true, stopsStatusChecks: false } };
		expect(dashboardHasAway(dash([deep]))).toBe(true);
	});
	it('ignores note tiles', () => {
		expect(dashboardHasAway(dash([{ kind: 'note', link: { url: 'a', awayUrl: 'https://b', statusCheck: false } }]))).toBe(false);
	});
});

describe('awayUrlProblem (dialog validation)', () => {
	it('blank is fine (optional)', () => {
		expect(awayUrlProblem('')).toBeNull();
		expect(awayUrlProblem('  ')).toBeNull();
	});
	it('accepts the same schemes as url', () => {
		for (const u of ['https://nas.ts.net', 'http://100.64.0.1:8080', 'ssh://me@h:2222', 'nas.example.com']) {
			expect(awayUrlProblem(u)).toBeNull();
		}
	});
	it('refuses unsafe or malformed addresses', () => {
		for (const u of ['javascript:alert(1)', 'data:text/html,x', 'https://exa mple.com']) {
			expect(awayUrlProblem(u)).toMatch(/address/i);
		}
	});
});

describe('linkUrlProblem (dialog validation of a link tile URL)', () => {
	it('blank is refused (required)', () => {
		expect(linkUrlProblem('')).toMatch(/Enter an address/);
		expect(linkUrlProblem('   ')).toMatch(/Enter an address/);
	});
	it('backslashes get their own hint', () => {
		expect(linkUrlProblem('http:\\\\172.16.0.1')).toMatch(/forward slashes/);
	});
	it('other refused addresses name the allowed schemes', () => {
		expect(linkUrlProblem('chrome://settings')).toMatch(/http, https, ftp, ssh or mailto/);
	});
	it('a good address passes', () => {
		expect(linkUrlProblem('http://192.168.1.1')).toBeNull();
	});
});

describe('linkUrlProblem: a missing colon', () => {
	it('says the colon is missing', () => {
		expect(linkUrlProblem('http//172.16.0.1')).toMatch(/colon is missing/);
		expect(linkUrlProblem('HTTPS//nas.lan')).toMatch(/colon is missing/);
	});
});

describe('a saved address HOPS does not open (kept from v2)', () => {
	const kept = "This address uses rdp:, which HOPS doesn't open. Change it or leave the tile as it is.";
	it('unchanged, the dialog says why it cannot be saved', () => {
		expect(linkUrlProblem('rdp://pc.lan', 'rdp://pc.lan')).toBe(kept);
		expect(awayUrlProblem('VNC://pc', 'VNC://pc')).toMatch(/uses vnc:, which HOPS doesn't open/);
	});
	it('changed (or with nothing saved), the usual message', () => {
		expect(linkUrlProblem('rdp://other', 'rdp://pc.lan')).toMatch(/http, https, ftp, ssh or mailto/);
		expect(linkUrlProblem('rdp://pc.lan')).toMatch(/http, https, ftp, ssh or mailto/);
	});
	it('a saved address that is fine needs no message', () => {
		expect(linkUrlProblem('http://pc.lan', 'http://pc.lan')).toBeNull();
	});
});

import { pictureAddressProblem, hopsAddressProblem } from './tileUrl';
describe('one address check family (Task 74, audit D6)', () => {
	it('an icon or background address: http or https only, with the tile dialog\'s helpful words', () => {
		expect(pictureAddressProblem('https://example.lan/a.png', 'icon')).toBeNull();
		expect(pictureAddressProblem('https//example.lan/a.png', 'icon')).toMatch(/^A colon is missing after the scheme/);
		expect(pictureAddressProblem('ftp://example.lan/a.png', 'icon')).toMatch(/starting with http:\/\/ or https:\/\//);
		expect(pictureAddressProblem('', 'icon')).toMatch(/^Paste the icon's web address/);
	});
	it('the address computers use for HOPS', () => {
		expect(hopsAddressProblem('http://hops.example.lan:8080')).toBeNull();
		expect(hopsAddressProblem('http//hops.example.lan')).toMatch(/^A colon is missing/);
		expect(hopsAddressProblem('hops.example.lan')).toMatch(/^Enter an address starting with http:\/\/ or https:\/\//);
	});
});
