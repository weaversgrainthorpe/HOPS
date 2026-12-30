// The detector dialog's own checks (Settings › Discovery › Detectors, Add detector or Edit…), before it sends
// anything: the server's rules, first refusal first, in the server's words (one wording for each rule, review 3.7b
// M2). What the browser can't judge the server's way (a pattern only Go can read, or one JavaScript reads but Go
// can't, such as (?!abcd) or \1; one too complicated for HOPS to check quickly) is left to the server, whose
// refusal the dialog shows as it comes.

import type { DetectorRuleKind } from '#lib/generated/lists.ts';
import { countWords, formatCount } from '#lib/utils/formatCount.ts';

// The limits, also said by the dialog's hints under each field (one wording for each rule, review 3.7b R2).
const MAX_NAME_LEN = 200;
export const MAX_PATTERN_LEN = 200;
export const MIN_PATTERN_LEN = 4;
export const MIN_TITLE_TEXT_LEN = 3;
export const MAX_PER_LIST = 20;

/** What every refusal of a detector's save starts with, on the server and here. */
const REFUSED = "Couldn't save the detector, nothing was changed: ";

/** What the dialog checks: the save's body, its ports as the Ports field gave them (NaN for a piece that isn't a number). */
export interface DetectorToCheck {
  name: string;
  urlPath: string;
  enabled: boolean;
  ports: number[];
  rules: Partial<Record<DetectorRuleKind, string[]>>;
}

/** The ports typed in Ports ("80, 443 8080"), in order; a piece that isn't a whole number is NaN (detectorRefusal says so). */
export function parsePorts(text: string): number[] {
  return text
    .split(/[,\s]+/)
    .filter((p) => p !== '')
    .map((p) => (/^\d+$/.test(p) ? Number(p) : NaN));
}

/** Its length as the server counts it (bytes of UTF-8). */
function size(s: string): number {
  return new TextEncoder().encode(s).length;
}

/** A value the admin typed, in quotes, cut short when long. */
function shown(s: string): string {
  const chars = Array.from(s);
  return `"${chars.length > 60 ? chars.slice(0, 60).join('') + '…' : s}"`;
}

/** Escapes JavaScript and Go both read the same way, besides a punctuation mark's (\b and \B only outside [ ]). */
const SHARED_ESCAPES = 'dDsSwWtnrfv';

/**
 * Whether expr uses something JavaScript reads but Go may not, or reads another way: a lookaround ((?=, (?!, (?<=,
 * (?<!), a backreference (\1, \k<…>), any other escape of a letter, digit or non-ASCII character (\u, \x, \c, \p,
 * \A, \z …), a [:class:] inside [ ], a ] first inside [ ], or a repeat over 1,000. The server judges such a
 * pattern (review 3.7b R1).
 */
