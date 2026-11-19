// Owner ruling (Task 74): the detector, icon and background categories look and work exactly the same.
// ONE "Your … categories" section (YourCategories: the list, rename, delete with the in-use question, the
// "Add a category" form, the hint and errors) on all three Settings pages; only the data differs. The
// pickers draw the same add form. Owner rulings AI3 and Task 82 (2026-11-19): EVERY category has an icon,
// of every kind (icon, background and detector categories alike): shown in the list and changed in the one
// Edit category dialog (Edit…, on all three pages), through THE icon field. Task 85 (owner, 2026-11-19):
// the add form is one row, Name then Add category, with no Icon field; a new category gets the kind's
// folder, and on a Settings page the Edit category dialog opens straight after to choose its icon. In a
// picker it does not (no icon editor inside a picker that is itself inside an icon editor): one line says
// where to change it.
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

	it('every category has an icon, through THE icon field, and nowhere a separate icon section', () => {
		const form = all.find((f) => f.rel === 'lib/components/admin/CategoryAddForm.svelte')!.text;
		const dialog = all.find((f) => f.rel === 'lib/components/admin/CategoryEditDialog.svelte')!.text;
		const section = all.find((f) => f.rel === 'lib/components/admin/YourCategories.svelte')!.text;
		const disc = all.find((f) => f.rel === 'lib/components/admin/DiscoveryCategoriesSection.svelte')!.text;
		expect(form).toMatch(/Add a category/);
		// No switch that turns the icon off for some kinds: every category has one.
		for (const f of all) expect(f.text, f.rel).not.toMatch(/\bwithIcon\b/);
		// The Edit dialog has exactly one icon field, THE icon field, titled with what it is for, always shown.
		expect(dialog.match(/<TileIconField\b/g) ?? []).toHaveLength(1);
		expect(dialog).toMatch(/editorTitle=\{categoryIconTitle\(kind/);
		expect(dialog).not.toMatch(/\{#if [^}]*\}\s*<div class="field">\s*<span class="label-text">Icon/);
		// The add form (Task 85): one row, Name then Add category, no icon field; the kind's folder is sent.
		expect(form).not.toMatch(/<TileIconField\b|label-text">Icon/);
		expect(form).toMatch(/<div class="row" data-category-add-row>\s*<div class="field grow">[\s\S]*?<input[\s\S]*?<\/div>\s*<ActionButton action="add"[^>]*label="Add category"[^>]*\/>\s*<\/div>/);
		expect(form).toMatch(/create\(name, CATEGORY_DEFAULT_ICON\[kind\]\)/);
		expect(form).toMatch(/\{#if inPicker\}<p class="hint[^"]*"[^>]*>\{pickerCategoryNote\(kind\)\}<\/p>\{\/if\}/);
		// On a Settings page the Edit dialog opens on the new category; a missing one is said (never silent).
		expect(section).toMatch(/<CategoryAddForm\b[^\n]*onadded=\{\(c\) => void added\(c\)\}/);
		expect(section).toMatch(/if \(made\) editing = made;\s*else addedMissing = /);
		expect(section).toMatch(/\{#if addedMissing\}<p class="field-error" role="alert"/);
		// Rows draw each category's own icon, never a forced folder.
		expect(section).toMatch(/catIcon\(c\.icon \|\| fallback\)/);
		// The pickers draw the form with the line and never the Edit dialog; the Settings pages draw it through YourCategories.
		for (const [rel, kind] of [
			['lib/components/admin/IconPickerModal.svelte', 'icon'],
			['lib/components/admin/BackgroundSection.svelte', 'background']
		]) {
			const tag = all.find((f) => f.rel === rel)!.text.match(/<CategoryAddForm\b[\s\S]*?\/>/)![0];
			expect(tag, rel).toMatch(new RegExp(`kind="${kind}"`));
			expect(tag, rel).toMatch(/^\s*inPicker$/m);
		}
		expect(section.match(/<CategoryAddForm\b[\s\S]*?\/>/)![0]).not.toMatch(/inPicker/);
		// No page builds its own icon field for categories.
		for (const rel of ['routes/settings/icons/+page.svelte', 'routes/settings/backgrounds/+page.svelte']) {
			expect(all.find((f) => f.rel === rel)!.text, rel).not.toMatch(/<TileIconField\b/);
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
