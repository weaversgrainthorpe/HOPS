import { test, expect, type Browser, type Page } from '@playwright/test';
import { spawn, spawnSync, execFileSync, type ChildProcess } from 'node:child_process';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';
import { fileURLToPath } from 'node:url';
import { createHash } from 'node:crypto';
import { createServer, type Server } from 'node:http';
// 3.2's one text-colour rule (self-contained; no app aliases) and 3.1.0's, frozen: only for the
// ACCEPTED differences below.
import { drawnFill } from '../../../frontend/src/lib/utils/colorContrast';
import { deriveFolderColours } from '../../../frontend/src/lib/layout/folderColours';
import { parseHex as parseHex31, textOn31, folderColours31, OUTLINE_31 } from './rule-3.1';
// Which folders draw a tab (B11, B12), which notes are Rounded (B13) and which are square (B14): the app's own rules.
// A tab-level item's box in the candidate's wire form (tabSpan: a tile is its Size's square): the app's own rule too.
import { hasTab, isWideNote, noteShapeOf, tabPositionOf, tabSpan } from '../../../frontend/src/lib/layout/geometry';
// B4's judgment and the served layout it is judged against: pure code, unit-tested (frontend upgradeB4.test.ts).
import { applyServed, servedFolders, judgeB4, type B4Box, type Pixels, type ServedFolder, type ServedSizes } from './b4';
// B16's line, the stylesheet that hides it and its in-page check: written once (b16.ts).
import { EMPTY_TAB_LINE, b16Css, emptyTabDrawn, tabCanvas } from './b16';
import { READ_FORMAT, type NoticeLine, type PictureList, type PictureUsage } from '../../../frontend/src/lib/generated/wire';
// Check database's own words for its states (the Go lists' twins), so "found nothing" is read in the check's terms.
import { BACKUPS_PART, CHECK_OUTCOME, CHECK_PARTS, CHECK_TRIGGERS, PART_STATE, PHYSICAL_STATE, type LineGroup } from '../../../frontend/src/lib/generated/lists';
import { seedSettings } from '../helpers';

// The upgrade proof (3.2 Task 5). Data made by HOPS 2.2.1, 3.0.1 and 3.1.0 is upgraded by the
// candidate (this tree: the store's own tables, read through its wire form) in place, by import and by a
// restore, and every tab of every dashboard
// must draw pixel-identically to what 3.1.0 draws for the same data (3.1.0 is the baseline: it is
// what production runs), but for the listed, explained ACCEPTED differences (ACCEPTED_RULES below,
// each proved to be only a text colour / fill on named items). Chromium only.
//
// Old binaries come from prepare-old.sh, the candidate from build-new.sh. Every process binds
// 127.0.0.1 on its own fresh data folder under ~/dev/hops-upgrade-runs (never /tmp);
// the 3.x builds are -tags dev builds started with --no-lan-multicast; 2.2.1 runs only inside a
// Docker container with --network none (loopback only) and only to seed data. Fixtures are synthetic
// and carry no status checks (asserted before every import).

const HERE = path.dirname(fileURLToPath(import.meta.url));
const REPO = path.resolve(HERE, '../../..');
const DEV = path.join(os.homedir(), 'dev');
const BIN_DIR = path.join(DEV, 'hops-upgrade-wt/bin');
const BIN = {
	'3.0.1': path.join(BIN_DIR, 'hops-v3.0.1'),
	'3.1.0': path.join(BIN_DIR, 'hops-v3.1.0'),
	new: path.join(BIN_DIR, 'hops-new'),
	'2.2.1': path.join(DEV, 'hops-upgrade-cache/v2.2.1/hops-linux-amd64')
} as const;
// One folder per `npm run test:upgrade`, named by the config (so a worker restarted after a
// failed test keeps using it); the config removes the previous runs' folders.
const RUN = process.env.HOPS_UPGRADE_RUN ?? '';
if (!RUN.startsWith(path.join(DEV, 'hops-upgrade-runs') + '/')) throw new Error('run through playwright.upgrade.config.ts (npm run test:upgrade)');
const PORT = 18380;
const BASE = `http://127.0.0.1:${PORT}`;
const WIDTHS = [1920, 1280, 1024];
const HEIGHT = 1080;
/** Captures of one tab before it is declared never stable (the test then fails). */
const MAX_CAPTURES = 10;
const PASSWORD_OLD = 'admin';
const PASSWORD = 'TestPass123!';
const FIX_V3 = path.join(HERE, 'fixtures/v3-layouts.json');
const FIX_V2 = path.join(HERE, 'fixtures/v2-layouts.json');
const FIX_BELOW = path.join(HERE, 'fixtures/below-one-item.json');
/**
 * The boxes of FIX_BELOW as served, in 3.1's 24-column cells: below one item (an old save; an import
 * enlarges such a box, so the proof serves them smaller, the same data to both builds).
 */
const BELOW_ONE_ITEM: Record<string, { w: number; h: number }> = {
	'bo-a': { w: 1, h: 1 }, 'bo-b': { w: 2, h: 2 }, 'bo-c': { w: 1, h: 3 }, 'bo-d': { w: 2, h: 1 }
};

type Which = keyof typeof BIN;

// ---------------------------------------------------------------- processes

let running: { child: ChildProcess; log: string; which: Exclude<Which, '2.2.1'> } | null = null;

function seedPort(dir: string) {
	fs.mkdirSync(dir, { recursive: true });
	seedSettings(path.join(dir, 'hops.db'), { 'server.port': String(PORT) });
}

/** Start a 3.x build (old or candidate) on dir; checks /api/version names the build expected. */
async function start(which: Exclude<Which, '2.2.1'>, dir: string, label: string): Promise<void> {
	if (running) throw new Error('a HOPS process is already running');
	// Nothing may already answer on the port (a HOPS left from a killed run would stand in for this one).
	const stale = await fetch(`${BASE}/api/health`).then((r) => `HTTP ${r.status}`, () => '');
	if (stale) throw new Error(`something already answers on ${BASE} (${stale}) before ${which} starts: stop it first (a HOPS left from an earlier run?)`);
	const log = path.join(RUN, `${label}.log`);
	const out = fs.openSync(log, 'a');
	// The candidate (3.2) adds its sample, whose Tiles tab checks a few public sites: --status-loopback-only
	// keeps a test run from looking any of them up (the older builds have no such flag, and no such tiles).
	const args = ['--data', dir, '--host', '127.0.0.1', '--no-lan-multicast', ...(which === 'new' ? ['--status-loopback-only'] : [])];
	const child = spawn(BIN[which], args, { stdio: ['ignore', out, out] });
	fs.closeSync(out);
	running = { child, log, which };
	const deadline = Date.now() + 30_000;
	for (;;) {
		if (child.exitCode !== null || child.signalCode !== null) throw new Error(`${which} on ${dir} exited (${child.exitCode ?? child.signalCode}); see ${log}`);
		try {
			if ((await fetch(`${BASE}/api/health`)).ok) break;
		} catch { /* not up yet */ }
		if (Date.now() > deadline) throw new Error(`${which} did not start; see ${log}`);
		await new Promise((r) => setTimeout(r, 150));
	}
	// The process that answered is the one just started: alive, and the owner of the listening socket.
	expect(child.exitCode === null && child.signalCode === null, `${which} is still running after its health check`).toBe(true);
	const ss = spawnSync('ss', ['-ltnpH', `sport = :${PORT}`], { encoding: 'utf8' });
	expect(ss.stdout, `${BASE} is served by the ${which} process just started (pid ${child.pid})`).toContain(`pid=${child.pid},`);
	const v = (await (await fetch(`${BASE}/api/version`)).json()) as { version: string };
	if (which !== 'new') {
		expect(v.version, `the ${which} binary reports its version`).toBe(which);
	} else {
		// The candidate's version number is not bumped yet: it is told apart by serving the store's own wire form
		// (GET /api/config carries its format number and no layout version; old 3.x serve their layout version 2
		// document) and by its binary's build commit, checked in beforeAll against HEAD.
		expect(v.version, 'the candidate is a 3.x build').toMatch(/^3\./);
		const cfg = (await (await fetch(`${BASE}/api/config`)).json()) as { format?: number; layoutVersion?: number };
		expect(cfg.format, `the candidate serves the store's wire form (format ${READ_FORMAT})`).toBe(READ_FORMAT);
		expect(cfg.layoutVersion, 'the candidate serves no layout document').toBeUndefined();
	}
}

async function stop(): Promise<void> {
	const r = running;
	running = null;
	const gone = () => r!.child.exitCode !== null || r!.child.signalCode !== null;
	if (!r || gone()) return;
	const exited = new Promise((res) => r.child.once('exit', res));
	r.child.kill('SIGTERM');
	const timer = setTimeout(() => {
		if (!gone()) {
			console.log(`[upgrade] WARNING: HOPS (pid ${r.child.pid}) ignored SIGTERM for 10 s; sending SIGKILL (see ${r.log})`);
			r.child.kill('SIGKILL');
		}
	}, 10_000);
	await exited;
	clearTimeout(timer);
}

/** Remove a file or folder (and what is in it) left by an earlier, failed attempt; nothing there is nothing to do. */
function removeIfThere(p: string) {
	if (fs.existsSync(p)) fs.rmSync(p, { recursive: true });
}

function copyDir(from: string, to: string) {
	fs.cpSync(from, to, { recursive: true, errorOnExist: true, force: false });
}

// ---------------------------------------------------------------- API

class Api {
	private cookies = new Map<string, string>();
	private keep(res: Response) {
		for (const c of res.headers.getSetCookie()) {
			const [kv] = c.split(';');
			const i = kv.indexOf('=');
			this.cookies.set(kv.slice(0, i), kv.slice(i + 1));
		}
	}
	async call(method: string, p: string, body?: BodyInit, json = false): Promise<Response> {
		const headers: Record<string, string> = { Cookie: [...this.cookies].map(([k, v]) => `${k}=${v}`).join('; ') };
		if (this.cookies.has('hops_csrf')) headers['X-CSRF-Token'] = this.cookies.get('hops_csrf')!;
		if (json) headers['Content-Type'] = 'application/json';
		const res = await fetch(BASE + p, { method, headers, body });
		this.keep(res);
		return res;
	}
	async ok(method: string, p: string, body?: BodyInit, json = false): Promise<any> {
		const res = await this.call(method, p, body, json);
		const text = await res.text();
		if (!res.ok) throw new Error(`${method} ${p}: ${res.status} ${text.slice(0, 600)}`);
		return text ? JSON.parse(text) : null;
	}
	/** Sign in; a fresh install's admin/admin is changed to PASSWORD (as the first-run modal forces). */
	static async signIn(): Promise<Api> {
		const api = new Api();
		let res = await api.call('POST', '/api/auth/login', JSON.stringify({ username: 'admin', password: PASSWORD }), true);
		if (res.status === 401) {
			res = await api.call('POST', '/api/auth/login', JSON.stringify({ username: 'admin', password: PASSWORD_OLD }), true);
			if (!res.ok) throw new Error(`login failed: ${res.status} ${await res.text()}`);
			const body = (await res.json()) as { mustChangePassword?: boolean };
			if (body.mustChangePassword) {
				await api.ok('POST', '/api/auth/change-password', JSON.stringify({ oldPassword: PASSWORD_OLD, newPassword: PASSWORD }), true);
			}
		} else if (!res.ok) {
			throw new Error(`login failed: ${res.status} ${await res.text()}`);
		}
		return api;
	}
	async importFile(file: string): Promise<Response> {
		const form = new FormData();
		form.append('file', new Blob([fs.readFileSync(file)], { type: 'application/json' }), path.basename(file));
		return this.call('POST', '/api/config/import', form);
	}
	/** Every dashboard, as the build running exports them: 3.x's full export (layout version 2), or the candidate's
	 *  own "hops" file (GET /api/config/export?scope=dashboards, as its Settings › Export makes it). */
	async exportFull(to: string): Promise<any> {
		const res = await this.call('GET', running?.which === 'new' ? '/api/config/export?scope=dashboards' : '/api/config/export');
		const text = await res.text();
		if (!res.ok) throw new Error(`export: ${res.status} ${text.slice(0, 600)}`);
		fs.writeFileSync(to, text);
		return JSON.parse(text);
	}
	async backups(): Promise<{ name: string; pinned: boolean }[]> {
		return (await this.ok('GET', '/api/backups')).backups;
	}
}

/** The candidate's export: its own "hops" file, version 1 (store.ExportFormat, ExportVersion), not a layout document. */
function expectOwnExport(doc: any, what: string): void {
	expect([doc.format, doc.version, doc.config], what).toEqual(['hops', 1, undefined]);
}

/** A report's line with the heading it is under ("Backups: HOPS keeps …"); one that names its dashboard needs none. */
function lineWords(l: { topic?: string; text: string }): string {
	expect(l.topic, `the report's line has a heading: ${l.text}`).toBeTruthy();
	return l.topic === 'Dashboards' && l.text.startsWith('Dashboard "') ? l.text : `${l.topic}: ${l.text}`;
}

/** The lines of the candidate's upgrade report, as its notice carries them (Settings › Global settings, "Show the report"). */
async function upgradeLines(api: Api): Promise<string[]> {
	const cfg = await api.ok('GET', '/api/config');
	const n = (cfg.notices ?? []).filter((x: { kind?: string }) => x.kind === 'upgrade-changes');
	expect(n.length, 'the candidate has one upgrade report').toBe(1);
	return (n[0].lines as NoticeLine[]).map(lineWords);
}

/** A browser signed in to the running HOPS as the admin; any request that leaves 127.0.0.1 is aborted and fails the test. */
async function adminPage(browser: Browser): Promise<{ page: Page; done: () => Promise<void> }> {
	const ctx = await browser.newContext({ baseURL: BASE, viewport: { width: 1280, height: 900 }, serviceWorkers: 'block' });
	const outside: string[] = [];
	await ctx.route('**/*', (route) => {
		const u = new URL(route.request().url());
		if ((u.protocol === 'http:' || u.protocol === 'https:') && u.hostname !== '127.0.0.1') {
			outside.push(u.href);
			return route.abort();
		}
		return route.continue();
	});
	const page = await ctx.newPage();
	const login = await page.request.post(`${BASE}/api/auth/login`, { data: { password: PASSWORD } });
	expect(login.ok(), await login.text()).toBe(true);
	return { page, done: async () => { await ctx.close(); expect(outside, 'no request left 127.0.0.1').toEqual([]); } };
}

/** Every fixture must be free of status checks: assert it before any import. */
// 2.2.1's own built-in Sample (a fresh 2.2.1 install has it, as 3.x has its Sample) links these
// public sites; it travels in 2.2.1's export. Nothing contacts them: no status checks, no icon URLs.
// Task 195 (owner, 2026-11-27: "Yes, add it"): each fixture holds one outside icon (on a tab, so no canvas
// capture shows it) at an address nothing listens on: the candidate removes it and lists it, once.
const OUTSIDE_ICON = 'http://127.0.0.1:1/upgrade-195.png';

/** The candidate removed the fixture's outside icon on the upgrade: one list, with that address, and its report says so. */
async function expectOutsideIconRemoved(api: Api, label: string): Promise<void> {
	const list = await api.ok('GET', '/api/pictures/removed');
	const recs = (list.records as { id: number; event: string; rows: { address: string; reason: string }[] }[]).filter((r) => r.rows.some((x) => x.address === OUTSIDE_ICON));
	expect(recs.map((r) => r.event), `${label}: one list of removed pictures holds the outside icon`).toEqual(['upgrade']);
	expect(recs[0].rows.find((x) => x.address === OUTSIDE_ICON)!.reason, `${label}: removed because nothing answered`).toBe('unreached');
	// Round 29: the upgrade's one report tells it (picturesRemoved) and links to the list; no notice of its own.
	const cfg = await api.ok('GET', '/api/config');
	const n = (cfg.notices ?? []).filter((x: { kind?: string }) => x.kind === 'upgrade-changes');
	expect(n.map((x: { picturesRemoved?: boolean; link?: { href?: string } }) => [x.picturesRemoved, x.link?.href]), `${label}: the upgrade's one report says pictures were removed and links to the list`)
		.toEqual([[true, '/settings/database/removed-pictures']]);
	result(`${label}: the outside icon ${OUTSIDE_ICON} was removed and listed once (Task 195)`);
}

/** The listing fixtures' picture at another website that answers (servePicture, on this computer only): copied in. */
const COPIED_ICON = 'http://127.0.0.1:18381/upgrade-copied.png';

const V2_SAMPLE_HOSTS = ['developer.mozilla.org', 'github.com', 'google.com', 'netflix.com', 'spotify.com', 'stackoverflow.com', 'youtube.com'];

