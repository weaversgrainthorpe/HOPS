// Tenet 13 (one time zone): every time HOPS shows is in the HOPS time zone, except on "a screen that exists to compare
// time zones" (TENETS.md 13), the time zone map (Task 191). The date module's two helpers that show a time in ANOTHER
// zone, formatTimeInZone and formatTimeAtOffset, are that exception's only door: only the map's own code
// (settings/zoneMap.ts) may use them, besides the date module itself and its own tests (Task 191 review 1, finding 4).
// A plain test, not one of the consistency guards: it reads every source file and says how many it read.
import { describe, it, expect } from 'vitest';
import { readdirSync, readFileSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';

const SRC = resolve(__dirname, '../..');
const NAMES = ['formatTimeInZone', 'formatTimeAtOffset'];
/** The files that may name them (paths from frontend/src). */
const ALLOWED = new Set(['lib/utils/dateTime.ts', 'lib/utils/dateTime.test.ts', 'lib/settings/zoneMap.ts', 'lib/utils/otherZoneTimes.test.ts']);

function sources(dir: string, out: string[] = []): string[] {
	for (const e of readdirSync(dir, { withFileTypes: true })) {
		const p = join(dir, e.name);
		if (e.isDirectory()) sources(p, out);
		else if (/\.(ts|js|mjs|svelte)$/.test(e.name)) out.push(p);
	}
	return out;
}

/** The files (paths from frontend/src) outside ALLOWED that name one of the helpers, or take the date module whole (a
 *  namespace or a dynamic import, through which they could be reached without being named in an import). */
function breaches(files: Map<string, string>): string[] {
	const named = new RegExp(`\\b(${NAMES.join('|')})\\b`);
	const whole = /import\s*\*\s*as\s+\w+\s+from\s*['"][^'"]*\/dateTime(\.ts)?['"]|import\(\s*['"][^'"]*\/dateTime(\.ts)?['"]\s*\)/;
	return [...files]
		.filter(([path, text]) => !ALLOWED.has(path) && (named.test(text) || whole.test(text)))
		.map(([path]) => path)
		.sort();
}

describe('only the time zone map shows a time in another zone', () => {
	it('no file but settings/zoneMap.ts (and the date module and its tests) uses formatTimeInZone or formatTimeAtOffset', () => {
		const files = new Map(sources(SRC).map((p) => [relative(SRC, p).split('\\').join('/'), readFileSync(p, 'utf8')]));
		// It read the whole tree (hundreds of files), the map's own code among them, and that code does use them.
		console.log(`otherZoneTimes: read ${files.size} source files`);
		expect(files.size).toBeGreaterThan(300);
		expect(files.get('lib/settings/zoneMap.ts')).toMatch(/\bformatTimeAtOffset\b/);
		expect(breaches(files)).toEqual([]);
	});

	it('it would catch a breach: a named import, a use, a namespace or a dynamic import of the date module elsewhere', () => {
		const planted = new Map([
			['routes/a.svelte', "<script lang=\"ts\">import { formatTimeInZone } from '#lib/utils/dateTime.ts';</script>"],
			['lib/b.ts', "import { formatTimeAtOffset as t } from './utils/dateTime';\nexport const x = t;"],
			['lib/c.ts', "import * as dt from '#lib/utils/dateTime.ts';"],
			['lib/d.ts', "export const m = () => import('#lib/utils/dateTime.ts');"],
			['lib/settings/zoneMap.ts', "import { formatTimeAtOffset } from '#lib/utils/dateTime.ts';"],
			['lib/e.ts', "import { formatDateTime } from '#lib/utils/dateTime.ts';"]
		]);
		expect(breaches(planted)).toEqual(['lib/b.ts', 'lib/c.ts', 'lib/d.ts', 'routes/a.svelte']);
	});
});
