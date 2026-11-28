// The New scan page's targets (Settings › Discovery › New scan): a chip's exclusion marker, and the
// number of addresses the scan will try, worked out as the server does it. Twin of the server's
// expandTargets (backend/internal/discovery/orchestrator.go); shared cases:
// backend/internal/discovery/testdata/target_count_cases.json.

// Strip a leading `!` or `NOT ` exclusion marker — used by both the
// chip parser and the validator. Returns `{exclude, body}` so the
// caller can validate the IP form without the marker in the way and
// re-apply the prefix to the chip text.
export function parseTarget(v: string): { exclude: boolean; body: string } {
  let s = v.trim();
  if (s.startsWith('!')) return { exclude: true, body: s.slice(1).trim() };
  if (/^not\s/i.test(s)) return { exclude: true, body: s.replace(/^not\s+/i, '').trim() };
  return { exclude: false, body: s };
}

// ---- effective-host-count math ----------------------------------------
// Expand each chip to a set of 32-bit IPv4 integers and compute
// (union of includes) − (union of excludes). Mirrors the backend's
// expandTargets so the user sees the same count the scan will use.

export function ipToInt(ip: string): number {
  const parts = ip.split('.').map(Number);
  if (parts.length !== 4 || parts.some((p) => isNaN(p) || p < 0 || p > 255)) return NaN;
  // Force unsigned 32-bit so |0 doesn't turn bit 31 negative.
  return (((parts[0] << 24) | (parts[1] << 16) | (parts[2] << 8) | parts[3]) >>> 0);
}

export function expandChip(chipText: string, out: Set<number>): boolean {
  const { body } = parseTarget(chipText);
  const s = body.trim();
  if (!s) return false;
  if (s.includes('/')) {
    const m = /^((?:\d{1,3}\.){3}\d{1,3})\/(\d{1,2})$/.exec(s);
    if (!m) return false;
    const base = ipToInt(m[1]);
    const prefix = Number(m[2]);
    if (isNaN(base) || prefix < 0 || prefix > 32) return false;
    const hostBits = 32 - prefix;
    if (hostBits > 16) return false; // backend caps at /16; bail out
    const mask = hostBits === 32 ? 0 : (0xffffffff << hostBits) >>> 0;
    const start = (base & mask) >>> 0;
    const count = 2 ** hostBits;
    const includeAll = prefix >= 31;
    const first = includeAll ? 0 : 1;
    const last = includeAll ? count : count - 1;
    for (let i = first; i < last; i++) out.add((start + i) >>> 0);
    return true;
  }
  if (s.includes('-')) {
    const [a, b] = s.split('-').map((p) => p.trim());
    const start = ipToInt(a);
    if (isNaN(start)) return false;
    let end: number;
    if (/^\d{1,3}$/.test(b)) {
      const last = Number(b);
      if (last < 0 || last > 255) return false;
      end = ipToInt(a.replace(/\.\d+$/, `.${last}`));
    } else {
      end = ipToInt(b);
    }
    if (isNaN(end) || end < start) return false;
    for (let i = start; i <= end; i++) out.add(i >>> 0);
    return true;
  }
  const single = ipToInt(s);
  if (isNaN(single)) return false;
  out.add(single);
  return true;
}

/** The included and excluded addresses of a list of chips, each as a whole number. */
export function targetSets(targets: readonly string[]): { includes: Set<number>; excludes: Set<number> } {
  const includes = new Set<number>();
  const excludes = new Set<number>();
  for (const t of targets) {
    const { exclude } = parseTarget(t);
    expandChip(t, exclude ? excludes : includes);
  }
  return { includes, excludes };
}

/** How many addresses the scan will try: the included ones that aren't excluded. */
export function effectiveHostCount(sets: { includes: Set<number>; excludes: Set<number> }): number {
  let count = 0;
  for (const ip of sets.includes) if (!sets.excludes.has(ip)) count++;
  return count;
}
