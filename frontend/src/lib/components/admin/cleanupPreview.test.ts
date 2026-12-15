import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { join, resolve } from 'node:path';

// Task 199 (Task 195's review, W4): the clean-up preview (Backups' Clean up now panel, rulebook 32) has one look,
// kept in one place (app.css), never a copy with its own colours or text size (tenet 12). (Check database's Remove
// them, its other user, is gone: phase 3.12 b5c.)
const SRC = resolve(process.cwd(), 'src');
const read = (p: string) => readFileSync(join(SRC, p), 'utf8');
const style = (svelte: string) => /<style[^>]*>([\s\S]*?)<\/style>/.exec(svelte)?.[1] ?? '';
const rules = (css: string, sel: string) =>
	[...css.matchAll(new RegExp(`(^|\\n)\\s*${sel.replace(/[.]/g, '\\.')}(\\s[^{]*)?\\{([^}]*)\\}`, 'g'))].map((m) => m[3]);

describe('the clean-up preview panel', () => {
	it('is drawn by one shared rule in app.css', () => {
		const app = read('app.css');
		const shared = rules(app, '.cleanup-preview').join('\n');
		expect(shared).toMatch(/background:\s*var\(--bg-tertiary\)/);
		expect(shared).toMatch(/font-size:\s*var\(--font-small\)/);
		for (const f of ['lib/components/admin/BackupsPanel.svelte']) {
			const svelte = read(f);
			expect(svelte, `${f} uses the panel`).toContain('class="cleanup-preview"');
			const own = rules(style(svelte), '.cleanup-preview').join('\n');
			expect(own, `${f} draws the panel itself`).not.toMatch(/background|border|font-size|padding/);
		}
	});
});
