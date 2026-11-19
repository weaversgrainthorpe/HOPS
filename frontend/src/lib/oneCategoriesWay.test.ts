// Owner ruling (Task 74): the detector, icon and background categories look and work exactly the same.
// ONE "Your … categories" section (YourCategories: the list, rename, delete with the in-use question, the
// "Add a category" form, the hint and errors) on all three Settings pages; only the data differs. The
// pickers draw the same add form. Owner ruling AI3 (2026-11-19): detector categories have icons again,
// shown in the list, asked for in the add form and changed in the one Edit category dialog (Edit…, on
// all three pages; icon and background categories have the same dialog without the Icon field).
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';

const SRC = resolve(process.cwd(), 'src');
const files = (dir: string): string[] =>
	readdirSync(dir).flatMap((f) => {
		const p = join(dir, f);
		if (f === 'node_modules') return [];
		return statSync(p).isDirectory() ? files(p) : p.endsWith('.svelte') ? [p] : [];
	});
const all = files(SRC).map((f) => ({ rel: relative(SRC, f), text: readFileSync(f, 'utf8') }));
const using = (re: RegExp) => all.filter((f) => re.test(f.text)).map((f) => f.rel).sort();

describe('one way to manage categories', () => {
	it('each of the three pages draws the one YourCategories section, naming its kind', () => {
		expect(using(/<YourCategories\b/)).toEqual([
			'lib/components/admin/DiscoveryCategoriesSection.svelte',
			'routes/settings/backgrounds/+page.svelte',
			'routes/settings/icons/+page.svelte'
		]);
		for (const [rel, kind] of [
			['lib/components/admin/DiscoveryCategoriesSection.svelte', 'detector'],
			['routes/settings/backgrounds/+page.svelte', 'background'],
			['routes/settings/icons/+page.svelte', 'icon']
		]) expect(all.find((f) => f.rel === rel)!.text, rel).toMatch(new RegExp(`<YourCategories[^>]*?kind="${kind}"`, 's'));
		expect(using(/<DiscoveryCategoriesSection\b/)).toEqual(['routes/settings/discovery/detectors/+page.svelte']);
	});

	it('no page builds its own list, rename or add form', () => {
		expect(using(/<CategoryEditDialog\b/)).toEqual(['lib/components/admin/YourCategories.svelte']);
		expect(using(/class="cat-list"/)).toEqual(['lib/components/admin/YourCategories.svelte']);
		// The section, and the two pickers (a category added there is uploaded into at once).
		expect(using(/<CategoryAddForm\b/)).toEqual([
			'lib/components/admin/BackgroundSection.svelte',
			'lib/components/admin/IconPickerModal.svelte',
			'lib/components/admin/YourCategories.svelte'
		]);
	});

	it('detector categories have an icon, through THE icon field, and nowhere a separate icon section', () => {
		const form = all.find((f) => f.rel === 'lib/components/admin/CategoryAddForm.svelte')!.text;
		const dialog = all.find((f) => f.rel === 'lib/components/admin/CategoryEditDialog.svelte')!.text;
		const section = all.find((f) => f.rel === 'lib/components/admin/YourCategories.svelte')!.text;
		const disc = all.find((f) => f.rel === 'lib/components/admin/DiscoveryCategoriesSection.svelte')!.text;
		expect(form).toMatch(/Add a category/);
		// The Icon field is shown only for categories with an icon, and it is THE icon field.
		for (const t of [form, dialog]) {
			// Exactly one icon field, and it sits inside {#if withIcon}…{/if}: never always on.
			expect(t.match(/<TileIconField\b/g) ?? []).toHaveLength(1);
			const block = t.match(/\{#if withIcon\}([\s\S]*?)\{\/if\}/);
			expect(block, 'an {#if withIcon} block').toBeTruthy();
			expect(block![1]).toMatch(/<TileIconField\b/);
		}
		expect(disc.match(/<YourCategories\b[\s\S]*?\/>/)![0]).toMatch(/^\s*withIcon$/m);
		for (const rel of ['routes/settings/icons/+page.svelte', 'routes/settings/backgrounds/+page.svelte']) {
			expect(all.find((f) => f.rel === rel)!.text, rel).not.toMatch(/withIcon|<TileIconField\b/);
		}
		// No second way to change a category's icon (the old Change icon… button and icon section).
		for (const t of [section, disc]) expect(t).not.toMatch(/pickIcon|changeIcon|Change icon|<IconEditModal\b/);
	});

	it('one row action word on all three pages: Edit… (never Rename…)', () => {
		const section = all.find((f) => f.rel === 'lib/components/admin/YourCategories.svelte')!.text;
		expect(section).toMatch(/<ActionButton action="edit"/);
		expect(section).not.toMatch(/action="rename"/);
		const dialog = all.find((f) => f.rel === 'lib/components/admin/CategoryEditDialog.svelte')!.text;
		// The standard dialog: Modal, Cancel then Save in the footer.
		expect(dialog).toMatch(/<Modal\b/);
		expect(dialog).toMatch(/action="cancel"[\s\S]*action="save"/);
	});
});
