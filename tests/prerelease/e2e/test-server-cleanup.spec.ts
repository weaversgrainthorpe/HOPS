import { test, expect } from './fixtures';
import config from '../playwright.config';
import { spawn } from 'node:child_process';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';
import { fileURLToPath } from 'node:url';

// The harness's own clean-up (fix round 2026-12-09): start-test-server.sh makes a data folder, a fake helper bundle
// folder and two files that tell the specs where the database and the helper are, and must remove every one of them
// when Playwright stops it. Playwright stops its web server the way playwright.config.ts says (webServer.
// gracefulShutdown); with nothing said it kills the whole process group with SIGKILL, which no clean-up can catch,
// and every run left its files behind in the temp folder.
//
// Here a second copy of the harness's server is started exactly as Playwright starts it (its own port, and its own
// temp folder so only what it made is looked at), stopped exactly as Playwright stops it, and its temp folder must
// then be empty.

const HERE = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const PORT = String(Number(process.env.HOPS_TEST_PORT || '18080') + 16);
// The line the server logs once everything it makes is made (the helper started, or release mode's note instead).
const READY = /HOPS helper \(dev build\) started|Release mode: no HOPS helper/;

test('the test server removes every file it made when Playwright stops it', async () => {
	const web = Array.isArray(config.webServer) ? config.webServer[0] : config.webServer;
	expect(web?.command).toBe('./start-test-server.sh');
	const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'hops-cleanup-check-'));
	const child = spawn(web!.command, [], {
		cwd: HERE,
		env: { ...process.env, ...web!.env, HOPS_TEST_PORT: PORT, TMPDIR: tmp },
		detached: true, // its own process group, as Playwright starts it
		stdio: ['ignore', 'ignore', 'pipe']
	});
	const exited = new Promise<void>((resolve) => child.once('exit', () => resolve()));
	let log = '';
	try {
		await new Promise<void>((resolve, reject) => {
			child.stderr!.on('data', (b: Buffer) => {
				log += b.toString();
				if (READY.test(log)) resolve();
			});
			child.once('exit', (code) => reject(new Error(`the test server stopped by itself (exit ${code}):\n${log}`)));
		});
		const made = fs.readdirSync(tmp).sort();
		// Not vacuous: it made its data folder and its two info files (and, in the dev build, the bundle folder).
		expect(made).toEqual(expect.arrayContaining([`hops-prerelease-data-${PORT}.json`, `hops-prerelease-helper-${PORT}.json`]));
		expect(made.some((f) => /^hops-prerelease-[A-Za-z0-9]{6}$/.test(f))).toBe(true);

		// Stopped as Playwright stops it: the configured signal to the process group, then SIGKILL after the timeout;
		// with no gracefulShutdown, SIGKILL at once.
		const g = web!.gracefulShutdown;
		process.kill(-child.pid!, g ? g.signal : 'SIGKILL');
		if (g) {
			const timer = setTimeout(() => process.kill(-child.pid!, 'SIGKILL'), g.timeout);
			await exited;
			clearTimeout(timer);
		} else {
			await exited;
		}
		expect(fs.readdirSync(tmp), `what the test server left behind:\n${log}`).toEqual([]);
	} finally {
		try {
			process.kill(-child.pid!, 'SIGKILL');
		} catch {
			// already gone: the usual case
		}
		fs.rmSync(tmp, { recursive: true });
	}
});
