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

	// Review 3.6c list r14, R14-6 (tenet 12, shared, not copied): the word is decided in one place, named() in
	// utils/untitled.ts, so a name of spaces is "Untitled" everywhere; no other file's code writes it.
	it('only utils/untitled.ts writes the word in code', () => {
		const up = '..';
		const root = fileURLToPath(new URL(up, import.meta.url));
		const files: string[] = [];
		const walk = (dir: string) => {
			for (const name of readdirSync(dir)) {
				const p = join(dir, name);
				if (statSync(p).isDirectory()) walk(p);
				else if (/\.(svelte|ts)$/.test(name) && !/\.(test|spec)\.ts$/.test(name)) files.push(p);
			}
		};
		walk(join(root, 'lib'));
		walk(join(root, 'routes'));
		expect(files.length).toBeGreaterThan(200);
		console.log(`untitledWord: read ${files.length} files (tests aside) for the word in code`);
		const word = 'Untitled'; // a variable, so this file's own text is no match
		const quoted = new RegExp(`['"\`]${word}['"\`]`);
		// Review 3.6c list r15, R15-5: nor a quoted phrase starting with the word ("Untitled folder"), nor a bracketed
		// "unnamed" stand-in: every nameless thing is the one word, its kind (when the sentence needs one) outside the quotes.
		const phrase = new RegExp(`['"\`]${word} `);
		// Review 3.6c list r16, R16-2: any string with the word or "unnamed" in it, in any case ("an untitled folder",
		// "Unnamed folder"), so no local stand-in is missed; an import of utils/untitled is not one.
		const unnamed = new RegExp(`['"\`][^'"\`]*\\b(${word}|un` + `named)\\b`, 'i');
		const saying: string[] = [];
		for (const f of files) {
			if (f.endsWith(join('utils', 'untitled.ts'))) continue;
			readFileSync(f, 'utf8').split('\n').forEach((line, i) => {
				const code = line.trim();
				if (code.startsWith('//') || code.startsWith('*') || code.startsWith('/*')) return;
				const bare = code.split(' // ')[0];
				if (/^import\b.*\bfrom ['"][^'"]*\/untitled(\.ts)?['"];?$/.test(bare)) return;
				const text = bare.replace(/\$\{UNTITLED\}/g, ''); // the shared constant in a template is the one source
				if (quoted.test(bare) || phrase.test(bare) || unnamed.test(text)) saying.push(`${f}:${i + 1}: ${code}`);
			});
		}
		expect(saying).toEqual([]);
	});
});
