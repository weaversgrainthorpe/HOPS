import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { REPORT_WHERE, REPORT_ISSUE_LABEL, ISSUES_ADDRESS, ABOUT_BUTTON_WHERE, ABOUT_ICON_WHERE, REPORT_WITH_LOG_FILE, LOGS_HAVE_REASON, IF_IT_KEEPS_HAPPENING, LOG_FILE_WHERE, IF_IT_KEEPS_HAPPENING_WITH_LOG_FILE } from '#lib/utils/reportWhere.ts';

// Review 3.6c list r18, R18-1 (R29 7, R5, tenet 12): every message that asks the reader to report a problem says where,
// in one wording, one source per side: REPORT_WHERE here, plainerr.ReportWhere on the server (the same words).
// The can't-start page gives the address itself (MigrationFailed.svelte's report line), as a link does.
// Review 3.6c list r19, R19-1: the request is joined to the place by " in ", never a colon, and where About HOPS is
// (the ⓘ in the top bar, or in its ☰ menu when the bar is short of room) is said from ABOUT_BUTTON_WHERE alone.

const SRC = resolve(process.cwd(), 'src');
const GO = resolve(process.cwd(), '../backend/internal/plainerr/plainerr.go');
const ISSUES = 'github.com/weaversgrainthorpe/HOPS/issues';
const ASKS = /\b(report (it|this|them|the problem|the detail)|raise an issue)\b/i;

function files(dir: string, out: string[] = []): string[] {
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) files(p, out);
    else if (/\.(ts|svelte)$/.test(name) && !/\.(test|spec)\.ts$/.test(name) && !p.includes(`${join('src', 'test')}`)) out.push(p);
  }
  return out;
}

/** The lines of text that ask for a report with neither REPORT_WHERE nor the address to report at (typed, or ISSUES_ADDRESS) beside them. */
function reportsWithoutWhere(text: string): string[] {
  const lines = text.split('\n');
  const bad: string[] = [];
  lines.forEach((line, i) => {
    const t = line.trim();
    if (t.startsWith('//') || t.startsWith('*') || t.startsWith('/*') || t.startsWith('<!--')) return;
    if (!ASKS.test(line)) return;
    const near = lines.slice(i, i + 3).join('\n');
    if (line.includes('REPORT_WHERE') || near.includes(ISSUES) || near.includes('{ISSUES_ADDRESS}')) return;
    bad.push(`${i + 1}: ${t}`);
  });
  return bad;
}