function goMayReadOtherwise(expr: string): boolean {
  let inClass = false;
  for (let i = 0; i < expr.length; i++) {
    const c = expr[i];
    if (c === '\\') {
      const n = expr[i + 1] ?? '';
      i++;
      if (n === '' || (n.charCodeAt(0) < 128 && !/[A-Za-z0-9]/.test(n))) continue;
      if (SHARED_ESCAPES.includes(n) || (!inClass && (n === 'b' || n === 'B'))) continue;
      return true;
    }
    if (inClass) {
      if (c === ']') inClass = false;
      else if (c === '[' && expr[i + 1] === ':') return true;
      continue;
    }
    if (c === '[') {
      inClass = true;
      if (expr[i + 1] === '^') i++;
      if (expr[i + 1] === ']') return true; // Go reads []a] as "] or a", JavaScript as nothing at all, then "a]"
      continue;
    }
    if (c === '(' && /^\(\?(=|!|<=|<!)/.test(expr.slice(i))) return true;
    if (c === '{') {
      const m = /^\{(\d+)(,(\d*))?\}/.exec(expr.slice(i));
      if (m && (Number(m[1]) > 1000 || (m[3] !== undefined && m[3] !== '' && Number(m[3]) > 1000))) return true;
    }
  }
  return false;
}

/** Why expr can't be a pattern, and what to do, in words before ", then save"; '' when it can or the server decides. */
function patternProblem(expr: string): string {
  if (size(expr) > MAX_PATTERN_LEN) return `is longer than ${countWords(MAX_PATTERN_LEN, 'character')}. Shorten it`;
  if (goMayReadOtherwise(expr)) return ''; // (?!abcd), \1: JavaScript reads them, Go can't. The server decides.
  let re: RegExp;
  try {
    re = new RegExp(expr, 'i');
  } catch {
    return ''; // Go reads patterns JavaScript can't ((?s), (?P<n>…)): the server decides.
  }
  if (re.test('')) return 'matches every page, so it would recognise any site. Make it match something in particular';
  if (size(expr) < MIN_PATTERN_LEN) return `is shorter than ${countWords(MIN_PATTERN_LEN, 'character')}. Make it longer`;
  return '';
}

/**
 * Why the server would refuse to save d, in its words (the whole sentence the admin sees), or '' when it would save
 * it or only the server can tell. offMayBeEmpty: a detector of yours being saved Off may have nothing to match.
 * Twin of the server's discovery.CheckDefinition (backend/internal/discovery/detector_check.go), then the store's
 * port rule (detectorBadPort, backend/internal/store/detectors.go); shared cases:
 * backend/internal/api/testdata/detector_save_rules.json.
 */
export function detectorRefusal(d: DetectorToCheck, offMayBeEmpty: boolean): string {
  const no = (why: string) => `${REFUSED}${why}.`;
  const name = d.name.trim();
  if (name === '') return no('give it a name in Name, then save');
  if (size(name) > MAX_NAME_LEN) return no(`its name is longer than ${countWords(MAX_NAME_LEN, 'character')}. Shorten it, then save`);
  if (d.ports.length === 0) return no('add at least one port in Ports, then save');
  if (d.urlPath !== '' && !d.urlPath.startsWith('/')) return no('the page in "Page to open" must start with /. Change it, then save');
  const rules = d.rules;
  for (const p of rules.path ?? []) {
    if (!p.startsWith('/') || p.includes('..')) {
      return no(`${shown(p)} can't be used: each page in "Extra pages to check" must start with / and can't contain "..". Change it, then save`);
    }
  }
  const certs = (rules['cert-name'] ?? []).map((n) => n.trim());
  const lengths: Array<[string[], string, number]> = [
    [rules['body-contains'] ?? [], 'Page text contains', MIN_PATTERN_LEN],
    [rules['title-contains'] ?? [], 'Title contains', MIN_TITLE_TEXT_LEN],
    [certs, 'Certificate names', MIN_PATTERN_LEN],
  ];
  for (const [lines, label, min] of lengths) {
    for (const s of lines) {
      if (size(s) < min) {
        return no(`each line in "${label}" needs at least ${countWords(min, 'character')}, and ${shown(s)} is shorter. Make it longer or remove it, then save`);
      }
      if (label === 'Certificate names' && size(s) > MAX_PATTERN_LEN) {
        return no(`each line in "Certificate names" can be at most ${countWords(MAX_PATTERN_LEN, 'character')} long, and ${shown(s)} is longer. Shorten it, then save`);
      }
    }
  }
  const patterns: Array<[DetectorRuleKind, string]> = [
    ['body-pattern', 'Page text patterns'], ['title-pattern', 'Title patterns'], ['header-pattern', 'Header patterns'],
    ['cert-name', 'Certificate names'], ['cert-pattern', 'Certificate patterns'],
  ];
  for (const [kind, label] of patterns) {
    const lines = rules[kind] ?? [];
    if (lines.length > MAX_PER_LIST) {
      return no(`"${label}" can have at most ${countWords(MAX_PER_LIST, 'line')}, and it has ${formatCount(lines.length)}. Remove some, then save`);
    }
    if (kind === 'cert-name') continue;
    for (const p of lines) {
      let expr = p;
      if (kind === 'header-pattern') {
        const i = p.indexOf(':');
        const key = i < 0 ? '' : p.slice(0, i).trim();
        expr = i < 0 ? '' : p.slice(i + 1).trim();
        if (key === '' || expr === '') {
          return no(`each line in "Header patterns" is a header's name, a colon, then a pattern, and ${shown(p)} isn't. To match a header being there at all, use "Response headers present". Change it, then save`);
        }
      }
      const why = patternProblem(expr);
      if (why) return no(`${shown(p)} in "${label}" ${why}, then save`);
    }
  }
  const nothingToMatch = Object.entries(rules).every(([kind, lines]) => kind === 'path' || (lines ?? []).length === 0);
  if (nothingToMatch && !(offMayBeEmpty && !d.enabled)) {
    return no('add at least one thing to match: page text, page title, header, pattern or certificate name. Then save');
  }
  // The store's port rule, checked after the definition's (the server's order).
  const seen = new Set<number>();
  for (const p of d.ports) {
    if (!Number.isInteger(p) || p < 1 || p > 65535 || seen.has(p)) {
      return no('each port in Ports must be a number from 1 to 65535, listed only once. Change Ports, then save');
    }
    seen.add(p);
  }
  return '';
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
