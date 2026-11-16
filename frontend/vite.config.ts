import { sveltekit } from '@sveltejs/kit/vite';
import { defineConfig } from 'vite';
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

export default defineConfig({
	plugins: [sveltekit()],
	define: {
		__APP_VERSION__: JSON.stringify(pkg.version),
		__PACKAGED_ICONS_VERSION__: JSON.stringify(packagedIconsVersion())
	},
	server: {
		host: true,
		port: 5173,
		proxy: {
			'/api': {
				target: 'http://localhost:8080',
				changeOrigin: true
			},
			'/backgrounds': {
				target: 'http://localhost:8080',
				changeOrigin: true
			},
			'/presets': {
				target: 'http://localhost:8080',
				changeOrigin: true
			},
			'/icons': {
				target: 'http://localhost:8080',
				changeOrigin: true
			}
		}
	}
});
