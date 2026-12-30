import { formatCount } from '#lib/utils/formatCount.ts';
import { settingDefinition } from '#lib/generated/settings.ts';
import type { DomainCheck } from '#lib/generated/wire.ts';
/**
 * Your domain (Tasks 138 and 140): the words of the New scan page's Your domain box, the results page's switch between
 * a row's two links, and its summary of what a network scan found when it tried each named machine's link. The server
 * decides each outcome (backend/internal/discovery/domainlinks.go) and words the line under each row's link
 * (DomainCheck.words).
 */

/**
 * The server's key that remembers the domain the last network scan used, so the New scan box starts filled with it.
 * Only a memory: each scan sends its own domain and keeps it. It is not shown in Global settings.
 */
export const DOMAIN_KEY = 'discovery.domain';

/** The box's example: never anyone's real domain. */
export const DOMAIN_PLACEHOLDER = 'e.g. example.com';

/**
 * The box's help text: the server registry's description of discovery.domain, generated from it
 * (#lib/generated/settings.ts). A missing key is a build mistake, so it fails loudly here.
 */
export const DOMAIN_HELP: string = (() => {
  const d = settingDefinition(DOMAIN_KEY);
  if (!d) throw new Error(`The generated settings list has no ${DOMAIN_KEY}: run npm run twins`);
  return d.description;
})();

/** What the server stores for what is typed: trimmed, lower-cased, without a final dot. */
export function normaliseDomain(v: string): string {
  return v.trim().toLowerCase().replace(/\.$/, '');
}

/** The row's link can switch: to the address when it uses the name's link, back to the name's when it uses the address. */
export function domainSwitch(dc: Pick<DomainCheck, 'outcome' | 'url' | 'addressUrl' | 'name'> | undefined, current: string): { label: string; url: string } | null {
  if (!dc || dc.outcome !== 'same' || !dc.addressUrl || !dc.url) return null;
  if (current === dc.addressUrl) return { label: `Use ${dc.name} instead`, url: dc.url };
  return { label: 'Use the address instead', url: dc.addressUrl };
}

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
export function domainSummary(rows: readonly { domain?: Pick<DomainCheck, 'outcome'> }[], scanDomain?: string, scanState?: string, namesMissing = false): string {
  const counts = new Map<string, number>();
  let total = 0;
  for (const r of rows) {
    if (!r.domain) continue;
    total++;
    counts.set(r.domain.outcome, (counts.get(r.domain.outcome) ?? 0) + 1);
  }
  // The scan tried links on a domain, and no row had a name: said once it has finished (never the same as Your
  // domain being off). One that was stopped or failed ended early: it says so, not that no machine had a name.
  if (total === 0) {
    if (!scanDomain) return '';
    if (scanState === 'complete') {
      // Task 161 (L8): tied to the names HOPS couldn't look up, when the server says some (a typed flag).
      const lookups = namesMissing ? " HOPS couldn't look up some machines' names (see the warnings above)." : '';
      return `Your domain: no row had a machine name, so no link by name was tried.${lookups}`;
    }
    if (scanState === 'failed' || scanState === 'cancelled') return 'Your domain: the scan ended before any machine with a name was checked.';
    return '';
  }
  const parts: string[] = [];
  for (const [k, one, many] of PARTS) {
    const c = counts.get(k) ?? 0;
    if (c > 0) parts.push(`${formatCount(c)} ${c === 1 ? one : many}`);
    counts.delete(k);
  }
  const other = [...counts.values()].reduce((a, b) => a + b, 0);
  if (other > 0) parts.push(`HOPS can't say what happened for ${formatCount(other)}`);
  return `Your domain: ${formatCount(total)} ${total === 1 ? 'row has a machine name' : 'rows have a machine name'}. ${parts.join(', ')}. Each row says what happened under its link.`;
}
