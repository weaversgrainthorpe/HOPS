import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { DOMAIN_HELP, domainSwitch, domainSummary, normaliseDomain } from './domainLinks';
import type { DomainCheck } from '#lib/generated/wire.ts';
import type { DomainCheckOutcome } from '#lib/generated/lists.ts';

const dc = (outcome: DomainCheckOutcome, extra: Partial<DomainCheck> = {}): DomainCheck => ({
  outcome,
  name: 'proxmox.example.com',
  url: 'https://proxmox.example.com/',
  addressUrl: 'https://192.0.2.3:8006/',
  words: '',
  ...extra
});

describe('Your domain words (Task 138)', () => {
  // The line under each row's link is the server's words (store domainWords, TestTheLineUnderARowsLinkSaysWhatYourDomainGave).
  it('counts an added row whose name turned out to be shared', () => {
    expect(domainSummary([{ domain: dc('shared-after-added') }])).toMatch(/1 was added as a tile before its name turned out to be shared\./);
  });
  it('offers the other link only when the name is the same app', () => {
    expect(domainSwitch(dc('same'), 'https://proxmox.example.com/')).toEqual({ label: 'Use the address instead', url: 'https://192.0.2.3:8006/' });
    expect(domainSwitch(dc('same'), 'https://192.0.2.3:8006/')).toEqual({ label: 'Use proxmox.example.com instead', url: 'https://proxmox.example.com/' });
    expect(domainSwitch(dc('no-answer'), 'https://192.0.2.3:8006/')).toBeNull();
    expect(domainSwitch(undefined, 'x')).toBeNull();
  });

  it('counts the outcomes for the summary, and says nothing when no link was tried', () => {
    expect(domainSummary([{}, {}])).toBe('');
    // The scan tried links on a domain and no row had a name (a Listen only scan too): said.
    expect(domainSummary([{}, {}], 'example.com', 'complete')).toBe('Your domain: no row had a machine name, so no link by name was tried.');
    // Task 161 (L8, fix round I3): tied to the names HOPS couldn't look up, by the server's typed flag.
    expect(domainSummary([{}], 'example.com', 'complete', true)).toBe(
      "Your domain: no row had a machine name, so no link by name was tried. HOPS couldn't look up some machines' names (see the warnings above).",
    );
    expect(domainSummary([{}], 'example.com', 'complete', false)).toBe('Your domain: no row had a machine name, so no link by name was tried.');
    // Not before the scan has finished, and a scan that ended early says so instead.
    expect(domainSummary([], 'example.com', 'running')).toBe('');
    expect(domainSummary([], 'example.com', 'cancelled')).toBe('Your domain: the scan ended before any machine with a name was checked.');
    expect(domainSummary([], 'example.com', 'failed')).toBe('Your domain: the scan ended before any machine with a name was checked.');
    expect(domainSummary([{ domain: dc('same') }, { domain: dc('same') }, { domain: dc('no-answer') }, { domain: dc('different') }, {}])).toBe(
      'Your domain: 4 rows have a machine name. 2 are the same app and use the link by name, 1 had no answer, 1 had a different app. Each row says what happened under its link.'
    );
    expect(domainSummary([{ domain: dc('out-of-time') }])).toMatch(/1 row has a machine name\. 1 wasn't checked because time ran out\./);
    // A row the fallback found is counted too, never left out.
    expect(domainSummary([{ domain: dc('same') }, { domain: dc('not-tried') }, { domain: dc('not-tried') }])).toBe(
      "Your domain: 3 rows have a machine name. 1 is the same app and uses the link by name, 2 weren't tried: HOPS can't tell which apps they are. Each row says what happened under its link."
    );
  });

  it('keeps a domain as the server stores it', () => {
    expect(normaliseDomain('  Example.COM. ')).toBe('example.com');
  });
});

// Task 140: the New scan box's help text is the server registry's description of discovery.domain, word for word.
describe('Your domain help text (Task 140)', () => {
  it('is the registry description', () => {
    const go = readFileSync(resolve(__dirname, '../../../../backend/internal/settings/settings.go'), 'utf8');
    const entry = go.slice(go.indexOf('Key: KeyDiscoveryDomain,'));
    const desc = entry.slice(entry.indexOf('Description:'), entry.indexOf('\n\t},'));
    const text = [...desc.matchAll(/"((?:[^"\\]|\\.)*)"/g)].map((x) => x[1]).join('');
    expect(text.length).toBeGreaterThan(50);
    expect(DOMAIN_HELP).toBe(text);
  });
});
