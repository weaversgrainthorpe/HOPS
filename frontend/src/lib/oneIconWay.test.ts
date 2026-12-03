// One way to choose a picture (Task 68b, rulebook entries 45 and 50). Every icon is set through the one
// icon editor (IconEditModal, opened from THE icon field, TileIconField); the icon picker opens only
// inside it; Settings › Icons and the picker are one list with one search, and so are Settings ›
// Backgrounds and the background picker; a category is added with one form. These greps stop the
// second ways coming back.
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { guardCoverage } from '../../test-support/guardCoverage';

const SRC = resolve(process.cwd(), 'src');

function files(dir: string, ext: RegExp): string[] {
	const out: string[] = [];
	for (const name of readdirSync(dir)) {
		const p = join(dir, name);
		if (statSync(p).isDirectory()) out.push(...files(p, ext));
		else if (ext.test(name) && !name.endsWith('.test.ts')) out.push(p);
	}
	return out;
}

const all = files(SRC, /\.(svelte|ts)$/).map((f) => ({ rel: f.slice(SRC.length + 1), text: readFileSync(f, 'utf8') }));
const using = (re: RegExp) => all.filter((f) => re.test(f.text)).map((f) => f.rel).sort();
const read = (rel: string) => readFileSync(join(SRC, rel), 'utf8');

