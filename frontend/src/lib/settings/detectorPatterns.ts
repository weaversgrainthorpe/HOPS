// Client-side convenience checks for detector patterns. They mirror the
// server's rules and wording (backend ValidatePattern) so the admin hears
// about a bad pattern before saving; the server still decides.

import type { DetectorRuleKind } from '$lib/generated/lists';

export const MAX_PATTERN_LEN = 200;
export const MIN_PATTERN_LEN = 4;
export const MAX_PER_LIST = 20;

/** null = ok, otherwise the reason the pattern would be refused. */
export function checkPattern(p: string): string | null {
  if (p.length > MAX_PATTERN_LEN) return `pattern "${p}" is too long (max ${MAX_PATTERN_LEN})`;
  // JavaScript and the server (Go RE2) accept different syntax, e.g. (?s) and
  // (?P<n>…) are valid on the server only. When JS cannot compile the pattern
  // it is NOT refused here: the server decides. Only the length rules and,
  // for patterns JS can compile, the empty-match rule apply client-side.
  let re: RegExp | null = null;
  try {
    re = new RegExp(p, 'i');
  } catch {
    re = null;
  }
  if (re && re.test('')) return `pattern "${p}" matches the empty string`;
  if (p.length < MIN_PATTERN_LEN) return `pattern "${p}" is too short (min ${MIN_PATTERN_LEN} chars)`;
  return null;
}

/** A header pattern is "name: regexp". */
export function checkHeaderPattern(p: string): string | null {
  const i = p.indexOf(':');
  const key = i < 0 ? '' : p.slice(0, i).trim();
  const expr = i < 0 ? '' : p.slice(i + 1).trim();
  if (!key || !expr) {
    return `header pattern "${p}" must be "key: pattern" (use header keys to match on presence alone)`;
  }
  return checkPattern(expr);
}

/** Certificate names are plain text, matched as a substring. */
export function checkCertName(n: string): string | null {
  if (n.length > MAX_PATTERN_LEN) return `certificate name "${n}" is too long (max ${MAX_PATTERN_LEN})`;
  if (n.trim().length < MIN_PATTERN_LEN) return `certificate name "${n}" is too short (min ${MIN_PATTERN_LEN} chars)`;
  return null;
}

/**
 * A new detector made from a scan's result (Create detector on a scan's page or on Diagnostics): the edit dialog
 * opens filled in with it.
 */
export interface DetectorSeed {
  name: string;
  /** A discovery category's ref ("" = Other). */
  category: string;
  ports: number[];
  rules: Partial<Record<DetectorRuleKind, string[]>>;
  confidence: 'high' | 'medium';
  /**
   * The page's own icon the scan found (a data:image address): offered while no icon is chosen, and saved as one of
   * your icons when the detector is saved.
   */
  found?: string;
  /** Why the site's own icon isn't offered (it has one, but HOPS can't give it here) and what to do instead. */
  foundNote?: string;
}
