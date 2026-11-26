// @ts-nocheck: a plain build script (node), type-checked by its tests, not by svelte-check.
// Each time zone's hours (Task 185): its standard (winter) offset from UTC, and its summer offset and the dates
// its clocks change, if it has summer time. Worked out at build time by scripts/generate-zone-map.mjs from HOPS's
// own copy of tzdata's zic input, scripts/zone-map/tzdata.zi (public domain), so every browser is given the same
// answer (tenet 13: one answer for everyone, never the viewer's browser alone).
//
// Only the parts of zic's input a zone's rules need are read: Rule lines (R), Zone lines (Z) with their
// continuation lines, and Link lines (L). Anything else is refused as unreadable, never skipped.
//
// The year: RULES_YEAR, the year after the data's (tzdata 2026f, so 2027): the rules in force once the data's own
// year's changes are done (a zone that changes its rules part way through 2026, as Morocco does in 2026f, is
// described as it is from then on). Update it with the data.
//
// How the hours are found: the zone's offset at noon UTC on each day of RULES_YEAR. One offset all year: no summer
// time. Two: the smaller is the standard (winter) one, the larger the summer one, and the days the offset changes are
// the dates summer time starts and ends (the UTC date of the first noon on the new offset: within a day of the change).
// Anything else (three offsets in the year, or summer time starting twice) is refused, naming the zone: the map's
// words can't describe it.

// As the data says, accepted (2026-11-26): in tzdata 2026f Cuba (America/Havana) stays on summer time from March 2026
// to early November 2027, so in 2027 its summer time runs from the year's start: the map's words say "UTC-5, with
// summer time (early January to early November)". British Columbia (America/Vancouver) is on UTC-7 all year.
export const RULES_YEAR = 2027;

const MONTHS = ['january', 'february', 'march', 'april', 'may', 'june', 'july', 'august', 'september', 'october', 'november', 'december'];
const WEEKDAYS = ['sunday', 'monday', 'tuesday', 'wednesday', 'thursday', 'friday', 'saturday'];

/** A month as zic writes it (Ja, F, Mar, Ap, …: any unambiguous start of its English name): 0–11. */
export function month(text) {
	const t = text.toLowerCase();
	const found = MONTHS.filter((m) => m.startsWith(t));
	if (!t || found.length !== 1) throw new Error(`unreadable month "${text}"`);
	return MONTHS.indexOf(found[0]);
}

/** A weekday as zic writes it (Su, M, Tu, W, Th, F, Sa, or longer): 0 (Sunday) – 6. */
function weekday(text) {
	const t = text.toLowerCase();
	const found = WEEKDAYS.filter((d) => d.startsWith(t));
	if (!t || found.length !== 1) throw new Error(`unreadable weekday "${text}"`);
	return WEEKDAYS.indexOf(found[0]);
}

/** A length of time as zic writes it ([-]h[:mm[:ss]]), in seconds; "-" is 0. */
export function duration(text) {
	if (text === '-') return 0;
	const m = /^(-)?(\d+)(?::(\d{1,2}))?(?::(\d{1,2}))?$/.exec(text);
	if (!m) throw new Error(`unreadable time "${text}"`);
	const s = Number(m[2]) * 3600 + Number(m[3] ?? 0) * 60 + Number(m[4] ?? 0);
	return m[1] ? -s : s;
}

/** A time of day with its zic suffix: w (wall clock, the default), s (standard time) or u/g/z (UTC). */
function timeOfDay(text) {
	const m = /^(.*?)([wsugz])?$/.exec(text);
	const kind = m[2] === 's' ? 's' : m[2] && m[2] !== 'w' ? 'u' : 'w';
	return { at: duration(m[1]), kind };
}

