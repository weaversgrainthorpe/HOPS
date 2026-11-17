// The offline icon bundle must keep icons that stored content uses even when no
// frontend source file mentions them (a regeneration dropped
// mdi:home because the only reference had been a code comment).
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { execFileSync } from 'node:child_process';
import { resolve } from 'node:path';

const bundle = readFileSync(resolve(process.cwd(), 'src/lib/icons/offline-bundle.ts'), 'utf8');
const keep = readFileSync(resolve(process.cwd(), 'scripts/icon-keep.txt'), 'utf8');

function inBundle(name: string): boolean {
	return bundle.includes(`"${name}":{"width"`) || bundle.includes(`"${name}":{"body"`);
}

describe('offline icon bundle', () => {
	it.each(['home', 'chevron-up', 'eye-outline', 'page-layout-header'])(
		'contains mdi:%s',
		(name) => {
			expect(inBundle(name)).toBe(true);
		}
	);

	it('contains every keep-list icon', () => {
		const names = keep
			.split('\n')
			.map((l) => l.replace(/#.*/, '').trim())
			.filter(Boolean);
		expect(names.length).toBeGreaterThan(0);
		for (const ref of names) {
			const [, name] = ref.split(':');
			expect(inBundle(name), ref).toBe(true);
		}
	});
});

// The committed bundle must hold every icon the source uses. Before this, only CI ran
// `npm run icons:check`, and CI runs on push, so a new icon (mdi:information in LoginDialog)
// reached the dev deploy before anything caught it. This runs the generator's own --check (the
// same comparison the deploy and CI use), so `npx vitest run` fails the moment the bundle is stale.
describe('offline icon bundle is up to date', () => {
	it('npm run icons:check passes (run npm run icons:bundle and commit it if not)', () => {
		let out = '';
		try {
			out = execFileSync(process.execPath, ['scripts/generate-icon-bundle.mjs', '--check'], {
				cwd: process.cwd(),
				encoding: 'utf8',
				stdio: ['ignore', 'pipe', 'pipe']
			});
		} catch (e) {
			const err = e as { stdout?: string; stderr?: string };
			throw new Error(`The offline icon bundle is out of date: ${err.stderr || err.stdout || String(e)}`);
		}
		expect(out).toContain('offline icon bundle up to date');
	}, 30_000);
});
