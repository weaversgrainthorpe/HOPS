import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
// @ts-ignore - a plain .mjs build helper
import { rewriteIconifyHosts, REWRITES } from '../../../scripts/iconify-own-endpoint.mjs';

// Task 171: the shipped page names no outside icon service. The build rewrites the icon component's
// default sources to HOPS's own icon address (scripts/iconify-own-endpoint.mjs, in vite.config.ts).
describe('iconify-own-endpoint', () => {
	const require = createRequire(import.meta.url);
	const file = require.resolve('@iconify/svelte/dist/functions.js');
	const code = readFileSync(file, 'utf8');

	it('leaves the pinned icon component with no outside address for icons, and points it at HOPS', () => {
		const out = rewriteIconifyHosts(code);
		for (const { from } of REWRITES as { from: string }[]) {
			expect(code).toContain(from);
			expect(out).not.toContain(from);
		}
		// No web address is left anywhere in the component's source list.
		const sources = out.split('\n').filter((l: string) => /fallBackAPISources|createAPIConfig\(\{ resources/.test(l));
		expect(sources.length).toBeGreaterThan(0);
		for (const l of sources) expect(l).not.toMatch(/https?:/);
		expect(out).toContain('"/api/icons/iconify"');
	});

	it('fails, never passes quietly, when the component changed and there is nothing to rewrite', () => {
		expect(() => rewriteIconifyHosts('const x = 1;')).toThrow(/no longer contains/);
	});
});
