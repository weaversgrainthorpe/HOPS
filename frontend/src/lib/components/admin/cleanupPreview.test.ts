import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { join, resolve } from 'node:path';

// Task 199 (Task 195's review, W4): Check database's Remove them preview is Backups' Clean up now panel
// (rulebook 32), so it has one look, kept in one place (app.css), never a copy with its own colours or
// text size (tenet 12).
const SRC = resolve(process.cwd(), 'src');
const read = (p: string) => readFileSync(join(SRC, p), 'utf8');
const style = (svelte: string) => /<style[^>]*>([\s\S]*?)<\/style>/.exec(svelte)?.[1] ?? '';
const rules = (css: string, sel: string) =>
	[...css.matchAll(new RegExp(`(^|\\n)\\s*${sel.replace(/[.]/g, '\\.')}(\\s[^{]*)?\\{([^}]*)\\}`, 'g'))].map((m) => m[3]);

describe('the clean-up preview panel', () => {
	it('is drawn by one shared rule in app.css, used by Backups and Check database alike', () => {
		const app = read('app.css');
		const shared = rules(app, '.cleanup-preview').join('\n');
		expect(shared).toMatch(/background:\s*var\(--bg-tertiary\)/);
		expect(shared).toMatch(/font-size:\s*var\(--font-small\)/);
		for (const f of ['lib/components/admin/BackupsPanel.svelte', 'lib/components/admin/DatabaseCheck.svelte']) {
			const svelte = read(f);
			expect(svelte, `${f} uses the panel`).toContain('class="cleanup-preview"');
			const own = rules(style(svelte), '.cleanup-preview').join('\n');
			expect(own, `${f} draws the panel itself`).not.toMatch(/background|border|font-size|padding/);
		}
	});
});
