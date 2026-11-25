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
	it('Settings › Icons and the icon picker draw the one icon list, which uses the one icon search', () => {
		expect(read('routes/settings/icons/+page.svelte')).toMatch(/<IconList\b/);
		expect(read('lib/components/admin/IconPickerModal.svelte')).toMatch(/<IconList\b[^>]*\bmode="choose"/);
		expect(using(/<IconList\b/)).toEqual(['lib/components/admin/IconPickerModal.svelte', 'routes/settings/icons/+page.svelte']);
		expect(read('lib/components/admin/IconList.svelte')).toMatch(/\bsearchIcons\(/);
		// The icon editor's name box offers the first results of the same search (Task 68b fix round 1, UI1).
		expect(read('lib/components/admin/IconEditModal.svelte')).toMatch(/\btopIcons\(/);
		expect(using(/\b(searchIcons|topIcons)\(/)).toEqual(['lib/components/admin/IconEditModal.svelte', 'lib/components/admin/IconList.svelte', 'lib/icons/iconSearch.ts']);
		// No second ranking of icons (the old type-ahead's rankIconSuggestions) anywhere.
		expect(using(/rankIconSuggestions|bundledSuggestions|dashboardSuggestions/)).toEqual([]);
		// Nothing else searches the icon library its own way.
		expect(using(/\bsearchPackaged\(|\bfilterIcons\(/)).toEqual(['lib/icons/iconManage.ts', 'lib/icons/iconSearch.ts', 'lib/icons/packagedIcons.ts']);
	});

	it('Settings › Backgrounds and the background picker draw the one picture list, which uses the one picture search', () => {
		expect(read('routes/settings/backgrounds/+page.svelte')).toMatch(/<BackgroundList\b/);
		expect(read('lib/components/admin/BackgroundSection.svelte')).toMatch(/<BackgroundList\b[\s\S]*?mode="choose"/);
		expect(using(/<BackgroundList\b/)).toEqual(['lib/components/admin/BackgroundSection.svelte', 'routes/settings/backgrounds/+page.svelte']);
		expect(read('lib/components/admin/BackgroundList.svelte')).toMatch(/\bsearchBackgrounds\(/);
		expect(using(/\bmatchesBackground\(/)).toEqual(['lib/backgrounds/backgroundManage.ts']);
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
		expect(using(/\bcreateIconCategory\(/)).toEqual(['lib/icons/iconLibrary.ts', 'lib/utils/api.ts']);
		expect(using(/\bcreateBackgroundCategory\(/)).toEqual(['lib/backgrounds/backgroundCategories.ts', 'lib/utils/api.ts']);
	});

	it('pickers never rename or delete a category (Settings only, through the manage link)', () => {
		for (const rel of ['lib/components/admin/IconPickerModal.svelte', 'lib/components/admin/BackgroundSection.svelte', 'lib/components/admin/BackgroundList.svelte']) {
			expect(read(rel), rel).not.toMatch(/<CategoryEditDialog\b|removeCategory\(|deleteBackgroundCategory|deleteIconCategory/);
		}
		// The shared icon list only passes Settings › Icons' Delete category on to the shared dialogs.
		expect(read('lib/components/admin/IconList.svelte')).not.toMatch(/<CategoryEditDialog\b/);
	});
});

describe('coverage (GUARDS G2)', () => {
  it('says how many files it scanned, and fails over none', () => guardCoverage('oneIconWay', files(SRC, /\.(svelte|ts)$/), 300));
});
