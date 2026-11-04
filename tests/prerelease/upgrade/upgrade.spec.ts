import { test, expect, type Browser, type Page } from '@playwright/test';
import { spawn, spawnSync, execFileSync, type ChildProcess } from 'node:child_process';
import * as fs from 'node:fs';
import * as path from 'node:path';
import { fileURLToPath } from 'node:url';

// The upgrade proof (3.2 Task 5). Data made by HOPS 2.2.1, 3.0.1 and 3.1.0 is upgraded by the
// candidate (this tree, layoutVersion 3) in place and by import, and every tab of every dashboard
// must draw pixel-identically to what 3.1.0 draws for the same data (3.1.0 is the baseline: it is
// what production runs). Chromium only.
//
// Old binaries come from prepare-old.sh, the candidate from build-new.sh. Every process binds
// 127.0.0.1 on its own fresh data folder under /home/user/dev/hops-upgrade-runs (never /tmp);
// the 3.x builds are -tags dev builds started with --no-lan-multicast; 2.2.1 runs only inside
// `unshare -rn` (no network but its own loopback) and only to seed data. Fixtures are synthetic
// and carry no status checks (asserted before every import).

const HERE = path.dirname(fileURLToPath(import.meta.url));
const BIN_DIR = '/home/user/dev/hops-upgrade-wt/bin';
const BIN = {
	'3.0.1': path.join(BIN_DIR, 'hops-v3.0.1'),
	'3.1.0': path.join(BIN_DIR, 'hops-v3.1.0'),
	new: path.join(BIN_DIR, 'hops-new'),
	'2.2.1': '/home/user/dev/hops-upgrade-cache/v2.2.1/hops-linux-amd64'
} as const;
// One folder per `npm run test:upgrade`, named by the config (so a worker restarted after a
// failed test keeps using it); the config removes the previous runs' folders.
const RUN = process.env.HOPS_UPGRADE_RUN ?? '';
if (!RUN.startsWith('/home/user/dev/hops-upgrade-runs/')) throw new Error('run through playwright.upgrade.config.ts (npm run test:upgrade)');
const PORT = 18380;
const BASE = `http://127.0.0.1:${PORT}`;
const WIDTHS = [1920, 1280, 1024];
const HEIGHT = 1080;
const PASSWORD_OLD = 'admin';
const PASSWORD = 'TestPass123!';
const FIX_V3 = path.join(HERE, 'fixtures/v3-layouts.json');
const FIX_V2 = path.join(HERE, 'fixtures/v2-layouts.json');

type Which = keyof typeof BIN;

// ---------------------------------------------------------------- processes

let running: { child: ChildProcess; log: string } | null = null;

function seedPort(dir: string) {
	fs.mkdirSync(dir, { recursive: true });
	execFileSync('python3', ['-I', '-c', `
import sqlite3, sys
c = sqlite3.connect(sys.argv[1])
c.execute("CREATE TABLE IF NOT EXISTS app_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP)")
c.execute("INSERT OR REPLACE INTO app_settings(key, value) VALUES('server.port', ?)", (sys.argv[2],))
c.commit()
`, path.join(dir, 'hops.db'), String(PORT)]);
}

/** Start a 3.x build (old or candidate) on dir; checks /api/version names the build expected. */
async function start(which: Exclude<Which, '2.2.1'>, dir: string, label: string): Promise<void> {
	if (running) throw new Error('a HOPS process is already running');
	const log = path.join(RUN, `${label}.log`);
	const out = fs.openSync(log, 'a');
	const child = spawn(BIN[which], ['--data', dir, '--host', '127.0.0.1', '--no-lan-multicast'], { stdio: ['ignore', out, out] });
	fs.closeSync(out);
	running = { child, log };
	const deadline = Date.now() + 30_000;
	for (;;) {
		if (child.exitCode !== null) throw new Error(`${which} on ${dir} exited (${child.exitCode}); see ${log}`);
		try {
			if ((await fetch(`${BASE}/api/health`)).ok) break;
		} catch { /* not up yet */ }
		if (Date.now() > deadline) throw new Error(`${which} did not start; see ${log}`);
		await new Promise((r) => setTimeout(r, 150));
	}
	const v = (await (await fetch(`${BASE}/api/version`)).json()) as { version: string };
	// The candidate's version number is not bumped yet; it is told apart by layoutVersion 3 below.
	if (which !== 'new') expect(v.version, `the ${which} binary reports its version`).toBe(which);
	else expect(v.version, 'the candidate is a 3.x build').toMatch(/^3\./);
}

