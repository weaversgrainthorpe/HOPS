#!/usr/bin/env node
// Stores text files gzip-compressed, in place: "x.js" becomes "x.js.gz" (and
// "x.js" is removed). The HOPS server embeds the result and reads it through
// backend/internal/packedfs, which lists and reads "x.js.gz" as "x.js" and
// sends the stored bytes with Content-Encoding: gzip. Used for:
//   - the built UI, after `vite build` (package.json "build"):
//       node scripts/pack-gzip.mjs build
//   - the packaged Dashboard Icons (repo root; hops.svg stays plain because
//     scripts/build-icons.sh writes and checks it):
//       node frontend/scripts/pack-gzip.mjs backend/internal/assets/dashboard-icons --ext .svg --keep hops.svg
//   - the reverse, to edit or minify the icons as plain SVG files:
//       node frontend/scripts/pack-gzip.mjs <dir> --unpack
//
// A file is packed only when that makes it smaller. The output is the same for
// the same input (level 9, no name or time in the gzip header). Any failure
// stops with a non-zero exit; each file is checked to unpack to its own bytes
// before the plain copy is removed.
import { readdirSync, readFileSync, writeFileSync, unlinkSync, statSync } from 'node:fs';
import { join, extname, basename } from 'node:path';
import { gzipSync, gunzipSync, constants } from 'node:zlib';

const DEFAULT_EXT = ['.js', '.mjs', '.css', '.html', '.json', '.svg', '.txt', '.webmanifest', '.xml', '.map'];

function fail(msg) {
	console.error(`pack-gzip: ${msg}`);
	process.exit(1);
}

const args = process.argv.slice(2);
let dir = '';
let exts = DEFAULT_EXT;
let keep = new Set(['index.html']); // read by the server for its CSP and by build checks
let unpack = false;
for (let i = 0; i < args.length; i++) {
	const a = args[i];
	if (a === '--ext') exts = (args[++i] ?? '').split(',').filter(Boolean);
	else if (a === '--keep') keep = new Set((args[++i] ?? '').split(',').filter(Boolean));
	else if (a === '--unpack') unpack = true;
	else if (a.startsWith('--')) fail(`unknown option ${a}`);
	else if (!dir) dir = a;
	else fail(`one directory only (got ${dir} and ${a})`);
}
if (!dir) fail('usage: pack-gzip.mjs <dir> [--ext .svg,.js] [--keep name,name] [--unpack]');
try {
	if (!statSync(dir).isDirectory()) fail(`${dir} is not a directory`);
} catch (e) {
	fail(`${dir} can't be read: ${e.message}`);
}

function* walk(d) {
	for (const e of readdirSync(d, { withFileTypes: true })) {
		const p = join(d, e.name);
		if (e.isDirectory()) yield* walk(p);
		else if (e.isFile()) yield p;
	}
}

let packed = 0;
let plainKept = 0;
let before = 0;
let after = 0;
for (const p of walk(dir)) {
	if (unpack) {
		if (!p.endsWith('.gz')) continue;
		const out = p.slice(0, -3);
		writeFileSync(out, gunzipSync(readFileSync(p)));
		unlinkSync(p);
		packed++;
		continue;
	}
	if (p.endsWith('.gz') || !exts.includes(extname(p)) || keep.has(basename(p))) continue;
	const raw = readFileSync(p);
	const gz = gzipSync(raw, { level: constants.Z_BEST_COMPRESSION });
	gz[9] = 255; // gzip header OS byte: "unknown", the same on every platform
	if (gz.length >= raw.length) {
		plainKept++;
		continue;
	}
	if (Buffer.compare(gunzipSync(gz), raw) !== 0) fail(`${p}: the packed copy doesn't unpack to the same bytes`);
	writeFileSync(p + '.gz', gz);
	unlinkSync(p);
	packed++;
	before += raw.length;
	after += gz.length;
}
if (unpack) console.log(`pack-gzip: unpacked ${packed} files in ${dir}`);
else
	console.log(
		`pack-gzip: ${dir}: packed ${packed} files, ${before} → ${after} bytes; ${plainKept} left plain (no smaller packed)`
	);
