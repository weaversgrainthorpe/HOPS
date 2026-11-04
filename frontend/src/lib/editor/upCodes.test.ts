import { describe, it, expect } from 'vitest';
import cases from '../../../../backend/internal/configdoc/testdata/up_codes_cases.json';
import { parseUpCodes } from './upCodes';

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
