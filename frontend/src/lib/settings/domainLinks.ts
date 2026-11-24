/**
 * Your domain (Tasks 138 and 140): the words of the New scan page's Your domain box and of what a network scan
 * found when it tried each named machine's link on it (the results page's note under a row's link, and the summary).
 * The server decides each outcome (backend/internal/discovery/domainlinks.go); these are only its words.
 */

/**
 * The server's key that remembers the domain the last network scan used, so the New scan box starts filled with it.
 * Only a memory: each scan sends its own domain and keeps it. It is not shown in Global settings.
 */
export const DOMAIN_KEY = 'discovery.domain';

/** The box's example: never anyone's real domain. */
export const DOMAIN_PLACEHOLDER = 'e.g. example.com';

/** The box's help text: the same words as the server registry's description of discovery.domain. */
export const DOMAIN_HELP =
  'If your sites are also reachable by name through your own domain (for example via a reverse proxy), ' +
  'type the domain here. A scan then tries https://<machine name>.<your domain>/ for each machine it can name, ' +
  "and uses that link when it's the same app.";

/** The note on Edit & re-scan of a scan from before 3.2 with a home domain: it is now used as Your domain. */
export const OLD_DOMAIN_NOTE = 'Its home domain is now used as Your domain: each machine\'s name is tried there.';

/** What the server stores for what is typed: trimmed, lower-cased, without a final dot. */
export function normaliseDomain(v: string): string {
  return v.trim().toLowerCase().replace(/\.$/, '');
}

/** One row's check, as the server sends it (Result.domainCheck). */
export interface DomainCheck {
  outcome: 'same' | 'no-answer' | 'different' | 'outside' | 'out-of-time' | 'stopped' | 'shared' | 'unreadable' | string;
  /** The name tried (proxmox.example.com) and its link. */
  name: string;
  url: string;
  /** The row's link by its address, kept so the row can switch back to it. */
  addressUrl: string;
  /** What answered instead (a different app). */
  app?: string;
  /** Why the name gave no answer. */
  why?: string;
  /** Where the name sends visitors (a redirect HOPS doesn't follow). */
  target?: string;
  /** The port of the same machine whose row uses the link. */
  port?: number;
}

/**
 * The short line shown under a row's link: what the scan found at the name's link, and which link the row uses.
 * `current` is the row's link now, so a row switched back to its address says so.
 */
export function domainLine(dc: DomainCheck, current?: string): string {
  const n = dc.name;
  switch (dc.outcome) {
    case 'same':
      return current !== undefined && current === dc.addressUrl
        ? `${n}: same app; using the address (your choice)`
        : `${n}: same app, using it`;
    case 'no-answer':
      return dc.why ? `${n}: no answer (${dc.why}), using the address` : `${n}: no answer, using the address`;
    case 'different':
      return `${n}: a different app (${dc.app || 'not recognised'}), using the address`;
    case 'redirect':
      return `${n}: sends visitors to ${dc.target || 'another page'}, which HOPS doesn't follow, using the address`;
    case 'outside':
      return `${n}: not on your home network, using the address`;
    case 'out-of-time':
      return `${n}: not checked (time ran out), using the address`;
    case 'stopped':
      return `${n}: not checked (the scan was stopped), using the address`;
    case 'shared':
      return `${n}: another machine has the same name, so HOPS can't tell which it is; using the address`;
    case 'shared-after-added':
      return `${n}: another machine turned out to have the same name after this row was added as a tile; check that tile's link`;
    case 'used-by-port':
      return `${n}: already the link of port ${dc.port ?? '?'} on this machine, using the address`;
    case 'not-tried':
      return `not tried: HOPS can't tell which app this is, so it can't check ${n}`;
    case 'unreadable':
      return "HOPS couldn't read what this scan found on your domain for this row. Scan again to check it.";
    default:
      return `${n}: HOPS can't say what happened, using the address`;
  }
}

