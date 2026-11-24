import { describe, it, expect } from 'vitest';
import { sameLink, linkKey, tilePlaces, rowPlaces, alreadyPlaces, alreadyMark, alreadyCountText } from './onDashboards';
import type { LayoutDoc } from '$lib/types/layout';

describe('sameLink: normalised links (Task 142)', () => {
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

const tile = (id: string, name: string, url: string) => ({ id, kind: 'tile', type: 'link', name, url, icon: '', openMode: 'newtab', size: 'medium', order: 0 });
const doc = {
	dashboards: [
		{ id: 'd1', name: 'Media', path: '/media', order: 0, tabs: [{ id: 't1', name: 'Main', order: 0, root: { children: [
			tile('a', 'Jellyfin', 'https://jellyfin.example.com/'),
			tile('s', 'Sonarr', 'http://192.0.2.10:8003'),
			{ ...tile('w', 'Wiki', 'http://192.0.2.20:8080/'), awayUrl: 'https://wiki.example.com/' },
			tile('ad', 'NAS admin', 'http://192.0.2.30/admin'),
			{ id: 'f', kind: 'folder', name: 'Boxes', content: { children: [tile('b', 'Jellyfin copy', 'https://JELLYFIN.example.com:443')] } }
		] } }] },
		{ id: 'd2', name: 'Home', path: '/', order: 1, tabs: [{ id: 't2', name: 'Main', order: 0, root: { children: [tile('c', 'NAS', 'http://192.0.2.5:5000/')] } }] }
	]
} as unknown as LayoutDoc;

describe('already on your dashboards', () => {
	const places = tilePlaces(doc);
	// Each tile a row is on, as its mark's list shows it (Task 146): path, then why it matched.
	const where = (r: Parameters<typeof rowPlaces>[0]) => alreadyPlaces(rowPlaces(r, places)).map((p) => p.label);
	it('every tile of every dashboard, tab and folder', () => {
		expect(places.get('https://jellyfin.example.com')?.map((p) => p.tile)).toEqual(['Jellyfin', 'Jellyfin copy']);
	});
	it("a row's link, its other paths and its link by name (same app) are matched, each saying why", () => {
		const row = (suggestedUrl: string, extra: Record<string, unknown> = {}) => ({ suggestedUrl, rawFingerprint: {}, ...extra });
		expect(where(row('https://jellyfin.example.com/'))).toEqual(['Media › Main › Jellyfin – same address', 'Media › Main › Boxes › Jellyfin copy – same address']);
		expect(where(row('http://192.0.2.5:5000'))).toEqual(['Home › Main › NAS – same address']);
		expect(rowPlaces(row('http://192.0.2.6:5000'), places)).toEqual([]);
		expect(where(row('http://192.0.2.5:5000/x', { rawFingerprint: { paths: ['http://192.0.2.5:5000/'] } }))).toEqual(['Home › Main › NAS – another page of the site (/)']);
		// A row as the server sends it after Your domain: its link is the name, its address kept apart.
		const byName = (outcome: string, name = 'films.example.com') => row(`https://${name}/`, {
			domainCheck: { outcome, name, url: `https://${name}/`, addressUrl: 'http://192.0.2.5:5000/' } });
		// Fix round 1 (I1): a tile at the row's address matches the row that now uses the name.
		expect(where(byName('same'))).toEqual(['Home › Main › NAS – same address']);
		// And the reverse: a tile at the name matches, by the same name link.
		// (Its address is a tile too: both copies of Jellyfin and the NAS tile.)
		expect(where(byName('same', 'jellyfin.example.com'))).toEqual([
			'Media › Main › Jellyfin – same name link', 'Media › Main › Boxes › Jellyfin copy – same name link', 'Home › Main › NAS – same address'
		]);
		// A name that answered with a different app is not this row's link; its address still is.
		const other = row('http://192.0.2.9:8096/', { domainCheck: { outcome: 'different', name: 'jellyfin.example.com', url: 'https://jellyfin.example.com/', addressUrl: 'http://192.0.2.9:8096/' } });
		expect(rowPlaces(other, places)).toEqual([]);
	});
	it("fix round 1 (I2): a file row matches a tile at the address its proxy forwards to, and a tile's away link", () => {
		const row = (suggestedUrl: string, fp: Record<string, unknown> = {}) => ({ suggestedUrl, rawFingerprint: fp });
		expect(where(row('https://sonarr.example.com/', { behind: ['192.0.2.10:8003'] }))).toEqual(['Media › Main › Sonarr – the address your proxy sends it to']);
		expect(where(row('https://wiki.example.com/'))).toEqual(["Media › Main › Wiki – its away link"]);
	});
	it('Task 160: a file row matches a tile at the address in the file that showed the same app', () => {
		const row = (suggestedUrl: string, fp: Record<string, unknown> = {}) => ({ suggestedUrl, rawFingerprint: fp });
		expect(where(row('https://sonarr.example.com/', { sameSite: ['192.0.2.10:8003'] }))).toEqual(['Media › Main › Sonarr – its address in your file']);
	});
	it("a match on one of the row's other paths says which path", () => {
		const r = { suggestedUrl: 'http://192.0.2.30/', rawFingerprint: { paths: ['http://192.0.2.30/admin'] } };
		expect(where(r)).toEqual(['Media › Main › NAS admin – another page of the site (/admin)']);
	});
	it('two tiles of one name on one dashboard are two places', () => {
		const twins = { dashboards: [{ id: 'd', name: 'Home', path: '/', order: 0, tabs: [{ id: 't', name: 'Main', order: 0, root: { children: [
			tile('x1', 'NAS', 'http://192.0.2.5/'), tile('x2', 'NAS', 'http://192.0.2.5/')] } }] }] } as unknown as LayoutDoc;
		expect(rowPlaces({ suggestedUrl: 'http://192.0.2.5/' }, tilePlaces(twins)).map((p) => p.tileId)).toEqual(['x1', 'x2']);
	});
	it("each place's Locate goes to the tile: its dashboard, tab and folders (the shared showOnDashboard target)", () => {
		const [, copy] = alreadyPlaces(rowPlaces({ suggestedUrl: 'https://jellyfin.example.com/' }, places));
		expect(copy.key).toBe('d1:b');
		expect(copy.locate).toEqual({ kind: 'tile', id: 'b', dashboardId: 'd1', dashboardPath: '/media', dashboardName: 'Media', tabId: 't1', folderIds: ['f'] });
	});
	it('the mark and the count say how many', () => {
		expect(alreadyMark(rowPlaces({ suggestedUrl: 'https://jellyfin.example.com/' }, places))).toBe('Already a tile (2)');
		expect(alreadyCountText(1)).toBe('1 is already on your dashboards (left unticked)');
		expect(alreadyCountText(3)).toBe('3 are already on your dashboards (left unticked)');
	});
});
