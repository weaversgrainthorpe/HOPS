// Task 152 (owner, 2026-11-24, NE10): ONE short line about the right to use a picture, said wherever a user
// adds a picture of their own, from ONE shared constant. This guard lists those places.
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';
import { PICTURE_RIGHTS_HINT } from '#lib/icons/iconManage.ts';
import { guardCoverage } from '../../test-support/guardCoverage';

const SRC = resolve(process.cwd(), 'src');
const files = (dir: string): string[] =>
	readdirSync(dir).flatMap((f) => {
		const p = join(dir, f);
		if (f === 'node_modules') return [];
		return statSync(p).isDirectory() ? files(p) : p.endsWith('.svelte') ? [p] : [];
	});
const all = files(SRC).map((f) => ({ rel: relative(SRC, f), text: readFileSync(f, 'utf8') }));

describe('the right-to-use line (Task 152)', () => {
	it('says the exact words', () => {
		expect(PICTURE_RIGHTS_HINT).toBe('Only add pictures you have the right to use. HOPS keeps its own copy.');
	});
	it('every place a user adds a picture (an UploadButton for icons or backgrounds) shows it from the shared constant, once, and nothing else spells it out', () => {
		const adders = [
			// THE one list of icons and of backgrounds (rework 3.4), the icon editor's own Upload, and Replace in the Edit
			// icon and Edit background dialog (owner, 2026-12-26).
			'lib/components/admin/PictureList.svelte',
			'lib/components/admin/IconEditModal.svelte',
			'lib/components/admin/EditPictureDialog.svelte'
		];
		for (const rel of adders) {
			const t = all.find((f) => f.rel === rel)!.text;
			expect(t.match(/\{PICTURE_RIGHTS_HINT\}/g), rel).toHaveLength(1);
			expect(t, rel).toMatch(/data-testid="picture-rights-hint"/);
		}
		// Every svelte file that offers an icon/background upload is in the list (the pages use the lists): named by
		// its words, or by the picture types it accepts (the one list's words follow its kind; the dialog is given them).
		const uploaders = all
			.filter((f) => /<UploadButton[^>]*what="(icons|backgrounds|an icon)"|<UploadButton\s+what="an icon"|<UploadButton\b[^>]*accept=\{[^}]*\b(ICON|BACKGROUND)_UPLOAD_TYPES\b|<UploadButton\b[^>]*accept=\{replace\.accept\}/.test(f.text))
			.map((f) => f.rel)
			.filter((r) => !r.startsWith('routes/settings/'));
		expect(uploaders.sort()).toEqual([...adders].sort());
		for (const f of all) expect(f.text, f.rel).not.toContain('right to use');
	});
	it('is a quiet hint: no alert role, no warning colour', () => {
		for (const rel of ['lib/components/admin/PictureList.svelte', 'lib/components/admin/IconEditModal.svelte', 'lib/components/admin/EditPictureDialog.svelte']) {
			const t = all.find((f) => f.rel === rel)!.text;
			const line = t.split('\n').find((l) => l.includes('{PICTURE_RIGHTS_HINT}'))!;
			expect(line).not.toMatch(/role=|warn|error/);
		}
	});
});

describe('coverage (GUARDS G2)', () => {
  it('says how many files it scanned, and fails over none', () => guardCoverage('picturesRightsWay', files(SRC), 100));
});
