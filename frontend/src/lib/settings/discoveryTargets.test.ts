import { describe, it, expect } from 'vitest';
import cases from '../../../../backend/internal/discovery/testdata/target_count_cases.json';
import problems from '../../../../backend/internal/discovery/testdata/target_problem_cases.json';
import { effectiveHostCount, scanSeenFrom, targetProblem, targetSets, targetsProblem } from './discoveryTargets';

// THE scan-targets count's shared cases, run by the server's tests too (decision 16):
// backend/internal/discovery/testdata/target_count_cases.json. The page keeps each target as a chip;
// the server is sent them joined with commas.
describe('the New scan count: the shared cases (target_count_cases.json)', () => {
  it("counts every case as the server's expandTargets does", () => {
    expect(cases.cases.length).toBeGreaterThan(0);
    for (const c of cases.cases) {
      const chips = c.targets.split(',').map((t) => t.trim()).filter(Boolean);
      expect(effectiveHostCount(targetSets(chips)), c.targets).toBe(c.count);
    }
  });
});

// What is wrong with a scan's targets, in the server's own words: the server's tests run the same cases.
describe("what stops a scan: the shared cases (target_problem_cases.json)", () => {
  const chips = (targets: string) => targets.split(',').map((t) => t.trim()).filter(Boolean);
  const said = (targets: string[], own?: string[]) => targetsProblem(targets, targetSets(targets), own);

  it("says every case as the server does", () => {
    expect(problems.cases.length).toBeGreaterThan(0);
    for (const c of problems.cases) expect(said(chips(c.targets), problems.own), c.targets).toBe(c.problem);
  });
  it("leaves an internet address to Start scan while the HOPS computer's networks aren't known", () => {
    expect(said(['203.0.113.0/24'])).toBe('');
  });
  it('one chip as it is typed: only what is wrong with it alone', () => {
    expect(targetProblem('192.168.1.10-50')).toBe('');
    expect(targetProblem('!192.168.1.8-12')).toBe('');
    expect(targetProblem('52.0.0.0-25.256.256.256')).toContain("25.256.256.256 isn't an address HOPS can scan.");
    expect(targetProblem('0.0.0.0-255.255.255.255')).toContain('has more than 65,536 addresses');
  });
});

// Task 5.A8e: the address other computers see a scan come from, which New scan's warning names.
describe('scanSeenFrom: the address the computers in the range see HOPS scan from', () => {
  const own = [
    { address: '192.168.1.10', network: '192.168.1.0/24' },
    { address: '192.168.20.10', network: '192.168.20.0/24' },
    { address: '172.17.0.1', network: '172.17.0.0/16' },
  ];
  const seen = (targets: string[], gateway = '192.168.1.1', addresses = own) => scanSeenFrom(targetSets(targets), addresses, gateway);

  it('is the address on the network scanned, never another one of this computer\'s', () => {
    expect(seen(['192.168.1.0/24'])).toEqual({ addresses: ['192.168.1.10'], unsure: false });
    expect(seen(['192.168.20.5'])).toEqual({ addresses: ['192.168.20.10'], unsure: false });
  });
  it('is each address when the range covers 2 of its networks, and not one only skipped', () => {
    expect(seen(['192.168.20.0/24', '192.168.1.0/24'])).toEqual({ addresses: ['192.168.1.10', '192.168.20.10'], unsure: false });
    expect(seen(['192.168.1.0/24', '192.168.20.5', '!192.168.20.5'])).toEqual({ addresses: ['192.168.1.10'], unsure: false });
  });
  it('for a network it isn\'t on, is the address on the router\'s network; with no router known, it says it is unsure', () => {
    expect(seen(['10.9.8.0/24'])).toEqual({ addresses: ['192.168.1.10'], unsure: false });
    expect(seen(['10.9.8.0/24'], '')).toEqual({ addresses: [], unsure: true });
    expect(seen(['192.168.1.0/24', '10.9.8.7'], '')).toEqual({ addresses: ['192.168.1.10'], unsure: true });
  });
  it('takes the smallest network that holds an address', () => {
    const nested = [{ address: '10.0.0.2', network: '10.0.0.0/8' }, { address: '10.1.2.3', network: '10.1.2.0/24' }];
    expect(seen(['10.1.2.9'], '', nested)).toEqual({ addresses: ['10.1.2.3'], unsure: false });
  });
  it('is none, and not unsure, for a scan of this computer only', () => {
    expect(seen(['127.0.0.1', '192.168.1.10'], '')).toEqual({ addresses: [], unsure: false });
  });
});
