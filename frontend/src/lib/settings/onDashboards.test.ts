import { describe, it, expect } from 'vitest';
import { linkKey, tilePlaces, rowPlaces, alreadyPlaces, alreadyMark, alreadyCountText, ALREADY_RULE } from './onDashboards';
import type { TreeConfig } from '$lib/types/layout';
import linkKeyCases from '../../../../backend/internal/linkkey/testdata/link_key_cases.json';

// Two links are the same site when their linkKeys match (and they are web addresses).
const sameLink = (a: string, b: string) => {
	const ka = linkKey(a);
	return ka !== null && ka === linkKey(b);
};

// backend/internal/linkkey/testdata/link_key_cases.json: THE "same address" rule, the server's linkkey.Key's too
// (3.7c review S3: Added and Already a tile use one rule).
describe('linkKey: the shared cases (link_key_cases.json)', () => {
	it("gives the server's key for every case", () => {
		expect(linkKeyCases.cases.length).toBeGreaterThan(0);
		for (const c of linkKeyCases.cases) expect(linkKey(c.address), c.address).toBe(c.key);
	});
});

describe('linkKey: normalised links (Task 142)', () => {
	it('scheme and host in any case, the usual port, a final slash: the same link', () => {
		expect(sameLink('HTTPS://Jellyfin.Example.com:443/', 'https://jellyfin.example.com')).toBe(true);
		expect(sameLink('http://nas.lan:80/app/', 'http://nas.lan/app')).toBe(true);
		expect(sameLink('http://nas.lan./', 'http://nas.lan/')).toBe(true);
	});
	it('the query and the fragment are ignored', () => {
		expect(sameLink('https://grafana.lan/d/x?orgId=1#panel', 'https://grafana.lan/d/x')).toBe(true);
	});
	it('another scheme, port, host or path is another link', () => {
		expect(sameLink('http://nas.lan/', 'https://nas.lan/')).toBe(false);
		expect(sameLink('http://nas.lan:8080/', 'http://nas.lan/')).toBe(false);
		expect(sameLink('http://www.nas.lan/', 'http://nas.lan/')).toBe(false);
		expect(sameLink('http://nas.lan/a', 'http://nas.lan/b')).toBe(false);
		// The path is compared as written.
		expect(sameLink('http://nas.lan/App', 'http://nas.lan/app')).toBe(false);
	});
	it('nothing, or not a web address, matches nothing', () => {
		expect(sameLink('', '')).toBe(false);
		expect(sameLink('nas.lan', 'nas.lan')).toBe(false);
		expect(linkKey('ssh://nas.lan')).toBeNull();
	});
});

const tile = (id: string, name: string, url: string) => ({ id, kind: 'link', name, link: { url, statusCheck: false }, icon: '', size: 'medium' });
const doc = {
	dashboards: [
		{ id: 'd1', name: 'Media', path: '/media', position: 0, tabs: [{ id: 't1', name: 'Main', stopsStatusChecks: false, items: [
			tile('a', 'Jellyfin', 'https://jellyfin.example.com/'),
			tile('s', 'Sonarr', 'http://192.0.2.10:8003'),
			{ ...tile('w', 'Wiki', 'http://192.0.2.20:8080/'), link: { url: 'http://192.0.2.20:8080/', awayUrl: 'https://wiki.example.com/', statusCheck: false } },
			tile('ad', 'NAS admin', 'http://192.0.2.30/admin'),
			{ id: 'f', kind: 'folder', name: 'Boxes', folder: { items: [tile('b', 'Jellyfin copy', 'https://JELLYFIN.example.com:443')], open: false, showTitle: true, stopsStatusChecks: false } }
		] }] },
		{ id: 'd2', name: 'Home', path: '/', position: 1, tabs: [{ id: 't2', name: 'Main', stopsStatusChecks: false, items: [tile('c', 'NAS', 'http://192.0.2.5:5000/')] }] }
	]
} as unknown as TreeConfig;

