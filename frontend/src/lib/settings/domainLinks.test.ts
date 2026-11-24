import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { DOMAIN_HELP, domainLine, domainSwitch, domainSummary, normaliseDomain, type DomainCheck } from './domainLinks';

const dc = (outcome: string, extra: Partial<DomainCheck> = {}): DomainCheck => ({
  outcome,
  name: 'proxmox.example.com',
  url: 'https://proxmox.example.com/',
  addressUrl: 'https://192.0.2.3:8006/',
  ...extra
});

describe('Your domain words (Task 138)', () => {
  it('says each outcome in one short line, the address link kept unless it is the same app', () => {
    expect(domainLine(dc('same'))).toBe('proxmox.example.com: same app, using it');
    expect(domainLine(dc('no-answer'))).toBe('proxmox.example.com: no answer, using the address');
    // The reason is said in the line, so a DNS failure never reads like a missing name.
    expect(domainLine(dc('no-answer', { why: "your DNS server says the name doesn't exist" }))).toBe(
      "proxmox.example.com: no answer (your DNS server says the name doesn't exist), using the address"
    );
    expect(domainLine(dc('redirect', { target: 'auth.example.com' }))).toBe(
      "proxmox.example.com: sends visitors to auth.example.com, which HOPS doesn't follow, using the address"
    );
    expect(domainLine(dc('shared-after-added'))).toBe(
      "proxmox.example.com: another machine turned out to have the same name after this row was added as a tile; check that tile's link"
    );
    expect(domainSummary([{ domainCheck: dc('shared-after-added') }])).toMatch(/1 was added as a tile before its name turned out to be shared\./);
    expect(domainLine(dc('used-by-port', { port: 8006 }))).toBe('proxmox.example.com: already the link of port 8006 on this machine, using the address');
    // Switched back to the address by the user: the line follows.
    expect(domainLine(dc('same'), 'https://192.0.2.3:8006/')).toBe('proxmox.example.com: same app; using the address (your choice)');
    expect(domainLine(dc('same'), 'https://proxmox.example.com/')).toBe('proxmox.example.com: same app, using it');
    expect(domainLine(dc('different', { app: 'Grafana' }))).toBe('proxmox.example.com: a different app (Grafana), using the address');
    expect(domainLine(dc('outside'))).toBe('proxmox.example.com: not on your home network, using the address');
    expect(domainLine(dc('out-of-time'))).toBe('proxmox.example.com: not checked (time ran out), using the address');
    // Not checked is never said as no answer.
    expect(domainLine(dc('stopped'))).not.toMatch(/no answer/);
    expect(domainLine(dc('shared'))).toMatch(/another machine has the same name/);
    expect(domainLine(dc('unreadable'))).toMatch(/couldn't read/);
    expect(domainLine(dc('not-tried'))).toBe("not tried: HOPS can't tell which app this is, so it can't check proxmox.example.com");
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
    expect(domainSummary([], 'example.com', 'promoted')).toBe('Your domain: no row had a machine name, so no link by name was tried.');
    // Task 161 (L8): tied to the names HOPS couldn't look up, when the warnings say some.
    expect(domainSummary([{}], 'example.com', 'complete', ['Some device names may be missing: 254 of 254 addresses couldn\'t be looked up.'])).toBe(
      "Your domain: no row had a machine name, so no link by name was tried. HOPS couldn't look up some machines' names (see the warnings above).",
    );
    expect(domainSummary([{}], 'example.com', 'complete', ['Something else.'])).toBe('Your domain: no row had a machine name, so no link by name was tried.');
    // Not before the scan has finished, and a scan that ended early says so instead.
    expect(domainSummary([], 'example.com', 'running')).toBe('');
    expect(domainSummary([], 'example.com', 'pending')).toBe('');
    expect(domainSummary([], 'example.com', 'cancelled')).toBe('Your domain: the scan ended before any machine with a name was checked.');
    expect(domainSummary([], 'example.com', 'failed')).toBe('Your domain: the scan ended before any machine with a name was checked.');
    expect(domainSummary([{ domainCheck: dc('same') }, { domainCheck: dc('same') }, { domainCheck: dc('no-answer') }, { domainCheck: dc('different') }, {}])).toBe(
      'Your domain: 4 rows have a machine name. 2 are the same app and use the link by name, 1 had no answer, 1 had a different app. Each row says what happened under its link.'
    );
    expect(domainSummary([{ domainCheck: dc('out-of-time') }])).toMatch(/1 row has a machine name\. 1 wasn't checked because time ran out\./);
    // A row the fallback found is counted too, never left out.
    expect(domainSummary([{ domainCheck: dc('same') }, { domainCheck: dc('not-tried') }, { domainCheck: dc('not-tried') }])).toBe(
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