/** The lines that join REPORT_WHERE to the request before it with anything but " in " (a colon, say). */
function placeJoinedBadly(text: string): string[] {
  const bad: string[] = [];
  text.split('\n').forEach((line, i) => {
    for (const m of line.matchAll(/\$\{REPORT_WHERE\}|['"`]\s*\+\s*REPORT_WHERE\b/g)) {
      if (!line.slice(0, m.index).endsWith(' in ')) bad.push(`${i + 1}: ${line.trim()}`);
    }
  });
  return bad;
}

/** Where About HOPS is opened, however it is typed: "the ⓘ in the top bar", "the i …", "the ⓘ button …" (review r20, R20-1). */
const ABOUT_PLACE_TYPED = /(ⓘ|\bi)( button)? in the top bar/;

/** The lines (outside comments) that type where About HOPS is themselves instead of using ABOUT_BUTTON_WHERE. */
function aboutPlaceRetyped(text: string, file = ''): string[] {
  const bad: string[] = [];
  text.split('\n').forEach((line, i) => {
    const t = line.trim();
    if (t.startsWith('//') || t.startsWith('*') || t.startsWith('/*') || t.startsWith('<!--')) return;
    if (!ABOUT_PLACE_TYPED.test(line)) return;
    if (file.endsWith(join('utils', 'reportWhere.ts')) && t === `export const ABOUT_ICON_WHERE = '${ABOUT_ICON_WHERE}';`) return;
    bad.push(`${i + 1}: ${t}`);
  });
  return bad;
}

/** A Go constant's value, its string literals joined and its names put in from the same file. */
function goConst(src: string, name: string): string | undefined {
  const m = src.match(new RegExp(`const ${name} = (.+)`));
  if (!m) return undefined;
  return m[1].split(' + ').map((p) => (p.startsWith('"') ? JSON.parse(p) : goConst(src, p.trim()))).join('');
}

describe('where to report a problem', () => {
  it('is About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue, the label About HOPS shows', () => {
    expect(ABOUT_BUTTON_WHERE).toBe('the ⓘ in the top bar, or in its ☰ menu');
    expect(REPORT_WHERE).toBe('About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue');
    // The ☰ menu really holds About HOPS when the bar is short of room (Navbar's helpInMenu draws navMenu there).
    const bar = readFileSync(join(SRC, 'lib/components/Navbar.svelte'), 'utf8');
    expect(bar).toMatch(/\{#if helpInMenu\}[\s\S]{0,200}\{@render navMenu\(false\)\}/);
    expect(bar).toMatch(/<span class="switcher-name">\{ABOUT_LABEL\}<\/span>/);
    expect(REPORT_ISSUE_LABEL).toBe('Report issue');
    const about = readFileSync(join(SRC, 'lib/components/AboutModal.svelte'), 'utf8');
    expect(about).toContain('{REPORT_ISSUE_LABEL}');
  });

  it("the server's wording is the same words, both constants", () => {
    const go = readFileSync(GO, 'utf8');
    expect(goConst(go, 'AboutButtonWhere')).toBe(ABOUT_BUTTON_WHERE);
    expect(goConst(go, 'AboutIconWhere')).toBe(ABOUT_ICON_WHERE);
    expect(goConst(go, 'ReportWhere')).toBe(REPORT_WHERE);
    // Where HOPS's log is, for a report from the can't-start page (review R24-4).
    expect(goConst(go, 'ReportWithLogFile')).toBe(REPORT_WITH_LOG_FILE);
    // Where a failure's technical reason is, said one way (review R24-10).
    expect(goConst(go, 'LogsHaveReason')).toBe(LOGS_HAVE_REASON);
    // The one request for a report after a step the reader can take (review R26-4).
    expect(goConst(go, 'IfItKeepsHappening')).toBe(IF_IT_KEEPS_HAPPENING);
    expect(IF_IT_KEEPS_HAPPENING).toBe(`if it keeps happening, please report it in ${REPORT_WHERE}, with what Settings › Logs shows (until HOPS next restarts)`);
  });

  // Review R27-3: where HOPS's log is on its computer, said one way (no command on screen), and the one report request
  // where Settings › Logs can't be opened (signing in failed).
  it('where the log file is, and the request that names it, are the same words on both sides', () => {
    const go = readFileSync(GO, 'utf8');
    expect(LOG_FILE_WHERE).toBe('the Installation & Deployment Guide, Logs, says where it is');
    expect(REPORT_WITH_LOG_FILE).toBe(`with HOPS's log: ${LOG_FILE_WHERE}`);
    expect(IF_IT_KEEPS_HAPPENING_WITH_LOG_FILE).toBe(
      `if it keeps happening, please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue, with HOPS's log: the Installation & Deployment Guide, Logs, says where it is`
    );
    expect(goConst(go, 'LogFileWhere')).toBe(LOG_FILE_WHERE);
    expect(goConst(go, 'IfItKeepsHappeningWithLogFile')).toBe(IF_IT_KEEPS_HAPPENING_WITH_LOG_FILE);
  });

  it('the address, as a constant, is the one to report at', () => expect(ISSUES_ADDRESS).toBe(ISSUES));

  it('every browser message that asks for a report says where', () => {
    const all = files(SRC);
    expect(all.length).toBeGreaterThan(350);
    const bad = all.flatMap((f) => reportsWithoutWhere(readFileSync(f, 'utf8')).map((b) => `${f.slice(SRC.length + 1)}:${b}`));
    expect(bad).toEqual([]);
  });

  it('every browser request joins the place with " in ", and no file types where About HOPS is itself', () => {
    const all = files(SRC);
    expect(all.length).toBeGreaterThan(350);
    const joined = all.flatMap((f) => placeJoinedBadly(readFileSync(f, 'utf8')).map((b) => `${f.slice(SRC.length + 1)}:${b}`));
    expect(joined).toEqual([]);
    const retyped = all.flatMap((f) => aboutPlaceRetyped(readFileSync(f, 'utf8'), f).map((b) => `${f.slice(SRC.length + 1)}:${b}`));
    expect(retyped).toEqual([]);
  });

  it('the scan catches a report with no place, and lets one with a place through', () => {
    expect(reportsWithoutWhere("toast.error('Something broke. Please report it.');")).toHaveLength(1);
    expect(reportsWithoutWhere('<p>If it keeps happening, raise an issue on GitHub.</p>')).toHaveLength(1);
    expect(reportsWithoutWhere('toast.error(`Something broke. Please report it: ${REPORT_WHERE}.`);')).toHaveLength(0);
    expect(reportsWithoutWhere(`<p>Report it at\n<a href="https://${ISSUES}">x</a></p>`)).toHaveLength(0);
    expect(reportsWithoutWhere('// please report it')).toHaveLength(0);
  });

  it('the scans catch a colon join and a retyped place, and let the one wording through', () => {
    expect(placeJoinedBadly('toast.error(`Something broke. Please report it: ${REPORT_WHERE}.`);')).toHaveLength(1);
    expect(placeJoinedBadly("const a = 'Please report it: ' + REPORT_WHERE;")).toHaveLength(1);
    expect(placeJoinedBadly('toast.error(`Something broke. Please report it in ${REPORT_WHERE}.`);')).toHaveLength(0);
    expect(placeJoinedBadly("const a = 'Please report it in ' + REPORT_WHERE;")).toHaveLength(0);
    expect(aboutPlaceRetyped('<p>(About HOPS, the ⓘ in the top bar, shows where it is)</p>')).toHaveLength(1);
    expect(aboutPlaceRetyped("export const ABOUT_BUTTON_WHERE = 'the ⓘ in the top bar, or in its ☰ menu';", 'src/lib/other.ts')).toHaveLength(1);
    expect(aboutPlaceRetyped("export const ABOUT_BUTTON_WHERE = 'the ⓘ in the top bar, or in its ☰ menu';", join('src', 'lib', 'utils', 'reportWhere.ts'))).toHaveLength(1);
    expect(aboutPlaceRetyped("export const ABOUT_ICON_WHERE = 'ⓘ in the top bar';", join('src', 'lib', 'utils', 'reportWhere.ts'))).toHaveLength(0);
    expect(aboutPlaceRetyped("export const ABOUT_ICON_WHERE = 'ⓘ in the top bar';", 'src/lib/other.ts')).toHaveLength(1);
    expect(aboutPlaceRetyped('<p>(About HOPS, {ABOUT_BUTTON_WHERE}, shows where it is)</p>')).toHaveLength(0);
    expect(aboutPlaceRetyped('// the ⓘ in the top bar')).toHaveLength(0);
    // Review 3.6c list r20, R20-1: the place however it is typed.
    expect(aboutPlaceRetyped('<p>(About HOPS, the i in the top bar, shows where it is)</p>')).toHaveLength(1);
    expect(aboutPlaceRetyped('<p>The ⓘ button in the top bar shows</p>')).toHaveLength(1);
    expect(aboutPlaceRetyped('<p>click the pencil in the top bar</p>')).toHaveLength(0);
  });
});
