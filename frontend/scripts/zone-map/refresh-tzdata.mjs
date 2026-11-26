// @ts-nocheck: a plain build script (node), type-checked by its tests, not by svelte-check.
// The one-off refresh of HOPS's copy of tzdata's zic input, scripts/zone-map/tzdata.zi (Task 185), from which the
// Time zone map's hours are worked out (zone-hours.mjs). Run BY HAND, never by CI or a normal build: it downloads.
//
//   node frontend/scripts/zone-map/refresh-tzdata.mjs
//
// Needs at refresh time: tar and awk (nothing else; no make). Normal HOPS builds and `npm run zonemap` need neither.
//
// What it does, in order (each failure is said, exits non-zero and writes nothing):
//   1. Checks tar and awk are there, then removes HOPS's old copy (tzdata.zi) first, so a refresh that fails leaves
//      no old copy passing as new (the generator then says it is missing; `git checkout` brings it back).
//   2. Downloads the official tzdata tarball (TARBALL_URL) into frontend/.zone-shapes-download (git-ignored) and
//      checks its SHA-256 against TARBALL_SHA256. A copy already there with the right checksum is used as it is.
//   3. Unpacks it into a fresh folder there, and checks its `version` file says RELEASE.
//   4. Builds tzdata.zi as the tarball's own Makefile does for `make tzdata.zi` (main form), by running the
//      Makefile's two awk steps itself (this machine has no make; the owner's call, 2026-11-26): first ziguard.awk
//      over the data files into main.zi, then zishrink.awk over main.zi. The values (DATAFORM=main, TDATA,
//      empty PACKRATDATA and PACKRATLIST, REDO=posix_only, the deps list) are copied from tzdata 2026f's Makefile
//      (its rules "vanguard.zi main.zi rearguard.zi:" and "tzdata.zi:"); check them against the new Makefile when
//      updating RELEASE.
//   5. Refuses a result that doesn't start "# version RELEASE" or is far short, then writes the committed copy and
//      prints its SHA-256: record it as TZDATA_ZI_SHA256 below (a test checks the committed copy against it).
//      Then run: npm run zonemap
//
// tzdata is in the public domain (THIRD_PARTY_NOTICES.md).
import { spawnSync } from 'node:child_process';
import { existsSync, mkdirSync, readFileSync, renameSync, rmSync, statSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { DOWNLOAD_DIR, RELEASE, sha256 } from './refresh-zone-shapes.mjs';

const here = dirname(fileURLToPath(import.meta.url));
export const TARBALL_URL = `https://data.iana.org/time-zones/releases/tzdata${RELEASE}.tar.gz`;
/** The SHA-256 of that tarball, recorded from its first download (2026-11-26). */
export const TARBALL_SHA256 = '01b4a91cec5167ed48c11e8ab78f2048cead78ce94b0cafcad0ae8c5a3044d3d';
/** The SHA-256 of the tzdata.zi this refresh built from it (2026-11-26); the committed copy must match. */
export const TZDATA_ZI_SHA256 = '76f36b09780cd03f8d0576d0208813395e01bbc9bd861e9bdeadb4db35721fda';
export const TZDATA_OUT = join(here, 'tzdata.zi');
/** A tzdata.zi smaller than this is a broken run, never written (2026f's is about 100 KB). */
export const SMALLEST_ZI = 50_000;

/** The Makefile's values (tzdata 2026f): DATAFORM, TDATA (YDATA, NDATA, BACKWARD), PACKRATDATA, PACKRATLIST, REDO. */
export const DATAFORM = 'main';
export const TDATA = ['africa', 'antarctica', 'asia', 'australasia', 'europe', 'northamerica', 'southamerica', 'etcetera', 'factory', 'backward'];
export const REDO = 'posix_only';

/** The two awk steps of `make tzdata.zi`, as argument lists (run in the unpacked folder, LC_ALL=C for the second). */
export function zicSteps(version) {
	return [
		{ args: ['-v', `DATAFORM=${DATAFORM}`, '-v', 'PACKRATDATA=', '-v', 'PACKRATLIST=', '-f', 'ziguard.awk', ...TDATA], out: `${DATAFORM}.zi` },
		{
			args: ['-v', `dataform=${DATAFORM}`, '-v', `deps=${['ziguard.awk', ...TDATA, 'zishrink.awk'].join(' ')}`, '-v', `redo=${REDO}`, '-v', `version=${version}`, '-f', 'zishrink.awk', `${DATAFORM}.zi`],
			out: 'tzdata.zi'
		}
	];
}

/** Refuses a built tzdata.zi that isn't this release's, or is far short. */
export function checkZi(text, release = RELEASE) {
	if (!text.startsWith(`# version ${release}\n`)) throw new Error(`the built tzdata.zi doesn't start "# version ${release}": refusing to use it`);
	if (text.length < SMALLEST_ZI) throw new Error(`the built tzdata.zi is only ${text.length} bytes, not the 100 KB or so it should be: refusing to use it`);
}

function run(cmd, args, opts = {}) {
	const r = spawnSync(cmd, args, { encoding: 'utf8', maxBuffer: 64 * 1024 * 1024, ...opts });
	if (r.error) throw new Error(`couldn't run ${cmd}: ${r.error.message}`);
	if (r.status !== 0) throw new Error(`${cmd} ${args.slice(0, 4).join(' ')} … failed (exit ${r.status}): ${(r.stderr || '').trim().slice(0, 400)}`);
	return r.stdout;
}

async function download() {
	mkdirSync(DOWNLOAD_DIR, { recursive: true });
	const file = join(DOWNLOAD_DIR, `tzdata${RELEASE}.tar.gz`);
	if (existsSync(file)) {
		const buf = readFileSync(file);
		if (sha256(buf) === TARBALL_SHA256) {
			console.log(`  using the copy already downloaded (${file}), SHA-256 ${TARBALL_SHA256}`);
			return file;
		}
		// A copy that differs is moved out of the way before the new download, never used.
		rmSync(file);
	}
	console.log(`  downloading ${TARBALL_URL}`);
	let res;
	try {
		res = await fetch(TARBALL_URL);
	} catch (e) {
		throw new Error(`couldn't reach data.iana.org to download tzdata: ${e instanceof Error ? e.message : e}`);
	}
	if (!res.ok) throw new Error(`the download of tzdata failed: data.iana.org answered ${res.status} ${res.statusText}`);
	const buf = Buffer.from(await res.arrayBuffer());
	const got = sha256(buf);
	if (got !== TARBALL_SHA256) throw new Error(`the download's SHA-256 is ${got}, not the recorded ${TARBALL_SHA256}: refusing to use it`);
	writeFileSync(file, buf);
	console.log(`  downloaded ${buf.length} bytes, SHA-256 ${got} (as recorded)`);
	return file;
}

async function main() {
	// Checked first, before anything is removed or downloaded.
	for (const tool of ['tar', 'awk']) {
		const r = spawnSync(tool, ['--version'], { encoding: 'utf8' });
		if (r.error) throw new Error(`couldn't run: ${tool} isn't installed (the refresh needs tar and awk)`);
	}
	if (existsSync(`${TZDATA_OUT}.part`)) rmSync(`${TZDATA_OUT}.part`);
	if (existsSync(TZDATA_OUT)) {
		rmSync(TZDATA_OUT);
		console.log(`  removed the old copy (${TZDATA_OUT}) first`);
	}
	const tarball = await download();
	const dir = join(DOWNLOAD_DIR, `tzdata-${RELEASE}`);
	rmSync(dir, { recursive: true, force: true });
	mkdirSync(dir, { recursive: true });
	run('tar', ['-xzf', tarball, '-C', dir]);
	const version = existsSync(join(dir, 'version')) ? readFileSync(join(dir, 'version'), 'utf8').split('\n')[0].trim() : '';
	if (version !== RELEASE) throw new Error(`the tarball's version file says "${version}", not ${RELEASE}: refusing to use it`);
	for (const step of zicSteps(version)) {
		// As the Makefile does, in the C locale (through env(1), so this script sets no environment of its own).
		const out = run('env', ['LC_ALL=C', 'awk', ...step.args], { cwd: dir });
		writeFileSync(join(dir, step.out), out);
	}
	const built = readFileSync(join(dir, 'tzdata.zi'), 'utf8');
	checkZi(built);
	writeFileSync(`${TZDATA_OUT}.part`, built);
	renameSync(`${TZDATA_OUT}.part`, TZDATA_OUT);
	console.log(`✓ wrote ${TZDATA_OUT}: ${statSync(TZDATA_OUT).size} bytes, SHA-256 ${sha256(Buffer.from(built))}. Record it as TZDATA_ZI_SHA256, then run: npm run zonemap`);
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
	main().catch((e) => {
		console.error(`✗ couldn't refresh tzdata.zi: ${e instanceof Error ? e.message : e}`);
		process.exit(1);
	});
}
