// @ts-nocheck: a plain build script (node), type-checked by its tests, not by svelte-check.
// Writes the Dashboard Icons set's own categories (Task 150), which the server uses to put its app icons in HOPS's
// categories (Task 154): names only, and only the icons HOPS ships (backend/internal/assets/dashboard-icons).
//
// The source is the Dashboard Icons project's metadata.json (homarr-labs/dashboard-icons, Apache 2.0),
// read from a local path given as the argument. That file is NEVER shipped or committed (it holds
// contributors' names and emails): only the category names and icon names are written. Nothing is
// fetched, here or when HOPS runs. Run it by hand when the Dashboard Icons are updated, and commit the file it
// writes: backend/internal/builtinicons/dashboard_icon_categories.json (the browser keeps no copy: rework phase 3.4):
//
//   node scripts/generate-dashboard-icon-categories.mjs <metadata.json> --commit <sha> --date <YYYY-MM-DD>
//
// Last run on upstream commit 8c99982c59c1a2dd75b5353f92f115bc4131f30d (2026-11-23).
//
// An icon's light and dark files (its metadata `colors`, or <name>-light / <name>-dark) are in its
// categories too: each is its own icon in Built-in icons, as the Source button counts them.
//
// The upstream names are tidied (tidyCategory): dashes become spaces, sentence case, known acronyms
// kept in capitals, and names that then match are merged (Media / media). Near-synonyms ("Finance" and
// "Finance & banking") are left as they are: no mapping is invented.
import { readFileSync, writeFileSync, readdirSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));
const ICONS = join(here, '..', '..', 'backend', 'internal', 'assets', 'dashboard-icons');
const OUT_BACKEND = join(here, '..', '..', 'backend', 'internal', 'builtinicons', 'dashboard_icon_categories.json');

/** Words kept as written, whatever case upstream used. */
const KEEP = { ai: 'AI', llm: 'LLM', vpn: 'VPN', devops: 'DevOps' };

/**
 * One upstream category name, tidied: "Developer-Tools" → "Developer tools", "AI-&-LLM-Platforms" →
 * "AI & LLM platforms", "home-automation" → "Home automation", "E-commerce-Platforms" → "E-commerce
 * platforms" (E-commerce keeps its own dash).
 */
export function tidyCategory(raw) {
	const words = String(raw)
		.trim()
		.replace(/e-commerce/gi, 'e\u0000commerce')
		.split(/[-\s]+/)
		.filter(Boolean)
		.map((w) => KEEP[w.toLowerCase()] ?? w.toLowerCase());
	const s = words.join(' ').replace(/\u0000/g, '-');
	return s.charAt(0).toUpperCase() + s.slice(1);
}

/** The shipped Dashboard Icons, by bare name (light/dark files included). */
export function shippedIcons(dir = ICONS) {
	const names = readdirSync(dir)
		.filter((f) => /\.svg(\.gz)?$/.test(f))
		.map((f) => f.replace(/\.svg(\.gz)?$/, ''));
	if (!names.length) throw new Error(`no icons found in ${dir}`);
	return new Set(names);
}

/**
 * { tidied category: [shipped icon names, sorted] }, categories sorted. Only shipped icons; an icon's
 * light and dark files go with it.
 */
export function buildCategories(meta, shipped) {
	if (!meta || typeof meta !== 'object') throw new Error('the metadata is not an object');
	const out = new Map();
	for (const [name, entry] of Object.entries(meta)) {
		const cats = Array.isArray(entry?.categories) ? entry.categories : [];
		if (!cats.length) continue;
		const files = [name, entry.colors?.dark, entry.colors?.light, `${name}-dark`, `${name}-light`].filter((n) => n && shipped.has(n));
		if (!files.length) continue;
		for (const c of cats) {
			const t = tidyCategory(c);
			if (!t) continue;
			if (!out.has(t)) out.set(t, new Set());
			for (const f of files) out.get(t).add(f);
		}
	}
	const sorted = {};
	for (const t of [...out.keys()].sort((a, b) => a.localeCompare(b, undefined, { sensitivity: 'base' }))) sorted[t] = [...out.get(t)].sort();
	return sorted;
}

/** The categories for the server (Task 154): JSON, one category per line so a diff reads well. */
export function renderBackend(cats, commit, date) {
	const lines = Object.entries(cats).map(([c, names]) => `    ${JSON.stringify(c)}: ${JSON.stringify(names)}`);
	return `{\n  "generatedBy": "frontend/scripts/generate-dashboard-icon-categories.mjs",\n  "upstream": ${JSON.stringify(`homarr-labs/dashboard-icons metadata.json (Apache 2.0), commit ${commit} (${date})`)},\n  "categories": {\n${lines.join(',\n')}\n  }\n}\n`;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
	const args = process.argv.slice(2);
	const opt = (k) => {
		const i = args.indexOf(k);
		return i >= 0 ? args[i + 1] : undefined;
	};
	const input = args.find((a, i) => !a.startsWith('--') && !['--commit', '--date'].includes(args[i - 1]));
	const commit = opt('--commit');
	const date = opt('--date');
	if (!input || !commit || !date) {
		console.error('usage: node scripts/generate-dashboard-icon-categories.mjs <metadata.json> --commit <sha> --date <YYYY-MM-DD>');
		process.exit(1);
	}
	let cats;
	try {
		cats = buildCategories(JSON.parse(readFileSync(input, 'utf8')), shippedIcons());
	} catch (e) {
		console.error(`✗ couldn't build the Dashboard Icons categories: ${e instanceof Error ? e.message : e}`);
		process.exit(1);
	}
	const n = Object.keys(cats).length;
	if (!n) {
		console.error('✗ no categories found — refusing to write an empty list');
		process.exit(1);
	}
	writeFileSync(OUT_BACKEND, renderBackend(cats, commit, date));
	const icons = new Set(Object.values(cats).flat()).size;
	console.log(`✓ wrote backend/internal/builtinicons/dashboard_icon_categories.json (${n} categories, ${icons} icons)`);
}