/** No status checks anywhere; hosts only .invalid / .example.lan (plus, in 2.2.1's export, its Sample's). */
function assertNoStatusChecks(file: string, allowHosts: string[] = []) {
	const found: string[] = [];
	const walk = (v: unknown, at: string) => {
		if (Array.isArray(v)) v.forEach((x, i) => walk(x, `${at}[${i}]`));
		else if (v && typeof v === 'object') {
			for (const [k, x] of Object.entries(v)) {
				if (k === 'statusCheck' || k === 'showStatus') found.push(`${at}.${k}`);
				if (k === 'statusChecksEnabled' && x !== false) found.push(`${at}.${k}=${JSON.stringify(x)}`);
				walk(x, `${at}.${k}`);
			}
		}
	};
	walk(JSON.parse(fs.readFileSync(file, 'utf8')), path.basename(file));
	expect(found, `${file} must carry no status checks`).toEqual([]);
	// Task 195: the one outside icon is at an address nothing answers on this computer (no network); every
	// other address must be one nothing can fetch.
	// The listing fixtures' picture that is copied in is served by this test on this computer only (servePicture).
	const text = fs.readFileSync(file, 'utf8').split(OUTSIDE_ICON).join('').split(COPIED_ICON).join('');
	const hosts = [...text.matchAll(/https?:\/\/([^/"]+)/g)].map((m) => m[1]);
	const bad = hosts.filter((h) => !h.endsWith('.invalid') && !h.endsWith('.example.lan') && !allowHosts.includes(h));
	expect(text, `${file} has no icon URLs to fetch`).not.toMatch(/"iconUrl":\s*"https?:/);
	expect(bad, `${file} uses only .invalid / .example.lan hosts`).toEqual([]);
}

async function importOk(api: Api, file: string, candidate = false): Promise<any> {
	assertNoStatusChecks(file, /(^|-)export-2\.2\.1\.json$/.test(path.basename(file)) ? V2_SAMPLE_HOSTS : []);
	const res = await api.importFile(file);
	const text = await res.text();
	expect(res.status, `import of ${path.basename(file)}: ${text.slice(0, 600)}`).toBe(200);
	const body = JSON.parse(text);
	// Nothing enlarged or skipped silently: either would change what is drawn. The candidate may enlarge a
	// folder below the 3.2 minimum (B3), said in the import result: each such line is kept (b3Enlarged)
	// and must match a folder b3Restore finds made bigger; nothing else may be enlarged.
	const enlarged: string[] = body.foldersEnlarged ?? [];
	const b3 = candidate ? enlarged.filter((l) => /^Dashboard ".*": the folder ".*" was slightly too (small|narrow|short) for HOPS 3\.2, so it is now a little (bigger|wider|taller)(, and .* moved down to make room)?\. Nothing was lost\./.test(l)) : [];
	expect(enlarged.filter((l) => !b3.includes(l)), 'no folder enlarged on import (but B3, by the candidate)').toEqual([]);
	body.b3Enlarged = b3.map((l) => /: the folder "(.*)" was slightly too (?:small|narrow|short) for HOPS 3\.2/.exec(l)![1]);
	for (const l of b3) result(`B3 import: ${l}`);
	return body;
}

// ---------------------------------------------------------------- screenshots

/** A capture, and the tab-level items' boxes as drawn on its canvas (relative to it, px; B4's check). */
interface Shot { key: string; png: Buffer; rects?: Record<string, ItemBox>; /** B5: the capture before any mask (each comparison masks it afresh). */ raw?: Buffer; /** B8: the capture as taken (every comparison masks from it afresh). */ orig?: Buffer; /** B9: a preset picture is drawn on this tab (a page, tab or folder background). */ presetBg?: boolean; /** B3 (restored pass only): items below a grown B3 folder, masked; left out of B4's judgment. */ b3Below?: Set<string>; /** B5: this comparison masks a 3.1 page bar that spills past its box (anti-aliasing allowance on). */ b5Spill?: boolean }
/** A tab-level item as drawn (canvas px); a folder also has the height of its bottom chrome (from the bottom
 *  of its body's content — the top of its page bar if it has one — to its bottom edge) and the ids drawn
 *  on its page, in order. */
type ItemBox = B4Box & { /** What it draws, position aside: its text, its icons' paths and its pictures (B3's masked items). */ content?: string; /** B8: each closed folder's preview in it (relative to the item; it and everything in it that paints). */ previews?: { x: number; y: number; w: number; h: number }[]; /** B12: each folder tab in it (an open folder's, a minimised folder's), its drawn outline included (relative to the item), and its name. */ tabs?: { x: number; y: number; w: number; h: number; text: string }[]; chrome?: number; bar?: { x: number; y: number; w: number; h: number }; /** B6: the item and everything in it that paints. */ drawn?: { x: number; y: number; w: number; h: number } };

/**
 * The sample dashboards 3.2 adds (or a fresh 3.2 install seeds): Sample and Admin tools, by their ids (with
 * the -N suffix the add gives on an id clash). 3.1.0 has neither, so the proof compares everything else and
 * checks them on their own (expectSampleAddedOnce).
 */
const ADDED_SAMPLE = /^(sample-3-2|admin-tools-3-2)(-\d+)?$/;
/** Dashboards a build had before an import (its own fresh-install sample): left out of the comparison. */
let skipIds = new Set<string>();
const compared = (d: { id: string }) => !ADDED_SAMPLE.test(d.id) && !skipIds.has(d.id);

/**
 * The upgrade report's line that says HOPS added the 3.2 Sample and Admin tools (store sampleAddedLine, worded by
 * sampleplace.SampleAddedWords), as the page shows it under Settings › Global settings, "Show the report".
 */
const SAMPLE_ADDED_LINE = 'Dashboards: HOPS added 2 dashboards: "Sample 3.2", a tour of what HOPS 3.2.0 can do, and "Admin tools 3.2", ' +
	'which only you see when signed in. To change or delete them: Settings › Dashboards. Nothing else to do';
/** Any words of the candidate's that say HOPS added the Sample (a report's line, or a notice of its own). */
const SAMPLE_ADDED_WORDS = /HOPS added .*"Sample 3\.2"/;

/**
 * On the candidate: the 3.2 sample pair is there exactly once, and what says so.
 * - `upgrade`: its upgrade report (one, as the page shows it) says HOPS added them, in one line, once;
 * - `second start`: still that one report with that one line (a second start adds the Sample again nowhere, and no
 *   second report);
 * - `fresh`: a new install's own Sample, which nothing announces (no line or notice says HOPS added it).
 */
async function expectSampleAddedOnce(api: Api, label: string, said: 'upgrade' | 'second start' | 'fresh'): Promise<void> {
	const cfg = (await (await api.call('GET', '/api/config')).json()) as any;
	const added = (cfg.dashboards ?? []).filter((d: any) => ADDED_SAMPLE.test(d.id));
	expect(added.map((d: any) => d.name.replace(/ \(\d+\)$/, '')), `${label}: the 3.2 Sample and Admin tools, once`).toEqual(['Sample 3.2', 'Admin tools 3.2']);
	expect(added[1].adminOnly, `${label}: Admin tools is Admin only`).toBe(true);
	const words = (cfg.notices ?? []).flatMap((n: { text?: string; lines?: { text: string }[] }) => [n.text ?? '', ...(n.lines ?? []).map((l) => l.text)]);
	if (said === 'fresh') {
		expect(words.filter((w: string) => SAMPLE_ADDED_WORDS.test(w)), `${label}: nothing says HOPS added the Sample`).toEqual([]);
		return;
	}
	const lines = await upgradeLines(api);
	expect(lines.filter((l) => SAMPLE_ADDED_WORDS.test(l)), `${label}: the upgrade's report says HOPS added the Sample, in one line`).toEqual([expect.stringMatching(/^Dashboards: HOPS added /)]);
	expect(lines.find((l) => SAMPLE_ADDED_WORDS.test(l))!.startsWith(SAMPLE_ADDED_LINE), `${label}: in its words`).toBe(true);
	expect(words.filter((w: string) => SAMPLE_ADDED_WORDS.test(w)), `${label}: said there only, once`).toHaveLength(1);
}

// ---------------------------------------------------------------- what each build serves
//
// Each build is read in the form it serves, never one rebuilt as the other (no standing adapter):
// - 3.1.0 (and 3.0.1) serve their layout document: tabs drawn by `order`, a tab's `root.children` in `root.columns`
//   (24) cells, an item's `kind` tile or folder with its `type` (link, note, sshScript), a folder's `display` and
//   `content.children`, a note's `shape`, `icon` and `iconUrl`.
// - The candidate serves the store's wire form (format READ_FORMAT): tabs in their order, a tab's `items` in 48-column
//   cells, an item's `kind` link, note, script or folder, a folder's `folder.open` and `folder.items`, a note's
//   `note.shape`, one `icon`; a tile's placement is only its corner (its box is its Size's square: the app's tabSpan).
// What the screenshots need (tabs, item counts, boxes, kinds, which items) is read from each in its own terms.
type Form = 'layout' | 'wire';
interface ServedDashboard { id: string; name: string; path: string; revision?: number; tabs: any[] }

/**
 * The compared dashboards of the running build, by path, each with its tabs in the order the page draws them, and the
 * form they were read in (checked against the build that runs: the candidate serves the wire form, an older one its
 * layout document). `change`: applied to each answer as read (servedBoxes: the restored pass's served layout).
 */
async function readServed(change?: (json: unknown) => void): Promise<{ form: Form; dashboards: ServedDashboard[] }> {
	const read = async (p: string) => {
		const res = await new Api().call('GET', p);
		if (!res.ok) throw new Error(`GET ${p}: ${res.status} ${(await res.text()).slice(0, 300)}`);
		const json = (await res.json()) as any;
		change?.(json);
		return json;
	};
	const cfg = await read('/api/config');
	const form: Form = running?.which === 'new' ? 'wire' : 'layout';
	if (form === 'wire') expect(cfg.format, `the candidate's /api/config is the wire form (format ${READ_FORMAT})`).toBe(READ_FORMAT);
	else expect([cfg.format, cfg.layoutVersion], `${running?.which}'s /api/config is its layout document (layout version 2)`).toEqual([undefined, 2]);
	const out: ServedDashboard[] = [];
	for (const d of cfg.dashboards ?? []) {
		if (!compared(d)) continue;
		let tabs = d.tabs;
		if (!tabs) {
			// An index entry: read the whole dashboard (3.1.0 answers the dashboard; the candidate `{format, dashboard}`).
			const full = await read(`/api/config/dashboard/${encodeURIComponent(d.id)}`);
			tabs = form === 'wire' ? full.dashboard?.tabs : full.tabs;
		}
		if (!Array.isArray(tabs)) throw new Error(`dashboard ${d.id}: no tabs readable`);
		// 3.1.0 draws its tabs by `order`; the candidate's are in their order.
		const ordered = form === 'wire' ? [...tabs] : [...tabs].sort((a: any, b: any) => a.order - b.order);
		for (const t of ordered) tabItems(form, t, `dashboard ${d.id} tab ${t.id}`);
		out.push({ id: d.id, name: d.name, path: d.path, revision: d.revision, tabs: ordered });
	}
	out.sort((a, b) => a.path.localeCompare(b.path));
	return { form, dashboards: out };
}

/** A tab's tab-level items: 3.1.0's `root.children` (24 columns, the only grid it has), the candidate's `items`. */
function tabItems(form: Form, t: any, where = `tab ${t?.id}`): any[] {
	if (form === 'wire') {
		if (!Array.isArray(t?.items)) throw new Error(`${where}: no items in the candidate's wire form`);
		return t.items;
	}
	if (!Array.isArray(t?.root?.children)) throw new Error(`${where}: no root.children in ${running?.which}'s layout document`);
	if (t.root.columns !== 24) throw new Error(`${where}: ${running?.which}'s tab has ${t.root.columns} columns, not 3.1's 24`);
	return t.root.children;
}

/** A folder's own items: 3.1.0's `content.children`, the candidate's `folder.items`. */
const folderItems = (form: Form, n: any): any[] => (form === 'wire' ? n?.folder?.items : n?.content?.children) ?? [];

/** An item's kind in the candidate's words (link, note, script, folder): 3.1.0's kind and type read by the upgrade's own rule (configdoc ItemKindOf). */
function kindOf(form: Form, n: any): string {
	if (form === 'wire') return n?.kind;
	if (n?.kind === 'folder') return 'folder';
	if (n?.type === 'note') return 'note';
	if (n?.type === 'sshScript') return 'script';
	return 'link';
}

/** A folder drawn open: 3.1.0's `display` not collapsed, the candidate's `folder.open`. */
const isOpenFolder = (form: Form, n: any): boolean => (form === 'wire' ? n?.folder?.open === true : n?.display !== 'collapsed');

/** A tab-level item's box in 48-column cells: 3.1.0's 24-column placement doubled, the candidate's by the app's own rule (tabSpan). */
function boxOf48(form: Form, n: any): { x: number; y: number; w: number; h: number } | null {
	const p = n?.placement;
	if (!p || typeof p.x !== 'number' || typeof p.y !== 'number') return null;
	if (form === 'wire') return { x: p.x, y: p.y, ...tabSpan(n) };
	return { x: p.x * 2, y: p.y * 2, w: (p.w ?? 1) * 2, h: (p.h ?? 1) * 2 };
}

/** The dashboards and their tabs, read the way the page reads them. */
type TabInfo = { id: string; name: string; items: number };
async function listTabs(): Promise<{ path: string; id: string; tabs: TabInfo[] }[]> {
	const { form, dashboards } = await readServed();
	return dashboards.map((d) => ({
		path: d.path, id: d.id,
		tabs: d.tabs.map((t: any) => ({ id: t.id, name: t.name, items: tabItems(form, t).length }))
	}));
}

async function settle(page: Page) {
	await page.waitForLoadState('networkidle');
	await page.evaluate(async () => {
		await document.fonts.ready;
		await Promise.all([...document.images].map((i) => (i.complete ? null : i.decode().catch(() => null))));
	});
	await page.waitForLoadState('networkidle');
	// Let every finite animation or transition run to its end (a background's crossfade-in on load
	// runs even with reduced motion): the screenshot is of the settled page, never mid-fade.
	await page.evaluate(() => Promise.all(document.getAnimations()
		.filter((a) => a.effect?.getComputedTiming().iterations !== Infinity)
		.map((a) => a.finished.catch(() => null))));
	// Two frames so anything a load triggered is painted.
	await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
}

/** Screenshot every tab of every dashboard of the running HOPS at every width (logged out, as a viewer). */
async function shootAll(
	browser: Browser, label: string, restoreCss?: string, verify?: Accepted[], served?: ServedSizes,
	restorePlaces?: Places
): Promise<{ shots: Shot[]; layout: string }> {
	const verified = new Set<string>();
	/** B11: a listed bar where its spacer gave way (too narrow for it, by the app's own rule), per width. */
	const gaveWay = new Map<string, string[]>();
	const wrong: string[] = [];
	const unstable: string[] = [];
	let noPixels = 0;
	if (running?.which !== 'new') result(`B7: ${label}: drawn with ${B7_CSS} added (3.2 keeps the scrollbar's room)`);
	const dashboards = await listTabs();
	expect(dashboards.length, `${label}: at least one dashboard`).toBeGreaterThan(0);
	const shots: Shot[] = [];
	for (const vw of WIDTHS) {
		const ctx = await browser.newContext({
			baseURL: BASE, viewport: { width: vw, height: HEIGHT }, deviceScaleFactor: 1,
			reducedMotion: 'reduce', serviceWorkers: 'block', colorScheme: 'dark', locale: 'en-GB', timezoneId: 'Europe/London'
		});
		// Nothing outside 127.0.0.1 is ever contacted: any other request is aborted and fails the test.
		const outside: string[] = [];
		await ctx.route('**/*', (route) => {
			const u = new URL(route.request().url());
			if ((u.protocol === 'http:' || u.protocol === 'https:') && u.hostname !== '127.0.0.1') {
				outside.push(u.href);
				return route.abort();
			}
			return route.continue();
		});
		if (served || (restorePlaces && Object.keys(restorePlaces).length)) {
			// One route for both (a second would never see the first's body): the listed boxes served at these
			// sizes (3.1's cells; doubled for a 48-column tab), to both builds alike; and, for B3's check only,
			// the items B3 moved served at their 3.1 placements (doubled), by dashboard path, tab and index.
			await ctx.route(/\/api\/config/, async (route) => {
				if (route.request().method() !== 'GET') return route.continue();
				const res = await route.fetch();
				const json = await res.json();
				// The one helper B4's expected sizes go through too (servedBoxes): they can't drift apart.
				applyServed(json, served, restorePlaces);
				await route.fulfill({ response: res, json });
			});
		}
		if (running?.which !== 'new') {
			// B7: 3.2 always keeps the page's scrollbar room (Task 38); 3.1 drawn with the same room, so both
			// lay out the tab on the same width. Only that one declaration, and only on the older build.
			await ctx.addInitScript((css) => {
				const add = () => { const st = document.createElement('style'); st.dataset.upgradeB7 = ''; st.textContent = css; document.head.appendChild(st); };
				if (document.head) add(); else document.addEventListener('DOMContentLoaded', add);
			}, B7_CSS);
		}
		if (restoreCss) {
			// The accepted-difference check only: 3.1.0's colours forced on the listed items (acceptedRestore).
			await ctx.addInitScript((css) => {
				const add = () => { const st = document.createElement('style'); st.dataset.upgradeRestore = ''; st.textContent = css; document.head.appendChild(st); };
				if (document.head) add(); else document.addEventListener('DOMContentLoaded', add);
			}, restoreCss);
		}
		const page = await ctx.newPage();
		const errors: string[] = [];
		page.on('pageerror', (e) => errors.push(String(e)));
		for (const d of dashboards) {
			await page.goto(d.path);
			await settle(page);
			for (const t of d.tabs) {
				const btn = page.locator(`[data-tab-button="${t.id}"]`);
				if (await btn.count()) await btn.click();
				const canvas = page.locator(`.tab-canvas[data-tab-id="${t.id}"]`);
				await expect(page.locator('[role="tab"][aria-selected="true"]'), `${label}: ${d.path} tab ${t.name} selected`).toHaveText(t.name);
				await canvas.waitFor({ state: 'attached' });
				await settle(page);
				await page.mouse.move(0, 0);
				const box = await canvas.boundingBox();
				// The canvas draws exactly the tab's top-level items (distinct node ids not inside another node).
				const drawn = await canvas.evaluate((el) => new Set([...el.querySelectorAll('[data-node-id]')]
					.filter((n) => { const up = n.parentElement?.closest('[data-node-id]'); return !up || !el.contains(up); })
					.map((n) => n.getAttribute('data-node-id'))).size);
				if (!box || box.width < 1 || box.height < 1) {
					// A zero-size canvas has nothing to screenshot: allowed only for a tab the config says is empty.
					expect(t.items, `${label}: ${d.path} ${t.name} at ${vw}px draws a zero-size canvas, so its config must be empty`).toBe(0);
					noPixels++;
					shots.push({ key: `${d.path}|${t.name}|${vw}`, png: Buffer.from(`no pixels: empty tab, canvas box ${JSON.stringify(box)}`) });
					continue;
				}
				expect(drawn, `${label}: ${d.path} ${t.name} at ${vw}px draws all ${t.items} top-level items`).toBe(t.items);
				// Capture at scroll 0 from the full page: an element screenshot of a canvas taller than the
				// viewport scrolls it under the sticky top bar, which then covers the canvas's first rows.
				await page.evaluate(() => window.scrollTo(0, 0));
				await settle(page);
				const at = await canvas.evaluate((el) => {
					const r = el.getBoundingClientRect();
					const navBottom = Math.max(0, ...[...document.querySelectorAll('nav, [role="navigation"]')].filter((n) => !el.contains(n)).map((n) => n.getBoundingClientRect().bottom));
					return { x: r.left + scrollX, y: r.top + scrollY, w: r.width, h: r.height, navBottom };
				});
				expect(at.navBottom, `${label}: ${d.path} ${t.name}: the top bar does not cover the canvas`).toBeLessThanOrEqual(at.y);
				// A stable capture, as toHaveScreenshot takes one: repeat until two in a row are identical
				// (at most MAX_CAPTURES, logged when more than two were needed). This only waits; the
				// comparison with the baseline below stays byte-exact.
				// A page that never settles fails here, naming the tab (a time-varying element is reported, never hidden).
				const grab = () => page.screenshot({ fullPage: true, clip: { x: at.x, y: at.y, width: at.w, height: at.h }, animations: 'disabled', caret: 'hide' });
				let png = await grab();
				let tries = 1;
				for (;;) {
					await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
					const again = await grab();
					tries++;
					if (again.equals(png)) break;
					png = again;
					if (tries >= MAX_CAPTURES) throw new Error(`${label}: ${d.path} ${t.name} at ${vw}px never drew the same twice in ${tries} captures (something on it keeps changing)`);
				}
				if (tries > 2) unstable.push(`${label}: ${d.path}|${t.name}|${vw} settled after ${tries} captures`);
				const rects = await canvas.evaluate((el) => {
					const c = el.getBoundingClientRect();
					type Box = { x: number; y: number; w: number; h: number };
					const out: Record<string, Box & { content?: string; previews?: Box[]; tabs?: (Box & { text: string })[]; chrome?: number; kids?: string[]; bar?: Box; barBox?: Box; drawn?: Box; head?: number; inside?: Record<string, Box & { open?: boolean; paged?: boolean }>; notes?: string; marker?: Box; name?: Box }> = {};
					for (const n of el.querySelectorAll('[data-node-id]')) {
						const up = n.parentElement?.closest('[data-node-id]');
						if (up && el.contains(up)) continue;
						const r = n.getBoundingClientRect();
						const box: (typeof out)[string] = { x: r.left - c.left, y: r.top - c.top, w: r.width, h: r.height };
						box.content = [(n as HTMLElement).innerText.replace(/\s+/g, ' ').trim(),
							...[...n.querySelectorAll('svg path')].map((e) => e.getAttribute('d') ?? ''),
							...[...n.querySelectorAll('img')].map((e) => e.getAttribute('src') ?? '')].join(' | ');
						// B8: every closed folder's preview in this item (a closed folder at the tab level or inside an
						// open folder), as drawn: the preview and everything in it that paints, relative to the item.
						const pv = [...n.querySelectorAll('.preview-wrap')].map((w) => [w, ...w.querySelectorAll('*')].map((e) => e.getBoundingClientRect()).filter((q) => q.width > 0 && q.height > 0)).filter((rs) => rs.length);
						if (pv.length) box.previews = pv.map((rs) => {
							const l = Math.min(...rs.map((q) => q.left)), t = Math.min(...rs.map((q) => q.top));
							return { x: l - r.left, y: t - r.top, w: Math.max(...rs.map((q) => q.right)) - l, h: Math.max(...rs.map((q) => q.bottom)) - t };
						});
						// B12: every folder tab in this item (an open folder's tab, a minimised folder's small tab; never a
						// tab of a folder open in place), as drawn: its label box (.shape-tab), widened each side by its
						// outline's slanted side (folderShapePaths silhouettePath: clamp(0.75 x its height, 3, 14) px) and
						// down by half its shape's stroke (the outline's line along the body's top), relative to the item.
						const tb = [...n.querySelectorAll('.shape-tab:not(.nested-tab)')].map((t) => {
							const q = t.getBoundingClientRect();
							const host = t.parentElement?.classList.contains('folder-header') ? t.parentElement.parentElement : t.parentElement;
							const shape = host?.querySelector(':scope > .folder-shape');
							const strokes = [...(shape?.querySelectorAll('.shape-svg path[stroke-width]') ?? [])].map((p) => Number(p.getAttribute('stroke-width')) || 0)
								.concat(shape?.querySelector('.edge-svg path') ? [1] : []);
							const slant = Math.min(14, Math.max(3, 0.75 * q.height));
							return { x: q.left - slant - r.left, y: q.top - r.top, w: q.width + 2 * slant, h: q.height + Math.max(0, ...strokes) / 2, text: (t as HTMLElement).innerText.replace(/\s+/g, ' ').trim() };
						}).filter((t) => t.w > 0 && t.h > 0);
						if (tb.length) box.tabs = tb;
						const body = n.querySelector(':scope > .folder-body') as HTMLElement | null;
						if (body) {
							const bar = body.querySelector('.page-bar');
							const cs = getComputedStyle(body);
							const end = bar ? bar.getBoundingClientRect().top
								: body.getBoundingClientRect().bottom - parseFloat(cs.paddingBottom) - parseFloat(cs.borderBottomWidth);
							box.chrome = r.bottom - end;
							// B5: its own page bar (a folder on the tab that pages), never one of a folder inside it.
							const own = [...body.querySelectorAll('.page-bar')].find((p) => p.closest('[data-node-id]') === n);
							if (own) {
								// The bar as drawn: its box and everything in it (3.1's bar in a narrow box drew its buttons
								// past its own box, even past its folder), within the canvas — never more than the page bar.
								const rs = [own, ...own.querySelectorAll('*')].map((e) => e.getBoundingClientRect()).filter((q) => q.width > 0 && q.height > 0);
								const bb = c;
								const l = Math.max(bb.left, Math.min(...rs.map((q) => q.left))), t = Math.max(bb.top, Math.min(...rs.map((q) => q.top)));
								const r = Math.min(bb.right, Math.max(...rs.map((q) => q.right))), btm = Math.min(bb.bottom, Math.max(...rs.map((q) => q.bottom)));
								box.bar = { x: l - c.left, y: t - c.top, w: r - l, h: btm - t };
								const nb = own.getBoundingClientRect();
								box.barBox = { x: nb.left - c.left, y: nb.top - c.top, w: nb.width, h: nb.height };
							}
							const kids = [...body.querySelectorAll('[data-node-id]')].filter((k) => k.parentElement?.closest('[data-node-id]') === n);
							box.kids = kids.map((k) => k.getAttribute('data-node-id')!);
							// B4's proof of a folder's inside (b4.ts judgeInside): its title-bar strip's height (its top edge
							// down to the top of its page's content), each item of its page relative to it, and its notes'
							// words (its strip's, and its title-bar marker's with the marker's rectangle).
							box.head = body.getBoundingClientRect().top + parseFloat(cs.borderTopWidth) + parseFloat(cs.paddingTop) - r.top;
							box.inside = {};
							for (const k of kids) {
								const q = k.getBoundingClientRect();
								box.inside[k.getAttribute('data-node-id')!] ??= {
									x: q.left - r.left, y: q.top - r.top, w: q.width, h: q.height,
									open: !!k.querySelector('[data-node-id]'), paged: [...k.querySelectorAll('.page-nav')].some((p) => p.closest('[data-node-id]') === k)
								};
							}
							const id = n.getAttribute('data-node-id');
							const mine = (attr: string) => [...n.querySelectorAll(`[${attr}]`)].filter((e) => e.getAttribute(attr) === id);
							const marker = mine('data-folder-notes-in-bar')[0];
							// The marker's words: its title (3.1's era) or, since its words show in a popup (revealNote: no native
							// title), its screen-reader text.
							const markerWords = marker ? (marker.getAttribute('title') || marker.querySelector('.sr-only')?.textContent || '') : '';
							box.notes = [...mine('data-folder-item-too-big').map((e) => e.textContent ?? ''), markerWords]
								.map((t) => t.replace(/\s+/g, ' ').trim()).filter(Boolean).join(' ');
							if (marker) {
								const q = marker.getBoundingClientRect();
								box.marker = { x: q.left - c.left, y: q.top - c.top, w: q.width, h: q.height };
							}
							// Its name in its title bar (B4: a title-bar marker may push it).
							const h3 = n.querySelector(':scope > .folder-header > h3');
							if (h3) {
								const q = h3.getBoundingClientRect();
								box.name = { x: q.left - c.left, y: q.top - c.top, w: q.width, h: q.height };
							}
						}
						// B6: the box as drawn — it and everything in it that paints (a box below one item draws its
						// note and controls past its own edge), within the canvas.
						{
							const rs = [n, ...n.querySelectorAll('*')].map((e) => e.getBoundingClientRect()).filter((q) => q.width > 0 && q.height > 0);
							const l = Math.max(c.left, Math.min(...rs.map((q) => q.left))), t = Math.max(c.top, Math.min(...rs.map((q) => q.top)));
							const rr = Math.min(c.right, Math.max(...rs.map((q) => q.right))), bb = Math.min(c.bottom, Math.max(...rs.map((q) => q.bottom)));
							box.drawn = { x: l - c.left, y: t - c.top, w: rr - l, h: bb - t };
						}
						out[n.getAttribute('data-node-id')!] = box;
					}
					return out;
				});
				// B9: is a preset picture (/presets/…) drawn on this tab — a page, tab or folder background?
				const presetBg = await page.evaluate(() => {
					const seen = (e: Element) => {
						const r = e.getBoundingClientRect();
						if (r.width < 1 || r.height < 1) return false;
						for (let x: Element | null = e; x; x = x.parentElement) {
							const cs = getComputedStyle(x);
							if (cs.display === 'none' || cs.visibility === 'hidden' || Number(cs.opacity) === 0) return false;
						}
						return true;
					};
					return [...document.querySelectorAll('*')].some((e) => /\/presets\//.test(getComputedStyle(e).backgroundImage) && seen(e)) ||
						[...document.images].some((i) => /\/presets\//.test(i.currentSrc || i.src) && seen(i));
				});
				shots.push({ key: `${d.path}|${t.name}|${vw}`, png, rects, presetBg });
				// Listed items draw the NEW colours (before anything is forced): checked on the computed style.
				const here = (verify ?? []).filter((a) => a.where === `${d.path}|${t.name}`);
				if (here.length) {
					const got = await page.evaluate(checkDrawn, here.map((a) => a.expect));
					// B16's own check (b16.ts), run on its own: checkDrawn does every other kind.
					for (const [i, a] of here.entries()) if (a.expect.kind === 'emptyTab') got[i] = await page.evaluate(emptyTabDrawn, { canvas: tabCanvas(a.expect.id), line: EMPTY_TAB_LINE });
					got.forEach((g, i) => {
						const a = here[i];
						if (g.gaveWay) (gaveWay.get(a.item) ?? gaveWay.set(a.item, []).get(a.item)!).push(`${vw}px: ${g.gaveWay}`);
						if (!g.found) return;
						verified.add(a.item);
						if (!g.ok) wrong.push(`${a.where} at ${vw}px: ${a.item}: ${g.detail}`);
					});
				}
			}
		}
		await ctx.close();
		expect(errors, `${label}: no page errors at ${vw}px`).toEqual([]);
		expect(outside, `${label}: no request left 127.0.0.1 at ${vw}px`).toEqual([]);
	}
	// Said, never silent: a capture that changed before it settled.
	for (const u of unstable) result(`settling: ${u}`);
	if (noPixels) result(`no pixels: ${label}: ${noPixels} empty-tab capture(s) compared by box (config says empty)`);
	if (verify) {
		expect(wrong, `${label}: every listed item draws the new colours`).toEqual([]);
		// A bar whose spacer gave way at every width it was drawn at (never drawn) is said, not counted as checked:
		// it draws nothing to restore. Any other listed item never seen fails.
		const listed = [...new Set(verify.map((a) => a.item))];
		for (const i of listed) if (!verified.has(i) && gaveWay.has(i)) result(`${label}: B11 not checked: its spacer gave way wherever it was drawn: ${i}: ${gaveWay.get(i)!.join('; ')}`);
		const unseen = listed.filter((i) => !verified.has(i) && !gaveWay.has(i));
		expect(unseen, `${label}: every listed item was found drawn and checked`).toEqual([]);
		result(`${label}: ${verified.size} listed item(s) checked: each draws the new text colour and fill`);
	}
	return { shots, layout: JSON.stringify(dashboards.map((d) => [d.path, d.tabs.map((t) => t.name)])) };
}

let diffPage: Page | null = null;

/**
 * B5's anti-aliasing allowance (Jonathan / coordinator ruling, batch E round 3): on a shot where B5 masks a
 * 3.1 page bar that spills past its box, a pixel outside the mask may differ by at most AA_LEVELS per channel
 * (Chromium's anti-aliasing of rounded corners shifts with what else is in the raster tile); a pixel off by
 * more fails. 0 everywhere else. Set per shot while it is compared (compare, explainB4); every tolerated
 * pixel is counted and printed.
 */
const AA_LEVELS = 2;
/** B9: the most a pixel may differ, per channel, on a tab where a preset picture is drawn (see ACCEPTED_RULES.B9). */
const B9_LEVELS = 4;
/** B9: on such a tab, at most this share of its pixels may differ by more than B9_LEVELS, up to B9_LOOSE_LEVELS. */
const B9_SHARE = 0.01;
const B9_LOOSE_LEVELS = 16;
let aaTol = 0;
let aaTolerated = 0;
/** B9's second allowance, per shot: pixels off by more than aaTol but at most this many levels... */
let looseLv = 0;
/** ...counted here, and allowed only while at most B9_SHARE of the shot's pixels (checked per shot). */
let looseUsed = 0;
/** A PNG's pixels (its IHDR width x height). */
const pngArea = (png: Buffer) => png.readUInt32BE(16) * png.readUInt32BE(20);

/** Decode both PNGs and compare RGBA; on a difference return a diff image (red = differs). */
async function rgbaDiff(a: Buffer, b: Buffer, tol = 0, regions: { x: number; y: number; w: number; h: number; tol: number; name: string }[] = [], loose = 0) {
	return diffPage!.evaluate(async ([a64, b64, tol, regions, loose]) => {
		const load = async (s: string) => {
			const img = new Image();
			img.src = 'data:image/png;base64,' + s;
			await img.decode();
			const cv = document.createElement('canvas');
			cv.width = img.width; cv.height = img.height;
			const cx = cv.getContext('2d', { colorSpace: 'srgb', willReadFrequently: true })!;
			cx.drawImage(img, 0, 0);
			return { w: img.width, h: img.height, d: cx.getImageData(0, 0, img.width, img.height).data };
		};
		const A = await load(a64), B = await load(b64);
		const w = Math.max(A.w, B.w), h = Math.max(A.h, B.h);
		const cv = document.createElement('canvas');
		cv.width = w; cv.height = h;
		const cx = cv.getContext('2d')!;
		const out = cx.createImageData(w, h);
		let n = 0, tolerated = 0, looseN = 0, x0 = 1e9, y0 = 1e9, x1 = -1, y1 = -1;
		// A region's own allowance (B6: the tiles under the boxes below one item), counted per region.
		const perRegion: Record<string, number> = {};
		for (let y = 0; y < h; y++) for (let x = 0; x < w; x++) {
			const o = (y * w + x) * 4;
			const inA = x < A.w && y < A.h, inB = x < B.w && y < B.h;
			const ia = (y * A.w + x) * 4, ib = (y * B.w + x) * 4;
			let dmax = 0;
			if (inA && inB) for (let k = 0; k < 4; k++) dmax = Math.max(dmax, Math.abs(A.d[ia + k] - B.d[ib + k]));
			const reg = regions.find((r) => x >= Math.floor(r.x) && x < Math.ceil(r.x + r.w) && y >= Math.floor(r.y) && y < Math.ceil(r.y + r.h));
			const lim = reg ? Math.max(reg.tol, tol) : tol;
			// B9's second allowance: counted, and judged against its share by the caller.
			const isLoose = inA && inB && dmax > lim && dmax <= loose;
			if (isLoose) looseN++;
			const same = inA && inB && (dmax <= lim || isLoose);
			if (same && dmax > 0 && !isLoose) { tolerated++; const key = reg && dmax > tol ? reg.name : '(elsewhere)'; perRegion[key] = (perRegion[key] ?? 0) + 1; }
			if (same) {
				const g = (A.d[ia] + A.d[ia + 1] + A.d[ia + 2]) / 3;
				out.data[o] = out.data[o + 1] = out.data[o + 2] = 128 + g / 4; out.data[o + 3] = 255;
			} else {
				n++; x0 = Math.min(x0, x); y0 = Math.min(y0, y); x1 = Math.max(x1, x); y1 = Math.max(y1, y);
				out.data[o] = 255; out.data[o + 1] = 0; out.data[o + 2] = 0; out.data[o + 3] = 255;
			}
		}
		if (n === 0 && A.w === B.w && A.h === B.h) return { pixels: 0, tolerated, looseN, perRegion, size: `${A.w}x${A.h}`, box: '', png: '' };
		cx.putImageData(out, 0, 0);
		return {
			pixels: n, tolerated, looseN, perRegion, size: A.w === B.w && A.h === B.h ? `${A.w}x${A.h}` : `${A.w}x${A.h} vs ${B.w}x${B.h}`,
			box: n ? `x ${x0}..${x1}, y ${y0}..${y1}` : '', png: cv.toDataURL('image/png').split(',')[1]
		};
	}, [a.toString('base64'), b.toString('base64'), tol, regions, loose] as const);
}

/** Compare baseline (3.1.0) and candidate shots; write diff PNGs; return the mismatches. */
async function compare(name: string, base: { shots: Shot[]; layout: string }, cand: { shots: Shot[]; layout: string }, b5?: Accepted[], restoredPass = false): Promise<string[]> {
	expect(cand.layout, `${name}: the same dashboards and tabs`).toBe(base.layout);
	expect(cand.shots.map((s) => s.key)).toEqual(base.shots.map((s) => s.key));
	const bad: string[] = [];
	const dir = path.join(RUN, 'diffs', name);
	// B8: closed folders' previews (and only those) are masked in both captures, from the captures as taken.
	if (b5) for (let i = 0; i < base.shots.length; i++) await maskB8(name, base.shots[i], cand.shots[i], b5);
	// B12: folder tabs (and only those) are masked in both captures, each tab's name the same in both builds.
	const b12Bad: string[] = [];
	if (b5) for (let i = 0; i < base.shots.length; i++) await maskB12(name, base.shots[i], cand.shots[i], b5, b12Bad);
	// B3, the restored pass only: what is below a grown B3 folder in its columns is masked (its content compared).
	const b3Bad: string[] = [];
	for (let i = 0; i < base.shots.length; i++) {
		base.shots[i].b3Below = undefined;
		if (b5 && restoredPass) await maskB3Below(name, base.shots[i], cand.shots[i], b5, b3Bad);
	}
	// B6: the boxes below one item (and only those) are masked in both captures.
	if (b5) for (let i = 0; i < base.shots.length; i++) await maskB6(name, base.shots[i], cand.shots[i], b5);
	// B5 first, over every shot: the anti-aliasing allowance is per TAB (where its 3.1 page bar spills at any width).
	if (b5) {
		for (let i = 0; i < base.shots.length; i++) await maskB5(name, base.shots[i], cand.shots[i], b5);
		const spillTabs = new Set(base.shots.filter((s) => s.b5Spill).map((s) => s.key.slice(0, s.key.lastIndexOf('|'))));
		for (const s of base.shots) {
			s.b5Spill = spillTabs.has(s.key.slice(0, s.key.lastIndexOf('|'))) && !!s.raw;
			if (s.b5Spill) result(`B5 ${name} ${s.key}: on a tab whose 3.1 page bar spills past its box: anti-aliasing allowance ±${AA_LEVELS} levels outside the mask`);
		}
	}
	for (let i = 0; i < base.shots.length; i++) {
		const a = base.shots[i], b = cand.shots[i];
		if (a.png.equals(b.png)) continue;
		const isPng = (x: Buffer) => x.subarray(0, 4).equals(Buffer.from([0x89, 0x50, 0x4e, 0x47]));
		if (!isPng(a.png) || !isPng(b.png)) {
			bad.push(`${a.key}: baseline ${isPng(a.png) ? 'drew pixels' : a.png.toString()}, candidate ${isPng(b.png) ? 'drew pixels' : b.png.toString()}`);
			continue;
		}
		// B6's allowance: on the tab of the boxes below one item, the icon strokes of the tiles under them
		// ("Under A–D") are anti-aliased differently at 1280 once 3.1's red note above them is gone (reviewed:
		// ≤ 92 levels, icon strokes only; 0 at 1024 and 1920). ONLY inside those tiles' rectangles (as both
		// builds draw them) may a pixel differ by up to B6_AA_LEVELS; everywhere else B5's rule holds.
		const b6Tab = !!b5 && a.key.startsWith('/below-one-item|');
		const regions = b6Tab ? b6TileRegions(a, b) : [];
		const b9 = !!b5 && !!a.presetBg && !!b.presetBg;
		if (b9) {
			const where = a.key.slice(0, a.key.lastIndexOf('|'));
			const item = `a preset picture is drawn on this tab (WebP since f815b799): every pixel may differ by up to ${B9_LEVELS} levels, at most ${B9_SHARE * 100}% of them by up to ${B9_LOOSE_LEVELS}`;
			if (!b5!.some((x) => x.where === where && x.item === item)) b5!.push({ where, rule: 'B9', item, expect: { kind: 'placed', id: '' } });
		}
		const tol = Math.max(a.b5Spill ? AA_LEVELS : 0, b9 ? B9_LEVELS : 0);
		let d = await rgbaDiff(a.png, b.png, tol, regions, b9 ? B9_LOOSE_LEVELS : 0);
		if (b9 && d.looseN) {
			const budget = Math.floor(B9_SHARE * pngArea(a.png));
			if (d.looseN > budget) {
				result(`B9 ${name} ${a.key}: ${d.looseN} px differ by ${tol + 1}..${B9_LOOSE_LEVELS} levels, more than ${B9_SHARE * 100}% of the tab (${budget}): not allowed`);
				d = await rgbaDiff(a.png, b.png, tol, regions);
			} else result(`B9 ${name} ${a.key}: ${d.looseN} px differ by ${tol + 1}..${B9_LOOSE_LEVELS} levels (at most ${B9_SHARE * 100}% of the tab: ${budget})`);
		}
		if (d.pixels === 0) {
			// The same RGBA, encoded differently — or, under B5's / B6's allowance, anti-aliasing only (counted).
			for (const [where, px] of Object.entries(d.perRegion ?? {})) {
				if (where === '(elsewhere)') result(b9 ? `B9 ${name} ${a.key}: a preset picture on this tab: ${px} px differ by 1..${tol} levels (none by more)` : `B5 ${name} ${a.key}: anti-aliasing allowance: ${px} px outside the masked page bar(s) differ by 1..${AA_LEVELS} levels (none by more)`);
				else result(`B6 ${name} ${a.key}: anti-aliasing allowance: ${px} px in tile ${where} differ by ${tol + 1}..${B6_AA_LEVELS} levels (none by more)`);
			}
			continue;
		}
		fs.mkdirSync(dir, { recursive: true });
		const stem = a.key.replace(/[^A-Za-z0-9]+/g, '_');
		fs.writeFileSync(path.join(dir, `${stem}.baseline-3.1.0.png`), a.png);
		fs.writeFileSync(path.join(dir, `${stem}.candidate.png`), b.png);
		fs.writeFileSync(path.join(dir, `${stem}.diff.png`), Buffer.from(d.png, 'base64'));
		bad.push(`${a.key}: ${d.pixels} px differ (${d.box}; ${d.size}) -> ${path.join(dir, stem)}.diff.png`);
	}
	console.log(`[upgrade] ${name}: ${base.shots.length} screenshots compared, ${bad.length} differ`);
	expect(b3Bad, `${name}: what is below a grown B3 folder is drawn by both builds with the same content`).toEqual([]);
	expect(b12Bad, `${name}: every masked folder tab is drawn by both builds with the same name`).toEqual([]);
	return bad;
}


/**
 * B5: in a shot where a 3.1 tab folder pages (the baseline draws its page bar), that folder's page bar is the
 * 3.2 navigator. Each such folder's page-bar rectangle — and nothing else — is painted one solid colour in
 * both captures (each at its own place: B4 may move it), only when BOTH builds draw that folder's page bar at
 * the same height. The rectangle is the bar as drawn (its box and its buttons, within the canvas: 3.1's bar in a
 * narrow box drew its buttons past its own box, even past its folder), across the union of both builds'. A page bar in one build only is never masked (it then differs and fails). Every other pixel
 * is compared as before (and by B4). Listed as B5 items on the shot's tab.
 */
async function maskB5(name: string, a: Shot, b: Shot, sink: Accepted[]): Promise<void> {
	a.b5Spill = false;
	if (a.raw) a.png = a.raw;
	if (b.raw) b.png = b.raw;
	if (!a.rects || !b.rects) return;
	const ids = Object.keys(a.rects).filter((id) => {
		const p = a.rects![id].bar, q = b.rects![id]?.bar;
		return p && q && near(p.h, q.h);
	});
	if (!ids.length) return;
	const paint = async (png: Buffer, rects: Rect[]) => Buffer.from(await diffPage!.evaluate(async ([s, rects]) => {
		const img = new Image();
		img.src = 'data:image/png;base64,' + s;
		await img.decode();
		const cv = document.createElement('canvas');
		cv.width = img.width; cv.height = img.height;
		const cx = cv.getContext('2d', { colorSpace: 'srgb' })!;
		cx.drawImage(img, 0, 0);
		cx.fillStyle = '#ff00ff';
		for (const r of rects) {
			const x0 = Math.floor(r.x), y0 = Math.floor(r.y);
			cx.fillRect(x0, y0, Math.ceil(r.x + r.w) - x0, Math.ceil(r.y + r.h) - y0);
		}
		return cv.toDataURL('image/png').split(',')[1];
	}, [png.toString('base64'), rects] as const), 'base64');
	// Across, the union of both builds' bars (3.1's could draw past its box); down, each at its own place
	// (B4 may move it) at the same height.
	const span = (id: string, own: Rect) => {
		const p = a.rects![id].bar!, q = b.rects![id].bar!;
		const x = Math.min(p.x, q.x);
		return { x, y: own.y, w: Math.max(p.x + p.w, q.x + q.w) - x, h: own.h };
	};
	// Where 3.1's bar drew past its folder (a narrow box), and B4 moved the folder, that spill is masked in
	// the other capture too — only where it lies outside every item there (bare canvas), never over one.
	const spill = (id: string, from: Shot, into: Shot): Rect[] => {
		const sp = span(id, from.rects![id].bar!), f = into.rects![id];
		const parts = [
			{ x: sp.x, y: sp.y, w: Math.min(sp.x + sp.w, f.x) - sp.x, h: sp.h },
			{ x: Math.max(sp.x, f.x + f.w), y: sp.y, w: sp.x + sp.w - Math.max(sp.x, f.x + f.w), h: sp.h }
		].filter((r) => r.w > 0.5);
		const hits = (r: Rect, q: Rect) => r.x < q.x + q.w && q.x < r.x + r.w && r.y < q.y + q.h && q.y < r.y + r.h;
		return parts.filter((r) => !Object.values(into.rects!).some((q) => hits(r, q)));
	};
	a.raw ??= a.png;
	b.raw ??= b.png;
	// 3.1's bar drew past its own box (a narrow box): the anti-aliasing allowance applies to this shot.
	a.b5Spill = ids.some((id) => {
		const d = a.rects![id].bar!, n = a.rects![id].barBox;
		return !!n && (d.x < n.x - 0.5 || d.x + d.w > n.x + n.w + 0.5 || d.y < n.y - 0.5 || d.y + d.h > n.y + n.h + 0.5);
	});
	a.png = await paint(a.raw, ids.flatMap((id) => [span(id, a.rects![id].bar!), ...spill(id, b, a)]));
	b.png = await paint(b.raw, ids.flatMap((id) => [span(id, b.rects![id].bar!), ...spill(id, a, b)]));
	const where = a.key.slice(0, a.key.lastIndexOf('|'));
	for (const id of ids) {
		const r = b.rects[id].bar!;
		const item = `page bar of tab folder ${id} (it pages in 3.1) masked, ${r.w.toFixed(0)} x ${r.h.toFixed(0)} px`;
		if (!sink.some((x) => x.where === where && x.item === item)) sink.push({ where, rule: 'B5', item, expect: { kind: 'placed', id } });
	}
	result(`B5 ${name} ${a.key}: ${ids.length} page bar(s) masked (${ids.join(', ')}); every other pixel compared`);
}

/**
 * B6: on the /below-one-item fixture tab, the boxes served below one item (BELOW_ONE_ITEM: bo-a .. bo-d) — and
 * nothing else — are painted one solid colour in both captures: the union of each box as both builds draw it
 * (the box and everything in it that paints: 3.1's note and title-bar controls spill past such a box).
 * 3.1 draws its red "Too small" note there; 3.2 (R5) draws the item smaller inside the box and names it, or,
 * with no room in the body, names it in the title bar. Every other pixel on that tab is compared as before.
 * (The candidate's own drawing of those boxes is checked by Folder.test and by eye.)
 */
/** B6's anti-aliasing allowance per channel, inside the "Under A–D" tiles' rectangles only (see compare). */
const B6_AA_LEVELS = 92;
/**
 * B6's boxes and the tiles under them are named by the fixture's ids (bo-a .. bo-d, `<box>-below`); the captures' boxes
 * are by the candidate's ids (its import gives each item its own: alignIds renames 3.1.0's to them). The fixture's id
 * -> the candidate's, set by the below-one-item test from alignIds, so the masks cover exactly those items.
 */
let b6Ids = new Map<string, string>();
const b6Id = (fixtureId: string) => b6Ids.get(fixtureId) ?? fixtureId;
/** B6: the tiles under the boxes below one item (`<box>-below`), each the union of how both builds draw it. */
function b6TileRegions(a: Shot, b: Shot): { x: number; y: number; w: number; h: number; tol: number; name: string }[] {
	if (!a.rects || !b.rects) return [];
	return Object.keys(BELOW_ONE_ITEM).map((k) => b6Id(`${k}-below`)).filter((id) => a.rects![id] && b.rects![id]).map((id) => {
		const p = a.rects![id].drawn ?? a.rects![id], q = b.rects![id].drawn ?? b.rects![id];
		const x = Math.min(p.x, q.x), y = Math.min(p.y, q.y);
		return { x, y, w: Math.max(p.x + p.w, q.x + q.w) - x, h: Math.max(p.y + p.h, q.y + q.h) - y, tol: B6_AA_LEVELS, name: id };
	});
}
async function maskB6(name: string, a: Shot, b: Shot, sink: Accepted[]): Promise<void> {
	if (!a.key.startsWith('/below-one-item|') || !a.rects || !b.rects) return;
	const ids = Object.keys(BELOW_ONE_ITEM).map(b6Id).filter((id) => a.rects![id] && b.rects![id]);
	if (!ids.length) return;
	const rects = ids.map((id) => {
		const p = a.rects![id].drawn ?? a.rects![id], q = b.rects![id].drawn ?? b.rects![id];
		const x = Math.min(p.x, q.x), y = Math.min(p.y, q.y);
		return { x, y, w: Math.max(p.x + p.w, q.x + q.w) - x, h: Math.max(p.y + p.h, q.y + q.h) - y };
	});
	const paint = async (png: Buffer) => Buffer.from(await diffPage!.evaluate(async ([s, rects]) => {
		const img = new Image();
		img.src = 'data:image/png;base64,' + s;
		await img.decode();
		const cv = document.createElement('canvas');
		cv.width = img.width; cv.height = img.height;
		const cx = cv.getContext('2d', { colorSpace: 'srgb' })!;
		cx.drawImage(img, 0, 0);
		cx.fillStyle = '#00ffff';
		for (const r of rects) {
			const x0 = Math.floor(r.x), y0 = Math.floor(r.y);
			cx.fillRect(x0, y0, Math.ceil(r.x + r.w) - x0, Math.ceil(r.y + r.h) - y0);
		}
		return cv.toDataURL('image/png').split(',')[1];
	}, [png.toString('base64'), rects] as const), 'base64');
	a.raw ??= a.png;
	b.raw ??= b.png;
	a.png = await paint(a.raw);
	b.png = await paint(b.raw);
	// maskB5 starts again from the raw capture: keep B6's mask as the raw it starts from.
	a.raw = a.png;
	b.raw = b.png;
	const where = a.key.slice(0, a.key.lastIndexOf('|'));
	for (const id of ids) {
		const item = `box ${id} below one item masked (3.1's "Too small" note; 3.2 draws it smaller and names it)`;
		if (!sink.some((x) => x.where === where && x.item === item)) sink.push({ where, rule: 'B6', item, expect: { kind: 'placed', id } });
	}
	result(`B6 ${name} ${a.key}: ${ids.length} box(es) below one item masked (${ids.join(', ')}); every other pixel compared`);
}

/**
 * B3, in the restored pass ONLY (coordinator ruling, Task 107 round 5, option c): that pass serves each grown B3
 * folder at its 3.1 size — a state a real upgrade never shows (B3 makes it bigger) — and 3.2 draws such a folder at
 * that saved size (B4), so what is below it in its columns moves up by a fraction of a pixel, and its icons and text
 * are drawn afresh there (3-16 levels off the whole-pixel resample on ~40 px of b3-below at 1024). Those items — the
 * tab-level items in the folder's columns below it, as either build draws them — are painted one solid colour in
 * both captures (each the union of where both builds draw it) and left out of B4's judgment; each must still be
 * drawn by both builds with the same content (its text, its icons' paths, its pictures). The real upgrade pass
 * compares them as strictly as everything else.
 */
async function maskB3Below(name: string, a: Shot, b: Shot, sink: Accepted[], bad: string[]): Promise<void> {
	if (!a.rects || !b.rects) return;
	const where = a.key.slice(0, a.key.lastIndexOf('|'));
	const grown = sink.filter((x) => x.rule === 'B3' && x.where === where && x.item.includes('made bigger') && x.expect.kind === 'placed').map((x) => (x.expect as { id: string }).id);
	const below = new Map<string, string>();
	for (const fid of grown) {
		for (const s of [a, b]) {
			const f = s.rects![fid];
			if (!f) continue;
			for (const [id, r] of Object.entries(s.rects!)) {
				if (id === fid) continue;
				if (r.x < f.x + f.w - 0.5 && f.x < r.x + r.w - 0.5 && r.y >= f.y + f.h - 0.5) below.set(id, fid);
			}
		}
	}
	if (!below.size) return;
	const rects: Rect[] = [];
	for (const [id, fid] of below) {
		const p = a.rects[id], q = b.rects[id];
		if (!p || !q) { bad.push(`${a.key}: B3: "${id}" below the grown folder ${fid} is drawn by one build only`); continue; }
		if ((p.content ?? '') !== (q.content ?? '')) { bad.push(`${a.key}: B3: "${id}" below the grown folder ${fid} draws other content: ${JSON.stringify(p.content)} vs ${JSON.stringify(q.content)}`); continue; }
		const x = Math.min(p.x, q.x), y = Math.min(p.y, q.y);
		rects.push({ x: x - 1, y: y - 1, w: Math.max(p.x + p.w, q.x + q.w) - x + 2, h: Math.max(p.y + p.h, q.y + q.h) - y + 2 });
		const item = `item ${id} below the grown B3 folder ${fid} masked in the restored pass only (there ${fid} is served at its 3.1 size, which a real upgrade never shows); the same content in both builds`;
		if (!sink.some((x) => x.where === where && x.item === item)) sink.push({ where, rule: 'B3', item, expect: { kind: 'placed', id } });
	}
	a.b3Below = new Set(below.keys());
	const paint = async (png: Buffer) => Buffer.from(await diffPage!.evaluate(async ([s, rects]) => {
		const img = new Image();
		img.src = 'data:image/png;base64,' + s;
		await img.decode();
		const cv = document.createElement('canvas');
		cv.width = img.width; cv.height = img.height;
		const cx = cv.getContext('2d', { colorSpace: 'srgb' })!;
		cx.drawImage(img, 0, 0);
		cx.fillStyle = '#00ff00';
		for (const r of rects) {
			const x0 = Math.floor(r.x), y0 = Math.floor(r.y);
			cx.fillRect(x0, y0, Math.ceil(r.x + r.w) - x0, Math.ceil(r.y + r.h) - y0);
		}
		return cv.toDataURL('image/png').split(',')[1];
	}, [png.toString('base64'), rects] as const), 'base64');
	a.png = await paint(a.png);
	b.png = await paint(b.png);
	a.raw = a.png;
	b.raw = b.png;
	result(`B3 ${name} ${a.key}: below the grown folder(s) ${grown.join(', ')}: ${[...below.keys()].join(', ')} masked (restored pass only), the same content in both builds`);
}

/**
 * B8: a closed folder's preview draws its items as mini tiles (0118fe75, 4f24e2e5; 4bbf1420 a folder inside as a
 * miniature of it) where 3.1 drew bare icons. In every item holding closed folders, each closed folder's preview
 * (.preview-wrap: it and everything in it that paints) — and nothing else — is painted one solid colour in both
 * captures: the union of the preview as both builds draw it, relative to its item, at the item's own place in each
 * capture, within the item. Only where both builds draw the same number of previews in that item (else nothing is
 * masked and it fails). The rest of each folder — its name, shape, fill, edges — is compared as before.
 */
async function maskB8(name: string, a: Shot, b: Shot, sink: Accepted[]): Promise<void> {
	a.orig ??= a.png;
	b.orig ??= b.png;
	a.png = a.orig; a.raw = a.orig;
	b.png = b.orig; b.raw = b.orig;
	if (!a.rects || !b.rects) return;
	const ids = Object.keys(a.rects).filter((id) => a.rects![id].previews?.length && a.rects![id].previews!.length === b.rects![id]?.previews?.length);
	if (!ids.length) return;
	const rel = (id: string) => a.rects![id].previews!.map((p, i) => {
		const q = b.rects![id].previews![i];
		const x = Math.min(p.x, q.x), y = Math.min(p.y, q.y);
		return { x, y, w: Math.max(p.x + p.w, q.x + q.w) - x, h: Math.max(p.y + p.h, q.y + q.h) - y };
	});
	const place = (s: Shot) => ids.flatMap((id) => {
		const it = s.rects![id];
		// 1 px more each side: a mini tile's edge is anti-aliased into the pixel next to its box (seen on
		// /sample Shapes at 1920: one column, 34 px, next to the preview), still within the item.
		return rel(id).map((r) => {
			const x0 = Math.max(it.x, it.x + r.x - 1), y0 = Math.max(it.y, it.y + r.y - 1);
			const x1 = Math.min(it.x + it.w, it.x + r.x + r.w + 1), y1 = Math.min(it.y + it.h, it.y + r.y + r.h + 1);
			return { x: x0, y: y0, w: x1 - x0, h: y1 - y0 };
		}).filter((r) => r.w > 0 && r.h > 0);
	});
	const paint = async (png: Buffer, rects: Rect[]) => Buffer.from(await diffPage!.evaluate(async ([s, rects]) => {
		const img = new Image();
		img.src = 'data:image/png;base64,' + s;
		await img.decode();
		const cv = document.createElement('canvas');
		cv.width = img.width; cv.height = img.height;
		const cx = cv.getContext('2d', { colorSpace: 'srgb' })!;
		cx.drawImage(img, 0, 0);
		cx.fillStyle = '#ffff00';
		for (const r of rects) {
			const x0 = Math.floor(r.x), y0 = Math.floor(r.y);
			cx.fillRect(x0, y0, Math.ceil(r.x + r.w) - x0, Math.ceil(r.y + r.h) - y0);
		}
		return cv.toDataURL('image/png').split(',')[1];
	}, [png.toString('base64'), rects] as const), 'base64');
	a.png = await paint(a.orig, place(a));
	b.png = await paint(b.orig, place(b));
	// B6 and B5 start from this.
	a.raw = a.png;
	b.raw = b.png;
	const where = a.key.slice(0, a.key.lastIndexOf('|'));
	for (const id of ids) {
		const item = `closed folder preview(s) in ${id} masked (${a.rects[id].previews!.length}; 3.2 draws their items as mini tiles)`;
		if (!sink.some((x) => x.where === where && x.item === item)) sink.push({ where, rule: 'B8', item, expect: { kind: 'placed', id } });
	}
	result(`B8 ${name} ${a.key}: closed folder previews masked in ${ids.length} item(s) (${ids.join(', ')}); every other pixel compared`);
}

/**
 * B12: a folder's tab (and a minimised folder's small tab) is as wide as its name, measured (b4eb0bd0, Task 145),
 * where 3.1 estimated 8 px a letter: a tab may be wider or narrower, and its slanted sides move with it. In every
 * item holding folder tabs, each tab (its label box and its drawn outline: ItemBox.tabs) — and nothing else — is
 * painted one solid colour in both captures: the union of the tab as both builds draw it, relative to its item,
 * 1 px more each side for its edges' anti-aliasing, at the item's own place in each capture, within the item. Only
 * where both builds draw the same number of tabs in that item (else nothing is masked and it fails), and each tab
 * must carry the same name in both builds (else `bad`: the test fails). The rest of each folder — its body, its
 * other edges, its fill — is compared as before.
 */
async function maskB12(name: string, a: Shot, b: Shot, sink: Accepted[], bad: string[]): Promise<void> {
	if (!a.rects || !b.rects) return;
	const ids = Object.keys(a.rects).filter((id) => a.rects![id].tabs?.length && a.rects![id].tabs!.length === b.rects![id]?.tabs?.length);
	if (!ids.length) return;
	for (const id of ids) a.rects[id].tabs!.forEach((t, i) => {
		const u = b.rects![id].tabs![i];
		if (t.text !== u.text) bad.push(`${a.key}: B12: tab ${i + 1} in ${id} is named ${JSON.stringify(t.text)} by 3.1, ${JSON.stringify(u.text)} by the candidate`);
	});
	const rel = (id: string) => a.rects![id].tabs!.map((p, i) => {
		const q = b.rects![id].tabs![i];
		const x = Math.min(p.x, q.x), y = Math.min(p.y, q.y);
		return { x, y, w: Math.max(p.x + p.w, q.x + q.w) - x, h: Math.max(p.y + p.h, q.y + q.h) - y };
	});
	const place = (s: Shot) => ids.flatMap((id) => {
		const it = s.rects![id];
		return rel(id).map((r) => {
			const x0 = Math.max(it.x, it.x + r.x - 1), y0 = Math.max(it.y, it.y + r.y - 1);
			const x1 = Math.min(it.x + it.w, it.x + r.x + r.w + 1), y1 = Math.min(it.y + it.h, it.y + r.y + r.h + 1);
			return { x: x0, y: y0, w: x1 - x0, h: y1 - y0 };
		}).filter((r) => r.w > 0 && r.h > 0);
	});
	const paint = async (png: Buffer, rects: Rect[]) => Buffer.from(await diffPage!.evaluate(async ([s, rects]) => {
		const img = new Image();
		img.src = 'data:image/png;base64,' + s;
		await img.decode();
		const cv = document.createElement('canvas');
		cv.width = img.width; cv.height = img.height;
		const cx = cv.getContext('2d', { colorSpace: 'srgb' })!;
		cx.drawImage(img, 0, 0);
		cx.fillStyle = '#ff8000';
		for (const r of rects) {
			const x0 = Math.floor(r.x), y0 = Math.floor(r.y);
			cx.fillRect(x0, y0, Math.ceil(r.x + r.w) - x0, Math.ceil(r.y + r.h) - y0);
		}
		return cv.toDataURL('image/png').split(',')[1];
	}, [png.toString('base64'), rects] as const), 'base64');
	a.png = await paint(a.png, place(a));
	b.png = await paint(b.png, place(b));
	// B3, B6 and B5 start from this.
	a.raw = a.png;
	b.raw = b.png;
	const where = a.key.slice(0, a.key.lastIndexOf('|'));
	for (const id of ids) {
		const item = `folder tab(s) in ${id} masked (${a.rects[id].tabs!.map((t) => JSON.stringify(t.text)).join(', ')}; 3.2 sizes each tab to its name, measured)`;
		if (!sink.some((x) => x.where === where && x.item === item)) sink.push({ where, rule: 'B12', item, expect: { kind: 'placed', id } });
	}
	result(`B12 ${name} ${a.key}: folder tabs masked in ${ids.length} item(s) (${ids.join(', ')}), each named alike; every other pixel compared`);
}

// ---------------------------------------------------------------- accepted differences

/**
 * ACCEPTED, EXPLAINED differences from 3.1.0 (3.2 checkpoint A, batch B, 2026-11-05; Jonathan's rulings).
 * Nothing is masked but B5's page-bar rectangles (maskB5), B6's boxes below one item (maskB6), B8's closed-folder previews (maskB8), B12's folder tabs (maskB12) and, in the restored pass only, what is below a grown B3 folder (maskB3Below). Each rule below names exactly which items it changes; the proof then
 *  (1) lists every such item (in the summary), and
 *  (1b) checks, on the candidate before anything is forced, that each listed item draws the NEW
 *      colours (its computed text colour and fill), and
 *  (2) captures the candidate a second time with 3.1.0's colours forced, by a stylesheet, on exactly
 *      those items (the text colour, and the fill a coloured item is drawn in) — and that capture must be
 *      pixel-identical to 3.1.0. So a candidate shot may differ from 3.1.0 ONLY in the text colour and
 *      fill of the listed items; anything else still fails the proof.
 * Every rule must be justified by a decision; add none without one.
 */
const ACCEPTED_RULES = {
	B1: 'Auto text on a folder with no colour of its own is the theme text (var(--text-primary)), not inherited: inside a coloured folder 3.1 drew the parent\'s text on the theme surface (black on dark slate, ~1.3:1). Changes the text (and currentColor icons) of such a folder when an enclosing folder sets a text colour.',
	B3: 'A tab-level folder holding a folder, below the 3.2 minimum, is made bigger once at upgrade (ruling E, fix round 1): its minimum counts room for a folder inside it open with one row of its tiles (one inner chrome cell each way per level), which 3.1\'s did not, so it gains those cells (taller and/or wider; shifted left at the tab edge) and the items it then overlapped are pushed down by the editor\'s push rule (ruling K: directly below it, same size and columns, what was below them pushed down after them). Proved by serving the candidate the 3.1 placements of exactly those items: then it draws as 3.1 — but for what is below a grown folder in its columns, in that restored pass ONLY (coordinator ruling, Task 107 round 5): there the grown folder is served at its 3.1 size, a state a real upgrade never shows, 3.2 draws it at that saved size (B4) and what is below moves up by a fraction of a pixel, its icons and text drawn afresh; those items are masked (maskB3Below) and left out of B4\'s judgment, each still required in both builds with the same content (text, icon paths, pictures). The real upgrade pass compares them strictly.',
	B4: 'Saved size everywhere (owner ruling 2026-11-15, Task 38): 3.2 draws every folder at its saved size in view and edit mode. A folder 3.1 drew taller on a narrower screen is now drawn at its saved size, with its contents paged and named in its notes, and what is below it in its columns moves up by as much. Proved per shot (b4.ts judgeB4, unit-tested): the width is below 1920; comparing the drawn boxes, every tab-level item is either unchanged (pixel-identical) or a folder drawn shorter than 3.1 drew it (same left and width) at exactly its saved height (the rows it was SERVED x this screen\'s cell: B3\'s folders at their 3.1 size, the boxes below one item at theirs), and it is higher than 3.1 drew it by exactly what 3.1\'s own rule pushed it down (the most any item above it in its columns shrank or moved up, transitively, ±1 px; nothing above it: in place); a moved item is pixel-identical at a whole-pixel move, and at a sub-pixel move every pixel lies between the baseline pixels at the whole-pixel offsets either side (±2 levels: a resample, never other content). Inside a folder at its saved size: its title-bar strip (its top edge down to the top of its page, its whole width) is pixel-identical, but for the rectangle of its title-bar notes marker when its notes are said there, and then its name, which gives way to that marker (from where the name starts to the marker\'s right edge: coordinator ruling, Task 107 — the below-minimum mark is the intended 3.2 warning, seen here only on a folder the restored pass serves at its 3.1 size, which B3 makes bigger on the upgrade), and the rest of that strip within B5\'s ±2 levels (its rounded top corners are anti-aliased differently once its bar\'s content changes); its page is a first run of the items 3.1 showed, in the same order, never none; each item drawn at 3.1\'s size is at 3.1\'s place and pixel-identical; each item drawn smaller is inside the folder and counted and named by its notes (a folder open in place may instead page its own items); and with fewer items than 3.1 showed it has its page bar, or its notes name and count what is not shown. Every pixel outside all tab-level items is identical. Any other size or place change still fails.',
	B5: 'Page navigator format (Jonathan, 2026-11-07): the page bar of a tab folder that pages shows the « ‹ … x y z … › » navigator (at most 3 numbers around the current page; « ‹ › » only where there is a page that way). Proved per shot: a 3.1 tab folder pages in it (3.1 draws its page bar) and the candidate draws that folder\'s page bar at the same height; ONLY those page-bar rectangles (the bar as drawn, its buttons included) are masked (one solid colour in both captures), and every other pixel must be identical (or explained by B1–B4) — except anti-aliasing: on a tab where a masked 3.1 bar spills past its own box (a narrow box) at any width, Chromium anti-aliases the rounded corners near it differently once the bar\'s content changes, so there a pixel outside the mask may differ by at most 2 levels per channel (counted and printed per shot); any pixel off by more fails.',
	B6: 'No "too small" note (R5, batch D2 fix round 1): a tab folder box stored below one item (only an old save served smaller than any import allows — the /below-one-item fixture) no longer shows 3.1\'s red "Too small to show its contents" note in place of its page: 3.2 draws its item smaller inside the box and names it in a note (or, with no room in its body, in its title bar). Proved per shot: ONLY those boxes (bo-a .. bo-d, the union of each as both builds draw it, everything in it that paints included — 3.1\'s note and controls spill past such a box) are masked in both captures, and every other pixel must be identical — except anti-aliasing: the icon strokes of the tiles below those boxes ("Under A–D") are anti-aliased differently at 1280 once 3.1\'s red note above them is gone, so ONLY inside those tiles\' rectangles (as both builds draw them) may a pixel differ by up to 92 levels per channel (counted and printed per tile; reviewed as icon strokes only, 0 at 1024 and 1920); every other pixel of the tab keeps B5\'s rule, and any pixel off by more fails.',
	B7: 'The page always keeps its scrollbar\'s room (Task 38, bd931ce4, owner ruling 2026-11-15: edit mode on or off moves nothing sideways): html { scrollbar-gutter: stable }, so on a screen with classic scrollbars (this headless Chromium: 15 px) the page, and so every tab\'s grid, is that much narrower than 3.1 drew it on a page that does not scroll. Proved by drawing 3.1.0 with exactly that one declaration added (B7_CSS, on the older build\'s captures only): both then lay out on the same width, and every other pixel must be identical (or explained by B1-B6). The candidate is drawn as it is.',
	B8: 'A closed folder\'s preview draws its items as mini tiles (0118fe75 "a closed folder\'s preview draws its items as mini tiles", 4f24e2e5 "mini folders edged"; coordinator ruling, Task 107 Q1), where 3.1 drew bare icons. Proved per shot (maskB8): ONLY each closed folder\'s preview (.preview-wrap and everything in it that paints, the union of how both builds draw it, 1 px more each side for its edges\' anti-aliasing, within its item) is masked in both captures, and only where both builds draw the same number of previews in that item; every other pixel of that folder and the tab must be identical (or explained by B1-B7).',
	B9: 'Preset pictures are stored as WebP q80 (f815b799, Task 32 item 1, "presets as WebP q80, each picture stored once"; coordinator ruling, Task 107 Q3), where 3.1 served the JPEG: the same picture, re-encoded, about 1 level per channel different (e.g. (33,28,61) vs (32,27,60)), and it shows through every see-through tile and folder. Proved per shot: on a tab where BOTH builds draw a preset picture (/presets/…: a page, tab or folder background, as drawn in the page), every pixel may differ by at most 4 levels per channel, and at most 1% of the tab\'s pixels (per shot) by up to 16 (coordinator ruling, option b: WebP against JPEG on a star field reaches 14 on about 0.2%; a changed picture differs far more and fails); both counted and printed; any pixel off by more fails. On every other tab nothing changes.',
	B10: 'A note tile\'s text is the small-text token --font-small, 0.875rem, where 3.1 drew it at 0.9rem (Task 74, 496b41ec "two small-text tokens": the small text sizes merged into two; coordinator ruling, Task 107). Proved like B1-B2: the restored pass forces 0.9rem on exactly the listed note tiles\' text (.note-body), and then they must draw as 3.1.',
	B2: 'Auto picks white or black by APCA (not WCAG 2), and Auto\'s pick draws the colour moved toward black (white text) / white (black text) only as far as that text needs to reach 4.5:1 (option A). Changes the text and the drawn fill of a coloured tile, tab or (non-outlined) folder whose pick switched or whose colour is moved (on its folder tab, too: since f09878c3 the tab sets its own text colour, so the restored pass forces 3.1\'s on the tab and the minimised tab as well); and a folder whose explicit Light / Dark is not Auto\'s pick keeps its stored colour with its panels shaded keeping THAT text readable (fix round 1, I1), where 3.1 shaded them for its own Auto text.',
	B11: 'An open folder\'s title bar keeps the tick box\'s room in view mode too (Task 134 part C, 162215bb, 2026-11-22; TENETS R9, owner 2026-11-25: "the room for it is reserved"; owner 2026-11-26 "all 5"): an unseen spacer (--tick-room − 1px − 1rem − 0.5rem, 5 px) and its 0.5rem gap come before the bar\'s icon and name, so they start 13 px further right and a long name is cut with … 13 px sooner; and a tab-shaped folder\'s tab at the folder\'s left starts its name at --tick-room from the folder\'s edge (padding-left max(0.6rem, --tick-room − the tab\'s left)). Proved like B1-B2 and B10: the restored pass hides the spacer (.folder-header.flat::before{display:none}, and --tick-spacer:0, 3.1\'s name widths) on exactly the listed tab-level open folders, and puts 3.1\'s 0.6rem back as the left padding of exactly the listed left tabs; then they must draw as 3.1 (the left tab\'s width is B12\'s).',
	B12: 'A folder\'s tab (and a minimised folder\'s small tab) is as wide as its name, measured, where 3.1 estimated 8 px a letter (Task 145, b4eb0bd0, 2026-11-23; owner 2026-11-26 "all 5"): a tab may be a few px wider or narrower, and its slanted sides move with it. Its width and outline come from the shape\'s geometry, not CSS, so no stylesheet can put 3.1\'s back. Proved per shot (maskB12, like B8): ONLY each folder tab (its label box, .shape-tab, widened each side by its slanted side and down by half its shape\'s stroke: the union of how both builds draw it, 1 px more each side, within its item) is masked in both captures, only where both builds draw the same number of tabs in that item, and each tab must carry the same name in both builds; every other pixel of that folder and the tab must be identical (or explained by B1-B11, B13, B14). A tab of a folder open in place is not masked.',
	B13: 'A Rounded note (stored plain) is drawn exactly as a Rounded folder (Task 134 part A, c789a7bc; owner 2026-11-22: "The default \'Plain\' should have rounded corners like the folder\'s Rounded … Let\'s call them both Rounded."; owner 2026-11-26 "all 5"): its corner is --rounded-radius (8 px), where 3.1 drew the tile\'s 0.75rem. Proved like B10: the restored pass forces border-radius 0.75rem on exactly the listed notes (.entry-note:not(.shaped-note)), and then they must draw as 3.1.',
	B14: 'A square note whose body a small tile drops says so with More… (Task 108 fix round 1, 0a001232, 2026-11-20: "a note\'s text is never cut unseen"; owner 2026-11-26 "Accept (Recommended)": the no-silent-failures rule applied to notes, hidden text is said, never dropped quietly), where 3.1 left the text out without a word. Lists the square notes (not wide, no icon) with body text; each must be seen drawing More… in the candidate (checked before anything is forced). Proved like B10: the restored pass hides More… (.note-more) on exactly the listed notes, and then they must draw as 3.1 (a note whose text is faded, not dropped, still differs and fails).',
	B15: 'A folder\'s Light or Dark text colour that 3.1 never showed is kept and shown (owner, 2026-12-09, 3ee347c7: "it keeps it so the colour is shown - yes there should be a note to check"): a folder with no colour of its own, not an outline, whose saved text colour 3.1 ignored (it drew Auto, the text around it) now draws that text colour, and the upgrade\'s report (an import\'s result) lists it: "… had a text colour saved that … never showed". Lists exactly the folders that report names, each matched to the served folder (dashboard, tab, folder and the folder it is in), both ways: every named folder is found, and every such folder served is named. Each must be seen drawing its chosen text colour in the candidate (checked before anything is forced). Proved like B1: the restored pass puts 3.1\'s inherited text back on exactly those folders\' own text (the folder, its minimised tile, its in-place box, its tab and its minimised tab), and then they must draw as 3.1.',
	B16: 'A tab with no items says so (Task 5.A8c U1, 3cf4bc81: "an empty tab says where to start", the "No … yet." look of EmptyState; controller\'s ruling 2026-12-22: one narrow accepted difference, an empty tab and that element only), where 3.1 drew nothing there (a canvas with no height). Listed only for a tab the candidate serves with no items, one item per such tab. Checked on the candidate before anything is forced (b16.ts emptyTabDrawn): the tab draws its line (data-testid="empty-tab", a direct child of its canvas, taking room) and nothing else in its canvas paints; each listed tab must be seen so at some width. Proved like B14: the restored pass hides exactly that line on exactly those tabs (b16Css), and then the tab must draw as 3.1 (no pixels, the same canvas box). Anything else drawn on an empty tab keeps its canvas tall and still fails; the line\'s own words, icon and look are what this rule accepts.',
	B17: 'An open outlined folder\'s edge and the marks in its bar are white (Task 9.55; owner\'s ruling, 2027-01-01: an outlined folder with Text colour Auto lying on the dashboard itself has its name, page numbers, arrows and "−" white in every theme, and its edge white when it has no colour), where 3.1 drew its edge in the theme\'s second text colour and its marks in the theme\'s text colour, both near-white here. Listed only for an open folder at the tab level, Folder outline, with no colour of its own and Text colour Auto: no other outlined folder (with a colour, Light or Dark, minimised, or inside a folder) is in this proof\'s data, so one that is added and differs fails until it is looked at. Each is checked on the candidate before anything is forced: both lines of its edge, its "−", its tab\'s text and its page bar\'s are exactly #ffffff. Proved like B1-B2: the restored pass puts 3.1\'s two colours (rule-3.1.ts OUTLINE_31) back on exactly those lines, those controls and that tab, never on the folder itself, so a tile or anything else in it that took the folder\'s new white still fails; and then they must draw as 3.1 (the tab itself is B12\'s, a page bar B5\'s). Its edge is drawn half outside its box, over the first row of pixels of the item below it: that row is put back with it.'
} as const;
type AcceptedRule = keyof typeof ACCEPTED_RULES;
/** B7: the one declaration added to the older build's captures (see ACCEPTED_RULES.B7). */
const B7_CSS = 'html{scrollbar-gutter:stable}';
/** B17: the colour the owner ruled (written here, never read from the app). */
const OUTLINE_WHITE = '#ffffff';
/** What a listed item must draw in the candidate (checked on its computed style before anything is forced). */
type Expect =
	| { kind: 'tab' | 'tile'; id: string; text: string; fill: string }
	| { kind: 'folder'; id: string; text: string; fill: string; back: string; base: string }
	| { kind: 'themeText'; id: string }
	| { kind: 'placed'; id: string }
	/** B11: an open folder's bar with the tick box's spacer before its icon and name. */
	| { kind: 'flatBar'; id: string }
	/** B11: a left tab whose name starts past 3.1's 0.6rem (the tick box's room). */
	| { kind: 'leftTab'; id: string }
	/** B13: a Rounded note drawn with the --rounded-radius corner. */
	| { kind: 'note'; id: string }
	/** B14: a square note drawing More… (found only where it does: each must be seen doing so at some width). */
	| { kind: 'noteMore'; id: string }
	/** B15: a folder drawing its saved Light or Dark text colour (3.1 never showed it). */
	| { kind: 'shownText'; id: string; text: string }
	/** B16: an empty tab drawing its "No tiles yet." line and nothing else (b16.ts emptyTabDrawn, by tab id). */
	| { kind: 'emptyTab'; id: string }
	/** B17: an open outlined folder whose edge and bar's marks are all exactly this colour. */
	| { kind: 'outlineWhite'; id: string; colour: string };
interface Accepted { where: string; rule: AcceptedRule; item: string; expect: Expect }

/** Runs in the page: does each listed item draw what it should? (found: it is drawn on this tab at all.) */
function checkDrawn(list: Expect[]): { found: boolean; ok: boolean; detail: string; gaveWay?: string }[] {
	const probe = document.createElement('div');
	// HOPS's motion rule (Task 74, app.css) gives every element a 0.01 ms transition under reduced motion:
	// without this, the probe's computed colour is the transition's start (its previous colour), not v.
	probe.style.setProperty('transition', 'none', 'important');
	document.body.appendChild(probe);
	const colour = (v: string) => { probe.style.color = ''; probe.style.color = v; return getComputedStyle(probe).color; };
	const bg = (v: string) => { probe.style.backgroundColor = ''; probe.style.backgroundColor = v; return getComputedStyle(probe).backgroundColor; };
	const sel = (id: string) => JSON.stringify(id);
	const out = list.map((e) => {
		const bad: string[] = [];
		if (e.kind === 'tab') {
			const el = document.querySelector<HTMLElement>(`[data-tab-button=${sel(e.id)}]`);
			if (!el) return { found: false, ok: false, detail: '' };
			if (getComputedStyle(el).color !== colour(e.text)) bad.push(`text ${getComputedStyle(el).color}, want ${colour(e.text)}`);
			const tb = getComputedStyle(el).getPropertyValue('--tab-bg').trim().toLowerCase();
			if (tb !== e.fill.toLowerCase()) bad.push(`--tab-bg ${tb}, want ${e.fill}`);
			return { found: true, ok: !bad.length, detail: bad.join('; ') };
		}
		if (e.kind === 'tile') {
			const el = document.querySelector<HTMLElement>(`.tab-canvas [data-node-id=${sel(e.id)}] .entry.custom-color`);
			if (!el) return { found: false, ok: false, detail: '' };
			const tt = getComputedStyle(el).getPropertyValue('--tile-text').trim().toLowerCase();
			if (tt !== e.text) bad.push(`--tile-text ${tt}, want ${e.text}`);
			const fill = el.querySelector<HTMLElement>(':scope > .entry-bg');
			const got = fill ? getComputedStyle(fill).backgroundColor : 'no .entry-bg';
			if (got !== bg(e.fill)) bad.push(`fill ${got}, want ${bg(e.fill)}`);
			return { found: true, ok: !bad.length, detail: bad.join('; ') };
		}
		if (e.kind === 'flatBar') {
			// Found only where the bar draws its spacer; each listed bar must be seen drawing it at some width, or
			// "every listed item was found" fails. A bar too narrow for it hides it by design (the app's own
			// `@container bar (max-width: …)` rules that hide `.folder-header.flat…::before`, which Vite 8
			// builds as `(width<=…)`, read from its stylesheets, against the bar's measured content width): that is
			// "gave way", nothing to restore there, said per item and never counted as checked. A spacer hidden where no such rule hides it fails.
			const h = document.querySelector<HTMLElement>(`.tab-canvas .folder.open[data-node-id=${sel(e.id)}] > .folder-header.flat`);
			if (!h) return { found: false, ok: false, detail: '' };
			const b = getComputedStyle(h, '::before');
			const drawn = b.display !== 'none' && b.content !== 'none' && b.content !== 'normal' && parseFloat(b.width) > 0;
			if (drawn) return { found: true, ok: true, detail: '' };
			const hc = getComputedStyle(h);
			const w = h.getBoundingClientRect().width - parseFloat(hc.paddingLeft) - parseFloat(hc.paddingRight) - parseFloat(hc.borderLeftWidth) - parseFloat(hc.borderRightWidth);
			const why: string[] = [];
			const walkRules = (rules: CSSRuleList, cap: number | null) => {
				for (const r of [...rules]) {
					if (r instanceof CSSContainerRule) {
						const m = r.containerName === 'bar' ? /^\((?:max-width:|width\s*<=)\s*([\d.]+)px\)$/.exec(r.containerQuery.trim()) : null;
						if (m) walkRules(r.cssRules, Number(m[1]));
					} else if (r instanceof CSSStyleRule) {
						if (cap === null || r.style.display !== 'none') continue;
						for (const s of r.selectorText.split(',').map((x) => x.trim())) {
							if (!s.endsWith('::before') || !s.includes('.folder-header.flat')) continue;
							if (h.matches(s.slice(0, -'::before'.length)) && w <= cap) why.push(`${cap} px`);
						}
					} else if ('cssRules' in r && (r as CSSGroupingRule).cssRules) walkRules((r as CSSGroupingRule).cssRules, cap);
				}
			};
			for (const ss of [...document.styleSheets]) walkRules(ss.cssRules, null);
			if (why.length) return { found: false, ok: true, detail: '', gaveWay: `its bar is ${Math.round(w * 10) / 10} px wide, at most the ${why[0]} where the app's own rule hides the spacer` };
			return { found: true, ok: false, detail: `its spacer is hidden in a bar ${Math.round(w * 10) / 10} px wide, where no rule of the app's hides it` };
		}
		if (e.kind === 'leftTab') {
			const t = document.querySelector<HTMLElement>(`.tab-canvas .folder.open[data-node-id=${sel(e.id)}] > .folder-header > .shape-tab:not(.mini-tab)`);
			if (!t) return { found: false, ok: false, detail: '' };
			probe.style.paddingLeft = '0.6rem';
			const pad = parseFloat(getComputedStyle(t).paddingLeft), old = parseFloat(getComputedStyle(probe).paddingLeft);
			probe.style.paddingLeft = '';
			return { found: true, ok: pad > old + 0.5, detail: `its name starts ${pad} px in, not past 3.1's ${old} px` };
		}
		if (e.kind === 'note') {
			const el = document.querySelector<HTMLElement>(`.tab-canvas [data-node-id=${sel(e.id)}] .entry-note:not(.shaped-note)`);
			if (!el) return { found: false, ok: false, detail: '' };
			probe.style.borderTopLeftRadius = 'var(--rounded-radius)';
			const want = getComputedStyle(probe).borderTopLeftRadius;
			probe.style.borderTopLeftRadius = '';
			const got = getComputedStyle(el).borderTopLeftRadius;
			return { found: true, ok: got === want, detail: `corner ${got}, want --rounded-radius ${want}` };
		}
		if (e.kind === 'noteMore') {
			const m = document.querySelector(`.tab-canvas [data-node-id=${sel(e.id)}] [data-testid="note-more"]`);
			return { found: !!m, ok: true, detail: '' };
		}
		if (e.kind === 'emptyTab') {
			// B16: checked by its own module's check (b16.ts emptyTabDrawn), which shootAll runs on its own.
			return { found: false, ok: false, detail: '' };
		}
		if (e.kind === 'outlineWhite') {
			// B17: every line of its edge, its controls, its tab's text and (when it pages) its page bar's.
			const f = document.querySelector<HTMLElement>(`.tab-canvas .folder.open[data-node-id=${sel(e.id)}]`);
			if (!f) return { found: false, ok: false, detail: '' };
			const want = colour(e.colour);
			const lines = [...f.querySelectorAll(':scope > .folder-shape[data-folder-shape="folder-outline"] .shape-svg path')];
			if (lines.length !== 2) bad.push(`its edge is ${lines.length} lines, want 2`);
			for (const l of lines) if (getComputedStyle(l).stroke !== want) bad.push(`edge ${getComputedStyle(l).stroke}, want ${want}`);
			const marks = [...f.querySelectorAll(':scope > .folder-header > .folder-controls button')];
			if (!marks.length) bad.push('no "−" in its bar');
			const tab = f.querySelector(':scope > .folder-header > .shape-tab');
			if (!tab) bad.push('no tab');
			const pages = [...f.querySelectorAll(':scope > .folder-body .page-bar')].filter((p) => p.closest('[data-node-id]') === f);
			for (const [what, els] of [['"−"', marks], ['tab text', tab ? [tab] : []], ['page bar', pages]] as const)
				for (const x of els) if (getComputedStyle(x).color !== want) bad.push(`${what} ${getComputedStyle(x).color}, want ${want}`);
			return { found: true, ok: !bad.length, detail: bad.join('; ') };
		}
		if (e.kind === 'placed') {
			// B3: the item is drawn (its new box is what the restored pass undoes).
			return { found: !!document.querySelector(`.tab-canvas [data-node-id=${sel(e.id)}]`), ok: true, detail: '' };
		}
		const own = [`.tab-canvas .folder.open[data-node-id=${sel(e.id)}]`, `.tab-canvas .folder-slot[data-node-id=${sel(e.id)}]>.folder-collapsed-tile`, `.tab-canvas [data-nested-folder=${sel(e.id)}]`]
			.map((x) => document.querySelector<HTMLElement>(x)).find(Boolean);
		if (!own) return { found: false, ok: false, detail: '' };
		const want = e.kind === 'themeText' ? colour('var(--text-primary)') : colour(e.text);
		if (getComputedStyle(own).color !== want) bad.push(`text ${getComputedStyle(own).color}, want ${want}`);
		if (e.kind === 'folder') {
			const shape = own.querySelector<HTMLElement>(':scope > .folder-shape');
			if (!shape) bad.push('no shape drawn');
			else if (shape.classList.contains('rounded')) {
				const surf = shape.querySelector<HTMLElement>('.folder-surface-color');
				const got = surf ? getComputedStyle(surf).backgroundColor : 'no surface';
				if (got !== bg(e.fill)) bad.push(`fill ${got}, want ${bg(e.fill)}`);
			} else {
				const body = shape.querySelector('path.panel.body');
				const back = shape.querySelector('path.panel.back');
				const [what, got, w] = body ? ['body', body.getAttribute('fill'), e.base] : ['back panel', back?.getAttribute('fill'), e.back];
				if (got !== w) bad.push(`${what} ${got}, want ${w}`);
			}
		}
		return { found: true, ok: !bad.length, detail: bad.join('; ') };
	});
	probe.remove();
	return out;
}

const q = (s: string) => JSON.stringify(s);
/** 3.2's decision on a stored colour (the app's own rule, imported) against 3.1.0's (frozen). */
function ruleChange(color: unknown, textColor: unknown) {
	const rgb = typeof color === 'string' ? parseHex31(color) : null;
	if (!rgb) return null;
	const mode = textColor === 'light' || textColor === 'dark' ? textColor : undefined;
	const d = drawnFill(color as string, rgb, mode);
	const newText = d.pick === 'light' ? '#ffffff' : '#000000';
	const oldText = textOn31(rgb, mode);
	if (newText === oldText && !d.adjusted) return null;
	return { rgb, oldText, newText, fill: d.fill, stored: color as string };
}

/**
 * The candidate's tab-level folders as the restored pass is SERVED them: B4's saved sizes. Its wire form, through the
 * same applyServed as the route that serves the page (`served`: the below-one-item sizes; `places`: B3's items at
 * their 3.1 placements) — never the stored boxes themselves, which B3 enlarged and the below-one-item fixture stores
 * bigger (Task 38 review 3, N1).
 */
async function servedBoxes(sizes: ServedSizes | undefined, places: Places | undefined): Promise<Map<string, ServedFolder>> {
	const { form, dashboards } = await readServed((json) => applyServed(json, sizes, places));
	if (form !== 'wire') throw new Error("B4's saved sizes are read from the candidate, not " + running?.which);
	const out = new Map<string, ServedFolder>();
	for (const d of dashboards) servedFolders(d.tabs, out);
	return out;
}

type Rect = { x: number; y: number; w: number; h: number };
const near = (p: number, q: number) => Math.abs(p - q) < 0.5;
/** How many pixels of two equal-size crops differ (Infinity when the sizes differ). */
async function cropDiff(a: Buffer, ra0: Rect, b: Buffer, rb0: Rect): Promise<number> {
	const r = (q: Rect) => ({ x: Math.round(q.x), y: Math.round(q.y), w: Math.round(q.w), h: Math.round(q.h) });
	const ra = r(ra0), rb = r(rb0);
	if (ra.w !== rb.w || ra.h !== rb.h) return Infinity;
	const r0 = await diffPage!.evaluate(async ([a64, b64, ra, rb, tol, loose]) => {
		const crop = async (s: string, r: { x: number; y: number; w: number; h: number }) => {
			const img = new Image();
			img.src = 'data:image/png;base64,' + s;
			await img.decode();
			const cv = document.createElement('canvas');
			cv.width = img.width; cv.height = img.height;
			const cx = cv.getContext('2d', { colorSpace: 'srgb', willReadFrequently: true })!;
			cx.drawImage(img, 0, 0);
			const x = Math.max(0, r.x), y = Math.max(0, r.y);
			return cx.getImageData(x, y, Math.max(1, Math.min(r.w, img.width - x)), Math.max(1, Math.min(r.h, img.height - y))).data;
		};
		const A = await crop(a64, ra), B = await crop(b64, rb);
		if (A.length !== B.length) return { n: Infinity, t: 0, l: 0 };
		let n = 0, t = 0, l = 0;
		for (let i = 0; i < A.length; i += 4) {
			const d = Math.max(Math.abs(A[i] - B[i]), Math.abs(A[i + 1] - B[i + 1]), Math.abs(A[i + 2] - B[i + 2]), Math.abs(A[i + 3] - B[i + 3]));
			if (d > tol && d <= loose) l++;
			else if (d > tol) n++;
			else if (d > 0) t++;
		}
		return { n, t, l };
	}, [a.toString('base64'), b.toString('base64'), ra, rb, aaTol, looseLv] as const);
	aaTolerated += r0.t;
	looseUsed += r0.l;
	return r0.n;
}

/**
 * A sub-pixel push, pixel by pixel: the baseline's rows `rows` (canvas px, [y0, y1), columns [x0, x1)) drawn
 * `down` px lower in the candidate. Each candidate pixel at row Y must lie, channel by channel, between the
 * baseline's pixels at Y - floor(down) and Y - ceil(down) (± eps): the same picture resampled at a sub-pixel
 * offset, never other content. Returns the pixels outside that range, and those that differ at all from the
 * floor offset (said in the result).
 */
async function shiftedBetween(a: Buffer, b: Buffer, x0: number, x1: number, y0: number, y1: number, down: number, eps: number): Promise<{ bad: number; resampled: number; first: string }> {
	return diffPage!.evaluate(async ([a64, b64, x0, x1, y0, y1, down, eps]) => {
		const load = async (s: string) => {
			const img = new Image();
			img.src = 'data:image/png;base64,' + s;
			await img.decode();
			const cv = document.createElement('canvas');
			cv.width = img.width; cv.height = img.height;
			const cx = cv.getContext('2d', { colorSpace: 'srgb', willReadFrequently: true })!;
			cx.drawImage(img, 0, 0);
			return { w: img.width, h: img.height, d: cx.getImageData(0, 0, img.width, img.height).data };
		};
		const A = await load(a64), B = await load(b64);
		const lo = Math.floor(down), hi = Math.ceil(down);
		let bad = 0, resampled = 0, first = '';
		// Candidate rows covering the pushed rows: from y0 + floor(down) to y1 - 1 + ceil(down), within its
		// canvas (an item at the canvas's bottom edge ends there: its last, partly covered row is not drawn).
		for (let Y = Math.max(0, y0 + lo); Y < Math.min(B.h, y1 + hi); Y++) for (let x = x0; x < x1; x++) {
			const ya = Math.min(Math.max(Y - lo, 0), A.h - 1), yb = Math.min(Math.max(Y - hi, 0), A.h - 1);
			if (x < 0 || x >= A.w || x >= B.w) { bad++; if (!first) first = `x ${x} outside a canvas`; continue; }
			const p = (ya * A.w + x) * 4, q = (yb * A.w + x) * 4, o = (Y * B.w + x) * 4;
			let ok = true, same = true;
			for (let k = 0; k < 4; k++) {
				const v = B.d[o + k], m = Math.min(A.d[p + k], A.d[q + k]) - eps, M = Math.max(A.d[p + k], A.d[q + k]) + eps;
				if (v < m || v > M) ok = false;
				if (v !== A.d[p + k]) same = false;
			}
			if (!ok) { bad++; if (!first) first = `x ${x}, y ${Y}`; }
			else if (!same) resampled++;
		}
		return { bad, resampled, first };
	}, [a.toString('base64'), b.toString('base64'), x0, x1, y0, y1, down, eps] as const);
}

/** Pixels of two equal-size canvases that differ outside every listed box (each grown by 1 px for its
 *  anti-aliased edge), over the rows both have. */
async function diffOutside(a: Buffer, b: Buffer, boxes: Rect[]): Promise<{ n: number; first: string; area: number }> {
	const r0 = await diffPage!.evaluate(async ([a64, b64, boxes, tol, loose]) => {
		const load = async (s: string) => {
			const img = new Image();
			img.src = 'data:image/png;base64,' + s;
			await img.decode();
			const cv = document.createElement('canvas');
			cv.width = img.width; cv.height = img.height;
			const cx = cv.getContext('2d', { colorSpace: 'srgb', willReadFrequently: true })!;
			cx.drawImage(img, 0, 0);
			return { w: img.width, h: img.height, d: cx.getImageData(0, 0, img.width, img.height).data };
		};
		const A = await load(a64), B = await load(b64);
		const w = Math.min(A.w, B.w), h = Math.min(A.h, B.h);
		const mask = new Uint8Array(w * h);
		for (const r of boxes) {
			const xa = Math.max(0, Math.floor(r.x) - 1), xb = Math.min(w, Math.ceil(r.x + r.w) + 1);
			const ya = Math.max(0, Math.floor(r.y) - 1), yb = Math.min(h, Math.ceil(r.y + r.h) + 1);
			for (let y = ya; y < yb; y++) mask.fill(1, y * w + xa, y * w + xb);
		}
		let n = 0, t = 0, l = 0, area = 0, first = '';
		for (let y = 0; y < h; y++) for (let x = 0; x < w; x++) {
			if (mask[y * w + x]) continue;
			area++;
			const p = (y * A.w + x) * 4, q = (y * B.w + x) * 4;
			let d = 0;
			for (let k = 0; k < 4; k++) d = Math.max(d, Math.abs(A.d[p + k] - B.d[q + k]));
			if (d > tol && d <= loose) l++;
			else if (d > tol) {
				n++;
				if (!first) first = `x ${x}, y ${y}`;
			} else if (d > 0) t++;
		}
		return { n, t, l, first, area };
	}, [a.toString('base64'), b.toString('base64'), boxes, aaTol, looseLv] as const);
	aaTolerated += r0.t;
	looseUsed += r0.l;
	return r0;
}

/** Within this many levels (of 255) a resampled pixel may round past the range of its two baseline pixels. */
const RESAMPLE_EPS = 2;
/** A push this close to whole pixels is a whole-pixel push, compared exactly. */
const wholePx = (down: number) => Math.abs(down - Math.round(down)) < 0.01;

/**
 * Compare a moved region of the baseline with the candidate `down` px lower (negative: higher, B4's move
 * up): exactly at a whole-pixel move, else as a sub-pixel resample (shiftedBetween). Returns why it
 * is not the same picture, or null (and says the resampled pixel count when there are any).
 */
async function sameShifted(key: string, what: string, a: Buffer, b: Buffer, r: Rect, down: number): Promise<string | null> {
	const x0 = Math.round(r.x), x1 = Math.round(r.x + r.w), y0 = Math.round(r.y), y1 = Math.round(r.y + r.h);
	if (wholePx(down)) {
		const d = await cropDiff(a, { x: x0, y: y0, w: x1 - x0, h: y1 - y0 }, b, { x: x0, y: y0 + Math.round(down), w: x1 - x0, h: y1 - y0 });
		if (d === 0) return null;
		return Math.round(down) === 0 ? `${what} is in place but drawn differently (${d} px differ)` : `${what} moved ${down.toFixed(2)} px (whole pixels) but drawn differently (${d} px differ)`;
	}
	const s = await shiftedBetween(a, b, x0, x1, y0, y1, down, RESAMPLE_EPS);
	if (s.bad) return `${what} moved ${down.toFixed(2)} px but ${s.bad} px are not a resample of the baseline (each must lie between its pixels ${Math.floor(down)} and ${Math.ceil(down)} px higher, ±${RESAMPLE_EPS}; first at ${s.first})`;
	if (s.resampled) result(`B4 ${key}: ${what} moved ${down.toFixed(2)} px, a sub-pixel offset: every pixel lies between the baseline's ${Math.floor(down)} and ${Math.ceil(down)} px higher (±${RESAMPLE_EPS}); ${s.resampled} px resampled`);
	return null;
}

/**
 * B4 (saved size everywhere, owner ruling 2026-11-15): of the shots still differing in the restored pass, the
 * ones that differ only because 3.2 draws each folder at its saved size where 3.1 drew it taller on a narrower
 * screen. Each must be below 1920 and pass b4.ts judgeB4 (the judgment, pure and unit-tested) item by item,
 * against the folders as the restored pass was SERVED them (`saved`: servedBoxes), with the two captures'
 * pixels (sameShifted); and nothing outside the items may differ. Returns the shots still unexplained, B4's
 * listed items, and any problem (the test fails).
 */
async function explainB4(restored: string[], base: { shots: Shot[] }, cand: { shots: Shot[] }, saved: Map<string, ServedFolder>): Promise<{ remaining: string[]; items: Accepted[]; problems: string[] }> {
	const remaining: string[] = [], items: Accepted[] = [], problems: string[] = [];
	for (const line of restored) {
		const key = line.slice(0, line.indexOf(':'));
		const width = Number(key.slice(key.lastIndexOf('|') + 1));
		const where = key.slice(0, key.lastIndexOf('|'));
		const a = base.shots.find((s) => s.key === key), b = cand.shots.find((s) => s.key === key);
		const b9 = !!a?.presetBg && !!b?.presetBg;
		aaTol = Math.max(a?.b5Spill ? AA_LEVELS : 0, b9 ? B9_LEVELS : 0);
		aaTolerated = 0;
		looseLv = b9 ? B9_LOOSE_LEVELS : 0;
		looseUsed = 0;
		if (!a?.rects || !b?.rects || !(width < 1920) || !Object.keys(b.rects).some((id) => saved.has(id))) { remaining.push(line); continue; }
		// A row is 25.33 px at 1280, so a move may be a fraction of a pixel: then it is drawn again at a
		// sub-pixel offset, and each of its pixels must be a resample of the baseline's (sameShifted).
		const px: Pixels = {
			same: async (what, region, up, aa) => {
				// B4's title bar with a marker: B5's anti-aliasing allowance (±AA_LEVELS) for that comparison only.
				const keep = aaTol;
				if (aa) aaTol = Math.max(aaTol, AA_LEVELS);
				try { return await sameShifted(key, what, a.png, b.png, region, -up); } finally { aaTol = keep; }
			}
		};
		// B3's masked items (restored pass only) are left out of the judgment: masked alike in both captures.
		const omit = (r: Record<string, ItemBox>) => Object.fromEntries(Object.entries(r).filter(([id]) => !a.b3Below?.has(id)));
		const ar = omit(a.rects), br = omit(b.rects);
		const { why, shorter } = await judgeB4(ar, br, saved, px);
		// Everything outside every tab-level item (both builds' boxes) is exactly the same, over the rows both have.
		const boxes = [...Object.values(ar), ...Object.values(br)];
		const out = await diffOutside(a.png, b.png, boxes);
		if (out.n) why.push(`${out.n} px outside every item differ (first at ${out.first})`);
		else result(`B4 ${key}: outside every item, ${out.area} px compared, 0 differ`);
		if (b9 && looseUsed) {
			// Counted over every comparison of this shot (a pixel compared twice counts twice: never fewer).
			const budget = Math.floor(B9_SHARE * pngArea(a.png));
			if (looseUsed > budget) why.push(`B9: ${looseUsed} px differ by ${aaTol + 1}..${B9_LOOSE_LEVELS} levels, more than ${B9_SHARE * 100}% of the tab (${budget})`);
			else result(`B9 B4 ${key}: ${looseUsed} px differ by ${aaTol + 1}..${B9_LOOSE_LEVELS} levels (at most ${B9_SHARE * 100}% of the tab: ${budget})`);
		}
		looseLv = 0;
		if (aaTolerated) result(`${b9 ? 'B9' : 'B5'} B4 ${key}: ${b9 ? 'a preset picture on this tab' : 'anti-aliasing allowance'}: ${aaTolerated} px differ by 1..${aaTol} levels (none by more)`);
		aaTol = 0;
		if (why.length) { problems.push(`B4 ${key}: ${why.join('; ')}`); continue; }
		for (const t of shorter) items.push({ where, rule: 'B4', item: `folder ${t.id} at its saved size, ${t.shrank.toFixed(1)} px shorter than 3.1 drew it at ${width}; its title bar and its items at their size are 3.1's picture, the rest paged or named in its notes`, expect: { kind: 'placed', id: t.id } });
	}
	aaTol = 0;
	looseLv = 0;
	return { remaining, items, problems };
}

/** Tab-level placements by `path|tab name|index` (48-column cells: 3.1.0's 24-column ones doubled), with names and kinds (the candidate's words). */
type Places = Record<string, { x: number; y: number; w: number; h: number; name?: string; id?: string; folderInside?: boolean; kind?: string }>;
async function tabPlaces(): Promise<Places> {
	const { form, dashboards } = await readServed();
	const out: Places = {};
	for (const d of dashboards) {
		for (const t of d.tabs) {
			tabItems(form, t).forEach((n: any, i: number) => {
				const b = boxOf48(form, n);
				if (!b) return;
				const kind = kindOf(form, n);
				out[`${d.path}|${t.name}|${i}`] = {
					...b, name: n.name, id: n.id, kind,
					folderInside: kind === 'folder' && folderItems(form, n).some((c: any) => kindOf(form, c) === 'folder')
				};
			});
		}
	}
	return out;
}
/**
 * B3: the candidate's tab-level items whose placement is not 3.1's doubled one. Each must be a folder
 * holding a folder made bigger (never smaller, its top edge kept, shifted left only at the tab edge) or
 * an item pushed down by the push rule (ruling K: same size, same x, lower); anything else is a problem (the proof fails, never accepts
 * it). Returns the 3.1 placements of exactly those items (the restored pass serves them) and the items.
 */
async function b3Restore(base: Places): Promise<{ places: Places; items: Accepted[]; problems: string[] }> {
	const cand = await tabPlaces();
	const places: Places = {}, items: Accepted[] = [], problems: string[] = [];
	const grownOn: { where: string; rect: Places[string] }[] = [], pushedOn: { where: string; key: string; rect: Places[string]; now: Places[string] }[] = [];
	for (const [key, c] of Object.entries(cand)) {
		const b = base[key];
		if (!b) { problems.push(`B3: ${key} (${c.name}) has no 3.1 placement`); continue; }
		if (b.name !== c.name || b.kind !== c.kind) { problems.push(`B3: ${key} is ${c.kind} "${c.name}" in the candidate, ${b.kind} "${b.name}" in 3.1`); continue; }
		if (b.x === c.x && b.y === c.y && b.w === c.w && b.h === c.h) continue;
		const where = key.slice(0, key.lastIndexOf('|'));
		const grown = c.kind === 'folder' && c.folderInside && c.w >= b.w && c.h >= b.h && (c.w > b.w || c.h > b.h) && c.y === b.y && c.x <= b.x;
		const pushed = c.w === b.w && c.h === b.h && c.x === b.x && c.y > b.y;
		if (!grown && !pushed) { problems.push(`B3: ${key} (${c.name}) changed ${b.x},${b.y} ${b.w}x${b.h} -> ${c.x},${c.y} ${c.w}x${c.h}: neither grown to its minimum nor pushed down`); continue; }
		places[key] = b;
		const mine = { where, rule: 'B3' as const, item: `${c.kind} "${c.name}" (${c.id}): ${grown ? 'made bigger' : 'pushed down'} ${b.x},${b.y} ${b.w}x${b.h} -> ${c.x},${c.y} ${c.w}x${c.h}`, expect: { kind: 'placed' as const, id: c.id! } };
		items.push(mine);
		if (grown) grownOn.push({ where, rect: c });
		else pushedOn.push({ where, key, rect: b, now: c });
	}
	// A pushed item was pushed by a folder made bigger on the SAME tab (its 3.1 place meets that folder's new
	// box) or, in the cascade, by another pushed item there (its 3.1 place meets that item's new place).
	const meets = (a: { x: number; y: number; w: number; h: number }, b: { x: number; y: number; w: number; h: number }) =>
		a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;
	for (const p of pushedOn) {
		const by = grownOn.some((g) => g.where === p.where && meets(p.rect, g.rect)) ||
			pushedOn.some((o) => o !== p && o.where === p.where && meets(p.rect, o.now));
		if (!by) problems.push(`B3: ${p.key} moved, but neither a folder made bigger nor an item pushed on its tab covers its 3.1 place`);
	}
	if (items.length && !items.some((a) => a.item.includes('made bigger'))) problems.push('B3: items moved but no folder was made bigger');
	return { places, items, problems };
}

/** B15's key for a folder: its dashboard, tab, name and the folder it is in ("" at the tab level). */
const b15Key = (dash: string, tab: string, folder: string, parent: string) => JSON.stringify([dash, tab, folder, parent]);
/**
 * B15: the folders a report's lines name as "had a text colour saved that … never showed" (store convert_words,
 * ChangeTextColourShown: `Dashboard "D", tab "T": the folder "F"[ in the folder "P"] had a text colour saved that
 * HOPS 3.1 never showed. …`), by b15Key. A line of that kind it can't read fails the test.
 */
function textColourShownLines(lines: string[]): Map<string, string> {
	const out = new Map<string, string>();
	const re = /^Dashboard "(.*)", tab "(.*)": the folder "(.*?)"(?: in the folder "(.*)")? had a text colour saved that .+ never showed\. HOPS 3\.2\.0 shows it/;
	for (const l of lines) {
		if (!/had a text colour saved that .+ never showed/.test(l)) continue;
		const m = re.exec(l);
		if (!m) throw new Error(`B15: a report line about a text colour that can't be read: ${l}`);
		out.set(b15Key(m[1], m[2], m[3], m[4] ?? ''), l);
	}
	return out;
}

/**
 * The items in the candidate's stored config (its wire form, as it serves it) that an accepted rule changes, and the
 * stylesheet that puts 3.1.0's colours back on exactly those items (selectors by node / tab id, never broader).
 */
async function acceptedRestore(reportLines: string[]): Promise<{ css: string; items: Accepted[] }> {
	const { form, dashboards } = await readServed();
	if (form !== 'wire') throw new Error(`the accepted items are read from the candidate, not ${running?.which}`);
	const css: string[] = [];
	const items: Accepted[] = [];
	// B15: the folders the report names, by where they are; each must be matched to one served folder, and each served
	// folder of that kind must be named (checked after the walk).
	const named = textColourShownLines(reportLines);
	const matched = new Set<string>();
	const unnamed: string[] = [];
	for (const d of dashboards) {
		const tabs = d.tabs;
		for (const t of tabs) {
			const where = `${d.path}|${t.name}`;
			const tc = ruleChange(t.color, t.textColor);
			if (tc) {
				// The tab bar shows every tab: a tab's change shows on every tab of its dashboard.
				for (const t2 of tabs) items.push({ where: `${d.path}|${t2.name}`, rule: 'B2', item: `tab "${t.name}" (${t.id}) ${tc.stored}: text ${tc.oldText} -> ${tc.newText}, fill ${tc.stored} -> ${tc.fill}`, expect: { kind: 'tab', id: t.id, text: tc.newText, fill: tc.fill } });
				css.push(`[data-tab-button=${q(t.id)}]{--tab-bg:${tc.stored} !important;--tab-text:${tc.oldText} !important}`);
			}
			// `top`: tab-level (B11's bars); `shut`: inside a minimised folder (drawn only in its preview: B8).
			const walk = (nodes: any[], textSetAbove: boolean, top: boolean, shut: boolean, parentName = '') => {
				for (const n of nodes ?? []) {
					if (n?.kind === 'folder') {
						// Its folder part: open, shape, tabPosition and items (its colour and text colour are the item's own).
						const f = n.folder ?? {};
						const open = f.open === true;
						if (top && open && !hasTab(f.shape)) {
							items.push({ where, rule: 'B11', item: `folder "${n.name}" (${n.id}): its bar keeps the tick box's room (13 px) before its icon and name`, expect: { kind: 'flatBar', id: n.id } });
							const bar = `.folder.open[data-node-id=${q(n.id)}]>.folder-header.flat`;
							css.push(`${bar}{--tick-spacer:0px !important}`, `${bar}::before{display:none !important}`);
						} else if (top && open && tabPositionOf(f.tabPosition) === 'left') {
							items.push({ where, rule: 'B11', item: `folder "${n.name}" (${n.id}): its left tab starts its name clear of the tick box`, expect: { kind: 'leftTab', id: n.id } });
							css.push(`.folder.open[data-node-id=${q(n.id)}]>.folder-header>.shape-tab{padding-left:0.6rem !important}`);
						}
						const outline = f.shape === 'folder-outline';
						const own = [`.folder.open[data-node-id=${q(n.id)}]`, `.folder-slot[data-node-id=${q(n.id)}]>.folder-collapsed-tile`, `[data-nested-folder=${q(n.id)}]`];
						const rgb = parseHex31(n.color);
						// A coloured (non-outlined) folder: 3.2's colours (the app's own deriveFolderColours,
						// imported) against 3.1.0's (frozen): text, drawn base and both panels.
						const nw = !outline && rgb ? deriveFolderColours(n.color, n.textColor) : null;
						const o = nw ? folderColours31(rgb!, n.textColor) : null;
						const ch = nw && o && (nw.text !== o.text || nw.base !== o.base || nw.back !== o.back || nw.front !== o.front)
							? { stored: n.color as string, oldText: o.text, newText: nw.text, fill: nw.fill } : null;
						if (top && open && outline && !rgb && n.textColor !== 'light' && n.textColor !== 'dark') {
							// B17: only the lines of its edge, its controls and its tab, never the folder itself.
							items.push({ where, rule: 'B17', item: `folder "${n.name}" (${n.id}), outlined, no colour, Auto, open on the dashboard: its edge and the marks in its bar ${OUTLINE_WHITE}, 3.1's edge ${OUTLINE_31.edge} and marks ${OUTLINE_31.marks}`, expect: { kind: 'outlineWhite', id: n.id, colour: OUTLINE_WHITE } });
							const f = `.folder.open[data-node-id=${q(n.id)}]`;
							css.push(`${f}>.folder-shape[data-folder-shape="folder-outline"] .shape-svg path.panel{stroke:${OUTLINE_31.edge} !important}`,
								`${f}>.folder-header>.folder-controls{color:${OUTLINE_31.marks} !important}`,
								`${f}>.folder-header>.shape-tab{color:${OUTLINE_31.marks} !important}`);
						}
						if (ch && nw && o) {
							items.push({ where, rule: 'B2', item: `folder "${n.name}" (${n.id}) ${ch.stored}${n.textColor ? ` (${n.textColor})` : ''}: text ${ch.oldText} -> ${ch.newText}, fill ${ch.stored} -> ${ch.fill}, panels ${o.back}/${o.front} -> ${nw.back}/${nw.front}`,
								expect: { kind: 'folder', id: n.id, text: nw.text, fill: nw.fill, back: nw.back, base: nw.base } });
							for (const e of own) {
								const s = `${e}>.folder-shape`;
								css.push(`${e}{color:${o.text} !important}`,
									`${s}.rounded .folder-surface-color{background-color:${ch.stored} !important}`,
									`${s} .shape-front .folder-surface-color{background-color:${o.front} !important}`,
									`${s} path.panel.back{fill:${o.back} !important}`,
									`${s} path.panel.front:not([fill^="url("]){fill:${o.front} !important}`,
									`${s} path.panel.body{fill:${o.base} !important}`,
									`${s} path.panel[stroke]:not([stroke="none"]):not([stroke="#0b1020"]):not([stroke^="var("]){stroke:${o.base} !important}`,
									`${s} stop:first-of-type{stop-color:${o.gradient.from} !important}`,
									`${s} stop:last-of-type{stop-color:${o.gradient.to} !important}`);
							}
							// Its tab's text, and its minimised tab's (f09878c3: each tab sets its own colour, so the colour
							// forced on the folder above no longer reaches it).
							css.push(`.folder.open[data-node-id=${q(n.id)}]>.folder-header>.shape-tab{color:${o.text} !important}`,
								`.folder-slot[data-node-id=${q(n.id)}]>.folder-collapsed-tile>.shape-tab.mini-tab{color:${o.text} !important}`);
						} else if (!rgb && !outline && (n.textColor === 'light' || n.textColor === 'dark')) {
							// B15: a Light or Dark text colour on a folder with no colour of its own: 3.1 never showed it.
							const key = b15Key(d.name, t.name, n.name, parentName);
							if (!named.has(key)) unnamed.push(key);
							else {
								matched.add(key);
								const want = deriveFolderColours(n.color, n.textColor).text;
								items.push({ where, rule: 'B15', item: `folder "${n.name}" (${n.id}), no colour, ${n.textColor}: 3.1 drew Auto (the text around it), 3.2 draws ${want}; named in the report`, expect: { kind: 'shownText', id: n.id, text: want } });
								for (const e of own) css.push(`${e}{color:inherit !important}`);
								css.push(`.folder.open[data-node-id=${q(n.id)}]>.folder-header>.shape-tab{color:inherit !important}`,
									`.folder-slot[data-node-id=${q(n.id)}]>.folder-collapsed-tile>.shape-tab.mini-tab{color:inherit !important}`);
							}
						} else if (!rgb && !outline && n.textColor !== 'light' && n.textColor !== 'dark' && textSetAbove) {
							items.push({ where, rule: 'B1', item: `folder "${n.name}" (${n.id}), no colour, Auto, inside a folder that sets its text: text inherited -> var(--text-primary)`, expect: { kind: 'themeText', id: n.id } });
							for (const e of own) css.push(`${e}{color:inherit !important}`);
						}
						// Does this folder set the text its contents sit in (3.1: a colour, or an explicit choice)?
						const sets = textSetAbove || (!outline && !!rgb) || n.textColor === 'light' || n.textColor === 'dark';
						walk(f.items, sets, false, shut || !open, n.name);
					} else if (n?.kind === 'link' || n?.kind === 'note' || n?.kind === 'script') {
						// A tile: a note's shape is its note part's; a note shows its one icon when it has one.
						const note = n.kind === 'note';
						if (note && noteShapeOf(n.note?.shape) === 'plain' && !shut) {
							items.push({ where, rule: 'B13', item: `note tile "${n.name}" (${n.id}): Rounded, its corner --rounded-radius (8 px), 3.1's 0.75rem`, expect: { kind: 'note', id: n.id } });
							css.push(`[data-node-id=${q(n.id)}] .entry-note:not(.shaped-note){border-radius:0.75rem !important}`);
						}
						if (note && typeof n.description === 'string' && n.description.trim() && !n.icon && !isWideNote(n) && !shut) {
							items.push({ where, rule: 'B14', item: `note tile "${n.name}" (${n.id}): square, with body text: More… where a small tile drops its body (3.1 said nothing)`, expect: { kind: 'noteMore', id: n.id } });
							css.push(`[data-node-id=${q(n.id)}] .note-more{display:none !important}`);
						}
						if (note && typeof n.description === 'string' && n.description.trim()) {
							items.push({ where, rule: 'B10', item: `note tile "${n.name}" (${n.id}): its text at --font-small (0.875rem), 3.1's 0.9rem`, expect: { kind: 'placed', id: n.id } });
							css.push(`[data-node-id=${q(n.id)}] .note-body{font-size:0.9rem !important}`);
						}
						const ch = ruleChange(n.color, n.textColor);
						if (ch) {
							items.push({ where, rule: 'B2', item: `tile "${n.name}" (${n.id}) ${ch.stored}: text ${ch.oldText} -> ${ch.newText}, fill ${ch.stored} -> ${ch.fill}`, expect: { kind: 'tile', id: n.id, text: ch.newText, fill: ch.fill } });
							css.push(`[data-node-id=${q(n.id)}] .entry.custom-color{--tile-text:${ch.oldText} !important}`,
								`[data-node-id=${q(n.id)}] .entry.custom-color>.entry-bg{background-color:${ch.stored} !important}`);
						}
					} else {
						// Never passed over quietly: an item this proof can't judge fails it.
						throw new Error(`${where}: the candidate serves an item of a kind the proof doesn't know: ${JSON.stringify(n?.kind)} (${n?.id})`);
					}
				}
			};
			walk(tabItems(form, t), false, true, false);
			if (!tabItems(form, t).length) {
				// B16: a tab with no items draws its "No tiles yet." line; the restored pass hides exactly that line.
				items.push({ where, rule: 'B16', item: `tab "${t.name}" (${t.id}) has no items: its "No tiles yet." line (${EMPTY_TAB_LINE}), where 3.1 drew nothing; nothing else may be drawn there`, expect: { kind: 'emptyTab', id: t.id } });
				css.push(b16Css(t.id));
			}
		}
	}
	expect([...named.keys()].filter((k) => !matched.has(k)), 'B15: every folder the report names as having a text colour 3.1 never showed is found').toEqual([]);
	expect(unnamed, 'B15: every folder with a Light or Dark text colour and no colour of its own is named in the report').toEqual([]);
	return { css: css.join('\n'), items };
}

/**
 * The accepted-difference check for one comparison: `bad` are the plain differences, `restored` the
 * differences that remain with 3.1.0's colours forced on the listed items (must be none), and every
 * differing shot must be on a tab where an accepted rule lists an item.
 */
function judge(name: string, bad: string[], restored: string[], accepted: { items: Accepted[] }): string[] {
	const problems: string[] = [...restored.map((r) => `NOT EXPLAINED (still differs with 3.1.0's colours forced on the listed items and B3's items at their 3.1 placements): ${r}`)];
	const wheres = new Set(accepted.items.map((a) => a.where));
	for (const b of bad) {
		const key = b.slice(0, b.indexOf(':'));
		const where = key.slice(0, key.lastIndexOf('|'));
		if (!wheres.has(where)) problems.push(`NOT EXPLAINED (no accepted item on this tab): ${b}`);
	}
	result(`${name}: ${bad.length} shot(s) differ, each only by an accepted rule (with 3.1.0's colours forced on the listed items: ${restored.length} differ)`);
	for (const b of bad) result(`  accepted difference: ${b.replace(/ -> .*$/, '')}`);
	const seen = new Set<string>();
	for (const a of accepted.items) {
		const line = `  ${a.rule} ${a.where}: ${a.item}`;
		if (!seen.has(line)) { seen.add(line); result(line); }
	}
	return problems;
}

// ---------------------------------------------------------------- the stored data after the upgrade

/** The candidate's upgrade report, each line with the group the page shows it under (Settings › Global settings, "Show the report"). */
async function upgradeList(api: Api): Promise<NoticeLine[]> {
	const cfg = await api.ok('GET', '/api/config');
	const n = (cfg.notices ?? []).filter((x: { kind?: string }) => x.kind === 'upgrade-changes');
	expect(n.length, 'the candidate has one upgrade report').toBe(1);
	return (n[0].lines as NoticeLine[]).map((l) => ({ ...l, text: lineWords(l) }));
}

/** A line the upgrade's list must hold: the group the page shows it under, its words, and what in the source causes it. */
type WantLine = { group: LineGroup; words: RegExp; cause: string };

/**
 * The upgrade's list is exactly what the source should cause: each line is one wanted line (its group and words), and
 * each wanted line is there exactly once. A line nothing in the source causes fails the test, as does one missing.
 */
function expectListing(lines: NoticeLine[], want: WantLine[], label: string): void {
	const problems: string[] = [];
	const used = new Set<number>();
	for (const l of lines) {
		const hits = want.map((w, i) => (w.group === l.group && w.words.test(l.text) ? i : -1)).filter((i) => i >= 0);
		if (hits.length !== 1) problems.push(`${hits.length ? 'matched ' + hits.length + ' times' : 'not expected'} (${l.group}): ${l.text}`);
		for (const i of hits) {
			if (used.has(i)) problems.push(`wanted once, there again (${want[i].cause}): ${l.text}`);
			used.add(i);
		}
	}
	want.forEach((w, i) => { if (!used.has(i)) problems.push(`missing (${w.group}, ${w.cause}): ${w.words}`); });
	expect(problems, `${label}: the upgrade's list is exactly what the source causes (lines: ${lines.map((l) => `[${l.group}] ${l.text}`).join(' | ')})`).toEqual([]);
	result(`${label}: the upgrade's list has exactly the ${lines.length} lines the source causes (${lines.filter((l) => l.group === 'look-at').length} to look at)`);
}

/**
 * Check database (Settings › Database › Check database: the full check, with every backup's file) through the
 * candidate's own API, waited for to its end. It must find nothing: the file sound, every part run and clean, the
 * data checked, and nothing in the backups folder for the admin to delete.
 */
async function expectCheckDatabaseClean(api: Api, label: string): Promise<void> {
	const before = (await api.ok('GET', '/api/backups/check')).last?.checkedAt ?? '';
	const asked = await api.ok('POST', '/api/backups/check');
	expect(asked.started, `${label}: Check database started`).toBe(true);
	let last: any;
	await expect.poll(async () => {
		const st = await api.ok('GET', '/api/backups/check');
		last = st.last;
		return !st.running && last?.trigger === CHECK_TRIGGERS.byButton && last.checkedAt !== before;
	}, { message: `${label}: Check database finished`, timeout: 60_000 }).toBe(true);
	expect({ outcome: last.outcome, physical: last.physical, full: last.full, dataChecked: last.dataChecked, count: last.count,
		findings: last.findings ?? [], unchecked: last.unchecked ?? [], skipped: last.skipped ?? [] },
	`${label}: Check database found nothing`).toEqual({ outcome: CHECK_OUTCOME.ok, physical: PHYSICAL_STATE.sound, full: true,
		dataChecked: true, count: 0, findings: [], unchecked: [], skipped: [] });
	const parts = last.parts as { part: string; state: string; problems: number; backupsChecked?: number; uncheckedBackups?: unknown[]; files?: Record<string, number | string> }[];
	expect(parts.map((p) => p.part), `${label}: every part ran`).toEqual([...CHECK_PARTS, BACKUPS_PART]);
	expect(parts.filter((p) => p.state !== PART_STATE.ok || p.problems !== 0).map((p) => `${p.part}: ${p.state}, ${p.problems}`), `${label}: every part is clean`).toEqual([]);
	const b = parts.find((p) => p.part === BACKUPS_PART)!;
	expect(b.uncheckedBackups ?? [], `${label}: every backup file was checked`).toEqual([]);
	expect(Object.entries(b.files ?? {}).filter(([, v]) => v !== 0 && v !== '' && v !== undefined), `${label}: nothing in the backups folder to delete`).toEqual([]);
	result(`${label}: Check database found nothing (${parts.length} parts, ${b.backupsChecked ?? 0} backup files checked, ${last.tookMs} ms)`);
}

/** A database's tables, columns, rules and indexes, as SQLite keeps each one's definition, and its version marks. */
function schemaOf(db: string): string[] {
	const out = execFileSync('python3', ['-I', '-c', `
import json, sqlite3, sys
c = sqlite3.connect("file:" + sys.argv[1] + "?mode=ro", uri=True)
rows = c.execute("SELECT type, name, tbl_name, coalesce(sql, '') FROM sqlite_master WHERE name NOT LIKE 'sqlite\\\\_%' ESCAPE '\\\\' ORDER BY type, name").fetchall()
marks = ["user_version %d" % c.execute("PRAGMA user_version").fetchone()[0], "application_id %d" % c.execute("PRAGMA application_id").fetchone()[0]]
print(json.dumps(marks + [" | ".join(r) for r in rows]))
`, db], { encoding: 'utf8' });
	return JSON.parse(out);
}

/** A fresh candidate install's data folder (started once, then stopped): the schema and files every upgrade must end with. */
async function freshCandidate(): Promise<{ dir: string; schema: string[] }> {
	const dir = path.join(RUN, 'fresh-candidate');
	if (!fs.existsSync(`${dir}.done`)) {
		removeIfThere(dir);
		seedPort(dir);
		await start('new', dir, 'fresh-candidate');
		await stop();
		fs.writeFileSync(`${dir}.done`, '');
	}
	return { dir, schema: schemaOf(path.join(dir, 'hops.db')) };
}

/** The database (stopped) is exactly the schema a fresh candidate install makes: the same tables, columns, rules and indexes, and no old table left. */
async function expectFreshSchema(dir: string, label: string): Promise<void> {
	const fresh = await freshCandidate();
	const got = schemaOf(path.join(dir, 'hops.db'));
	expect({ notInFresh: got.filter((x) => !fresh.schema.includes(x)), missing: fresh.schema.filter((x) => !got.includes(x)) },
		`${label}: the database is exactly a fresh install's schema`).toEqual({ notInFresh: [], missing: [] });
	expect(got, `${label}: in the same order`).toEqual(fresh.schema);
	result(`${label}: the database is exactly a fresh install's schema (${got.length - 2} tables and indexes)`);
}

/** Every file and folder under dir, as paths relative to it ('/' between parts; a folder ends in '/'). */
function filesUnder(dir: string): string[] {
	const out: string[] = [];
	const walk = (rel: string) => {
		for (const e of fs.readdirSync(path.join(dir, rel), { withFileTypes: true })) {
			const r = rel ? `${rel}/${e.name}` : e.name;
			if (e.isDirectory()) { out.push(r + '/'); walk(r); } else out.push(r);
		}
	};
	walk('');
	return out.sort();
}

const sha256 = (file: string) => createHash('sha256').update(fs.readFileSync(file)).digest('hex');

/**
 * After the upgrade (HOPS stopped), the old release's files are gone and the data folder holds only what today's
 * HOPS keeps there: each top-level name is one a fresh candidate install has, or its pictures, reports or backups
 * folder; the backups folder holds only the backups in the candidate's list; everything the old release wrote but its
 * database and its backups is gone, unless a fresh install writes it too; and `pictures/` holds each picture once.
 */
async function expectOldFilesGone(seedDir: string, dir: string, backups: string[], label: string): Promise<{ pictures: number }> {
	const fresh = new Set(filesUnder((await freshCandidate()).dir));
	const now = filesUnder(dir);
	const dbFile = (f: string) => /^hops\.db(-wal|-shm)?$/.test(f);
	const today = (f: string) => dbFile(f) || fresh.has(f) || /^(pictures|reports)\/([^/]+)?$/.test(f) || f === 'backups/' ||
		(f.startsWith('backups/') && backups.includes(f.slice('backups/'.length)));
	expect(now.filter((f) => !today(f)), `${label}: the data folder holds only today's files (it holds ${now.join(', ')})`).toEqual([]);
	const old = filesUnder(seedDir).filter((f) => !dbFile(f) && !fresh.has(f) && !(f.startsWith('backups/') && backups.includes(f.slice('backups/'.length))) && f !== 'backups/');
	expect(old.filter((f) => now.includes(f)), `${label}: every file the old release wrote is gone (it wrote ${old.join(', ') || 'none'})`).toEqual([]);
	const pics = now.filter((f) => /^pictures\/[^/]+$/.test(f));
	const prints = pics.map((f) => sha256(path.join(dir, f)));
	expect(pics.filter((_, i) => prints.indexOf(prints[i]) !== i), `${label}: pictures/ holds each picture once`).toEqual([]);
	result(`${label}: the old release's files are gone (${old.length} of them: ${old.join(', ') || 'none'}); pictures/ holds ${pics.length} picture(s), each once`);
	return { pictures: pics.length };
}

/**
 * In place equals by import: the dashboards the candidate upgraded in place and the ones it imported from the same
 * release's export are the same, read from the candidate's own export of each (its "hops" file). Left aside, as local
 * to each install: the ids (an import gives everything an id of its own; things are paired by path and by place), the
 * revision and the place in the dashboards list (the import adds after the install's own), and the number in a
 * picture of yours' pointer (each install numbers its own pictures).
 */
function expectSameAsInPlace(inPlaceFile: string, importedFile: string, label: string): void {
	if (!fs.existsSync(inPlaceFile)) throw new Error(`${label}: ${inPlaceFile} is missing: the in-place test of this source runs first (run the whole proof)`);
	const read = (f: string) => {
		const doc = JSON.parse(fs.readFileSync(f, 'utf8'));
		expectOwnExport(doc, `${path.basename(f)} is the candidate's own file`);
		return (doc.content.dashboards as any[]).filter((d) => !ADDED_SAMPLE.test(d.id)).sort((a, b) => a.path.localeCompare(b.path));
	};
	const local = (v: any): any => {
		if (Array.isArray(v)) return v.map(local);
		if (v && typeof v === 'object') {
			const o: any = {};
			for (const [k, x] of Object.entries(v)) {
				if (k === 'id' || k === 'revision' || k === 'position') continue;
				o[k] = local(x);
			}
			return o;
		}
		return typeof v === 'string' ? v.replace(/^(yours):\d+$/, '$1:#') : v;
	};
	const a = read(inPlaceFile).map(local), b = read(importedFile).map(local);
	expect(b.map((d: any) => d.path), `${label}: the same dashboards`).toEqual(a.map((d: any) => d.path));
	a.forEach((d: any, i: number) => expect(b[i], `${label}: ${d.path} imported is as upgraded in place`).toEqual(d));
	result(`${label}: in place equals by import (${a.length} dashboards, ids, revisions, places and picture numbers aside)`);
}

// The picture "at another website" the listing fixtures use (fixtures/listing-pictures.json): served by this test on
// this computer only (127.0.0.1), so the upgrade copies it in. Any other address answers 404.
const LISTING_PICTURES = JSON.parse(fs.readFileSync(path.join(HERE, 'fixtures/listing-pictures.json'), 'utf8')) as { copiedAddress: string; outsideAddress: string; uploaded: string; copied: string };
let pictureServer: Server | null = null;
const pictureFetches: string[] = [];
async function servePicture(): Promise<void> {
	if (pictureServer) return;
	const u = new URL(LISTING_PICTURES.copiedAddress);
	const png = Buffer.from(LISTING_PICTURES.copied, 'base64');
	pictureServer = createServer((req, res) => {
		pictureFetches.push(req.url ?? '');
		if (req.url === u.pathname) { res.writeHead(200, { 'Content-Type': 'image/png', 'Content-Length': png.length }); res.end(png); return; }
		res.writeHead(404); res.end();
	});
	await new Promise<void>((ok, fail) => { pictureServer!.once('error', fail); pictureServer!.listen(Number(u.port), '127.0.0.1', () => ok()); });
}

// ---------------------------------------------------------------- seeding

/** A 3.x source: a fresh install (its Sample) plus the v3 fixture; returns the seeded folder and X's full export. */
async function seed3(which: '3.0.1' | '3.1.0'): Promise<{ dir: string; exportFile: string }> {
	const dir = path.join(RUN, `seed-${which}`);
	const exportFile = path.join(RUN, `export-${which}.json`);
	if (fs.existsSync(`${dir}.done`)) return { dir, exportFile }; // seeded earlier in this run
	// A folder without its .done marker is a half-made seed from a failed attempt: start again.
	removeIfThere(dir);
	removeIfThere(exportFile);
	seedPort(dir);
	await start(which, dir, `seed-${which}`);
	const api = await Api.signIn();
	await importOk(api, FIX_V3);
	const exp = await api.exportFull(exportFile);
	expect(exp.config.layoutVersion, `${which} exports layout version 2`).toBe(2);
	await stop();
	fs.writeFileSync(`${dir}.done`, '');
	return { dir, exportFile };
}

/**
 * 2.2.1 runs only to seed data, only inside a Docker container with `--network none` (loopback
 * only; 2.2.1 has no multicast switch): a fresh install plus the v2 fixture, then its v2 export.
 * The container runs as the host user on the bind-mounted data folder and is removed afterwards.
 */
const SEED_IMAGE = 'node:24-alpine';
function docker(args: string[], what: string): string {
	const r = spawnSync('docker', args, { encoding: 'utf8', timeout: 120_000 });
	if (r.status !== 0) throw new Error(`docker ${what} failed (exit ${r.status}): ${(r.stderr || r.stdout || '').trim()}`);
	return r.stdout;
}

/** A release running in its seeding container: one call to its API there (hops-call.mjs), or a script of this folder. */
interface Container {
	/** One call; the answer's body. `json`: a JSON body; `file`: a multipart upload of a file in the run folder (seen at /out). */
	call(method: string, p: string, opts?: { json?: unknown; file?: { name: string; type: string; fields?: Record<string, string> } }): string;
	json(method: string, p: string, opts?: { json?: unknown; file?: { name: string; type: string; fields?: Record<string, string> } }): any;
	/** Run `script` (a file of this folder, seen at /upgrade) there with `args`; what it printed. */
	script(script: string, args: string[]): string;
}

/**
 * Run release `which` on `dir` inside a seeding container (`--network none`: loopback only, proved before it starts),
 * wait until it answers (and is the release asked for), do `body` with it, then stop that release cleanly (its
 * database closed) and remove the container. The run folder is /out, the data folder /data, this folder /upgrade. The
 * container runs as the host user; the binary is bind-mounted read-only.
 */
async function withContainer<T>(which: Which, dir: string, label: string, body: (c: Container) => Promise<T> | T): Promise<T> {
	const name = `hops-upgrade-${label}-${process.pid}`;
	const uid = `${process.getuid!()}:${process.getgid!()}`;
	const jar = `/out/${label}.cookies.json`;
	// --pull never: the image must already be here (a missing one fails the test; nothing is downloaded).
	docker(['run', '-d', '--rm', '--init', '--pull', 'never', '--name', name, '--network', 'none', '--user', uid,
		'-e', 'HOME=/tmp',
		'-v', `${BIN[which]}:/hops/hops:ro`,
		'-v', `${dir}:/data`,
		'-v', `${HERE}:/upgrade:ro`,
		'-v', `${RUN}:/out`,
		SEED_IMAGE, 'sleep', '600'], 'run');
	const exec = (args: string[]) => spawnSync('docker', ['exec', name, ...args], { encoding: 'utf8', timeout: 120_000 });
	const c: Container = {
		call(method, p, opts) {
			const how = opts?.json !== undefined ? ['json', JSON.stringify(opts.json)]
				: opts?.file ? ['file', `/out/${opts.file.name}`, opts.file.type, ...Object.entries(opts.file.fields ?? {}).map(([k, v]) => `${k}=${v}`)] : [];
			const r = exec(['node', '/upgrade/hops-call.mjs', String(PORT), jar, method, p, ...how]);
			if (r.status !== 0) throw new Error(`${which} in its container: ${method} ${p}: ${r.status === 2 ? "HOPS doesn't answer" : (r.stdout || r.stderr).trim()}`);
			return r.stdout;
		},
		json(method, p, opts) {
			const text = c.call(method, p, opts);
			return text ? JSON.parse(text) : null;
		},
		script(script, args) {
			return docker(['exec', name, 'node', `/upgrade/${script}`, ...args], script);
		}
	};
	try {
		// No network but loopback, proved before the release starts.
		const nets = docker(['exec', name, 'ls', '/sys/class/net'], 'exec ls').split(/\s+/).filter(Boolean);
		expect(nets, `the ${which} container has loopback only`).toEqual(['lo']);
		const routes = docker(['exec', name, 'cat', '/proc/net/route'], 'exec route').trim().split('\n').slice(1).filter(Boolean);
		expect(routes, `the ${which} container has no routes`).toEqual([]);
		// 2.2.1 has no multicast switch (the container has no network for it to reach); the 3.x builds have one.
		const flags = which === '2.2.1' ? '' : ' --no-lan-multicast';
		docker(['exec', '-d', name, 'sh', '-c', `exec /hops/hops --data /data --host 127.0.0.1${flags} >>/out/${label}.log 2>&1`], 'exec hops');
		await expect.poll(() => exec(['node', '/upgrade/hops-call.mjs', String(PORT), jar, 'GET', '/api/health']).status,
			{ message: `${which} answers in its container (see ${label}.log)`, timeout: 30_000 }).toBe(0);
		expect(c.json('GET', '/api/version').version, `the ${which} binary reports its version`).toBe(which);
		const out = await body(c);
		// Stop the release cleanly (its database is closed) before the folder is copied.
		docker(['exec', name, 'sh', '-c', 'kill -TERM $(pidof hops); for i in $(seq 100); do pidof hops >/dev/null || exit 0; sleep 0.1; done; exit 1'], 'stop hops');
		return out;
	} finally {
		const rm = spawnSync('docker', ['rm', '-f', name], { encoding: 'utf8' });
		if (rm.status !== 0 && !/No such container/i.test(rm.stderr)) {
			console.log(`[upgrade] WARNING: docker rm -f ${name} failed (exit ${rm.status}): ${rm.stderr.trim()}; remove it by hand`);
		}
	}
}

/** Sign in to a release in its container as the seed's admin (a fresh install's admin/admin is changed to PASSWORD). */
function signInThere(c: Container): void {
	let login: any;
	try {
		login = c.json('POST', '/api/auth/login', { json: { username: 'admin', password: PASSWORD } });
	} catch {
		login = c.json('POST', '/api/auth/login', { json: { username: 'admin', password: PASSWORD_OLD } });
		if (login.mustChangePassword) c.json('POST', '/api/auth/change-password', { json: { oldPassword: PASSWORD_OLD, newPassword: PASSWORD } });
	}
}

async function seed2(): Promise<{ dir: string; exportFile: string }> {
	assertNoStatusChecks(FIX_V2);
	const dir = path.join(RUN, 'seed-2.2.1');
	const exportFile = path.join(RUN, 'export-2.2.1.json');
	if (fs.existsSync(`${dir}.done`)) return { dir, exportFile };
	// A folder without its .done marker is a half-made seed from a failed attempt: start again.
	removeIfThere(dir);
	removeIfThere(exportFile);
	seedPort(dir);
	await withContainer('2.2.1', dir, 'seed-2.2.1', (c) => {
		console.log(`[upgrade] ${c.script('seed-221.mjs', [String(PORT), '/upgrade/fixtures/v2-layouts.json',
			'/out/export-2.2.1.json', '/out/seed-2.2.1.import.json', PASSWORD]).trim()}`);
	});
	const exp = JSON.parse(fs.readFileSync(exportFile, 'utf8'));
	expect(Array.isArray(exp.dashboards) && exp.dashboards.length > 0, '2.2.1 exported its dashboards').toBe(true);
	expect(exp.dashboards.map((d: any) => d.name), '2.2.1 holds the fixture').toEqual(expect.arrayContaining(['V2 home', 'V2 second']));
	fs.writeFileSync(`${dir}.done`, '');
	return { dir, exportFile };
}

/**
 * A source holding one of each group of the upgrade's list: a fresh install of the release, seeded inside its own
 * container (`--network none`), and the release's export of it. Into it: the listing fixture (v2 or v3, made by
 * fixtures/generate.py), then, through the release's own API (what its screens do), what a fixture alone can't hold:
 * - the same picture uploaded twice as an icon of yours (two entries, as the release's icon picker makes them: some
 *   releases add the entry with the upload, others when it is saved; in Uploads where the release has that category,
 *   else the first, as 2.2.1's picker does), and once as a background;
 * - 2.2.1 only (3.x refuses it): a built-in icon category and a built-in icon renamed;
 * - 3.0.1 and 3.1.0 only (2.2.1 has no Discovery): a Discovery scan of the container's own loopback, run to its end.
 */
async function seedListing(which: '2.2.1' | '3.0.1' | '3.1.0'): Promise<{ dir: string; exportFile: string }> {
	const fixture = which === '2.2.1' ? 'v2-listing.json' : 'v3-listing.json';
	assertNoStatusChecks(path.join(HERE, 'fixtures', fixture));
	const dir = path.join(RUN, `listing-seed-${which}`);
	const exportFile = path.join(RUN, `listing-export-${which}.json`);
	if (fs.existsSync(`${dir}.done`)) return { dir, exportFile };
	// A folder without its .done marker is a half-made seed from a failed attempt: start again.
	removeIfThere(dir);
	removeIfThere(exportFile);
	seedPort(dir);
	fs.copyFileSync(path.join(HERE, 'fixtures', fixture), path.join(RUN, fixture));
	fs.writeFileSync(path.join(RUN, 'listing-uploaded.png'), Buffer.from(LISTING_PICTURES.uploaded, 'base64'));
	await withContainer(which, dir, `listing-seed-${which}`, async (c) => {
		signInThere(c);
		c.json('POST', '/api/config/import', { file: { name: fixture, type: 'application/json' } });
		const list = (raw: any, key: string): any[] => (Array.isArray(raw) ? raw : raw?.[key] ?? []);
		const cats = list(c.json('GET', '/api/icon-categories'), 'categories');
		const uploads = (cats.find((k) => k.id === 'uploads') ?? [...cats].sort((x, y) => (x.order ?? 0) - (y.order ?? 0))[0]).id;
		for (const [id, name] of [['listing-logo-1', 'Listing logo'], ['listing-logo-2', 'Listing logo again']]) {
			const up = c.json('POST', '/api/icons/upload', { file: { name: 'listing-uploaded.png', type: 'image/png' } });
			if (!list(c.json('GET', '/api/icons'), 'icons').some((i) => i.imageUrl === up.url)) {
				c.json('POST', '/api/icons', { json: { id, name, icon: '', categoryId: uploads, imageUrl: up.url } });
			}
		}
		c.json('POST', '/api/backgrounds', { file: { name: 'listing-uploaded.png', type: 'image/png', fields: { name: 'Listing background' } } });
		if (which === '2.2.1') {
			const media = cats.find((k) => k.id === 'media');
			expect(media, '2.2.1 has its built-in "media" icon category').toBeTruthy();
			c.json('PUT', '/api/icon-categories/media', { json: { name: 'Films and TV', icon: media.icon, order: media.order } });
			const builtIn = list(c.json('GET', '/api/icons'), 'icons').find((i) => i.isPreset && i.icon && i.categoryId === 'media');
			expect(builtIn, '2.2.1 has a built-in icon in "media"').toBeTruthy();
			c.json('PUT', `/api/icons/${encodeURIComponent(builtIn.id)}`, { json: { name: `My ${builtIn.name}`, icon: builtIn.icon, categoryId: builtIn.categoryId, color: builtIn.color ?? null } });
		} else {
			const scan = c.json('POST', '/api/discovery/scans', { json: { cidr: '127.0.0.1/32', intensity: 'light', label: 'Listing scan' } });
			const id = (scan.scan ?? scan).id as string;
			let state = '';
			await expect.poll(() => (state = c.json('GET', `/api/discovery/scans/${encodeURIComponent(id)}`).scan.state),
				{ message: `${which}'s Discovery scan of its own loopback ends`, timeout: 120_000 }).not.toMatch(/^(pending|running)$/);
			expect(state, `${which}'s Discovery scan ran to its end`).toBe('complete');
		}
		fs.writeFileSync(exportFile, c.call('GET', '/api/config/export'));
	});
	fs.writeFileSync(`${dir}.done`, '');
	return { dir, exportFile };
}

// ---------------------------------------------------------------- the proof

/** One summary line per result, kept in the run folder (workers may restart after a failure). */
function result(line: string) {
	console.log(`[upgrade] ${line}`);
	fs.appendFileSync(path.join(RUN, 'summary.txt'), line + '\n');
}
const seedFor = async (name: '2.2.1' | '3.0.1' | '3.1.0') => (name === '2.2.1' ? seed2() : seed3(name));
const CANDIDATE_EXPORT = () => path.join(RUN, 'inplace-3.1.0-candidate-export-1.json');

test.beforeAll(async ({ browser }) => {
	for (const [k, b] of Object.entries(BIN)) {
		if (!fs.existsSync(b)) throw new Error(`missing ${k} binary ${b}: run upgrade/prepare-old.sh and upgrade/build-new.sh first`);
	}
	fs.mkdirSync(RUN, { recursive: true });
	console.log(`[upgrade] run folder ${RUN}`);
	// The candidate must be this tree: built from HEAD, and no source newer than the binary.
	const built = fs.readFileSync(`${BIN.new}.commit`, 'utf8').trim();
	const head = execFileSync('git', ['-C', REPO, 'rev-parse', 'HEAD'], { encoding: 'utf8' }).trim();
	expect(built, `${BIN.new} was built from HEAD (run upgrade/build-new.sh)`).toBe(head);
	const info = execFileSync('go', ['version', '-m', BIN.new], { encoding: 'utf8' });
	expect(info, `${BIN.new}'s embedded build commit is HEAD`).toContain(`vcs.revision=${head}`);
	const newer = execFileSync('find', [path.join(REPO, 'backend/cmd'), path.join(REPO, 'backend/internal'), path.join(REPO, 'frontend/src'), path.join(REPO, 'frontend/static'),
		'-type', 'f', '-newer', BIN.new, '-not', '-path', '*/internal/web/build/*', '-print', '-quit'], { encoding: 'utf8' }).trim();
	expect(newer, `no source is newer than ${BIN.new} (rebuild with upgrade/build-new.sh)`).toBe('');
	const dirty = execFileSync('git', ['-C', REPO, 'status', '--porcelain', '--untracked-files=no'], { encoding: 'utf8' }).trim() !== '';
	const summary = path.join(RUN, 'summary.txt');
	if (!fs.existsSync(summary) || !fs.readFileSync(summary, 'utf8').includes('candidate: ')) {
		result(`candidate: ${BIN.new} built from ${head}${dirty ? ' (working tree has uncommitted changes)' : ' (clean tree)'}; ${/vcs\.modified=true/.test(info) ? 'binary vcs.modified=true' : 'binary vcs.modified=false'}`);
	}
	const ctx = await browser.newContext();
	diffPage = await ctx.newPage();
});

test.afterAll(async () => {
	await stop();
	await new Promise<void>((ok) => (pictureServer ? pictureServer.close(() => ok()) : ok()));
	await diffPage?.context().close();
});

test.afterEach(async () => {
	await stop(); // never leave a process behind a failed test
	b6Ids = new Map();
});

const SOURCES: { name: '2.2.1' | '3.0.1' | '3.1.0'; upgradeBackup: string }[] = [
	// One name for every upgrade backup (owner, 2026-11-28): "Before the upgrade to <release>".
	{ name: '3.1.0', upgradeBackup: '_pre-upgrade-to-3.' },
	{ name: '3.0.1', upgradeBackup: '_pre-upgrade-to-3.' },
	{ name: '2.2.1', upgradeBackup: '_pre-upgrade-to-3.' }
];

for (const src of SOURCES) {
	test(`${src.name} data upgraded in place draws exactly as 3.1.0 draws it`, async ({ browser }) => {
		const seed = await seedFor(src.name);
		const a = path.join(RUN, `inplace-${src.name}-A-baseline`);
		const b = path.join(RUN, `inplace-${src.name}-B-candidate`);
		copyDir(seed.dir, a);
		copyDir(seed.dir, b);

		await start('3.1.0', a, `inplace-${src.name}-baseline`);
		const base = await shootAll(browser, `3.1.0 on ${src.name} data`);
		const places31 = await tabPlaces();
		await stop();

		await start('new', b, `inplace-${src.name}-candidate`);
		let api = await Api.signIn();
		await expectSampleAddedOnce(api, `in place ${src.name}, first start`, 'upgrade');
		await expectOutsideIconRemoved(api, `in place ${src.name}`);
		expectListing(await upgradeList(api), INPLACE_WANT[src.name], `in place ${src.name}`);
		await expectCheckDatabaseClean(api, `in place ${src.name}`);
		const backups1 = await api.backups();
		const upg = backups1.filter((x) => x.name.includes(src.upgradeBackup));
		expect(upg.length, `the candidate took one ${src.upgradeBackup} backup (backups: ${backups1.map((x) => x.name).join(', ')})`).toBe(1);
		expect(upg[0].pinned, `${src.upgradeBackup} is pinned (kept until you delete it)`).toBe(true);
		const accepted = await acceptedRestore(await upgradeLines(api));
		const b3 = await b3Restore(places31);
		expect(b3.problems, `in place ${src.name}: every placement change is B3`).toEqual([]);
		// B4's saved sizes: what the restored pass below is served (B3's items at their 3.1 placements).
		const saved = await servedBoxes(undefined, b3.places);
		accepted.items.push(...b3.items);
		const cand = await shootAll(browser, `candidate on ${src.name} data`, undefined, accepted.items);
		const candRestored = await shootAll(browser, `candidate on ${src.name} data, 3.1.0 colours forced on the accepted items, B3's at their 3.1 places`, accepted.css, undefined, undefined, b3.places);
		const doc1 = await api.exportFull(path.join(RUN, `inplace-${src.name}-candidate-export-1.json`));
		expectOwnExport(doc1, 'the candidate exports its own "hops" file');
		await stop();

		// A second start changes nothing: same document, no second upgrade backup.
		await start('new', b, `inplace-${src.name}-candidate-2nd`);
		api = await Api.signIn();
		await expectSampleAddedOnce(api, `in place ${src.name}, second start`, 'second start');
		// Never again by itself: still the one list (Task 195).
		await expectOutsideIconRemoved(api, `in place ${src.name}, second start`);
		const doc2 = await api.exportFull(path.join(RUN, `inplace-${src.name}-candidate-export-2.json`));
		delete doc1.exportedAt; delete doc2.exportedAt;
		expect(doc2, 'a second start leaves the stored document as it was').toEqual(doc1);
		const backups2 = await api.backups();
		expect(backups2.filter((x) => x.name.includes(src.upgradeBackup)).map((x) => x.name), 'no second upgrade backup').toEqual(upg.map((x) => x.name));
		expect(backups2.filter((x) => /pre-(3\.2-upgrade|v3-migration|upgrade-to-)/.test(x.name)).length, 'no other upgrade backup').toBe(1);
		const newOnes = backups2.map((x) => x.name).filter((n) => !backups1.some((x) => x.name === n));
		await stop();
		// What the upgrade stored: exactly a fresh install's schema, and no old file left.
		await expectFreshSchema(b, `in place ${src.name}`);
		await expectOldFilesGone(seed.dir, b, backups2.map((x) => x.name), `in place ${src.name}`);

		const bad = await compare(`inplace-${src.name}`, base, cand, accepted.items);
		const restored0 = await compare(`inplace-${src.name}-restored`, base, candRestored, accepted.items, true);
		const b4 = await explainB4(restored0, base, candRestored, saved);
		expect(b4.problems, `in place ${src.name}: every B4 shot differs only by a folder at its saved size and the move up below it`).toEqual([]);
		accepted.items.push(...b4.items);
		const restored = b4.remaining;
		result(`in place ${src.name}: ${base.shots.length} shots, ${bad.length} differ; backup ${upg[0].name}; 2nd start new backups: ${newOnes.join(', ') || 'none'}; B4: ${restored0.length - restored.length} shot(s)`);
		expect(judge(`in place ${src.name}`, bad, restored, accepted), `in place ${src.name}: every screenshot pixel-identical but for the accepted differences`).toEqual([]);
	});

	test(`${src.name} export imported draws exactly as 3.1.0 draws it`, async ({ browser }) => {
		const seed = await seedFor(src.name);
		const base = await importAndShoot(browser, '3.1.0', seed.exportFile, `import-${src.name}`);
		const imported = path.join(RUN, `import-${src.name}-candidate-export.json`);
		const cand = await importAndShoot(browser, 'new', seed.exportFile, `import-${src.name}`, undefined, base, imported);
		// In place equals by import: the same dashboards as the in-place upgrade of the same data stored.
		expectSameAsInPlace(path.join(RUN, `inplace-${src.name}-candidate-export-1.json`), imported, `by import ${src.name}`);
		alignIds(base, cand, `import-${src.name}`);
		const bad = await compare(`import-${src.name}`, base, cand, cand.accepted!.items);
		const restored0 = await compare(`import-${src.name}-restored`, base, cand.restored!, cand.accepted!.items, true);
		const b4 = await explainB4(restored0, base, cand.restored!, cand.saved!);
		expect(b4.problems, 'every B4 shot differs only by a folder at its saved size and the move up below it').toEqual([]);
		cand.accepted!.items.push(...b4.items);
		const restored = b4.remaining;
		result(`by import ${src.name}: ${base.shots.length} shots, ${bad.length} differ`);
		expect(judge(`by import ${src.name}`, bad, restored, cand.accepted!), `by import ${src.name}: every screenshot pixel-identical but for the accepted differences`).toEqual([]);
	});
}

// Task 199, B3 (owner, 2026-11-27: "Yes, add it (Recommended)"), for every release that can make one (R22: restoring a
// released HOPS's backup works the same way): on that release's data, a backup the release made itself (a plain .db,
// holding its password and sign-ins) is restored by the candidate through the Restore dialog with a new admin
// password. That password signs in, the old one doesn't; the dashboards are the backup's (converted as the in-place
// upgrade converts them, so they draw as the in-place test proves); the live backups list and its pins are kept; and
// the restored database is a fresh install's schema, in which Check database finds nothing.
const RESTORE_PASSWORD = 'Restored31Backup!';
for (const src of SOURCES) {
	test(`a ${src.name} backup restores in the candidate through the Restore dialog, with a new admin password`, async ({ browser }) => {
		const seed = await seedFor(src.name);
		const dir = path.join(RUN, `restore-${src.name}-backup`);
		copyDir(seed.dir, dir);
		const backupsDir = path.join(dir, 'backups');
		// The release makes a backup of its data (the fixture and its Sample): 2.2.1 only in its container.
		if (src.name === '2.2.1') {
			await withContainer('2.2.1', dir, 'restore-2.2.1-backup-221', (c) => {
				signInThere(c);
				c.json('POST', '/api/backups', { json: { reason: 'proof-199' } });
			});
		} else {
			await start(src.name, dir, `restore-${src.name}-backup-old`);
			const old = await Api.signIn();
			await old.ok('POST', '/api/backups', JSON.stringify({ reason: 'proof-199' }), true);
			await stop();
		}
		const made = fs.readdirSync(backupsDir).filter((n) => n.endsWith('_proof-199.db'));
		expect(made, `${src.name} made one plain .db backup (backups: ${fs.readdirSync(backupsDir).join(', ')})`).toHaveLength(1);
		const nameOld = made[0];

		// The candidate upgrades the data; what it then holds is what the restored backup must come back as.
		await start('new', dir, `restore-${src.name}-backup-new`);
		let api = await Api.signIn();
		const upgraded = await comparedTrees();
		expect(upgraded.length, 'the upgraded data holds the fixture').toBeGreaterThan(0);
		// A change the restore must undo: a fixture dashboard deleted.
		const gone = ((await (await api.call('GET', '/api/config')).json()) as any).dashboards.find((d: any) => d.id === upgraded[0].id);
		await api.ok('DELETE', `/api/dashboards/${encodeURIComponent(gone.id)}?revision=${gone.revision}`);
		expect((await comparedTrees()).map((d) => d.id), 'the dashboard was deleted').not.toContain(gone.id);
		const before = await api.backups();
		expect(before.some((b) => b.name === nameOld), `${src.name}'s backup is in the candidate's list`).toBe(true);
		expect(before.filter((b) => b.pinned).length, 'the upgrade backup is pinned').toBeGreaterThan(0);

		// Restore it through the dialog, signed in as the admin in a browser.
		const ctx = await browser.newContext();
		try {
			const page = await ctx.newPage();
			const login = await page.request.post(`${BASE}/api/auth/login`, { data: { password: PASSWORD } });
			expect(login.ok(), await login.text()).toBe(true);
			const bootBefore = (await (await fetch(`${BASE}/api/health`)).json()).bootId as string;
			expect(bootBefore, 'the candidate says which start it is').toMatch(/^[0-9a-f]{16}$/);
			await page.goto(`${BASE}/settings/backups`);
			await page.locator(`#backups [data-backup-name="${nameOld}"]`).getByRole('button', { name: /^Restore the backup from / }).click();
			const dlg = page.getByRole('dialog', { name: /^Restore the backup from / });
			await dlg.getByLabel('New admin password', { exact: true }).fill(RESTORE_PASSWORD);
			await dlg.getByLabel('Confirm new admin password', { exact: true }).fill(RESTORE_PASSWORD);
			await dlg.getByRole('button', { name: 'Restore', exact: true }).click();
			await expect(page.locator('#backups').getByTestId('restore-status')).toContainText('HOPS is restarting to apply the backup');
			// HOPS starts itself again, in the same process.
			await expect.poll(async () => {
				try {
					const id = (await (await fetch(`${BASE}/api/health`)).json()).bootId as string;
					return typeof id === 'string' && id !== '' && id !== bootBefore;
				} catch {
					return false;
				}
			}, { message: 'the candidate started again after the restore', timeout: 30_000 }).toBe(true);
			expect(running!.child.exitCode, 'HOPS restarted in place, never exited').toBeNull();
		} finally {
			await ctx.close();
		}

		// The new password signs in; the one before the restore, and the one in the release's backup, don't.
		const old = await new Api().call('POST', '/api/auth/login', JSON.stringify({ password: PASSWORD }), true);
		expect(old.status, 'the password from before the restore no longer signs in').toBe(401);
		api = new Api();
		const res = await api.call('POST', '/api/auth/login', JSON.stringify({ password: RESTORE_PASSWORD }), true);
		expect(res.ok, `the new admin password signs in: ${res.status} ${await res.text()}`).toBe(true);
		// The dashboards are the backup's: the deleted one is back, and all are as the upgrade made them.
		expect(await comparedTrees(), `the restored dashboards are ${src.name}'s backup, upgraded`).toEqual(upgraded);
		// The live backups list is kept, each with its pin; the restore adds only its own safety backup.
		// The start's own backup is made in the background after HOPS starts again; the list says so (startupPending)
		// until it is there, so wait for that, never a fixed time.
		await expect.poll(async () => (await api.ok('GET', '/api/backups')).startupPending, { message: 'the start-up backup after the restore is made', timeout: 30_000 }).toBe(false);
		const after = await api.backups();
		const pins = (l: { name: string; pinned: boolean }[]) => l.map((b) => `${b.name}${b.pinned ? ' (pinned)' : ''}`);
		expect(pins(after.filter((b) => before.some((x) => x.name === b.name))), 'every backup in the list before the restore is kept, with its pin').toEqual(pins(before));
		// Added: the restore's safety backup of the data before it, and the start's own backup (HOPS backs up at a start).
		const added = after.filter((b) => !before.some((x) => x.name === b.name));
		expect(added.map((b) => /_([a-z-]+)\.db(\.gz)?$/.exec(b.name)?.[1]).sort(), `the restore adds only its safety backup and the start's own (added: ${added.map((b) => b.name).join(', ')})`).toEqual(['pre-restore', 'startup']);
		const cfg = (await (await api.call('GET', '/api/config')).json()) as any;
		// Round 29: the restore's one report (never a notice of its own beside it).
		const reportLines = (cfg.notices ?? []).filter((n: { report?: boolean }) => n.report)
			.flatMap((n: { lines?: NoticeLine[] }) => (n.lines ?? []).map(lineWords));
		for (const l of reportLines) result(`restore of ${src.name}'s own backup: report line: ${l}`);
		// No released HOPS kept the backgrounds list in a backup: the restore says so, not silent.
		expect(reportLines.some((t: string) => t.includes('made before backups held the backgrounds list')),
			`the restore's report says the backgrounds list (lines: ${reportLines.join(' | ')})`).toBe(true);
		await expectCheckDatabaseClean(api, `restore of ${src.name}'s own backup`);
		await stop();
		await expectFreshSchema(dir, `restore of ${src.name}'s own backup`);
		result(`restore of ${src.name}'s own backup ${nameOld}: restored through the dialog, new password signs in, ${upgraded.length} dashboards as upgraded, ${before.length} backups kept with their pins, plus ${added.map((b) => b.name).join(' and ')}`);
	});
}

/** A compared dashboard's whole tree as the running build serves it, and the form it is in (readServed). */
type Tree = { id: string; name: string; path: string; tabs: any[]; form: Form };
/** The compared dashboards with their whole trees, as stored, in listTabs' order (by path), tabs as the page draws them. */
async function comparedTrees(): Promise<Tree[]> {
	const { form, dashboards } = await readServed();
	return dashboards.map((d) => ({ id: d.id, name: d.name, path: d.path, tabs: d.tabs, form }));
}

/**
 * The same imported item can be stored under a different id in each build: the candidate's import gives every
 * dashboard and item it brings in an id of its own (dashboard-…, folder-…, entry-…), and 3.1.0 renames an id that
 * clashes with one it already has (Task 97; importAndShoot deletes 3.1.0's own dashboards first, so only a clash the
 * imported file itself brings is left). The same imported item is then drawn under a different id in each build.
 * Pair the two builds' imported dashboards node by node — same path, tab names, tree position, kind and name, or
 * the test fails naming the mismatch — and rename the baseline's ids in its captures' boxes to the candidate's.
 * Nothing else is touched: every pixel is still compared.
 */
function alignIds(base: { shots: Shot[]; trees?: Tree[] }, cand: { trees?: Tree[] }, label: string): Map<string, string> {
	const map = pairIds(base.trees ?? [], cand.trees ?? [], label);
	if (!map.size) return map;
	const to = (id: string) => map.get(id) ?? id;
	for (const s of base.shots) {
		if (!s.rects) continue;
		const r: Record<string, ItemBox> = {};
		for (const [id, box] of Object.entries(s.rects)) {
			const nb: any = { ...box };
			if (Array.isArray(nb.kids)) nb.kids = nb.kids.map(to);
			if (nb.inside) nb.inside = Object.fromEntries(Object.entries(nb.inside).map(([k, v]) => [to(k), v]));
			r[to(id)] = nb;
		}
		s.rects = r;
	}
	result(`${label}: ${map.size} imported id(s) stored under another id by 3.1.0 than by the candidate matched to the candidate's by tree position, kind and name`);
	return map;
}

/**
 * The two builds' imported dashboards paired node by node — same path, tab names, tree position, kind and name, or the
 * test fails naming the mismatch: each baseline id that the candidate stores under another id, mapped to the candidate's.
 */
function pairIds(a: Tree[], b: Tree[], label: string): Map<string, string> {
	const map = new Map<string, string>();
	const problems: string[] = [];
	expect(a.map((d) => d.path), `${label}: the same imported dashboards`).toEqual(b.map((d) => d.path));
	// Each side in its own form (3.1.0's layout document, the candidate's wire form): kinds in the candidate's words.
	const walk = (fx: Form, x: any[], fy: Form, y: any[], where: string) => {
		if (x.length !== y.length) { problems.push(`${where}: ${x.length} vs ${y.length} items`); return; }
		x.forEach((n, i) => {
			const m = y[i];
			const kn = kindOf(fx, n), km = kindOf(fy, m);
			if (kn !== km || (n.name ?? '') !== (m.name ?? '')) { problems.push(`${where}[${i}]: ${kn} "${n.name}" vs ${km} "${m.name}"`); return; }
			if (n.id !== m.id) map.set(n.id, m.id);
			walk(fx, folderItems(fx, n), fy, folderItems(fy, m), `${where}[${i}] "${n.name}"`);
		});
	};
	a.forEach((d, i) => {
		const e = b[i];
		expect(d.tabs.map((t: any) => t.name), `${label}: ${d.path} has the same tabs`).toEqual(e.tabs.map((t: any) => t.name));
		d.tabs.forEach((t: any, j: number) => walk(d.form, tabItems(d.form, t), e.form, tabItems(e.form, e.tabs[j]), `${d.path}|${t.name}`));
	});
	expect(problems, `${label}: both builds stored the same imported tree`).toEqual([]);
	return map;
}

/**
 * A fresh build with `file` imported, shot. The candidate's side is given 3.1.0's (`base31`): its placements (B3) and,
 * when boxes are `served` sizes, its trees, so each box is served to the candidate under the id the candidate's import
 * gave it (pairIds), never a size lost because the ids differ.
 */
async function importAndShoot(browser: Browser, which: '3.1.0' | 'new', file: string, label: string, served?: ServedSizes, base31?: { places?: Places; trees?: Tree[] }, exportTo?: string) {
	const dir = path.join(RUN, `${label}-${which === 'new' ? 'B-candidate' : 'A-baseline'}`);
	seedPort(dir);
	await start(which, dir, `${label}-${which}`);
	const api = await Api.signIn();
	// A fresh install's own sample (3.1.0's old Sample; the candidate's 3.2 pair) is not part of the import:
	// only the imported dashboards are compared.
	if (which === 'new') await expectSampleAddedOnce(api, `${label}, a fresh candidate`, 'fresh');
	const own = ((await (await api.call('GET', '/api/config')).json()) as any).dashboards ?? [];
	skipIds = new Set(own.map((d: any) => d.id as string));
	if (which === '3.1.0') {
		// 3.1.0's fresh install has its old Sample at /sample; the candidate's has the 3.2 pair at /sample-3-2 and
		// /admin-tools-3-2 (R3.6c). An imported Sample (3.x's, 2.2.1's) would then clash in 3.1.0 only, which stores it
		// as "Sample (Imported)" at /sample-1, while the candidate keeps /sample: the same imported dashboard at two
		// addresses. 3.1.0's own dashboards are never compared, so they are deleted first (its own DELETE, at their
		// revisions): both builds then import into addresses and ids nothing else holds.
		for (const d of own) await api.ok('DELETE', `/api/dashboards/${encodeURIComponent(d.id)}?revision=${d.revision}`);
		const left = ((await (await api.call('GET', '/api/config')).json()) as any).dashboards ?? [];
		expect(left.map((d: any) => d.id), `${label}: 3.1.0's own dashboards are deleted before its import`).toEqual([]);
		// Nothing of its own left to leave out (an imported dashboard may bring a deleted one's id back: it is compared).
		skipIds = new Set();
	}
	const body = await importOk(api, file, which === 'new');
	expect(body.imported, `${which} imported every dashboard`).toBeGreaterThan(0);
	// B15's folders are named by the import's result (its lines, as the page lists them).
	const accepted = which === 'new' ? await acceptedRestore([...(body.changes ?? []), ...(body.changesNothingToDo ?? [])]) : undefined;
	let b3: Awaited<ReturnType<typeof b3Restore>> | undefined;
	if (accepted) {
		if (!base31?.places) throw new Error(`${label}: the candidate's import needs 3.1.0's placements to check B3`);
		b3 = await b3Restore(base31.places);
		expect(b3.problems, `${label}: every placement change is B3`).toEqual([]);
		const grownNames = b3.items.filter((a) => a.item.includes('made bigger')).map((a) => /"(.*)"/.exec(a.item)![1]);
		for (const n of body.b3Enlarged as string[]) expect(grownNames, `${label}: "${n}" (said enlarged on import) is a B3 folder made bigger`).toContain(n);
		accepted.items.push(...b3.items);
		if (served) {
			// The served sizes are by the fixture's ids, which 3.1.0 keeps: each goes to the candidate's own id for that box.
			if (!base31.trees) throw new Error(`${label}: the candidate's served sizes need 3.1.0's imported trees`);
			const mine = await comparedTrees();
			const ids = pairIds(base31.trees, mine, label);
			served = Object.fromEntries(Object.entries(served).map(([id, size]) => [ids.get(id) ?? id, size]));
			const known = new Set(mine.flatMap((d) => d.tabs.flatMap((t) => tabItems(d.form, t).map((n: any) => n.id))));
			const lost = Object.keys(served).filter((id) => !known.has(id));
			expect(lost, `${label}: every served box is a tab-level item of the candidate's import`).toEqual([]);
			result(`${label}: the served sizes go to the candidate's ids: ${Object.keys(served).join(', ')}`);
		}
	}
	const shots = await shootAll(browser, `${which} ${label}`, undefined, accepted?.items, served);
	const places = which === '3.1.0' ? await tabPlaces() : undefined;
	// The imported dashboards as stored (for alignIds: an import renames ids that clash with the build's own).
	const trees = await comparedTrees();
	let extra: { restored?: { shots: Shot[]; layout: string }; accepted?: { css: string; items: Accepted[] }; places?: Places; saved?: Map<string, ServedFolder>; trees?: Tree[] } = { places, trees };
	if (accepted) {
		// B4's saved sizes: what the restored pass is served (the same `served` sizes and B3 placements).
		extra = { trees, accepted, saved: await servedBoxes(served, b3!.places), restored: await shootAll(browser, `${which} ${label}, 3.1.0 colours forced on the accepted items, B3's at their 3.1 places`, accepted.css, undefined, served, b3!.places) };
	}
	skipIds = new Set();
	// The candidate's own file of what it now holds (expectSameAsInPlace).
	if (exportTo) expectOwnExport(await api.exportFull(exportTo), `${label}: the candidate exports its own "hops" file`);
	await stop();
	return { ...shots, ...extra };
}

// The v2 fixture straight into 3.1.0 and the candidate, no 2.2.1 process involved: the same
// converter path as a 2.2.1 export, available even where 2.2.1 cannot be run.
test('the v2 fixture imported directly draws exactly as 3.1.0 draws it', async ({ browser }) => {
	const base = await importAndShoot(browser, '3.1.0', FIX_V2, 'import-v2-fixture');
	const cand = await importAndShoot(browser, 'new', FIX_V2, 'import-v2-fixture', undefined, base);
	alignIds(base, cand, 'import-v2-fixture');
	const bad = await compare('import-v2-fixture', base, cand, cand.accepted!.items);
	const restored0 = await compare('import-v2-fixture-restored', base, cand.restored!, cand.accepted!.items, true);
	const b4 = await explainB4(restored0, base, cand.restored!, cand.saved!);
	expect(b4.problems, 'every B4 shot differs only by a folder at its saved size and the move up below it').toEqual([]);
	cand.accepted!.items.push(...b4.items);
	const restored = b4.remaining;
	result(`v2 fixture direct import: ${base.shots.length} shots, ${bad.length} differ`);
	expect(judge('v2 fixture direct import', bad, restored, cand.accepted!)).toEqual([]);
});

// Boxes below one item (one-size, one cell; two cells; too narrow; too short), served smaller than an
// import allows: 3.1 grows the short ones and says "Too small" for the rest. 3.2 draws every box at its
// stored size (B4). Those boxes themselves are B6 (no "too small"
// note: R5) and masked; everything else on the tab is the same picture. (An own-size box has no 3.1
// picture: the engine and Folder tests cover it.)
test('boxes below one item draw exactly as 3.1.0 draws them, but for B6 inside those boxes', async ({ browser }) => {
	const base = await importAndShoot(browser, '3.1.0', FIX_BELOW, 'import-below-one-item', BELOW_ONE_ITEM);
	const cand = await importAndShoot(browser, 'new', FIX_BELOW, 'import-below-one-item', BELOW_ONE_ITEM, base);
	// B6's boxes are named by the fixture's ids, which 3.1.0 keeps: the candidate's are its import's own.
	b6Ids = alignIds(base, cand, 'import-below-one-item');
	const missing = Object.keys(BELOW_ONE_ITEM).flatMap((k) => [k, `${k}-below`]).filter((k) => !b6Ids.has(k));
	expect(missing, "B6's boxes and the tiles under them are each the candidate's own item").toEqual([]);
	const bad = await compare('import-below-one-item', base, cand, cand.accepted!.items);
	const restored0 = await compare('import-below-one-item-restored', base, cand.restored!, cand.accepted!.items, true);
	const b4 = await explainB4(restored0, base, cand.restored!, cand.saved!);
	expect(b4.problems, 'every B4 shot differs only by a folder at its saved size and the move up below it').toEqual([]);
	cand.accepted!.items.push(...b4.items);
	const restored = b4.remaining;
	result(`boxes below one item: ${base.shots.length} shots, ${bad.length} differ`);
	// The fresh install's Sample carries batch B's accepted colour rules; the boxes below one item must not differ at all.
	expect(bad.filter((b) => b.startsWith('/below-one-item|')), 'boxes below one item: pixel-identical outside B6\'s boxes').toEqual([]);
	expect(judge('boxes below one item', bad, restored, cand.accepted!)).toEqual([]);
});

// 3.1.0 is released and can't be changed, and the candidate's export carries no marker that imitates an older format
// (controller, 2026-12-17: no standing adapter): 3.1.0 refuses the "hops" file in its own words, and changes nothing.
const REFUSED_BY_31 = 'Could not detect the file format. Supported: HOPS, Homer, Dashy, Heimdall.';
test("3.1.0 refuses an export made by the candidate, in its own words, and changes nothing", async () => {
	let file = CANDIDATE_EXPORT();
	if (!fs.existsSync(file)) {
		// The 3.1.0 in-place test did not get that far: make a candidate export from a fresh install.
		const dir = path.join(RUN, 'newer-candidate');
		seedPort(dir);
		await start('new', dir, 'newer-candidate');
		file = path.join(RUN, 'newer-candidate-export.json');
		await (await Api.signIn()).exportFull(file);
		await stop();
	}
	expectOwnExport(JSON.parse(fs.readFileSync(file, 'utf8')), 'the file is the candidate\'s own export');
	const dir = path.join(RUN, 'newer-3.1.0');
	seedPort(dir);
	await start('3.1.0', dir, 'newer-3.1.0');
	const api = await Api.signIn();
	const before = await api.exportFull(path.join(RUN, 'newer-3.1.0-before.json'));
	const res = await api.importFile(file);
	const text = await res.text();
	expect(res.status, text).toBe(400);
	expect(JSON.parse(text).error, "3.1.0's own words for a file it doesn't know").toBe(REFUSED_BY_31);
	const after = await api.exportFull(path.join(RUN, 'newer-3.1.0-after.json'));
	delete before.exportedAt; delete after.exportedAt;
	expect(after, 'nothing was imported').toEqual(before);
	result(`3.1.0 refuses the candidate's export: 400 "${JSON.parse(text).error}"; its data unchanged`);
});

// 2.2.1's group editor offers only auto / light / dark, but its server stored any string (a
// hand-edited import could hold a hex colour). 3.1.0 refuses such a group's import, naming it;
// the candidate must refuse it too, with nothing written and the reason where its refusal says it is.
test('a hex group textColor in v2 data is refused by 3.1.0 and the candidate alike', async () => {
	const file = path.join(RUN, 'v2-hex-textcolor.json');
	const src = fs.readFileSync(FIX_V2, 'utf8');
	expect(src).toContain('"textColor": "light"');
	fs.writeFileSync(file, src.replace('"textColor": "light"', '"textColor": "#fde68a"'));
	assertNoStatusChecks(file);
	const errors: Record<string, string> = {};
	let logReason = '';
	for (const which of ['3.1.0', 'new'] as const) {
		const dir = path.join(RUN, `hex-${which}`);
		seedPort(dir);
		await start(which, dir, `hex-${which}`);
		const api = await Api.signIn();
		const before = await api.exportFull(path.join(RUN, `hex-${which}-before.json`));
		const res = await api.importFile(file);
		const text = await res.text();
		expect(res.status, text).toBe(400);
		errors[which] = JSON.parse(text).error;
		if (which === 'new') {
			// Settings › Logs, as the admin reads it there: the import's refusal and its technical reason.
			const logs = (await api.ok('GET', '/api/logs')) as { records: { message: string; attrs: { key: string; value: unknown }[] }[] };
			const rec = logs.records.filter((r) => r.message === 'import: the file was refused');
			expect(rec.length, 'Settings › Logs holds the refusal once').toBe(1);
			logReason = String(rec[0].attrs.find((a) => a.key === 'detail')?.value ?? '');
		}
		const after = await api.exportFull(path.join(RUN, `hex-${which}-after.json`));
		delete before.exportedAt; delete after.exportedAt;
		expect(after, `${which}: nothing was imported`).toEqual(before);
		await stop();
	}
	// 3.1.0 names the group and its colour in its refusal.
	const lead31 = /^Import refused — dashboard "V2 home" did not convert cleanly: /;
	expect(errors['3.1.0'], '3.1.0 refuses in its own words').toMatch(lead31);
	expect(errors['3.1.0']).toContain('#fde68a');
	// The candidate refuses it as the file's fault (store unknownTextColour, wording round W6): the refusal names the
	// folder, its tab and dashboard, as 3.1.0's names the group, says why without the colour's code (R4) and what to do,
	// and Settings › Logs names the group and its colour, as 3.1.0's refusal does.
	expect(errors.new, 'the candidate refuses in its own words').toBe('Couldn\'t import the file, nothing was changed: the folder ' +
		'"Third B" on the "Widths" tab of the dashboard "V2 home": its text colour isn\'t one HOPS 2 offered (Auto, Light or ' +
		'Dark), so HOPS can\'t tell how to show it. To import it: in the HOPS the file came from, choose Auto, Light or Dark as ' +
		'that folder\'s text colour, export the dashboards again, and import that file. Settings › Logs has the technical ' +
		'reason, until HOPS next restarts.');
	expect(logReason, "Settings › Logs names the group and its colour, as 3.1.0's refusal does").toContain('"v2-g-third-b": textColor is "#fde68a"');
	expect(errors['3.1.0'], "3.1.0's refusal names the same group").toContain('v2-g-third-b');
	result(`hex group textColor: both refuse with 400 "${errors.new}"`);
});

// Batch I fix round 1 (review M7): 3.1.0 left an icon uploaded without a category (as its picker's
// "Add icon › Upload image" did, and as HOPS 2 and imports left them) as a file with no library entry.
// Upgraded in place, the candidate adds each such file to Uploads at start: named after the tile that uses
// it, else "Uploaded icon" (as 3.1 named an upload with no name; its file's name is 3.1's random code, wording round
// W7); listed with "where used"; no notice. This is the accepted (and said: CHANGELOG
// "Every uploaded icon is in your icons") difference — not a drawing change: the dashboards are unchanged.
test('3.1.0 icon files without a library entry are added to Uploads on the upgrade', async ({ browser }) => {
	const dir = path.join(RUN, 'icons-3.1.0');
	seedPort(dir);
	await start('3.1.0', dir, 'icons-3.1.0');
	let api = await Api.signIn();
	// Two different 1×1 PNGs, synthetic (two identical pictures would be one entry in the candidate: HOPS keeps one copy).
	const pngUsed = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==', 'base64');
	const pngUnused = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64');
	expect(pngUsed.equals(pngUnused)).toBe(false);
	const upload = async (name: string, png: Buffer) => {
		const form = new FormData();
		form.append('file', new Blob([png], { type: 'image/png' }), name);
		return (await api.ok('POST', '/api/icons/upload', form)) as { url: string };
	};
	const used = await upload('used.png', pngUsed);
	const unused = await upload('unused.png', pngUnused);
	const rows31 = (await api.ok('GET', '/api/icons')) as { imageUrl?: string }[];
	expect(rows31.filter((i) => i.imageUrl === used.url || i.imageUrl === unused.url), '3.1.0 keeps no library entry for them').toEqual([]);
	// A tile uses the first (a 3.1.0 export: layout version 2).
	const dash = {
		id: 'icons-up-dash', name: 'Icons upgrade', order: 0, path: '/icons-upgrade', revision: 1,
		settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
		tabs: [{ id: 'icons-up-tab', name: 'Main', order: 0, root: { columns: 24, children: [
			{ id: 'icons-up-t1', kind: 'tile', type: 'link', name: 'Upgrade tile', url: 'https://synthetic.example.lan/', iconUrl: used.url,
				openMode: 'newtab', size: 'small', order: 0, placement: { x: 0, y: 0, w: 1, h: 1 } }
		] } }]
	};
	const file = path.join(RUN, 'icons-3.1.0-dashboard.json');
	fs.writeFileSync(file, JSON.stringify({ format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard', config: { layoutVersion: 2, dashboards: [dash] } }));
	const imp = await api.importFile(file);
	expect(imp.status, await imp.text()).toBe(200);
	await stop();

	await start('new', dir, 'icons-candidate');
	api = await Api.signIn();
	// The candidate's one list (rework 3.4): your icons are its Source Yours, each by its pointer ("yours:<id>"), held
	// in HOPS's picture store (no longer at the old /icons/ address). The used one is found through where it is used.
	const yours = async () => ((await api.ok('GET', `/api/icons?source=yours&size=${200}`)) as PictureList).rows;
	const rows = await yours();
	const usage = (await api.ok('GET', '/api/icons/usage')) as PictureUsage;
	const placesOf = (ref: string) => usage.uses.find((u) => u.ref === ref)?.places ?? [];
	const stem = (u: string) => path.basename(u).replace(/\.[^.]+$/, '');
	const usedRow = rows.filter((i) => placesOf(i.entry.ref).some((pl) => pl.name === 'Upgrade tile'));
	expect(stem(unused.url), "3.1.0 named the upload's file by a random code").toMatch(/^[0-9a-f]{32}$/);
	const unusedRow = rows.filter((i) => i.name === 'Uploaded icon');
	expect(usedRow.map((i) => [i.name, i.category, i.builtIn])).toEqual([['Upgrade tile', 'uploads', false]]);
	expect(unusedRow.map((i) => [i.name, i.category, i.builtIn])).toEqual([['Uploaded icon', 'uploads', false]]);
	expect(placesOf(usedRow[0].entry.ref).map((u) => u.name)).toEqual(['Upgrade tile']);
	expect(placesOf(unusedRow[0].entry.ref), 'the unused one is not used (absent from where-used)').toEqual([]);
	// No notice: they were added. A file the upgrade couldn't add would be a line of its report ("… in HOPS's old icons
	// folder wasn't kept"), so no line names the old icons folder.
	expect((await upgradeLines(api)).filter((l) => l.includes('icons folder')), 'no line of the upgrade report about them').toEqual([]);
	// Each is HOPS's own picture now, at its own address (HOPS keeps its own checked copy of an uploaded picture, so the
	// bytes are its copy's, not 3.1.0's file's), and the two stay two pictures. The old icons folder is gone: the upgrade
	// leaves only the data folder's own files.
	const served = async (rows: { entry: { address?: string } }[]) => {
		const got: string[] = [];
		for (const r of rows) {
			const res = await api.call('GET', r.entry.address!);
			expect(res.status, `${r.entry.address} is served`).toBe(200);
			expect(res.headers.get('content-type') ?? '', `${r.entry.address} is a picture`).toMatch(/^image\//);
			got.push(Buffer.from(await res.arrayBuffer()).toString('base64'));
		}
		expect(new Set(got).size, 'two different pictures').toBe(rows.length);
	};
	await served([usedRow[0], unusedRow[0]]);
	expect(fs.existsSync(path.join(dir, 'icons')), 'the old icons folder is gone').toBe(false);
	// Settings › Icons, as the admin sees it: the used one under its tile's name, in Uploads, used by 1 tile.
	const admin = await adminPage(browser);
	try {
		await admin.page.goto('/settings/icons');
		await admin.page.getByRole('searchbox', { name: 'Search' }).fill('Upgrade tile');
		const card = admin.page.getByRole('list', { name: 'Icons' }).locator(':scope > li').filter({ has: admin.page.getByRole('button', { name: 'Upgrade tile', exact: true }) });
		await expect(card).toBeVisible();
		await expect(card).toContainText('Uploads');
		await expect(card.locator('[data-used]')).toHaveText('used by 1 tile');
	} finally {
		await admin.done();
	}
	// A second start adds nothing more, and both are still there.
	await stop();
	await start('new', dir, 'icons-candidate-2nd');
	api = await Api.signIn();
	const again = await yours();
	const refs = new Set([usedRow[0].entry.ref, unusedRow[0].entry.ref]);
	expect(again.filter((i) => refs.has(i.entry.ref) || i.name === 'Upgrade tile' || i.name === 'Uploaded icon').length, 'a second start adds no more').toBe(2);
	await served([usedRow[0], unusedRow[0]]);
	await stop();
	result(`icons: 3.1.0 uploads without a library entry added to Uploads on the upgrade (accepted, said in the CHANGELOG): "${usedRow[0].name}" (used by 1 tile), "${unusedRow[0].name}" (unused); none on a second start`);
});

/** The upgrade report's line for the lowered limit (store ChangeSettingClamped's words). */
const CLAMP_LINE = 'Settings: "Largest import file" was 1024 MB, outside what HOPS 3.2.0 allows, so it is now 200 MB, and files bigger ' +
	'than that are refused when you import dashboards or check a file on Settings › Discovery › Sites. To change it: on ' +
	'Settings › Global settings, find "Largest import file", change it, and click Save.';

// Moved here from upload-limits.spec (R3.5, owner 2026-12-04: rewritten against the upgrade's own listing). HOPS 2.2.1
// let the admin save a largest import file of up to 1 GB; 3.0 and 3.1 allow 200 MB, use 200 MB as they read a larger
// stored value, and never write it back, so 3.1.0 data can still hold 1 GB in 3.1.0's own settings table. The candidate's
// upgrade lowers it to 200 MB and lists it in its report, in the words the admin sees.
test("a 3.1.0 limit above today's ceiling is lowered by the upgrade, which lists it", async ({ browser }) => {
	const MB = 1048576;
	const dir = path.join(RUN, 'clamp-3.1.0');
	seedPort(dir);
	await start('3.1.0', dir, 'clamp-3.1.0');
	await Api.signIn();
	await stop();
	// As a 2.2.1 save left it: 3.1.0's own settings table holds 1 GB (3.1.0's Settings refuses more than 200 MB).
	const stored = () => execFileSync('python3', ['-I', '-c', `
import sqlite3, sys
print(sqlite3.connect(sys.argv[1]).execute("SELECT value FROM app_settings WHERE key = 'upload.max_bytes_import'").fetchone()[0])
`, path.join(dir, 'hops.db')], { encoding: 'utf8' }).trim();
	seedSettings(path.join(dir, 'hops.db'), { 'upload.max_bytes_import': String(1024 * MB) });
	// 3.1.0 starts on it and uses 200 MB, and leaves the 1 GB stored.
	await start('3.1.0', dir, 'clamp-3.1.0-2nd');
	const s31 = (await (await Api.signIn()).ok('GET', '/api/settings')).settings as { key: string; value: string }[];
	expect(s31.find((x) => x.key === 'upload.max_bytes_import')?.value, '3.1.0 uses 200 MB').toBe(String(200 * MB));
	await stop();
	expect(stored(), '3.1.0 left 1 GB stored').toBe(String(1024 * MB));

	await start('new', dir, 'clamp-candidate');
	const api = await Api.signIn();
	const lines = (await upgradeLines(api)).filter((l) => l.includes('Largest import file'));
	expect(lines, 'one line of the upgrade report says the limit was lowered').toEqual([CLAMP_LINE]);
	const s = (await api.ok('GET', '/api/settings')).settings as { key: string; value: string }[];
	expect(s.find((x) => x.key === 'upload.max_bytes_import')?.value, 'the candidate uses and keeps 200 MB').toBe(String(200 * MB));
	// The admin's view: Settings › Global settings shows 200, and the upgrade's notice lists the line behind "Show the report".
	const admin = await adminPage(browser);
	try {
		await admin.page.goto('/settings/global');
		await expect(admin.page.getByLabel('Largest import file', { exact: true })).toHaveValue('200');
		const notice = admin.page.locator('.server-notice').filter({ hasText: 'HOPS upgraded your data to' });
		await expect(notice).toHaveCount(1);
		await notice.getByText('Show the report', { exact: true }).click();
		await expect(notice.locator('details.list li').filter({ hasText: CLAMP_LINE.slice('Settings: '.length) })).toHaveCount(1);
	} finally {
		await admin.done();
	}
	await stop();
	result(`a limit above today's ceiling: "${lines[0]}"`);
});

// The upgrade's list (design: what is listed for the admin): for each release, data holding one of each group of the
// list that release's own data can hold (fixtures/generate.py's listing fixtures, and seedListing's steps through its own API), upgraded in
// place, lists exactly what it should, and the stored data is as a fresh install's: the same schema, Check database
// finds nothing, the old files are gone and each picture is kept once. The same release's export, imported into a
// fresh candidate, gives the same dashboards.
// What each source's list must say, line by line (expectListing): a line's group, the start of its words, and what in
// the source causes it. Counts the source fixes are exact. No source says "… settings left over from HOPS 2 …"
// (Task 5.B1b, W1): neither a release's own Sample nor the fixtures hold a key HOPS 2 alone wrote (the order,
// type and interval they hold are 3.x's own, or HOPS 2's that a conversion uses), so such a line is NOT EXPLAINED.
const look = (start: string, cause: string): WantLine => ({ group: 'look-at', words: new RegExp('^' + escapeRe(start)), cause });
const none = (start: string, cause: string): WantLine => ({ group: 'nothing-to-do', words: new RegExp('^' + escapeRe(start)), cause });
function escapeRe(s: string): string { return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'); }
/** The lines every upgrade of a 3.x release's own fresh install (its Sample, its 2 backups) says, `closed` being how many folders inside folders it closes. */
function lines3(release: '3.0.1' | '3.1.0', closed: number): WantLine[] {
	const was = release === '3.1.0' ? '3.1.0' : '3.0.0 or 3.0.1'; // as the report names it: 3.0.0 and 3.0.1 can not be told apart
	return [
		none('Dashboards: HOPS added 2 dashboards: "Sample 3.2", a tour of what HOPS 3.2.0 can do, and "Admin tools 3.2"', 'every upgrade adds the 3.2 Sample'),
		none(`Backups: HOPS keeps your newest 10 backups, plus every one you pin, as before. HOPS 3.2.0 sets this with one setting, where ${was} had several.`, "the release's own backup settings, at their defaults"),
		none('Settings: No other changes. Nothing to do.', "the release's own settings, at defaults 3.2 keeps"),
		none('Signing in: The upgrade signed everyone out once', "the seed's sign-in"),
		none(`Dashboards: ${closed} folders inside other folders were closed`, "the open folders inside folders (the Sample's, and the fixture's)"),
		none('Backups: HOPS removed your old admin password and every sign-in from the 2 backups your older HOPS made', "the release's own 2 backups (at its start and before the fixture's import)"),
		none('Tidy-up: HOPS removed 6 settings that were saved but never showed. Everything looks exactly as before. They were on: dashboard "Sample"; dashboard "Sample", tab "Home". Nothing to do.', "the release's own Sample (its backgrounds' unused slideshow settings)"),
		none('Backups: The first automatic clean-up of your backups waits until {when}', 'backups made by the old release')
	];
}
/** The lines every upgrade of 2.2.1's own fresh install (its one backup, its upload limits at their defaults) says. */
const lines2: WantLine[] = [
	none('Dashboards: HOPS added 2 dashboards: "Sample 3.2", a tour of what HOPS 3.2.0 can do, and "Admin tools 3.2"', 'every upgrade adds the 3.2 Sample'),
	look('Settings: "Largest background" was at the old default, 50 MB, so it now has HOPS 3.2.0\'s default, 25 MB.', "2.2.1's own default"),
	look('Settings: "Largest icon" was at the old default, 8 MB, so it now has HOPS 3.2.0\'s default, 2 MB.', "2.2.1's own default"),
	none('Settings: No other changes. Nothing to do.', "2.2.1's other settings, at defaults 3.2 keeps"),
	none('Signing in: The upgrade signed everyone out once', "the seed's sign-in"),
	none('Backups: HOPS has no record of which pictures your backup from {backup made} uses', "2.2.1's own backup at its start (2.2.1 kept no such record)"),
	none('Backups: HOPS removed your old admin password and every sign-in from the backup your older HOPS made', "2.2.1's own backup")
];
const LISTING_WANT: Record<'2.2.1' | '3.0.1' | '3.1.0', WantLine[]> = {
	'2.2.1': [...lines2,
		look('Dashboard "V2 listing", tab "Removed": the tab used a picture from a website as its icon, and HOPS couldn\'t copy it', 'the tab icon at an address nothing answers'),
		none('Dashboard "V2 listing", tab "Copied": the tab used a picture from a website as its icon. HOPS now keeps its own copy', 'the tab icon the proof serves'),
		none('Icons: Your icons "Listing logo again" and "Listing logo" were exactly the same picture, so they are now one, "Listing logo"', 'the same picture uploaded twice'),
		none('Icons: HOPS\'s built-in icon "Media" was one you had changed, so HOPS keeps your changed copy (you named it "My Media")', 'the built-in icon renamed'),
		none('Icons: HOPS\'s built-in icon category "Media & streaming" was one you had changed (you named it "Films and TV"). HOPS 3.2.0 shows every built-in category with its own name and icon, so this one is "Media & streaming" again. Everything in it stays in it. Nothing to do.', 'the built-in category renamed')],
	...Object.fromEntries((['3.0.1', '3.1.0'] as const).map((r) => [r, [...lines3(r, 5),
		look('Discovery: The results of your earlier scan were cleared', 'the Discovery scan'),
		look('Dashboard "Listing groups", tab "Removed": the tab used a picture from a website as its icon, and HOPS couldn\'t copy it', 'the tab icon at an address nothing answers'),
		look('Dashboard "Listing groups", tab "Removed": the folder "Own colour" had a colour background, which folders don\'t have in HOPS 3.2.0, so it was removed. To choose its colour: ', 'the folder with a colour and a colour background'),
		look('Dashboard "Listing groups", tab "Removed": the folder "Colour behind" had a colour background, which folders don\'t have in HOPS 3.2.0, so it was removed. To choose its colour: ', 'the folder with only a colour background'),
		none('Dashboard "Listing groups", tab "Copied": the tab used a picture from a website as its icon. HOPS now keeps its own copy', 'the tab icon the proof serves'),
		none('Icons: Your icons "Listing logo again" and "Listing logo" were exactly the same picture, so they are now one, "Listing logo"', 'the same picture uploaded twice')]]))
} as Record<'2.2.1' | '3.0.1' | '3.1.0', WantLine[]>;
/** What the main fixtures' in-place upgrade must list (fixtures/v3-layouts.json, v2-layouts.json, in each release's own fresh install). */
const INPLACE_WANT: Record<'2.2.1' | '3.0.1' | '3.1.0', WantLine[]> = {
	'2.2.1': [...lines2,
		look('Dashboard "V2 home", tab "Widths": the tab used a picture from a website as its icon, and HOPS couldn\'t copy it', 'the tab icon at an address nothing answers'),
		look('Dashboard "V2 home", tab "Widths": the folder "Third B" had a text colour saved that your HOPS 2 never showed', "the group's text colour (B15)"),
		none('Dashboard "V2 home", tab "Widths": the note "Note" in the folder "Third B" had its way of opening saved, though it never showed', "the note's opening (a v2 entry's)")],
	...Object.fromEntries((['3.0.1', '3.1.0'] as const).map((r) => [r, [...lines3(r, 6),
		look('Dashboard "Upgrade grid", tab "Offsets": the tab used a picture from a website as its icon, and HOPS couldn\'t copy it', 'the tab icon at an address nothing answers'),
		look('Dashboard "Upgrade grid", tab "Nested minimum": the folder "Tight" was too small for HOPS 3.2.0, so it is now bigger, and the tiles "Beside" and "Below" moved down to make room.', 'the folder at 3.1\'s minimum holding a folder (B3)')]]))
} as Record<'2.2.1' | '3.0.1' | '3.1.0', WantLine[]>;
for (const src of SOURCES) {
	test(`${src.name} data with one of each group of the upgrade's list: listed exactly, stored as a fresh install, the same by import`, async () => {
		expect(LISTING_PICTURES.copiedAddress, 'the fixtures and the proof name the same copied picture').toBe(COPIED_ICON);
		expect(LISTING_PICTURES.outsideAddress, 'the fixtures and the proof name the same removed picture').toBe(OUTSIDE_ICON);
		const seed = await seedListing(src.name);
		await servePicture();
		const dir = path.join(RUN, `listing-${src.name}`);
		copyDir(seed.dir, dir);
		const fetched = pictureFetches.length;
		await start('new', dir, `listing-${src.name}`);
		const api = await Api.signIn();
		const lines = await upgradeList(api);
		for (const l of lines) result(`listing ${src.name} [${l.group}] ${l.text}`);
		expect(pictureFetches.slice(fetched), `listing ${src.name}: the upgrade copied the picture at another website once`).toEqual([new URL(COPIED_ICON).pathname]);
		expectListing(lines, LISTING_WANT[src.name], `listing ${src.name}`);
		await expectCheckDatabaseClean(api, `listing ${src.name}`);
		const backups = (await api.backups()).map((b) => b.name);
		const inPlace = path.join(RUN, `listing-${src.name}-candidate-export.json`);
		await api.exportFull(inPlace);
		await stop();
		await expectFreshSchema(dir, `listing ${src.name}`);
		const files = await expectOldFilesGone(seed.dir, dir, backups, `listing ${src.name}`);
		expect(files.pictures, `listing ${src.name}: the pictures of yours are kept`).toBeGreaterThan(0);

		// By import: the release's export into a fresh candidate.
		const imp = path.join(RUN, `listing-${src.name}-import`);
		seedPort(imp);
		await start('new', imp, `listing-${src.name}-import`);
		const api2 = await Api.signIn();
		await importOk(api2, seed.exportFile, true);
		const imported = path.join(RUN, `listing-${src.name}-import-candidate-export.json`);
		await api2.exportFull(imported);
		await stop();
		expectSameAsInPlace(inPlace, imported, `listing ${src.name}`);
	});
}
