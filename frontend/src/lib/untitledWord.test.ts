import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

// Review 3.6c list r13, R13-5 (tenet 12, one word for one idea; R29 2): a thing with no name is "Untitled" on every
// screen, as in the server's import and upgrade lines; no page or component says "no name" in brackets.
describe('a nameless thing has one word', () => {
	it('no .ts or .svelte under src/lib or src/routes says "no name" in brackets', () => {
		const up = '..'; // a variable: a literal here becomes a bundled asset's URL
		const root = fileURLToPath(new URL(up, import.meta.url)); // src/
		const files: string[] = [];
		const walk = (dir: string) => {
			for (const name of readdirSync(dir)) {
				const p = join(dir, name);
				if (statSync(p).isDirectory()) walk(p);
				else if (/\.(svelte|ts)$/.test(name)) files.push(p);
			}
		};
		walk(join(root, 'lib'));
		walk(join(root, 'routes'));
		expect(files.length).toBeGreaterThan(200);
		console.log(`untitledWord: read ${files.length} files under src/lib and src/routes`);
		const word = '(no ' + 'name)'; // built, so this file doesn't say it
		const saying = files.filter((f) => readFileSync(f, 'utf8').includes(word));
		expect(saying).toEqual([]);
	});
});