describe('one way to choose an icon', () => {
	it('the icon picker is opened only by the one icon editor', () => {
		expect(using(/<IconPickerModal\b/)).toEqual(['lib/components/admin/IconEditModal.svelte']);
	});

	it('the icon editor is opened only by THE icon field (no exceptions: a detector category’s icon too)', () => {
		expect(using(/<IconEditModal\b/)).toEqual(['lib/components/admin/TileIconField.svelte']);
	});

	it('no dialog draws its own icon row: the summary and No icon are TileIconField’s', () => {
		expect(using(/class="icon-summary"/)).toEqual(['lib/components/admin/TileIconField.svelte']);
		// THE No icon button: the icon field's, and the icon editor's own (beside its chosen picture,
		// consistency audit 3 CA3-11: never a bare ×).
		expect(using(/<NoIconButton\b/)).toEqual(['lib/components/admin/IconEditModal.svelte', 'lib/components/admin/TileIconField.svelte']);
	});

	it('every place that sets an icon draws THE icon field', () => {
		for (const rel of [
			'lib/components/admin/EntryEditModal.svelte',
			'routes/add/+page.svelte',
			'lib/components/editor/FolderEditModal.svelte',
			'lib/components/admin/TabEditModal.svelte',
			'lib/components/admin/DetectorEditModal.svelte',
			// Every category, of every kind, can have its own icon (optional; owner rulings AI3, Task 82 and
			// Task 87): set in Edit category (which opens straight after Add category, Task 85; the add form
			// itself is Name only).
			'lib/components/admin/CategoryEditDialog.svelte'
		]) {
			expect(read(rel), rel).toMatch(/<TileIconField\b/);
		}
	});

	it('no hard-coded list of icons to choose from (the old 12-icon category drop-down)', () => {
		expect(using(/<option[^>]*value=["'](mdi|simple-icons):/)).toEqual([]);
	});
});

describe('one list and one search for icons and for pictures', () => {
	// THE one list (rework 3.4, owner 2026-11-29 "there is only one set of results"): PictureList draws Settings ›
	// Icons, Settings › Backgrounds and both pickers, over the server's one list (getPictureList).
	const LIST_TAG = /<PictureList\s[^>]*?\bkind="(icon|background)"/;
	const listKind = (rel: string) => read(rel).match(LIST_TAG)?.[1];

	it('Settings › Icons and the icon picker draw the one icon list, which uses the one icon search', () => {
		expect(listKind('routes/settings/icons/+page.svelte')).toBe('icon');
		expect(read('lib/components/admin/IconPickerModal.svelte')).toMatch(/<PictureList\s[^>]*?\bkind="icon"[^>]*?\bmode="choose"/);
		expect(using(/<PictureList\s[^>]*?\bkind="icon"/)).toEqual(['lib/components/admin/IconPickerModal.svelte', 'routes/settings/icons/+page.svelte']);
		// Every list drawn names its kind as written (never a kind worked out somewhere else); a tag, not the type.
		expect(using(/<PictureList\s+[a-z{]/)).toEqual([
			'lib/components/admin/BackgroundSection.svelte',
			'lib/components/admin/IconPickerModal.svelte',
			'routes/settings/backgrounds/+page.svelte',
			'routes/settings/icons/+page.svelte'
		]);
		expect(read('lib/components/admin/PictureList.svelte')).toMatch(/\bgetPictureList\(kind, \{ q: query/);
		// The icon editor's name box offers the first results of the same search (Task 68b fix round 1, UI1).
		expect(read('lib/components/admin/IconEditModal.svelte')).toMatch(/\bgetPictureList\('icon', \{ q,/);
		expect(using(/\bgetPictureList\(/)).toEqual(['lib/components/admin/IconEditModal.svelte', 'lib/components/admin/PictureList.svelte', 'lib/utils/api.ts']);
		// No second ranking of icons (the old type-ahead's rankIconSuggestions) anywhere.
		expect(using(/rankIconSuggestions|bundledSuggestions|dashboardSuggestions/)).toEqual([]);
		// Nothing else searches the icon library its own way (the old browser-side searches are gone for good).
		expect(using(/\b(searchIcons|topIcons|searchPackaged|filterIcons)\(/)).toEqual([]);
	});

	it('Settings › Backgrounds and the background picker draw the one picture list, which uses the one picture search', () => {
		expect(listKind('routes/settings/backgrounds/+page.svelte')).toBe('background');
		expect(read('lib/components/admin/BackgroundSection.svelte')).toMatch(/<PictureList\s[^>]*?\bkind="background"[^>]*?\bmode="choose"/);
		expect(using(/<PictureList\s[^>]*?\bkind="background"/)).toEqual(['lib/components/admin/BackgroundSection.svelte', 'routes/settings/backgrounds/+page.svelte']);
		// Nothing searches the backgrounds its own way.
		expect(using(/\b(searchBackgrounds|matchesBackground)\(/)).toEqual([]);
	});

	it('the background picker has no hover preview of its own (PreviewThumb, from the shared list)', () => {
		const section = read('lib/components/admin/BackgroundSection.svelte');
		expect(section).not.toMatch(/hover-preview|onmouseenter/);
	});
});

describe('one way to add a category', () => {
	it('only YourCategories draws the one add form (the pickers have none, Task 90)', () => {
		expect(using(/<CategoryAddForm\b/)).toEqual(['lib/components/admin/YourCategories.svelte']);
	});

	it('an icon or background category is made in one place each', () => {
		// One place for both kinds: Manage categories over the category tables (decision 15).
		expect(using(/\baddPictureCategory\(/)).toEqual(['lib/components/admin/PictureCategoryManager.svelte', 'lib/utils/api.ts']);
		expect(using(/\bcreate(Icon|Background)Category\(/)).toEqual([]);
	});

	it('pickers never rename or delete a category (Settings only, through the manage link)', () => {
		for (const rel of ['lib/components/admin/IconPickerModal.svelte', 'lib/components/admin/BackgroundSection.svelte', 'lib/components/admin/PictureList.svelte']) {
			expect(read(rel), rel).not.toMatch(/<CategoryEditDialog\b|removeCategory\(|deleteBackgroundCategory|deleteIconCategory|editPictureCategory|deletePictureCategory|<PictureCategoryManager\b|<CategoryManagerDialog\b/);
		}
		// The shared list only passes Settings › Icons' and › Backgrounds' categories on to Manage categories (the page's).
		expect(read('lib/components/admin/PictureList.svelte')).not.toMatch(/<CategoryEditDialog\b|<CategoryDeleteDialog\b/);
	});
});

describe('coverage (GUARDS G2)', () => {
  it('says how many files it scanned, and fails over none', () => guardCoverage('oneIconWay', files(SRC, /\.(svelte|ts)$/), 300));
});
