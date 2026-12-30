import { defineConfig } from 'vitest/config';
import { svelte, vitePreprocess } from '@sveltejs/vite-plugin-svelte';
import { svelteTesting } from '@testing-library/svelte/vite';
import path from 'path';

export default defineConfig({
	plugins: [svelte({ configFile: false, preprocess: vitePreprocess() }), svelteTesting()],
	define: {
		__APP_VERSION__: JSON.stringify('test'),
		__PACKAGED_ICONS_VERSION__: JSON.stringify('testicons'),
		__PRESETS_VERSION__: JSON.stringify('testpresets')
	},
	resolve: {
		alias: {
			$app: path.resolve('./src/test/mocks/app')
		},
		// Use the browser export from svelte so we get DOM-aware components
		conditions: ['browser']
	},
	test: {
		environment: 'jsdom',
		globals: true,
		setupFiles: ['./src/test/setup.ts'],
		include: ['src/**/*.{test,spec}.{js,ts}']
	}
});
