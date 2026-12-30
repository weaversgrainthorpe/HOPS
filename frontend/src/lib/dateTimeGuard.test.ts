// Dates, times and numbers guard (TENETS.md tenet 12 "Dates, times and numbers"; UI rulebook 54 and
// 55; Task 71). Every visible date or time goes through the one date module, lib/utils/dateTime.ts,
// which follows the Date and time style setting and the HOPS time zone (tenet 13); every count goes through
// formatCount (lib/utils/formatCount.ts). No other file formats a date, a time or a number by hand:
// not with the browser's locale (toLocaleString / toLocaleDateString / toLocaleTimeString /
// Intl.DateTimeFormat / Intl.NumberFormat), not with a Date's parts (getHours, getMonth, … with
// padStart) or the browser's own zone (getTimezoneOffset, a Date built from parts in local time), and
// not with its own "N minutes ago".
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { guardCoverage } from '../../test-support/guardCoverage';

const SRC = resolve(process.cwd(), 'src');
const DATE_MODULE = join('lib', 'utils', 'dateTime.ts');
const COUNT_MODULE = join('lib', 'utils', 'formatCount.ts');

function shippedFiles(dir: string): string[] {
	const out: string[] = [];
	for (const name of readdirSync(dir)) {
		const p = join(dir, name);
		if (statSync(p).isDirectory()) out.push(...shippedFiles(p));
		else if (/\.(ts|svelte)$/.test(name) && !/\.(test|spec)\.ts$/.test(name)) out.push(p);
	}
	return out;
}

/** Each shipped file (relative to src) except `allowed`, with every line that matches `re`. */
function offenders(re: RegExp, allowed: string[]): string[] {
	const bad: string[] = [];
	for (const f of shippedFiles(SRC)) {
		const rel = f.slice(SRC.length + 1);
		if (allowed.includes(rel)) continue;
		readFileSync(f, 'utf8')
			.split('\n')
			.forEach((line, i) => {
				// A comment that names a pattern ("12 minutes ago") is not code.
				if (/^\s*(\/\/|\*|\/\*|<!--)/.test(line)) return;
				if (re.test(line)) bad.push(`${rel}:${i + 1}: ${line.trim()}`);
			});
	}
	return bad;
}

