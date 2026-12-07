import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { REPORT_WHERE, REPORT_ISSUE_LABEL } from '$lib/utils/reportWhere';

// Review 3.6c list r18, R18-1 (R29 7, R5, tenet 12): every message that asks the reader to report a problem says where,
// in one wording, one source per side: REPORT_WHERE here, plainerr.ReportWhere on the server (the same words).
// The can't-start page gives the address itself (MigrationFailed.svelte's report line), as a link does.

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

/** The lines of text that ask for a report with neither REPORT_WHERE nor the address to report at beside them. */
function reportsWithoutWhere(text: string): string[] {
  const lines = text.split('\n');
  const bad: string[] = [];
  lines.forEach((line, i) => {
    const t = line.trim();
    if (t.startsWith('//') || t.startsWith('*') || t.startsWith('/*') || t.startsWith('<!--')) return;
    if (!ASKS.test(line)) return;
    const near = lines.slice(i, i + 3).join('\n');
    if (line.includes('REPORT_WHERE') || near.includes(ISSUES)) return;
    bad.push(`${i + 1}: ${t}`);
  });
  return bad;
}

describe('where to report a problem', () => {
  it('is About HOPS (the ⓘ in the top bar) › Report issue, the label About HOPS shows', () => {
    expect(REPORT_WHERE).toBe('About HOPS (the ⓘ in the top bar) › Report issue');
    expect(REPORT_ISSUE_LABEL).toBe('Report issue');
    const about = readFileSync(join(SRC, 'lib/components/AboutModal.svelte'), 'utf8');
    expect(about).toContain('{REPORT_ISSUE_LABEL}');
  });

  it("the server's wording is the same words", () => {
    const m = readFileSync(GO, 'utf8').match(/const ReportWhere = "([^"]+)"/);
    expect(m?.[1]).toBe(REPORT_WHERE);
  });

  it('every browser message that asks for a report says where', () => {
    const all = files(SRC);
    expect(all.length).toBeGreaterThan(350);
    const bad = all.flatMap((f) => reportsWithoutWhere(readFileSync(f, 'utf8')).map((b) => `${f.slice(SRC.length + 1)}:${b}`));
    expect(bad).toEqual([]);
  });

  it('the scan catches a report with no place, and lets one with a place through', () => {
    expect(reportsWithoutWhere("toast.error('Something broke. Please report it.');")).toHaveLength(1);
    expect(reportsWithoutWhere('<p>If it keeps happening, raise an issue on GitHub.</p>')).toHaveLength(1);
    expect(reportsWithoutWhere('toast.error(`Something broke. Please report it: ${REPORT_WHERE}.`);')).toHaveLength(0);
    expect(reportsWithoutWhere(`<p>Report it at\n<a href="https://${ISSUES}">x</a></p>`)).toHaveLength(0);
    expect(reportsWithoutWhere('// please report it')).toHaveLength(0);
  });
});
