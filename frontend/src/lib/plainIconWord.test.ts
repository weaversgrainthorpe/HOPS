import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

// Owner O3 (2026-12-07; review 3.6c list r10, R10-11; tenet 12, R6 one name per idea): HOPS's fallback icon is "the
// plain icon" everywhere: no screen, message, Help text or import preview says "generic icon".
describe('the fallback icon has one name', () => {
	it('no page or component says "generic icon"', () => {
		const up = '..'; // a variable: a literal here becomes a bundled asset's URL
		const root = fileURLToPath(new URL(up, import.meta.url)); // src/
		const files: string[] = [];
		const walk = (dir: string) => {
			for (const name of readdirSync(dir)) {
				const p = join(dir, name);
				if (statSync(p).isDirectory()) walk(p);
				else if (/\.(svelte|ts)$/.test(name) && !/\.(test|spec)\.ts$/.test(name)) files.push(p);
			}
		};
		walk(root);
		expect(files.length).toBeGreaterThan(200);
		const saying = files.filter((f) => /generic icon/i.test(readFileSync(f, 'utf8')));
		expect(saying).toEqual([]);
	});
});