async function stop(): Promise<void> {
	const r = running;
	running = null;
	if (!r || r.child.exitCode !== null) return;
	const exited = new Promise((res) => r.child.once('exit', res));
	r.child.kill('SIGTERM');
	await exited;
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
	async exportFull(to: string): Promise<any> {
		const res = await this.call('GET', '/api/config/export');
		const text = await res.text();
		if (!res.ok) throw new Error(`export: ${res.status} ${text.slice(0, 600)}`);
		fs.writeFileSync(to, text);
		return JSON.parse(text);
	}
	async backups(): Promise<{ name: string; protected: boolean }[]> {
		return (await this.ok('GET', '/api/backups')).backups;
	}
}

/** Every fixture must be free of status checks: assert it before any import. */
function assertNoStatusChecks(file: string) {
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
	const hosts = [...fs.readFileSync(file, 'utf8').matchAll(/https?:\/\/([^/"]+)/g)].map((m) => m[1]);
	const bad = hosts.filter((h) => !h.endsWith('.invalid') && !h.endsWith('.example.lan'));
	expect(bad, `${file} uses only .invalid / .example.lan hosts`).toEqual([]);
}

async function importOk(api: Api, file: string): Promise<any> {
	assertNoStatusChecks(file);
	const res = await api.importFile(file);
	const text = await res.text();
	expect(res.status, `import of ${path.basename(file)}: ${text.slice(0, 600)}`).toBe(200);
	const body = JSON.parse(text);
	// Nothing enlarged or skipped silently: either would change what is drawn.
	expect(body.foldersEnlarged ?? [], 'no folder enlarged on import').toEqual([]);
	return body;
}

// ---------------------------------------------------------------- screenshots

interface Shot { key: string; png: Buffer }

/** The dashboards and their tabs, read the way the page reads them. */
async function listTabs(): Promise<{ path: string; id: string; tabs: { id: string; name: string }[] }[]> {
	const cfg = (await (await new Api().call('GET', '/api/config')).json()) as any;
	const out: { path: string; id: string; tabs: { id: string; name: string }[] }[] = [];
	for (const d of cfg.dashboards ?? []) {
		let tabs = d.tabs;
		if (!tabs) {
			// An index entry: read the whole dashboard.
			const full = (await (await new Api().call('GET', `/api/config/dashboard/${encodeURIComponent(d.id)}`)).json()) as any;
			tabs = full.tabs ?? full.dashboard?.tabs;
		}
		if (!Array.isArray(tabs)) throw new Error(`dashboard ${d.id}: no tabs readable`);
		out.push({ path: d.path, id: d.id, tabs: [...tabs].sort((a: any, b: any) => a.order - b.order).map((t: any) => ({ id: t.id, name: t.name })) });
	}
	out.sort((a, b) => a.path.localeCompare(b.path));
	return out;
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
async function shootAll(browser: Browser, label: string): Promise<{ shots: Shot[]; layout: string }> {
	const unstable: string[] = [];
	const dashboards = await listTabs();
	expect(dashboards.length, `${label}: at least one dashboard`).toBeGreaterThan(0);
	const shots: Shot[] = [];
	for (const vw of WIDTHS) {
		const ctx = await browser.newContext({
			baseURL: BASE, viewport: { width: vw, height: HEIGHT }, deviceScaleFactor: 1,
			reducedMotion: 'reduce', serviceWorkers: 'block', colorScheme: 'dark', locale: 'en-GB', timezoneId: 'Europe/London'
		});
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
				if (!box || box.width < 1 || box.height < 1) {
					// An empty tab draws a zero-size canvas (nothing to screenshot): its box is compared instead.
					shots.push({ key: `${d.path}|${t.name}|${vw}`, png: Buffer.from(`no pixels: canvas box ${JSON.stringify(box)}`) });
					continue;
				}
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
				// A stable capture, as toHaveScreenshot takes one: repeat until two in a row are identical.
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
					if (tries >= 6) throw new Error(`${label}: ${d.path} ${t.name} at ${vw}px never drew the same twice in ${tries} captures (something on it keeps changing)`);
				}
				if (tries > 2) unstable.push(`${label}: ${d.path}|${t.name}|${vw} settled after ${tries} captures`);
				shots.push({ key: `${d.path}|${t.name}|${vw}`, png });
			}
		}
		await ctx.close();
		expect(errors, `${label}: no page errors at ${vw}px`).toEqual([]);
	}
	// Said, never silent: a capture that changed before it settled.
	for (const u of unstable) result(`settling: ${u}`);
	return { shots, layout: JSON.stringify(dashboards.map((d) => [d.path, d.tabs.map((t) => t.name)])) };
}

let diffPage: Page | null = null;

/** Decode both PNGs and compare RGBA; on a difference return a diff image (red = differs). */
async function rgbaDiff(a: Buffer, b: Buffer) {
	return diffPage!.evaluate(async ([a64, b64]) => {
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
		let n = 0, x0 = 1e9, y0 = 1e9, x1 = -1, y1 = -1;
		for (let y = 0; y < h; y++) for (let x = 0; x < w; x++) {
			const o = (y * w + x) * 4;
			const inA = x < A.w && y < A.h, inB = x < B.w && y < B.h;
			const ia = (y * A.w + x) * 4, ib = (y * B.w + x) * 4;
			const same = inA && inB && A.d[ia] === B.d[ib] && A.d[ia + 1] === B.d[ib + 1] && A.d[ia + 2] === B.d[ib + 2] && A.d[ia + 3] === B.d[ib + 3];
			if (same) {
				const g = (A.d[ia] + A.d[ia + 1] + A.d[ia + 2]) / 3;
				out.data[o] = out.data[o + 1] = out.data[o + 2] = 128 + g / 4; out.data[o + 3] = 255;
			} else {
				n++; x0 = Math.min(x0, x); y0 = Math.min(y0, y); x1 = Math.max(x1, x); y1 = Math.max(y1, y);
				out.data[o] = 255; out.data[o + 1] = 0; out.data[o + 2] = 0; out.data[o + 3] = 255;
			}
		}
		if (n === 0 && A.w === B.w && A.h === B.h) return { pixels: 0, size: `${A.w}x${A.h}`, box: '', png: '' };
		cx.putImageData(out, 0, 0);
		return {
			pixels: n, size: A.w === B.w && A.h === B.h ? `${A.w}x${A.h}` : `${A.w}x${A.h} vs ${B.w}x${B.h}`,
			box: n ? `x ${x0}..${x1}, y ${y0}..${y1}` : '', png: cv.toDataURL('image/png').split(',')[1]
		};
	}, [a.toString('base64'), b.toString('base64')] as const);
}

/** Compare baseline (3.1.0) and candidate shots; write diff PNGs; return the mismatches. */
async function compare(name: string, base: { shots: Shot[]; layout: string }, cand: { shots: Shot[]; layout: string }): Promise<string[]> {
	expect(cand.layout, `${name}: the same dashboards and tabs`).toBe(base.layout);
	expect(cand.shots.map((s) => s.key)).toEqual(base.shots.map((s) => s.key));
	const bad: string[] = [];
	const dir = path.join(RUN, 'diffs', name);
	for (let i = 0; i < base.shots.length; i++) {
		const a = base.shots[i], b = cand.shots[i];
		if (a.png.equals(b.png)) continue;
		const isPng = (x: Buffer) => x.subarray(0, 4).equals(Buffer.from([0x89, 0x50, 0x4e, 0x47]));
		if (!isPng(a.png) || !isPng(b.png)) {
			bad.push(`${a.key}: baseline ${isPng(a.png) ? 'drew pixels' : a.png.toString()}, candidate ${isPng(b.png) ? 'drew pixels' : b.png.toString()}`);
			continue;
		}
		const d = await rgbaDiff(a.png, b.png);
		if (d.pixels === 0) continue; // the same RGBA, encoded differently
		fs.mkdirSync(dir, { recursive: true });
		const stem = a.key.replace(/[^A-Za-z0-9]+/g, '_');
		fs.writeFileSync(path.join(dir, `${stem}.baseline-3.1.0.png`), a.png);
		fs.writeFileSync(path.join(dir, `${stem}.candidate.png`), b.png);
		fs.writeFileSync(path.join(dir, `${stem}.diff.png`), Buffer.from(d.png, 'base64'));
		bad.push(`${a.key}: ${d.pixels} px differ (${d.box}; ${d.size}) -> ${path.join(dir, stem)}.diff.png`);
	}
	console.log(`[upgrade] ${name}: ${base.shots.length} screenshots compared, ${bad.length} differ`);
	return bad;
}

// ---------------------------------------------------------------- seeding

/** A 3.x source: a fresh install (its Sample) plus the v3 fixture; returns the seeded folder and X's full export. */
async function seed3(which: '3.0.1' | '3.1.0'): Promise<{ dir: string; exportFile: string }> {
	const dir = path.join(RUN, `seed-${which}`);
	const exportFile = path.join(RUN, `export-${which}.json`);
	if (fs.existsSync(`${dir}.done`)) return { dir, exportFile }; // seeded earlier in this run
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

/** 2.2.1, only inside `unshare -rn` (no network but loopback): fresh install + the v2 fixture via curl, then its v2 export. */
function seed2(): { dir: string; exportFile: string } {
	const probe = spawnSync('unshare', ['-rn', 'true'], { encoding: 'utf8' });
	if (probe.status !== 0) {
		throw new Error(
			`2.2.1 must run inside 'unshare -rn' (it has no multicast switch) and that is not usable here: ${(probe.stderr || '').trim() || `exit ${probe.status}`}. ` +
			'Refusing to run 2.2.1 with network access. (Ubuntu 24.04 blocks unprivileged user namespaces unless kernel.apparmor_restrict_unprivileged_userns=0 or an AppArmor profile allows it.)'
		);
	}
	assertNoStatusChecks(FIX_V2);
	const dir = path.join(RUN, 'seed-2.2.1');
	const exportFile = path.join(RUN, 'export-2.2.1.json');
	if (fs.existsSync(`${dir}.done`)) return { dir, exportFile };
	seedPort(dir);
	const script = `
set -euo pipefail
BIN="$1"; D="$2"; FIX="$3"; OUT="$4"; PORT="$5"; LOG="$6"
ip link set lo up
# No route but loopback: prove it before 2.2.1 starts.
if ip route get 1.1.1.1 >/dev/null 2>&1; then echo "network reachable inside the namespace" >&2; exit 90; fi
"$BIN" --data "$D" --host 127.0.0.1 >>"$LOG" 2>&1 &
PID=$!
trap 'kill $PID 2>/dev/null; wait $PID 2>/dev/null || true' EXIT
U="http://127.0.0.1:$PORT"
for i in $(seq 150); do curl -sf "$U/api/health" >/dev/null && break; sleep 0.2; done
curl -sf "$U/api/version" | grep -q '"version":"2.2.1"' || { echo "not 2.2.1: $(curl -s "$U/api/version")" >&2; exit 91; }
J="$D/../seed-2.2.1.cookies"
curl -sf -c "$J" -b "$J" -H 'Content-Type: application/json' -d '{"username":"admin","password":"${PASSWORD_OLD}"}' "$U/api/auth/login" >/dev/null
csrf() { awk '$6=="hops_csrf"{print $7}' "$J"; }
curl -sf -c "$J" -b "$J" -H "X-CSRF-Token: $(csrf)" -H 'Content-Type: application/json' -d '{"oldPassword":"${PASSWORD_OLD}","newPassword":"${PASSWORD}"}' "$U/api/auth/change-password" >/dev/null
curl -sf -c "$J" -b "$J" -H "X-CSRF-Token: $(csrf)" -F "file=@$FIX;type=application/json" "$U/api/config/import" >"$D/../seed-2.2.1.import.json"
curl -sf -c "$J" -b "$J" "$U/api/config/export" >"$OUT"
`;
	const r = spawnSync('unshare', ['-rn', 'bash', '-c', script, 'seed2', BIN['2.2.1'], dir, FIX_V2, exportFile, String(PORT), path.join(RUN, 'seed-2.2.1.log')], { encoding: 'utf8', timeout: 120_000 });
	if (r.status !== 0) throw new Error(`2.2.1 seeding failed (exit ${r.status}): ${r.stderr}; see ${path.join(RUN, 'seed-2.2.1.log')}`);
	const exp = JSON.parse(fs.readFileSync(exportFile, 'utf8'));
	expect(Array.isArray(exp.dashboards) && exp.dashboards.length > 0, '2.2.1 exported its dashboards').toBe(true);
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
	const ctx = await browser.newContext();
	diffPage = await ctx.newPage();
});

test.afterAll(async () => {
	await stop();
	await diffPage?.context().close();
});

test.afterEach(async () => {
	await stop(); // never leave a process behind a failed test
});

const SOURCES: { name: '2.2.1' | '3.0.1' | '3.1.0'; upgradeBackup: string }[] = [
	{ name: '3.1.0', upgradeBackup: 'pre-3.2-upgrade' },
	{ name: '3.0.1', upgradeBackup: 'pre-3.2-upgrade' },
	{ name: '2.2.1', upgradeBackup: 'pre-v3-migration' }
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
		await stop();

		await start('new', b, `inplace-${src.name}-candidate`);
		let api = await Api.signIn();
		const backups1 = await api.backups();
		const upg = backups1.filter((x) => x.name.includes(src.upgradeBackup));
		expect(upg.length, `the candidate took one ${src.upgradeBackup} backup (backups: ${backups1.map((x) => x.name).join(', ')})`).toBe(1);
		expect(upg[0].protected, `${src.upgradeBackup} is protected`).toBe(true);
		const cand = await shootAll(browser, `candidate on ${src.name} data`);
		const doc1 = await api.exportFull(path.join(RUN, `inplace-${src.name}-candidate-export-1.json`));
		expect(doc1.config.layoutVersion, 'the candidate stores layout version 3').toBe(3);
		await stop();

		// A second start changes nothing: same document, no second upgrade backup.
		await start('new', b, `inplace-${src.name}-candidate-2nd`);
		api = await Api.signIn();
		const doc2 = await api.exportFull(path.join(RUN, `inplace-${src.name}-candidate-export-2.json`));
		delete doc1.exportedAt; delete doc2.exportedAt;
		expect(doc2, 'a second start leaves the stored document as it was').toEqual(doc1);
		const backups2 = await api.backups();
		expect(backups2.filter((x) => x.name.includes(src.upgradeBackup)).map((x) => x.name), 'no second upgrade backup').toEqual(upg.map((x) => x.name));
		expect(backups2.filter((x) => /pre-(3\.2-upgrade|v3-migration)/.test(x.name)).length, 'no other upgrade backup').toBe(1);
		const newOnes = backups2.map((x) => x.name).filter((n) => !backups1.some((x) => x.name === n));
		await stop();

		const bad = await compare(`inplace-${src.name}`, base, cand);
		result(`in place ${src.name}: ${base.shots.length} shots, ${bad.length} differ; backup ${upg[0].name}; 2nd start new backups: ${newOnes.join(', ') || 'none'}`);
		expect(bad, `in place ${src.name}: every screenshot pixel-identical`).toEqual([]);
	});

	test(`${src.name} export imported draws exactly as 3.1.0 draws it`, async ({ browser }) => {
		const seed = await seedFor(src.name);
		const base = await importAndShoot(browser, '3.1.0', seed.exportFile, `import-${src.name}`);
		const cand = await importAndShoot(browser, 'new', seed.exportFile, `import-${src.name}`);
		const bad = await compare(`import-${src.name}`, base, cand);
		result(`by import ${src.name}: ${base.shots.length} shots, ${bad.length} differ`);
		expect(bad, `by import ${src.name}: every screenshot pixel-identical`).toEqual([]);
	});
}

