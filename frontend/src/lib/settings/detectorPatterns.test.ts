import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { detectorRefusal, parsePorts, type DetectorToCheck } from './detectorPatterns';

// The detector dialog's own checks, in the server's words: both sides run the same table of cases
// (backend/internal/api/testdata/detector_save_rules.json; the server's discovery_detector_rules_test.go reads it
// too), so the dialog never says a rule one way and the server another (review 3.7b M2).
interface RuleCase {
  why: string;
  detector: Partial<DetectorToCheck>;
  want: string;
  edit?: boolean;
  serverOnly?: boolean;
}

const table = JSON.parse(
  readFileSync(resolve(process.cwd(), '../backend/internal/api/testdata/detector_save_rules.json'), 'utf8')
) as { base: DetectorToCheck; cases: RuleCase[] };

describe('detectorRefusal: the shared table', () => {
  it('has cases', () => {
    expect(table.cases.length).toBeGreaterThan(20);
  });
  for (const tc of table.cases) {
    it(tc.why, () => {
      const d = { ...table.base, ...tc.detector };
      // serverOnly: the browser can't judge it the server's way, so it sends it and shows the server's refusal.
      expect(detectorRefusal(d, tc.edit === true)).toBe(tc.serverOnly ? '' : tc.want);
    });
  }
});

describe('parsePorts', () => {
  it('reads the ports typed in Ports, with commas or spaces between', () => {
    expect(parsePorts('80, 443 8080')).toEqual([80, 443, 8080]);
    expect(parsePorts('  ')).toEqual([]);
  });
  it('a piece that is not a whole number is refused in the words for any port HOPS can\'t use', () => {
    for (const text of ['80, http', '8.5', '-1']) {
      const d = { ...table.base, ports: parsePorts(text) };
      expect(detectorRefusal(d, false)).toBe(
        "Couldn't save the detector, nothing was changed: each port in Ports must be a number from 1 to 65535, listed only once. Change Ports, then save."
      );
    }
  });
});
