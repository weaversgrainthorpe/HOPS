// The build's own check for older iPads, iPhones and kiosk browsers (Task 8.77): it must refuse what Vite 8 writes by
// default. `npm run build` runs it over the real CSS.
import { describe, it, expect } from 'vitest';
import { mkdtempSync, mkdirSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { gzipSync } from 'node:zlib';
import { spawnSync } from 'node:child_process';
import { oldBrowserFaults, builtCss } from '../../scripts/check-old-browsers.mjs';

const GOOD = '@media (max-width:480px){.a{color:red}}@media (min-width:720px) and (max-width:1024px){.b{color:red}}.c{min-height:100vh;min-height:100dvh}';
const faults = (text: string): string[] => oldBrowserFaults([{ name: 'a.css', text }]);

describe('the built CSS works in older browsers', () => {
	it('passes the form they know, with or without the spaces', () => {
		expect(faults(GOOD)).toEqual([]);
		expect(faults(GOOD.replace(/:/g, ': ').replace(/;/g, ';\n  ').replace(/\{/g, ' {\n'))).toEqual([]);
	});

	it.each(['(width<=480px)', '(width>=720px)', '(width<480px)', '(height>400px)', '(height < 400px)', '(480px<=width<=720px)', 'screen and (width<=480px)'])(
		'refuses @media %s', (asks) => {
			expect(faults(`${GOOD}@media ${asks}{.a{color:red}}`)).toEqual([expect.stringContaining(asks)]);
		});

	it('refuses a dvh height with no vh line in front of it', () => {
		expect(faults(GOOD.replace('min-height:100vh;', ''))).toEqual([expect.stringContaining('min-height:100dvh')]);
		expect(faults(`${GOOD}@media (max-width:480px){.m{max-height:calc(100dvh - 4rem)}}`)).toHaveLength(1);
		// Behind it is as bad: the browser takes the last line it knows, so a newer one would never use the dvh.
		expect(faults(GOOD.replace('min-height:100vh;min-height:100dvh', 'min-height:100dvh;min-height:100vh'))).toHaveLength(1);
		// The shrinker may put other lines between the two.
		expect(faults(GOOD.replace('100vh;', '100vh;flex-direction:column;'))).toEqual([]);
		expect(faults(`${GOOD}@media (max-width:480px){.m{max-height:calc(100vh - 4rem);max-height:calc(100dvh - 4rem)}}`)).toEqual([]);
	});

	it('refuses when there is nothing to check', () => {
		expect(oldBrowserFaults([])).toHaveLength(3);
		expect(faults('.a{color:red}')).toHaveLength(2);
	});

	it('reads every CSS file of a build, packed or not, and stops the build on a fault', () => {
		const dir = mkdtempSync(join(tmpdir(), 'hops-old-browsers-'));
		try {
			mkdirSync(join(dir, '_app'));
			writeFileSync(join(dir, 'a.css'), GOOD);
			writeFileSync(join(dir, '_app/b.css.gz'), gzipSync(GOOD));
			expect(builtCss(dir).map((f: { text: string }) => f.text)).toEqual([GOOD, GOOD]);
			const run = () => spawnSync(process.execPath, ['scripts/check-old-browsers.mjs', dir], { encoding: 'utf8' });
			expect(run()).toMatchObject({ status: 0, stdout: expect.stringContaining('2 CSS files read') });
			writeFileSync(join(dir, '_app/b.css.gz'), gzipSync('@media (width<=480px){.a{color:red}}'));
			expect(run()).toMatchObject({ status: 1, stderr: expect.stringContaining('_app/b.css.gz: "@media (width<=480px)"') });
		} finally {
			rmSync(dir, { recursive: true });
		}
	});
});
