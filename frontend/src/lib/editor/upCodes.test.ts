import { describe, it, expect } from 'vitest';
import cases from '../../../../backend/internal/configdoc/testdata/up_codes_cases.json';
import { parseUpCodes, upCodeRanges, upCodesText } from './upCodes';

// The same cases as the Go test (statusrules_test.go): both parsers must accept and refuse alike.
describe('parseUpCodes (shared fixture)', () => {
  it.each(cases)('$in', (c) => {
    const r = parseUpCodes(c.in);
    if (c.ok) {
      expect(r).toEqual({ ok: true, ranges: c.ranges });
    } else {
      expect(r.ok).toBe(false);
      if (!r.ok) expect(r.error).toContain(c.error);
    }
  });

  it('words the reversed range exactly as the server does', () => {
    expect(parseUpCodes('299-200')).toEqual({
      ok: false, error: '"299-200": the first number must not be bigger than the second'
    });
  });
});

// The tile dialog's codes box (phase 3.2b step 7): a link holds ranges; the box shows them as text and reads them
// back at Save.
describe('the codes box and the ranges a link holds', () => {
  it('shows ranges as the text the box takes, a single code once', () => {
    expect(upCodesText([{ from: 200, to: 299 }, { from: 404, to: 404 }])).toBe('200-299, 404');
    expect(upCodesText(undefined)).toBe('');
  });
  it('reads the text back into the same ranges, and refuses what it cannot read, saying why', () => {
    expect(upCodeRanges(' 200-299, 404 ')).toEqual({ ok: true, ranges: [{ from: 200, to: 299 }, { from: 404, to: 404 }] });
    expect(upCodeRanges(upCodesText([{ from: 301, to: 302 }]))).toEqual({ ok: true, ranges: [{ from: 301, to: 302 }] });
    expect(upCodeRanges('200-, x')).toMatchObject({ ok: false });
  });
});
