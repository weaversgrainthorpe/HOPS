// Owner ruling (Task 74): the detector, icon and background categories look and work exactly the same.
// ONE Manage categories dialog (Task 96: CategoryManagerDialog, opened by the one Manage categories button
// at the top of each page) holding ONE list (YourCategories: the list, Edit…, delete with the in-use
// question, the "Add a category" form, the built-in categories and errors) on all three Settings pages;
// only the data differs. The
// pickers draw the same add form. Owner rulings AI3, Task 82 and Task 87 (2026-11-19): EVERY category, of
// every kind (icon, background and detector categories alike), can have its own icon (optional): shown in
// the list and changed in the one Edit category dialog (Edit…, on all three pages), through THE icon
// field, with No icon as everywhere else. Task 85 (owner, 2026-11-19): the add form is one row, Name then
// Add category, with no Icon field; a new category starts with no icon (Task 87), and on a Settings page
// the Edit category dialog opens straight after so one can be chosen. In a picker it does not (no icon
// editor inside a picker that is itself inside an icon editor): one line says where to add one later.
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';
import { guardCoverage } from '../../test-support/guardCoverage';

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
	it('each of the three pages opens the one Manage categories dialog, naming its kind (Task 96)', () => {
		// The dialog is the only place the list is drawn: no page has a "Your … categories" section.
		expect(using(/<YourCategories\b/)).toEqual(['lib/components/admin/CategoryManagerDialog.svelte']);
		// Icons and backgrounds open it through the one manager over the category tables (PictureCategoryManager,
		// rework 3.4), which hands its kind on as given; detectors through Discovery's.
		expect(using(/<CategoryManagerDialog\b/)).toEqual([
			'lib/components/admin/DiscoveryCategoryManager.svelte',
			'lib/components/admin/PictureCategoryManager.svelte'
		]);
		expect(all.find((f) => f.rel === 'lib/components/admin/DiscoveryCategoryManager.svelte')!.text).toMatch(/<CategoryManagerDialog[^>]*?kind="detector"/s);
		expect(all.find((f) => f.rel === 'lib/components/admin/PictureCategoryManager.svelte')!.text).toMatch(/<CategoryManagerDialog\s+\{kind\}/);
		expect(all.find((f) => f.rel === 'lib/components/admin/PictureCategoryManager.svelte')!.text).toMatch(/\bkind: PictureKind;/);
		for (const [rel, kind] of [
			['routes/settings/backgrounds/+page.svelte', 'background'],
			['routes/settings/icons/+page.svelte', 'icon']
		]) expect(all.find((f) => f.rel === rel)!.text, rel).toMatch(new RegExp(`<PictureCategoryManager[^>]*?kind="${kind}"`, 's'));
		expect(using(/<PictureCategoryManager\b/)).toEqual(['routes/settings/backgrounds/+page.svelte', 'routes/settings/icons/+page.svelte']);
		expect(using(/<DiscoveryCategoryManager\b/)).toEqual(['routes/settings/discovery/detectors/+page.svelte']);
		for (const f of all) expect(f.text, f.rel).not.toMatch(/id="your-categories"|#your-categories/);
		// One button, the same on all three pages, in the page's title row (owner ruling, CA3-08): after
		// Upload and From address on Settings › Icons and Settings › Backgrounds, beside Add detector.
		expect(using(/<ManageCategoriesButton\b/)).toEqual([
			'routes/settings/backgrounds/+page.svelte',
			'routes/settings/discovery/detectors/+page.svelte',
			'routes/settings/icons/+page.svelte'
		]);
		for (const rel of ['routes/settings/icons/+page.svelte', 'routes/settings/backgrounds/+page.svelte']) {
			expect(all.find((f) => f.rel === rel)!.text, rel).toMatch(/<div class="section-actions"[^>]*>\s*<UploadButton [^\n]*\/>\s*<Button [^\n]*>From address<\/Button>\s*<ManageCategoriesButton [^\n]*\/>/);
		}
		expect(all.find((f) => f.rel === 'routes/settings/discovery/detectors/+page.svelte')!.text).toMatch(
			/<div class="section-actions">[\s\S]*?<ManageCategoriesButton [^\n]*\/>\s*<ActionButton action="add" label="Add detector"/
		);
	});

	it('no page builds its own list, rename or add form', () => {
		expect(using(/<CategoryEditDialog\b/)).toEqual(['lib/components/admin/YourCategories.svelte']);
		expect(using(/<Modal id="category-manager"/)).toEqual(['lib/components/admin/CategoryManagerDialog.svelte']);
		expect(using(/class="cat-list"/)).toEqual(['lib/components/admin/YourCategories.svelte']);
		// Only the section: the pickers have no add form (owner ruling Task 90: a picker's upload always goes into Uploads).
		expect(using(/<CategoryAddForm\b/)).toEqual(['lib/components/admin/YourCategories.svelte']);
	});

	it('every category can have its own icon (optional), through THE icon field, and nowhere a separate icon section', () => {
		const form = all.find((f) => f.rel === 'lib/components/admin/CategoryAddForm.svelte')!.text;
		const dialog = all.find((f) => f.rel === 'lib/components/admin/CategoryEditDialog.svelte')!.text;
		const section = all.find((f) => f.rel === 'lib/components/admin/YourCategories.svelte')!.text;
		const disc = all.find((f) => f.rel === 'lib/components/admin/DiscoveryCategoryManager.svelte')!.text;
		expect(form).toMatch(/Add a category/);
		// No switch that turns the icon off for some kinds: every category can have one.
		for (const f of all) expect(f.text, f.rel).not.toMatch(/\bwithIcon\b/);
		// No icon is a choice, as everywhere else (Task 87): nothing turns it off, and no category default.
		for (const rel of ['lib/components/admin/TileIconField.svelte', 'lib/components/admin/IconEditModal.svelte']) {
			expect(all.find((f) => f.rel === rel)!.text, rel).not.toMatch(/\ballowNone\b/);
		}
		for (const f of all) expect(f.text, f.rel).not.toMatch(/CATEGORY_DEFAULT_ICON|icon-required-note/);
		// The Edit dialog has exactly one icon field, THE icon field, titled with what it is for, always shown.
		expect(dialog.match(/<TileIconField\b/g) ?? []).toHaveLength(1);
		expect(dialog).toMatch(/editorTitle=\{categoryIconTitle\(kind/);
		expect(dialog).not.toMatch(/\{#if [^}]*\}\s*<div class="field">\s*<span class="label-text">Icon/);
		// The add form (Task 85): one row, Name then Add category, no icon field; a new category has no icon (Task 87).
		expect(form).not.toMatch(/<TileIconField\b|label-text">Icon/);
		expect(form).toMatch(/<div class="row" data-category-add-row>\s*<div class="field grow">[\s\S]*?<input[\s\S]*?<\/div>\s*<ActionButton action="add"[^>]*label="Add category"[^>]*\/>\s*<\/div>/);
		expect(form).toMatch(/create\(name\)/);
		// No picker mode left in the form (Task 90).
		expect(form).not.toMatch(/\binPicker\b|pickerCategoryNote/);
		// On a Settings page the Edit dialog opens on the new category; a missing one is said (never silent).
		expect(section).toMatch(/<CategoryAddForm\b[^\n]*onadded=\{\(c\) => void added\(c\)\}/);
		expect(section).toMatch(/if \(made\) editing = made;\s*else addedMissing = /);
		expect(section).toMatch(/\{#if addedMissing\}<p class="field-error" role="alert"/);
		// Rows draw each category's own icon, never a forced folder; with none, an empty space as wide as one.
		// One shape of a category's icon, for every kind: the category tables' entry (rework 3.7, Discovery too).
		expect(section.match(/\{@render catIcon\(c\)\}/g) ?? []).toHaveLength(2);
		expect(section).toMatch(/\{#snippet catIcon\(c: Category\)\}[\s\S]*?c\.entry/);
		expect(section).not.toMatch(/splitOneIcon|\$lib\/icons\/oneIcon/);
		expect(section).toMatch(/<span class="cat-icon" aria-hidden="true" data-category-icon="" data-no-icon><\/span>/);
		// A picture that won't load is still flagged, with the plain unavailable mark (never a folder).
		expect(section).toMatch(/data-picture-unavailable>\s*<Icon icon="mdi:image-off-outline"/);
		// No category choice for an upload anywhere (Tasks 90 and 95): the one list, for both kinds, in both modes,
		// uploads and adds From address into Uploads (the server's door: the browser sends no category), and shows
		// the one shared line (uploadsHint) outside any `choosing` branch.
		{
			const rel = 'lib/components/admin/PictureList.svelte';
			const text = all.find((f) => f.rel === rel)!.text;
			expect(text, rel).not.toMatch(/Upload\s+into|upload-into|uploadInto|uploadCategory|belowUpload/);
			expect(text, rel).toMatch(/\buploadPicture\(kind, file, \{ tileName: ownerName \}\)/);
			expect(text, rel).toContain('data-testid="upload-hint">{uploadsHint(words.list)}</p>');
			expect(text, rel).not.toMatch(/\{#if choosing\}\s*<!--[^>]*-->\s*<p[^>]*data-testid="upload-hint"/);
			expect(text, rel).toMatch(/<IconFromAddress (?![^\n]*category=)/);
		}
		// The client has no way to name a category for an upload or an add From address.
		const api = readFileSync(join(SRC, 'lib/utils/api.ts'), 'utf8');
		expect(api).toMatch(/export async function uploadPicture\(kind: PictureKind, file: File, opts: \{ name\?: string; tileName\?: string \} = \{\}\)/);
		expect(api).toMatch(/export async function addPictureFromAddress\(kind: PictureKind, dataUrl: string, name: string\)/);
		expect(api).toMatch(/JSON\.stringify\(\{ dataUrl, name \}\)/);
		const fromAddress = all.find((f) => f.rel === 'lib/components/admin/IconFromAddress.svelte')!.text;
		expect(fromAddress).not.toMatch(/category\?: string|\bcategory \?\?/);
		expect(fromAddress).toMatch(/addPictureFromAddress\(kind, preview\.dataUrl, name\.trim\(\)\)/);
		for (const rel of ['lib/components/admin/IconPickerModal.svelte', 'lib/components/admin/BackgroundSection.svelte', 'lib/components/admin/PictureList.svelte']) {
			expect(all.find((f) => f.rel === rel)!.text, rel).not.toMatch(/CategoryAddForm|uploadCategory|belowUpload/);
		}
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

describe('coverage (GUARDS G2)', () => {
  it('says how many files it scanned, and fails over none', () => guardCoverage('oneCategoriesWay', files(SRC), 100));
});