describe('already on your dashboards', () => {
	const places = tilePlaces(doc);
	// Each tile a row is on, as its mark's list shows it (Task 146): path, then why it matched.
	const where = (r: Parameters<typeof rowPlaces>[0]) => alreadyPlaces(rowPlaces(r, places)).map((p) => p.label);
	it('every tile of every dashboard, tab and folder', () => {
		expect(places.get('https://jellyfin.example.com')?.map((p) => p.tile)).toEqual(['Jellyfin', 'Jellyfin copy']);
	});
	it("a row's link and its other paths are matched, each saying why", () => {
		const row = (url: string, extra: Record<string, unknown> = {}) => ({ url, paths: [], ...extra });
		expect(where(row('https://jellyfin.example.com/'))).toEqual(['Media › Main › Jellyfin – same address', 'Media › Main › Boxes › Jellyfin copy – same address']);
		expect(where(row('http://192.0.2.5:5000'))).toEqual(['Home › Main › NAS – same address']);
		expect(rowPlaces(row('http://192.0.2.6:5000'), places)).toEqual([]);
		expect(where(row('http://192.0.2.5:5000/x', { paths: [{ url: 'http://192.0.2.5:5000/', checked: true }] }))).toEqual(['Home › Main › NAS – another page of the site (/)']);
		expect(where(row('https://wiki.example.com/'))).toEqual(["Media › Main › Wiki – its away link"]);
	});

	describe('Task 164: a tile with the same web address, nothing else', () => {
		const t4 = { dashboards: [{ id: 'd', name: 'Home', path: '/', position: 0, tabs: [{ id: 't', name: 'Main', stopsStatusChecks: false, items: [
			tile('j', 'Jellyfin', 'https://jellyfin.example.com/'), tile('ip', 'Box', 'http://192.0.2.4:80/'), tile('bare', 'Bare', 'http://192.0.2.4/')
		] }] }] } as unknown as TreeConfig;
		const p4 = tilePlaces(t4);
		const ids = (r: Parameters<typeof rowPlaces>[0] & Record<string, unknown>, shown?: string) => rowPlaces(r, p4, shown).map((p) => p.tileId);
		it('a file pair 192.0.2.4:80 → https://jellyfin.example.com (the row is the name): Already a tile', () => {
			expect(ids({ url: 'https://jellyfin.example.com', paths: [], behind: ['192.0.2.4:80'] })).toEqual(['j']);
		});
		it('a file pair 192.0.2.4:80 → https://jellyfin2.example.com: new, whether a tile is at the other name or at the address behind it', () => {
			const r = { url: 'https://jellyfin2.example.com/', paths: [], behind: ['192.0.2.4:80'] };
			expect(ids(r)).toEqual([]);
		});
		it('a bare address row http://192.0.2.4/: Already a tile', () => {
			// http://192.0.2.4/ and http://192.0.2.4:80/ are the same web address (the usual port).
			expect(ids({ url: 'http://192.0.2.4/', paths: [] })).toEqual(['ip', 'bare']);
		});
		it('a network row whose Tile address the user switched to the IP: Already a tile; at the name, it is not', () => {
			const r = { url: 'https://media.example.com/', paths: [],
				domain: { outcome: 'same', name: 'media.example.com', url: 'https://media.example.com/', addressUrl: 'http://192.0.2.4/' } };
			expect(ids(r)).toEqual([]);
			expect(ids(r, 'http://192.0.2.4/')).toEqual(['ip', 'bare']);
		});
		it("an edited Tile address re-evaluates the mark: the edit counts, the old link doesn't", () => {
			const r = { url: 'http://192.0.2.9/', paths: [] };
			expect(ids(r)).toEqual([]);
			expect(ids(r, 'https://jellyfin.example.com/')).toEqual(['j']);
			expect(ids({ url: 'https://jellyfin.example.com/', paths: [] }, 'http://192.0.2.9/')).toEqual([]);
		});
		it("a row with other paths still counts its first path when another is the Tile address", () => {
			const r = { url: 'https://jellyfin.example.com/', paths: [{ url: 'https://jellyfin.example.com/web', checked: true }] };
			expect(ids(r, 'https://jellyfin.example.com/web')).toEqual(['j']);
		});
		it('the address a proxy forwards to and the address behind a name never mark a row (removed matches)', () => {
			expect(ids({ url: 'https://sonarr.example.com/', paths: [], behind: ['192.0.2.4:80'] })).toEqual([]);
			expect(ids({ url: 'https://films.example.com/', paths: [],
				domain: { outcome: 'same', name: 'films.example.com', url: 'https://films.example.com/', addressUrl: 'http://192.0.2.4/' } })).toEqual([]);
			expect(ids({ url: 'http://192.0.2.9/', paths: [],
				domain: { outcome: 'same', name: 'jellyfin.example.com', url: 'https://jellyfin.example.com/', addressUrl: 'http://192.0.2.9/' } })).toEqual([]);
		});
		it('a row with no usable web address matches nothing', () => {
			expect(ids({ url: '', paths: [] })).toEqual([]);
			expect(ids({ url: 'nas', paths: [] })).toEqual([]);
		});
		it('the count follows the marks', () => {
			const rows = [
				{ url: 'https://jellyfin.example.com', paths: [] },
				{ url: 'https://jellyfin2.example.com/', paths: [], behind: ['192.0.2.4:80'] },
				{ url: 'http://192.0.2.4/', paths: [] }
			];
			const n = rows.filter((r) => rowPlaces(r, p4).length > 0).length;
			expect(alreadyCountText(n)).toBe('2 are already on your dashboards (left unticked)');
		});
		it('the one rule, in plain words', () => {
			expect(ALREADY_RULE).toBe(
				'A site is already on your dashboards when a tile there has the address HOPS found for it (its row is marked Added), or has the address you typed as its Tile address, another page of the site or the same address as its away link (its row is marked Already a tile).'
			);
		});
	});
	it("a match on one of the row's other paths says which path", () => {
		const r = { url: 'http://192.0.2.30/', paths: [{ url: 'http://192.0.2.30/admin', checked: true }] };
		expect(where(r)).toEqual(['Media › Main › NAS admin – another page of the site (/admin)']);
	});
	it('two tiles of one name on one dashboard are two places', () => {
		const twins = { dashboards: [{ id: 'd', name: 'Home', path: '/', position: 0, tabs: [{ id: 't', name: 'Main', stopsStatusChecks: false, items: [
			tile('x1', 'NAS', 'http://192.0.2.5/'), tile('x2', 'NAS', 'http://192.0.2.5/')] }] }] } as unknown as TreeConfig;
		expect(rowPlaces({ url: 'http://192.0.2.5/' }, tilePlaces(twins)).map((p) => p.tileId)).toEqual(['x1', 'x2']);
	});
	it("each place's Locate goes to the tile: its dashboard, tab and folders (the shared showOnDashboard target)", () => {
		const [, copy] = alreadyPlaces(rowPlaces({ url: 'https://jellyfin.example.com/' }, places));
		expect(copy.key).toBe('d1:b');
		expect(copy.locate).toEqual({ kind: 'tile', id: 'b', dashboardId: 'd1', dashboardPath: '/media', dashboardName: 'Media', tabId: 't1', folderIds: ['f'] });
	});
	it('the mark and the count say how many', () => {
		expect(alreadyMark(rowPlaces({ url: 'https://jellyfin.example.com/' }, places))).toBe('Already a tile (2)');
		expect(alreadyCountText(1)).toBe('1 is already on your dashboards (left unticked)');
		expect(alreadyCountText(3)).toBe('3 are already on your dashboards (left unticked)');
	});
});
