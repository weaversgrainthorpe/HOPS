import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

// Owner, 2026-12-30 (Task 8.78; tenet 12, R6 one name per idea): the tile that runs a script through the HOPS helper is a
// "Remote script" tile everywhere. It uses no SSH, and SSH is the name of the tile that opens your SSH app.
// The old name, also over a line's end (in a comment too) or with markup or a hyphen in it.
const oldName = /\bssh(?:[\s*/-]|<[^>]*>)+scripts?\b/i;

describe('the tile that runs a script has one name', () => {
	it('no page or component says its old name', () => {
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
		console.log(`remoteScriptName: read ${files.length} files under src/`);
		expect(files.filter((f) => oldName.test(readFileSync(f, 'utf8')))).toEqual([]);
	});

	it('finds the old name however it is written, and leaves the SSH tile alone', () => {
		for (const s of ['An SSH script tile', 'SSH scripts', 'an SSH\n  // script tile', '<b>SSH</b> script', '#ssh-script-tiles']) {
			expect(oldName.test(s), s).toBe(true);
		}
		for (const s of ['a remote script tile', 'SSH, remote script and note tiles', 'HOPS holds no SSH keys', 'sshScriptProblems']) {
			expect(oldName.test(s), s).toBe(false);
		}
	});
});
