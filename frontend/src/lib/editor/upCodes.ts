// Parses a tile's "counts as up" text ("200-299, 404"). The messages match the server's
// ParseUpCodes (backend/internal/configdoc/statusrules.go); the shared fixture
// testdata/up_codes_cases.json keeps the two in step.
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
      return { ok: false, error: 'an empty entry (a stray comma): separate codes with a single comma' };
    }
    const dash = tok.indexOf('-');
    const lo = number(dash < 0 ? tok : tok.slice(0, dash));
    const hi = dash < 0 ? lo : number(tok.slice(dash + 1));
    if (lo === null || hi === null) {
      return { ok: false, error: `"${tok}": not a status code or range; use numbers like 404 or 200-299` };
    }
    if (lo < 100 || hi < 100 || lo > 599 || hi > 599) {
      return { ok: false, error: `"${tok}": status codes run from 100 to 599` };
    }
    if (lo > hi) {
      return { ok: false, error: `"${tok}": the first number must not be bigger than the second` };
    }
    ranges.push([lo, hi]);
  }
  return { ok: true, ranges };
}
