import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

const read = (rel: string) => readFileSync(fileURLToPath(new URL(rel, import.meta.url)), 'utf8');
const styleOf = (src: string) => src.slice(src.indexOf('<style'));

// Review 3.6c list r10, R10-12 (tenet 12 / R26: shared, not copied): a card whose words are lines in groups (the Import
// dialog's result boxes, a Discovery scan's warnings) takes its list's look from one rule in app.css beside
// .line-group; neither keeps its own copy.
describe('a card of lines has one look', () => {
	const files = { import: './components/admin/ImportModal.svelte', discovery: '../routes/settings/discovery/[id]/+page.svelte' };
	it('is one rule in app.css', () => {
		const css = read('../app.css');
		expect(css).toMatch(/\.status-banner \.line-group > ul \{\s*padding-left: 1\.25rem;\s*overflow-wrap: anywhere;\s*\}/);
		expect(css).toMatch(/\.status-banner\.boxed\.lines \{\s*align-items: flex-start;\s*\}/);
		expect(css).toMatch(/\.status-banner\.boxed\.lines p \{\s*margin: 0\.25rem 0 0;\s*\}/);
	});
	it('is used by the Import dialog and Discovery, with no copy of their own', () => {
		const imp = read(files.import);
		expect(imp.match(/class="status-banner boxed(?: tone-success)? lines result"/g)?.length).toBe(3);
		expect(styleOf(imp)).not.toMatch(/\.result (p|ul)\b|align-items: flex-start/);
		const disc = read(files.discovery);
		expect(disc).toContain('class="status-banner boxed lines warnings"');
		expect(styleOf(disc)).not.toMatch(/\.warnings (ul|li)\b/);
	});
});
