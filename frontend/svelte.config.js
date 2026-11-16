import adapter from '@sveltejs/adapter-static';
import { vitePreprocess } from '@sveltejs/vite-plugin-svelte';

/** @type {import('@sveltejs/kit').Config} */
const config = {
	// Consult https://svelte.dev/docs/kit/integrations
	// for more information about preprocessors
	preprocess: vitePreprocess(),

	kit: {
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
		serviceWorker: { register: false }
	}
};

export default config;
