// Parses a tile's "counts as up" text ("200-299, 404"). The messages match the server's.
// Twin of configdoc.ParseUpCodes (backend/internal/configdoc/statusrules.go); shared cases:
// backend/internal/configdoc/testdata/up_codes_cases.json.
import type { CodeRange } from '#lib/generated/wire.ts';

export type UpCodesResult = { ok: true; ranges: [number, number][] } | { ok: false; error: string };

const number = (s: string): number | null => {
  const t = s.trim();
  return /^[0-9]{1,6}$/.test(t) ? Number(t) : null;
};

export function parseUpCodes(s: string): UpCodesResult {
  if (s.trim() === '') return { ok: true, ranges: [] };
  const ranges: [number, number][] = [];
  for (const raw of s.split(',')) {
    const tok = raw.trim();
    if (tok === '') {
      return { ok: false, error: "there's an extra comma: separate codes with one comma" };
    }
    const dash = tok.indexOf('-');
    const lo = number(dash < 0 ? tok : tok.slice(0, dash));
    const hi = dash < 0 ? lo : number(tok.slice(dash + 1));
    if (lo === null || hi === null) {
      return { ok: false, error: `"${tok}" isn't a code or range: use numbers like 404 or 200-299` };
    }
    if (lo < 100 || hi < 100 || lo > 599 || hi > 599) {
      return { ok: false, error: `"${tok}" isn't a code: codes run from 100 to 599` };
    }
    if (lo > hi) {
      return { ok: false, error: `"${tok}": the first number must not be bigger than the second` };
    }
    ranges.push([lo, hi]);
  }
  return { ok: true, ranges };
}

/** A link's ranges as the text its box shows: "200-299, 404" (a single code once). Empty: "". */
export function upCodesText(ranges: readonly CodeRange[] | undefined): string {
  return (ranges ?? []).map((r) => (r.from === r.to ? `${r.from}` : `${r.from}-${r.to}`)).join(', ');
}

/** The box's text as the ranges a link holds, read by parseUpCodes; the box refuses text it can't read first. */
export function upCodeRanges(text: string): { ok: true; ranges: CodeRange[] } | { ok: false; error: string } {
  const r = parseUpCodes(text);
  return r.ok ? { ok: true, ranges: r.ranges.map(([from, to]) => ({ from, to })) } : r;
}