/** The day of the month an ON field names (21, lastSu, Su>=8, Sa<=7) in that year and month (may run into the next). */
export function dayOn(text, year, mon) {
	if (/^\d+$/.test(text)) return Number(text);
	const last = /^last(\w+)$/.exec(text);
	if (last) {
		const wd = weekday(last[1]);
		const end = new Date(Date.UTC(year, mon + 1, 0));
		return end.getUTCDate() - ((end.getUTCDay() - wd + 7) % 7);
	}
	const rel = /^(\w+?)([<>]=)(\d+)$/.exec(text);
	if (rel) {
		const wd = weekday(rel[1]);
		const n = Number(rel[3]);
		const from = new Date(Date.UTC(year, mon, n)).getUTCDay();
		return rel[2] === '>=' ? n + ((wd - from + 7) % 7) : n - ((from - wd + 7) % 7);
	}
	throw new Error(`unreadable day "${text}"`);
}

/** zic's input read into its rules, its zones (each a list of lines) and its links. Throws on anything unreadable. */
export function parseTzdata(text) {
	const rules = new Map();
	const zones = new Map();
	const links = new Map();
	let zone = null;
	let version = '';
	for (const [n, raw] of text.split('\n').entries()) {
		const v = /^# version (\S+)/.exec(raw);
		if (v) version = v[1];
		const line = raw.replace(/#.*$/, '').trim();
		if (!line) continue;
		const f = line.split(/\s+/);
		const where = `line ${n + 1}`;
		try {
			if (f[0] === 'R') {
				if (f.length < 10) throw new Error('a rule has too few fields');
				const from = Number(f[2]);
				const to = f[3] === 'o' || f[3] === 'only' ? from : /^ma/.test(f[3]) ? Infinity : Number(f[3]);
				if (!Number.isInteger(from) || !(Number.isInteger(to) || to === Infinity)) throw new Error('unreadable years');
				const r = { from, to, month: month(f[5]), on: f[6], ...timeOfDay(f[7]), save: duration(f[8].replace(/[ds]$/, '')) };
				dayOn(r.on, 2000, r.month);
				if (!rules.has(f[1])) rules.set(f[1], []);
				rules.get(f[1]).push(r);
				zone = null;
			} else if (f[0] === 'L') {
				if (f.length !== 3) throw new Error('a link has the wrong number of fields');
				links.set(f[2], f[1]);
				zone = null;
			} else if (f[0] === 'Z') {
				if (f.length < 5) throw new Error('a zone has too few fields');
				if (zones.has(f[1])) throw new Error(`${f[1]} is listed twice`);
				zone = [];
				zones.set(f[1], zone);
				zone.push(zoneLine(f.slice(2)));
			} else if (zone && /^-?\d/.test(f[0])) {
				zone.push(zoneLine(f));
			} else throw new Error(`unrecognised line "${line}"`);
		} catch (e) {
			throw new Error(`tzdata.zi ${where}: ${e.message}`);
		}
	}
	return { version, rules, zones, links };
}

function zoneLine(f) {
	if (f.length < 3) throw new Error('a zone line has too few fields');
	const until = f.length > 3 ? { year: Number(f[3]), month: f[4] ? month(f[4]) : 0, day: f[5] ?? '1', ...timeOfDay(f[6] ?? '0') } : null;
	if (until && !Number.isInteger(until.year)) throw new Error('unreadable year');
	return { stdoff: duration(f[0]), rules: f[1], until };
}

/** The UTC seconds of a local time in a year, month and ON day, at `at` seconds past midnight. */
function localSeconds(year, mon, on, at) {
	return Date.UTC(year, mon, dayOn(on, year, mon)) / 1000 + at;
}

/** A rule set's transitions under a standard offset, in time order: each its UTC moment and the save it starts. */
function transitions(ruleList, stdoff, lastYear) {
	const out = [];
	for (const r of ruleList) {
		for (let y = Math.max(r.from, 1900); y <= Math.min(r.to, lastYear); y++) {
			out.push({ local: localSeconds(y, r.month, r.on, r.at), kind: r.kind, save: r.save });
		}
	}
	// Wall-clock times need the save in force before them: sort by standard time first, then work it out in order.
	const standard = (t) => (t.kind === 'u' ? t.local + stdoff : t.local);
	out.sort((a, b) => standard(a) - standard(b));
	let save = 0;
	for (const t of out) {
		t.utc = t.kind === 'u' ? t.local : t.kind === 's' ? t.local - stdoff : t.local - stdoff - save;
		save = t.save;
	}
	return out.sort((a, b) => a.utc - b.utc);
}

/** The save in force at `utc` from a sorted transitions list (0 before the first). */
function saveAt(list, utc) {
	let save = 0;
	for (const t of list) {
		if (t.utc > utc) break;
		save = t.save;
	}
	return save;
}

/** A zone's offset from UTC (seconds) at noon UTC on each day of `year`. */
export function dailyOffsets(data, name, year) {
	const lines = data.zones.get(name);
	if (!lines) throw new Error(`${name} has no rules in tzdata.zi`);
	const cache = new Map();
	const ruleTransitions = (rules, stdoff) => {
		const key = `${rules} ${stdoff}`;
		if (!cache.has(key)) {
			const list = data.rules.get(rules);
			if (!list) throw new Error(`${name} uses rules "${rules}", which tzdata.zi doesn't have`);
			cache.set(key, transitions(list, stdoff, year + 1));
		}
		return cache.get(key);
	};
	const saveOf = (line, utc) => (line.rules === '-' ? 0 : /^-?\d/.test(line.rules) ? duration(line.rules) : saveAt(ruleTransitions(line.rules, line.stdoff), utc));
	// Each line's end, in UTC (a wall-clock end uses the save in force just before it).
	const ends = lines.map((l) => {
		if (!l.until) return Infinity;
		const local = localSeconds(l.until.year, l.until.month, l.until.day, l.until.at);
		if (l.until.kind === 'u') return local;
		if (l.until.kind === 's') return local - l.stdoff;
		return local - l.stdoff - saveOf(l, local - l.stdoff - 1);
	});
	const out = [];
	const days = (Date.UTC(year + 1, 0, 1) - Date.UTC(year, 0, 1)) / 86400000;
	for (let d = 0; d < days; d++) {
		const utc = Date.UTC(year, 0, 1 + d, 12) / 1000;
		const i = ends.findIndex((e) => utc < e);
		const line = lines[i];
		out.push(line.stdoff + saveOf(line, utc));
	}
	return out;
}

/** "MM-DD" of a day of `year` (0 = 1 January). */
function dayName(year, d) {
	const t = new Date(Date.UTC(year, 0, 1 + d));
	return `${String(t.getUTCMonth() + 1).padStart(2, '0')}-${String(t.getUTCDate()).padStart(2, '0')}`;
}

/**
 * A zone's hours in `year`, as the map's file keeps them: [standard minutes] with no summer time, else
 * [standard minutes, summer minutes, "MM-DD" summer starts, "MM-DD" summer ends]. Throws, naming the zone, when
 * the year can't be said that way.
 */
export function zoneHours(data, name, year = RULES_YEAR) {
	const daily = dailyOffsets(data, name, year);
	const distinct = [...new Set(daily)].sort((a, b) => a - b);
	if (distinct.some((s) => s % 60)) throw new Error(`${name}'s offset from UTC isn't a whole number of minutes in ${year}`);
	if (distinct.length === 1) return [distinct[0] / 60];
	if (distinct.length > 2) throw new Error(`${name} has ${distinct.length} different offsets from UTC in ${year}, so its hours can't be said`);
	const [std, summer] = distinct;
	const starts = [];
	const ends = [];
	for (let d = 0; d < daily.length; d++) {
		const before = daily[(d - 1 + daily.length) % daily.length];
		if (daily[d] === summer && before === std) starts.push(d);
		if (daily[d] === std && before === summer) ends.push(d);
	}
	if (starts.length !== 1 || ends.length !== 1)
		throw new Error(`${name} starts summer time ${starts.length} times in ${year}, so its hours can't be said`);
	return [std / 60, summer / 60, dayName(year, starts[0]), dayName(year, ends[0])];
}
