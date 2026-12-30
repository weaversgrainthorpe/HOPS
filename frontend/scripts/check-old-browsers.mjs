#!/usr/bin/env node
// Checks that the built CSS and scripts still work on the older iPads, iPhones and kiosk browsers HOPS is for (Safari 16.0,
// Chrome 107). The last step of `npm run build`, so every build is checked: a release's, the container's, a trial one's.
//       node scripts/check-old-browsers.mjs build
//
// Vite's shrinker writes the CSS for the browsers in build.target (vite.config.ts). For newer ones it turns
// "@media (max-width: 480px)" into "@media (width<=480px)", which Safari before 16.4 and Chrome before 104 skip whole:
// the desktop layout, squeezed onto the phone. It also drops the 100vh line that a browser without dvh needs in front
// of the 100dvh one. Vite 8's own list does both (Task 8.77).
//
// A pattern that looks back, "(?<=" or "(?<!", is not something Vite can rewrite: Safari before 16.4 refuses it, and
// with it the script or the tile it is in (Task 8.80).
import { readdirSync, readFileSync, realpathSync } from 'node:fs';
import { join } from 'node:path';
import { gunzipSync } from 'node:zlib';
import { fileURLToPath } from 'node:url';

/**
 * What an older browser would miss in this CSS, one line for each.
 * @param {{ name: string, text: string }[]} files
 * @returns {string[]}
 */
export function oldBrowserFaults(files) {
	const faults = [];
	let maxWidth = 0;
	let dvh = 0;
	for (const { name, text } of files) {
		const css = text.replace(/\/\*[\s\S]*?\*\//g, '');
		for (const [, asks] of css.matchAll(/@media([^{]*)\{/g)) {
			if (/[<>]/.test(asks)) faults.push(`${name}: "@media${asks}" is written with < or >`);
			if (/max-width\s*:/.test(asks)) maxWidth++;
		}
		for (const [, block] of css.matchAll(/\{([^{}]*)\}/g)) {
			const lines = block.split(';').map((l) => l.trim());
			lines.forEach((line, i) => {
				if (!/\d+dvh\b/.test(line)) return;
				dvh++;
				if (!lines.slice(0, i).includes(line.replace(/(\d)dvh\b/g, '$1vh'))) faults.push(`${name}: "${line}" has no vh line in front of it`);
			});
		}
	}
	// Nothing found to check is a fault too: the CSS has moved, or is written in a way this can't read.
	if (files.length === 0) faults.push('there is no CSS file');
	if (maxWidth === 0) faults.push('there is no "@media (max-width: …)"');
	if (dvh === 0) faults.push('there is no dvh height');
	return faults;
}

/**
 * What an older browser would refuse in these scripts, one line for each. Any "(?<=" or "(?<!" counts, inside a text
 * too: Vite writes a pattern its target can't read as RegExp("…"), which fails when it runs. A named group, "(?<name>",
 * is fine. Nothing HOPS shows on screen holds either; words that one day must can write them in 2 pieces.
 * @param {{ name: string, text: string }[]} files
 * @returns {string[]}
 */
export function oldBrowserScriptFaults(files) {
	if (files.length === 0) return ['there is no script'];
	return files.flatMap(({ name, text }) =>
		[...text.matchAll(/.{0,30}\(\?<[=!].{0,30}/g)].map(([found]) => `${name}: "${found}" looks back`));
}

/**
 * Every file of one kind in a build, as shipped: as it is, or packed (scripts/pack-gzip.mjs).
 * @param {string} dir
 * @param {'css' | 'js'} kind
 */
export function builtFiles(dir, kind) {
	const ours = kind === 'css' ? /\.css(\.gz)?$/ : /\.m?js(\.gz)?$/;
	return readdirSync(dir, { recursive: true, encoding: 'utf8' })
		.filter((name) => ours.test(name))
		.map((name) => {
			const bytes = readFileSync(join(dir, name));
			return { name, text: (name.endsWith('.gz') ? gunzipSync(bytes) : bytes).toString('utf8') };
		});
}

if (process.argv[1] && realpathSync(process.argv[1]) === fileURLToPath(import.meta.url)) {
	const dir = process.argv[2] ?? 'build';
	const css = builtFiles(dir, 'css');
	const scripts = builtFiles(dir, 'js');
	const faults = [...oldBrowserFaults(css), ...oldBrowserScriptFaults(scripts)];
	if (faults.length) {
		console.error(`check-old-browsers: older iPads, iPhones and kiosk browsers can't use parts of this build:\n  ${faults.join('\n  ')}\nFor the CSS, see build.target in vite.config.ts; a pattern that looks back must be written another way.`);
		process.exit(1);
	}
	console.log(`check-old-browsers: ${css.length} CSS files and ${scripts.length} scripts read, all in the form older browsers know`);
}
