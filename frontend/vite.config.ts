import adapter from '@sveltejs/adapter-static';
import { vitePreprocess } from '@sveltejs/vite-plugin-svelte';
import { sveltekit } from '@sveltejs/kit/vite';
import { defineConfig } from 'vite';
// @ts-ignore - a plain .mjs build helper
import iconifyOwnEndpoint from './scripts/iconify-own-endpoint.mjs';
// @ts-ignore - fs is available in Node.js environment
import { readFileSync, readdirSync } from 'fs';
// @ts-ignore - crypto is available in Node.js environment
import { createHash } from 'crypto';

const pkg = JSON.parse(readFileSync('./package.json', 'utf-8'));

// A hash of the packaged dashboard icons the backend embeds (names and stored bytes; most are stored
// gzip-compressed as name.svg.gz, see scripts/pack-gzip.mjs). The UI adds it to their URLs
// (src/lib/utils/packagedIcon.ts), so a changed icon gets a new URL and no browser keeps the old one
// from its one-year cache. No icons, no build: never a silent fallback.
function packagedIconsVersion(): string {
	const dir = '../backend/internal/assets/dashboard-icons';
	let names: string[];
	try {
		names = readdirSync(dir).filter((n: string) => n.endsWith('.svg') || n.endsWith('.svg.gz')).sort();
	} catch (e) {
		throw new Error(`The packaged icons (${dir}) can't be read to version their URLs: ${e}`);
	}
	if (names.length === 0) throw new Error(`No packaged icons in ${dir}`);
	const h = createHash('sha256');
	for (const n of names) h.update(n.replace(/\.gz$/, '') + '\0').update(readFileSync(`${dir}/${n}`)).update('\0');
	return h.digest('hex').slice(0, 10);
}

// A hash of the background presets the backend embeds (names and bytes, and the name map that sends
// a duplicate to its picture). The UI adds it to every /presets/ address it draws
// (src/lib/utils/presetUrl.ts): a release that changes a preset's picture (3.2 gives Orange glow and
// Raspberry Pi their own) changes its URL, so no browser keeps the old one from its one-year cache.
// Saved layouts keep their plain /presets/<name>.jpg. No presets, no build: never a silent fallback.
function presetsVersion(): string {
	const dir = '../backend/internal/assets/presets';
	const map = '../backend/internal/assets/preset_names_gen.go';
	let names: string[];
	try {
		names = readdirSync(dir).sort();
	} catch (e) {
		throw new Error(`The presets (${dir}) can't be read to version their URLs: ${e}`);
	}
	if (names.length === 0) throw new Error(`No presets in ${dir}`);
	const h = createHash('sha256');
	for (const n of names) h.update(n + '\0').update(readFileSync(`${dir}/${n}`)).update('\0');
	h.update(readFileSync(map));
	return h.digest('hex').slice(0, 10);
}

export default defineConfig({
	build: {
		// The browsers the CSS and scripts are written for: Vite 7's own list, so that HOPS keeps working on older iPads,
		// iPhones and kiosk browsers. Vite 8's newer one writes "@media (width<=480px)" for "(max-width: 480px)", which
		// those skip whole. Checked at the end of every build (scripts/check-old-browsers.mjs).
		target: ['chrome107', 'edge107', 'firefox104', 'safari16']
	},
	// iconifyOwnEndpoint: the shipped page names no outside icon service (Task 171).
	plugins: [
		iconifyOwnEndpoint(),
		sveltekit({
			preprocess: vitePreprocess(),
			// A static build: the HOPS server embeds it (backend/internal/web), and
			// `npm run build` then stores its text files gzip-compressed (scripts/pack-gzip.mjs).
			adapter: adapter({
				pages: 'build',
				assets: 'build',
				fallback: 'index.html',
				precompress: false,
				strict: true
			}),
			// Registered by lib/stores/offlineCopy.ts, which shows a failure instead of only logging it.
			serviceWorker: { register: false },
			// No timer that looks for a new build. SvelteKit still asks HOPS for _app/version.json when the window gets the
			// focus or its tab is shown again; it uses the answer only when a page's file can't be loaded. What tells the
			// person that the page and the server differ is HOPS's own VersionMismatchBanner.
			version: { pollInterval: 0 }
		})
	],
	define: {
		__APP_VERSION__: JSON.stringify(pkg.version),
		__PACKAGED_ICONS_VERSION__: JSON.stringify(packagedIconsVersion()),
		__PRESETS_VERSION__: JSON.stringify(presetsVersion())
	},
	server: {
		host: true,
		port: 5173,
		proxy: {
			'/api': {
				target: 'http://localhost:8080',
				changeOrigin: true
			},
			'/pictures/': {
				target: 'http://localhost:8080',
				changeOrigin: true
			},
			'/presets': {
				target: 'http://localhost:8080',
				changeOrigin: true
			}
		}
	}
});