/** The row's link can switch: to the address when it uses the name's link, back to the name's when it uses the address. */
export function domainSwitch(dc: DomainCheck | undefined, current: string): { label: string; url: string } | null {
  if (!dc || dc.outcome !== 'same' || !dc.addressUrl || !dc.url) return null;
  if (current === dc.addressUrl) return { label: `Use ${dc.name} instead`, url: dc.url };
  return { label: 'Use the address instead', url: dc.addressUrl };
}

/** The start of the scan warning for names that couldn't be looked up (the server's words, discovery/dns.go). */
export const NAMES_MISSING_LEAD = 'Some device names may be missing:';

const PARTS: readonly [string, string, string][] = [
  // outcome, one, many
  ['same', 'is the same app and uses the link by name', 'are the same app and use the link by name'],
  ['no-answer', 'had no answer', 'had no answer'],
  ['different', 'had a different app', 'had a different app'],
  ['redirect', "sends visitors elsewhere, which HOPS doesn't follow", "send visitors elsewhere, which HOPS doesn't follow"],
  ['outside', "isn't on your home network", "aren't on your home network"],
  ['out-of-time', "wasn't checked because time ran out", "weren't checked because time ran out"],
  ['stopped', "wasn't checked because the scan was stopped", "weren't checked because the scan was stopped"],
  ['shared', 'shares its name with another machine', 'share their name with another machine'],
  ['shared-after-added', 'was added as a tile before its name turned out to be shared', 'were added as tiles before their name turned out to be shared'],
  ['used-by-port', 'keeps its address because another port of its machine uses the link', 'keep their address because another port of their machine uses the link'],
  ['not-tried', "wasn't tried: HOPS can't tell which app it is", "weren't tried: HOPS can't tell which apps they are"],
  ['unreadable', "couldn't be read back", "couldn't be read back"]
];

/**
 * The scan's counts ("" when the scan didn't try links on a domain), e.g. "Your domain: 3 rows have a machine name. 2 are
 * the same app and use the link by name, 1 had no answer. Each row says what happened under its link."
 */
export function domainSummary(rows: readonly { domainCheck?: DomainCheck }[], scanDomain?: string, scanState?: string, warnings: readonly string[] = []): string {
  const counts = new Map<string, number>();
  let total = 0;
  for (const r of rows) {
    if (!r.domainCheck) continue;
    total++;
    counts.set(r.domainCheck.outcome, (counts.get(r.domainCheck.outcome) ?? 0) + 1);
  }
  // The scan tried links on a domain, and no row had a name: said once it has finished (never the same as Your
  // domain being off). One that was stopped or failed ended early: it says so, not that no machine had a name.
  if (total === 0) {
    if (!scanDomain) return '';
    if (scanState === 'complete' || scanState === 'promoted') {
      // Task 161 (L8): tied to the names HOPS couldn't look up, when the scan's warnings say some.
      const lookups = warnings.some((w) => w.startsWith(NAMES_MISSING_LEAD)) ? " HOPS couldn't look up some machines' names (see the warnings above)." : '';
      return `Your domain: no row had a machine name, so no link by name was tried.${lookups}`;
    }
    if (scanState === 'failed' || scanState === 'cancelled') return 'Your domain: the scan ended before any machine with a name was checked.';
    return '';
  }
  const parts: string[] = [];
  for (const [k, one, many] of PARTS) {
    const c = counts.get(k) ?? 0;
    if (c > 0) parts.push(`${c} ${c === 1 ? one : many}`);
    counts.delete(k);
  }
  const other = [...counts.values()].reduce((a, b) => a + b, 0);
  if (other > 0) parts.push(`HOPS can't say what happened for ${other}`);
  return `Your domain: ${total} ${total === 1 ? 'row has a machine name' : 'rows have a machine name'}. ${parts.join(', ')}. Each row says what happened under its link.`;
}