async function importAndShoot(browser: Browser, which: '3.1.0' | 'new', file: string, label: string) {
	const dir = path.join(RUN, `${label}-${which === 'new' ? 'B-candidate' : 'A-baseline'}`);
	seedPort(dir);
	await start(which, dir, `${label}-${which}`);
	const api = await Api.signIn();
	const body = await importOk(api, file);
	expect(body.imported, `${which} imported every dashboard`).toBeGreaterThan(0);
	const shots = await shootAll(browser, `${which} ${label}`);
	await stop();
	return shots;
}

// The v2 fixture straight into 3.1.0 and the candidate, no 2.2.1 process involved: the same
// converter path as a 2.2.1 export, available even where 2.2.1 cannot be run.
test('the v2 fixture imported directly draws exactly as 3.1.0 draws it', async ({ browser }) => {
	const base = await importAndShoot(browser, '3.1.0', FIX_V2, 'import-v2-fixture');
	const cand = await importAndShoot(browser, 'new', FIX_V2, 'import-v2-fixture');
	const bad = await compare('import-v2-fixture', base, cand);
	result(`v2 fixture direct import: ${base.shots.length} shots, ${bad.length} differ`);
	expect(bad).toEqual([]);
});

test('3.1.0 refuses an export made by the candidate, naming a newer HOPS', async () => {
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
	expect(JSON.parse(fs.readFileSync(file, 'utf8')).config.layoutVersion).toBe(3);
	const dir = path.join(RUN, 'newer-3.1.0');
	seedPort(dir);
	await start('3.1.0', dir, 'newer-3.1.0');
	const api = await Api.signIn();
	const before = await api.exportFull(path.join(RUN, 'newer-3.1.0-before.json'));
	const res = await api.importFile(file);
	const text = await res.text();
	expect(res.status, text).toBe(400);
	expect(text).toContain('newer HOPS');
	const after = await api.exportFull(path.join(RUN, 'newer-3.1.0-after.json'));
	delete before.exportedAt; delete after.exportedAt;
	expect(after, 'nothing was imported').toEqual(before);
	result(`newer-HOPS refusal: 400 "${JSON.parse(text).error}"`);
});
