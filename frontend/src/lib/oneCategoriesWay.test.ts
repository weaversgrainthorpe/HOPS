// Owner ruling (Task 74): the detector, icon and background categories look and work exactly the same.
// ONE "Your … categories" section (YourCategories: the list, rename, delete with the in-use question, the
// "Add a category" form, the hint and errors) on all three Settings pages; only the data differs. The
// pickers draw the same add form. No category has an icon to choose.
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
		expect(using(/<CategoryRenameForm\b/)).toEqual(['lib/components/admin/YourCategories.svelte']);
		expect(using(/class="cat-list"/)).toEqual(['lib/components/admin/YourCategories.svelte']);
		// The section, and the two pickers (a category added there is uploaded into at once).
		expect(using(/<CategoryAddForm\b/)).toEqual([
			'lib/components/admin/BackgroundSection.svelte',
			'lib/components/admin/IconPickerModal.svelte',
			'lib/components/admin/YourCategories.svelte'
		]);
	});

	it('categories have no icon to choose', () => {
		const form = all.find((f) => f.rel === 'lib/components/admin/CategoryAddForm.svelte')!.text;
		expect(form).not.toMatch(/TileIconField|withIcon/);
		const section = all.find((f) => f.rel === 'lib/components/admin/YourCategories.svelte')!.text;
		expect(section).not.toMatch(/pickIcon|changeIcon|Change icon/);
		expect(form).toMatch(/Add a category/);
	});
});
