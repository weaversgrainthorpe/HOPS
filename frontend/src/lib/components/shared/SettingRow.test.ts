import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// A setting row that can't be changed for now (owner, 2026-12-12, option a): its words and tags keep their full
// colour; only the control itself is disabled, in the one disabled-control look (--disabled-opacity on the control,
// the not-allowed pointer). Nothing at the row's level is faded.
const FILE = resolve(process.cwd(), 'src/lib/components/shared/SettingRow.svelte');
const css = readFileSync(FILE, 'utf8').split('<style>')[1];

/** Every rule of the style whose body sets an opacity, as "selector list". */
function opacityRules(text: string): string[] {
	const out: string[] = [];
	for (const m of text.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
		if (/(^|;|\s)opacity\s*:/.test(m[2])) out.push(m[1].replace(/\/\*[\s\S]*?\*\//g, '').trim());
	}
	return out;
}

/** A selector list split at its own commas, not those inside :is(…) or :global(…). */
function selectors(list: string): string[] {
	const out: string[] = [];
	let depth = 0;
	let cur = '';
	for (const ch of list) {
		if (ch === '(') depth++;
		if (ch === ')') depth--;
		if (ch === ',' && depth === 0) {
			out.push(cur.trim());
			cur = '';
		} else cur += ch;
	}
	out.push(cur.trim());
	return out;
}

describe('SettingRow: an unavailable row', () => {
	it('never fades its name, its tags or the wrapper round its control', () => {
		const rules = opacityRules(css);
		expect(rules.length).toBeGreaterThan(0);
		for (const r of rules) {
			for (const sel of selectors(r)) {
				expect(sel, r).not.toMatch(/label-text/);
				// Only a disabled control is dimmed: never a row, a wrapper or a message under the control.
				expect(sel, r).toMatch(/:disabled\)?\)?$/);
			}
		}
	});

	it('says why beside the name, before the tags', () => {
		const markup = readFileSync(FILE, 'utf8').split('<style>')[0];
		const start = markup.indexOf('class="label-text"');
		const label = markup.slice(start, markup.indexOf('</div>', start));
		const named = label.indexOf('{@render name()} <span class="unavailable-why">');
		expect(named).toBeGreaterThan(-1);
		expect(label.lastIndexOf('{@render tags?.()}')).toBeGreaterThan(named);
	});
});