describe('dates and times: one module', () => {
	it("no date or time is formatted by the browser's locale or by a Date's own text outside lib/utils/dateTime.ts", () => {
		// toISOString().slice(0, 10) is the usual hand-made date; data stamps use nowStamp() instead.
		const bad = offenders(/\.(toLocaleDateString|toLocaleTimeString|toISOString|toUTCString|toDateString|toTimeString|toGMTString)\s*\(/, [DATE_MODULE]);
		expect(bad, `use formatDate from #lib/utils/dateTime.ts instead:\n${bad.join('\n')}`).toEqual([]);
	});

	it("no date or time is built from a Date's parts outside lib/utils/dateTime.ts", () => {
		const bad = offenders(/\.(getHours|getMinutes|getSeconds|getMilliseconds|getMonth|getDate|getFullYear|getDay|getTimezoneOffset|getUTC[A-Za-z]+)\s*\(/, [DATE_MODULE]);
		expect(bad, `use formatDate (or fileDateStamp for a file name) from #lib/utils/dateTime.ts instead:\n${bad.join('\n')}`).toEqual([]);
	});

	it("no Date built from parts in the browser's own zone (new Date(y, m, d…)) outside lib/utils/dateTime.ts", () => {
		const bad = offenders(/\bnew Date\(\s*[^()'"`\s][^()]*,/, [DATE_MODULE]);
		expect(bad, `a moment comes from HOPS (RFC 3339) or Date.now(); a day is worked out by sameDay/daysBetween:\n${bad.join('\n')}`).toEqual([]);
	});

	it("no Date's own text (toString, String(date), a date in a template) outside lib/utils/dateTime.ts: it is in the browser's zone", () => {
		const bad = offenders(/\bnew Date\([^()]*\)\s*\.toString\s*\(|\bString\(\s*new Date\(|\$\{\s*new Date\(|['"`]\s*\+\s*new Date\(/, [DATE_MODULE]);
		expect(bad, `use formatDate (shown) or nowStamp (kept) from #lib/utils/dateTime.ts instead:\n${bad.join('\n')}`).toEqual([]);
	});

	it("no Date variable's own text (d.toString(), `${d}`, String(d), '' + d) outside lib/utils/dateTime.ts", () => {
		// A name the file itself declares as a Date (`: Date`, or set from `new Date(…)`); a Date that comes
		// through a name the file doesn't declare (a function's result, an untyped value) can't be told apart
		// from a string here, and is what the review checklist catches.
		const bad: string[] = [];
		for (const f of shippedFiles(SRC)) {
			const rel = f.slice(SRC.length + 1);
			if (rel === DATE_MODULE) continue;
			const lines = readFileSync(f, 'utf8').split('\n');
			const names = new Set<string>();
			for (const line of lines) {
				if (/^\s*(\/\/|\*|\/\*|<!--)/.test(line)) continue;
				for (const m of line.matchAll(/\b([A-Za-z_$][\w$]*)\??\s*:\s*Date\b(?!\s*\()|\b(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*=\s*new Date\(/g)) names.add(m[1] ?? m[2]);
			}
			if (!names.size) continue;
			const alt = [...names].map((n) => n.replace(/\$/g, '\\$')).join('|');
			const own = new RegExp(`(?<![\\w$.])(${alt})\\s*\\.\\s*to(Date|Time)?String\\s*\\(|\\$\\{\\s*(${alt})\\s*\\}|\\bString\\(\\s*(${alt})\\s*\\)|['"\`]\\s*\\+\\s*(${alt})\\b(?!\\s*[.(\\[])`);
			lines.forEach((line, i) => {
				if (/^\s*(\/\/|\*|\/\*|<!--)/.test(line)) return;
				if (own.test(line)) bad.push(`${rel}:${i + 1}: ${line.trim()}`);
			});
		}
		expect(bad, `use formatDate (shown) or nowStamp (kept) from #lib/utils/dateTime.ts instead:\n${bad.join('\n')}`).toEqual([]);
	});

	it('no "N minutes ago" of its own outside lib/utils/dateTime.ts', () => {
		const bad = offenders(/\}\s+ago\b|\bago`|['"] ago\b|\bago['"]/, [DATE_MODULE]);
		expect(bad, `use agoText from #lib/utils/dateTime.ts instead:\n${bad.join('\n')}`).toEqual([]);
	});

	it('no Intl date or number formatter outside the two modules, even split over lines', () => {
		const bad: string[] = [];
		for (const f of shippedFiles(SRC)) {
			const rel = f.slice(SRC.length + 1);
			const text = readFileSync(f, 'utf8');
			if (rel !== DATE_MODULE && /\bIntl\s*\.\s*(DateTimeFormat|RelativeTimeFormat|DurationFormat)\b/.test(text)) bad.push(rel);
			if (rel !== COUNT_MODULE && /\bIntl\s*\.\s*NumberFormat\b/.test(text)) bad.push(rel);
			if (/\.\s*\n\s*toLocale\w*String\s*\(/.test(text) && rel !== COUNT_MODULE) bad.push(rel);
		}
		expect(bad).toEqual([]);
	});

	it('every duration and "time left" goes through the module (no hand-made "N minutes" from a time)', () => {
		const bad = offenders(/\b(failingFor|minutesLeft|limitText|formatClock)\s*\(/, []);
		expect(bad).toEqual([]);
	});

	// Owner 2026-12-05: "Minutes; seconds in logs and backups" (tenet 12). Every other moment is to the minute; a
	// backup's time goes through backupTime in the date module, so no screen picks a backup's shape itself.
	it('seconds only in the log viewer (lib/logs/logView.ts) and through backupTime (the date module)', () => {
		const bad = offenders(/['"`](dateTimeSeconds|timeSeconds)['"`]|\bformatTimeOrDateTime\([^)]*,\s*true\s*\)/, [DATE_MODULE, join('lib', 'logs', 'logView.ts')]);
		expect(bad, `a moment is shown to the minute; a backup's time is backupTime from #lib/utils/dateTime.ts:\n${bad.join('\n')}`).toEqual([]);
	});

	it('humanDate (the old browser-language helper) is gone', () => {
		const bad = offenders(/utils\/humanDate|\bhumanDay(Time)?\(/, []);
		expect(bad).toEqual([]);
	});
});

describe('numbers: one formatCount', () => {
	it('toLocaleString (dates and numbers alike) appears only in lib/utils/formatCount.ts', () => {
		const bad = offenders(/\.toLocaleString\s*\(|Intl\s*\.\s*NumberFormat\b/, [COUNT_MODULE]);
		expect(bad, `use formatCount from #lib/utils/formatCount.ts (a count) or formatDate from #lib/utils/dateTime.ts (a date) instead:\n${bad.join('\n')}`).toEqual([]);
	});
});

describe('coverage (GUARDS G2)', () => {
  it('says how many files it scanned, and fails over none', () => guardCoverage('dateTimeGuard', shippedFiles(SRC), 300));
});
